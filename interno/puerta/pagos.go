package puerta

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"golang.org/x/time/rate"
)

// Preguntas pagadas. Quien gasta sus monedas pasa antes en la cola de los ordenadores del proyecto; no
// recibe otra respuesta ni otra IA. La puerta mira tres cosas: que firma la cuenta, que los puestos le
// reconocen crédito y que no debe el vale de otra respuesta. Todo vive en memoria.

const (
	abiertasPorCuenta = 2 // preguntas pagadas sin terminar de una misma cuenta
	sinLeerPorHora    = 2 // respuestas pagadas que se pueden abandonar sin leer nada
	abiertaMaxima     = 30 * time.Minute
)

// reserva es lo que debe cubrir el crédito por cada pregunta abierta: la respuesta más larga posible.
var reserva = new(big.Int).Mul(big.NewInt(tipos.MaxFichas), libro.WeiPorFicha)

// abierta es una pregunta pagada desde que se acepta hasta que llega su vale.
type abierta struct {
	desde   time.Time
	fin     time.Time // cuándo terminó la respuesta; cero = todavía no
	leida   bool      // quien pregunta ha recibido algún trozo
	mirando bool      // se está preguntando a los puestos por su vale
	mirada  time.Time
	debe    bool // terminó y pasó el plazo sin vale
}

type cuentaPaga struct {
	abiertas map[string]*abierta // por número de pregunta
	sinLeer  []time.Time
}

type creditoLeido struct {
	n     *big.Int
	leido time.Time
}

type pagos struct {
	p        *Puerta
	mu       sync.Mutex
	cuentas  map[string]*cuentaPaga
	creditos *memoria[creditoLeido]
	mirones  *rate.Limiter // lecturas de crédito para enseñar: cada una pregunta a los nueve puestos
}

func nuevosPagos(p *Puerta) *pagos {
	return &pagos{p: p, cuentas: map[string]*cuentaPaga{}, creditos: nuevaMemoria[creditoLeido](20000, p.l.CreditoFresco), mirones: rate.NewLimiter(5, 40)}
}

func noPaga(codigo, detalle string) *enlace.Fallo {
	return &enlace.Fallo{Estado: http.StatusPaymentRequired, Codigo: codigo, Detalle: detalle}
}

// admitir decide si una pregunta pagada pasa antes que las demás. Si todo está bien queda abierta hasta
// que llegue su vale; quien llama debe soltarla si al final no entra en la cola.
func (g *pagos) admitir(ctx context.Context, q enlace.Pregunta) *enlace.Fallo {
	cuenta := strings.ToLower(q.Paga.Cuenta)
	quien, err := sobre.QuienFirmoTexto(enlace.TextoPaga(g.p.red, q.ID, q.Nodo), q.Paga.Firma)
	if err != nil || sobre.Dir(quien) != cuenta {
		return noPaga(enlace.FirmaPaga, "La firma con la que se paga esta pregunta no es buena.")
	}
	g.mu.Lock()
	c := g.cuentas[cuenta]
	if c == nil {
		c = &cuentaPaga{abiertas: map[string]*abierta{}}
		g.cuentas[cuenta] = c
	}
	if c.abiertas[q.ID] != nil {
		g.mu.Unlock()
		return nil // es la misma, que se entrega otra vez
	}
	var deudas []string
	for id, a := range c.abiertas {
		if a.debe {
			deudas = append(deudas, id)
		}
	}
	g.mu.Unlock()
	for _, id := range deudas { // el vale puede haber llegado después, o por otra puerta
		g.buscarVale(ctx, cuenta, id, 5*time.Second)
	}

	g.mu.Lock()
	sinTerminar := 0
	for _, a := range c.abiertas {
		if a.debe {
			g.mu.Unlock()
			return noPaga(enlace.Debe, "Falta el vale de una respuesta que ya recibiste. Hasta que llegue, o durante una hora, puedes preguntar sin pagar.")
		}
		if a.fin.IsZero() {
			sinTerminar++
		}
	}
	if sinTerminar >= abiertasPorCuenta {
		g.mu.Unlock()
		return noPaga(enlace.Debe, "Ya tienes otras dos preguntas pagadas sin terminar. Espera a que acaben o pregunta sin pagar.")
	}
	c.abiertas[q.ID] = &abierta{desde: g.p.ahora()}
	hace := new(big.Int).Mul(reserva, big.NewInt(int64(len(c.abiertas)))) // también las que esperan su vale
	g.cuentas[cuenta] = c                                                 // por si la limpieza la había quitado
	g.mu.Unlock()

	n, err := g.credito(ctx, cuenta, g.p.l.CreditoFresco)
	if err == nil && n.Cmp(hace) < 0 { // puede haber recargado hace un momento
		n, err = g.credito(ctx, cuenta, g.p.l.CreditoFresco/15)
	}
	switch {
	case err != nil:
		g.soltar(cuenta, q.ID)
		return noPaga(enlace.SinCredito, "Ahora no se puede leer tu crédito. Prueba dentro de un momento o pregunta sin pagar.")
	case n.Cmp(hace) < 0:
		g.soltar(cuenta, q.ID)
		return noPaga(enlace.SinCredito, "No te queda crédito bastante para una respuesta entera. Recarga o pregunta sin pagar.")
	}
	return nil
}

// soltar olvida una pregunta pagada que no se ha contestado: no se debe nada.
func (g *pagos) soltar(cuenta, id string) {
	if cuenta == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.cuentas[cuenta]; c != nil {
		delete(c.abiertas, id)
	}
}

func (g *pagos) con(cuenta, id string, f func(*abierta)) {
	if cuenta == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.cuentas[cuenta]; c != nil && c.abiertas[id] != nil {
		f(c.abiertas[id])
	}
}

// leida apunta que quien pregunta ya ha recibido parte de la respuesta.
func (g *pagos) leida(cuenta, id string) { g.con(cuenta, id, func(a *abierta) { a.leida = true }) }

// terminada pone en marcha el plazo del vale. Si el equipo no llegó a escribir nada, no se debe nada.
func (g *pagos) terminada(cuenta, id string, vacia bool, ahora time.Time) {
	if vacia {
		g.soltar(cuenta, id)
		return
	}
	g.con(cuenta, id, func(a *abierta) { a.fin = ahora })
}

// llegoVale se llama cuando un vale consigue seis acuses pasando por esta puerta.
func (g *pagos) llegoVale(cuenta, pregunta string) {
	g.soltar(cuenta, pregunta)
	g.creditos.quitar(cuenta) // ahora tiene menos
}

// limpiar aplica los plazos. Se llama cada segundo.
func (g *pagos) limpiar(ctx context.Context) {
	ahora := g.p.ahora()
	type falta struct{ cuenta, id string }
	var buscar []falta
	g.mu.Lock()
	for d, c := range g.cuentas {
		for len(c.sinLeer) > 0 && ahora.Sub(c.sinLeer[0]) > time.Hour {
			c.sinLeer = c.sinLeer[1:]
		}
		for id, a := range c.abiertas {
			switch {
			case a.fin.IsZero():
				if ahora.Sub(a.desde) > abiertaMaxima {
					delete(c.abiertas, id)
				}
			case ahora.Sub(a.fin) > g.p.l.EsperaVale+g.p.l.Castigo:
				delete(c.abiertas, id)
			case ahora.Sub(a.fin) > g.p.l.EsperaVale && !a.debe && !a.mirando:
				a.mirando = true
				buscar = append(buscar, falta{d, id})
			}
		}
		if len(c.abiertas) == 0 && len(c.sinLeer) == 0 {
			delete(g.cuentas, d)
		}
	}
	g.mu.Unlock()
	for _, x := range buscar { // el vale pudo entrar por otra puerta: lo dicen los puestos
		go func() {
			if g.buscarVale(ctx, x.cuenta, x.id, 0) {
				return
			}
			g.mu.Lock()
			defer g.mu.Unlock()
			c := g.cuentas[x.cuenta]
			if c == nil || c.abiertas[x.id] == nil {
				return
			}
			a := c.abiertas[x.id]
			if a.mirando = false; !a.leida && len(c.sinLeer) < sinLeerPorHora {
				c.sinLeer = append(c.sinLeer, g.p.ahora()) // se fue sin leer nada: se perdona un par de veces
				delete(c.abiertas, x.id)
				return
			}
			a.debe = true
		}()
	}
}

// buscarVale pregunta a los puestos si ya tienen el vale de una respuesta. Si es así, la da por pagada.
// No repite la misma pregunta antes de que pase cada.
func (g *pagos) buscarVale(ctx context.Context, cuenta, id string, cada time.Duration) bool {
	ahora, toca := g.p.ahora(), false
	g.con(cuenta, id, func(a *abierta) {
		if toca = ahora.Sub(a.mirada) >= cada; toca {
			a.mirada = ahora
		}
	})
	if !toca {
		return false
	}
	tienen, finales := map[string]int{}, 0
	hay := func() bool {
		for _, n := range tienen {
			if n >= tipos.Quorum {
				return true
			}
		}
		return finales >= tipos.Veto
	}
	g.p.repartir(ctx, g.p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x enlace.ValeVisto
		err := g.p.pedir(ctx, i, http.MethodGet, "/v1/vales/"+cuenta+"/"+id, nil, &x, enlace.MaxCuerpo)
		return x, err
	}, func(_ int, v any, err error) bool {
		if x, ok := v.(enlace.ValeVisto); ok && err == nil {
			tienen[x.ID]++
			if x.Final {
				finales++
			}
		}
		return hay()
	})
	if hay() {
		g.llegoVale(cuenta, id)
		return true
	}
	return false
}

// --- Crédito ---

var errCredito = errors.New("no contestan puestos bastantes para saber el crédito")

// credito es lo que la red reconoce a una cuenta: el valor más alto que al menos seis puestos dan por
// bueno, porque seis acuses hacen falta para que valga un vale. Ni tres puestos que digan cero ni tres
// que digan una fortuna lo cambian. edad es lo viejo que puede ser un valor ya leído.
func (g *pagos) credito(ctx context.Context, cuenta string, edad time.Duration) (*big.Int, error) {
	ahora := g.p.ahora()
	if v, ok := g.creditos.leer(cuenta, ahora); ok && ahora.Sub(v.leido) <= edad {
		return v.n, nil
	}
	var l []*big.Int
	g.p.repartir(ctx, g.p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x enlace.CreditoVisto
		err := g.p.pedir(ctx, i, http.MethodGet, "/v1/creditos/"+cuenta, nil, &x, enlace.MaxCuerpo)
		return x, err
	}, func(_ int, v any, err error) bool {
		if x, ok := v.(enlace.CreditoVisto); ok && err == nil && x.Credito != nil {
			if n, ok := new(big.Int).SetString(*x.Credito, 10); ok && n.Sign() >= 0 && n.BitLen() <= 256 {
				l = append(l, n)
			}
		}
		return len(l) >= tipos.Quorum
	})
	n, ok := queDanSeis(l)
	if !ok {
		return nil, errCredito
	}
	g.creditos.poner(cuenta, creditoLeido{n, ahora}, ahora)
	return n, nil
}

// queDanSeis devuelve el sexto valor de mayor a menor: seis puestos reconocen al menos eso.
func queDanSeis(l []*big.Int) (*big.Int, bool) {
	if len(l) < tipos.Quorum {
		return nil, false
	}
	l = append([]*big.Int(nil), l...)
	sort.Slice(l, func(i, j int) bool { return l[i].Cmp(l[j]) > 0 })
	return l[tipos.Quorum-1], true
}

// ponerCredito añade a la vista de una cuenta el crédito que le reconoce la red; null si no se sabe.
func (g *pagos) ponerCredito(ctx context.Context, cuenta string, vista []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(vista, &m) != nil || m == nil {
		return vista
	}
	m["credito"] = json.RawMessage("null")
	if g.mirones.AllowN(g.p.ahora(), 1) {
		if n, err := g.credito(ctx, cuenta, g.p.l.CreditoFresco/15); err == nil {
			m["credito"] = json.RawMessage(`"` + n.String() + `"`)
		}
	}
	if b, err := json.Marshal(m); err == nil {
		return b
	}
	return vista
}

// sinCredito quita ese campo de la vista de un puesto, para comparar el resto letra por letra.
func sinCredito(vista []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(vista, &m) != nil || m == nil {
		return vista
	}
	delete(m, "credito")
	if b, err := json.Marshal(m); err == nil {
		return b
	}
	return vista
}

// --- Orden de la cola ---

// clase separa las pagadas de las demás: cada una lleva sus turnos.
func (q *pregunta) clase() int {
	if q.paga != "" {
		return 1
	}
	return 0
}

// apuntar pone una pregunta al final de la cola. En cada vuelta sale una sola de cada red de origen: quien
// tiene dos esperando deja pasar antes a los demás. repite dice si ya le ha tocado hace poco.
func (b *buzon) apuntar(q *pregunta, repite bool) {
	q.vuelta, q.repite = b.vuelta[q.clase()]+1, repite
	for _, x := range b.cola {
		if x.origen == q.origen && x.clase() == q.clase() {
			q.vuelta, q.repite = max(q.vuelta, x.vuelta+1), true
		}
	}
	b.cola = append(b.cola, q)
}

// suyas son las preguntas de una red de origen que esperan, pagadas o sin pagar.
func (b *buzon) suyas(o netip.Prefix, paga bool) (n int) {
	for _, q := range b.cola {
		if q.origen == o && (q.paga != "") == paga {
			n++
		}
	}
	return n
}

// elegir dice cuál sale ahora: las pagadas antes, y tras tres pagadas seguidas, una sin pagar. Entre iguales, primero
// la que el equipo no llegó a recibir; después la de la vuelta más baja; en la misma vuelta, la de quien aún no ha
// tenido turno, y después la que antes llegó. -1 si no hay ninguna.
func elegir(cola []*pregunta, seguidas int) int {
	va := [2]int{-1, -1}
	for i, q := range cola {
		j := va[q.clase()]
		if j >= 0 && cola[j].vuelve {
			continue
		}
		if j < 0 || q.vuelve || q.vuelta < cola[j].vuelta || q.vuelta == cola[j].vuelta && !q.repite && cola[j].repite {
			va[q.clase()] = i
		}
	}
	gratis, paga := va[0], va[1]
	if paga >= 0 && (gratis < 0 || seguidas < enlace.PagadasSeguidas) {
		return paga
	}
	return gratis
}

// sacarSiguiente quita de la cola la que toca y lleva la cuenta de las pagadas seguidas.
func (b *buzon) sacarSiguiente() *pregunta {
	i := elegir(b.cola, b.seguidas)
	if i < 0 {
		return nil
	}
	q := b.cola[i]
	b.cola = append(b.cola[:i:i], b.cola[i+1:]...)
	b.vuelta[q.clase()] = max(b.vuelta[q.clase()], q.vuelta)
	q.vuelve = false
	b.seguidas = trasSalir(q, b.cola, b.seguidas)
	return q
}

// trasSalir lleva la cuenta de las pagadas seguidas que se han adelantado a alguien. Si no queda ninguna sin pagar esperando, no se han adelantado a nadie: sin eso, tres pagadas
// de hace una hora harían esperar a la de ahora.
func trasSalir(q *pregunta, quedan []*pregunta, seguidas int) int {
	if q.paga != "" && slices.ContainsFunc(quedan, func(x *pregunta) bool { return x.paga == "" }) {
		return seguidas + 1
	}
	return 0
}

// turnoDe dice en qué lugar saldría una pregunta si no llegara ninguna más. 0 = no está en la cola.
func (b *buzon) turnoDe(q *pregunta) int {
	cola, seguidas := append([]*pregunta(nil), b.cola...), b.seguidas
	for n := 1; len(cola) > 0; n++ {
		i := elegir(cola, seguidas)
		x := cola[i]
		if x == q {
			return n
		}
		cola = append(cola[:i], cola[i+1:]...)
		seguidas = trasSalir(x, cola, seguidas)
	}
	return 0
}

// llena dice si no cabe otra pregunta. Las pagadas solo cuentan entre ellas: una cola llena de preguntas
// sin pagar no les cierra el paso.
func (b *buzon) llena(paga bool, max int) bool {
	if !paga {
		return len(b.cola) >= max
	}
	n := 0
	for _, q := range b.cola {
		if q.paga != "" {
			n++
		}
	}
	return n >= max
}

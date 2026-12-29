package asiento

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Comprobador rehace desde fuera las cuentas de una época. No tiene claves ni permisos: baja lo que
// enseñan los puestos, no se fía de nada y lo compara con lo que hay en la cadena.
type Comprobador struct {
	Reglas  *libro.Reglas
	Cadena  cadena.Lector
	Azar    azar.Fuente
	Puestos []string // direcciones base; se baja todo del primero que conteste y se completa con los demás
	HTTP    *http.Client
	Aviso   func(string) // cómo va; puede ser nil
}

// Estados de lo comprobado en la cadena.
const (
	CompPagada     = "pagada"
	CompPendiente  = "pendiente"   // publicada, todavía se puede frenar
	CompSinInforme = "sin_informe" // la cadena pasó de largo o aún no hay nada que pagar
	CompAbierta    = "abierta"     // todavía no está cerrada
)

// Comprobacion es el resultado. Coincide solo es true si se ha comparado con la cadena y es igual.
type Comprobacion struct {
	Epoca     uint32
	Estado    string
	Coincide  bool
	Detalle   string
	Avisos    []string
	Cuentas   *libro.Cuentas
	EnCadena  [32]byte
	Mensajes  int
	Firmas    int
	Puesto    string
	Recibos   int
	Repasos   int
	Olvidados []string // finales válidos que no entraron en las cuentas publicadas
}

func (c *Comprobador) di(f string, a ...any) {
	if c.Aviso != nil {
		c.Aviso(fmt.Sprintf(f, a...))
	}
}

func (c *Comprobador) traer(ctx context.Context, base, ruta string, max int64) ([]byte, error) {
	ctx, fin := context.WithTimeout(ctx, 60*time.Second)
	defer fin()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+ruta, nil)
	if err != nil {
		return nil, err
	}
	x, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	b, err := io.ReadAll(io.LimitReader(x.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("respuesta demasiado grande")
	}
	if x.StatusCode != http.StatusOK {
		var e cuerpoError
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, &Rechazo{Estado: x.StatusCode, Codigo: e.Error, Detalle: e.Detalle}
		}
		return nil, &Rechazo{Estado: x.StatusCode, Codigo: "http", Detalle: fmt.Sprintf("contestó con el código %d", x.StatusCode)}
	}
	return b, nil
}

func (c *Comprobador) json(ctx context.Context, base, ruta string, v any) error {
	b, err := c.traer(ctx, base, ruta, maxLista)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.New("respuesta ilegible")
	}
	return nil
}

// paquete baja de una vez todos los mensajes de una época.
func (c *Comprobador) paquete(ctx context.Context, base string, e uint32) ([]libro.Pieza, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/v1/epocas/%d/paquete", strings.TrimRight(base, "/"), e), nil)
	if err != nil {
		return nil, err
	}
	x, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	if x.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(x.Body, 4096))
		var m cuerpoError
		json.Unmarshal(b, &m)
		return nil, &Rechazo{Estado: x.StatusCode, Codigo: m.Error, Detalle: m.Detalle}
	}
	s := bufio.NewScanner(x.Body)
	s.Buffer(make([]byte, 0, 1<<20), 2*maxSobre)
	var l []libro.Pieza
	for s.Scan() {
		var p libro.Pieza
		if err := json.Unmarshal(s.Bytes(), &p); err != nil {
			return nil, errors.New("el paquete de la época llega roto")
		}
		l = append(l, p)
	}
	return l, s.Err()
}

func (c *Comprobador) pieza(ctx context.Context, base, id string) (p libro.Pieza, err error) {
	if err = c.json(ctx, base, "/v1/finales/"+id, &p.Final); err == nil {
		err = c.json(ctx, base, "/v1/objetos/"+id, &p.Sobre)
	}
	return p, err
}

type bajado struct {
	por     map[string]libro.Cerrado
	firmas  int
	malas   int
	puesto  string
	avisos  []string
	borrada bool // ningún puesto conserva ya los mensajes
}

func (b *bajado) lista() []libro.Cerrado {
	l := make([]libro.Cerrado, 0, len(b.por))
	for _, x := range b.por {
		l = append(l, x)
	}
	return l
}

// bajar reúne los finales de una época de todos los puestos que contesten y comprueba cada firma.
func (c *Comprobador) bajar(ctx context.Context, e uint32) (*bajado, error) {
	r := &bajado{por: map[string]libro.Cerrado{}}
	meter := func(l []libro.Pieza, de string) {
		for _, p := range l {
			r.firmas += 1 + len(p.Final.Acuses)
		}
		buenas, malas := c.Reglas.ComprobarTodas(l)
		for _, x := range buenas {
			r.por[x.O.ID] = x
		}
		r.malas += len(malas)
		ids := make([]string, 0, len(malas))
		for id := range malas {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for i, id := range ids {
			if i == 3 {
				r.avisos = append(r.avisos, fmt.Sprintf("%s enseña otros %d mensajes que no valen", de, len(ids)-3))
				break
			}
			r.avisos = append(r.avisos, fmt.Sprintf("%s enseña un mensaje que no vale (%.12s…): %v", de, id, malas[id]))
		}
	}
	borradas, contestan := 0, 0
	var ultimo error
	for _, u := range c.Puestos {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.puesto == "" {
			l, err := c.paquete(ctx, u, e)
			if err == nil {
				meter(l, u)
				r.puesto = u
				contestan++
				continue
			}
			var z *Rechazo
			switch {
			case errors.As(err, &z) && z.Estado == http.StatusGone:
				borradas++
				continue
			case errors.As(err, &z) && (z.Estado == http.StatusNotFound || z.Estado == http.StatusMethodNotAllowed):
				// Un programa que no ofrece el paquete: se baja mensaje a mensaje, más abajo.
			default:
				ultimo = fmt.Errorf("%s: %w", u, err)
				continue
			}
		}
		var ids listaIDs
		if err := c.json(ctx, u, fmt.Sprintf("/v1/finales?epoca=%d", e), &ids); err != nil {
			ultimo = fmt.Errorf("%s: %w", u, err)
			continue
		}
		contestan++
		var faltan []string
		for _, id := range ids.IDs {
			if _, ya := r.por[id]; !ya && libro.EsID(id) {
				faltan = append(faltan, id)
			}
		}
		l := make([]libro.Pieza, len(faltan))
		malos := make([]error, len(faltan))
		if err := enParalelo(ctx, 12, len(faltan), func(i int) error {
			l[i], malos[i] = c.pieza(ctx, u, faltan[i])
			return ctx.Err()
		}); err != nil {
			return nil, err
		}
		var hay []libro.Pieza
		for i := range l {
			if malos[i] == nil {
				hay = append(hay, l[i])
			}
		}
		if r.puesto == "" {
			r.puesto = u
		} else if len(hay) > 0 {
			r.avisos = append(r.avisos, fmt.Sprintf("%s tenía %d mensajes que faltaban en los anteriores", u, len(hay)))
		}
		if n := len(faltan) - len(hay); n > 0 {
			r.avisos = append(r.avisos, fmt.Sprintf("%s anuncia %d mensajes que no enseña", u, n))
		}
		meter(hay, u)
	}
	if contestan == 0 {
		if borradas > 0 {
			r.borrada = true
			return r, nil
		}
		if ultimo == nil {
			ultimo = errors.New("no hay ningún puesto al que preguntar")
		}
		return nil, fmt.Errorf("ningún puesto contesta: %w", ultimo)
	}
	if ultimo != nil {
		r.avisos = append(r.avisos, "algún puesto no contesta: "+ultimo.Error())
	}
	return r, nil
}

type rondas struct {
	mu sync.Mutex
	m  map[uint64][32]byte
}

// cerrar hace las cuentas pidiendo a la fuente pública las rondas de azar que hagan falta.
func (c *Comprobador) cerrar(ctx context.Context, en libro.Entrada, az *rondas) (*libro.Cuentas, error) {
	pedir := func(n uint64) error {
		az.mu.Lock()
		_, ya := az.m[n]
		az.mu.Unlock()
		if ya {
			return nil
		}
		v, err := c.Azar.Pedir(ctx, n)
		if err != nil {
			return fmt.Errorf("no consigo el azar público de la ronda %d: %w", n, err)
		}
		az.mu.Lock()
		az.m[n] = v.Azar
		az.mu.Unlock()
		return nil
	}
	// Las que se necesitan seguro, a la vez.
	faltan := map[uint64]bool{}
	for _, x := range en.Finales {
		if e, ok := c.Reglas.EpocaDe(x.O); ok && e == en.Epoca {
			switch x.O.Tipo {
			case tipos.TRecibo:
				faltan[c.Reglas.RondaTareas(x.O.Turno)] = true
			case tipos.TDictamen:
				faltan[c.Reglas.RondaRepaso(x.O.Turno)] = true
			}
		}
	}
	l := make([]uint64, 0, len(faltan))
	for n := range faltan {
		l = append(l, n)
	}
	slices.Sort(l)
	if err := enParalelo(ctx, 6, len(l), func(i int) error { return pedir(l[i]) }); err != nil {
		return nil, err
	}
	en.Azar = func(n uint64) ([32]byte, bool) {
		az.mu.Lock()
		defer az.mu.Unlock()
		v, ok := az.m[n]
		return v, ok
	}
	for {
		k, err := c.Reglas.Cerrar(en)
		var falta libro.ErrSinAzar
		if !errors.As(err, &falta) {
			return k, err
		}
		if err := pedir(falta.Ronda); err != nil {
			return nil, err
		}
	}
}

// publicado busca en los puestos el texto de unas cuentas y lo acepta solo si su lista de pagos es la que
// está en la cadena.
func (c *Comprobador) publicado(ctx context.Context, e uint32, raiz [32]byte) *libro.Resumen {
	if raiz == ([32]byte{}) {
		return nil
	}
	for _, u := range c.Puestos {
		if r := c.publicadoEn(ctx, u, e, raiz); r != nil {
			return r
		}
	}
	return nil
}

func (c *Comprobador) publicadoEn(ctx context.Context, puesto string, e uint32, raiz [32]byte) *libro.Resumen {
	t, err := c.traer(ctx, puesto, fmt.Sprintf("/v1/epocas/%d/resumen", e), maxLista)
	if err != nil {
		return nil
	}
	if r, err := libro.LeerResumen(t); err == nil && r.Epoca == e && r.Red == c.Reglas.TextoRed() && r.Raiz() == raiz {
		return r
	}
	return nil
}

// historia busca de dónde sale quién repasa en una época: las cuentas de la última pagada, siete o más antes. La
// cadena fija la raíz de sus pagos, pero no los puntos. Si los puestos enseñan versiones distintas con esa misma raíz
// salen todas, primero la que enseñan más.
func (c *Comprobador) historia(ctx context.Context, e uint32, res *Comprobacion) ([]*libro.Referencia, error) {
	for n := int64(e) - libro.EpocasHistoria; n >= 0; n-- {
		k := uint32(n)
		raiz, err := c.Cadena.Raiz(ctx, k)
		if err != nil {
			return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if raiz == ([32]byte{}) {
			continue // pasó sin informe
		}
		votos := map[*libro.Referencia]int{}
		var l []*libro.Referencia
		for _, u := range c.Puestos {
			r := c.publicadoEn(ctx, u, k, raiz)
			if r == nil {
				continue
			}
			h := r.Referencia()
			i := slices.IndexFunc(l, func(x *libro.Referencia) bool { return maps.Equal(x.Puntos, h.Puntos) })
			if i < 0 {
				i, l = len(l), append(l, h)
			}
			votos[l[i]]++
		}
		if _, si := c.Reglas.Reabierta(k); si && len(l) == 0 {
			res.Avisos = append(res.Avisos, fmt.Sprintf("las cuentas de la época %d se perdieron cuando la red cambió de manos: en la %d no repasa ningún voluntario", k, e))
			return []*libro.Referencia{{Epoca: k}}, nil
		}
		if len(l) == 0 {
			return nil, fmt.Errorf("ningún puesto enseña las cuentas de la época %d, de las que sale quién repasa en la %d", k, e)
		}
		slices.SortStableFunc(l, func(a, b *libro.Referencia) int { return votos[b] - votos[a] })
		if len(l) > 1 {
			res.Avisos = append(res.Avisos, fmt.Sprintf("los puestos enseñan %d versiones de las cuentas de la época %d, de las que sale quién repasa en la %d", len(l), k, e))
		}
		return l, nil
	}
	return []*libro.Referencia{nil}, nil // todavía no repasa ningún voluntario, solo el árbitro
}

// recargas rehace lo que cada cuenta que firmó vales tenía recargado y lo que ya había gastado al empezar
// la época. Lo recargado cambia: vale el número escrito en las cuentas publicadas, siempre que la cadena no
// diga que es imposible. Lo gastado se rehace época a época con los vales.
func (c *Comprobador) recargas(ctx context.Context, e uint32, raiz [32]byte, l []libro.Cerrado, res *Comprobacion) (cargado, credito func(common.Address) *big.Int, err error) {
	nadie := func(common.Address) *big.Int { return nil }
	quien := c.Reglas.Pagadores(e, l)
	if len(quien) == 0 {
		return nadie, nadie, nil
	}
	c.di("Hay preguntas pagadas: rehago lo gastado en épocas anteriores")
	dice := map[common.Address]*big.Int{}
	if r := c.publicado(ctx, e, raiz); r != nil {
		for _, u := range r.Usados {
			dice[u.Cuenta] = u.Cargado
		}
	}
	m := map[common.Address]*big.Int{}
	for _, d := range quien {
		hoy, err := c.Cadena.Cargado(ctx, d)
		if err != nil {
			return nil, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		m[d] = new(big.Int).Set(hoy)
		if n := dice[d]; n != nil {
			if n.Cmp(hoy) > 0 {
				res.Avisos = append(res.Avisos, fmt.Sprintf("las cuentas publicadas dicen que %s había recargado %s, más de lo que dice la cadena", texto(d), n))
			} else {
				m[d] = n
			}
		}
	}
	gastado := map[common.Address]*big.Int{}
	for k := range e {
		x, err := c.Cadena.Raiz(ctx, k)
		if err != nil {
			return nil, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if x == ([32]byte{}) {
			continue // pasó sin informe: no se cobró nada
		}
		r := c.publicado(ctx, k, x)
		if r == nil {
			return nil, nil, fmt.Errorf("ningún puesto enseña las cuentas de la época %d", k)
		}
		if len(r.Usados) == 0 {
			continue
		}
		b, err := c.sueltos(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		queda := map[common.Address]*big.Int{}
		for _, u := range r.Usados {
			queda[u.Cuenta] = new(big.Int).Set(u.Cargado)
			if g := gastado[u.Cuenta]; g != nil {
				queda[u.Cuenta].Sub(queda[u.Cuenta], g)
			}
		}
		_, g := c.Reglas.Gastos(k, b, func(d common.Address) *big.Int { return queda[d] })
		for _, u := range g {
			if gastado[u.Cuenta] == nil {
				gastado[u.Cuenta] = new(big.Int)
			}
			gastado[u.Cuenta].Add(gastado[u.Cuenta], u.Uso)
		}
	}
	return func(d common.Address) *big.Int { return m[d] }, func(d common.Address) *big.Int {
		if m[d] == nil || gastado[d] == nil {
			return m[d]
		}
		return new(big.Int).Sub(m[d], gastado[d])
	}, nil
}

// sueltos baja uno a uno los mensajes que aún se conservan de una época antigua: altas y vales.
func (c *Comprobador) sueltos(ctx context.Context, e uint32) ([]libro.Cerrado, error) {
	por := map[string]libro.Cerrado{}
	for _, u := range c.Puestos {
		var ids listaIDs
		if c.json(ctx, u, fmt.Sprintf("/v1/finales?epoca=%d", e), &ids) != nil {
			continue
		}
		var l []libro.Pieza
		for _, id := range ids.IDs {
			if _, ya := por[id]; ya {
				continue
			}
			if p, err := c.pieza(ctx, u, id); err == nil {
				l = append(l, p)
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		buenas, _ := c.Reglas.ComprobarTodas(l)
		for _, x := range buenas {
			por[x.O.ID] = x
		}
	}
	r := make([]libro.Cerrado, 0, len(por))
	for _, x := range por {
		r = append(r, x)
	}
	return r, nil
}

// puntosAntes da los puntos de la época anterior: deciden el divisor de esta. Si se pagó, valen los de sus
// cuentas publicadas, aunque después hayan aparecido más trabajos.
func (c *Comprobador) puntosAntes(ctx context.Context, e uint32, az *rondas, res *Comprobacion) (int64, error) {
	if e == 0 {
		return 0, nil
	}
	raiz, err := c.Cadena.Raiz(ctx, e-1)
	if err != nil {
		return 0, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	pagada := raiz != [32]byte{}
	b, err := c.bajar(ctx, e-1)
	if err != nil {
		return 0, fmt.Errorf("época %d: %w", e-1, err)
	}
	if !b.borrada {
		pres := new(big.Int)
		if pagada { // con el mismo presupuesto debe salir la misma raíz
			if pres, err = c.Cadena.Presupuesto(ctx, e-1); err != nil {
				return 0, fmt.Errorf("no puedo leer la cadena: %w", err)
			}
		}
		h, err := c.historia(ctx, e-1, res)
		if err != nil {
			return 0, err
		}
		k, err := c.cerrar(ctx, libro.Entrada{Epoca: e - 1, Finales: b.lista(), Referencia: h[0], Presupuesto: pres}, az)
		if err != nil {
			return 0, err
		}
		if !pagada {
			return k.Puntos, nil
		}
		if r := c.publicado(ctx, e-1, raiz); r != nil && r.Puntos == k.Puntos {
			return k.Puntos, nil
		}
	}
	if r := c.publicado(ctx, e-1, raiz); r != nil {
		res.Avisos = append(res.Avisos, fmt.Sprintf("para los puntos de la época %d uso el resumen que enseñan los puestos: sus pagos son los de la cadena, pero ya no tienen todos sus mensajes o han aparecido más", e-1))
		return r.Puntos, nil
	}
	if _, si := c.Reglas.Reabierta(e - 1); pagada && si {
		res.Avisos = append(res.Avisos, fmt.Sprintf("las cuentas de la época %d se perdieron cuando la red cambió de manos: sus puntos cuentan como 0", e-1))
		return 0, nil
	}
	return 0, fmt.Errorf("los puestos ya no tienen los mensajes de la época %d y ninguno enseña un resumen válido", e-1)
}

// sillas lee en la cadena quién ha ocupado cada puesto: de eso depende qué acuses valen. Hace falta una
// historia que llegue al menos al final de la espera de la época.
func (c *Comprobador) sillas(ctx context.Context) error {
	ahora, err := c.Cadena.Ahora(ctx)
	if err != nil {
		return fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	l, err := c.Cadena.Cambios(ctx)
	if err != nil {
		return fmt.Errorf("no puedo leer en la cadena quién ha ocupado cada puesto: %w", err)
	}
	h := make([]libro.CambioSilla, len(l))
	for i, x := range l {
		h[i] = libro.CambioSilla(x)
	}
	s, err := libro.NuevasSillas(h, ahora)
	if err != nil {
		return err
	}
	c.Reglas.PonerSillas(s)
	if n := s.Numero() - tipos.NumPuestos; n > 0 {
		c.di("Puestos que han cambiado de manos hasta ahora: %d. Cada acuse cuenta solo si quien lo firmó ocupaba el puesto a esa hora", n)
	}
	return nil
}

// Epoca baja, comprueba y rehace una época entera, y la compara con la cadena.
func (c *Comprobador) Epoca(ctx context.Context, e uint32) (*Comprobacion, error) {
	r := &Comprobacion{Epoca: e}
	if err := c.sillas(ctx); err != nil {
		return nil, err
	}
	proxima, err := c.Cadena.ProximaEpoca(ctx)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	pend, err := c.Cadena.Pendiente(ctx)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	if r.EnCadena, err = c.Cadena.Raiz(ctx, e); err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	switch {
	case r.EnCadena != [32]byte{}:
		r.Estado = CompPagada
	case pend.Hay && pend.Informe.Epoca == e:
		r.Estado, r.EnCadena = CompPendiente, pend.Informe.Raiz
	case e < proxima:
		r.Estado = CompSinInforme
	default:
		r.Estado = CompAbierta
	}
	b, err := c.bajar(ctx, e)
	if err != nil {
		return nil, err
	}
	if b.borrada {
		return nil, fmt.Errorf("los puestos ya han borrado los mensajes firmados de la época %d; solo conservan el resumen de sus cuentas", e)
	}
	r.Puesto, r.Mensajes, r.Firmas = b.puesto, len(b.por), b.firmas
	r.Avisos = append(r.Avisos, b.avisos...)
	c.di("Mensajes firmados: %d. Firmas comprobadas una a una: %d", len(b.por), b.firmas)
	az := &rondas{m: map[uint64][32]byte{}}
	antes, err := c.puntosAntes(ctx, e, az, r)
	if err != nil {
		return nil, err
	}
	pres, err := c.Cadena.Presupuesto(ctx, e)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	cargado, credito, err := c.recargas(ctx, e, r.EnCadena, b.lista(), r)
	if err != nil {
		return nil, err
	}
	igual := func(k *libro.Cuentas) bool {
		if r.Estado == CompPendiente {
			return mismo(pend.Informe, k)
		}
		return k.HayInforme() && k.Raiz == r.EnCadena
	}
	hs, err := c.historia(ctx, e, r)
	if err != nil {
		return nil, err
	}
	en := libro.Entrada{Epoca: e, Finales: b.lista(), UAnterior: antes, Presupuesto: pres, Credito: credito, Cargado: cargado}
	var k *libro.Cuentas
	for i, h := range hs { // casi siempre hay una sola
		en.Referencia = h
		x, err := c.cerrar(ctx, en, az)
		if err != nil {
			return nil, err
		}
		if i == 0 || igual(x) {
			k = x
		}
		if igual(x) {
			break
		}
	}
	if !igual(k) {
		en.Referencia = hs[0]
	}
	r.poner(k)
	if h := en.Referencia; h != nil {
		c.di("Quién repasaba sale de lo que cobró cada cuenta en la época %d", h.Epoca)
	}
	c.di("Sorteos repetidos con el azar público y cuentas rehechas: %d recibos, %d repasos pagados, %d cuentas, %d puntos", r.Recibos, r.Repasos, k.Nodos, k.Puntos)

	switch r.Estado {
	case CompAbierta:
		cuando := time.Unix(c.Reglas.CuentasDesde(e), 0).UTC().Format("02-01-2006 15:04")
		r.Detalle = fmt.Sprintf("La época %d todavía no está publicada en la cadena: no hay con qué comparar. Se cierra a partir del %s (hora UTC).", e, cuando)
		return r, nil
	case CompSinInforme:
		if r.Coincide = !k.HayInforme(); r.Coincide {
			r.Detalle = fmt.Sprintf("La época %d no se pagó y así debía ser: %s.", e, k.Motivo)
		} else {
			r.Detalle = fmt.Sprintf("La época %d se cerró sin pagar nada, pero de los trabajos firmados salen pagos para %d cuentas.", e, len(k.Pagos))
		}
		return r, nil
	}
	if r.Coincide = igual(k); !r.Coincide {
		// Puede que después de cerrar apareciera algún trabajo más: se prueba con la lista que firmaron.
		for _, u := range c.Puestos {
			var x cuerpoSobre
			var p tipos.Propuesta
			if c.json(ctx, u, fmt.Sprintf("/v1/epocas/%d/propuesta", e), &x) != nil {
				continue
			}
			if s, err := sobre.AbrirEn(x.Sobre, tipos.TPropuesta, &p); err != nil || p.Epoca != e {
				continue
			} else if _, ok := c.Reglas.Sillas().Alguna(s.Quien); !ok || p.Raiz != hex.EncodeToString(r.EnCadena[:]) {
				continue
			}
			var l []libro.Cerrado
			dentro := map[string]bool{}
			for _, id := range p.Finales {
				dentro[id] = true
				if y, hay := b.por[id]; hay {
					l = append(l, y)
				}
			}
			en.Finales = l
			k2, err := c.cerrar(ctx, en, az)
			if err != nil {
				return nil, err
			}
			if igual(k2) {
				for _, id := range c.Reglas.Lista(e, b.lista()) {
					if !dentro[id] {
						r.Olvidados = append(r.Olvidados, id)
					}
				}
				r.Coincide = true
				r.poner(k2)
				r.Avisos = append(r.Avisos, fmt.Sprintf("hay %d mensajes con seis acuses que no entraron en las cuentas publicadas: o llegaron cuando ya estaban cerradas o los dejaron fuera", len(r.Olvidados)))
				break
			}
		}
	}
	switch {
	case r.Coincide && r.Estado == CompPagada:
		r.Detalle = fmt.Sprintf("Las cuentas pagadas en la época %d son exactamente las que salen de los trabajos firmados.", e)
	case r.Coincide:
		r.Detalle = fmt.Sprintf("Las cuentas publicadas de la época %d son exactamente las que salen de los trabajos firmados. Todavía se pueden frenar hasta el %s (hora UTC).", e, time.Unix(pend.FinVentana, 0).UTC().Format("02-01-2006 15:04"))
	default:
		r.Detalle = fmt.Sprintf("Lo que hay en la cadena para la época %d NO sale de los trabajos firmados. En la cadena: raíz %s. Rehecho aquí: raíz %s.", e, corta(r.EnCadena), corta(k.Raiz))
	}
	return r, nil
}

func corta(b [32]byte) string { return "0x" + hex.EncodeToString(b[:8]) + "…" }

func (r *Comprobacion) poner(k *libro.Cuentas) {
	r.Cuentas, r.Recibos, r.Repasos = k, 0, 0
	for _, f := range k.Filas {
		if f.Tipo == tipos.TRecibo {
			r.Recibos++
		} else {
			r.Repasos++
		}
	}
}

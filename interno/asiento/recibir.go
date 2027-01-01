package asiento

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const (
	adelanto      = libro.Adelanto // ms que puede ir adelantado el reloj de otro
	maxAltasNodo  = 24             // altas futuras de un mismo ordenador
	maxRepasoNodo = 400            // repasos de un mismo ordenador en un turno

	// cambiosPorAlta: por cada alta nueva que cabe en un turno, cuántos cambios caben de ordenadores ya conocidos y sin
	// trabajo pagado. Sin tope, bastaría con apuntar muchos y que cada uno cambiara algo en cada turno.
	cambiosPorAlta = 4
)

// estadoDe traduce el código de un mensaje mal hecho a un código HTTP.
func estadoDe(codigo string) int {
	switch codigo {
	case "grande":
		return http.StatusRequestEntityTooLarge
	case "mensaje", "forma", "tipo", "version", "turno":
		return http.StatusBadRequest
	case "otra_red":
		return http.StatusConflict
	case "firma_cuenta", "firmante", "arbitro", "cuenta", "puesto":
		return http.StatusForbidden
	}
	return http.StatusUnprocessableEntity
}

func (a *Asiento) leer(s tipos.Sobre) (*libro.Objeto, error) {
	o, err := a.r.Leer(s)
	if err != nil {
		var e *libro.Error
		if errors.As(err, &e) {
			return nil, no(estadoDe(e.Codigo), e.Codigo, "%s", e.Texto)
		}
		return nil, no(http.StatusBadRequest, "mensaje", "El mensaje no se entiende.")
	}
	return o, nil
}

// Recibir guarda un objeto firmado y devuelve el acuse. llegada es cuándo terminó de llegar, aunque se
// atienda un poco después.
func (a *Asiento) Recibir(ctx context.Context, s tipos.Sobre, llegada time.Time) (tipos.Sobre, error) {
	var r tipos.Sobre
	err := a.cuar.con(huellaDe(s), a.reg, func() (err error) {
		r, err = a.recibir(ctx, s, llegada)
		return err
	})
	return r, err
}

func (a *Asiento) recibir(ctx context.Context, s tipos.Sobre, llegada time.Time) (tipos.Sobre, error) {
	var nada tipos.Sobre
	o, err := a.leer(s)
	if err != nil {
		return nada, err
	}
	// Repetir un envío siempre da el mismo acuse, también fuera de plazo.
	if g, err := a.alm.registro(o.ID); err == nil {
		if v := g.de(a.yo); v != nil && a.alm.cuenta(g.O, *v) {
			return a.alm.acuse(g.O, *v), nil
		}
	} else if !errors.Is(err, errNoEsta) {
		return nada, a.averiado(err)
	}
	ms := llegada.UnixMilli()
	if err := a.puedeFirmar(ms); err != nil {
		return nada, err
	}
	if limite, _ := a.r.Plazo(o); !a.r.ATiempo(o, ms) {
		return nada, no(http.StatusConflict, "tarde", "Ha llegado %s tarde: ya no cuenta para ese turno.", (time.Duration(ms-limite) * time.Millisecond).Round(100*time.Millisecond))
	}
	if a.alm.ocupada(o.Clave, o.ID) {
		return nada, errOtro
	}
	if o.Tipo == tipos.TVale { // hasta que quede guardado: si no, muchos a la vez pasarían todos la misma comprobación
		defer a.pagando.tomar(o.Quien)()
	}
	epoca, suyo, err := a.admisible(ctx, o, ms, ocupa(s))
	if err != nil {
		return nada, err
	}
	if err := a.hayDisco(false); err != nil {
		return nada, err
	}
	nuevo, err := a.acusar(o, ms)
	if err != nil {
		return nada, a.averiado(err)
	}
	vale, primera, err := a.alm.guardarMio(o, s, nuevo, epoca, a.ahora().UnixMilli(), suyo)
	switch {
	case errors.Is(err, errRepetido):
		return nada, errOtro
	case errors.Is(err, errNoCuenta) && ms < a.r.Comienzo(o):
		return nada, no(http.StatusConflict, "pronto", "Eso todavía no puede existir: mira el reloj de tu ordenador.")
	case errors.Is(err, errNoCuenta): // se acaba de saber que el puesto es de otro
		return nada, no(http.StatusConflict, "silla", "Este puesto lo ocupa ahora otra cuenta.")
	case err != nil:
		return nada, a.averiado(err)
	}
	if o.Tipo == tipos.TRecibo {
		a.repasos.tocar(o.Turno)
	}
	if primera {
		a.nuevoFinal(o)
	}
	return a.alm.acuse(o, vale), nil
}

var errOtro = no(http.StatusConflict, "repetido", "Ya se ha dado acuse a otro mensaje distinto para lo mismo: solo cuenta el primero.")

func (a *Asiento) averiado(err error) error {
	a.problema("disco", "fallo al leer o escribir los datos del puesto", err)
	return no(http.StatusServiceUnavailable, "disco", "Este puesto tiene un problema con su disco.").en(30 * time.Second)
}

// acusar firma «lo guardo y llegó a esta hora».
func (a *Asiento) acusar(o *libro.Objeto, ms int64) (acuseG, error) {
	s, err := sobre.Cerrar(a.c.Clave, tipos.TAcuse, tipos.Acuse{V: 1, Red: a.r.TextoRed(), T: o.Tipo, ID: o.ID, Ms: ms})
	if err != nil {
		return acuseG{}, err
	}
	return a.alm.guardable(libro.Acuse{Puesto: a.yo, Quien: a.dir, Ms: ms, S: s})
}

func (a *Asiento) nuevoFinal(o *libro.Objeto) {
	if (o.Tipo == tipos.TArbitraje || o.Tipo == tipos.TRecibo) && a.arb != nil {
		a.arb.oir(o)
	}
	if o.Tipo == tipos.TNodo {
		a.altasMu.Lock()
		a.altas.Poner(o)
		a.altasMu.Unlock()
		a.altasV.Add(1)
	}
}

// conocido dice si un ordenador tiene alguna alta final aquí.
func (a *Asiento) conocido(n common.Address) bool {
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	return a.altas.Conoce(n)
}

// cuotas cuenta mensajes o bytes por turno para que nadie llene el disco con identidades inventadas.
type cuotas struct {
	mu    sync.Mutex
	turno uint64
	n     map[string]int64
}

func (c *cuotas) deja(turno uint64, clave string, n, max int64) bool {
	if max <= 0 {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turno != turno || c.n == nil {
		c.turno, c.n = turno, map[string]int64{}
	}
	if c.n[clave]+n > max {
		return false
	}
	c.n[clave] += n
	return true
}

// --- El reparto del sitio de los nuevos ---
//
// Una sola persona se inventa los ordenadores que quiera, pero no las redes de internet desde las que llama. Con el sitio entero para quien llega antes, 280 ordenadores inventados y cinco peticiones por segundo dejaban fuera
// a todos los demás. Mientras sobra sitio no se mira quién lo usa: cabe un barrio entero que salga por la misma dirección. Cuando va escaso, cada red coge un trozo pequeño.
//
// De la red solo se sabe una marca, distinta en cada puerta. Una persona junta como mucho ocho: las tres puertas de red.json y los puestos mismos, por IPv4 y por IPv6.

const (
	libreDeNuevos = 4  // del disco de cada turno, la parte que se lleva quien llegue antes: una de cada cuatro
	discoPorRed   = 32 // y lo que coge cada red cuando esa se ha acabado
	ritmoPorRed   = 16 // de los trabajos que se pueden coger en cada turno sin que se acabe la semana, y de las altas de cada DIA
)

// cuota es algo que se gasta. Hasta libre, lo gasta cualquiera; desde ahí y hasta max, cada red solo hasta porRed. max 0 = sin tope.
type cuota struct {
	clave                 string
	n, max, libre, porRed int64
}

// van es lo que se lleva gastado de algo en un turno.
func (c *cuotas) van(turno uint64, clave string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turno != turno {
		return 0
	}
	return c.n[clave]
}

// mira dice lo mismo que reparte, sin gastar nada.
func (c *cuotas) mira(turno uint64, de string, l ...cuota) (falta int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, x := range l {
		if x.max > 0 && c.turno == turno && (c.n[x.clave]+x.n > x.max || de != "" && c.n[x.clave]+x.n > x.libre && c.n[x.clave+"|"+de]+x.n > x.porRed) {
			return i
		}
	}
	return -1
}

// reparte gasta de varias a la vez, o de ninguna. de es la red de quien lo pide; vacía, no se sabe y solo cuenta el tope de todos. falta es la primera que no deja, o -1.
func (c *cuotas) reparte(turno uint64, de string, l ...cuota) (falta int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turno != turno || c.n == nil {
		c.turno, c.n = turno, map[string]int64{}
	}
	for i, x := range l {
		if x.max <= 0 {
			continue
		}
		van := c.n[x.clave] + x.n
		if van > x.max || de != "" && van > x.libre && c.n[x.clave+"|"+de]+x.n > x.porRed {
			return i
		}
	}
	for _, x := range l {
		if x.max <= 0 {
			continue
		}
		c.n[x.clave] += x.n
		if de != "" && c.n[x.clave] > x.libre {
			c.n[x.clave+"|"+de] += x.n
		}
	}
	return -1
}

// conHistoria dice si esa cuenta ya tiene trabajo pagado y contado para la época de un turno. sabe es false si
// este puesto todavía no lo puede saber.
func (a *Asiento) conHistoria(cuenta common.Address, turno uint64) (si, sabe bool) {
	e, _ := a.r.EpocaDeTurno(turno)
	h, sabe := a.historiaSabida(e)
	return sabe && h.Tiene(cuenta), sabe
}

// yaTrabaja dice si hay que hacerle sitio: tiene trabajo pagado según la historia de esa época o, si aún no se sabe, según
// cualquier otra que conozca este puesto. Quién repasa lo decide solo la de su época.
func (a *Asiento) yaTrabaja(cuenta common.Address, turno uint64) bool {
	if si, sabe := a.conHistoria(cuenta, turno); sabe {
		return si
	}
	a.historias.mu.Lock()
	defer a.historias.mu.Unlock()
	for _, x := range a.historias.m {
		if x.h.Tiene(cuenta) {
			return true
		}
	}
	return false
}

// cuentaDe un ordenador en un turno, según las altas que conoce este puesto.
func (a *Asiento) cuentaDe(nodo common.Address, turno uint64) (c common.Address, hay bool) {
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	if o := a.altas.En(nodo, turno); o != nil {
		return o.Alta.Cuenta, true
	}
	return c, false
}

// cuentasDe son las cuentas de las que puede ser un ordenador en un turno: la de su alta de entonces o, si ninguna de las que conoce este puesto ha empezado, las de todas. Con un alta para dentro de una semana, quien no
// había cobrado nunca se saltaba la regla de quién repasa y llenaba el disco en unas horas.
func (a *Asiento) cuentasDe(nodo common.Address, turno uint64) (l []common.Address) {
	if c, hay := a.cuentaDe(nodo, turno); hay {
		return []common.Address{c}
	}
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	for _, o := range a.altas.De(nodo) {
		l = append(l, o.Alta.Cuenta)
	}
	return l
}

// admisible decide si se guarda algo que está bien firmado y a tiempo. Solo dice que no cuando es
// seguro que no valdrá, o cuando alguien pide demasiado. Lo dudoso se guarda: deciden las cuentas.
//
// Dice también a qué cuenta se le apunta lo que ocupa: la suya, si ya tiene trabajo pagado y le cabe en su sitio, o ninguna.
func (a *Asiento) admisible(ctx context.Context, o *libro.Objeto, ms int64, bytes int64) (epoca uint32, suyo common.Address, err error) {
	epoca, err = a.admite(ctx, o, ms, bytes, &suyo)
	return epoca, suyo, err
}

func (a *Asiento) admite(ctx context.Context, o *libro.Objeto, ms int64, bytes int64, suyo *common.Address) (uint32, error) {
	actual := a.r.TurnoEn(ms / 1000)
	epoca, empezada := a.r.EpocaDeTurno(o.Turno)
	de, _ := ctx.Value(deQuien{}).(string)
	switch o.Tipo {
	case tipos.TNodo:
		if !a.c.Red.Admite(texto(o.Alta.Cuenta)) {
			return 0, no(http.StatusForbidden, "cerrada", "Esta es una prueba cerrada del proyecto: solo entran unas pocas cuentas nuestras.")
		}
		if o.Turno > actual+a.r.AntelacionAlta() {
			return 0, no(http.StatusUnprocessableEntity, "lejos", "El alta empieza dentro de demasiado tiempo.")
		}
		futuras := 0
		a.altasMu.RLock()
		conocido := a.altas.Conoce(o.Quien)
		for _, x := range a.altas.De(o.Quien) {
			if x.Turno > actual {
				futuras++
			}
		}
		a.altasMu.RUnlock()
		if futuras >= maxAltasNodo {
			return 0, no(http.StatusTooManyRequests, "muchas", "Ese ordenador ha pedido demasiados cambios seguidos.").en(time.Minute)
		}
		dia := uint64(ms / 1000 / a.c.Red.Perfil.Dia)
		hoy, suyas := a.altasDeHoy(), a.altasDeCuenta(o.Alta.Cuenta, o.Turno)
		trabaja := len(suyas) > 0 && a.porDia.mira(dia, "", suyas...) < 0 // con su propio sitio, si aún le queda hoy
		que, tope := "altas", a.topeAltas(trabaja)
		if conocido { // encender, apagar o cambiar de cuenta: también se guarda para siempre
			que, tope = "cambios de alta", tope*cambiosPorAlta
		}
		if trabaja {
			que += " de quien ya trabaja"
		} else if err := a.hayDisco(true); err != nil {
			return 0, err
		}
		// Se guardan siempre, así que lo que se reparte es el sitio de cada DIA: una sola persona no puede acabar con él, ni en semanas.
		if !trabaja && a.porDia.mira(dia, de, hoy) >= 0 {
			return 0, no(http.StatusTooManyRequests, "lleno", "Desde tu red de internet se han apuntado hoy muchos ordenadores nuevos, y no sobra sitio. Prueba mañana.").en(time.Hour)
		}
		if !a.cuotas.deja(actual, que, 1, tope) {
			return 0, no(http.StatusTooManyRequests, "lleno", "Se están dando de alta demasiados ordenadores a la vez. Prueba dentro de un rato.").en(5 * time.Minute)
		}
		if trabaja { // solo las que entran
			a.porDia.reparte(dia, "", suyas...)
		} else {
			a.porDia.reparte(dia, de, hoy)
		}
		return epoca, nil

	case tipos.TRecibo:
		if ms < a.r.InicioTurno(o.Turno)*1000-adelanto {
			return 0, no(http.StatusConflict, "pronto", "Ese turno todavía no ha empezado.")
		}
		if !empezada {
			return 0, no(http.StatusConflict, "sin_empezar", "La red todavía no ha empezado a contar trabajo.")
		}
		if m := a.r.Defecto(o); m != "" {
			if o.Recibo.Malo == "" && !a.c.Vigencias.Segura(o.Turno) {
				return 0, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no sabe seguro con qué modelo se trabaja en ese turno.").en(time.Minute)
			}
			return 0, no(http.StatusUnprocessableEntity, "no_vale", "El recibo no vale: %s.", m)
		}
		if err := a.deDesconocido(actual, de, o.Quien); err != nil {
			return 0, err
		}
		c, fin := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer fin()
		if az, err := a.azarDe(c, a.r.RondaTareas(o.Turno)); err == nil {
			if !a.r.TocabaHacer(o, az) {
				return 0, no(http.StatusUnprocessableEntity, "ejercicio", "Las tareas no son las que le tocaban.")
			}
		}
		// Lo último, para que lo que no vale no gaste sitio: quien aún no tiene trabajo pagado, o ya ha gastado el suyo, comparte un tope.
		if cuenta, _ := a.cuentaDe(o.Quien, o.Turno); a.sitioPropio(cuenta, o.Turno, actual, bytes) {
			*suyo = cuenta
		} else if err := a.sitioNuevos(actual, o.Turno, de, bytes); err != nil {
			return 0, err
		}
		return epoca, nil

	case tipos.TDictamen:
		if ms < azar.Instante(a.r.RondaRepaso(o.Turno))*1000-adelanto {
			return 0, no(http.StatusConflict, "pronto", "Todavía no se ha sorteado quién repasa ese turno.")
		}
		if !empezada {
			return 0, no(http.StatusConflict, "sin_empezar", "La red todavía no ha empezado a contar trabajo.")
		}
		if err := a.deDesconocido(actual, de, o.Quien); err != nil {
			return 0, err
		}
		cuentas := a.cuentasDe(o.Quien, o.Turno+1)
		con := slices.ContainsFunc(cuentas, func(c common.Address) bool { return a.yaTrabaja(c, o.Turno) })
		if _, sabe := a.conHistoria(common.Address{}, o.Turno); sabe && len(cuentas) > 0 && !con {
			return 0, no(http.StatusForbidden, "sin_historia", "Repasa quien ya tiene trabajo pagado de épocas anteriores: a ese ordenador no le tocaba.")
		}
		if !a.cuotas.deja(actual, "repasos"+string(o.Quien[:]), 1, maxRepasoNodo) {
			return 0, no(http.StatusTooManyRequests, "muchos", "Ese ordenador ha entregado demasiados repasos en este turno.").en(time.Minute)
		}
		if g, err := a.alm.registro(o.Dictamen.Recibo); err == nil {
			if r := g.O; r.Tipo != tipos.TRecibo || r.Turno != o.Turno || r.Quien == o.Quien {
				return 0, no(http.StatusUnprocessableEntity, "recibo", "El repaso no cuadra con el recibo del que habla.")
			}
		}
		// Si no se sabe de quién es, no ha cobrado nunca o ya ha gastado su sitio, comparte el de los nuevos.
		if i := slices.IndexFunc(cuentas, func(c common.Address) bool { return a.sitioPropio(c, o.Turno, actual, bytes) }); i >= 0 {
			*suyo = cuentas[i]
		} else if err := a.sitioNuevos(actual, o.Turno, de, bytes); err != nil {
			return 0, err
		}
		return epoca, nil

	case tipos.TArbitraje:
		if !empezada {
			return 0, no(http.StatusConflict, "sin_empezar", "La red todavía no ha empezado a contar trabajo.")
		}
		if o.Dictamen.Puesto > 0 { // un puesto lo puede llegar a ocupar cualquiera: que no llene el disco
			if !a.r.Arbitra(o, ms/1000) {
				return 0, no(http.StatusForbidden, "arbitro", "Quien firma ese arbitraje no ocupa el puesto %d.", o.Dictamen.Puesto)
			}
			if g, err := a.alm.registro(o.Dictamen.Recibo); err != nil || !g.Final || g.O.Tipo != tipos.TRecibo || g.O.Turno != o.Turno {
				return 0, no(http.StatusConflict, "sin_recibo", "Este puesto no tiene todavía el trabajo del que habla.").en(5 * time.Second)
			}
			if !a.cuotas.deja(actual, "arbitra"+string(o.Quien[:]), 1, maxRepasoNodo) {
				return 0, no(http.StatusTooManyRequests, "muchos", "Ese puesto ha entregado demasiados arbitrajes en este turno.").en(time.Minute)
			}
		}
		return epoca, nil

	case tipos.TVale:
		if ms < a.r.InicioTurno(o.Turno)*1000-adelanto {
			return 0, no(http.StatusConflict, "pronto", "Ese turno todavía no ha empezado.")
		}
		if !empezada {
			return 0, no(http.StatusConflict, "sin_empezar", "La red todavía no ha empezado.")
		}
		return epoca, a.conCredito(ctx, o)
	}
	return 0, no(http.StatusBadRequest, "tipo", "Los puestos no guardan mensajes de este tipo.")
}

// deDesconocido: lo de un ordenador del que este puesto no conoce ningún alta se guarda, por si llega después. Pero poco, y sin gastar el último sitio del disco.
func (a *Asiento) deDesconocido(actual uint64, de string, nodo common.Address) error {
	if a.conocido(nodo) {
		return nil
	}
	if err := a.hayDisco(true); err != nil {
		return err
	}
	if n := int64(a.l.Desconocido); a.cuotas.reparte(actual, de, cuota{"desconocidos", 1, n, n / libreDeNuevos, max(1, n/ritmoPorRed)}) >= 0 {
		return no(http.StatusTooManyRequests, "sin_alta", "Este puesto no conoce el alta de ese ordenador.").en(time.Minute)
	}
	return nil
}

// conCredito comprueba que quien firma un vale tiene recargado bastante para pagarlo, contando los
// vales que este puesto ya le ha aceptado.
func (a *Asiento) conCredito(ctx context.Context, o *libro.Objeto) error {
	if a.c.Cadena == nil {
		return no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no puede comprobar tu saldo ahora.")
	}
	debe := new(big.Int).Add(a.alm.usadoAntes(o.Quien, 1<<32-1), a.alm.valesPendientes(o.Quien))
	debe.Add(debe, new(big.Int).Mul(big.NewInt(o.Vale.Fichas), libro.WeiPorFicha))
	if de, _ := ctx.Value(deQuien{}).(string); !a.deVales.deja(de) {
		if debe.Cmp(a.alm.cargadoVisto(o.Quien, math.MaxInt64)) <= 0 { // lo recargado solo crece: con lo que ya se vio aquí, basta
			return nil
		}
		return no(http.StatusTooManyRequests, "espera", "Este puesto está comprobando demasiados saldos a la vez.").en(5 * time.Second)
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	cargado, err := a.c.Cadena.Cargado(c, o.Quien)
	if err != nil {
		return no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no puede comprobar tu saldo ahora.").en(10 * time.Second)
	}
	if debe.Cmp(cargado) > 0 {
		return no(http.StatusPaymentRequired, "sin_saldo", "Esa cuenta no tiene recargado bastante para pagar esa respuesta.")
	}
	// Se recuerda lo leído y cuándo: quien proponga las cuentas no podrá decir que había recargado menos.
	if err := a.alm.verCargado(o.Quien, a.ahora().UnixMilli(), cargado); err != nil {
		return a.averiado(err)
	}
	return nil
}

// GuardarFinal guarda un objeto con los acuses de otros puestos. deFuera es false cuando se copia de
// otro puesto: eso se puede hacer también fuera del plazo de entrega.
func (a *Asiento) GuardarFinal(ctx context.Context, f tipos.Final, deFuera bool) (acuses int, err error) {
	return a.guardarCompleto(ctx, enlace.FinalCompleto{Final: f}, deFuera)
}

// guardarCompleto es lo mismo cuando puede venir también el objeto. Sirve de todos modos para que un puesto
// nuevo tenga lo que nadie más le puede enseñar.
func (a *Asiento) guardarCompleto(ctx context.Context, f enlace.FinalCompleto, deFuera bool) (acuses int, err error) {
	if !libro.EsID(f.ID) || letraTipo[f.T] == 0 {
		return 0, no(http.StatusBadRequest, "id", "Ese final no dice bien de qué objeto habla.")
	}
	if len(f.Acuses) > 2*tipos.NumPuestos {
		return 0, no(http.StatusBadRequest, "acuses", "Trae demasiados acuses.")
	}
	err = a.cuar.con(f.ID, a.reg, func() (err error) {
		acuses, err = a.guardarFinal(ctx, f.Final, f.Sobre, deFuera)
		return err
	})
	return acuses, err
}

// guardarPieza es lo mismo cuando el objeto viene junto a sus acuses.
func (a *Asiento) guardarPieza(ctx context.Context, p libro.Pieza) (acuses int, err error) {
	if !libro.EsID(p.Final.ID) || letraTipo[p.Final.T] == 0 || len(p.Final.Acuses) > 2*tipos.NumPuestos {
		return 0, no(http.StatusBadRequest, "id", "Esa pieza no está bien hecha.")
	}
	err = a.cuar.con(p.Final.ID, a.reg, func() (err error) {
		acuses, err = a.guardarFinal(ctx, p.Final, &p.Sobre, false)
		return err
	})
	return acuses, err
}

func (a *Asiento) guardarFinal(ctx context.Context, f tipos.Final, trae *tipos.Sobre, deFuera bool) (int, error) {
	g, err := a.alm.registro(f.ID)
	if err != nil && !errors.Is(err, errNoEsta) {
		return 0, a.averiado(err)
	}
	if g != nil && g.O.Tipo != f.T {
		return 0, no(http.StatusBadRequest, "tipo", "Ese objeto es de otro tipo.")
	}
	sabidos := map[string]bool{}
	if g != nil {
		for _, s := range a.alm.final(g).Acuses {
			sabidos[s.C+s.F] = true
		}
	}
	var nuevos []acuseG
	var firman []int
	for _, s := range f.Acuses {
		if sabidos[s.C+s.F] {
			continue
		}
		// Uno malo no estropea los demás: quien entrega puede no saber aún que un puesto ha cambiado de manos.
		x, err := a.r.LeerAcuse(s)
		if err != nil || x.ID != f.ID || x.Tipo != f.T {
			continue
		}
		p, err := a.alm.guardable(x)
		if err != nil {
			continue
		}
		nuevos, firman = append(nuevos, p), append(firman, x.Puesto)
	}
	if g != nil && len(nuevos) == 0 {
		if !g.Final {
			return len(g.Acuses), errPocos
		}
		return len(g.Acuses), nil
	}
	var o *libro.Objeto
	var s tipos.Sobre
	if g != nil {
		o = g.O
	} else {
		if len(nuevos) < tipos.Quorum {
			return 0, errPocos
		}
		if trae != nil {
			s = *trae
			if o, err = a.leer(s); err == nil && (o.ID != f.ID || o.Tipo != f.T) {
				err = errors.New("el objeto no es el de los acuses")
			}
		} else {
			s, o, err = a.traer(ctx, f.ID, f.T, firman)
		}
		var z *Rechazo
		if errors.As(err, &z) && z.Codigo == codPronto {
			return 0, err
		}
		if err != nil {
			return 0, no(http.StatusConflict, "sin_objeto", "Este puesto no tiene ese objeto y no consigue copiarlo de otro.").en(5 * time.Second)
		}
	}
	if deFuera {
		ms := a.ahora().UnixMilli()
		e, ok := a.r.EpocaDe(o)
		if ok && ms > a.r.EntregaHasta(e)*1000 {
			return 0, no(http.StatusConflict, "tarde", "Ya no se admiten entregas de esa época.")
		}
		// Tras un cambio de manos se admite todo otra vez, pero de lo ya pagado solo hace falta lo que no esté aquí.
		if ok && o.Tipo != tipos.TNodo && a.sobra(e) {
			return 0, no(http.StatusConflict, "tarde", "Esa época ya está pagada y aquí está todo lo suyo: no hace falta.")
		}
	}
	// Se comprueba antes de escribir: no se guardan objetos ajenos que no llegan a ser finales.
	if g == nil {
		x := registro{O: o}
		a.alm.poner(&x, nuevos)
		if _, ok := a.r.MsFinal(o, a.alm.acuses(&x)); !ok {
			return 0, errPocos
		}
	}
	if g != nil {
		o = nil // ya está guardado
	} else if o.Tipo == tipos.TVale { // lo aceptaron seis: se guarda aunque pase del crédito, y cuenta para los siguientes
		defer a.pagando.tomar(o.Quien)()
	}
	r, primera, err := a.alm.juntar(f.ID, o, s, nuevos, a.ahora().UnixMilli())
	if err != nil {
		return 0, a.averiado(err)
	}
	if primera {
		a.nuevoFinal(r.O)
	}
	if !r.Final {
		return len(r.Acuses), errPocos
	}
	a.compararRelojes(r)
	return len(r.Acuses), nil
}

// desfases compara a qué hora llegó lo mismo aquí y a los demás puestos.
type desfases struct {
	mu sync.Mutex
	l  []int64
}

// compararRelojes usa los acuses de un mismo objeto para saber si este reloj va desviado. Solo avisa:
// el reloj lo corrige el sistema, nunca los mensajes de otros.
func (a *Asiento) compararRelojes(g *registro) {
	var otros []int64
	var mio int64
	for _, x := range g.Acuses {
		if x.P == a.yo {
			mio = x.Ms
		} else {
			otros = append(otros, x.Ms)
		}
	}
	if mio == 0 || len(otros) < tipos.Quorum-1 {
		return
	}
	slices.Sort(otros)
	a.relojes.mu.Lock()
	defer a.relojes.mu.Unlock()
	if a.relojes.l = append(a.relojes.l, mio-otros[len(otros)/2]); len(a.relojes.l) < 31 {
		return
	}
	l := a.relojes.l
	a.relojes.l = nil
	slices.Sort(l)
	switch d := l[len(l)/2]; {
	case d > 1500:
		a.problema("reloj", fmt.Sprintf("el reloj de este servidor va unos %.1f s adelantado respecto a los demás puestos", float64(d)/1000), nil)
	case d < -1500:
		a.problema("reloj", fmt.Sprintf("el reloj de este servidor va unos %.1f s atrasado respecto a los demás puestos", float64(-d)/1000), nil)
	default:
		a.resuelto("reloj")
	}
}

var errPocos = no(http.StatusUnprocessableEntity, "acuses", "Faltan acuses: hacen falta los de 6 puestos distintos y a tiempo.")

// traer copia un objeto de otro puesto y lo comprueba entero.
func (a *Asiento) traer(ctx context.Context, id, tipo string, primero []int) (tipos.Sobre, *libro.Objeto, error) {
	orden := make([]int, 0, tipos.NumPuestos)
	visto := [tipos.NumPuestos]bool{}
	for _, l := range [][]int{primero, {0, 1, 2, 3, 4, 5, 6, 7, 8}} {
		for _, i := range l {
			if i != a.yo && !visto[i] {
				visto[i] = true
				orden = append(orden, i)
			}
		}
	}
	err := errors.New("ningún puesto lo tiene")
	var z *Rechazo
	for _, i := range orden {
		if ctx.Err() != nil {
			return tipos.Sobre{}, nil, ctx.Err()
		}
		var s tipos.Sobre
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		e := a.pedir(c, i, http.MethodGet, "/v1/objetos/"+id, nil, &s, maxSobre)
		fin()
		if errors.As(e, &z) && z.Codigo == codPronto {
			return s, nil, e // los demás dirán lo mismo
		}
		if e != nil {
			err = e
			continue
		}
		o, e := a.leer(s)
		if e != nil || o.ID != id || o.Tipo != tipo {
			err = fmt.Errorf("el puesto %d dio otro objeto", i+1)
			continue
		}
		return s, o, nil
	}
	return tipos.Sobre{}, nil, err
}

// --- Disco ---

type discoVisto struct {
	cuando atomic.Int64
	poco   atomic.Bool   // para todos
	justo  atomic.Bool   // para quien no tiene trabajo pagado
	libre  atomic.Int64  // bytes; 0 = no se sabe
	mio    atomic.Int64  // lo que ocupa ya este puesto
	lleno  atomic.Uint64 // el último turno en el que se rechazó trabajo de ordenadores nuevos porque no cabe en este disco; 0 = ninguno
	muchos atomic.Uint64 // lo mismo, porque no caben en las cuentas de la semana
}

// diasDeNuevos son los DIA que tiene que durar, como poco, el disco de un servidor aunque una avalancha de ordenadores nuevos entregue todo lo que se les deja.
const diasDeNuevos = 20

// porGuardado es lo que ocupa en el disco un mensaje además de su cuerpo: su ficha, los acuses de los nueve puestos y su sitio en las listas. Sin contarlo, los más pequeños ocupaban nueve veces lo que decía el tope.
const porGuardado = 4000

// sitioNuevos le hace sitio en este turno a un mensaje de quien no se sabe que tenga trabajo pagado.
func (a *Asiento) sitioNuevos(actual, turno uint64, de string, bytes int64) error {
	if err := a.hayDisco(true); err != nil {
		return err
	}
	t := a.topeNuevos()
	switch a.cuotas.reparte(actual, de, a.trabajosDeAhora(turno), cuota{"sin historia", bytes, t, t / libreDeNuevos, t / discoPorRed}) {
	case -1:
		return nil
	case 0:
		a.disco.muchos.Store(actual)
		a.problema("muchos_trabajos", "llegan más trabajos de los que caben en las cuentas de una semana con la memoria de este servidor, y se rechaza parte. Si es gente de verdad, hace falta más memoria", nil)
	default:
		if t < a.l.SinHistoria {
			a.disco.lleno.Store(actual)
			a.problema("avalancha", "llega más trabajo de ordenadores nuevos del que cabe en el disco de este servidor, y se rechaza parte. Si es gente de verdad, hace falta un disco mayor", nil)
		}
	}
	return no(http.StatusTooManyRequests, "lleno", "En este turno han entregado trabajo demasiados ordenadores nuevos a la vez.").en(time.Minute)
}

const (
	memoriaPorAlta = 700 // bytes que ocupa cada una en cada puesto, contando lo que la memoria tiene de más: 469 medidos el 31-12-2026
	diasDeAltas    = 40  // los DIA en los que se reparte el sitio que queda cuando ya ocupan su parte
	altasDeSobra   = 8   // cuántas veces más se cogen de quien ya tiene trabajo pagado
)

// topeAltas son las altas nuevas que se cogen en un turno: las normales hasta que entre todas ocupan su parte de la memoria del servidor, un dieciseisavo, y desde ahí cada vez menos, sin pasar nunca del doble. Para quien
// ya tiene trabajo pagado hay sitio aparte, con una parte el doble de grande: lo que llene gente nueva no le frena. Las altas se guardan siempre y se cargan enteras al arrancar: con el tope normal, unos pocos mensajes
// por segundo llenaban en un día la memoria de un servidor de 1 GB con tres puestos, y ya no se volvía a levantar.
func (a *Asiento) topeAltas(trabaja bool) int64 {
	normal, parte := int64(a.l.AltasTurno), a.c.Memoria/16
	if trabaja {
		normal, parte = normal*altasDeSobra, parte*2
	}
	if normal <= 0 || parte <= 0 {
		return normal // sin tope, o sin saber la memoria que hay
	}
	a.altasMu.RLock()
	n := int64(a.altas.Cuantas())
	a.altasMu.RUnlock()
	a.vecMu.Lock()
	puestos := int64(1 + len(a.vecinos)) // los de este servidor comparten la memoria, y cada uno tiene las suyas
	a.vecMu.Unlock()
	cada := memoriaPorAlta * puestos
	if n*cada < parte {
		if !trabaja {
			a.resuelto("muchas_altas")
		}
		return normal
	}
	a.problema("muchas_altas", "las altas de ordenadores ya ocupan su parte de la memoria de este servidor: las nuevas entran despacio. Si es gente de verdad, hace falta más memoria", nil)
	turnos := max(1, diasDeAltas*a.c.Red.Perfil.Dia/(int64(a.c.Red.Perfil.RondasTurno)*azar.Periodo))
	return min(normal, max(1, (2*parte-n*cada)/cada/(turnos*(1+cambiosPorAlta)))) // 1 y no 0, que sería no poner tope
}

// altasDeCuenta son las que puede gastar cada DIA una cuenta que ya ha cobrado, y las de todas esas cuentas juntas: cada vez que enciende o apaga un ordenador gasta una. Con tope, porque una cuenta puede aceptar todos los
// ordenadores que quiera. Vacío = no ha cobrado.
func (a *Asiento) altasDeCuenta(cuenta common.Address, turno uint64) []cuota {
	suyos, todos := a.puntosPagados(cuenta, turno)
	if suyos <= 0 || todos <= 0 {
		return nil
	}
	n, m := int64(1<<40), int64(1<<40) // si no se sabe la memoria, solo cuenta el tope de cada turno
	if a.c.Memoria > 0 {
		m = max(pocasAltas, a.c.Memoria/4/(memoriaPorAlta*a.puestosAqui())/diasDeAltas) // a este paso, lo que cabe de quien ya ha cobrado dura cuarenta días: ver topeAltas
		n = max(pocasAltas, reservado(deTodas*m, suyos, todos))
	}
	return []cuota{{"altas de " + string(cuenta[:]), 1, n, n, n}, {"altas de quien ya ha cobrado", 1, m, m, m}}
}

// pocasAltas son las que puede gastar cualquiera de esas cuentas en un DIA, por pocos puntos que tenga.
const pocasAltas = 16

// altasDeHoy reparte las de un DIA entre las redes: a este paso, las que caben en la memoria durarían diasDeAltas. Hasta la mitad cabe quien sea; desde ahí, cada red unas cuantas.
func (a *Asiento) altasDeHoy() cuota {
	paso := int64(a.l.AltasTurno) // si no se sabe la memoria, las de un turno
	if parte := a.c.Memoria / 16; parte > 0 {
		a.altasMu.RLock()
		n := int64(a.altas.Cuantas())
		a.altasMu.RUnlock()
		a.vecMu.Lock()
		puestos := int64(1 + len(a.vecinos))
		a.vecMu.Unlock()
		paso = max(0, 2*parte/(memoriaPorAlta*puestos)-n) / diasDeAltas
	}
	return cuota{"altas", 1, 1 << 40, paso / 2, max(8, paso/(2*ritmoPorRed))}
}

// altasQueCaben se cargan como mucho al arrancar: las que ocupan la mitad de la memoria con tres puestos en el servidor. 0 = no se sabe. Con los topes de arriba no se llega nunca; es por si el servidor se
// cambia por uno más pequeño: vale más un puesto que contesta y no firma cuentas que un servidor que no arranca.
func (a *Asiento) altasQueCaben() int {
	return int(a.c.Memoria / 2 / (memoriaPorAlta * tipos.NumPuestos / 3))
}

// cargarAltas las lee del disco, sin las que ya no hacen falta para ninguna época que siga aquí.
func (a *Asiento) cargarAltas() error {
	altas, fuera, err := a.alm.leerAltas(a.altasQueCaben(), a.altasDesde())
	if err != nil {
		return err
	}
	a.altasMu.Lock()
	a.altas, a.altasFuera = altas, fuera
	a.altasMu.Unlock()
	a.altasV.Add(1)
	a.faltanAltas()
	return nil
}

// altasDesde es el primer turno de la primera época cuyos mensajes no se han borrado: nadie pide ya las altas que dejaron de valer antes.
func (a *Asiento) altasDesde() uint64 {
	e := uint32(0)
	for ; ; e++ {
		if s, hay, err := a.alm.epoca(e); err != nil || !hay || !s.Borrada {
			break
		}
	}
	desde, _ := a.r.Turnos(e)
	return desde
}

// faltanAltas dice si alguna no cupo al arrancar. Así no se firman cuentas ni se frenan las de otros: saldrían mal, y a alguien no se le pagaría.
func (a *Asiento) faltanAltas() bool {
	a.altasMu.RLock()
	n := a.altasFuera
	a.altasMu.RUnlock()
	if n > 0 {
		a.problema("altas_fuera", fmt.Sprintf("a este servidor le falta memoria: no caben %d altas de ordenadores. Sigue contestando, pero no firma cuentas hasta que tenga más", n), nil)
	}
	return n > 0
}

// memoriaPorTrabajo son los bytes que hacen falta por cada trabajo, repaso o arbitraje de una semana en un servidor con tres puestos que firman a la vez. Medido el 31-12-2026: 598 MB con 42.336, y 1.839 con 127.008.
const memoriaPorTrabajo = 24 << 10

// topeTrabajos son los trabajos que se cogen en un turno, entre todos, de quienes todavía no tienen trabajo pagado: cada día, como mucho, los que faltan para llenar las cuentas de esa semana, que hay que tener enteras en
// la memoria. Pasarse no era solo cosa de tramposos: un servidor al que le llegaba más gente de la que aguanta se caía al hacer las cuentas, arrancaba, las volvía a hacer y se volvía a caer. 0 = no se sabe la memoria.
//
// Antes se quita lo que falta por llegar de quien ya lo tiene: así la gente nueva no llena la memoria antes que él.
func (a *Asiento) topeTrabajos(epoca uint32, actual uint64) int64 {
	n, sabe := a.faltanTrabajos(epoca, actual)
	if !sabe {
		return 0
	}
	return max(1, n/max(1, a.c.Red.Perfil.Dia/(int64(a.c.Red.Perfil.RondasTurno)*azar.Periodo)))
}

// faltanTrabajos son los que faltan para llenar las cuentas de una semana, sin los que se esperan de quien ya trabaja. sabe es false si no se sabe la memoria que hay.
func (a *Asiento) faltanTrabajos(epoca uint32, actual uint64) (n int64, sabe bool) {
	caben := a.cabenTrabajos()
	if caben == 0 {
		return 0, false
	}
	return max(0, caben-a.enLasCuentas(epoca)-a.esperados(epoca, actual, caben)), true
}

// esperados son los mensajes que faltan por llegar esta semana de quien ya ha cobrado, si entrega lo mismo que la pasada. La primera semana que hay quien lo haya hecho no se sabe: se cuenta con lo que hubo en la que se le
// pagó. Nunca con más de lo que tienen reservado entre todos: ahí entra también lo que se inventara cualquiera.
func (a *Asiento) esperados(epoca uint32, actual uint64, caben int64) int64 {
	h, _ := a.historiaSabida(epoca)
	if h == nil || epoca == 0 {
		return 0
	}
	x := &a.esperan
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.epoca != epoca || actual > x.turno { // de un turno al siguiente llegan mezclados los de los dos
		x.turno, x.epoca = actual, epoca
		if x.n = a.alm.gastadoPorTodos(epoca - 1); epoca == libro.EpocasHistoria && !h.Inicial {
			x.n = a.alm.cuantosFinales(h.Epoca)
		}
		x.n = min(x.n, caben/deTodas)
	}
	desde, hasta := a.r.Turnos(epoca)
	quedan := min(max(int64(hasta)-int64(actual), 0), int64(hasta-desde))
	return x.n * quedan / int64(hasta-desde)
}

// cabenTrabajos son los mensajes de una semana, de todos, con los que este servidor puede hacer las cuentas. 0 = no se sabe cuánta memoria tiene.
func (a *Asiento) cabenTrabajos() int64 {
	return max(0, a.c.Memoria) * (tipos.NumPuestos / 3) / memoriaPorTrabajo / a.puestosAqui()
}

// enLasCuentas son los que ya hay de esa semana. Todas las altas que valen entran en las de cada una, y piden la mitad.
func (a *Asiento) enLasCuentas(epoca uint32) int64 {
	a.altasMu.RLock()
	altas := int64(a.altas.Cuantas())
	a.altasMu.RUnlock()
	return a.alm.cuantosFinales(epoca) + altas/2
}

// puestosAqui son los de este servidor. Comparten su memoria y su disco, y cada uno guarda lo suyo.
func (a *Asiento) puestosAqui() int64 {
	a.vecMu.Lock()
	defer a.vecMu.Unlock()
	return int64(1 + len(a.vecinos))
}

// semanasEnElDisco son las que hay que guardar enteras a la vez: hasta el pago pasan casi seis, más la que está en marcha.
const semanasEnElDisco = 7

// Lo que pueden gastar en su propio sitio las cuentas que ya han cobrado: entre todas, la mitad del servidor; y una sola, la cuarta parte, aunque en la semana de la que sale su historia cobraran dos o tres.
const (
	deTodas = 2
	deUna   = 4
)

// reservado es la parte de algo del servidor que le toca a una cuenta según los puntos con los que cobró.
func reservado(todo, suyos, todos int64) int64 {
	return min(todo/deUna, int64(float64(todo)/deTodas*float64(suyos)/float64(todos)))
}

// sitioPropio dice si un mensaje de una cuenta que ya ha cobrado cabe en el sitio que tiene reservado esa semana, y si cabe lo gasta: la misma parte de la mitad del servidor que le tocó de los puntos pagados en la semana de
// la que sale su historia. Nadie se lo puede quitar con ordenadores inventados. Y ella tampoco puede quitárselo a los demás: sin tope, bastaba con haber cobrado una semana para dejar sin disco y sin memoria a los servidores
// pequeños. En cada turno, como la gente nueva: lo que falta, repartido en un día, para que no gaste la semana en un rato. Lo que pase de ahí se mira como lo de los nuevos.
func (a *Asiento) sitioPropio(cuenta common.Address, turno, actual uint64, bytes int64) bool {
	suyos, todos := a.puntosPagados(cuenta, turno)
	if suyos <= 0 || todos <= 0 {
		return false
	}
	epoca, _ := a.r.EpocaDeTurno(turno)
	_, hasta := a.r.Turnos(epoca)
	entre := max(1, min(int64(hasta)-int64(turno), a.c.Red.Perfil.Dia/(int64(a.c.Red.Perfil.RondasTurno)*azar.Periodo)))
	ahora := func(clave string, n, falta, uno int64) cuota { // de lo que le faltaba al empezar este turno, lo que toca: como poco, lo de un ordenador normal
		clave += string(cuenta[:])
		falta += a.cuotas.van(actual, clave)
		m := min(falta, max(uno, falta/entre))
		return cuota{clave, n, m, m, m}
	}
	n, guardados := a.alm.gastado(epoca, cuenta)
	var l []cuota
	if t := a.cabenTrabajos(); t > 0 {
		falta := reservado(t, suyos, todos) - n
		if falta < 1 || a.enLasCuentas(epoca) >= t+t/4 { // con una cuarta parte más de lo que se deja a la gente nueva, el servidor todavía aguanta
			return false
		}
		l = append(l, ahora("trabajos de ", 1, falta, 2)) // su trabajo y un repaso
	}
	if libre := a.disco.libre.Load(); libre > 0 {
		hay := (libre-int64(a.l.MinLibre))/a.puestosAqui() + a.disco.mio.Load() // para este puesto, lo libre y lo que ya ocupa
		falta := reservado(hay/semanasEnElDisco, suyos, todos) - guardados
		if falta < bytes {
			return false
		}
		l = append(l, ahora("disco de ", bytes, falta, reciboCorriente))
	}
	return a.cuotas.reparte(actual, "", l...) < 0
}

// reciboCorriente es lo que ocupan en un turno el trabajo de un ordenador normal y un repaso, con lo que se guarda además del cuerpo.
const reciboCorriente = 40 << 10

// puntosPagados son los de una cuenta, y los de todas, en la época de la que sale la historia de ese turno. Si todavía no se sabe cuál es, en cualquier otra que conozca este puesto. 0 = no ha cobrado.
func (a *Asiento) puntosPagados(cuenta common.Address, turno uint64) (suyos, todos int64) {
	e, _ := a.r.EpocaDeTurno(turno)
	if e < libro.EpocasHistoria { // la historia con la que nació la red, si la tiene
		h := a.r.Inicial()
		if !h.Tiene(cuenta) {
			return 0, 0
		}
		for _, n := range h.Puntos {
			todos += n
		}
		return h.Puntos[cuenta], todos
	}
	a.historias.mu.Lock()
	defer a.historias.mu.Unlock()
	if x := a.historias.m[e]; x != nil {
		if x.h.Tiene(cuenta) {
			return x.h.Puntos[cuenta], x.todos
		}
		return 0, 0
	}
	for _, x := range a.historias.m {
		if x.h.Tiene(cuenta) {
			return x.h.Puntos[cuenta], x.todos
		}
	}
	return 0, 0
}

// trabajosDeAhora reparte los de un turno. El ritmo es lo que se puede coger en cada turno sin que se acabe antes que la semana. Hasta la mitad, que con su arbitraje cada uno es el ritmo entero, cabe quien sea; lo que pase de
// ahí va por redes. Así una sola persona no gasta la semana de todos en tres días.
func (a *Asiento) trabajosDeAhora(turno uint64) cuota {
	e, _ := a.r.EpocaDeTurno(turno)
	faltan, _ := a.faltanTrabajos(e, turno)
	_, hasta := a.r.Turnos(e)
	quedan := max(1, int64(hasta)-int64(turno))
	ritmo := faltan / quedan
	// En las últimas horas de la semana quedan menos turnos que los de un día. El tope de todos no puede bajar del doble del ritmo: si no, lo llena una persona sola.
	return cuota{"trabajos sin historia", 1, max(a.topeTrabajos(e, turno), faltan/max(1, quedan/2)), max(1, ritmo/2), max(1, ritmo/ritmoPorRed)}
}

// topeNuevos es lo que pueden ocupar en un turno, entre todos, quienes todavía no tienen trabajo pagado: lo normal, o menos si el disco es pequeño. Las primeras seis semanas de una red no lo tiene nadie, y cuando
// queda poco disco no se guarda nada de ordenadores nuevos: con el tope normal, que son 9 GB al día por cada puesto, una avalancha llenaba en medio día los servidores de 25 GB, que llevan tres, y dejaba a todos sin
// cobrar. Siempre cabe un recibo entero.
func (a *Asiento) topeNuevos() int64 {
	t, libre := a.l.SinHistoria, a.disco.libre.Load()
	if t <= 0 || libre == 0 {
		return t
	}
	a.vecMu.Lock()
	puestos := int64(1 + len(a.vecinos)) // los de este servidor comparten el disco, y cada uno guarda lo suyo
	a.vecMu.Unlock()
	turnos := max(1, diasDeNuevos*a.c.Red.Perfil.Dia/(int64(a.c.Red.Perfil.RondasTurno)*azar.Periodo))
	return min(t, max(tipos.MaxRecibo+porGuardado, (libre-int64(a.l.MinNuevos))/(turnos*puestos)))
}

// hayDisco: el último sitio que queda se guarda para quien ya trabaja; nuevos dice que esto no es suyo.
func (a *Asiento) hayDisco(nuevos bool) error {
	if a.l.MinLibre == 0 {
		return nil
	}
	ahora := time.Now().UnixNano()
	if v := a.disco.cuando.Load(); ahora-v > int64(5*time.Second) && a.disco.cuando.CompareAndSwap(v, ahora) {
		if n, err := bytesLibres(a.c.Datos); err == nil {
			a.disco.poco.Store(n < a.l.MinLibre)
			a.disco.justo.Store(n < a.l.MinNuevos)
			a.disco.libre.Store(int64(min(n, 1<<62)))
			if f, err := os.Stat(a.alm.ruta); err == nil {
				a.disco.mio.Store(f.Size())
			}
			if t := a.disco.lleno.Load(); t != 0 && a.r.TurnoEn(a.ahora().Unix()) > t+6 {
				a.disco.lleno.Store(0)
				a.resuelto("avalancha")
			}
			if t := a.disco.muchos.Load(); t != 0 && a.r.TurnoEn(a.ahora().Unix()) > t+6 {
				a.disco.muchos.Store(0)
				a.resuelto("muchos_trabajos")
			}
		}
	}
	if nuevos {
		if !a.disco.justo.Load() {
			a.resuelto("disco_justo")
			return nil
		}
		a.problema("disco_justo", "queda poco disco: no se guarda nada de ordenadores nuevos", nil)
		return no(http.StatusTooManyRequests, "lleno", "Este puesto guarda el sitio que le queda para quien ya trabajaba. Prueba más tarde.").en(5 * time.Minute)
	}
	if a.disco.poco.Load() {
		a.problema("disco_lleno", "queda poco disco: no se guarda nada nuevo", nil)
		return no(http.StatusServiceUnavailable, "lleno", "Este puesto no tiene sitio para guardar más.").en(time.Minute)
	}
	a.resuelto("disco_lleno")
	return nil
}

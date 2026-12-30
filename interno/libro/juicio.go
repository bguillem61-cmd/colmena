package libro

import (
	"cmp"
	"fmt"
	"slices"

	"colmena/interno/motor"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Lo que vale cada trabajo y cada repaso, según la sección 4 del protocolo. Nada de esto depende de quién haga
// las cuentas ni del orden en que lleguen los mensajes.

const (
	// EpocasHistoria separa una época de la que decide quién la repasa: así ya estaba pagada antes de empezar.
	EpocasHistoria = 7
	// maxSinComprobar: por cada punto comprobado de un ordenador, cuántos cobran sus trabajos sin comprobar.
	maxSinComprobar = 9
)

// Referencia son los puntos con los que cobró cada cuenta en la época de la que sale la historia.
type Referencia struct {
	Epoca  uint32
	Puntos map[common.Address]int64
	// Perdida: nadie enseña las cuentas de esa época. Entonces no lleva puntos y solo cuenta lo que digan los árbitros.
	Perdida bool
}

// texto es como sale en la primera línea del resumen.
func (h *Referencia) texto() string {
	switch {
	case h == nil:
		return "-"
	case h.Perdida:
		return fmt.Sprintf("-%d", h.Epoca)
	}
	return fmt.Sprint(h.Epoca)
}

// Historia para sortear quién repasa. Sin época de referencia está vacía: solo repasa el árbitro.
func (h *Referencia) Historia() *sorteo.Historia {
	if h == nil {
		return nil
	}
	return sorteo.NuevaHistoria(h.Puntos)
}

// Tiene dice si una cuenta tiene trabajo pagado en la época de referencia.
func (h *Referencia) Tiene(c common.Address) bool { return h != nil && h.Puntos[c] > 0 }

// Puntos que puede cobrar cada intento, por orden de tarea y de intento, y su suma.
func (x *Recibo) Puntos() (p []int64, suma int64) {
	for _, t := range x.Tareas {
		for a := range t.N {
			n := tipos.PuntosIntento(int(t.N[a]), t.W[a])
			p, suma = append(p, n), suma+n
		}
	}
	return p, suma
}

// Posibles son los puntos que puede cobrar un recibo válido si nada lo impide: P(r). La empresa no gana monedas.
func (r *Reglas) Posibles(o *Objeto, cuenta common.Address) int64 {
	if r.empresa[cuenta] {
		return 0
	}
	_, suma := o.Recibo.Puntos()
	return suma
}

// Tocado es el intento que se repasa de un recibo, q(r), con los puntos que puede cobrar.
type Tocado struct {
	J, A   int
	Puntos int64
}

// Toca sortea qué intento se repasa de un recibo válido. false si no puede cobrar nada: entonces no se repasa.
// az es el azar de RondaRepaso(turno del recibo) y cuenta, la de su alta en ese turno.
func (r *Reglas) Toca(az [32]byte, o *Objeto, cuenta common.Address) (Tocado, bool) {
	p, suma := o.Recibo.Puntos()
	if suma == 0 || r.empresa[cuenta] {
		return Tocado{}, false
	}
	q, n := sorteo.Que(az, o.ID, p), r.Campana.Intentos
	return Tocado{q / n, q % n, p[q]}, true
}

// Repasan son los ordenadores que pueden repasar un recibo, tres como mucho, y los tres cobran. h es la historia de
// su época y activos, los ordenadores de cada cuenta en el turno siguiente (Altas.PorCuenta).
func (r *Reglas) Repasan(az [32]byte, o *Objeto, cuenta common.Address, h *sorteo.Historia, activos map[common.Address][]common.Address) []common.Address {
	return sorteo.Elegidos(az, o.ID, cuenta, h, func(c common.Address) []common.Address { return activos[c] })
}

// TMil es la temperatura con la que se hacen las tareas de la campaña, en milésimas.
func (r *Reglas) TMil() int {
	if r.Campana.Tipo == "examen" {
		return 0
	}
	return r.Manifiesto.Muestreo.TMil
}

// Veredicto que sale de los números de un repaso y de la evidencia que declaró el recibo para ese intento.
func (r *Reglas) Veredicto(d *Dictamen, declarada int64) string {
	return motor.Veredicto(tipos.Revision{N: d.N, SumaM: d.SumaM, SumaW: d.SumaW, SumaE: d.SumaE, MaxD: d.MaxD, Marca: d.Marca, Dicha: declarada},
		r.TMil(), r.Manifiesto.Umbrales)
}

// cuadra dice si un repaso (o un arbitraje) habla de verdad de un intento del recibo y dice lo mismo que sus propios
// números. Lo que no cuadra no cuenta para nada: ni vota, ni cobra, ni se desmiente.
func (r *Reglas) cuadra(o, d *Objeto) bool {
	x := d.Dictamen
	if d.Turno != o.Turno || x.J >= len(o.Recibo.Tareas) {
		return false
	}
	t := &o.Recibo.Tareas[x.J]
	return x.A < len(t.N) && int(t.N[x.A]) == x.N && x.Veredicto == r.Veredicto(x, t.W[x.A])
}

// voto es un dictamen que vale.
type voto struct {
	id         string
	quien      common.Address
	veredicto  string
	desmentido bool
}

// Juicio es lo que se sabe de un recibo válido después de los repasos y del árbitro. Se hace en dos pasos: Juzgar
// mira cada recibo por separado y Contar, cuando ya se sabe a quién ha desmentido el árbitro en toda la época.
type Juicio struct {
	Puntos  int64 // los que puede cobrar, P(r)
	Toca    Tocado
	Anulado bool // el árbitro dice que está mal
	Avalado bool // el árbitro dice que el intento sorteado está bien
	EnDuda  bool // a alguien no le cuadra y nadie lo ha confirmado
	pega    bool // un árbitro, o seis puestos, lo miraron y no lo dieron por bueno
	votos   int  // dictámenes «bien» menos «mal»
	valen   []voto
}

// Confirmado: el árbitro o la mayoría de quienes lo repasaron lo dan por bueno.
func (j *Juicio) Confirmado() bool { return !j.Anulado && (j.Avalado || j.votos > 0) }

// Juzgar mira los repasos y arbitrajes finales de un recibo válido, dados en orden de id. Si alguien ha firmado dos
// cosas distintas sobre lo mismo, cuenta la primera de las que valen.
func (r *Reglas) Juzgar(o *Objeto, cuenta common.Address, az [32]byte, h *sorteo.Historia, activos map[common.Address][]common.Address, dict, arb []*Objeto) Juicio {
	j := Juicio{Puntos: r.Posibles(o, cuenta)}
	var oidos []*Objeto
	pegas := map[voz]int{}
	for _, x := range arb {
		if r.cuadra(o, x) && !slices.ContainsFunc(oidos, func(y *Objeto) bool { return vozDe(y) == vozDe(x) && mismoIntento(y, x) }) {
			oidos = append(oidos, x)
			if x.Dictamen.Veredicto != Bien {
				pegas[vozDe(x)] = 1
			}
		}
	}
	j.pega = decide(pegas) > 0
	j.Anulado = balance(oidos) < 0
	var hay bool
	if j.Toca, hay = r.Toca(az, o, cuenta); !hay {
		return j
	}
	oidos = slices.DeleteFunc(oidos, func(x *Objeto) bool { return x.Dictamen.J != j.Toca.J || x.Dictamen.A != j.Toca.A })
	j.Avalado = !j.Anulado && balance(oidos) > 0
	if len(dict) == 0 {
		return j
	}
	quien := r.Repasan(az, o, cuenta, h, activos)
	for _, d := range dict {
		if d.Dictamen.J != j.Toca.J || d.Dictamen.A != j.Toca.A || !slices.Contains(quien, d.Quien) || !r.cuadra(o, d) ||
			slices.ContainsFunc(j.valen, func(v voto) bool { return v.quien == d.Quien }) {
			continue
		}
		j.valen = append(j.valen, voto{d.ID, d.Quien, d.Dictamen.Veredicto, desmentido(oidos, d.Dictamen)})
	}
	return j
}

// voz de quien arbitra: un árbitro de red.json o un puesto, lo ocupe quien lo ocupe.
type voz struct {
	quien  common.Address
	puesto int
}

func vozDe(x *Objeto) voz {
	if p := x.Dictamen.Puesto; p > 0 {
		return voz{puesto: p}
	}
	return voz{quien: x.Quien}
}

// decide qué resulta de lo que dicen los árbitros, cada uno 1 o −1: gana el sí (1), el no (−1) o nadie (0). Lo que digan
// seis puestos manda. Son los que hacen falta para pagar, así que arbitrar no les da nada que no pudieran hacer ya; y
// menos de seis no cuentan: con uno bastaría para avalarse trabajos inventados. Si no, la mayoría de los de red.json.
func decide(dicen map[voz]int) int {
	red, puestos := 0, map[int]int{}
	for v, x := range dicen {
		if v.puesto == 0 {
			red += x
		} else {
			puestos[x]++
		}
	}
	switch {
	case puestos[1] >= tipos.Quorum:
		return 1
	case puestos[-1] >= tipos.Quorum:
		return -1
	}
	return cmp.Compare(red, 0)
}

// balance de los árbitros que dicen «bien» y los que dicen «mal». Cada uno tiene una sola voz: «mal» si lo dice de
// cualquiera de los intentos que miró.
func balance(arb []*Objeto) int {
	dicen := map[voz]int{}
	for _, x := range arb {
		switch v := vozDe(x); {
		case x.Dictamen.Veredicto == Mal:
			dicen[v] = -1
		case x.Dictamen.Veredicto == Bien && dicen[v] == 0:
			dicen[v] = 1
		}
	}
	return decide(dicen)
}

// Desmentidos son los ordenadores a los que el árbitro desmiente su repaso de este recibo. Quedan señalados en la época.
func (j *Juicio) Desmentidos() (l []common.Address) {
	for _, v := range j.valen {
		if v.desmentido {
			l = append(l, v.quien)
		}
	}
	return l
}

// Contar los votos, sin los de los señalados, y ver en qué queda el recibo. Se puede repetir si aparecen más.
func (j *Juicio) Contar(senalados map[common.Address]bool) {
	j.valen = slices.DeleteFunc(j.valen, func(v voto) bool { return senalados[v.quien] })
	pega := j.pega
	j.votos = 0
	for _, v := range j.valen {
		switch v.veredicto {
		case Bien:
			j.votos++
			continue
		case Mal:
			j.votos--
		}
		pega = true
	}
	j.EnDuda = !j.Anulado && !j.Avalado && j.votos <= 0 && pega
}

func mismoIntento(a, b *Objeto) bool {
	return a.Dictamen.J == b.Dictamen.J && a.Dictamen.A == b.Dictamen.A
}

// desmentido: ganan los árbitros que lo contradicen, de los que miraron ese mismo intento.
func desmentido(arb []*Objeto, d *Dictamen) bool {
	dicen := map[voz]int{}
	for _, x := range arb {
		if dicen[vozDe(x)] = -1; contradice(x.Dictamen, d) {
			dicen[vozDe(x)] = 1
		}
	}
	return decide(dicen) > 0
}

// contradice: dicen lo contrario, o sus probabilidades por ficha no pueden salir del mismo modelo (MOTOR, sección 6).
func contradice(a, b *Dictamen) bool {
	if a.Veredicto == Bien && b.Veredicto == Mal || a.Veredicto == Mal && b.Veredicto == Bien {
		return true
	}
	suma := 0
	for i := range min(len(a.Lp), len(b.Lp)) {
		if x := int(a.Lp[i]) - int(b.Lp[i]); x < 0 {
			suma -= x
		} else {
			suma += x
		}
	}
	return suma > 15*b.N+255
}

// Por qué no cobra un trabajo que llegó a tiempo y está bien escrito. Lo lee quien lo hizo.
const (
	porRepetido    = "ya contaba otro trabajo del mismo ordenador en ese turno"
	porAnulado     = "el árbitro repitió la cuenta y no le salió lo mismo: no se hizo con la IA de la red o declara más de lo que hay"
	porEmpresa     = "es de un ordenador de la empresa, que no gana monedas"
	porAdivinable  = "sus respuestas son tan fáciles de adivinar que no demuestran que se usara la IA"
	porDuda        = "a quien lo repasó no le salió lo mismo y nadie llegó a confirmarlo"
	porOtroAnulado = "otro trabajo de este ordenador en la misma época estaba mal: de los demás solo cuentan los que confirmó el árbitro"
	porSenalado    = "este ordenador repasó mal un trabajo de otra persona, según el árbitro: de los suyos de esa época solo cuentan los que confirmó el árbitro"
	porNadie       = "nadie llegó a comprobar ningún trabajo de este ordenador en toda la época, y hace falta al menos uno"
	porTope        = "nadie llegó a comprobarlo, y sin comprobar solo cuenta hasta nueve veces lo comprobado del mismo ordenador"
)

// contado es un recibo válido, el único que cuenta de su ordenador en ese turno.
type contado struct {
	o         *Objeto
	fila      int // su sitio en las filas
	az        [32]byte
	dict, arb []*Objeto
	activos   map[common.Address][]common.Address
	Juicio
}

// comprobado es lo que se sabe de un ordenador en toda la época.
type comprobado struct {
	puntos  int64 // de sus recibos confirmados
	sin     int64 // lo que ya cobran los que nadie ha comprobado
	anulado bool
}

// cobrar decide lo que cobra cada recibo. Van en orden de id. De un ordenador señalado solo cobran los que el
// árbitro avaló, igual que si tuviera uno anulado.
func (c *cierre) cobrar(l []*contado, senalados map[common.Address]bool) {
	por := map[common.Address]*comprobado{}
	for _, x := range l {
		n := por[x.o.Quien]
		if n == nil {
			n = &comprobado{}
			por[x.o.Quien] = n
		}
		if x.Anulado {
			n.anulado = true
		} else if x.Confirmado() {
			n.puntos += x.Puntos
		}
	}
	for _, x := range l {
		f, n := &c.filas[x.fila], por[x.o.Quien]
		sinMirar := !x.Confirmado()
		if !c.r.empresa[f.Cuenta] {
			c.posibles += x.Puntos
			if x.Anulado || x.EnDuda || !sinMirar {
				c.mirados += x.Puntos
			}
		}
		switch {
		case x.Anulado:
			f.PorQueCero = porAnulado
		case c.r.empresa[f.Cuenta]:
			f.PorQueCero = porEmpresa
		case x.Puntos == 0:
			f.PorQueCero = porAdivinable
		case x.EnDuda:
			f.PorQueCero = porDuda
		case n.anulado && !x.Avalado:
			f.PorQueCero = porOtroAnulado
		case senalados[x.o.Quien] && !x.Avalado:
			f.PorQueCero = porSenalado
		case sinMirar && n.puntos == 0:
			f.PorQueCero = porNadie
		case sinMirar && n.sin+x.Puntos > maxSinComprobar*n.puntos:
			f.PorQueCero = porTope
		default:
			if sinMirar {
				n.sin += x.Puntos
			}
			f.Puntos = x.Puntos
			c.puntos[f.Cuenta] += f.Puntos
		}
	}
}

// cobrarRepasos paga los dictámenes que acertaron. Los de los señalados ya no están, y la empresa no gana monedas.
func (c *cierre) cobrarRepasos(l []*contado) {
	for _, x := range l {
		for _, v := range x.valen {
			cuenta := c.s.altas.En(v.quien, x.o.Turno+1).Alta.Cuenta
			acierta := v.veredicto == Bien && c.filas[x.fila].Puntos > 0 || v.veredicto == Mal && x.Anulado
			if !acierta || x.Toca.Puntos == 0 || c.r.empresa[cuenta] {
				continue
			}
			c.filas = append(c.filas, Fila{ID: v.id, Tipo: tipos.TDictamen, Nodo: v.quien, Cuenta: cuenta, Turno: x.o.Turno, Puntos: x.Toca.Puntos})
			c.puntos[cuenta] += x.Toca.Puntos
		}
	}
}

package examenes

// Cómo acaban los nueve puestos examinando lo mismo.
//
// Cada uno fija en Cuenta lo que examinaría con lo que sabe entonces, y casi siempre a todos les sale lo mismo. Pero un puesto malo puede enseñar algo a la mitad un segundo antes de esa hora: los otros ocho quedan cuatro y cuatro, y él le dice a cada uno lo
// suyo. Cada mitad ve cinco iguales, nadie se mueve, y no hay nunca seis que firmen la nota. Con una aspirante cualquiera, todas las semanas.
//
// Así que se va por vueltas de medio DIA. En la primera mitad de cada una, cada puesto enseña lo que tiene y lee lo de los demás. En la segunda enseña también lo que más se repetía en lo que ha leído, y entonces sale un azar que hasta ahí no sabía nadie y saca a
// uno de los nueve: el rey de esa vuelta. Quien había leído bastantes iguales se queda con eso; los demás, con lo que más se repetía según el rey. Si no contesta, cada uno sigue con lo que tenía.
//
// Bastantes son siete si dicen algo los nueve y, si falta alguno, seis. Así, aunque haya dos malos de acuerdo, al menos cinco eran de honrados, y eso es más de la mitad de los nueve: es también lo que más se repite para un rey honrado, que dice lo mismo. Así que basta una
// vuelta en la que el rey sea honrado y esté encendido. Y cuando todos los honrados coinciden ya no hay quien los mueva. Por eso nunca se fija nada para siempre: fijándose al ver seis, y diciendo el rey lo suyo, un puesto malo dejaba a tres con una cosa y a cinco con otra
// hasta el final.

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// firman son los puestos que hacen falta para aprobar una nota: con menos iguales no hay nada acordado.
	firman = 6
	// vueltaMinima es lo que dura una como poco, en segundos, donde un DIA dura segundos: hay que leer a los nueve dos veces.
	vueltaMinima = 24
	// segundosPronto es hasta cuándo cuenta la primera lectura, desde Cuenta. Cada servidor mira una vez por minuto: le sobra para decir lo que ya tenía mirado. Y cuanto menos, menos tiempo hay para enseñar a una IA unas preguntas que se acaban de saber.
	segundosPronto = 5 * 60
	// sinComprobar son los puestos que tienen que enseñar lo mismo para quedárselo sin comprobarlo: aunque tres sean del mismo dueño, alguno honrado lo ha comprobado. Con tres, quien los tenía ponía en los otros seis el examen que quería.
	sinComprobar = 4
	// mantienen son los puestos que tienen que enseñar lo mismo que uno para que no lo cambie por otra carrera que va detrás, si esa no la enseñan cuatro. Si no, los tres de un mismo dueño movían a los demás de la buena a una suya que también valía. Con menos de cinco no se mira cuál
	// va antes: partidos en tres, lo que más se repite puede ser la última, y nadie dejaría la suya nunca.
	mantienen = 5
	// vueltasDistintos son las que se espera sin acuerdo antes de hacer caso al rey también en lo que nadie más enseñaba al fijarlo, si aquí ya se conocía entonces. Sin eso, si cada puesto había fijado una cosa distinta no coincidían nunca.
	vueltasDistintos = 4
	// maxNombres son las cosas de las que se lleva la cuenta en una semana, si las nombran otros. Se examinan tres aspirantes; dos puestos malos pueden nombrar las que quieran. Las que han salido aquí entran siempre.
	maxNombres = 12
	// nada es lo que dice un puesto de una aspirante que no es de las que se examinan. De la IA de la red no lo dice nadie: el que no sabe qué se examina, calla.
	nada = "-"
	// maxFila es lo más que ocupa el nombre de una fila del sorteo (nombreDe).
	maxFila = len("puesto 9")
)

// Fijado es todo lo que dice qué se examina y a quién le toca: lo que tiene que ser igual en los nueve.
type Fijado struct {
	Encargo   Encargo  `json:"encargo"`
	Azar      string   `json:"azar"`
	Orden     []string `json:"orden"`
	Conocidas int      `json:"conocidas"`
	De        []string `json:"de"`
}

// Sortea a quién le toca (Orden).
func Sortea(e Encargo, az [32]byte, conocida []libro.DePuesto, esaSemana map[common.Address]int64) Fijado {
	orden, conocidas, de := Orden(az, e, conocida, esaSemana)
	f := Fijado{Encargo: e, Azar: hex.EncodeToString(az[:]), Orden: []string{}, Conocidas: conocidas, De: append([]string{}, de...)}
	for _, c := range orden {
		f.Orden = append(f.Orden, dir(c))
	}
	return f
}

// Huella es su nombre: dos puestos tienen lo mismo si les sale la misma.
func (f Fijado) Huella() string {
	b, err := json.Marshal(f)
	if err != nil {
		panic(err) // solo lleva textos y números
	}
	return sobre.ID(b)
}

func (f Fijado) vale(semana uint32, aspirante string) bool {
	return f.Encargo.vale() == nil && f.Encargo.Semana == semana && f.Encargo.Aspirante == aspirante && enlace.EsID(f.Azar) && len(f.Orden) <= maxOrden && 0 <= f.Conocidas && f.Conocidas <= len(f.Orden) &&
		(len(f.De) == 0 || len(f.De) == f.Conocidas) && !slices.ContainsFunc(f.De, func(fila string) bool { return len(fila) > maxFila }) && !slices.ContainsFunc(f.Orden, func(c string) bool { return !enlace.EsDir(c) || c != strings.ToLower(c) })
}

// Fijado es lo que tiene que ser igual en los nueve de un examen que ya está abierto.
func (s Semana) Fijado() Fijado {
	return Fijado{s.Encargo, s.Azar, append([]string{}, s.Orden...), s.Conocidas, append([]string{}, s.De...)}
}

// --- Las vueltas ---

func (p Plazos) largo() int64 { return max((p.Cuenta-p.Abre)/(2*diasCuenta), vueltaMinima) }

// Vuelta en la que se está a una hora, contando desde 0; -1 si todavía no se ha fijado nada.
func (p Plazos) Vuelta(ahora int64) int {
	if ahora < p.Cuenta {
		return -1
	}
	return int((ahora - p.Cuenta) / p.largo())
}

// Fijando dice si a esa hora se está fijando lo que se examina, y los demás leen lo de este puesto, o si falta para eso menos de un rato.
func (p Plazos) Fijando(ahora, rato int64) bool {
	return p.Cuenta-rato < ahora && ahora < p.Cuenta+p.pronto()
}

// pronto es lo que dura la primera lectura.
func (p Plazos) pronto() int64 { return min(segundosPronto, p.largo()/2) }

// Mitad de una vuelta: hasta aquí cuenta lo que enseña cada uno, y después sale el azar del rey.
func (p Plazos) Mitad(v int) int64 { return p.Cuenta + int64(v)*p.largo() + p.largo()/2 }

// RondaDelRey es la primera de después de la mitad.
func (p Plazos) RondaDelRey(v int) uint64 { return azar.Ronda(p.Mitad(v)) + 1 }

// Rey es el puesto al que le toca, contando desde 0.
func Rey(az [32]byte, semana uint32) int {
	h := resumen(az, Encargo{Semana: semana}, "rey")
	return int(binary.BigEndian.Uint64(h[24:]) % tipos.NumPuestos)
}

// Dicen es lo que enseña cada uno de los nueve; vacío, nada.
type Dicen [tipos.NumPuestos]string

// Bastan tantos iguales para quedarse con eso diga lo que diga el rey.
func (d Dicen) Bastan() int {
	if d.cuantos("") == 0 {
		return firman + 1
	}
	return firman
}

func (d Dicen) cuantos(x string) (n int) {
	for _, y := range d {
		if y == x {
			n++
		}
	}
	return n
}

// MasRepetido es lo que enseñan más puestos, y cuántos. Si empatan, lo propio.
func MasRepetido(mio string, d Dicen) (cual string, veces int) {
	for _, x := range d {
		if x == "" {
			continue
		}
		if n := d.cuantos(x); n > veces || n == veces && cual != mio && (x == mio || x < cual) {
			cual, veces = x, n
		}
	}
	return cual, veces
}

// Queda es con lo que se queda un puesto al acabar una vuelta. rey: lo que ha dicho el que ha salido, o vacío si no contesta. acepta: si eso se puede coger de otro.
func Queda(mio string, d Dicen, rey string, acepta func(string) bool) string {
	if m, n := MasRepetido(mio, d); n >= d.Bastan() {
		return m
	}
	if rey != "" && rey != mio && acepta(rey) {
		return rey
	}
	return mio
}

// --- Lo que se enseñan unos a otros ---

// Fija es lo que enseña un puesto de una semana para que los nueve acaben en lo mismo.
type Fija struct {
	Semana uint32            `json:"semana"`
	Vuelta int               `json:"vuelta"`          // de cuál es todo esto
	Mitad  bool              `json:"mitad,omitempty"` // ya ha pasado la mitad, y ha mirado qué es lo que más se repite
	Todas  bool              `json:"todas,omitempty"` // ya sabe qué aspirantes se examinan: de una que no sale aquí, dice que no
	Dice   map[string]Voz    `json:"dice"`            // por el nombre de la aspirante; «» es la IA de la red
	Que    map[string]Fijado `json:"que"`             // lo que quiere decir cada huella
}

// Voz es lo que dice de una de ellas.
type Voz struct {
	Tiene  string `json:"tiene,omitempty"`  // la huella de lo que examinaría. «-»: nada. Vacío: todavía no lo sabe
	Repite string `json:"repite,omitempty"` // pasada la mitad, lo que más se repetía en lo que había leído
}

func (f *Fija) tiene(aspirante string) string {
	if f == nil {
		return ""
	} else if x, hay := f.Dice[aspirante]; hay || aspirante == "" || !f.Todas {
		return x.Tiene
	}
	return nada
}

func (f *Fija) repite(aspirante string) string {
	if f == nil || !f.Mitad {
		return ""
	} else if x, hay := f.Dice[aspirante]; hay || aspirante == "" || !f.Todas {
		return x.Repite
	}
	return nada
}

// Fija de una semana, entre lo que enseña un servidor; nil si no dice nada de ella.
func (l Lista) Fija(semana uint32) *Fija {
	for i := range l.Fijan {
		if l.Fijan[i].Semana == semana {
			return &l.Fijan[i]
		}
	}
	return nil
}

// Encargos son todos los que nombra un servidor: lo que se está examinando y lo que dice que habría que examinar.
func (l Lista) Encargos() (r []Encargo) {
	for _, x := range l.Examenes {
		r = append(r, x.Encargo)
	}
	for _, f := range l.Fijan {
		for _, h := range slices.Sorted(maps.Keys(f.Que)) {
			r = append(r, f.Que[h].Encargo)
		}
	}
	return r
}

// --- Un servidor ---

// Acuerdo es cómo va un servidor con los demás en lo que se examina de una semana. Lo lleva un solo hilo; lo que enseña (Vista) lo puede leer cualquiera.
type Acuerdo struct {
	Semana  uint32            `json:"semana"`
	Vuelta  int               `json:"vuelta"`
	Mitad   bool              `json:"mitad"`
	Todas   bool              `json:"todas"`
	Puntos  map[string]*punto `json:"puntos"`  // por el nombre de la aspirante; «» es la IA de la red
	Que     map[string]Fijado `json:"que"`     // lo que quiere decir cada huella
	Primera map[string]int    `json:"primera"` // qué puestos enseñaban ya cada una en la primera lectura, un bit cada uno
	Leyo    bool              `json:"leyo"`    // ya se ha podido leer a alguno de los demás
	Calla   bool              `json:"calla"`   // y si no, pasada la primera lectura no se dice nada: antes de decir lo suyo, el que vuelve mira si los demás ya están de acuerdo

	ruta    string // dónde se guarda; vacío, en ninguna parte
	escrito [32]byte
	vista   atomic.Pointer[Fija]
	luego   atomic.Pointer[Fija] // y lo que enseñará cuando acabe esta vuelta
}

// punto es una de las cosas en las que hay que coincidir.
type punto struct {
	Mio    string `json:"mio"`    // lo que tengo en esta vuelta
	Oido   Dicen  `json:"oido"`   // lo que enseñaba cada uno antes de la mitad, o después si no se le había podido leer
	Repite string `json:"repite"` // lo que más se repetía
	Sigue  string `json:"sigue"`  // con lo que me quedo para la siguiente, si ya se sabe
	Rey    bool   `json:"rey"`    // el rey ya ha contestado
}

// NuevoAcuerdo de una semana. Con ruta, sigue por donde iba si se reinicia el servidor.
func NuevoAcuerdo(semana uint32, ruta string) *Acuerdo {
	a := &Acuerdo{}
	if b, err := os.ReadFile(ruta); ruta == "" || err != nil || json.Unmarshal(b, a) != nil || a.Semana != semana || a.Puntos[""] == nil || slices.Contains(slices.Collect(maps.Values(a.Puntos)), nil) || a.Que == nil || a.Primera == nil {
		a = &Acuerdo{Semana: semana, Puntos: map[string]*punto{"": {}}, Que: map[string]Fijado{}, Primera: map[string]int{}}
	}
	a.ruta = ruta
	a.publica()
	return a
}

// Vista es lo que enseña este servidor.
func (a *Acuerdo) Vista() Fija { return *a.vista.Load() }

// VistaEn es lo que enseña en una vuelta. Con lo que se queda para la siguiente ya está decidido al acabar la de antes: si este servidor lleva un rato comprobando una carrera y no ha podido pasar de vuelta, los demás lo leen igual, y no lo toman por apagado.
func (a *Acuerdo) VistaEn(v int) Fija {
	f := *a.vista.Load()
	if v > f.Vuelta {
		f = *a.luego.Load()
		f.Vuelta = v
	}
	return f
}

func (a *Acuerdo) publica() {
	ahora, luego := a.ensenaCon(a.Calla, func(x *punto) Voz { return Voz{x.Mio, x.Repite} }), a.ensenaCon(!a.Leyo, func(x *punto) Voz { return Voz{Tiene: cmp.Or(x.Sigue, x.Mio)} })
	ahora.Mitad = a.Mitad
	a.luego.Store(luego) // antes: quien lea entre medias ve la vuelta vieja, que no cuenta para nada
	a.vista.Store(ahora)
	if a.ruta == "" {
		return
	}
	b, err := json.Marshal(a)
	if h := sha256.Sum256(b); err == nil && h != a.escrito && os.MkdirAll(filepath.Dir(a.ruta), 0o700) == nil && escribir(a.ruta, b) == nil {
		a.escrito = h // si no se puede escribir, al reiniciar se coge lo que digan los demás
	}
}

func (a *Acuerdo) ensenaCon(calla bool, dice func(*punto) Voz) *Fija {
	f := &Fija{Semana: a.Semana, Vuelta: a.Vuelta, Todas: a.Todas && !calla, Dice: map[string]Voz{}, Que: map[string]Fijado{}}
	if calla {
		return f
	}
	for k, x := range a.Puntos {
		v := dice(x)
		f.Dice[k] = v
		for _, h := range []string{v.Tiene, v.Repite} {
			if q, hay := a.Que[h]; hay {
				f.Que[h] = q
			}
		}
	}
	return f
}

// Tengo lo que examinaría este servidor de la IA de la red, o de una aspirante. Falso si todavía no lo sabe, o si es que nada.
func (a *Acuerdo) Tengo(aspirante string) (f Fijado, hay bool) {
	if x := a.Puntos[aspirante]; x != nil {
		f, hay = a.Que[x.Mio]
	}
	return f, hay
}

// Digo lo que ha salido aquí con lo que se sabía en Cuenta. Si ya se ha cogido lo de los demás, no cambia nada.
func (a *Acuerdo) Digo(f Fijado) {
	if x := a.punto(f.Encargo.Aspirante); x.Mio == "" {
		x.Mio = f.Huella()
		a.Que[x.Mio] = f
		a.publica()
	}
}

// DigoLasAspirantes que han salido aquí. De las demás se dice que no, menos de las que no se ha podido mirar.
func (a *Acuerdo) DigoLasAspirantes(l []Fijado, noSe []string) {
	for _, f := range l {
		a.Digo(f)
	}
	for _, k := range noSe {
		a.punto(k)
	}
	a.Todas = true
	for k, x := range a.Puntos {
		if k != "" && x.Mio == "" && !slices.Contains(noSe, k) {
			x.Mio = nada
		}
	}
	a.publica()
}

// punto de una aspirante, o de la IA de la red.
func (a *Acuerdo) punto(aspirante string) *punto {
	x := a.Puntos[aspirante]
	if x == nil {
		x = &punto{}
		if a.Todas {
			x.Mio = nada
		}
		a.Puntos[aspirante] = x
	}
	return x
}

// Paso lee lo que dicen los demás a una hora (Unix) y hace lo que toque de la vuelta en la que se está. mio: qué puestos son de este servidor. azarDe da el de una ronda, cuando sale. comprueba dice si se puede cambiar lo que se tiene aquí (Tengo) por lo de otro,
// mirándolo con lo que tiene este servidor. entonces: y además hace falta que aquí ya se conociera en Cuenta. antes: y que no sea una carrera que va detrás de la de aquí. Da lo que ya está acordado: a partir de ahí se llama a quien examina.
func (a *Acuerdo) Paso(p Plazos, ahora int64, mio [tipos.NumPuestos]bool, dicen [tipos.NumPuestos]*Fija, azarDe func(ronda uint64) ([32]byte, error), comprueba func(f Fijado, entonces, antes bool) bool) (acordado []Fijado, err error) {
	v := p.Vuelta(ahora)
	if v < 0 {
		return nil, nil
	}
	if v != a.Vuelta {
		a.pasa(v)
	}
	primera, pronto, lee := ahora < p.Mitad(v), ahora < p.Cuenta+p.pronto(), false
	for i, f := range dicen {
		if f == nil || mio[i] || f.Semana != a.Semana || f.Vuelta != v { // lo de otra vuelta no se mezcla con lo de esta
			dicen[i] = nil
		}
		lee = lee || dicen[i] != nil
	}
	vuelve := lee && !a.Leyo && !pronto
	a.Leyo = a.Leyo || lee
	a.Calla = !a.Leyo && !pronto
	falta := false
	for _, k := range a.nombres(dicen) {
		x := a.punto(k)
		for i := range dicen {
			h := x.Mio
			if !mio[i] {
				h = a.huella(dicen[i], k, dicen[i].tiene(k))
			}
			if h != "" && (primera || x.Oido[i] == "") { // pasada la mitad, solo de quien no se había leído: un servidor ocupado en otra cosa no pierde la vuelta
				x.Oido[i] = h
				if pronto {
					a.Primera[h] |= 1 << i
				}
			}
		}
		if x.Mio == "" || vuelve { // quien no sabía nada, o no ha podido leer a nadie hasta ahora, no espera a la vuelta siguiente
			x.coge(mio)
		}
		m, n := MasRepetido(x.Mio, x.Oido)
		if !primera {
			if x.Repite == "" {
				x.Repite = m
			}
			if x.Sigue == "" && n >= x.Oido.Bastan() {
				x.Sigue = m
			}
		}
		falta = falta || x.Repite != "" && x.Sigue == "" && !x.Rey
		if f, hay := a.Que[x.Mio]; hay && x.Oido.cuantos(x.Mio) >= x.Oido.Bastan() {
			acordado = append(acordado, f)
		}
	}
	a.Mitad = !primera
	a.tira()
	a.publica() // antes de esperar al azar: los demás leen aquí lo que más se repite
	if !falta {
		return acordado, nil
	}
	az, err := azarDe(p.RondaDelRey(v))
	if err != nil {
		return acordado, err
	}
	rey := Rey(az, a.Semana)
	for k, x := range a.Puntos {
		if x.Sigue != "" || x.Rey {
			continue
		}
		h := x.Repite
		if !mio[rey] {
			h = a.huella(dicen[rey], k, dicen[rey].repite(k))
		}
		if h == "" {
			continue // no contesta. A lo mejor, antes de que se acabe la vuelta
		}
		x.Rey, x.Sigue = true, Queda(x.Mio, x.Oido, h, func(h string) bool {
			if x.Oido.cuantos(h) >= sinComprobar {
				return true
			}
			if h == nada { // eso no se puede comprobar
				return false
			}
			// Nunca algo que no enseñaba nadie más que él cuando se acababa de fijar: lo podría haber hecho después, sabiendo ya las preguntas. Salvo que aquí ya se conociera.
			solo := a.Primera[h]&^(1<<rey) == 0
			return (!solo || v >= vueltasDistintos) && comprueba(a.Que[h], solo, x.Oido.cuantos(x.Mio) >= mantienen)
		})
	}
	a.publica()
	return acordado, nil
}

// coge lo que enseñan bastantes de los demás, sin esperar al rey. De una aspirante que no la hay lo tienen que decir casi todos: aquí puede que se esté comprobando.
func (x *punto) coge(mio [tipos.NumPuestos]bool) {
	otros := x.Oido
	for i := range mio {
		if mio[i] {
			otros[i] = ""
		}
	}
	m, n := MasRepetido("", otros)
	if n < sinComprobar || m == nada && n < firman {
		return
	}
	if x.Mio != "" {
		x.Repite = "" // se lo decía a sí mismo: no le leía nadie
	}
	x.Mio, x.Oido, x.Sigue, x.Rey = m, otros, "", false
	for i := range mio {
		if mio[i] {
			x.Oido[i] = m
		}
	}
}

// tira lo que ya no nombra nadie. Guardándolo hasta el final de la vuelta, un puesto que enseñara algo distinto cada minuto llenaba la memoria y el disco de los demás.
func (a *Acuerdo) tira() {
	usa := map[string]bool{}
	for _, x := range a.Puntos {
		for _, h := range append(x.Oido[:], x.Mio, x.Repite, x.Sigue) {
			usa[h] = true
		}
	}
	maps.DeleteFunc(a.Que, func(h string, _ Fijado) bool { return !usa[h] })
}

// pasa a otra vuelta con lo que se decidió en la anterior.
func (a *Acuerdo) pasa(v int) {
	que := map[string]Fijado{}
	for _, x := range a.Puntos {
		if x.Sigue != "" {
			x.Mio = x.Sigue
		}
		*x = punto{Mio: x.Mio}
		if q, hay := a.Que[x.Mio]; hay {
			que[x.Mio] = q
		}
	}
	a.Vuelta, a.Mitad, a.Que = v, false, que
}

// nombres son las cosas en las que hay que coincidir: la IA de la red, las aspirantes que se dicen aquí, y las que enseñan dos puestos o más. Una que solo enseña uno no la va a examinar nadie.
func (a *Acuerdo) nombres(dicen [tipos.NumPuestos]*Fija) []string {
	l, cuantos := slices.Sorted(maps.Keys(a.Puntos)), map[string]int{}
	for _, f := range dicen {
		if f == nil {
			continue
		}
		for k, x := range f.Dice {
			if k != "" && x.Tiene != "" && x.Tiene != nada && a.Puntos[k] == nil && enlace.EsID(k) {
				cuantos[k]++
			}
		}
	}
	nuevas := slices.DeleteFunc(slices.Sorted(maps.Keys(cuantos)), func(k string) bool { return cuantos[k] < 2 })
	slices.SortStableFunc(nuevas, func(x, y string) int { return cuantos[y] - cuantos[x] })
	return append(l, nuevas[:min(len(nuevas), max(maxNombres-len(l), 0))]...)
}

// huella de lo que dice un puesto, si también dice lo que quiere decir: si no, es como si no dijera nada.
func (a *Acuerdo) huella(f *Fija, aspirante, h string) string {
	if h == "" || h == nada && aspirante != "" {
		return h
	}
	if _, ya := a.Que[h]; !ya {
		q := f.Que[h]
		if !q.vale(a.Semana, aspirante) || q.Huella() != h {
			return ""
		}
		a.Que[h] = q
	}
	return h
}

// --- En la guarda ---

const deAcuerdos = "acuerdos"

// Acuerdo de una semana con los demás puestos. Es uno para la IA de la red y las aspirantes.
func (g *Guarda) Acuerdo(semana uint32) *Acuerdo {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.acuerdos == nil {
		g.acuerdos = map[uint32]*Acuerdo{}
	}
	a := g.acuerdos[semana]
	if a == nil {
		dir := filepath.Join(g.dir, deAcuerdos)
		a = NuevoAcuerdo(semana, filepath.Join(dir, strconv.FormatUint(uint64(semana), 10)+".json"))
		g.acuerdos[semana] = a
		maps.DeleteFunc(g.acuerdos, func(v uint32, _ *Acuerdo) bool { return v+semanasGuardadas <= semana })
		l, _ := os.ReadDir(dir)
		for _, f := range l {
			if v, err := strconv.ParseUint(strings.TrimSuffix(f.Name(), ".json"), 10, 32); err == nil && v+semanasGuardadas <= uint64(semana) {
				os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
	return a
}

// Encargos son los de los exámenes abiertos aquí, también los de las aspirantes, y los de lo que se está acordando: lo que nombran hace falta hasta que haya nota.
func (g *Guarda) Encargos() (r []Encargo) {
	for _, x := range g.Guardas() {
		for _, s := range x.Todas() {
			r = append(r, s.Encargo)
		}
	}
	return append(r, Lista{Fijan: g.fijan(0)}.Encargos()...)
}

// fijan es lo que enseña este servidor de las semanas que todavía se pueden examinar.
func (g *Guarda) fijan(ahora int64) []Fija {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := []Fija{}
	for _, v := range slices.Sorted(maps.Keys(g.acuerdos)) {
		if p := PlazosDe(g.red, v); ahora < p.Tope {
			l = append(l, g.acuerdos[v].VistaEn(p.Vuelta(ahora)))
		}
	}
	return l
}

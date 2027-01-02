package libro

import (
	"iter"
	"maps"
	"math"
	"math/big"

	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// La gente conocida de una semana es la que ya enseñaba a la IA de la red. Sumando lo de todos los puestos (Conocida), de ella sale a qué carrera se va (interno/ensenar) y qué aspirantes se examinan (interno/asiento); por puestos (PorPuestos), quién
// examina (interno/examenes). Cuentas nuevas se hacen las que se quieran, y trabajo se puede inventar. No decide cuánto se paga, ni a quién. Todo son sumas de enteros sobre datos públicos: a todos les sale lo mismo, los miren en el orden que
// los miren.

// LeerConocidos da la lista con la que nace una red (red.json, «historia»), desde su fichero.
func LeerConocidos(fichero []byte) (map[common.Address]int64, error) {
	h, err := leerInicial(fichero)
	if err != nil {
		return nil, err
	}
	return h.Puntos, nil
}

// SemanasDeLaLista son las que cuenta, como mucho, la lista con la que nace una red: en la primera entera, y en cada una un poco menos.
const SemanasDeLaLista = 52

// ConLista dice si en la gente conocida de esa semana entra la lista con la que nació la red: mientras nadie tenga historia y, después, mientras falte algún puesto por abrir su primera semana, hasta la 52.
func (h *Ensenaban) ConLista() bool {
	return h == nil || h.Normal != nil && h.Semanas < tipos.NumPuestos && h.Para < SemanasDeLaLista
}

// Conocida da la de una semana: la historia con la que se paga a las que aspiran (HistoriaDeEnsenar) y, en el sitio de cada puesto que aún no ha abierto ninguna, la lista con la que nació la red, igualada a una semana normal. nil: no hay nadie.
//
// Sin ella, el primer puesto que abriera tendría siete semanas después todo el peso, y si abriera siempre, ya no lo soltaría: los demás no llegarían a tener ninguna. Con ella empieza con una parte de nueve, como cualquiera. Pierde peso cada
// semana porque quienes están en la lista se irán yendo, y se acaba a la 52. Solo decide a qué carrera se va y qué aspirantes se examinan: lo que se cobra por enseñar a una que aspira sale de la historia, y de nada más.
func (r *Reglas) Conocida(h *Ensenaban) map[common.Address]int64 {
	if r.inicial == nil {
		return h.Conocida(nil)
	}
	return h.Conocida(r.inicial.Puntos)
}

// Conocida es lo mismo, con la lista que se diga.
func (h *Ensenaban) Conocida(lista map[common.Address]int64) map[common.Address]int64 {
	if h == nil {
		return lista
	}
	if !h.ConLista() || len(lista) == 0 {
		return h.De
	}
	// A cada cuenta, lo que tiene en la historia y ⌈su parte de la lista · normal · (9 − n)/n · (52 − semana)/52⌉. Hacia arriba: quien abriera siempre con una semana de tres unidades dejaría a cero a todos los de una lista de treinta, y sería
	// conocido solo él.
	todos := new(big.Int)
	for _, n := range lista {
		todos.Add(todos, big.NewInt(n))
	}
	n, uno := int64(h.Semanas), big.NewInt(1)
	por := new(big.Int).Mul(h.Normal, big.NewInt((tipos.NumPuestos-n)*(SemanasDeLaLista-int64(h.Para))))
	entre := todos.Mul(todos, big.NewInt(SemanasDeLaLista*n))
	l := maps.Clone(h.De)
	for d, suyo := range lista {
		x := new(big.Int).Mul(big.NewInt(suyo), por)
		x.Add(x, entre).Sub(x, uno).Quo(x, entre).Add(x, big.NewInt(l[d]))
		if !x.IsInt64() { // con cantidades que no junta nadie
			x.SetInt64(math.MaxInt64)
		}
		l[d] = x.Int64()
	}
	return l
}

// DePuesto es la gente conocida que viene de un mismo puesto. Para saber quién examina no se junta la de todos: cada puesto es una fila, y en cada vuelta sale una cuenta de cada una (examenes.Orden).
type DePuesto struct {
	Puesto int                      // de 1 a 9; 0 = de todos, si es la lista y no la ha abierto nadie
	Lista  bool                     // es la lista con la que nació la red: en el sitio de ese puesto, que aún no ha abierto ninguna semana con nota, o en el de todos, si no la ha abierto nadie
	Hizo   map[common.Address]int64 // lo que enseñó cada cuenta en esa semana, o sus puntos de la lista
}

// PorPuestos da la gente conocida de una semana, la de cada puesto aparte: los que enseñaron en la última semana con nota de cada uno y, por cada puesto que falta, la lista con la que nació la red, hasta la semana 52. Mientras no haya historia, la
// lista sola. Si no sale ninguna, no se conoce a nadie.
//
// Con la media de todas (Conocida), el sorteo de quién examina iba por el peso, y el de quien se ha ido se repartía entre los que siguen. Un puesto malo no se va: con el 15 % del peso, y yéndose una persona de cada 25 por semana, ponía él la nota
// de 12 semanas de cada cien. Así, de su fila sale una cuenta en cada vuelta, falten los que falten en las demás. En cada una va lo que se hizo, sin recortar: solo cuenta qué parte hizo cada cual.
func (r *Reglas) PorPuestos(h *Ensenaban) []DePuesto {
	if r.inicial == nil {
		return h.PorPuestos(nil)
	}
	return h.PorPuestos(r.inicial.Puntos)
}

// PorPuestos es lo mismo, con la lista que se diga.
func (h *Ensenaban) PorPuestos(lista map[common.Address]int64) (l []DePuesto) {
	if h == nil {
		if len(lista) > 0 {
			l = []DePuesto{{Lista: true, Hizo: lista}}
		}
		return l
	}
	for i, r := range h.deCada {
		if r != nil {
			l = append(l, DePuesto{Puesto: i + 1, Hizo: r.LoQueEnseno()})
		} else if h.Semanas > 0 && h.Para < SemanasDeLaLista && len(lista) > 0 {
			l = append(l, DePuesto{Puesto: i + 1, Lista: true, Hizo: lista})
		}
	}
	return l
}

// Apoyo de una carrera: lo que enseñaba la gente conocida que está en ella, y la que más de todas. Se compara lo que enseñaban, y no cuántas cuentas son: en veinte se reparte cualquiera.
type Apoyo struct {
	Peso  int64
	Mayor int64
}

// ApoyoDe es el de unas cuentas.
func ApoyoDe(conocida map[common.Address]int64, estan iter.Seq[common.Address]) (a Apoyo) {
	for d := range estan {
		if n := conocida[d]; n > 0 {
			a.Peso, a.Mayor = a.Peso+n, max(a.Mayor, n)
		}
	}
	return a
}

// Apoyos es el de cada carrera si cada cuenta cuenta solo en la que más ha hecho, y si en dos ha hecho lo mismo, en la de nombre menor: quien pasó un rato por la de otro no lo apoya. hizo es lo comprobado a cada cuenta, por carrera.
func Apoyos(conocida map[common.Address]int64, hizo map[string]map[common.Address]int64) map[string]Apoyo {
	donde := map[common.Address]string{}
	for id, l := range hizo {
		for d, n := range l {
			if ya, hay := donde[d]; n > 0 && (!hay || n > hizo[ya][d] || n == hizo[ya][d] && id < ya) {
				donde[d] = id
			}
		}
	}
	de := map[string]map[common.Address]bool{}
	for d, id := range donde {
		if de[id] == nil {
			de[id] = map[common.Address]bool{}
		}
		de[id][d] = true
	}
	l := map[string]Apoyo{}
	for id, estan := range de {
		l[id] = ApoyoDe(conocida, maps.Keys(estan))
	}
	return l
}

package libro

import (
	"iter"
	"maps"

	"github.com/ethereum/go-ethereum/common"
)

// La gente conocida de una semana es la que ya enseñaba a la IA de la red, con cuánto. Cuando hay varias carreras, de ella sale a cuál se va (interno/ensenar) y cuál se examina (interno/asiento): cuentas nuevas se hacen las que se quieran, y
// trabajo se puede inventar. No decide cuánto se paga, ni a quién. Todo son sumas de enteros sobre datos públicos: a todos les sale lo mismo, los miren en el orden que los miren.

// LeerConocidos da la lista con la que nace una red (red.json, «historia»), desde su fichero.
func LeerConocidos(fichero []byte) (map[common.Address]int64, error) {
	h, err := leerInicial(fichero)
	if err != nil {
		return nil, err
	}
	return h.Puntos, nil
}

// Conocida da la de una semana: la historia con la que se paga a las que aspiran (HistoriaDeEnsenar) o, mientras nadie haya cobrado por enseñar, la lista con la que nació la red. nil: no hay nadie.
func (r *Reglas) Conocida(h *Ensenaban) map[common.Address]int64 {
	switch {
	case h != nil:
		return h.De
	case r.inicial != nil:
		return r.inicial.Puntos
	}
	return nil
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

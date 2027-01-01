package aspirantes

import (
	"cmp"
	"io/fs"
	"path"
	"slices"
	"sync"

	"colmena/mejora"
)

// Presentada es una aspirante que alguien ha presentado, con quién y cuándo.
type Presentada struct {
	ID string
	Aspirante
	Cuenta string
	Ms     int64
}

// Fuente son las que conoce una puerta.
type Fuente interface {
	Todas() []Presentada // por orden de ID
	De(id string) (Aspirante, bool)
}

// Fijas es una lista que no cambia.
type Fijas []Aspirante

// Todas las de la lista.
func (l Fijas) Todas() (r []Presentada) {
	for _, a := range l {
		r = append(r, Presentada{ID: a.ID(), Aspirante: a})
	}
	slices.SortFunc(r, func(a, b Presentada) int { return cmp.Compare(a.ID, b.ID) })
	return r
}

// De busca una por su nombre.
func (l Fijas) De(id string) (Aspirante, bool) {
	for _, a := range l {
		if a.ID() == id {
			return a, true
		}
	}
	return Aspirante{}, false
}

// Dentro son las que trae el programa: las que se han enseñado ya de verdad. Una red puede nacer con una de ellas (red.json, «aspirante»), y a cualquiera le sirven de modelo para escribir otra.
var Dentro = sync.OnceValue(func() (l Fijas) {
	const donde = "datos/aspirantes"
	fs, err := fs.ReadDir(mejora.Codigo, donde)
	if err != nil {
		panic(err) // van dentro del programa
	}
	for _, f := range fs {
		b, err := mejora.Codigo.ReadFile(path.Join(donde, f.Name()))
		if err != nil {
			panic(err)
		}
		a, err := Leer(b)
		if err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		l = append(l, a)
	}
	return l
})

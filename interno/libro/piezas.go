package libro

import (
	"errors"
	"fmt"
	"maps"
	"runtime"
	"sync"
	"sync/atomic"

	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Pieza es un objeto firmado con sus acuses: lo que enseña un puesto y cualquiera puede comprobar solo.
type Pieza struct {
	Final tipos.Final `json:"final"`
	Sobre tipos.Sobre `json:"sobre"`
}

// Comprobar mira una pieza de cero: la firma del objeto, la de cada acuse, que sean de puestos distintos
// de esta red y que al menos seis llegaran a tiempo. No se fía de nada de lo que diga quien la entrega. Un
// acuse que no vale ni cuenta ni estorba: quien entregue la pieza no puede estropearla añadiendo basura.
func (r *Reglas) Comprobar(p Pieza) (Cerrado, error) {
	o, err := r.Leer(p.Sobre)
	if err != nil {
		return Cerrado{}, err
	}
	if p.Final.ID != o.ID || p.Final.T != o.Tipo {
		return Cerrado{}, errors.New("los acuses hablan de otro objeto")
	}
	if len(p.Final.Acuses) > 4*tipos.NumPuestos {
		return Cerrado{}, errors.New("trae demasiados acuses")
	}
	var l Acuses
	n := 0
	for _, s := range p.Final.Acuses {
		if a, err := r.LeerAcuse(s); err == nil {
			libre := l[a.Puesto] == nil
			if r.Juntar(o, &l, a) && libre {
				n++
			}
		}
	}
	ms, ok := r.MsFinal(o, &l)
	if !ok {
		return Cerrado{}, fmt.Errorf("no llega a %d acuses a tiempo (valen %d de %d)", tipos.Quorum, n, len(p.Final.Acuses))
	}
	return Cerrado{O: o, Ms: ms}, nil
}

// ComprobarConOtraLista mira una pieza que aquí no vale solo por quién es árbitro. La lista va en red.json, o sea, en cada versión del programa: la de los puestos
// cuando la acusaron pudo ser otra. Los seis acuses dicen que ellos sí la admitieron. false = no es por eso, o tampoco vale así.
func (r *Reglas) ComprobarConOtraLista(p Pieza, porque error) (Cerrado, bool) {
	var e *Error
	if !errors.As(porque, &e) || e.Codigo != "arbitro" {
		return Cerrado{}, false
	}
	a, err := sobre.Abrir(p.Sobre, p.Sobre.T)
	if err != nil {
		return Cerrado{}, false
	}
	l := maps.Clone(r.arbitros)
	if l[a.Quien] = !l[a.Quien]; !l[a.Quien] {
		delete(l, a.Quien)
	}
	c, err := r.conArbitros(l).Comprobar(p)
	return c, err == nil
}

// ComprobarTodas mira muchas piezas a la vez. malas explica las que no valen, por id.
func (r *Reglas) ComprobarTodas(l []Pieza) (buenas []Cerrado, malas map[string]error) {
	c := make([]Cerrado, len(l))
	e := make([]error, len(l))
	aLaVez(len(l), func(i int) { c[i], e[i] = r.Comprobar(l[i]) })
	malas = map[string]error{}
	for i := range l {
		if e[i] != nil {
			malas[l[i].Final.ID] = e[i]
		} else {
			buenas = append(buenas, c[i])
		}
	}
	return buenas, malas
}

// aLaVez reparte n trabajos independientes entre los núcleos. Cada uno escribe solo en su sitio, así
// que el resultado no depende de quién acabe antes.
func aLaVez(n int, f func(i int)) {
	h := min(runtime.GOMAXPROCS(0), n)
	if h <= 1 {
		for i := range n {
			f(i)
		}
		return
	}
	var sig atomic.Int64
	var g sync.WaitGroup
	for range h {
		g.Add(1)
		go func() {
			defer g.Done()
			for {
				i := int(sig.Add(1)) - 1
				if i >= n {
					return
				}
				f(i)
			}
		}()
	}
	g.Wait()
}

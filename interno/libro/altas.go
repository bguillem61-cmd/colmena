package libro

import (
	"sort"

	"github.com/ethereum/go-ethereum/common"
)

// Altas guarda las altas finales de cada ordenador, por orden de su primer turno.
type Altas struct {
	por map[common.Address][]*Objeto
	n   int
}

// Cuantas hay aquí, entre todos los ordenadores.
func (a *Altas) Cuantas() int { return a.n }

// Olvidar quita de aquí las que ya no valían al empezar ese turno, porque su ordenador había mandado otra después. Dice cuántas. La que vale se queda siempre, tenga los años que tenga.
func (a *Altas) Olvidar(turno uint64) (quitadas int) {
	for n, l := range a.por {
		if i := sort.Search(len(l), func(i int) bool { return l[i].Turno > turno }); i > 1 {
			a.por[n] = append([]*Objeto(nil), l[i-1:]...)
			quitadas += i - 1
		}
	}
	a.n -= quitadas
	return quitadas
}

func NuevasAltas() *Altas { return &Altas{por: map[common.Address][]*Objeto{}} }

// Poner añade un alta final. Si hubiera dos finales para el mismo turno vale la de menor id.
func (a *Altas) Poner(o *Objeto) {
	l := a.por[o.Quien]
	i := sort.Search(len(l), func(i int) bool { return l[i].Turno >= o.Turno })
	if i < len(l) && l[i].Turno == o.Turno {
		if o.ID < l[i].ID {
			l[i] = o
		}
		return
	}
	a.n++
	l = append(l, nil)
	copy(l[i+1:], l[i:])
	l[i] = o
	a.por[o.Quien] = l
}

// En devuelve el alta que vale para un nodo en un turno: la última con desde <= turno. nil si no hay.
func (a *Altas) En(nodo common.Address, turno uint64) *Objeto {
	l := a.por[nodo]
	i := sort.Search(len(l), func(i int) bool { return l[i].Turno > turno })
	if i == 0 {
		return nil
	}
	return l[i-1]
}

// Conoce dice si se ha visto alguna alta de ese nodo.
func (a *Altas) Conoce(nodo common.Address) bool { return len(a.por[nodo]) > 0 }

// De devuelve todas las altas conocidas de un nodo, de la más antigua a la más nueva.
func (a *Altas) De(nodo common.Address) []*Objeto { return a.por[nodo] }

// Nodos en orden de dirección.
func (a *Altas) Nodos() []common.Address {
	r := make([]common.Address, 0, len(a.por))
	for n := range a.por {
		r = append(r, n)
	}
	ordenarDirs(r)
	return r
}

// Activos en un turno: los que tienen un alta con al menos un hueco. En orden de dirección.
func (a *Altas) Activos(turno uint64) []common.Address {
	var r []common.Address
	for _, n := range a.Nodos() {
		if o := a.En(n, turno); o != nil && o.Alta.Huecos > 0 {
			r = append(r, n)
		}
	}
	return r
}

// PorCuenta junta los ordenadores activos en un turno por su cuenta de cobro, cada grupo en orden de dirección.
func (a *Altas) PorCuenta(turno uint64) map[common.Address][]common.Address {
	r := map[common.Address][]common.Address{}
	for _, n := range a.Activos(turno) {
		c := a.En(n, turno).Alta.Cuenta
		r[c] = append(r[c], n)
	}
	return r
}

// DeEpoca devuelve las altas que hacen falta para las cuentas de una época: las que valen en alguno de
// sus turnos o en el primero de la siguiente, que es cuando se repasa el último.
func (r *Reglas) DeEpoca(a *Altas, e uint32) []*Objeto {
	desde, hasta := r.Turnos(e)
	var s []*Objeto
	for _, n := range a.Nodos() {
		l := a.por[n]
		for i, o := range l {
			if o.Turno <= hasta && (i+1 == len(l) || l[i+1].Turno > desde) {
				s = append(s, o)
			}
		}
	}
	return s
}

package asiento

import (
	"context"
	"net/http"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Repaso es un recibo que le toca repasar a un ordenador: solo el intento a del hueco j. Lleva el acuse de
// este puesto: demuestra que lo tiene de verdad.
type Repaso struct {
	Recibo tipos.Sobre   `json:"recibo"`
	J      int           `json:"j"`
	A      int           `json:"a"`
	Acuses []tipos.Sobre `json:"acuses"`
}

type toca struct {
	id   string
	j, a int
}

// tabla dice, para un turno, qué recibos le tocan a cada ordenador.
type tabla struct {
	una      sync.Mutex
	hecha    bool
	altasV   uint64
	recibos  uint64
	historia *libro.Referencia
	por      map[common.Address][]toca
}

type tablas struct {
	mu    sync.Mutex
	m     map[uint64]*tabla
	n     map[uint64]uint64 // recibos guardados de cada turno: si cambia, la tabla se rehace
	orden []uint64
}

// tocar avisa de que ha entrado un recibo nuevo de un turno.
func (t *tablas) tocar(turno uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n == nil {
		t.n = map[uint64]uint64{}
	}
	if len(t.n) > 64 {
		clear(t.n)
	}
	t.n[turno]++
}

func (t *tablas) de(turno uint64) (*tabla, uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[uint64]*tabla{}
	}
	x := t.m[turno]
	if x == nil {
		x = &tabla{}
		t.m[turno] = x
		if t.orden = append(t.orden, turno); len(t.orden) > 8 {
			delete(t.m, t.orden[0])
			t.orden = t.orden[1:]
		}
	}
	return x, t.n[turno]
}

const (
	maxRepasos      = 256
	maxBytesRepasos = 24 << 20
)

// Repasos devuelve los recibos de un turno con acuse de este puesto que le tocan a un ordenador.
func (a *Asiento) Repasos(ctx context.Context, turno uint64, nodo common.Address) ([]Repaso, error) {
	actual := a.r.TurnoEn(a.ahora().Unix())
	if turno > actual || turno+1000 < actual || turno == 0 {
		return nil, no(http.StatusNotFound, "turno", "De ese turno no hay repasos.")
	}
	ronda := a.r.RondaRepaso(turno)
	if falta := time.Unix(azar.Instante(ronda), 0).Sub(a.ahora()); falta > 0 {
		return nil, no(http.StatusTooEarly, "pronto", "Todavía no se ha sorteado quién repasa ese turno.").en(falta)
	}
	az, err := a.azarDe(ctx, ronda)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "sin_azar", "Todavía no ha llegado el azar público de ese sorteo.").en(2 * time.Second)
	}
	e, _ := a.r.EpocaDeTurno(turno)
	h, sabida := a.historiaSabida(e)
	if !sabida { // no es una avería: con un 503 las puertas darían el puesto por caído y dejarían de llevarle recibos
		return nil, no(http.StatusTooEarly, "sin_historia", "Todavía no se sabe a quién le toca repasar: falta cerrar unas cuentas anteriores.").en(30 * time.Second)
	}
	// De los turnos de los que ya no se admite ningún repaso, nada. Para saber a quién le tocaba uno hay que mirar todos los trabajos de ese turno, y solo se recuerdan los últimos: con preguntar por turnos viejos, distintos
	// cada vez, un solo ordenador tenía ocupados a los nueve puestos.
	if a.ahora().Unix() > a.r.LimiteDictamen(turno) {
		return []Repaso{}, nil
	}
	l, err := a.tocaA(ctx, turno, az, nodo, h)
	if err != nil {
		return nil, a.averiado(err)
	}
	r := []Repaso{}
	total := 0
	for _, x := range l {
		if len(r) >= maxRepasos || total > maxBytesRepasos {
			break
		}
		g, err := a.alm.registro(x.id)
		if err != nil {
			continue
		}
		mio := g.de(a.yo)
		s, err := a.alm.sobre(x.id)
		if err != nil || mio == nil {
			continue
		}
		total += len(s.C)
		r = append(r, Repaso{Recibo: s, J: x.j, A: x.a, Acuses: []tipos.Sobre{a.alm.acuse(g.O, *mio)}})
	}
	return r, nil
}

// sinAlta dice si un ordenador que pregunta no está de alta en un turno. Puede no saberlo: dos copias de una misma cartera son para la red el mismo ordenador, y al apagar una se despide por las dos.
func (a *Asiento) sinAlta(nodo common.Address, turno uint64) bool {
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	o := a.altas.En(nodo, turno)
	return o == nil || o.Alta.Huecos == 0
}

func (a *Asiento) tocaA(ctx context.Context, turno uint64, az [32]byte, nodo common.Address, ref *libro.Referencia) ([]toca, error) {
	t, n := a.repasos.de(turno)
	v := a.altasV.Load()
	t.una.Lock()
	defer t.una.Unlock()
	if t.hecha && t.recibos == n && t.altasV == v && t.historia == ref {
		return t.por[nodo], nil
	}
	h := ref.Historia()
	por := map[common.Address][]toca{}
	if !h.Vacia() { // sin historia repasa solo el árbitro
		azT, err := a.azarDe(ctx, a.r.RondaTareas(turno))
		if err != nil {
			return nil, err
		}
		ids := a.alm.delTurno(turno, tipos.TRecibo, false)
		regs, err := a.alm.registros(ids)
		if err != nil {
			return nil, err
		}
		a.altasMu.RLock()
		activos := a.altas.PorCuenta(turno + 1)
		for _, id := range ids {
			if regs[id] == nil {
				continue
			}
			o := regs[id].O
			alta := a.altas.En(o.Quien, turno)
			if a.r.Valido(o, alta, azT) != "" {
				continue // lo que no vale ni se repasa ni se paga
			}
			if x, hay := a.r.Toca(az, o, alta.Alta.Cuenta); hay {
				for _, q := range a.r.Repasan(az, o, alta.Alta.Cuenta, h, activos) {
					por[q] = append(por[q], toca{id, x.J, x.A})
				}
			}
		}
		a.altasMu.RUnlock()
	}
	t.por, t.hecha, t.recibos, t.altasV, t.historia = por, true, n, v, ref
	return t.por[nodo], nil
}

// Alta es una línea de la lista pública de ordenadores activos.
type Alta struct {
	Nodo         string `json:"nodo"`
	Cuenta       string `json:"cuenta"`
	Huecos       int    `json:"huecos"`
	Desde        uint64 `json:"desde"`
	Clase        string `json:"clase,omitempty"`
	Motor        string `json:"motor,omitempty"`
	SO           string `json:"so,omitempty"`
	ClaveX       string `json:"clave_x,omitempty"`
	Identificado bool   `json:"identificado,omitempty"`
	ID           string `json:"id"`
}

// Altas activas en un turno, por orden de dirección.
func (a *Asiento) Altas(turno uint64) []Alta {
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	r := []Alta{}
	for _, n := range a.altas.Activos(turno) {
		o := a.altas.En(n, turno)
		r = append(r, Alta{Nodo: texto(n), Cuenta: texto(o.Alta.Cuenta), Huecos: o.Alta.Huecos, Desde: o.Turno, Clase: o.Alta.Clase,
			Motor: o.Alta.Motor, SO: o.Alta.SO, ClaveX: o.Alta.ClaveX, Identificado: o.Alta.Identificado, ID: o.ID})
	}
	return r
}

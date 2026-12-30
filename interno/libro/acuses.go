package libro

import (
	"errors"
	"sort"

	"colmena/interno/azar"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Acuse ya comprobado: un puesto dice que guarda un objeto y a qué hora le llegó.
type Acuse struct {
	Puesto int // 0..8
	Quien  common.Address
	Tipo   string
	ID     string
	Ms     int64
	S      tipos.Sobre
}

// LeerAcuse comprueba que lo firma quien ocupaba un puesto de esta red a la hora que dice el acuse. El de
// quien ya dejó su puesto, o el de quien todavía no lo tenía, no vale.
func (r *Reglas) LeerAcuse(s tipos.Sobre) (Acuse, error) {
	if len(s.C) > 2048 {
		return Acuse{}, fallo("grande", "acuse demasiado grande")
	}
	var a tipos.Acuse
	x, err := sobre.AbrirEn(s, tipos.TAcuse, &a)
	if err != nil {
		return Acuse{}, fallo("mensaje", "acuse no válido: %v", err)
	}
	if err := errors.Join(r.comun(a.V, a.Red), canonico(x.Cuerpo, a)); err != nil {
		return Acuse{}, primero(err)
	}
	if !EsID(a.ID) || a.Ms <= 0 || a.Ms > 1<<50 {
		return Acuse{}, fallo("acuse", "acuse con datos imposibles")
	}
	p, ok := r.Sillas().De(x.Quien, a.Ms/1000)
	if !ok {
		return Acuse{}, fallo("puesto", "el acuse no es de quien ocupaba un puesto de esta red a esa hora")
	}
	return Acuse{Puesto: p, Quien: x.Quien, Tipo: a.T, ID: a.ID, Ms: a.Ms, S: s}, nil
}

// Acuses de un mismo objeto, como mucho uno por puesto. El orden en que llegan da igual: juntar los
// mismos acuses en cualquier orden da siempre el mismo resultado.
type Acuses [tipos.NumPuestos]*Acuse

// Juntar añade un acuse de un objeto si cuenta (ver Cuenta) y dice si ha cambiado algo. Uno que no cuenta no
// quita el sitio a otro bueno del mismo puesto: si lo hiciera, quien tiene o tuvo un puesto podría borrar el
// trabajo de cualquiera firmando una hora imposible. Si un puesto firmó dos horas distintas vale siempre la
// más temprana y, a igual hora, la firma menor.
func (r *Reglas) Juntar(o *Objeto, l *Acuses, a Acuse) bool {
	if !r.Cuenta(o, &a) {
		return false
	}
	v := l[a.Puesto]
	if v != nil && (v.Ms < a.Ms || v.Ms == a.Ms && v.S.F <= a.S.F) && r.Cuenta(o, v) {
		return false
	}
	l[a.Puesto] = &a
	return true
}

// Lista en orden de puesto.
func (l *Acuses) Lista() []tipos.Sobre {
	var r []tipos.Sobre
	for _, a := range l {
		if a != nil {
			r = append(r, a.S)
		}
	}
	return r
}

// Plazo es la última milésima en la que vale un acuse de este objeto. false = sin límite.
func (r *Reglas) Plazo(o *Objeto) (int64, bool) {
	switch o.Tipo {
	case tipos.TNodo:
		return (r.InicioTurno(o.Turno)-MargenAlta)*1000 - 1, true
	case tipos.TRecibo:
		return r.LimiteRecibo(o.Turno) * 1000, true
	case tipos.TDictamen:
		return r.LimiteDictamen(o.Turno) * 1000, true
	case tipos.TVale:
		return r.LimiteVale(o.Turno) * 1000, true
	case tipos.TArbitraje:
		e, ok := r.EpocaDeTurno(o.Turno)
		if !ok {
			return 0, true
		}
		return r.CierreEntrega(e) * 1000, true
	}
	return 0, false
}

// Adelanto es lo que puede ir adelantado el reloj de un puesto, en milésimas.
const Adelanto = 2000

// Comienzo es la primera milésima en la que un puesto puede haber recibido este objeto: nadie tiene un
// recibo antes de que empiece su turno ni un repaso antes de su sorteo. Un acuse con una hora anterior no
// cuenta. Así quien ya perdió su puesto no puede, poniendo una hora vieja, dar por bueno lo que se hizo después.
func (r *Reglas) Comienzo(o *Objeto) int64 {
	switch o.Tipo {
	case tipos.TRecibo, tipos.TVale:
		return r.InicioTurno(o.Turno)*1000 - Adelanto
	case tipos.TDictamen, tipos.TArbitraje:
		return azar.Instante(r.RondaRepaso(o.Turno))*1000 - Adelanto
	case tipos.TNodo:
		if n := r.AntelacionAlta(); o.Turno > n {
			return r.InicioTurno(o.Turno-n) * 1000
		}
	}
	return 0
}

// AntelacionAlta: con cuántos turnos de antelación se puede pedir un alta. Una época, o mil turnos si es más.
func (r *Reglas) AntelacionAlta() uint64 {
	desde, hasta := r.Turnos(0)
	return max(1000, hasta-desde)
}

// Cuenta dice si un acuse vale para un objeto: es suyo, a una hora posible y de quien ocupaba entonces ese puesto. Si es
// el arbitraje de un puesto, a esa hora también debía ocuparlo quien lo firma.
func (r *Reglas) Cuenta(o *Objeto, a *Acuse) bool {
	if a == nil || a.ID != o.ID || a.Tipo != o.Tipo || a.Ms < r.Comienzo(o) || !r.ATiempo(o, a.Ms) {
		return false
	}
	p, ok := r.Sillas().De(a.Quien, a.Ms/1000)
	return ok && p == a.Puesto && (o.Tipo != tipos.TArbitraje || r.Arbitra(o, a.Ms/1000))
}

// Arbitra dice si quien firma un arbitraje podía hacerlo en un instante: es de red.json u ocupaba el puesto que dice.
func (r *Reglas) Arbitra(o *Objeto, unix int64) bool {
	if o.Dictamen.Puesto == 0 {
		return r.arbitros[o.Quien]
	}
	i, ok := r.Sillas().De(o.Quien, unix)
	return ok && i == o.Dictamen.Puesto-1
}

// ATiempo dice si un acuse de esa hora llega dentro del plazo de su objeto. Si la red acaba de cambiar de manos se puede
// volver a arbitrar lo que quedó sin pagar, los mismos 10 DIA que se admiten otra vez los trabajos. Se mira quién ocupaba
// los puestos a la hora del acuse: los cambios posteriores no lo alteran.
func (r *Reglas) ATiempo(o *Objeto, ms int64) bool {
	limite, hay := r.Plazo(o)
	if !hay || ms <= limite {
		return true
	}
	e, ok := r.EpocaDe(o)
	if !ok || o.Tipo != tipos.TArbitraje {
		return false
	}
	t, si := r.Sillas().cambioDeManos(r.InicioEpoca(e), ms/1000)
	return si && ms <= (t+DiasEntrega*r.Red.Perfil.Dia)*1000
}

// MsFinal dice cuándo se hizo final un objeto: la hora del sexto acuse más temprano de los que cuentan,
// como mucho uno por puesto. false = todavía no es final.
func (r *Reglas) MsFinal(o *Objeto, l *Acuses) (int64, bool) {
	var ms []int64
	for _, a := range l {
		if r.Cuenta(o, a) {
			ms = append(ms, a.Ms)
		}
	}
	if len(ms) < tipos.Quorum {
		return 0, false
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
	return ms[tipos.Quorum-1], true
}

// EpocaDe dice en qué época cuenta un objeto: siempre la de su turno. La hora de los acuses no decide
// nada aquí, porque dos puestos pueden conocer acuses distintos del mismo objeto.
func (r *Reglas) EpocaDe(o *Objeto) (uint32, bool) { return r.EpocaDeTurno(o.Turno) }

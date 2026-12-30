package libro

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"colmena/interno/perfil"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// CambioSilla dice quién ocupa una silla (0 a 8) desde una fecha. Es una línea de Liquidador.cambios.
type CambioSilla struct {
	Silla int
	Desde int64 // segundos unix
	Quien common.Address
}

// Periodo: quien ocupó una silla mientras Desde <= t < Hasta. Los nueve primeros titulares cuentan desde
// siempre: antes de ellos no hubo nadie.
type Periodo struct {
	Silla        int
	Quien        common.Address
	Desde, Hasta int64 // Hasta = SinFin si sigue sentado
	Primero      bool  // titular desde que nacieron los contratos
}

func (p Periodo) vale(unix int64) bool { return (p.Primero || p.Desde <= unix) && unix < p.Hasta }

// SinFin: nadie ha ocupado después esa silla.
const SinFin = int64(math.MaxInt64)

// Sillas es la historia de los nueve puestos: quién ocupó cada uno y cuándo. No cambia: si hay algo
// nuevo se hace otra. Con la misma lista, todos los programas juzgan igual los mismos acuses.
type Sillas struct {
	cambios []CambioSilla
	por     [tipos.NumPuestos][]Periodo
	de      map[common.Address][]Periodo
	al      int64
}

// NuevasSillas crea la historia a partir de la lista del contrato, que solo crece y va en orden. al es
// la hora de la cadena a la que se leyó: hasta ese momento no falta ningún cambio.
func NuevasSillas(l []CambioSilla, al int64) (*Sillas, error) {
	s := &Sillas{cambios: append([]CambioSilla(nil), l...), de: map[common.Address][]Periodo{}, al: al}
	if len(l) < tipos.NumPuestos {
		return nil, fmt.Errorf("la historia de los puestos está incompleta: trae %d cambios", len(l))
	}
	for k, c := range l {
		switch {
		case c.Silla < 0 || c.Silla >= tipos.NumPuestos || c.Quien == (common.Address{}):
			return nil, errors.New("la historia de los puestos trae un puesto que no existe")
		case k > 0 && c.Desde < l[k-1].Desde:
			return nil, errors.New("la historia de los puestos no está en orden")
		case k < tipos.NumPuestos && len(s.por[c.Silla]) > 0:
			return nil, errors.New("la historia de los puestos no empieza por los nueve primeros")
		}
		p := s.por[c.Silla]
		if n := len(p); n > 0 {
			if p[n-1].Quien == c.Quien {
				continue // un relevo por mayoría la renueva: sigue la misma persona, no ha cambiado de manos
			}
			p[n-1].Hasta = c.Desde
		}
		s.por[c.Silla] = append(p, Periodo{Silla: c.Silla, Quien: c.Quien, Desde: c.Desde, Hasta: SinFin, Primero: k < tipos.NumPuestos})
	}
	for _, l := range s.por {
		for _, p := range l {
			s.de[p.Quien] = append(s.de[p.Quien], p)
		}
	}
	return s, nil
}

// SillasDeRed son los nueve puestos de red.json, como si siempre hubieran estado. Solo se usan mientras
// no se haya podido leer la cadena ni una vez.
func SillasDeRed(red perfil.Red) (*Sillas, error) {
	if len(red.Puestos) != tipos.NumPuestos {
		return nil, fmt.Errorf("deben ser %d puestos y hay %d", tipos.NumPuestos, len(red.Puestos))
	}
	l := make([]CambioSilla, 0, tipos.NumPuestos)
	vistos := map[common.Address]bool{}
	for i, p := range red.Puestos {
		d, err := direccion(p.Dir, "puesto")
		if err != nil {
			return nil, err
		}
		if vistos[d] {
			return nil, errors.New("hay un puesto repetido")
		}
		vistos[d] = true
		l = append(l, CambioSilla{Silla: i, Quien: d})
	}
	return NuevasSillas(l, 0)
}

// De dice qué silla ocupaba una cuenta en un instante. El contrato no deja tener dos a la vez.
func (s *Sillas) De(quien common.Address, unix int64) (int, bool) {
	for _, p := range s.de[quien] {
		if p.vale(unix) {
			return p.Silla, true
		}
	}
	return 0, false
}

// Titular de una silla según lo último que se sabe.
func (s *Sillas) Titular(i int) Periodo { l := s.por[i]; return l[len(l)-1] }

// Silla que ocupa ahora una cuenta, según lo último que se sabe.
func (s *Sillas) Silla(quien common.Address) (int, bool) {
	for i := range s.por {
		if s.Titular(i).Quien == quien {
			return i, true
		}
	}
	return 0, false
}

// Alguna silla que haya ocupado una cuenta alguna vez: la última.
func (s *Sillas) Alguna(quien common.Address) (int, bool) {
	l := s.de[quien]
	if len(l) == 0 {
		return 0, false
	}
	m := l[0]
	for _, p := range l {
		if p.Desde >= m.Desde {
			m = p
		}
	}
	return m.Silla, true
}

// Cambios devuelve la lista entera, en orden.
func (s *Sillas) Cambios() []CambioSilla { return append([]CambioSilla(nil), s.cambios...) }

// Numero de cambios, contando los nueve primeros titulares.
func (s *Sillas) Numero() int { return len(s.cambios) }

// Al es la hora de la cadena hasta la que se sabe todo. 0 = solo se conoce red.json.
func (s *Sillas) Al() int64 { return s.al }

// Empieza dice si esta historia empieza igual que otra más corta: es la misma, con más cosas.
func (s *Sillas) Empieza(otra *Sillas) bool {
	if len(otra.cambios) > len(s.cambios) {
		return false
	}
	for i, c := range otra.cambios {
		if s.cambios[i] != c {
			return false
		}
	}
	return true
}

// CambioDeManos dice si la red ha cambiado de manos después de un instante: si de los nueve puestos de
// ahora quedan menos de cuatro de entonces, puede que nadie de los que firman hoy viera los trabajos de
// antes (un trabajo final lo guardan seis). desde es cuándo se sentó el sexto titular nuevo.
func (s *Sillas) CambioDeManos(despuesDe int64) (desde int64, si bool) {
	return s.cambioDeManos(despuesDe, SinFin-1)
}

// cambioDeManos es lo mismo con los titulares que había en un instante.
func (s *Sillas) cambioDeManos(despuesDe, unix int64) (desde int64, si bool) {
	var l []int64
	for _, h := range s.por {
		for _, p := range h {
			if p.vale(unix) && !p.Primero && p.Desde > despuesDe {
				l = append(l, p.Desde)
			}
		}
	}
	if len(l) < tipos.Quorum {
		return 0, false
	}
	sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
	return l[tipos.Quorum-1], true
}

// DiasReunir: DIA que se dejan a los puestos para copiarse lo entregado tras un cambio de manos.
const DiasReunir = 2

// Reabierta dice si la entrega de los trabajos ya finales de una época vuelve a estar abierta porque la red
// ha cambiado de manos después de que empezara, y desde cuándo. Los titulares nuevos pueden no haber visto
// esos trabajos, y quien los hizo guarda sus pruebas y puede volver a entregarlas.
func (r *Reglas) Reabierta(e uint32) (desde int64, si bool) {
	return r.Sillas().CambioDeManos(r.InicioEpoca(e))
}

// EntregaHasta es cuándo dejan los puestos de admitir de fuera objetos ya finales de una época. Normalmente
// es CierreEntrega; tras un cambio de manos, 10 DIA desde que se sentó el sexto titular nuevo. No decide qué
// acuses cuentan: eso depende solo de su hora.
func (r *Reglas) EntregaHasta(e uint32) int64 {
	m := r.CierreEntrega(e)
	if t, si := r.Reabierta(e); si {
		m = max(m, t+DiasEntrega*r.Red.Perfil.Dia)
	}
	return m
}

// CuentasDesde es cuándo se pueden cerrar las cuentas de una época: Madura o, tras un cambio de manos,
// cuando ha dado tiempo a volver a reunir sus trabajos.
func (r *Reglas) CuentasDesde(e uint32) int64 {
	m := r.Madura(e)
	if t, si := r.Reabierta(e); si {
		m = max(m, t+(DiasEntrega+DiasReunir)*r.Red.Perfil.Dia)
	}
	return m
}

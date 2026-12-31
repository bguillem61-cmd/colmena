package asiento

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// Examinable es lo que hay que examinar de una semana, según lo que ha comprobado este puesto.
type Examinable struct {
	Carrera  string
	Apunte   string // su último paso: el final si ya ha acabado, y si sigue, el último de esa semana
	Huella   string // de lo que había aprendido entonces
	Unidades map[common.Address]int64
}

// ErrTodavia: a los registros de una semana aún les puede faltar algo. Hay que volver a mirarlo.
var ErrTodavia = errors.New("todavía no están enteros los registros de esa semana")

// porQueNo dice de cada carrera con pasos de esa semana por qué no se pagaría, para los registros.
func (a *Asiento) porQueNo(ctx context.Context, e uint32, corte int64) error {
	var l []error
	desde, hasta, _ := tramoDe(a.r, e)
	for _, u := range a.c.Carreras.Todas() {
		if r := u.Registros.Antes(corte); r.Tiene(desde, hasta) {
			if por, err := pagable(ctx, a.comienzos(), r, e, nil); err != nil || por != "" {
				l = append(l, fmt.Errorf("la %.12s…: %s %w", u.Conf.ID, por, err))
			}
		}
	}
	return errors.Join(l...)
}

// ParaExaminar dice qué se examina de una semana: la carrera que se pagaría sin nota, contando lo que hubiera cerrado a esa hora (Unix), y hasta su último paso. A todos los
// puestos les sale lo mismo: es la regla de pagar, con la cadena cortada en el mismo sitio. Una carrera acaba con su semana, y su último paso se puede cerrar un poco tarde: si ya ha acabado, es ese, que
// es el que guardan las mesas. nil si esa semana no se enseñó nada que se pueda pagar.
func (a *Asiento) ParaExaminar(ctx context.Context, e uint32, hora int64) (*Examinable, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil
	}
	if a.c.Carreras.Mirado() < hora*1000 { // hay que haber preguntado a todos después de esa hora
		return nil, ErrTodavia
	}
	l := elegirA(ctx, a.c.Carreras, a.r, a.comienzos(), e, nil, hora*1000)
	switch {
	case l.falta != nil && (l.x == nil || l.s.T == 0 || a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia): // si ya hay una buena, a la otra se la espera lo mismo que para pagar
		return nil, errors.Join(ErrTodavia, l.falta)
	case l.x == nil:
		return nil, nil
	case l.s.T == 0: // hay carrera y a nadie se le ha comprobado nada: o no lo hay, o aquí falta otra
		if a.ahora().Unix() < a.r.CierreEntrega(e) {
			return nil, errors.Join(ErrTodavia, errors.New("en la única carrera que hay no se le ha comprobado trabajo a nadie"), a.porQueNo(ctx, e, hora*1000))
		}
		return nil, nil
	}
	u, ok := a.c.Carreras.La(l.x.Carrera)
	if !ok {
		return nil, ErrTodavia
	}
	x := a.UltimoPaso(u.Registros, e, hora)
	if x == nil {
		return nil, nil
	}
	return &Examinable{Carrera: l.x.Carrera, Apunte: x.ID, Huella: x.Huella, Unidades: l.s.Unidades}, nil
}

// UltimoPaso de una carrera que se examina por una semana, con lo que hubiera cerrado a esa hora (Unix).
func (a *Asiento) UltimoPaso(r *premios.Registros, e uint32, hora int64) *premios.Apunte {
	r = r.Antes(hora * 1000)
	if n := len(r.Cadena); n == 0 || !r.Cadena[n-1].Fin {
		_, hasta, _ := tramoDe(a.r, e)
		r = r.Antes(hasta)
	}
	for _, x := range slices.Backward(r.Cadena) {
		if x.Paso {
			return x
		}
	}
	return nil
}

package libro

import "cmp"

// Turno es lo que dice si una carrera va antes que otra de la misma semana. Todo sale de sus ajustes y de su cadena, y ahí no hay nada que se pueda apuntar de más para pasar delante: ni el trabajo ni quién está en ella.
type Turno struct {
	Sitio int    // el del puesto que la abrió, en el orden de esa semana (OrdenDeLaSemana)
	Fue   bool   // quien la abrió ya no ocupaba ese puesto al acabar la semana
	Dura  int64  // milésimas desde que se abrió hasta su último paso de la semana, mientras consta que fue la misma carrera (TurnoDe)
	Corta bool   // no llegó a durar un DIA
	ID    string // de la carrera
}

// Antes: primero, las que duraron un DIA o más, por el sitio de quien las abrió. Detrás, las demás, y de esas la que más duró. Con ese mínimo, una que muere a las pocas horas no deja sin cobrar a los de la segunda; y una honrada que llegó a durarlo
// solo la adelanta quien va antes en el sorteo. Si son del mismo puesto, primero la de quien lo ocupaba al acabar la semana, y después la que más duró: a quien se lo quitan a mitad le bastaba con escribir otra desde fuera, con fecha de cuando aún lo
// tenía, para cobrar él en vez de quien llega.
func (a Turno) Antes(b Turno) bool {
	sitio, fue, dura := cmp.Compare(a.Sitio, b.Sitio), 0, cmp.Compare(b.Dura, a.Dura)
	if a.Fue != b.Fue {
		if fue = -1; a.Fue {
			fue = 1
		}
	}
	switch {
	case a.Corta != b.Corta:
		return b.Corta
	case a.Corta:
		return cmp.Or(dura, sitio, fue, cmp.Compare(a.ID, b.ID)) < 0
	}
	return cmp.Or(sitio, fue, dura, cmp.Compare(a.ID, b.ID)) < 0
}

// TurnoDe es el de una carrera que abrió el puesto de ese sitio. Las horas, en milésimas: cuándo se abrió (premios.Conf.Desde) y su último paso de esa semana. Si antes tomó el mando otra mesa con los votos de la mitad del trabajo o menos
// (carreras.Semana.Pocos), el último de antes: si no, a quien va detrás le bastaba con el voto de una cuenta suya para alargar a solas una que se apagó a las pocas horas, y llevarse la semana de los que trabajaron en otra.
func (r *Reglas) TurnoDe(id string, sitio int, fue bool, abrio, ultimo int64) Turno {
	return Turno{sitio, fue, ultimo - abrio, ultimo-abrio < 1000*r.Red.Perfil.Dia, id}
}

// SemanaDeCarrera dice de qué semana es una carrera por cuándo se abrió, en milésimas. Cada una es de una sola, y la que se abre en el último rato de una ya es de la siguiente (ensenar.Semana); las de antes de que empiece la red son de la primera. Si
// bastara con tener pasos en una semana, con una que no acabara nunca se entraría en todas, aunque quien la abrió ya no tuviera el puesto. false: no dice cuándo, o no es de ninguna.
func (r *Reglas) SemanaDeCarrera(abrio int64) (e uint32, ok bool) {
	antes := 1000 * r.CortesiaCarreras()
	e, _ = r.EpocaEn(max(abrio/1000+r.CortesiaCarreras(), r.InicioEpoca(0)))
	return e, abrio > 0 && abrio < 1000*r.FinEpoca(e)-antes && (e == 0 || abrio >= 1000*r.InicioEpoca(e)-antes) // lo primero que se mira no cabe en e si es un disparate
}

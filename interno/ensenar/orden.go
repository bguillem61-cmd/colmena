package ensenar

import (
	"cmp"
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/tipos"
)

// Orden es el de los nueve puestos en cada semana (libro.OrdenDeLaSemana). Con varias carreras de la IA de la red se paga la del puesto que va antes, así que es a la que va todo el mundo, y por él se sabe también a quién le toca abrirla.
// Sale del azar público y del número de cada puesto: nada de lo que cuente una mesa lo cambia, ni la hora, ni los pasos, ni quién está dentro.
type Orden struct {
	Semana Semana
	Azar   azar.Fuente
	Puesto func(cuenta string, ms int64) (puesto int, ok bool) // el que ocupaba una cuenta en ese momento, desde 0
	Aspira func() bool                                         // si ahora se enseña a una aspirante: las suyas las abre cualquiera, y el orden no les vale. nil = no

	reloj  func() time.Time // solo para pruebas
	mu     sync.Mutex
	sitios map[int64][tipos.NumPuestos]int
	falta  time.Time // hasta cuándo no se vuelve a pedir un azar que no se ha conseguido
}

// ronda de la que sale el orden de una semana (libro.RondaDelOrden).
func (s Semana) ronda(e int64) uint64 { return azar.Ronda(s.Genesis + e*s.Dura - s.cortesia()) }

// abre es desde cuándo se abre la carrera de una semana: en cuanto acaba la de la anterior.
func (s Semana) abre(e int64) int64 { return s.Genesis + e*s.Dura - int64(s.margen()/time.Second) }

// mitad de una semana: desde entonces, lo enseñado en la que hay cuenta más que el orden.
func (s Semana) mitad(e int64) int64 { return s.Genesis + e*s.Dura + s.Dura/2 }

// Rato es lo que puede pasar sin que una carrera cierre un paso para que se la siga dando por en marcha aunque no se vea su mesa: una hora, o menos si la semana es corta. Un paso dura un cuarto de hora como mucho.
func (s Semana) Rato() time.Duration {
	return min(time.Hour, time.Duration(s.Dura)*time.Second/168)
}

// De da en qué sitio va cada puesto una semana, contando los dos desde 0. Cada semana se pide una sola vez.
func (o *Orden) De(ctx context.Context, e int64) ([tipos.NumPuestos]int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if s, ya := o.sitios[e]; ya {
		return s, nil
	}
	if time.Now().Before(o.falta) {
		return [tipos.NumPuestos]int{}, errors.New("hace un momento no contestaba nadie")
	}
	c, fin := context.WithTimeout(ctx, 10*time.Second)
	defer fin()
	v, err := o.Azar.Pedir(c, o.Semana.ronda(e))
	if err != nil {
		if ctx.Err() == nil {
			o.falta = time.Now().Add(min(30*time.Second, time.Duration(o.Semana.Dura/600)*time.Second)) // quien busca carrera no se queda parado en cada búsqueda
		}
		return [tipos.NumPuestos]int{}, err
	}
	if o.sitios == nil || len(o.sitios) > 100 {
		o.sitios = map[int64][tipos.NumPuestos]int{}
	}
	o.sitios[e] = libro.OrdenDeLaSemana(v.Azar)
	return o.sitios[e], nil
}

// vez dice por qué conviene más una carrera que otra. La de esta semana va antes que la de la siguiente, que ya se puede abrir en el último rato. Después, las que se abrieron cuando quedaba un DIA o más: con menos no llegan a durar lo que
// hace falta para que se pague la del puesto que va antes. Entre esas, la del puesto que va antes; si son del mismo, la que se abrió antes.
type vez struct {
	semana int64
	tarde  bool
	sitio  int
	desde  int64 // en milésimas
	id     string
}

func (t vez) antes(otra vez) bool {
	return cmp.Or(cmp.Compare(t.semana, otra.semana), antesSi(!t.tarde, !otra.tarde), cmp.Compare(t.sitio, otra.sitio), cmp.Compare(t.desde, otra.desde), cmp.Compare(t.id, otra.id)) < 0
}

// vez de una carrera que se pagaría. El error es que no se consigue el azar.
func (o *Orden) vez(ctx context.Context, m Mesa) (vez, error) {
	abrio, ahora, s := m.Desde/1000, time.Now(), o.Semana
	if o.reloj != nil {
		ahora = o.reloj()
	}
	t := vez{semana: s.De(abrio), tarde: 1000*s.fin(abrio)-m.Desde < 1000*(s.Dura/7), sitio: tipos.NumPuestos, desde: m.Desde, id: m.Carrera}
	switch { // la fecha la pone quien la abre, que puede ser cualquiera de los nueve: con una que no es la de ahora no se adelanta a nadie
	case t.semana > s.De(ahora.Unix()): // y su azar todavía no ha salido
		return t, nil
	case !m.copia && ahora.Unix() >= s.abre(t.semana+1): // tendría que haber acabado, diga lo que diga su mesa. La que se lleva aquí puede estar cerrando su último paso
		t.semana = math.MaxInt64
		return t, nil
	}
	sitios, err := o.De(ctx, t.semana)
	if i, ok := o.Puesto(m.Abre, max(m.Abrio, m.Desde)); ok {
		t.sitio = sitios[i]
	}
	return t, err
}

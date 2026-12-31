package asiento

import (
	"context"
	"errors"
	"sync"
	"time"

	"colmena/interno/notas"
)

// notasVistas recuerda la nota de cada semana. Lo que ya no puede cambiar no se vuelve a preguntar nunca; lo demás, de vez en cuando.
type notasVistas struct {
	mu sync.Mutex
	m  map[claveNota]notaVista
}

// claveNota es la nota: de una semana y de una aspirante, o de la IA de la red si va vacío.
type claveNota struct {
	aspirante string
	e         uint32
}

type notaVista struct {
	n     *notas.Aprobada
	firme bool
	hasta time.Time
}

// notaParaCerrar es la nota con la que se cierran las cuentas de una semana, y su mejora es la que se paga: la que dice, menos la que ya dijeron las anteriores. Si está aprobada y nadie da ya su fichero, se espera
// tanto como a los registros, y después se cierra como si no la hubiera; con las anteriores, igual. Todas las puertas lo guardan desde que se anuncia: solo pasa si se pierden todas a la vez, y sin esto no volvería a
// cobrar nadie, ni esa semana ni las siguientes.
func (a *Asiento) notaParaCerrar(ctx context.Context, e uint32) (*notas.Aprobada, error) {
	de := func(ctx context.Context, w uint32) (*notas.Aprobada, error) {
		n, err := a.notaDe(ctx, w)
		if errors.Is(err, notas.ErrSinFichero) && a.ahora().Unix() >= a.esperoHasta(e) {
			a.reg.Warn("cierro una semana sin contar una nota: está aprobada y nadie da su fichero", "epoca", e, "de_la", w, "error", err)
			return nil, nil
		}
		return n, err
	}
	n, err := de(ctx, e)
	if err != nil || n == nil {
		return nil, err
	}
	x := *n // la guardada dice lo que dice su fichero
	x.Mejora, err = notas.SinLoYaDicho(ctx, n, de)
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// notaDe busca la nota de una semana en el Registro. nil = no la hay. Para cerrar unas cuentas da siempre lo mismo: solo valen las aprobadas antes de que
// se pudieran cerrar.
func (a *Asiento) notaDe(ctx context.Context, e uint32) (*notas.Aprobada, error) {
	return a.notaDeIA(ctx, "", e)
}

// notaDeIA es lo mismo para una aspirante.
func (a *Asiento) notaDeIA(ctx context.Context, aspirante string, e uint32) (*notas.Aprobada, error) {
	de := claveNota{aspirante, e}
	if a.c.Red.Contratos.Registro == "" || a.c.Cadena == nil || a.c.Traer == nil {
		return nil, nil // en esta red no hay notas
	}
	a.notas.mu.Lock()
	v, hay := a.notas.m[de]
	a.notas.mu.Unlock()
	if hay && (v.firme || a.ahora().Before(v.hasta)) && (v.firme || a.ahora().Unix() < a.r.Madura(e)) {
		return v.n, nil
	}
	if aspirante != "" {
		if err := a.anunciadas.leer(ctx, a.c.Cadena, a.ahora(), a.t.Copiar); err != nil {
			return nil, err
		}
		if !a.anunciadas.tiene(aspirante, e) {
			return nil, nil
		}
	}
	c, fin := context.WithTimeout(ctx, 4*a.t.Peticion)
	defer fin()
	n, firme, err := notas.DeLaSemana(c, a.c.Red, a.c.Cadena, a.c.Traer, e, a.r.Madura(e), aspirante)
	if err != nil {
		return nil, err
	}
	a.notas.mu.Lock()
	defer a.notas.mu.Unlock()
	if a.notas.m == nil || len(a.notas.m) > 500 {
		a.notas.m = map[claveNota]notaVista{}
	}
	a.notas.m[de] = notaVista{n, firme, a.ahora().Add(a.t.Copiar)}
	return n, nil
}

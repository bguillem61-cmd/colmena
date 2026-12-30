package asiento

import (
	"context"
	"sync"
	"time"

	"colmena/interno/notas"
)

// notasVistas recuerda la nota de cada semana. Lo que ya no puede cambiar no se vuelve a preguntar nunca; lo demás, de vez en cuando.
type notasVistas struct {
	mu sync.Mutex
	m  map[uint32]notaVista
}

type notaVista struct {
	n     *notas.Aprobada
	firme bool
	hasta time.Time
}

// notaDe busca la nota de una semana en el Registro. nil = no la hay. Para cerrar unas cuentas da siempre lo mismo: solo valen las aprobadas antes de que
// se pudieran cerrar.
func (a *Asiento) notaDe(ctx context.Context, e uint32) (*notas.Aprobada, error) {
	if a.c.Red.Contratos.Registro == "" || a.c.Cadena == nil || a.c.Traer == nil {
		return nil, nil // en esta red no hay notas
	}
	a.notas.mu.Lock()
	v, hay := a.notas.m[e]
	a.notas.mu.Unlock()
	if hay && (v.firme || a.ahora().Before(v.hasta)) && (v.firme || a.ahora().Unix() < a.r.Madura(e)) {
		return v.n, nil
	}
	c, fin := context.WithTimeout(ctx, 4*a.t.Peticion)
	defer fin()
	n, firme, err := notas.DeLaSemana(c, a.c.Red, a.c.Cadena, a.c.Traer, e, a.r.Madura(e))
	if err != nil {
		return nil, err
	}
	a.notas.mu.Lock()
	defer a.notas.mu.Unlock()
	if a.notas.m == nil || len(a.notas.m) > 500 {
		a.notas.m = map[uint32]notaVista{}
	}
	a.notas.m[e] = notaVista{n, firme, a.ahora().Add(a.t.Copiar)}
	return n, nil
}

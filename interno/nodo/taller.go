package nodo

import (
	"context"
	"errors"
	"sync"
	"time"
)

// errCedido: el trabajo se ha cortado para atender a una persona o por una pausa. Se repite después.
var errCedido = errors.New("el trabajo deja paso y se repetirá después")

// taller reparte el único motor de IA: primero las personas, después las tareas.
type taller struct {
	mu       sync.Mutex
	cambio   chan struct{}
	personas int
	pausa    bool
	motivo   string
	cortar   context.CancelCauseFunc // trabajo en marcha
	rigido   bool                    // el trabajo en marcha no sabe quedarse quieto: en pausa se corta
	sitio    chan struct{}
}

func nuevoTaller() *taller {
	t := &taller{cambio: make(chan struct{}), sitio: make(chan struct{}, 1)}
	t.sitio <- struct{}{}
	return t
}

func (t *taller) avisar() { close(t.cambio); t.cambio = make(chan struct{}) }

func (t *taller) enPausa() (bool, string) { t.mu.Lock(); defer t.mu.Unlock(); return t.pausa, t.motivo }

func (t *taller) ocupadoPorPersonas() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.personas > 0 }

// pausar cambia la pausa y dice si ha cambiado algo.
func (t *taller) pausar(p bool, motivo string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.motivo = motivo
	if t.pausa == p {
		return false
	}
	t.pausa = p
	if p && t.rigido && t.cortar != nil {
		t.cortar(errCedido)
	}
	t.avisar()
	return true
}

// persona toma el motor para contestar a alguien. Corta la tarea en marcha.
func (t *taller) persona(ctx context.Context) (func(), error) {
	t.mu.Lock()
	t.personas++
	if t.cortar != nil {
		t.cortar(errCedido)
	}
	t.avisar()
	t.mu.Unlock()
	fuera := func() { t.mu.Lock(); t.personas--; t.avisar(); t.mu.Unlock() }
	select {
	case <-t.sitio:
	case <-ctx.Done():
		fuera()
		return nil, ctx.Err()
	}
	var una sync.Once
	return func() { una.Do(func() { t.sitio <- struct{}{}; fuera() }) }, nil
}

// esperar se queda quieto mientras haya pausa o personas. Devuelve false si se cancela.
func (t *taller) esperar(ctx context.Context) bool {
	for {
		t.mu.Lock()
		quieto, c := t.pausa || t.personas > 0, t.cambio
		t.mu.Unlock()
		if !quieto {
			return ctx.Err() == nil
		}
		select {
		case <-c:
		case <-ctx.Done():
			return false
		}
	}
}

// trabajo usa el motor para una tarea. Si llega una persona devuelve errCedido.
func (t *taller) trabajo(ctx context.Context, rigido bool, f func(context.Context) error) error {
	select {
	case <-t.sitio:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { t.sitio <- struct{}{} }()
	c, cortar := context.WithCancelCause(ctx)
	defer cortar(nil)
	t.mu.Lock()
	if t.personas > 0 || t.pausa {
		t.mu.Unlock()
		return errCedido
	}
	t.cortar, t.rigido = cortar, rigido
	t.mu.Unlock()
	err := f(c)
	t.mu.Lock()
	t.cortar = nil
	t.mu.Unlock()
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(c), errCedido) {
		return errCedido
	}
	return err
}

// respirar se llama entre dos fichas: durante una pausa el motor se queda quieto sin perder lo hecho.
// Devuelve cuánto ha durado la parada.
func (t *taller) respirar(ctx context.Context) time.Duration {
	var ini time.Time
	for {
		t.mu.Lock()
		quieto, c := t.pausa, t.cambio
		t.mu.Unlock()
		if !quieto || ctx.Err() != nil {
			break
		}
		if ini.IsZero() {
			ini = time.Now()
		}
		select {
		case <-c:
		case <-ctx.Done():
		}
	}
	if ini.IsZero() {
		return 0
	}
	return time.Since(ini)
}

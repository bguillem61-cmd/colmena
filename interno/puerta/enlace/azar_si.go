//go:build pruebas

package enlace

import (
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"colmena/interno/azar"
)

// Falso es un azar de mentira y previsible, SOLO para pruebas. Valor = sha256("rv1/azar-falso\n" +
// semilla + "\n" + ronda). Respeta la hora: una ronda no existe antes de su instante.
type Falso struct {
	Semilla string
	Ahora   func() time.Time                       // reloj de la prueba; nil = el normal
	Espera  func(d time.Duration) <-chan time.Time // nil = time.After
	Caido   atomic.Bool                            // simula que no hay azar
}

func azarFalso(s string) (azar.Fuente, error) { return &Falso{Semilla: s}, nil }

func (f *Falso) Pedir(ctx context.Context, ronda uint64) (azar.Valor, error) {
	if ronda == 0 {
		return azar.Valor{}, errors.New("ronda 0")
	}
	ahora, espera := f.Ahora, f.Espera
	if ahora == nil {
		ahora = time.Now
	}
	if espera == nil {
		espera = time.After
	}
	if d := time.Unix(azar.Instante(ronda), 0).Sub(ahora()); d > 0 {
		select {
		case <-ctx.Done():
			return azar.Valor{}, ctx.Err()
		case <-espera(d + 50*time.Millisecond):
		}
	}
	if f.Caido.Load() {
		return azar.Valor{}, errors.New("sin azar público (simulado)")
	}
	return azar.Valor{Ronda: ronda, Azar: sha256.Sum256([]byte("rv1/azar-falso\n" + f.Semilla + "\n" + strconv.FormatUint(ronda, 10)))}, nil
}

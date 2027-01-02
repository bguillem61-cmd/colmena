package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"colmena/interno/sobre"
)

// Cualquiera pone una puerta. Una que acepta y no contesta nunca, o que miente, no deja sin el fichero a quien lo pide.
func TestUnFicheroLlegaAunqueUnaPuertaSeQuedeColgada(t *testing.T) {
	bueno, fin := []byte(`{"v":1}`), make(chan struct{})
	puerta := func(f http.HandlerFunc) string {
		s := httptest.NewServer(f)
		t.Cleanup(s.Close)
		return s.URL
	}
	t.Cleanup(func() { close(fin) }) // antes de cerrarlas: se ejecuta al revés de como se apunta
	colgada := puerta(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-fin:
		case <-r.Context().Done():
		}
	})
	miente := puerta(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("otra cosa")) })
	sinEl := puerta(http.NotFound)
	buena := puerta(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(bueno) })
	antes := esperaPuerta
	esperaPuerta = 100 * time.Millisecond
	t.Cleanup(func() { esperaPuerta = antes })

	ctx, parar := context.WithTimeout(context.Background(), 5*time.Second)
	defer parar()
	empieza := time.Now()
	b, err := FicheroPorResumen(ctx, t.TempDir(), []string{colgada, miente, sinEl, colgada, buena}, sobre.ID(bueno))
	if err != nil || string(b) != string(bueno) || time.Since(empieza) > 3*time.Second {
		t.Errorf("a los %v: %q, %v", time.Since(empieza).Round(time.Millisecond), b, err)
	}
	// Si no lo da ninguna, se dice, y no más tarde de lo que se puede esperar.
	for que, l := range map[string][]string{"ninguna": nil, "no lo tienen": {miente, sinEl}, "no contestan": {colgada, colgada}} {
		ctx, parar := context.WithTimeout(context.Background(), 600*time.Millisecond)
		empieza := time.Now()
		if b, err := FicheroPorResumen(ctx, t.TempDir(), l, sobre.ID(bueno)); err == nil || time.Since(empieza) > 2*time.Second {
			t.Errorf("%s: %q, %v, a los %v", que, b, err, time.Since(empieza).Round(time.Millisecond))
		}
		parar()
	}
}

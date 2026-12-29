package motor

import (
	"context"
	"testing"
	"time"
)

// Cuánto tarda en empezar la segunda respuesta de una conversación: si el motor aprovecha lo leído, poco.
func TestRealSegundaPregunta(t *testing.T) {
	m, cfg := abrirReal(t)
	ctx := context.Background()
	l := []Mensaje{{"usuario", "Dime tres ideas de cena con lentejas."}}
	for i, q := range []string{"¿Cuál es la más rápida?", "Escríbeme la lista de la compra."} {
		e, err := Entrada(ctx, m, cfg.Manifiesto, l)
		if err != nil {
			t.Fatal(err)
		}
		ini, primera := time.Now(), time.Duration(0)
		r, err := m.Generar(ctx, Peticion{Entrada: e, MaxFichas: 60, Muestreo: muestreo(cfg.Manifiesto, int64(i+1), true)}, func(int32, string) {
			if primera == 0 {
				primera = time.Since(ini)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		x, _ := m.Texto(ctx, r.Fichas)
		t.Logf("entrada %d fichas, primera letra a los %.1f s, %d fichas en %.1f s", len(e), primera.Seconds(), len(r.Fichas), time.Since(ini).Seconds())
		l = append(l, Mensaje{"asistente", x}, Mensaje{"usuario", q})
	}
}

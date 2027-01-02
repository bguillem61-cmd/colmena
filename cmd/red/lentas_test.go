package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/examenes"
	"colmena/interno/vigencias"
)

// Lo que ha aprendido una carrera se le pide a las mesas anunciadas, y se anuncia quien quiere. Muchas que no contesten no pueden parar la vuelta de la que sale el examen de la IA de la red: se les pregunta a
// varias a la vez, un rato y no más, y por otro orden cada vez.
func TestLasMesasLentasNoParanElExamen(t *testing.T) {
	antes, rato := carreras.LimitesNormales.Peticion, ratoDeMesas
	carreras.LimitesNormales.Peticion, ratoDeMesas = 500*time.Millisecond, 700*time.Millisecond
	defer func() { carreras.LimitesNormales.Peticion, ratoDeMesas = antes, rato }()
	b := nuevoTribunal(t, 600)
	g := b.g[0]
	g.s.bajadas = &vigencias.Bajadas{HTTP: http.DefaultClient, Puertas: func() []string { return nil }}
	g.deNotas.sabidos, g.deNotas.listas = map[string]string{}, map[string]examenes.Lista{}
	for range 24 {
		lenta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			for r.Context().Err() == nil { // gotea
				w.Write([]byte{' '})
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
			}
		}))
		defer lenta.Close()
		g.s.o.mesas = append(g.s.o.mesas, lenta.URL)
	}
	ini := time.Now()
	if _, err := g.loAprendido(t.Context(), b.e.Carrera, b.e.Apunte, b.e.Huella); err == nil {
		t.Fatal("no lo tenía nadie")
	}
	if d := time.Since(ini); d > 2*time.Second {
		t.Errorf("con 24 mesas lentas tarda %s", d)
	}
}

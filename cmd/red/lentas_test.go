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
// varias a la vez, y a lo de una aspirante se le dedica un rato y no más.
func TestLasMesasLentasNoParanElExamen(t *testing.T) {
	antes, rato := carreras.LimitesNormales.Peticion, ratoDeAspirante
	carreras.LimitesNormales.Peticion, ratoDeAspirante = 500*time.Millisecond, 700*time.Millisecond
	defer func() { carreras.LimitesNormales.Peticion, ratoDeAspirante = antes, rato }()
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
	for que, tope := range map[string]time.Duration{"": 7 * time.Second, "una aspirante": 2 * time.Second} {
		ini := time.Now()
		if _, err := g.loAprendido(t.Context(), b.e.Carrera, b.e.Apunte, b.e.Huella, que != ""); err == nil {
			t.Fatal("no lo tenía nadie")
		}
		if d := time.Since(ini); d > tope {
			t.Errorf("«%s»: con 24 mesas lentas tarda %s", que, d)
		}
	}
}

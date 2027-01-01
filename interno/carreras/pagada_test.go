package carreras

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Una carrera ya pagada, cuando se quita, no se vuelve a bajar de quien todavía la tenga. Si no, los puestos se la pasan unos a otros: cada uno la quita al final de su vuelta, y en la siguiente la encuentra en otro que la acaba de bajar.
func TestLoPagadoNoSeVuelveABajar(t *testing.T) {
	c := deTresPasos(t, "una")
	var bajadas atomic.Int64
	mesa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/apuntes") {
			bajadas.Add(1)
		}
		c.ServeHTTP(w, r)
	}))
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL); x.Cada = time.Nanosecond })
	g.Pide(c.ID) // tenía una nota
	pagado := int64(0)
	defer g.Necesita(Necesidad{Viva: func(ms int64) bool { return ms >= pagado }})()
	g.Paso(t.Context())
	if _, ok := g.La(c.ID); !ok || bajadas.Load() == 0 {
		t.Fatal("no la ha bajado")
	}
	pagado = 9000
	g.Paso(t.Context())
	if _, ok := g.La(c.ID); ok {
		t.Fatal("pagado todo, sigue ocupando sitio")
	}
	antes := bajadas.Load()
	for range 5 {
		g.Paso(context.Background())
	}
	if n := bajadas.Load() - antes; n != 0 {
		t.Errorf("la ha vuelto a bajar %d veces", n)
	}
	// Si alguien la vuelve a pedir por su nombre, para comprobar unas cuentas, sí se baja.
	pagado = 0
	g.Pide(c.ID)
	if g.Paso(t.Context()); bajadas.Load() == antes {
		t.Error("ni pidiéndola se baja")
	}
}

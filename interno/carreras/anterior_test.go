package carreras

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/premios/falsa"
)

// Si los servidores se reinician justo al acabar la semana, el último paso solo lo tiene la mesa, que ya va por la carrera siguiente. Se le pide la de antes, con lo que escribieron los equipos: sin el final, esa
// semana se quedaba sin examen, porque de los pasos de antes ya no hay copia de lo aprendido.
func TestSePideElFinalDeLaCarreraAnterior(t *testing.T) {
	ctx, dir, ahora := t.Context(), t.TempDir(), time.UnixMilli(2500)
	vieja, nueva := abiertaPor(t, "la de la semana", quien("puesto 1"), 2), abiertaPor(t, "la siguiente", quien("puesto 1"), 1)
	var va atomic.Pointer[falsa.Carrera]
	var sabe atomic.Bool // dar la de antes
	va.Store(vieja)
	mesa := vigilar(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch c := r.URL.Query().Get("c"); {
		case c == "" || c == va.Load().ID:
			va.Load().ServeHTTP(w, r)
		case c == vieja.ID && sabe.Load():
			vieja.ServeHTTP(w, r)
		default:
			http.Error(w, "esa carrera ya ha acabado", http.StatusGone)
		}
	}))
	abre := func() *Guarda {
		return guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Dir, x.Mesas, x.Reservada, x.Ahora = dir, mesas(mesa.URL), delPuesto("puesto 1"), func() time.Time { return ahora }
		})
	}
	tiene := func(g *Guarda) (final bool, escritos int) {
		u, ok := g.La(vieja.ID)
		if !ok {
			t.Fatal("ya no la conoce")
		}
		return u.Registros.Cadena[len(u.Registros.Cadena)-1].Fin, g.escritosDe(vieja.ID)
	}
	g := abre()
	g.Paso(ctx)
	if fin, n := tiene(g); fin || n != 4 {
		t.Fatal("la prueba no empieza como tiene que empezar: ", fin, n)
	}
	vieja.Paso(3000, true, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}, {Quien: quien("b"), Fichas: 60, Por: quien("a")}})
	va.Store(nueva)
	g = abre() // se ha vuelto a encender, y la mesa ya va por la siguiente
	for range 2 {
		ahora = ahora.Add(time.Second)
		g.Paso(ctx)
	}
	if fin, _ := tiene(g); fin {
		t.Fatal("de una mesa que solo da la suya no puede saber el final")
	}
	if _, ok := g.La(nueva.ID); !ok {
		t.Error("por buscar la de antes no coge la de ahora")
	}
	sabe.Store(true)
	ahora = ahora.Add(time.Second)
	g.Paso(ctx)
	if fin, n := tiene(g); !fin || n != 6 {
		t.Errorf("sigue sin el final (%v), o sin lo que escribieron los equipos: %d", fin, n)
	}
	if h, err := En(ctx, http.DefaultClient, mesa.URL, vieja.ID, vieja.Ultimo()); err != nil || h.Paso != 3 {
		t.Errorf("quien examina no ve hasta dónde llegó: paso %d, %v", h.Paso, err)
	}
	// Con el final ya no se le pide a nadie, y lo de hace mucho, tampoco.
	antes := mesa.pedidas["/config"]
	ahora = ahora.Add(time.Second)
	g.Paso(ctx)
	if n := mesa.pedidas["/config"] - antes; n != 1 {
		t.Errorf("pide %d veces los ajustes: solo hacen falta los de la de ahora", n)
	}
}

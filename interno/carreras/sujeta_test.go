package carreras

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"colmena/interno/premios/falsa"
)

// La cadena con la que un puesto iba a pagar una semana (Sujeta) la tiene que poder dar entera a los demás hasta que se pague, también lo que escribieron los equipos: si no, se niega a otras por una que nadie más puede comprobar. Ataque: el que la abrió le hace
// pasarse a otra que llama igual a cosas distintas, y después a una que sigue a la primera, y ya no da sus ficheros. O llena de otras lo que se guarda al lado.
func TestLaCadenaConLaQueSeIbaAPagarSePuedeDarEntera(t *testing.T) {
	sirve := func(h http.Handler) string { s := httptest.NewServer(h); t.Cleanup(s.Close); return s.URL }
	for _, llena := range []bool{false, true} {
		ctx, a, b := t.Context(), quien("a"), quien("b")
		una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
		una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		tronco := una.Rama(t.TempDir())
		una, otra := tronco.Rama(t.TempDir()), tronco.Rama(t.TempDir())
		una.Paso(2000, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		otra.Paso(2000, true, []falsa.Aporte{{Quien: a, Fichas: 30, Por: b}})
		sigue := una.Rama(t.TempDir())
		sigue.Paso(2500, true, []falsa.Aporte{{Quien: b, Fichas: 10, Por: a}})
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Mesas, x.Reservada, x.Ahora = mesas(sirve(una)), delPuesto("puesto"), relojEn(3000)
			x.Mejor = func(context.Context, string, string, string) (bool, error) { return true, nil }
		})
		g.Paso(ctx)
		if s, err := g.Semana(ctx, una.ID, una.Ultimo(), 0, 9000); err != nil || s.T != 110 {
			t.Fatalf("%+v %v", s, err)
		}
		g.Sujeta(una.Ultimo())
		pasa := func(c *falsa.Carrera, ficheros bool) {
			t.Helper()
			g.c.Mesas = mesas(sirve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/fichero" && !ficheros {
					http.NotFound(w, r)
					return
				}
				c.ServeHTTP(w, r)
			})))
			g.Paso(ctx)
			if u, _ := g.La(c.ID); u.Registros.Ultimo() != c.Ultimo() {
				t.Fatal("la prueba no dice nada: no se pasa a la otra")
			}
		}
		pasa(otra, true)
		if llena {
			for range maxOtras + 2 {
				c := tronco.Rama(t.TempDir())
				c.Paso(2000, true, []falsa.Aporte{{Quien: a, Fichas: 50, Por: b}})
				if err := g.TraerAlLado(ctx, sirve(http.StripPrefix("/v1/carrera/"+c.ID, c)), c.ID, c.Ultimo()); err != nil {
					t.Fatal(err)
				}
			}
			if n := len(g.carrera(una.ID).cadenas()) - 1; n > maxOtras {
				t.Errorf("guarda %d al lado", n)
			}
		} else {
			pasa(sigue, false)
			g.Paso(ctx)
		}
		if _, ok := g.Con(una.ID, una.Ultimo()); !ok {
			t.Errorf("llenando=%v: ya no tiene la cadena con la que iba a pagar", llena)
		} else if err := g.Completar(ctx, "http://127.0.0.1:1", una.ID, una.Ultimo(), 0, 9000); err != nil {
			t.Errorf("llenando=%v: le faltan ficheros: %v", llena, err)
		}
	}
}

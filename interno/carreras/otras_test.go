package carreras

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// relojEn es uno que empieza a esa hora, en milésimas, y avanza un poco cada vez que se mira.
func relojEn(ms int64) func() time.Time {
	var pasa atomic.Int64
	return func() time.Time { return time.UnixMilli(ms + pasa.Add(1)) }
}

// Las apartes de una carrera: se piden por el apunte o por la huella por la que pasan, se comprueban con sus propios ficheros aunque se llamen igual que los de la otra, siguen ahí al volver a encender, y se van cuando la semana se cierra si nadie partió de ellas.
func TestLasOtrasCadenasSeGuardanAlLado(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	tronco := una.Rama(t.TempDir())
	otra, tercera := tronco.Rama(t.TempDir()), tronco.Rama(t.TempDir())
	una = tronco
	for i := range int64(3) {
		una.Paso(2000+i, i == 2, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		otra.Paso(2000+i, i == 2, []falsa.Aporte{{Quien: a, Fichas: 30, Por: b}})
		tercera.Paso(2000+i, i == 2, []falsa.Aporte{{Quien: a, Fichas: 50, Por: b}})
	}
	sirve := func(h http.Handler) string { s := httptest.NewServer(h); t.Cleanup(s.Close); return s.URL }
	puesto := func(c *falsa.Carrera) (*Guarda, string) {
		g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Reservada, x.Ahora = mesas(sirve(c)), delPuesto("puesto"), relojEn(3000) })
		g.Paso(ctx)
		m := http.NewServeMux()
		g.Rutas(m)
		return g, sirve(m)
	}
	g, _ := puesto(una)
	h, suya := puesto(otra)
	if s, err := g.Semana(ctx, una.ID, una.Ultimo(), 0, 9000); err != nil || s.T != 130 {
		t.Fatalf("la suya: %+v %v", s, err)
	}
	for range 2 { // la segunda vez ya está
		if err := g.TraerAlLado(ctx, suya, una.ID, otra.Ultimo()); err != nil {
			t.Fatal(err)
		}
	}
	if u, _ := g.La(una.ID); u.Registros.Ultimo() != una.Ultimo() {
		t.Fatal("la que se sigue ha cambiado")
	}
	if _, err := g.Semana(ctx, una.ID, otra.Ultimo(), 0, 9000); !errors.Is(err, premios.ErrFaltan) {
		t.Errorf("sin sus ficheros, que se llaman igual que los de la otra, dice %v", err)
	}
	if err := g.Completar(ctx, suya, una.ID, otra.Ultimo(), 0, 9000); err != nil {
		t.Fatal(err)
	}
	s, err := g.Semana(ctx, una.ID, otra.Ultimo(), 0, 9000)
	if err != nil || s.T != 190 {
		t.Fatalf("la de al lado: %+v %v", s, err)
	}
	if l, _ := filepath.Glob(filepath.Join(g.c.Dir, una.ID+alLado+"*", premios.DRespuestas, "*")); len(l) != 0 {
		t.Errorf("ya comprobada, sigue guardando %d ficheros", len(l))
	}
	// Otro puesto se la pide a este, que no la sigue: por el apunte, por la huella de un paso, o una que no tiene.
	m := http.NewServeMux()
	g.Rutas(m)
	deG := sirve(m)
	var huella string
	u, _ := h.La(una.ID)
	for _, e := range u.Registros.Cadena[:3] {
		huella = e.Huella
	}
	i, _ := puesto(tercera)
	if err := i.TraerAnterior(ctx, deG, una.ID, huella); err != nil {
		t.Error(err)
	}
	if r, ok := i.ConHuella(una.ID, huella); !ok || len(r.Cadena) != 3 {
		t.Errorf("por la huella: %v", ok)
	}
	if err := i.TraerAlLado(ctx, deG, una.ID, otra.Ultimo()); err != nil {
		t.Error(err)
	}
	if err := g.TraerAlLado(ctx, suya, una.ID, tercera.Ultimo()); err == nil {
		t.Error("dice que le ha dado una que no tiene")
	}
	if r, err := g.LaDe(ctx, suya, una.ID); err != nil || r == nil || r.Ultimo() != otra.Ultimo() {
		t.Errorf("la que sigue el otro: %v", err)
	}
	if r, err := h.LaDe(ctx, suya, una.ID); err != nil || r != nil {
		t.Errorf("si es la misma no hay nada que decir: %v %v", r, err)
	}
	// Al volver a encender sigue ahí, comprobada. Pagada la semana, se va; la otra, de la que partió una carrera de un puesto, no.
	deOtra := otra.Tras(t.TempDir(), "la siguiente", quien("puesto"), 3)
	deOtra.Paso(2500, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	if err := g.TraerAlLado(ctx, func() string {
		_, x := puesto(tercera)
		return x
	}(), una.ID, tercera.Ultimo()); err != nil {
		t.Fatal(err)
	}
	c := g.c
	c.Mesas, c.Limites = mesas(sirve(deOtra)), &g.l
	g2, err := Nueva(c)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := g2.Hecha(una.ID, otra.Ultimo(), 0, 9000); err != nil || s.T != 190 {
		t.Errorf("al volver a encender, la de al lado: %+v %v", s, err)
	}
	g2.Paso(ctx)
	pagada := false
	g2.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(int64) bool { return pagada }})
	hay := func() (una2, otra2 bool) {
		_, una2 = g2.Con(una.ID, otra.Ultimo())
		_, otra2 = g2.Con(una.ID, tercera.Ultimo())
		return
	}
	if x, y := hay(); !x || !y {
		t.Fatal("faltan las de al lado: ", x, y)
	}
	pagada = true
	if g2.Paso(ctx); true {
		if x, y := hay(); !x || y {
			t.Errorf("pagada la semana: la que alguien sigue está=%v, y la que no sigue nadie está=%v", x, y)
		}
	}
	g2.mu.Lock()
	g2.echar(g2.por[una.ID], "prueba")
	g2.mu.Unlock()
	if l, _ := filepath.Glob(filepath.Join(g2.c.Dir, una.ID+"*")); len(l) != 0 {
		t.Errorf("al quitar la carrera queda %v", l)
	}
}

// Ataque: cualquiera, sin ser un puesto, pone su mesa y enseña una carrera honrada en marcha con más de treinta pasos inventados detrás, firmados por él. Los enlaces están bien, así que un puesto los guarda; y cuando la mesa de verdad sigue, son tantos que
// no los dejaría. En cuanto el programa de la carrera dice que esa cadena no cumple las reglas, se cambia por la otra.
func TestUnaColaInventadaNoSeQuedaParaSiempre(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	buena := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	buena.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	mala := buena.Rama(t.TempDir())
	mala.Relevo(1001, quien("cualquiera"))
	for i := range int64(maxAtras + 1) {
		mala.Paso(1002+i, false, []falsa.Aporte{{Quien: quien("cualquiera"), Fichas: 1000, Por: quien("cualquiera 2")}})
	}
	buena.Paso(2000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	buena.Paso(2500, true, []falsa.Aporte{{Quien: b, Fichas: 100, Por: a}})
	m1, m2 := httptest.NewServer(mala), httptest.NewServer(buena)
	defer m1.Close()
	defer m2.Close()
	inventada := func(f string) bool {
		x, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(x), "enjambre/relevo")
	}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Reservada, x.Ahora = mesas(m1.URL), delPuesto("puesto"), relojEn(1100)
		x.Mejor = func(_ context.Context, _, una, otra string) (bool, error) {
			return inventada(una) && !inventada(otra), nil
		}
		x.Comprobar = func(_ context.Context, d string, _, _ int64) (Comprobada, error) {
			if inventada(filepath.Join(d, premios.FApuntes)) {
				return Comprobada{}, ErrNoCuadra
			}
			r, err := premios.Abrir(d, "")
			return Comprobada{Carrera: r.Conf.ID, Ultimo: r.Ultimo()}, err
		}
	})
	g.Paso(ctx)
	g.c.Mesas = mesas(m2.URL)
	g.Paso(ctx)
	u, _ := g.La(buena.ID)
	if u.Registros.Ultimo() != mala.Ultimo() {
		t.Skip("ya no la coge: no hay nada que mirar")
	}
	if _, err := g.Semana(ctx, buena.ID, u.Registros.Ultimo(), 0, 9000); !errors.Is(err, ErrNoCuadra) {
		t.Fatal(err)
	}
	g.Paso(ctx)
	if u, _ := g.La(buena.ID); u.Registros.Ultimo() != buena.Ultimo() {
		t.Error("se queda con la inventada, y esa carrera ya no se puede pagar")
	}
}

// La cadena con la que un puesto iba a pagar una semana no se tira porque aparezca otra mejor: sigue al lado, comprobada y con sus ficheros, hasta que se pague. Las demás que se dejan, sí.
func TestLaCadenaConLaQueSeIbaAPagarNoSeTira(t *testing.T) {
	for _, iba := range []bool{true, false} {
		ctx, a, b := t.Context(), quien("a"), quien("b")
		una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
		una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		mejor := una.Rama(t.TempDir())
		una.Paso(2000, true, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		mejor.Paso(2000, true, []falsa.Aporte{{Quien: a, Fichas: 30, Por: b}})
		m1, m2 := httptest.NewServer(una), httptest.NewServer(mejor)
		defer m1.Close()
		defer m2.Close()
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Mesas, x.Reservada, x.Ahora = mesas(m1.URL), delPuesto("puesto"), relojEn(3000)
			x.Mejor = func(context.Context, string, string, string) (bool, error) { return true, nil }
		})
		g.Paso(ctx)
		if _, err := g.Semana(ctx, una.ID, una.Ultimo(), 0, 9000); err != nil {
			t.Fatal(err)
		}
		if iba {
			g.Sujeta(una.Ultimo())
		}
		g.c.Mesas = mesas(m2.URL)
		g.Paso(ctx)
		if u, _ := g.La(una.ID); u.Registros.Ultimo() != mejor.Ultimo() {
			t.Fatal("no cambia a la mejor")
		}
		if _, ok := g.Con(una.ID, una.Ultimo()); ok != iba {
			t.Errorf("iba a pagar con ella=%v, y sigue ahí=%v", iba, ok)
		}
		if s, err := g.Hecha(una.ID, una.Ultimo(), 0, 9000); iba && (err != nil || s.T != 110) {
			t.Errorf("ya no está comprobada: %+v %v", s, err)
		}
		if err := g.Completar(ctx, "http://127.0.0.1:1", una.ID, una.Ultimo(), 0, 9000); iba && err != nil {
			t.Errorf("le faltan ficheros: %v", err)
		}
	}
}

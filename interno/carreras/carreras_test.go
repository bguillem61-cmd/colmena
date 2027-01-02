package carreras

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

func quien(n string) *ecdsa.PrivateKey { return redfalsa.Clave("carreras/" + n) }

// comprobadorFalso hace de «enjambre.cadena comprobar»: lee la carpeta que le dan y dice hasta dónde llega. veces cuenta las que se le llama.
type comprobadorFalso struct {
	veces atomic.Int32
	malas func(r *premios.Registros) []Mala
	falla error
}

func (c *comprobadorFalso) comprobar(_ context.Context, carpeta string, desde, hasta int64) (r Comprobada, err error) {
	c.veces.Add(1)
	if c.falla != nil {
		return r, c.falla
	}
	x, err := premios.Abrir(carpeta, "")
	if err != nil {
		return r, fmt.Errorf("%w: %w", ErrNoCuadra, err)
	}
	for _, y := range x.Escritos(desde, hasta) {
		b, err := premios.LeerEscrito(carpeta, y.Fichero)
		if err != nil || sobre.ID(b) != y.Sha256 {
			return r, fmt.Errorf("%w: falta %s", ErrNoCuadra, y.Fichero)
		}
	}
	r = Comprobada{Carrera: x.Conf.ID, Ultimo: x.Ultimo()}
	if c.malas != nil {
		r.Malas = c.malas(x)
	}
	return r, nil
}

// relojDePruebas anda a saltos en todas partes, como el de Windows, pero nunca da dos veces la misma hora: para Paso, dos vueltas seguidas dentro de un salto son la
// misma, y la segunda no la da. Con eso fallaba TestMesasMalas solo allí, en las mesas a las que se despacha en un momento.
func relojDePruebas() func() time.Time {
	var ultima atomic.Int64
	return func() time.Time {
		for {
			antes := ultima.Load()
			ahora := max(time.Now().Truncate(time.Second/64).UnixNano(), antes+1)
			if ultima.CompareAndSwap(antes, ahora) {
				return time.Unix(0, ahora)
			}
		}
	}
}

func guarda(t *testing.T, c *comprobadorFalso, cambiar func(*Config)) *Guarda {
	t.Helper()
	l := LimitesNormales
	l.Libre = 0 // que no dependa del disco que le quede a esta máquina
	cf := Config{Dir: filepath.Join(t.TempDir(), "carreras"), Limites: &l, Local: true, Interesa: func(premios.Conf) bool { return true }, Cobra: func(common.Address) bool { return true }, Comprobar: c.comprobar, Cada: time.Nanosecond, Ahora: relojDePruebas()}
	if cambiar != nil {
		cambiar(&cf)
	}
	g, err := Nueva(cf)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func mesas(us ...string) func(context.Context) []string {
	return func(context.Context) []string { return us }
}

// Una carrera de tres pasos: dos equipos que se repasan. El tercer paso es de la semana siguiente.
func deTresPasos(t *testing.T, nombre string) *falsa.Carrera {
	a, b := quien("a"), quien("b")
	c := falsa.Nueva(t.TempDir(), nombre, quien("mesa"), "")
	c.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: b, Fichas: 60, Por: a}})
	c.Paso(2000, false, []falsa.Aporte{{Quien: a, Fichas: 40, Por: b}})
	c.Paso(5000, true, []falsa.Aporte{{Quien: b, Fichas: 500, Por: a}})
	return c
}

// Lo que se baja de una mesa y lo que se baja de otro puesto da lo mismo, y no hace falta que la mesa siga viva.
func TestSeCopianSinLaMesa(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	uno := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas("http://127.0.0.1:1", mesa.URL+"/") })
	uno.Paso(ctx)
	m := http.NewServeMux()
	uno.Rutas(m)
	puerta := httptest.NewServer(m)
	defer puerta.Close()
	mesa.Close()
	dos := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Puestos = mesas(mesa.URL), func() []string { return []string{"", puerta.URL} }
	})
	dos.Paso(ctx)
	for i, g := range []*Guarda{uno, dos} {
		u, ok := g.La(c.ID)
		if !ok || len(u.Registros.Cadena) != 3 || u.Registros.Ultimo() != c.Ultimo() {
			t.Fatalf("el puesto %d no tiene la carrera entera", i)
		}
		s, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 5000)
		if err != nil {
			t.Fatal(i, err)
		}
		if s.T != 200 || s.Unidades[redfalsa.Dir(quien("a"))] != 140 || s.Unidades[redfalsa.Dir(quien("b"))] != 60 || s.Visto == 0 {
			t.Errorf("el puesto %d cuenta %+v", i, s)
		}
	}
	for _, f := range []string{premios.FAjustes, premios.FApuntes, premios.FBanco, premios.FManifiesto} {
		a, _ := os.ReadFile(filepath.Join(uno.c.Dir, c.ID, f))
		if b, _ := os.ReadFile(filepath.Join(dos.c.Dir, c.ID, f)); len(a) == 0 || string(a) != string(b) {
			t.Errorf("%s no es igual en los dos puestos", f)
		}
	}
}

// Una semana ya comprobada no se comprueba otra vez, ni al volver a arrancar. Y la cadena sigue por donde iba.
func TestSigueDondeIba(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	c := falsa.Nueva(t.TempDir(), "larga", quien("mesa"), "")
	for i := range 230 { // más de los que se piden de una vez
		c.Paso(int64(1000+i), false, []falsa.Aporte{{Quien: a, Fichas: 2, Por: b}, {Quien: b, Fichas: 2, Por: a}})
	}
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	f := &comprobadorFalso{}
	d := t.TempDir()
	poner := func(x *Config) { x.Dir, x.Mesas = d, mesas(mesa.URL) }
	g := guarda(t, f, poner)
	g.Paso(ctx)
	corte := c.Ultimo()
	for range 3 {
		if s, err := g.Semana(ctx, c.ID, corte, 0, 9999); err != nil || s.T != 920 {
			t.Fatal(s, err)
		}
	}
	c.Paso(3000, true, []falsa.Aporte{{Quien: a, Fichas: 50, Por: b}})
	// Se apagó mientras escribía: la última línea está a medias.
	x, _ := os.OpenFile(filepath.Join(d, c.ID, premios.FApuntes), os.O_APPEND|os.O_WRONLY, 0o644)
	x.WriteString(`{"c":"a me`)
	x.Close()
	if _, err := Nueva(Config{Dir: d, Interesa: g.c.Interesa, Cobra: g.c.Cobra, Comprobar: f.comprobar}); err != nil {
		t.Fatal(err)
	}
	g = guarda(t, f, poner)
	g.Paso(ctx)
	if u, ok := g.La(c.ID); !ok || u.Registros.Ultimo() != c.Ultimo() || len(u.Registros.Cadena) != 231 {
		t.Fatal("no ha seguido", ok)
	}
	g.Paso(ctx)
	if s, err := g.Semana(ctx, c.ID, corte, 0, 9999); err != nil || s.T != 920 {
		t.Fatal(s, err)
	}
	if n := f.veces.Load(); n > 2 {
		t.Errorf("la misma semana se ha comprobado %d veces", n)
	}
	if s, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); err != nil || s.T != 970 {
		t.Fatal(s, err)
	}
}

// Quien pone una nota falsa pierde toda la semana, y si los registros no cumplen las reglas de la carrera no hay nada que pagar.
func TestNotasFalsas(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	c := falsa.Nueva(t.TempDir(), "una", quien("mesa"), "")
	_, uno := c.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: b, Fichas: 60, Por: a}, {Quien: quien("c"), Fichas: 30, Por: b}})
	c.Paso(2000, true, []falsa.Aporte{{Quien: a, Fichas: 40, Por: b}})
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	f := &comprobadorFalso{malas: func(*premios.Registros) []Mala { return []Mala{{Nombre: uno[0], Cuenta: sobre.Dir(redfalsa.Dir(a))}} }}
	g := guarda(t, f, func(x *Config) {
		x.Mesas, x.Cobra = mesas(mesa.URL), func(d common.Address) bool { return d != redfalsa.Dir(quien("c")) }
	})
	g.Paso(ctx)
	s, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999)
	// El repaso de «a», que ha mentido, no vale: «b» se queda sin nadie que lo haya dado por bueno. Y «c» es de la empresa.
	if err != nil || len(s.Malas) != 1 || s.T != 0 || len(s.Unidades) != 0 {
		t.Fatal(s, err)
	}
	f.malas, f.falla = nil, fmt.Errorf("%w: un voto está repetido", ErrNoCuadra)
	for range 2 {
		if _, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 1500); !errors.Is(err, ErrNoCuadra) {
			t.Fatal(err)
		}
	}
	if n := f.veces.Load(); n != 2 {
		t.Errorf("unos registros que no cuadran se han mirado %d veces", n-1)
	}
	f.falla = errors.New("no hay memoria") // esto no es culpa de los registros
	if _, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 1600); err == nil || errors.Is(err, ErrNoCuadra) {
		t.Fatal(err)
	}
}

// Una mesa que miente, que esconde algo o que contesta a gotas no estorba: lo que falte lo da otra.
func TestMesasMalas(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	buena := httptest.NewServer(c)
	defer buena.Close()
	cambia := func(ruta string, por func(w http.ResponseWriter)) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path+"?"+r.URL.RawQuery, ruta) {
				por(w)
				return
			}
			c.ServeHTTP(w, r)
		}))
	}
	corto := &Limites{Total: 1 << 30, Carreras: 3, Peticion: 300 * time.Millisecond, Vuelta: 2 * time.Second, Python: time.Minute}
	for que, m := range map[string]*httptest.Server{
		"otras respuestas": cambia("/fichero", func(w http.ResponseWriter) { io.WriteString(w, "{}") }),
		"no enseña nada":   cambia("/fichero", func(w http.ResponseWriter) { w.WriteHeader(404) }),
		"otra cadena": cambia("/apuntes", func(w http.ResponseWriter) {
			io.WriteString(w, `{"apuntes":[{"t":"enjambre/paso","c":"e30","f":"0x"}]}`)
		}),
		"otros ejercicios":  cambia("/banco", func(w http.ResponseWriter) { io.WriteString(w, "{}") }),
		"no es una carrera": cambia("/config", func(w http.ResponseWriter) { io.WriteString(w, `{"id":"`+c.ID+`"}`) }),
		"a gotas": cambia("/fichero", func(w http.ResponseWriter) {
			for range 6000 { // cinco minutos cada fichero, si no se la corta
				if _, err := io.WriteString(w, " "); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
			}
		}),
		"sin fin": cambia("/config", func(w http.ResponseWriter) {
			b := make([]byte, 1<<20)
			for range 40 {
				if _, err := w.Write(b); err != nil {
					return
				}
			}
		}),
	} {
		t.Run(que, func(t *testing.T) {
			defer m.CloseClientConnections()
			g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Limites = mesas(m.URL), corto })
			t0 := time.Now()
			g.Paso(ctx)
			if d := time.Since(t0); d > time.Minute { // con los plazos de arriba son cuatro segundos: lo demás es para un ordenador muy lento
				t.Errorf("ha estado %s con ella", d)
			}
			if _, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); !errors.Is(err, premios.ErrFaltan) {
				t.Fatalf("con esa mesa sola: %v", err)
			}
			g.c.Mesas = mesas(m.URL, buena.URL)
			s, err := (*Semana)(nil), error(nil)
			for vuelta := 1; ; vuelta++ { // bastan dos; en un ordenador muy lento, a la buena le hacen falta más para darlo todo con esos plazos
				g.Paso(ctx)
				if s, err = g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); vuelta >= 2 && err == nil || time.Since(t0) > 3*time.Minute {
					break
				}
			}
			if err != nil || s.T != 700 {
				t.Fatalf("con otra que sí los da: %v %v", s, err)
			}
		})
	}
}

// Ni una carrera enorme ni muchas carreras llenan el disco.
func TestTopes(t *testing.T) {
	ctx := t.Context()
	a, b := quien("a"), quien("b")
	grande := falsa.Nueva(t.TempDir(), "grande", quien("mesa"), "")
	for i := range 40 {
		grande.Paso(int64(1000+i), false, []falsa.Aporte{{Quien: a, Fichas: 4000, Por: b}})
	}
	var us []string
	for i := range 6 {
		m := httptest.NewServer(deTresPasos(t, fmt.Sprint("otra ", i)))
		defer m.Close()
		us = append(us, m.URL)
	}
	m := httptest.NewServer(grande)
	defer m.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites = mesas(append(us, m.URL)...), &Limites{Total: 60_000, Carreras: 7, Peticion: time.Second, Vuelta: 20 * time.Second}
	})
	for range 3 {
		g.Paso(ctx)
	}
	if g.ocupa > 60_000 || g.ocupa < 20_000 {
		t.Errorf("ocupa %d bytes", g.ocupa)
	}
	// Con el disco casi lleno no se guarda nada más: lo que queda es para lo demás que hace un puesto.
	g = guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites = mesas(us...), &Limites{Total: 1 << 30, Libre: 1 << 60, Carreras: 7, Peticion: time.Second, Vuelta: 20 * time.Second}
	})
	if g.Paso(ctx); len(g.Todas()) != 0 {
		t.Error("guarda más con el disco lleno")
	}
	if err := g.cabe(1, false); err == nil || !strings.Contains(err.Error(), "al disco de este puesto le quedan") {
		t.Error(err)
	}
	g = guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites = mesas(us...), &Limites{Total: 1 << 30, Carreras: 4, Peticion: time.Second, Vuelta: 20 * time.Second}
	})
	g.Paso(ctx)
	if n := len(g.Todas()); n != 4 {
		t.Errorf("guarda %d carreras", n)
	}
	// Las que no se pagan en esta red ni se bajan.
	g = guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Interesa = mesas(us...), func(premios.Conf) bool { return false } })
	g.Paso(ctx)
	if n := len(g.Todas()); n != 0 {
		t.Errorf("guarda %d carreras que no se pagan", n)
	}
}

// Una carrera que se partió en dos: vengan en el orden que vengan, todos los puestos acaban en la misma rama, y la que no vale no entra.
func TestDosRamas(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("mesa"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: b, Fichas: 60, Por: a}})
	una.Paso(2000, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	otra := una.Rama(t.TempDir())
	otra.Relevo(2500, quien("otra mesa"))
	otra.Paso(3000, false, []falsa.Aporte{{Quien: b, Fichas: 500, Por: a}}) // esta es la buena
	for i := range 5 {
		una.Paso(int64(2600+i), false, []falsa.Aporte{{Quien: a, Fichas: 1000, Por: b}})
	}
	m1, m2 := httptest.NewServer(una), httptest.NewServer(otra)
	defer m1.Close()
	defer m2.Close()
	veces := 0
	mejor := func(_ context.Context, ajustes, x, y string) (bool, error) { // la buena, para esta prueba, es la que tiene un relevo
		veces++
		buena := func(f string) bool {
			d := t.TempDir()
			for n, de := range map[string]string{premios.FAjustes: ajustes, premios.FApuntes: f} {
				z, err := os.ReadFile(de)
				if err != nil {
					t.Fatal(err)
				}
				os.WriteFile(filepath.Join(d, n), z, 0o644)
			}
			r, err := premios.Abrir(d, "")
			if err != nil {
				t.Fatalf("una rama llega rota: %v", err)
			}
			return slices.ContainsFunc(r.Cadena, func(e *premios.Apunte) bool { return !e.Paso })
		}
		return !buena(x) && buena(y), nil
	}
	var unos []*Guarda
	for _, us := range [][]string{{m1.URL, m2.URL}, {m2.URL, m1.URL}, {m1.URL}} {
		g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mejor = mejor })
		for _, u := range us {
			g.c.Mesas = mesas(u)
			for range 2 {
				g.Paso(ctx)
			}
		}
		unos = append(unos, g)
	}
	if u, _ := unos[2].La(una.ID); u.Registros.Ultimo() != una.Ultimo() {
		t.Fatal("el que solo conoce una sigue otra")
	}
	m := http.NewServeMux()
	unos[0].Rutas(m)
	puerta := httptest.NewServer(m)
	defer puerta.Close()
	if err := unos[2].DePuesto(ctx, puerta.URL, una.ID); err != nil { // y se entera por otro puesto
		t.Fatal(err)
	}
	for i, g := range unos {
		u, _ := g.La(una.ID)
		if u.Registros.Ultimo() != otra.Ultimo() || len(u.Registros.Cadena) != 4 {
			t.Fatalf("el puesto %d sigue la rama mala", i)
		}
		if g.Paso(ctx); u.VistoHasta(2) == 0 || u.VistoHasta(4) < u.VistoHasta(2) || u.VistoHasta(5) != 0 {
			t.Error("no sabe cuándo supo de cada cosa")
		}
		s, err := g.Semana(ctx, una.ID, otra.Ultimo(), 0, 9999)
		if err != nil || s.T != 670 {
			t.Errorf("el puesto %d cuenta %+v %v", i, s, err)
		}
		if r, err := premios.Abrir(filepath.Join(g.c.Dir, una.ID), ""); err != nil || r.Ultimo() != otra.Ultimo() {
			t.Errorf("en el disco del puesto %d hay otra cosa: %v", i, err)
		}
	}
	if veces != 4 { // el tercero, dos: al enterarse de la buena y al volver a ver la mala. Ninguno mira dos veces el mismo par
		t.Errorf("se han comparado %d veces", veces)
	}
}

// Lo que ya se ha pagado, o de lo que partió otra carrera que abrió un puesto, no se cambia por otra rama aunque quien las compara diga que es mejor.
func TestLoFirmeNoCambiaDeRama(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	for _, c := range []struct {
		que    string
		pagado string // con qué apunte: el que tienen las dos, el último de aquí o el último de la otra
		sigue  int    // de tras cuántos pasos parte otra; 0 = ninguna
		abre   string // y quién la abrió
		si     bool
	}{
		{"sin nada apoyado encima", "", 0, "", true},
		{"pagada hasta después de separarse", "aquí", 0, "", false},
		{"pagada solo hasta antes", "las dos", 0, "", true},
		{"otra de un puesto parte de lo de después", "", 2, "puesto", false},
		{"otra de un puesto parte de lo que tienen las dos", "", 1, "puesto", true},
		{"cualquiera dice que parte de lo de después", "", 2, "listo", true},
		{"pagada la otra, aunque de la de aquí parta una de un puesto", "la otra", 2, "puesto", true},
	} {
		una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
		una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		pagado := map[string]string{"las dos": una.Ultimo()}
		rama := una.Rama(t.TempDir())
		una.Paso(1600, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		una.Paso(1700, true, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		rama.Paso(1500, false, []falsa.Aporte{{Quien: b, Fichas: 500, Por: a}})
		pagado["aquí"], pagado["la otra"] = una.Ultimo(), rama.Ultimo()
		m1, m2 := httptest.NewServer(una), httptest.NewServer(rama)
		us := []string{m1.URL}
		if c.sigue > 0 {
			otra := una.Tras(t.TempDir(), "la siguiente", quien(c.abre), c.sigue)
			otra.Paso(1800, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
			m3 := httptest.NewServer(otra)
			defer m3.Close()
			us = append(us, m3.URL)
		}
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Mesas, x.Mejor = mesas(us...), func(context.Context, string, string, string) (bool, error) { return true, nil }
			x.Reservada, x.Pagado = delPuesto("puesto"), func(context.Context, string) string { return pagado[c.pagado] }
			var pasa atomic.Int64
			x.Ahora = func() time.Time { return time.UnixMilli(2000 + pasa.Add(1)) }
		})
		g.Paso(ctx)
		if u, ok := g.La(una.ID); !ok || u.Registros.Ultimo() != una.Ultimo() || len(g.Todas()) != len(us) {
			t.Fatalf("%s: el andamio no copia las carreras", c.que)
		}
		g.c.Mesas = mesas(m2.URL)
		g.Paso(ctx)
		if u, _ := g.La(una.ID); (u.Registros.Ultimo() == rama.Ultimo()) != c.si {
			t.Errorf("%s: cambia %v", c.que, !c.si)
		}
		// La que se deja no se tira si una que abrió un puesto partió de ella: si no, quien enseñó en la siguiente no cobraría.
		if l := g.Todas(); c.sigue > 0 {
			i := slices.IndexFunc(l, func(u Una) bool { return u.Conf.SigueA == una.ID })
			if _, ok := g.ConHuella(una.ID, l[i].Conf.Huella); ok != (c.abre == "puesto") {
				t.Errorf("%s: se sabe de dónde partió la siguiente=%v", c.que, ok)
			}
		}
		m1.Close()
		m2.Close()
	}
}

// Un puesto que estaba apagado mientras los demás elegían una rama y la pagaban se pasa a ella al volver, pese lo que pese la suya y tenga lo larga que la tenga. Y no le basta con que alguien diga
// que la tiene: tiene que darla.
func TestSePasaALaRamaPagada(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	primero, pagada, mentira := una.Ultimo(), una.Rama(t.TempDir()), una.Rama(t.TempDir())
	pagada.Paso(1500, false, []falsa.Aporte{{Quien: b, Fichas: 10, Por: a}})
	pagado := pagada.Ultimo()
	pagada.Paso(1600, false, []falsa.Aporte{{Quien: b, Fichas: 10, Por: a}})
	mentira.Paso(1500, false, []falsa.Aporte{{Quien: b, Fichas: 9000, Por: a}})
	for i := range maxAtras + 5 {
		una.Paso(int64(2000+i), false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	}
	m1, m2 := httptest.NewServer(una), httptest.NewServer(pagada)
	m3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apuntes" && r.URL.Query().Get("solo") == "ids" {
			json.NewEncoder(w).Encode(map[string]any{"ids": []string{primero, mentira.Ultimo(), pagado}})
			return
		}
		mentira.ServeHTTP(w, r)
	}))
	defer m1.Close()
	defer m2.Close()
	defer m3.Close()
	sabe := "" // al principio aún no se ha pagado
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Mejor = mesas(m1.URL), func(context.Context, string, string, string) (bool, error) { return false, nil }
		x.Reservada, x.Pagado = delPuesto("puesto"), func(context.Context, string) string { return sabe }
		var pasa atomic.Int64
		x.Ahora = func() time.Time { return time.UnixMilli(3000 + pasa.Add(1)) }
	})
	mira := func(que string, mesa *httptest.Server, quiere string) {
		t.Helper()
		g.c.Mesas = mesas(mesa.URL)
		g.Paso(ctx)
		if u, ok := g.La(una.ID); !ok || u.Registros.Ultimo() != quiere {
			t.Fatal(que)
		}
	}
	mira("el andamio no copia la suya", m1, una.Ultimo())
	mira("sin pagar nada, la que ya tenía", m2, una.Ultimo())
	sabe = pagado
	mira("quien dice que tiene la pagada y da otra no la cambia", m3, una.Ultimo())
	mira("no se pasa a la que se ha pagado", m2, pagada.Ultimo())
	mira("y ya no vuelve a la suya", m1, pagada.Ultimo())
}

// Una rama que se separa mucho antes no sustituye nunca a la que ya se tenía, diga lo que diga quien las compara: se puede escribir a solas después. Pero a quien
// se enteró de todo de golpe, mucho más tarde, la primera que le enseñaron no lo ata: lo decide quien las compara.
func TestUnaRamaDeHaceMuchoNoVale(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	for _, caso := range []struct {
		atras  int
		cuando time.Duration
		si     bool
	}{{maxAtras, 0, true}, {maxAtras + 1, 0, false}, {maxAtras + 1, 2 * time.Hour, false}, {maxAtras + 1, 4 * time.Hour, true}} {
		atras := caso.atras
		una := falsa.Nueva(t.TempDir(), fmt.Sprint("una ", atras), quien("mesa"), "")
		una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		otra := una.Rama(t.TempDir())
		otra.Paso(1500, false, []falsa.Aporte{{Quien: b, Fichas: 500, Por: a}})
		for i := range atras {
			una.Paso(int64(2000+i), false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
		}
		m1, m2 := httptest.NewServer(una), httptest.NewServer(otra)
		defer m1.Close()
		defer m2.Close()
		veces := 0
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Mesas, x.Mejor = mesas(m1.URL), func(context.Context, string, string, string) (bool, error) { veces++; return true, nil }
			var pasa atomic.Int64
			x.Ahora = func() time.Time { return time.UnixMilli(3000 + pasa.Add(1)).Add(caso.cuando) }
		})
		g.Paso(ctx)
		g.c.Mesas = mesas(m2.URL)
		g.Paso(ctx)
		u, _ := g.La(una.ID)
		if cambia := u.Registros.Ultimo() == otra.Ultimo(); cambia != caso.si || veces != map[bool]int{true: 1}[cambia] {
			t.Errorf("con %d apuntes de más y sabido %v después: cambia %v, y se han comparado %d veces", atras, caso.cuando, cambia, veces)
		}
	}
}

// Lo que ya no necesita nadie se borra, y lo que está por pagar no.
func TestSeQuitaLoPagado(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	pagado := int64(0)
	quitar := g.Necesita(Necesidad{Viva: func(ms int64) bool { return ms >= pagado }})
	escritos := func() int {
		l, _ := filepath.Glob(filepath.Join(g.c.Dir, c.ID, premios.DRespuestas, "*"))
		return len(l)
	}
	if g.Paso(ctx); escritos() != 4 {
		t.Fatal(escritos())
	}
	pagado = 3000
	for range 2 {
		if g.Paso(ctx); escritos() != 1 {
			t.Fatalf("pagada la primera semana quedan %d", escritos())
		}
	}
	pagado = 9000
	g.Paso(ctx)
	if _, ok := g.La(c.ID); ok || escritos() != 0 {
		t.Error("pagado todo, sigue ocupando sitio")
	}
	quitar()
	if !g.viva(1) {
		t.Error("si no lo necesita nadie en concreto, no se borra")
	}
}

// Cuando queda poco sitio, lo primero que se va es lo que escribieron los equipos en semanas ya pagadas, y no se vuelve a bajar. Lo que está por pagar se queda. Y si aun así no cabe, se dice bien alto.
func TestSiFaltaSitioSeVaAntesLoPagado(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	var dice bytes.Buffer
	sitios := []string{mesa.URL}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Registro = func(context.Context) []string { return sitios }, slog.New(slog.NewTextHandler(&dice, nil))
	})
	g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return ms < 3000 }})
	escritos := func() int {
		l, _ := filepath.Glob(filepath.Join(g.c.Dir, c.ID, premios.DRespuestas, "*"))
		return len(l)
	}
	if g.Paso(ctx); escritos() != 4 {
		t.Fatal("habiendo sitio se guarda todo", escritos())
	}
	g.l.Total = g.ocupa + g.ocupa/20
	for range 3 {
		if g.Paso(ctx); escritos() != 1 {
			t.Fatalf("quedan %d de los que están por pagar, y es 1", escritos())
		}
	}
	if n := strings.Count(dice.String(), "queda poco disco"); n != 1 || strings.Contains(dice.String(), "SIN SITIO") {
		t.Errorf("lo dice %d veces: %s", n, &dice)
	}
	otra := httptest.NewServer(deTresPasos(t, "otra"))
	defer otra.Close()
	g.l.Total, sitios = 1, append(sitios, otra.URL)
	for range 2 {
		g.Paso(ctx)
	}
	if n := strings.Count(dice.String(), "SIN SITIO"); n != 1 {
		t.Errorf("dice %d veces que no cabe más: %s", n, &dice)
	}
}

// Con poco sitio tampoco se guarda lo de una semana que este servidor ya ha comprobado con todo lo que entra en ella: lo que sale se queda apuntado, y vuelve a servir para firmar sin tener los ficheros.
func TestSiFaltaSitioSeVaLoComprobado(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	f := &comprobadorFalso{}
	g := guarda(t, f, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	corte := int64(4000)                                                                                                     // en las cuentas de los pasos de 1000 y 2000 entra lo de antes de 4000
	g.Necesita(Necesidad{Prestado: true, Viva: func(int64) bool { return true }, Pagada: func(int64) bool { return false }}) // un servidor con puestos es también una puerta: prestar no puede quitarles el sitio a ellos
	g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Corte: func(ms int64) int64 {
		if ms < 3000 {
			return corte
		}
		return math.MaxInt64
	}})
	escritos := func() int {
		l, _ := filepath.Glob(filepath.Join(g.c.Dir, c.ID, premios.DRespuestas, "*"))
		return len(l)
	}
	g.Paso(ctx)
	u, _ := g.La(c.ID)
	g.l.Total = g.ocupa + g.ocupa/20
	if g.Paso(ctx); escritos() != 4 {
		t.Fatalf("quedan %d: lo que no se ha comprobado no se puede borrar", escritos())
	}
	antes := u.Registros.Hasta
	uno, _ := antes(u.Registros.Cadena[0].ID)
	if _, err := g.Semana(ctx, c.ID, uno.Ultimo(), 0, 3000); err != nil { // comprobada a medias, sin lo último que entra
		t.Fatal(err)
	}
	if g.Paso(ctx); escritos() != 4 {
		t.Fatalf("quedan %d: está comprobado, pero no hasta donde llegan las cuentas", escritos())
	}
	bueno := u.Registros.Antes(corte).Ultimo()
	s, err := g.Semana(ctx, c.ID, bueno, 0, 3000)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if g.Paso(ctx); escritos() != 1 {
			t.Fatalf("quedan %d, y es 1: el de la semana siguiente", escritos())
		}
	}
	veces := f.veces.Load()
	if otra, err := g.Semana(ctx, c.ID, bueno, 0, 3000); err != nil || otra.T != s.T || f.veces.Load() != veces {
		t.Errorf("para firmar tiene que valer lo ya comprobado: %v %v", otra, err)
	}
}

// La puerta no enseña nada que no sea de una carrera.
func TestLaPuertaSoloEnsenaRegistros(t *testing.T) {
	ctx, c := t.Context(), deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	g.Paso(ctx)
	if _, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(g.c.Dir, "secreto.json"), []byte("no"), 0o600)
	m := http.NewServeMux()
	g.Rutas(m)
	s := httptest.NewServer(m)
	defer s.Close()
	l, _ := filepath.Glob(filepath.Join(g.c.Dir, c.ID, premios.DRespuestas, "*"))
	uno := strings.TrimSuffix(filepath.Base(l[0]), premios.Comprimido)
	// Se guarda comprimido, y a cada cual le llega entero: a quien sabe abrirlo y a quien no.
	quiero, err := os.ReadFile(filepath.Join(c.Dir, premios.DRespuestas, uno))
	if i, _ := os.Stat(l[0]); err != nil || uno == filepath.Base(l[0]) || i.Size() >= int64(len(quiero)) {
		t.Errorf("no está comprimido: %s %v", l[0], err)
	}
	for _, sin := range []bool{false, true} {
		h := &http.Client{Transport: &http.Transport{DisableCompression: sin}}
		r, err := h.Get(s.URL + "/v1/carrera/" + c.ID + "/respuestas/" + uno)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		if r.Body.Close(); !bytes.Equal(b, quiero) || r.Uncompressed == sin {
			t.Errorf("sin comprimir %v: llegan %d bytes de %d", sin, len(b), len(quiero))
		}
	}
	for ruta, codigo := range map[string]int{
		"/v1/carreras": 200, "/v1/carrera/" + c.ID + "/config": 200, "/v1/carrera/" + c.ID + "/apuntes.jsonl": 200, "/v1/carrera/" + c.ID + "/respuestas/" + uno: 200,
		"/v1/carrera/" + c.ID + "/fichero?ruta=respuestas/" + uno: 200, "/v1/carrera/" + c.ID + "/apuntes?desde=2": 200, "/v1/carrera/" + c.ID + "/apuntes?desde=99999": 200, "/v1/carrera/" + c.ID + "/apuntes?desde=-4": 200,
		"/v1/carrera/" + c.ID + "/fichero?ruta=../secreto.json": 404, "/v1/carrera/" + c.ID + "/fichero?ruta=mesa.json": 404, "/v1/carrera/" + c.ID + "/respuestas/..%2f..%2fsecreto.json": 404, "/v1/carrera/..%2f/config": 404,
		"/v1/carrera/" + strings.Repeat("0", 64) + "/config": 404, "/v1/carrera/" + c.ID + "/semana-" + c.Ultimo()[:12] + "-0.json": 404,
	} {
		r, err := http.Get(s.URL + ruta)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != codigo {
			t.Errorf("%s contesta %d", ruta, r.StatusCode)
		}
	}
}

// Quien hace el cuaderno se lleva los registros con los que se ha comprobado una semana que ya ha acabado: siguen ahí aunque después se borren de su sitio. De una que todavía puede crecer, no; y si nadie se los
// lleva no queda nada de paso.
func TestLosRegistrosParaElCuaderno(t *testing.T) {
	mesa, d := httptest.NewServer(deTresPasos(t, "la buena")), t.TempDir()
	defer mesa.Close()
	var visto []int64
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Ahora = mesas(mesa.URL), func() time.Time { return time.UnixMilli(3500) }
		x.Llevarse = func(carpeta string, conf premios.Conf, desde int64) {
			visto = append(visto, desde)
			if err := os.Rename(carpeta, filepath.Join(d, conf.ID)); err != nil {
				t.Error(err)
			}
		}
	})
	g.Paso(t.Context())
	l := g.Todas()
	if len(l) != 1 {
		t.Fatal(l)
	}
	hasta := func(n int) string { return l[0].Registros.Cadena[n-1].ID }
	if _, err := g.Semana(t.Context(), l[0].Conf.ID, hasta(2), 0, 4000); err != nil || len(visto) != 0 {
		t.Fatalf("la semana no ha acabado, ni la carrera: %v %v", visto, err)
	}
	if _, err := g.Semana(t.Context(), l[0].Conf.ID, hasta(3), 4000, 8000); err != nil || len(visto) != 1 || visto[0] != 4000 {
		t.Fatalf("%v %v", visto, err)
	}
	if _, err := g.Semana(t.Context(), l[0].Conf.ID, hasta(3), 6000, 8000); err != nil || len(visto) != 1 {
		t.Fatalf("se lleva los de un rato en el que no enseñó nadie: %v %v", visto, err)
	}
	for _, x := range []string{premios.FAjustes, premios.FBanco, premios.FManifiesto, premios.FApuntes} {
		if !existe(filepath.Join(d, l[0].Conf.ID, x)) {
			t.Errorf("no se lleva %s", x)
		}
	}
	if f, _ := filepath.Glob(filepath.Join(d, l[0].Conf.ID, premios.DRespuestas, "*"+premios.Comprimido)); len(f) != 1 {
		t.Errorf("se lleva %d respuestas de esa semana", len(f))
	}
	if q, _ := filepath.Glob(filepath.Join(g.c.Dir, "*", "corte-*")); len(q) != 0 {
		t.Errorf("quedan carpetas de paso: %q", q)
	}
}

func existe(f string) bool { _, err := os.Stat(f); return err == nil }

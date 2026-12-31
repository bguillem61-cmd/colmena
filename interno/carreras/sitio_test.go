package carreras

import (
	"crypto/ecdsa"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// delPuesto: en estas pruebas ocupan un puesto quienes se llaman «puesto…».
func delPuesto(ks ...string) func(*premios.Registros) bool {
	return func(r *premios.Registros) bool {
		q, _, ok := r.Abrio()
		return ok && slices.ContainsFunc(ks, func(n string) bool { return q == redfalsa.Dir(quien(n)) })
	}
}

// vigilada es una mesa que apunta qué le piden.
type vigilada struct {
	*httptest.Server
	mu      sync.Mutex
	pedidas map[string]int
	bytes   int64
}

func (v *vigilada) cuantas(ruta string) int { v.mu.Lock(); defer v.mu.Unlock(); return v.pedidas[ruta] }

type cuentaBytes struct {
	http.ResponseWriter
	v *vigilada
}

func (c cuentaBytes) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.v.mu.Lock()
	c.v.bytes += int64(n)
	c.v.mu.Unlock()
	return n, err
}

func vigilar(t *testing.T, h http.Handler) *vigilada {
	v := &vigilada{pedidas: map[string]int{}}
	v.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		v.pedidas[r.URL.Path]++
		v.mu.Unlock()
		h.ServeHTTP(cuentaBytes{w, v}, r)
	}))
	t.Cleanup(v.Close)
	return v
}

func abiertaPor(t *testing.T, nombre string, abre *ecdsa.PrivateKey, pasos int) *falsa.Carrera {
	c := falsa.Nueva(t.TempDir(), nombre, abre, "")
	for i := range pasos {
		c.Paso(int64(1000*(i+1)), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}, {Quien: quien("b"), Fichas: 60, Por: quien("a")}})
	}
	return c
}

// Inventarse carreras no cuesta nada: ni las vacías ni las que se firma uno mismo quitan el sitio a la que abrió un puesto. De ellas no se bajan ejercicios ni
// respuestas, y pasado un rato dejan el sitio a otra.
func TestElSitioEsDeLaQueAbreUnPuesto(t *testing.T) {
	ctx, ahora := t.Context(), time.Unix(1_800_000_000, 0)
	var humo []*vigilada
	var us []string
	for i := range 20 {
		humo = append(humo, vigilar(t, abiertaPor(t, fmt.Sprint("humo ", i), quien(fmt.Sprint("listo ", i)), i%3))) // de tres, una vacía
		us = append(us, humo[i].URL)
	}
	l := &Limites{Total: 1 << 30, Carreras: 5, Seguidas: 2, Sueltas: 4, Suelta: 1 << 20, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Ahora = mesas(us...), l, delPuesto("puesto 1", "puesto 2"), func() time.Time { return ahora }
	})
	for range 3 {
		g.Paso(ctx)
		ahora = ahora.Add(time.Minute)
	}
	estan := func() (l []string) {
		for _, u := range g.Todas() {
			l = append(l, u.Conf.Nombre)
		}
		slices.Sort(l)
		return l
	}
	antes := estan()
	if len(antes) != 4 {
		t.Fatalf("de las que se firma cualquiera se guardan cuatro: %q", antes)
	}
	for i, v := range humo {
		if n := v.cuantas("/banco.jsonl") + v.cuantas("/manifiesto.json") + v.cuantas("/fichero"); n > 0 {
			t.Errorf("de «humo %d» se ha bajado lo que no hace falta", i)
		}
	}
	// Llegan las de los puestos, con todo lleno: caben, y enteras.
	buena, otra := abiertaPor(t, "la buena", quien("puesto 1"), 3), abiertaPor(t, "otra buena", quien("puesto 2"), 1)
	us = append(us, vigilar(t, buena).URL, vigilar(t, otra).URL)
	g.c.Mesas = mesas(us...)
	g.Paso(ctx)
	if e := estan(); len(e) != 5 || !slices.Contains(e, "la buena") || !slices.Contains(e, "otra buena") {
		t.Fatalf("no han cabido: %q", e)
	}
	if s, err := g.Semana(ctx, buena.ID, buena.Ultimo(), 0, 9999); err != nil || s.T != 480 {
		t.Fatalf("la buena no se puede contar: %v %v", s, err)
	}
	// Las demás van dejando el sitio unas a otras, pero solo pasada una hora, y nunca echan a las buenas.
	e := estan()
	if g.Paso(ctx); !slices.Equal(e, estan()) {
		t.Errorf("antes de una hora: %q y %q", e, estan())
	}
	ahora = ahora.Add(61 * time.Minute)
	if g.Paso(ctx); slices.Equal(e, estan()) || !slices.Contains(estan(), "la buena") || !slices.Contains(estan(), "otra buena") {
		t.Errorf("después: %q", estan())
	}
	// Con todos los sitios reservados ocupados no se echa a ninguna. Y una misma cuenta no se queda con todos.
	l.Carreras, l.Sueltas = 3, 4
	mas := []string{}
	for i := range 4 {
		mas = append(mas, vigilar(t, abiertaPor(t, fmt.Sprint("de más ", i), quien("puesto 1"), 1)).URL)
	}
	g = guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada = mesas(append(mas, us[len(us)-1])...), l, delPuesto("puesto 1", "puesto 2")
	})
	g.Paso(ctx)
	g.Paso(ctx)
	if e := estan(); len(e) != 3 || !slices.Contains(e, "otra buena") {
		t.Errorf("un puesto con muchas carreras deja sin sitio a otro: %q", e)
	}
}

// La que no abrió un puesto se guarda con todo si hace falta por su nombre: porque una nota aprobada habla de ella.
func TestSePidePorSuNombre(t *testing.T) {
	ctx := t.Context()
	c := abiertaPor(t, "de una persona", quien("persona"), 2)
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Reservada = mesas(vigilar(t, c).URL), delPuesto("puesto 1") })
	g.Paso(ctx)
	if _, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); err == nil {
		t.Fatal("de momento solo se guarda su cadena")
	}
	if v, comprobado, ok := g.PasoComprobado(c.ID, c.Ultimo()); !ok || comprobado || v.Ms != 2000 {
		t.Error("con la cadena se sabe cuándo se cerró cada paso, que es lo que hace falta para mirar una nota")
	}
	g.Pide(c.ID)
	g.Paso(ctx)
	if s, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); err != nil || s.T != 320 {
		t.Fatal(s, err)
	}
	for i := range 3 * maxPedidas {
		g.Pide(fmt.Sprintf("%064x", i))
	}
	if g.Pide("../nada"); len(g.pedidas) != maxPedidas {
		t.Errorf("se piden %d a la vez", len(g.pedidas))
	}
}

// Al volver a arrancar, las carpetas sin un paso que hubiera de antes no ocupan sitio, y lo que se quedó a medio borrar se borra.
func TestAlArrancarNoHayHumo(t *testing.T) {
	d := t.TempDir()
	for i := range 8 {
		c := abiertaPor(t, fmt.Sprint("humo ", i), quien("listo"), 0)
		if err := os.CopyFS(filepath.Join(d, c.ID), os.DirFS(c.Dir)); err != nil {
			t.Fatal(err)
		}
	}
	medias := filepath.Join(d, strings.Repeat("a", 64)+echada+"1")
	if err := os.MkdirAll(medias, 0o755); err != nil {
		t.Fatal(err)
	}
	buena := abiertaPor(t, "la buena", quien("puesto 1"), 1)
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Dir, x.Mesas, x.Reservada = d, mesas(vigilar(t, buena).URL), delPuesto("puesto 1") })
	if n := len(g.Todas()); n != 0 {
		t.Errorf("quedan %d vacías", n)
	}
	g.Paso(t.Context())
	l, _ := os.ReadDir(d)
	if _, ok := g.La(buena.ID); !ok || len(l) != 1 {
		t.Errorf("%d carpetas", len(l))
	}
}

// A quien solo da cosas que no valen se le corta por hoy. Con otro nombre es el mismo sitio. A quien enseña una buena, no.
func TestNoSeBajaSinParar(t *testing.T) {
	ctx, ahora := t.Context(), time.Unix(1_800_000_000, 0)
	c := deTresPasos(t, "una")
	basura := vigilar(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fichero") || strings.HasPrefix(r.URL.Path, "/banco") {
			io.WriteString(w, strings.Repeat("x", 40_000))
			return
		}
		c.ServeHTTP(w, r)
	}))
	humo := vigilar(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, strings.Repeat("x", 40_000)) }))
	buena := vigilar(t, c)
	l := &Limites{Total: 1 << 30, Carreras: 3, EnBalde: 100_000, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	otroNombre := strings.Replace(humo.URL, "127.0.0.1", "localhost", 1)
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Ahora, x.Reservada = mesas(basura.URL, humo.URL, otroNombre), l, func() time.Time { return ahora }, delPuesto("mesa")
	})
	for range 12 {
		g.Paso(ctx)
		ahora = ahora.Add(time.Minute)
	}
	a, b := basura.bytes, humo.bytes
	if a > 400_000 || b > 400_000 || a < 100_000 {
		t.Errorf("se han bajado %d y %d bytes que no valían, y el tope es de 100.000", a, b)
	}
	g.c.Mesas = mesas(basura.URL, buena.URL)
	for range 3 {
		g.Paso(ctx)
		ahora = ahora.Add(time.Second)
	}
	if s, err := g.Semana(ctx, c.ID, c.Ultimo(), 0, 9999); err != nil || s.T != 700 {
		t.Fatalf("la buena no se ha podido copiar: %v %v", s, err)
	}
	for range 30 { // y a ella no se le corta por mucho que se le pregunte
		g.Paso(ctx)
		ahora = ahora.Add(time.Second)
	}
	if n := buena.cuantas("/config"); n < 30 {
		t.Errorf("a la buena solo se le ha preguntado %d veces", n)
	}
	n := humo.cuantas("/config")
	ahora = ahora.Add(25 * time.Hour)
	g.c.Mesas = mesas(humo.URL)
	b = humo.bytes
	if g.Paso(ctx); humo.cuantas("/config") == n || humo.bytes == b {
		t.Error("al día siguiente se le vuelve a preguntar")
	}
}

// Muchas mesas que no contestan nunca no dejan sin copiar a la buena.
func TestLasLentasNoEstorban(t *testing.T) {
	c := deTresPasos(t, "una")
	parar := make(chan struct{})
	var us []string
	for range 40 {
		s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-parar:
			case <-r.Context().Done():
			}
		}))
		defer s.Close()
		us = append(us, s.URL)
	}
	defer close(parar)
	l := &Limites{Total: 1 << 30, Carreras: 3, Peticion: 10 * time.Second, Vuelta: 10 * time.Second, Tanteo: 300 * time.Millisecond}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Limites = mesas(append(us, vigilar(t, c).URL)...), l })
	t0 := time.Now()
	g.Paso(t.Context())
	if u, ok := g.La(c.ID); !ok || len(u.Registros.Cadena) != 3 {
		t.Error("no se ha copiado la buena")
	}
	if d := time.Since(t0); d > 6*time.Second {
		t.Errorf("la vuelta ha durado %s", d)
	}
}

// Un puesto dice si su servidor no lleva mesa, y de quien no contesta no se supone nada.
func TestDiceSiNoLlevaMesa(t *testing.T) {
	no := true
	otro := guarda(t, &comprobadorFalso{}, func(x *Config) { x.SinMesa = func() bool { return no } })
	m := http.NewServeMux()
	otro.Rutas(m)
	s := httptest.NewServer(m)
	defer s.Close()
	g := guarda(t, &comprobadorFalso{}, nil)
	if !g.NoLlevaMesa(t.Context(), s.URL) || g.NoLlevaMesa(t.Context(), "http://127.0.0.1:1") {
		t.Error("el que no lleva lo dice, y del que no contesta no se sabe")
	}
	no = false
	if g.NoLlevaMesa(t.Context(), s.URL) {
		t.Error("ahora sí puede")
	}
}

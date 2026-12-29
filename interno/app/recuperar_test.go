package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/perfil"
)

// Las 12 palabras de otraCartera. «secreta» es la que se busca después donde no debe estar.
const palabrasDeOtra = `["uno","dos","tres","cuatro","cinco","seis","siete","ocho","nueve","diez","once","secreta"]`

// cajon imita la carpeta de datos: la cartera que hay y las veces que se ha escrito en ella.
type cajon struct {
	mu       sync.Mutex
	hay      Cartera // nil = no se puede abrir
	escritas int
	falla    error
	nodos    []string // con qué cuenta se ha creado cada trabajador
	registro bytes.Buffer
}

func (x *cajon) con(f func()) { x.mu.Lock(); defer x.mu.Unlock(); f() }

func (x *cajon) veces() (n int) { x.con(func() { n = x.escritas }); return n }

func (x *cajon) ahora() (Cartera, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.hay == nil {
		return nil, errors.New("el fichero de la cartera está estropeado")
	}
	return x.hay, nil
}

func (x *cajon) recuperar(palabras []string, confirma bool) (Recuperacion, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := Recuperacion{Anterior: punt("")}
	if x.hay != nil {
		r.Anterior = punt(x.hay.Cuenta())
	}
	if i := slices.Index(palabras, "noexiste"); i >= 0 {
		r.Malas = []int{i + 1}
		return r, nil
	}
	if string(jsonDe(palabras)) != palabrasDeOtra {
		return r, nil
	}
	if r.Cartera = (otraCartera{}); confirma {
		if x.falla != nil {
			return r, x.falla
		}
		x.escritas++
		x.hay, r.Apartada = r.Cartera, "cartera-apartada-1.json"
	}
	return r, nil
}

func (x *cajon) poner(c *Config, m *montaje) {
	c.Cartera, c.Recuperar, c.Registro = x.ahora, x.recuperar, log.New(&x.registro, "", 0)
	nuevo := c.NuevoNodo
	c.NuevoNodo = func(ctx context.Context, mo motor.Motor, n int) (Nodo, error) {
		x.con(func() { x.nodos = append(x.nodos, x.hay.Cuenta()) })
		return nuevo(ctx, mo, n)
	}
	c.Dinero = func(context.Context) (Dinero, error) {
		k, err := x.ahora()
		if err != nil {
			return Dinero{}, err
		}
		return Dinero{Saldo: punt(k.Cuenta())}, nil // cada cartera tiene lo suyo
	}
}

type vistaRecuperar struct {
	Malas            []int
	Cuenta, Anterior *string
	Apartada         string
}

func (m *montaje) recuperar(palabras string, confirma bool) (vistaRecuperar, string) {
	m.t.Helper()
	var v vistaRecuperar
	mal := m.orden("/local/cartera/recuperar", `{"palabras":`+palabras+`,"confirmo":`+string(jsonDe(confirma))+`}`, &v)
	return v, mal
}

// Con el programa trabajando y otra cartera puesta: se dice cuál se aparta, se cambia al confirmar y el trabajo sigue, ya para
// la recuperada. Nada de la de antes se enseña como suyo.
func TestRecuperarTrabajando(t *testing.T) {
	dir, x := t.TempDir(), &cajon{hay: carteraDePrueba{}}
	m := montar(t, dir, x.poner)
	antes, otra := carteraDePrueba{}.Cuenta(), otraCartera{}.Cuenta()
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))

	v, mal := m.recuperar(palabrasDeOtra, false)
	if mal != "" || v.Malas == nil || *v.Cuenta != otra || *v.Anterior != antes || v.Apartada != "" || x.veces() != 0 {
		t.Fatalf("mirar: %s %+v, %d escrituras", mal, v, x.veces())
	}
	if v, mal = m.recuperar(palabrasDeOtra, true); mal != "" || *v.Cuenta != otra || *v.Anterior != antes || v.Apartada != "cartera-apartada-1.json" {
		t.Fatalf("cambiar: %s %+v", mal, v)
	}
	m.hasta("sigue trabajando", faseEs("trabajando", "examinando"))
	x.con(func() {
		if !slices.Equal(x.nodos, []string{antes, otra}) {
			t.Fatalf("trabaja para %v", x.nodos)
		}
	})
	var c EstadoCartera
	for i := 0; c.Saldo == nil; i++ {
		if err := m.pag.json(context.Background(), http.MethodGet, "/local/cartera", "", &c); err != nil || i > 300 {
			t.Fatal(err, "no lee las monedas de la recuperada")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c.Cuenta != otra || *c.Saldo != otra || !c.PalabrasApuntadas || m.aviso("cartera_cambiada") != "" {
		t.Fatalf("%s %q", jsonDe(c), m.aviso("cartera_cambiada"))
	}
	// Repetirlo no hace nada: ya es la de este ordenador.
	if v, mal = m.recuperar(palabrasDeOtra, true); mal != "" || v.Apartada != "" || x.veces() != 1 {
		t.Fatalf("otra vez: %s %+v, %d escrituras", mal, v, x.veces())
	}
	// Al volver a abrir el programa es la de siempre, sin avisos raros.
	m.cerrar()
	m = montar(t, dir, x.poner)
	m.hasta("sigue solo", faseEs("trabajando", "examinando"))
	if s := m.aviso("cartera_cambiada"); s != "" {
		t.Fatal(s)
	}
	x.sinRastro(m)
}

// Con la cartera estropeada no se puede ayudar. Recuperada, se puede sin cerrar el programa; y si se estaba ayudando cuando
// se estropeó, se sigue.
func TestRecuperarLaEstropeada(t *testing.T) {
	dir, x := t.TempDir(), &cajon{}
	m := montar(t, dir, x.poner)
	f := m.estado().Funciones
	if slices.Contains(f, "trabajar") || slices.Contains(f, "cartera") || !slices.Contains(f, "recuperar") || Frase(m.estado()) != "No puedo abrir tu cartera. Abre la página para recuperarla." {
		t.Fatal(f, Frase(m.estado()))
	}
	x.con(func() { x.falla = errors.New("no puedo guardar la cartera: disco lleno") })
	if _, mal := m.recuperar(palabrasDeOtra, true); !strings.Contains(mal, "500") || !strings.Contains(mal, "disco lleno") || m.aviso("cartera") == "" {
		t.Fatalf("no se ha podido escribir y no lo dice: %s", mal)
	}
	x.con(func() { x.falla = nil })
	if v, mal := m.recuperar(palabrasDeOtra, true); mal != "" || *v.Anterior != "" {
		t.Fatalf("%s %+v", mal, v)
	}
	if e := m.estado(); !slices.Contains(e.Funciones, "trabajar") || e.Encendido || m.aviso("cartera") != "" || !strings.Contains(Frase(e), "Empezar") {
		t.Fatalf("%s", jsonDe(e))
	}
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))
	m.cerrar()

	x.con(func() { x.hay = nil }) // se estropea con el programa cerrado
	m = montar(t, dir, x.poner)
	if e := m.estado(); e.Fase != "parado" || slices.Contains(e.Funciones, "trabajar") {
		t.Fatalf("%s", jsonDe(e))
	}
	if _, mal := m.recuperar(palabrasDeOtra, true); mal != "" {
		t.Fatal(mal)
	}
	m.hasta("sigue ayudando", faseEs("trabajando", "examinando"))
}

func TestRecuperarPalabraMala(t *testing.T) {
	x := &cajon{hay: carteraDePrueba{}}
	m := montar(t, t.TempDir(), x.poner)
	mala := strings.Replace(palabrasDeOtra, "tres", "noexiste", 1)
	if v, mal := m.recuperar(mala, false); mal != "" || !slices.Equal(v.Malas, []int{3}) || v.Cuenta != nil {
		t.Fatalf("%s %+v", mal, v)
	}
	cambiada := strings.Replace(palabrasDeOtra, `"uno","dos"`, `"dos","uno"`, 1)
	if v, mal := m.recuperar(cambiada, false); mal != "" || len(v.Malas) != 0 || v.Cuenta != nil {
		t.Fatalf("existen, pero no son de ninguna cartera: %s %+v", mal, v)
	}
	for _, p := range []string{mala, cambiada, `[]`, `"uno dos"`, `[1,2]`, `{`} {
		if _, mal := m.recuperar(p, true); !strings.Contains(mal, "400") {
			t.Errorf("%s: %q", p, mal)
		}
	}
	if x.veces() != 0 || m.a.miCartera().Cuenta() != (carteraDePrueba{}).Cuenta() {
		t.Fatal("ha cambiado la cartera con unas palabras que no valen")
	}
	x.sinRastro(m)
}

// Con una pregunta pagada sin su vale o una recarga sin terminar, cambiar de cartera dejaría a alguien sin cobrar o
// repetiría lo de la otra. Se espera, y pasado su plazo ya no hay nada que esperar.
func TestRecuperarConPagosAMedias(t *testing.T) {
	x, g := &cajon{hay: carteraDePrueba{}}, &pagosDePrueba{}
	reloj, ahora := sync.Mutex{}, time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	m := montar(t, t.TempDir(), func(c *Config, m *montaje) {
		x.poner(c, m)
		c.Red.Contestadores = []perfil.Contestador{{Nodo: equipoDePrueba}}
		c.Pagos = g
		c.Ahora = func() time.Time { reloj.Lock(); defer reloj.Unlock(); return ahora }
	})
	espera := func(que string, medias bool) {
		t.Helper()
		_, mal := m.recuperar(palabrasDeOtra, true)
		if medias != strings.Contains(mal, "409") || !medias && mal != "" {
			t.Fatalf("%s: %q", que, mal)
		}
		if medias && x.veces() != 0 {
			t.Fatalf("%s: ha tocado la cartera", que)
		}
	}
	m.manda("/local/ajustes", `{"usar_monedas":true}`)
	id := func(c string) string { return strings.Repeat(c, 64) }
	paga := func(c string) { m.manda("/local/cartera/paga", `{"id":"`+id(c)+`","nodo":"`+equipoDePrueba+`"}`) }
	paga("a")
	espera("pagada y sin vale", true)
	m.manda("/local/cartera/vale", `{"id":"`+id("a")+`","nodo":"`+equipoDePrueba+`","fichas":5}`)

	// Una recarga en camino, y otra que no se sabe cómo ha acabado.
	g.sigue = make(chan struct{})
	hecha := make(chan string, 1)
	go func() { hecha <- m.orden("/local/cartera/recargar", `{"monedas":"5"}`, nil) }()
	for i := 0; m.a.gasto.TryLock(); i++ {
		m.a.gasto.Unlock()
		if i > 300 {
			t.Fatal("la recarga no empieza")
		}
		time.Sleep(10 * time.Millisecond)
	}
	espera("recarga en camino", true)
	close(g.sigue)
	if mal := <-hecha; mal != "" {
		t.Fatal(mal)
	}
	g.mu.Lock()
	g.enDuda = true
	g.mu.Unlock()
	espera("recarga en duda", true)
	g.mu.Lock()
	g.enDuda = false
	g.mu.Unlock()

	// Una pregunta que se cerró a mitad nunca pide su vale: pasado su plazo no estorba. Y su vale ya no se firma.
	paga("b")
	espera("otra pagada", true)
	reloj.Lock()
	ahora = ahora.Add(plazoPregunta)
	reloj.Unlock()
	espera("pasado el plazo", false)
	if mal := m.orden("/local/cartera/vale", `{"id":"`+id("b")+`","nodo":"`+equipoDePrueba+`","fichas":5}`, nil); !strings.Contains(mal, "409") {
		t.Fatalf("la cartera nueva firma lo que pagó la otra: %q", mal)
	}
}

// Las mismas puertas que para ver las 12 palabras: sin el token de esta vez o desde otra web, nada.
func TestRecuperarProtegida(t *testing.T) {
	x := &cajon{hay: carteraDePrueba{}}
	m := montar(t, t.TempDir(), x.poner)
	for _, c := range []struct {
		metodo, token, origen string
		espera                int
	}{
		{"POST", "", "", 401}, {"POST", strings.Repeat("0", 64), "", 401}, {"POST", m.pag.token, "https://malo.example", 403},
		{"POST", m.pag.token, "null", 403}, {"GET", m.pag.token, "", 404}, {"POST", m.pag.token, m.pag.base, 200},
	} {
		r, err := http.NewRequest(c.metodo, m.pag.base+"/local/cartera/recuperar", strings.NewReader(`{"palabras":`+palabrasDeOtra+`}`))
		if err != nil {
			t.Fatal(err)
		}
		if c.token != "" {
			r.Header.Set("X-Token", c.token)
		}
		if c.origen != "" {
			r.Header.Set("Origin", c.origen)
		}
		resp, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&v)
		resp.Body.Close()
		if resp.StatusCode != c.espera || (v["cuenta"] != nil) != (c.espera == 200) || strings.Contains(string(jsonDe(v)), "secreta") {
			t.Errorf("%+v: %d %v", c, resp.StatusCode, v)
		}
	}
	x.sinRastro(m)
}

// Lo mismo que la página: el icono solo habla de «Empezar» si el menú lo enseña, y de que no hay red si no la hay.
func TestFraseParado(t *testing.T) {
	red, trabajar := &EstadoRed{}, []string{"trabajar"}
	for _, c := range []struct {
		e      Estado
		quiero string
	}{
		{Estado{Red: red, Funciones: trabajar}, "Parado. Pulsa «Empezar» cuando quieras."},
		{Estado{}, "Este programa aún no trae ninguna red. Puedes usar la IA en privado."},
		{Estado{Red: red, Avisos: []Aviso{{"cartera", "rota"}}}, "No puedo abrir tu cartera. Abre la página para recuperarla."},
		{Estado{Red: red}, "Parado."},
	} {
		c.e.Fase = "parado"
		if f := Frase(c.e); f != c.quiero {
			t.Errorf("%q, se esperaba %q", f, c.quiero)
		}
	}
}

// Un programa que no sabe recuperar no lo anuncia.
func TestSinPoderRecuperar(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	if _, mal := m.recuperar(palabrasDeOtra, false); !strings.Contains(mal, "501") || slices.Contains(m.estado().Funciones, "recuperar") {
		t.Fatal(mal)
	}
}

// sinRastro cierra el programa y mira que las palabras no estén ni en el registro ni en ningún fichero.
func (x *cajon) sinRastro(m *montaje) {
	m.t.Helper()
	m.cerrar()
	todo := x.registro.Bytes()
	if err := filepath.WalkDir(m.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		todo = append(todo, b...)
		return err
	}); err != nil {
		m.t.Fatal(err)
	}
	if bytes.Contains(todo, []byte("secreta")) || bytes.Contains(todo, []byte("noexiste")) {
		m.t.Fatalf("quedan palabras escritas: %s", todo)
	}
}

//go:build pruebas

package puerta

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// cambiosFalsos es lo que dice la cadena de los puestos; la prueba sienta a quien quiere.
type cambiosFalsos struct {
	mu   sync.Mutex
	hora func() time.Time
	l    []cadena.CambioSilla
}

func (c *cambiosFalsos) Ahora(context.Context) (int64, error) { return c.hora().Unix(), nil }
func (c *cambiosFalsos) Cambios(context.Context) ([]cadena.CambioSilla, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]cadena.CambioSilla(nil), c.l...), nil
}
func (c *cambiosFalsos) sentar(i int, dir string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.l = append(c.l, cadena.CambioSilla{Silla: i, Desde: c.hora().Unix(), Quien: common.HexToAddress(dir)})
}

// Un puesto cambia de manos con la puerta en marcha: deja de hablar con quien estaba, y habla con el nuevo en
// cuanto este dice, con su firma, dónde está.
func TestLaPuertaSigueALosPuestos(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	servir := func(h http.Handler) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	var visto sync.Map // cuerpos que recibe el puesto nuevo en /v1/finales
	cad := &cambiosFalsos{hora: red.Reloj.Ahora}
	for i, p := range red.Puestos {
		red.Red.Puestos[i].URL = servir(p.Rutas())
		red.Red.CuentasEmpresa = append(red.Red.CuentasEmpresa, red.Red.Puestos[i].Dir) // esta red dice que los nueve son suyos
		cad.l = append(cad.l, cadena.CambioSilla{Silla: i, Desde: red.Red.Contratos.Genesis, Quien: common.HexToAddress(red.Red.Puestos[i].Dir)})
	}
	sil, err := sillas.Nuevo(sillas.Config{Red: red.Red, Cadena: cad, Cada: time.Nanosecond, Ahora: red.Reloj.Ahora, HTTP: enlace.NuevoHTTP(true)})
	if err != nil {
		t.Fatal(err)
	}
	red.Reglas.PonerSillas(sil.Historia())
	sil.AlCambiar(red.Reglas.PonerSillas)
	x := montar(t, red, func(c *Config) { c.Puestos, c.Sillas = nil, sil })
	enviar := func() enlace.RespuestaObjeto {
		t.Helper()
		var r enlace.RespuestaObjeto
		if err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: x.alta(1, x.p.turno()+2)}, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	firman := func(r enlace.RespuestaObjeto) map[string]bool {
		m := map[string]bool{}
		for _, a := range r.Acuses {
			s, err := sobre.Abrir(a, tipos.TAcuse)
			if err != nil {
				t.Fatal(err)
			}
			m[sobre.Dir(s.Quien)] = true
		}
		return m
	}
	espera := func(que string, f func() bool) {
		t.Helper()
		for range 200 {
			if f() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("no llega: " + que)
	}
	espera("los nueve", func() bool { return len(firman(enviar())) == 9 })

	viejo, nuevo := red.Puestos[4], red.Titular(4)
	dir := falsos.Dir(nuevo.Clave())
	cad.sentar(4, dir)
	if err := sil.Refrescar(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // lo que ya estuviera en camino
	antes := viejo.Pedidos.Load()
	r := enviar()
	if len(r.Acuses) != 8 || firman(r)[falsos.Dir(viejo.Clave())] {
		t.Fatalf("ese puesto no tiene dirección conocida: quedan 8 y hay %d", len(r.Acuses))
	}

	h := nuevo.Rutas()
	url := servir(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/finales" {
			if r.Header.Get("Content-Encoding") == "gzip" {
				r.Header.Del("Content-Encoding")
				z, err := gzip.NewReader(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				r.Body = z
			}
			b, _ := io.ReadAll(r.Body)
			visto.Store(r.URL.RawQuery, string(b))
			r.Body = io.NopCloser(strings.NewReader(string(b)))
		}
		h.ServeHTTP(w, r)
	}))
	anuncio := func(p *falsos.Puesto, i int, u string) enlace.ConSobre {
		s, err := sobre.Cerrar(p.Clave(), tipos.TSilla, tipos.Silla{V: 1, Red: red.Red.Contratos.Liquidador, Silla: i, URL: u, Ms: red.Reloj.Ahora().UnixMilli()})
		if err != nil {
			t.Fatal(err)
		}
		return enlace.ConSobre{Sobre: s}
	}
	for nombre, c := range map[string]enlace.ConSobre{"el dueño anterior": anuncio(viejo, 4, url), "otro puesto": anuncio(red.Puestos[0], 4, url), "el nuevo, de otra silla": anuncio(nuevo, 3, url)} {
		if c := codigo(x.pedir("POST", "/v1/sillas", c, nil)); c != "titular" {
			t.Errorf("%s: %q", nombre, c)
		}
	}
	var n struct{ Nuevo bool }
	if err := x.pedir("POST", "/v1/sillas", anuncio(nuevo, 4, url), &n); err != nil || !n.Nuevo {
		t.Fatal(err, n)
	}
	var l sillas.Respuesta
	if err := x.pedir("GET", "/v1/sillas", nil, &l); err != nil || len(l.Sillas) != 9 || l.Sillas[4].URL != url || l.Sillas[4].Quien != dir || l.Sillas[4].Sobre == nil {
		t.Fatalf("%v %+v", err, l)
	}
	r = enviar()
	if f := firman(r); len(f) != 9 || !f[dir] {
		t.Fatalf("ya son nueve otra vez, con el nuevo: %v", f)
	}
	if viejo.Pedidos.Load() != antes {
		t.Fatal("sigue preguntando a quien dejó el puesto")
	}

	// Una entrega con el objeto entero llega entera.
	s := x.alta(1, x.p.turno()+2)
	if err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: s}, &r); err != nil {
		t.Fatal(err)
	}
	f := enlace.FinalCompleto{Final: tipos.Final{ID: r.ID, T: s.T, Acuses: r.Acuses}, Sobre: &s}
	if err := x.pedir("POST", f.Ruta(), f, nil); err != nil {
		t.Fatal(err)
	}
	espera("la entrega con el objeto", func() bool {
		b, ok := visto.Load("con=objeto")
		var g enlace.FinalCompleto
		return ok && json.Unmarshal([]byte(b.(string)), &g) == nil && g.Sobre != nil && *g.Sobre == s
	})
	otro := x.alta(1, x.p.turno()+2)
	f.Sobre = &otro
	if c := codigo(x.pedir("POST", f.Ruta(), f, nil)); c != "sobre" {
		t.Fatalf("el objeto no es el de los acuses: %q", c)
	}

	// Y la página Estado dice cuántos puestos no son de la empresa.
	var e struct {
		Puestos []struct {
			Dir     string `json:"dir"`
			Empresa bool   `json:"empresa"`
			EnLinea bool   `json:"en_linea"`
		} `json:"puestos"`
		Control struct {
			Ajenos  int `json:"puestos_ajenos"`
			Puestos int `json:"puestos"`
		} `json:"control"`
	}
	if err := x.pedir("GET", "/v1/estado", nil, &e); err != nil {
		t.Fatal(err)
	}
	if e.Control.Ajenos != 1 || e.Control.Puestos != 9 || len(e.Puestos) != 9 || e.Puestos[4].Empresa || e.Puestos[4].Dir != dir || !e.Puestos[4].EnLinea || !e.Puestos[3].Empresa {
		t.Fatalf("%+v", e)
	}
}

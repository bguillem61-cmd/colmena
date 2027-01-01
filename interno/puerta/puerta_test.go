//go:build pruebas

package puerta

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

type prueba struct {
	t   *testing.T
	red *falsos.Red
	p   *Puerta
	s   *httptest.Server
	c   *http.Client
}

func montar(t *testing.T, red *falsos.Red, cambiar func(*Config)) *prueba {
	t.Helper()
	dir := t.TempDir()
	for i, b := range red.Ficheros {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.json", i)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := Config{Red: red.Red, Clave: falsos.Clave(), Version: "prueba", Ficheros: []string{dir}, Puestos: red.Propios(), Ahora: red.Reloj.Ahora}
	if cambiar != nil {
		cambiar(&c)
	}
	p, err := Nuevo(c)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(nil)
	s.Config = Servidor(p.Rutas(), nil)
	s.Start()
	ctx, fin := context.WithCancel(context.Background())
	hecho := make(chan struct{})
	go func() { p.Correr(ctx); close(hecho) }()
	t.Cleanup(func() { fin(); <-hecho; s.CloseClientConnections(); s.Close() })
	return &prueba{t, red, p, s, enlace.NuevoHTTP(true)}
}

func (x *prueba) pedir(metodo, ruta string, cuerpo, destino any) error {
	ctx, fin := context.WithTimeout(context.Background(), 20*time.Second)
	defer fin()
	_, err := enlace.Pedir(ctx, x.c, metodo, x.s.URL+ruta, cuerpo, destino, 64<<20)
	return err
}

func codigo(err error) string {
	var f *enlace.Fallo
	if errors.As(err, &f) {
		return f.Codigo
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (x *prueba) alta(huecos int, desde uint64) tipos.Sobre {
	k, c := falsos.Clave(), falsos.Clave()
	fc, _ := sobre.FirmarTexto(c, sobre.TextoCuenta(crypto.PubkeyToAddress(k.PublicKey)))
	s, _ := sobre.Cerrar(k, tipos.TNodo, tipos.Nodo{V: 1, Red: x.red.Red.Contratos.Liquidador, Cuenta: falsos.Dir(c), FirmaCuenta: fc, Huecos: huecos, Desde: desde})
	return s
}

func TestLoBasico(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	s, err := enlace.Hola(context.Background(), x.c, x.s.URL, red.Red.Contratos.Liquidador, time.Now)
	if err != nil || s.Dir != x.p.Dir() || s.Desfase.Abs() > time.Second {
		t.Fatalf("saludo: %+v %v", s, err)
	}
	if _, err := enlace.Hola(context.Background(), x.c, x.s.URL, falsos.Dir(falsos.Clave()), time.Now); err == nil {
		t.Fatal("una puerta de otra red no vale")
	}
	var r struct {
		Red   map[string]any `json:"red"`
		Ahora int64          `json:"ahora_ms"`
		Turno uint64         `json:"turno"`
	}
	if err := x.pedir("GET", "/v1/red", nil, &r); err != nil || r.Turno == 0 || r.Red["manifiesto"] != red.Red.Manifiesto {
		t.Fatal(err, r)
	}
	for _, sha := range []string{red.Red.Manifiesto, red.Red.Campana, red.Campana.Banco} {
		var b []byte
		if err := x.pedir("GET", "/v1/ficheros/"+sha, nil, &b); err != nil || sobre.ID(b) != sha {
			t.Fatal("fichero", sha, err)
		}
	}
	if f := x.p.FaltanFicheros(); len(f) != 0 {
		t.Fatal(f)
	}
	var b []byte
	if err := x.pedir("GET", "/v1/salud", nil, &b); err != nil || string(b) != "ok" {
		t.Fatal(err, string(b))
	}
	if c := codigo(x.pedir("GET", "/v1/nada", nil, nil)); c != "ruta" {
		t.Fatal(c)
	}
}

func TestReparteYJuntaAcuses(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	al := x.alta(1, x.p.turno()+2)
	enviar := func(s tipos.Sobre) (enlace.RespuestaObjeto, error) {
		var r enlace.RespuestaObjeto
		err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: s}, &r)
		return r, err
	}
	r, err := enviar(al)
	if err != nil || len(r.Acuses) < 6 {
		t.Fatal(err, len(r.Acuses), r.Rechazos)
	}
	ac := &enlace.Acuses{Red: red.Red.Contratos.Liquidador, T: tipos.TNodo, ID: r.ID, Puestos: Puestos(red.Red)}
	if ac.Suma(r.Acuses) < 6 {
		t.Fatal("acuses malos")
	}
	var g struct {
		N int `json:"guardado_en"`
	}
	if err := x.pedir("POST", "/v1/finales", ac.Final(), &g); err != nil || g.N < 6 {
		t.Fatal(err, g)
	}
	f := ac.Final()
	f.Acuses = f.Acuses[:5]
	if c := codigo(x.pedir("POST", "/v1/finales", f, nil)); c != "acuses" {
		t.Fatal(c)
	}
	f.Acuses = append(f.Acuses, f.Acuses[0], f.Acuses[1])
	if c := codigo(x.pedir("POST", "/v1/finales", f, nil)); c != "acuses" {
		t.Fatal("acuses repetidos contados dos veces:", c)
	}

	// Con 3 puestos apagados y otro que miente quedan 5: se devuelve lo que hay, sin inventar.
	for i := range 3 {
		red.Puestos[i].Apagado.Store(true)
	}
	red.Puestos[3].Miente.Store(true)
	r, err = enviar(x.alta(1, x.p.turno()+2))
	if err != nil || len(r.Acuses) != 5 || len(r.Rechazos) != 3 {
		t.Fatal(err, len(r.Acuses), r.Rechazos)
	}
	red.Puestos[3].Miente.Store(false)
	// Un puesto lento no retrasa a los demás.
	red.Puestos[0].Apagado.Store(false)
	red.Puestos[8].Retraso.Store(int64(time.Second * 4))
	ini := time.Now()
	al = x.alta(1, x.p.turno()+2)
	r, err = enviar(al)
	if err != nil || len(r.Acuses) < 5 || time.Since(ini) > 2600*time.Millisecond {
		t.Fatal(err, len(r.Acuses), time.Since(ini))
	}
}

// pregunta cifrada y con qué abrir la respuesta.
func (x *prueba) pregunta(texto string) (enlace.Pregunta, func(string) ([]byte, error)) {
	var b [32]byte
	rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	enc, ct, exp, err := cifrado.Cerrar(x.red.X.PublicKey().Bytes(), id, []byte(texto))
	if err != nil {
		x.t.Fatal(err)
	}
	return enlace.Pregunta{ID: id, Nodo: falsos.Dir(x.red.Contestador), Enc: sobre.B64.EncodeToString(enc), Ct: sobre.B64.EncodeToString(ct)}, exp
}

// nombre con el que se llega a esta puerta.
func (x *prueba) nombre() string { return strings.TrimPrefix(x.s.URL, "http://") }

func (x *prueba) sondeo(libres int) tipos.Sobre {
	s, _ := sobre.Cerrar(x.red.Contestador, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: x.red.Red.Contratos.Liquidador, Puerta: x.nombre(), Ms: x.red.Reloj.Ahora().UnixMilli(), Libres: libres})
	return s
}

func (x *prueba) trozos(id, sal string, desde int, ts ...enlace.TrozoCifrado) tipos.Sobre {
	s, _ := sobre.Cerrar(x.red.Contestador, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: x.red.Red.Contratos.Liquidador, ID: id, Sal: sal, Desde: desde, Trozos: ts})
	return s
}

type evento struct{ tipo, datos string }

func (x *prueba) flujo(ctx context.Context, id string, desde int) (<-chan evento, error) {
	r, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/preguntas/%s/flujo?desde=%d", x.s.URL, id, desde), nil)
	resp, err := x.c.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, enlace.Interpretar(resp.StatusCode, resp.Header, b, nil)
	}
	c := make(chan evento, 1000)
	go func() {
		defer close(c)
		defer resp.Body.Close()
		s := bufio.NewScanner(resp.Body)
		s.Buffer(nil, 1<<20)
		var e evento
		for s.Scan() {
			l := s.Text()
			switch {
			case l == "" && e.tipo != "":
				c <- e
				e = evento{}
			case strings.HasPrefix(l, "event: "):
				e.tipo = l[7:]
			case strings.HasPrefix(l, "data: "):
				e.datos = l[6:]
			}
		}
	}()
	return c, nil
}

func TestPreguntaDeIdaYVuelta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.Arranque = 300 * time.Millisecond
		c.Limites = &l
	})
	q, exp := x.pregunta("hola")
	if c := codigo(x.pedir("POST", "/v1/preguntas", q, nil)); c != "sin_equipos" {
		t.Fatal(c)
	}
	recogida := make(chan enlace.RespuestaSondeo, 1)
	go func() {
		var r enlace.RespuestaSondeo
		if err := x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: x.sondeo(1)}, &r); err != nil {
			t.Error(err)
		}
		recogida <- r
	}()
	for x.p.sondeos.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal("repetirla no hace daño:", err)
	}
	r := <-recogida
	if r.Pregunta == nil || r.Pregunta.ID != q.ID {
		t.Fatalf("%+v", r)
	}
	enc, _ := sobre.B64.DecodeString(r.Pregunta.Enc)
	ct, _ := sobre.B64.DecodeString(r.Pregunta.Ct)
	claro, exp2, err := cifrado.Abrir(red.X, q.ID, enc, ct)
	if err != nil || string(claro) != "hola" {
		t.Fatal(err)
	}
	sal, _ := cifrado.NuevaSal()
	f, _ := cifrado.NuevoFlujo(exp2, q.ID, sal)
	ev, err := x.flujo(context.Background(), q.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var cs []enlace.TrozoCifrado
	for i := range 5 {
		c, _ := f.Cerrar(fmt.Appendf(nil, "parte %d ", i), i == 4)
		cs = append(cs, enlace.TrozoCifrado{Ct: sobre.B64.EncodeToString(c), Fin: i == 4})
	}
	var tengo struct {
		N int `json:"tengo"`
	}
	mandar := func(desde int, ts ...enlace.TrozoCifrado) string {
		return codigo(x.pedir("POST", "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: x.trozos(q.ID, sal, desde, ts...)}, &tengo))
	}
	if c := mandar(0); c != "" || tengo.N != 0 {
		t.Fatal("un aviso vacío vale:", c)
	}
	if c := mandar(0, cs[:2]...); c != "" || tengo.N != 2 {
		t.Fatal(c, tengo)
	}
	if c := mandar(3, cs[3:]...); c != "faltan" {
		t.Fatal(c)
	}
	if c := mandar(1, cs[1:]...); c != "" || tengo.N != 5 {
		t.Fatal(c, tengo)
	}
	if c := mandar(0, cs...); c != "" || tengo.N != 5 {
		t.Fatal("repetir todo no hace daño:", c, tengo)
	}
	leer := func(ev <-chan evento) string {
		var g *cifrado.Flujo
		s := ""
		for e := range ev {
			switch e.tipo {
			case "sal":
				var d enlace.EventoSal
				json.Unmarshal([]byte(e.datos), &d)
				g, _ = cifrado.NuevoFlujo(exp, q.ID, d.Sal)
			case "trozo":
				var d enlace.EventoTrozo
				json.Unmarshal([]byte(e.datos), &d)
				b, _ := sobre.B64.DecodeString(d.Ct)
				c, err := g.Abrir(b, d.Fin)
				if err != nil {
					t.Fatal(err)
				}
				s += string(c)
			case "error":
				t.Fatal(e.datos)
			}
		}
		return s
	}
	const todo = "parte 0 parte 1 parte 2 parte 3 parte 4 "
	if s := leer(ev); s != todo {
		t.Fatalf("%q", s)
	}
	if ev, err = x.flujo(context.Background(), q.ID, 0); err != nil || leer(ev) != todo {
		t.Fatal("se puede volver a leer durante 5 minutos")
	}
	// Desde un número: solo lo que falta.
	ev, _ = x.flujo(context.Background(), q.ID, 3)
	n := 0
	for e := range ev {
		if e.tipo == "trozo" {
			n++
		}
	}
	if n != 2 {
		t.Fatal("trozos desde el 3:", n)
	}
	if x.p.hoy.leer().Preguntas != 1 {
		t.Fatal("cuenta del día")
	}
}

func TestPagina(t *testing.T) {
	d, dentro := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dentro, "index.html"), []byte("<p>"+strings.Repeat("hola ", 300)+"</p>"), 0o600)
	os.MkdirAll(filepath.Join(dentro, "assets"), 0o700)
	os.WriteFile(filepath.Join(dentro, "assets", "a.js"), []byte("1"), 0o600)
	os.WriteFile(filepath.Join(dentro, "descargas.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(d, "descargas.json"), []byte(`{"del":"disco"}`), 0o600)
	os.WriteFile(filepath.Join(dentro, ".secreto"), []byte("x"), 0o600)
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) { c.Web, c.WebDisco = http.Dir(dentro), http.Dir(d) })
	ir := func(ruta string, cab ...string) *http.Response {
		r, _ := http.NewRequest("GET", x.s.URL+ruta, nil)
		for i := 0; i+1 < len(cab); i += 2 {
			r.Header.Set(cab[i], cab[i+1])
		}
		resp, err := x.c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(b))
		return resp
	}
	r := ir("/")
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'none'") || r.Header.Get("Cache-Control") != "no-cache" {
		t.Fatal(r.StatusCode, r.Header)
	}
	if e := ir("/", "If-None-Match", r.Header.Get("Etag")); e.StatusCode != 304 {
		t.Fatal(e.StatusCode)
	}
	if z := ir("/", "Accept-Encoding", "gzip"); z.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal(z.Header)
	}
	if r = ir("/assets/a.js"); !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatal(r.Header)
	}
	r = ir("/descargas.json")
	if b, _ := io.ReadAll(r.Body); string(b) != `{"del":"disco"}` {
		t.Fatal(string(b))
	}
	for _, ruta := range []string{"/assets/", "/assets", "/.secreto", "/%2e%2e/%2e%2e/etc/passwd", "/..%2f..%2fetc/passwd", "/no", "/assets/../.secreto", "/a%00b", "/%5c..%5cx"} {
		if r = ir(ruta); r.StatusCode != 404 {
			b, _ := io.ReadAll(r.Body)
			t.Fatalf("%s: %d %s", ruta, r.StatusCode, b)
		}
	}
	// A una persona se le contesta con un letrero del mismo aspecto que la web; a un programa, con una línea.
	r = ir("/no", "Accept", "text/html,*/*")
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 404 || !strings.Contains(string(b), "<h1>Esa página no existe</h1>") || r.Header.Get("Content-Security-Policy") != politica || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v %s", r.StatusCode, r.Header, b)
	}
	if r = ir("/letrero.css"); r.StatusCode != 200 || r.Header.Get("Content-Type") != "text/css; charset=utf-8" {
		t.Fatal(r.StatusCode, r.Header)
	}
	if r = ir("/no"); r.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal(r.Header)
	}
}

// A los puestos se les dice de qué red llega cada trabajo con una marca: la misma para la misma red, para que repartan el sitio de los nuevos, y nada que diga cuál es.
func TestLaMarcaDeQuienEntrega(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	var mu sync.Mutex
	vistas := map[string]bool{}
	apunta := publico(func(c *Config) {
		for i, h := range c.Puestos {
			c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/objetos" {
					mu.Lock()
					vistas[r.URL.Query().Get("de")] = true
					mu.Unlock()
				}
				h.ServeHTTP(w, r)
			})
		}
	})
	entrega := func(x *prueba, dir string) string {
		t.Helper()
		b, _ := json.Marshal(enlace.ConSobre{Sobre: x.alta(4, x.p.turno()+2)})
		if n, d := x.desde(dir, "/v1/objetos?de=0123456789abcdef", b, false); n != http.StatusOK { // lo que diga quien entrega no llega a los puestos
			t.Fatal(n, d)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(vistas) != 1 {
			t.Fatalf("a unos puestos se les dice una cosa y a otros otra: %v", vistas)
		}
		for m := range vistas {
			clear(vistas)
			return m
		}
		return ""
	}
	x := montar(t, red, apunta)
	una, vecina, otra, seis, misma := entrega(x, "203.0.113.5:1"), entrega(x, "203.0.113.77:2"), entrega(x, "198.51.100.5:1"), entrega(x, "[2001:db9:1:2::3]:1"), entrega(x, "[2001:db9:1:ffff::9]:1")
	if !enlace.EsMarca(una) || una != vecina || una == otra || seis != misma || seis == una || una == "0123456789abcdef" {
		t.Errorf("marcas: %q %q %q %q %q", una, vecina, otra, seis, misma)
	}
	if m := entrega(x, "127.0.0.1:1"); m != "" {
		t.Errorf("lo de la propia máquina lleva marca: %q", m)
	}
	if m := entrega(montar(t, red, apunta), "203.0.113.5:1"); m == una || !enlace.EsMarca(m) {
		t.Error("dos puertas le ponen a la misma red la misma marca: se podría saber cuál es probando todas")
	}
}

// Al compartir el enlace, la imagen lleva la dirección entera del servidor por el que se ha entrado: la de su certificado, nunca la que diga quien pide.
func TestTarjetaDelEnlace(t *testing.T) {
	dentro := t.TempDir()
	os.WriteFile(filepath.Join(dentro, "index.html"), []byte(`<meta property="og:image" content="tarjeta.jpg">`), 0o600)
	os.WriteFile(filepath.Join(dentro, "otra.html"), []byte(`<meta property="og:image" content="tarjeta.jpg">`), 0o600)
	p := &pagina{incluida: http.Dir(dentro), max: 1 << 20}
	ver := func(ruta, certificado, cabecera string) (string, string) {
		r := httptest.NewRequest("GET", ruta, nil)
		r.Host = cabecera
		r.TLS = nil
		if certificado != "" {
			r.TLS = &tls.ConnectionState{ServerName: certificado}
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w.Body.String(), w.Header().Get("Etag")
	}
	igual := `<meta property="og:image" content="tarjeta.jpg">`
	a, ma := ver("/", "uno.ejemplo.org", "malo.invalid")
	b, mb := ver("/", "dos.ejemplo.org", "malo.invalid")
	if a != `<meta property="og:image" content="https://uno.ejemplo.org/tarjeta.jpg">` || b != `<meta property="og:image" content="https://dos.ejemplo.org/tarjeta.jpg">` || ma == mb {
		t.Fatal(a, b, ma, mb)
	}
	for _, x := range [][3]string{{"/", "", "uno.ejemplo.org"}, {"/otra.html", "uno.ejemplo.org", ""}, {"/", `a"><script>`, ""}} {
		if c, _ := ver(x[0], x[1], x[2]); c != igual {
			t.Fatalf("%q: %s", x, c)
		}
	}
}

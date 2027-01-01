package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/web"
)

func escucharLibre() (int, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Recorrido entero: empezar, bajar, probar, trabajar, pausas con su razón, charla y parar.
func TestRecorrido(t *testing.T) {
	suelta := make(chan struct{})
	m := montar(t, t.TempDir(), func(c *Config, m *montaje) {
		m.ia.bajar = func(ctx context.Context, avance func(string, int64, int64)) error {
			avance("bajando", 400, 1000)
			select {
			case <-suelta:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	e := m.estado()
	if e.Fase != "parado" || e.Encendido || e.Modelo == nil || e.Modelo.Listo || e.Red == nil || e.Avisos == nil {
		t.Fatalf("estado inicial: %s", jsonDe(e))
	}
	// Sin aceptar el aviso no se empieza.
	if err := m.pag.json(context.Background(), "POST", "/local/empezar", "{}", nil); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("empezar sin aviso: %v", err)
	}
	m.manda("/local/empezar", `{"acepta":"2026-12-29"}`)
	e = m.hasta("bajando", func(e Estado) bool { return faseEs("preparando", "bajando")(e) && e.Progreso != nil })
	if e.Progreso.Hechos != 400 || e.Progreso.Total != 1000 || !e.Encendido {
		t.Fatalf("progreso: %s", jsonDe(e))
	}
	close(suelta)
	e = m.hasta("trabajando", faseEs("trabajando", "examinando"))
	if e.Equipo.FichasSMil == nil || *e.Equipo.FichasSMil <= 0 || e.Equipo.HuecosMax != 4 || e.Equipo.Huecos != 2 {
		t.Fatalf("la prueba de velocidad no se ha guardado: %s", jsonDe(e.Equipo))
	}
	antes := m.nodo.hechas.Load()
	m.hasta("tareas hechas", func(e Estado) bool { return e.Hoy.Tareas > antes })

	// La persona toca el ordenador: se para y se dice por qué.
	s := Senales{Uso: UsoConocido, Inactivo: 10 * time.Second, Energia: Enchufado}
	m.sen.Store(&s)
	e = m.hasta("pausa en uso", faseEs("pausa", "en_uso"))
	if e.SigueEnS == nil || *e.SigueEnS != 170 || !e.Encendido {
		t.Fatalf("pausa: %s", jsonDe(e))
	}
	f := m.ia.m.fichas.Load()
	time.Sleep(150 * time.Millisecond)
	if g := m.ia.m.fichas.Load(); g > f+1 {
		t.Fatalf("en pausa sigue gastando: %d fichas", g-f)
	}
	// «Seguir ahora, más despacio».
	m.manda("/local/empezar", `{"ya":true}`)
	m.hasta("trabaja despacio", faseEs("trabajando", "examinando"))
	// Sin enchufe manda la batería, aunque haya pulsado «Seguir ahora».
	s2 := s
	s2.Energia = ConBateria
	m.sen.Store(&s2)
	m.hasta("sin enchufe", faseEs("pausa", "sin_enchufe"))
	q := quieto()
	m.sen.Store(&q)
	m.hasta("vuelve", faseEs("trabajando", "examinando"))
	m.sen.Store(&s) // y ya no está en modo «ya»
	m.hasta("pausa otra vez", faseEs("pausa", "en_uso"))

	// Con la pausa puesta, la charla funciona igual.
	r, err := m.pag.preguntar(context.Background(), "hola qué tal")
	if err != nil || r.Respuesta == "" {
		t.Fatalf("charla en pausa: %v %+v", err, r)
	}
	m.sen.Store(&q)
	m.hasta("pausa por la charla", faseEs("pausa", "chat"))

	m.manda("/local/parar", "{}")
	e = m.hasta("parado", faseEs("parado", ""))
	if e.Encendido {
		t.Fatal("sigue encendido")
	}
	if m.a.g.Ajustes.AvisoAceptado == nil || *m.a.g.Ajustes.AvisoAceptado != "2026-12-29" {
		t.Fatal("no se ha guardado el aviso aceptado")
	}
}

// Si se apaga el ordenador sin pulsar «Parar», al volver sigue ayudando solo. Tras «Parar», no.
func TestSigueAlVolver(t *testing.T) {
	dir := t.TempDir()
	m := montar(t, dir, nil)
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))
	m.cerrar()
	m2 := montar(t, dir, nil)
	m2.hasta("sigue solo", faseEs("trabajando", "examinando"))
	m2.manda("/local/parar", "{}")
	m2.cerrar()
	m3 := montar(t, dir, nil)
	time.Sleep(300 * time.Millisecond)
	if e := m3.estado(); e.Fase != "parado" || e.Encendido {
		t.Fatalf("no debía empezar: %s", jsonDe(e))
	}
}

func TestSoloUno(t *testing.T) {
	dir := t.TempDir()
	resto := filepath.Join(dir, carpetaVersiones, "red-9.tar.gz.parcial")
	if err := errors.Join(os.Mkdir(filepath.Dir(resto), 0o755), os.WriteFile(resto, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	suyo := filepath.Join(dir, "versiones", "tesis.txt") // la carpeta de datos la puede elegir la persona, y ya tener cosas
	if err := errors.Join(os.MkdirAll(filepath.Dir(suyo), 0o755), os.WriteFile(suyo, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	m := montar(t, dir, nil)
	if _, err := os.Stat(resto); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("al abrir no se borran los restos de otra actualización:", err)
	}
	if _, err := os.Stat(suyo); err != nil {
		t.Fatal("al abrir se ha borrado una carpeta de la persona:", err)
	}
	// Ahora la primera está bajando una versión nueva: abrir otra copia no se la puede quitar.
	if err := errors.Join(os.Mkdir(filepath.Dir(resto), 0o755), os.WriteFile(resto, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	c := m.a.cfg
	c.Puerto = puertoLibre(t)
	b, err := Nueva(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Correr(context.Background()); !errors.Is(err, ErrYaAbierto) {
		t.Fatalf("el segundo programa debía ceder: %v", err)
	}
	if e := m.estado(); e.Fase != "parado" {
		t.Fatal("el primero ha cambiado")
	}
	if _, err := os.Stat(resto); err != nil {
		t.Fatal("la segunda copia ha borrado lo que bajaba la primera:", err)
	}
}

// Tras un corte de luz queda apuntado un puerto que ahora puede ser de otro. Una copia abierta a la vez le preguntaría
// a él qué página enseñar, y enseñaría la que dijera. Se borra antes que nada, aunque luego el programa no pueda seguir.
func TestPuertoDeAntesDeUnCorte(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	m.cerrar()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := m.a.cfg
	c.Puerto = l.Addr().(*net.TCPAddr).Port
	if err := (instancia{Puerto: c.Puerto}).escribir(m.dir); err != nil {
		t.Fatal(err)
	}
	b, err := Nueva(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Correr(context.Background()); err == nil || !strings.Contains(err.Error(), "ocupado") {
		t.Fatal(err)
	}
	if i, err := leerInstancia(m.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sigue apuntado el puerto de antes: %+v %v", i, err)
	}
}

// La página de otra web, otro nombre que apunte a 127.0.0.1 o alguien sin llave no pueden hacer nada.
func TestSeguridad(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	base := m.pag.base
	host := strings.TrimPrefix(base, "http://")
	cookie := &http.Cookie{Name: galleta, Value: m.a.srv.llave}
	pide := func(metodo, ruta string, h map[string]string, conGalleta bool) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequest(metodo, base+ruta, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range h {
			if k == "Host" {
				r.Host = v
			} else {
				r.Header.Set(k, v)
			}
		}
		if conGalleta {
			r.AddCookie(cookie)
		}
		c := http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}
	tok, aqui := m.pag.token, m.pag.camino
	casos := []struct {
		que, metodo, ruta string
		h                 map[string]string
		galleta           bool
		espera            int
	}{
		{"rebinding", "GET", aqui, map[string]string{"Host": "malo.example"}, true, 403},
		{"rebinding con puerto", "GET", aqui, map[string]string{"Host": "malo.example:" + strings.Split(host, ":")[1]}, true, 403},
		{"otro puerto en Host", "GET", aqui, map[string]string{"Host": "127.0.0.1:1"}, true, 403},
		{"host vacío de puerto", "GET", aqui, map[string]string{"Host": "127.0.0.1"}, true, 403},
		{"portada sin llave", "GET", aqui, nil, false, 401},
		{"index sin llave", "GET", aqui + "index.html", nil, false, 401},
		{"portada con llave", "GET", aqui, nil, true, 200},
		{"con la llave y sin saber el camino", "GET", "/", nil, true, 401},
		{"con la llave y sin saber el camino, por su nombre", "GET", "/index.html", nil, true, 401},
		{"con la llave y otro camino", "GET", "/" + strings.Repeat("a", 32) + "/", nil, true, 401},
		{"api dentro del camino, que no pide token", "GET", aqui + "local/estado", nil, true, 404},
		{"api sin token", "GET", "/local/estado", nil, true, 401},
		{"api con token malo", "GET", "/local/estado", map[string]string{"X-Token": strings.Repeat("0", 64)}, true, 401},
		{"api con token vacío", "GET", "/local/estado", map[string]string{"X-Token": ""}, true, 401},
		{"api bien", "GET", "/local/estado", map[string]string{"X-Token": tok}, false, 200},
		{"origen ajeno", "POST", "/local/parar", map[string]string{"X-Token": tok, "Origin": "https://malo.example"}, true, 403},
		{"origen null", "POST", "/local/parar", map[string]string{"X-Token": tok, "Origin": "null"}, true, 403},
		{"origen con otro puerto", "POST", "/local/parar", map[string]string{"X-Token": tok, "Origin": "http://127.0.0.1:1"}, true, 403},
		{"origen https", "POST", "/local/parar", map[string]string{"X-Token": tok, "Origin": "https://" + host}, true, 403},
		{"origen propio", "POST", "/local/parar", map[string]string{"X-Token": tok, "Origin": base}, true, 202},
		{"preflight ajeno", "OPTIONS", "/local/parar", map[string]string{"Origin": "https://malo.example", "Access-Control-Request-Headers": "x-token"}, false, 403},
		{"control sin llave", "POST", "/control/abrir", nil, true, 403},
		{"control con token", "POST", "/control/salir", map[string]string{"X-Llave": tok}, true, 403},
		{"control desde una web", "POST", "/control/abrir", map[string]string{"X-Llave": m.a.srv.llave, "Origin": base}, true, 403},
		{"entrada inventada", "GET", "/entrar?c=" + strings.Repeat("a", 64), nil, false, 401},
		{"fuera de la carpeta", "GET", aqui + "../../etc/passwd", nil, true, 307}, // limpia la ruta: lleva a /etc/passwd, que tampoco existe
		{"fuera de la carpeta, ya limpia", "GET", aqui + "etc/passwd", nil, true, 404},
		{"fuera con %2e", "GET", aqui + "%2e%2e/%2e%2e/etc/passwd", nil, true, 404},
		{"carpeta", "GET", aqui + "assets", nil, true, 404},
		{"red pública sin token", "GET", aqui + "v1/red", nil, false, 200},
		{"fichero desconocido", "GET", aqui + "v1/ficheros/" + strings.Repeat("a", 64), nil, false, 404},
		{"palabras por GET", "GET", "/local/cartera/palabras", map[string]string{"X-Token": tok}, true, 404},
		{"el navegador abre la página", "GET", aqui, map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate"}, true, 200},
		{"la pide un guion de otra pestaña", "GET", aqui, map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors"}, true, 401},
		{"la pide un guion con su nombre", "GET", aqui + "index.html", map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "same-origin"}, true, 401},
		{"la pide un guion puesto en medio", "GET", aqui, map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "navigate"}, true, 401},
		{"dentro de un marco", "GET", aqui, map[string]string{"Sec-Fetch-Dest": "iframe", "Sec-Fetch-Mode": "navigate"}, true, 401},
		{"la hoja de los letreros", "GET", "/letrero.css", nil, false, 200},
		{"su icono", "GET", "/icono.svg", nil, false, 200},
		{"sus letras", "GET", "/letras/geist.woff2", nil, false, 200},
		{"por las letras no se llega a la página", "GET", "/letras/../index.html", nil, true, 404},
		{"ni al resto de la web", "GET", "/letras/../assets/a.js", nil, true, 404},
	}
	for _, c := range casos {
		n, b, h := pide(c.metodo, c.ruta, c.h, c.galleta)
		if n != c.espera {
			t.Errorf("%s: %d, se esperaba %d: %.200s", c.que, n, c.espera, b)
		}
		if h.Get("Access-Control-Allow-Origin") != "" || h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") ||
			h.Get("Cross-Origin-Resource-Policy") != "same-origin" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: cabeceras %v", c.que, h)
		}
		if n != 200 && (strings.Contains(b, tok) || strings.Contains(b, aqui)) {
			t.Errorf("%s: enseña el token o el camino", c.que)
		}
	}
	// A una persona que escribe mal la dirección se le contesta con una página, no con código.
	for ruta, host := range map[string]string{aqui + "no-hay": "", "/": "0.0.0.0:7788", "/letras/no-hay": ""} {
		h := map[string]string{"Accept": "text/html,*/*"}
		if host != "" {
			h["Host"] = host
		}
		if n, b, c := pide("GET", ruta, h, true); n < 400 || !strings.HasPrefix(c.Get("Content-Type"), "text/html") || !strings.Contains(b, "<h1>") || strings.Contains(b, aqui) {
			t.Errorf("%s: %d %s", ruta, n, b)
		}
	}
	// La dirección de entrada vale una sola vez, y un guion no la puede gastar. Si está metido en medio, se le echa.
	u := strings.TrimPrefix(m.a.srv.entrada(), base)
	for modo, borra := range map[string]string{"cors": "", "navigate": `"storage"`} {
		n, _, h := pide("GET", u, map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": modo}, false)
		if n != 401 || h.Get("Set-Cookie") != "" || h.Get("Clear-Site-Data") != borra {
			t.Errorf("un guion (%s) con la dirección de entrada: %d %v", modo, n, h)
		}
	}
	// Las galletas no miran el puerto: sin el camino, el navegador se la daría a cualquiera que escuche en 127.0.0.1.
	if n, _, h := pide("GET", u, nil, false); n != 200 || !strings.Contains(h.Get("Set-Cookie"), "HttpOnly; SameSite=Strict") || !strings.Contains(h.Get("Set-Cookie"), "; Path="+aqui+";") {
		t.Errorf("entrada: %d %v", n, h["Set-Cookie"])
	}
	if n, _, _ := pide("GET", u, nil, false); n != 401 {
		t.Errorf("la entrada ha valido dos veces: %d", n)
	}
	if n, b, _ := pide("GET", aqui+"v1/red", nil, false); n != 200 || !strings.Contains(b, `"nombre":"cruda"`) {
		t.Errorf("red.json no va tal cual: %s", b)
	}
	b, err := os.Stat(filepath.Join(m.dir, ficheroInstancia))
	if err != nil || runtime.GOOS != "windows" && b.Mode().Perm() != 0o600 { // en Windows protege la carpeta de la persona
		t.Errorf("permisos de la llave: %v %v", b.Mode(), err)
	}
	// Una galleta de otra vez no vale: pudo recogerla otra cuenta del ordenador mientras el programa estaba cerrado.
	m.cerrar()
	m = montar(t, m.dir, nil)
	base = m.pag.base
	if n, _, _ := pide("GET", m.pag.camino, nil, true); n != 401 {
		t.Errorf("la galleta de la vez anterior sigue abriendo la cartera: %d", n)
	}
	if n, b, _ := pide("GET", aqui, nil, true); n != 401 || !strings.Contains(b, "desde su icono") || m.pag.camino == aqui {
		t.Errorf("una pestaña de la vez anterior: %d %s", n, b)
	}
}

// La página vive en un camino distinto cada vez, y lo suyo debe pedirlo ahí mismo. Con una dirección que empiece por «/», el
// navegador usaría la copia que tuviera guardada, y se la pudo dar otro programa que ocupara este puerto antes.
func TestLaPaginaPideTodoEnSuCamino(t *testing.T) {
	b, err := web.Dist.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	l := regexp.MustCompile(`(?:src|href)="[^"]*"`).FindAllString(string(b), -1)
	if len(l) < 5 {
		t.Fatalf("no encuentro lo que pide la página: %v", l)
	}
	for _, x := range l {
		if strings.Contains(x, `"/`) || strings.Contains(x, "://") {
			t.Error(x)
		}
	}
}

func TestAjustes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	m := montar(t, t.TempDir(), nil)
	pide := func(cuerpo string) (Ajustes, error) {
		var a Ajustes
		err := m.pag.json(context.Background(), "POST", "/local/ajustes", cuerpo, &a)
		return a, err
	}
	a, err := pide(`{"minutos_libre":10,"solo_enchufado":false}`)
	if err != nil || a.MinutosLibre != 10 || a.SoloEnchufado || !a.PausaEnUso {
		t.Fatalf("%+v %v", a, err)
	}
	for _, c := range []string{`{"minutos_libre":0}`, `{"minutos_libre":61}`, `{"huecos":0}`, `{"huecos":2}`, `{"huecos_max":9}`, `{"nada":1}`, `[]`, `null`, `{"arranque":"si"}`,
		`{"minutos_libre":5,"huecos":99}`, `{"despierto":null}`, `{"aviso_aceptado":"<b>"}`, `{"no_disponibles":[]}`, `{"minutos_libre":3.5}`} {
		if _, err := pide(c); err == nil || !strings.Contains(err.Error(), "400") {
			t.Errorf("%s: debía dar 400: %v", c, err)
		}
	}
	if err := m.pag.json(context.Background(), "GET", "/local/ajustes", "", &a); err != nil || a.MinutosLibre != 10 {
		t.Fatalf("un cambio malo ha tocado algo: %+v %v", a, err)
	}
	if a, err = pide(`{"arranque":true}`); err != nil || !a.Arranque || !hayArranque() {
		t.Fatalf("arranque: %+v %v", a, err)
	}
	if a, err = pide(`{"arranque":false}`); err != nil || a.Arranque || hayArranque() {
		t.Fatalf("arranque quitado: %+v %v", a, err)
	}
}

func TestCartera(t *testing.T) {
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		s := "5"
		c.Dinero = func(context.Context) (Dinero, error) { return Dinero{Saldo: &s}, nil }
	})
	m.manda("/local/ajustes", `{"aviso_aceptado":"1"}`)
	var c EstadoCartera
	for i := 0; i < 50 && c.Saldo == nil; i++ {
		if err := m.pag.json(context.Background(), "GET", "/local/cartera", "", &c); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c.Cuenta != (carteraDePrueba{}).Cuenta() || c.Saldo == nil || *c.Saldo != "5" || c.Pendientes != nil || c.Pagos == nil || c.PalabrasApuntadas || c.CodigoCopia != "ABCD-EFGH" {
		t.Fatalf("%s", jsonDe(c))
	}
	if bytes.Contains(jsonDe(c), []byte("uno")) {
		t.Fatal("la cartera enseña las palabras")
	}
	var p struct{ Palabras []string }
	if err := m.pag.json(context.Background(), "POST", "/local/cartera/palabras", `{}`, &p); err == nil {
		t.Fatal("ha dado las palabras sin confirmar")
	}
	if err := m.pag.json(context.Background(), "POST", "/local/cartera/palabras", `{"confirmo":true}`, &p); err != nil || len(p.Palabras) != 12 {
		t.Fatal(err, p)
	}
	m.manda("/local/cartera/apuntadas", "{}")
	if err := m.pag.json(context.Background(), "GET", "/local/cartera", "", &c); err != nil || !c.PalabrasApuntadas {
		t.Fatal(err, c)
	}
}

// Sin red el programa sigue sirviendo: IA privada, y «trabajar» no se anuncia.
func TestSinRed(t *testing.T) {
	m := montar(t, t.TempDir(), func(c *Config, m *montaje) { c.Red, c.RedCruda, c.NuevoNodo, m.ia.listo = nil, nil, nil, true })
	e := m.estado()
	if e.Red != nil || e.Monedas != nil || strings.Contains(strings.Join(e.Funciones, ","), "trabajar") {
		t.Fatalf("%s", jsonDe(e))
	}
	if err := m.pag.json(context.Background(), "POST", "/local/empezar", `{"acepta":"1"}`, nil); err == nil || !strings.Contains(err.Error(), "501") {
		t.Fatal(err)
	}
	if err := m.pag.json(context.Background(), "GET", m.pag.camino+"v1/red", "", nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
	r, err := m.pag.preguntar(context.Background(), "hola")
	if err != nil || r.Fichas == 0 || len(r.Modelo) != 64 {
		t.Fatal(err, r)
	}
	if e := m.estado(); e.Fase != "parado" || e.Encendido {
		t.Fatalf("charlar no debe encender nada: %s", jsonDe(e))
	}
}

func TestCharlaErrores(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	casos := []struct{ cuerpo, codigo string }{
		{`{"mensajes":[{"rol":"usuario","texto":"hola"}]}`, "409"}, // IA sin bajar
		{`{`, "400"}, {`{"mensajes":[]}`, "400"}, {`{"mensajes":[{"rol":"asistente","texto":"x"}]}`, "400"},
		{`{"mensajes":[{"rol":"otro","texto":"x"}]}`, "400"}, {`{"mensajes":[{"rol":"usuario","texto":"  "}]}`, "400"},
		{`{"mensajes":[{"rol":"usuario","texto":"x"},{"rol":"sistema","texto":"x"},{"rol":"usuario","texto":"x"}]}`, "400"},
		{`{"mensajes":[{"rol":"usuario","texto":"x"}],"max_fichas":1025}`, "400"},
		{`{"mensajes":[{"rol":"usuario","texto":"x"}],"t_mil":100}`, "400"},
		{`{"mensajes":[{"rol":"usuario","texto":"x"}],"t_mil":1300}`, "400"},
		{`{"mensajes":[{"rol":"usuario","texto":"` + strings.Repeat("a", maxCuerpo) + `"}]}`, "413"},
	}
	for _, c := range casos {
		if _, err := m.pag.pedir(context.Background(), "POST", "/local/chat", c.cuerpo); err == nil || !strings.Contains(err.Error(), c.codigo) {
			t.Errorf("%.60s: se esperaba %s: %v", c.cuerpo, c.codigo, err)
		}
	}
	m.manda("/local/modelo/bajar", "{}")
	m.hasta("modelo bajado", func(e Estado) bool { return e.Modelo.Listo })
	if e := m.estado(); e.Encendido {
		t.Fatal("bajar la IA para uso privado no debe encender el trabajo")
	}
	if _, err := m.pag.preguntar(context.Background(), strings.Repeat("palabra ", 4100)); err == nil || !strings.Contains(err.Error(), "demasiado larga") {
		t.Errorf("demasiado largo: %v", err)
	}
	m.ia.mu.Lock()
	m.ia.errAbrir = errors.New("motor roto")
	m.ia.mu.Unlock()
	m.a.cerrarIA()
	if _, err := m.pag.preguntar(context.Background(), "hola"); err == nil || !strings.Contains(err.Error(), "motor roto") {
		t.Errorf("motor roto: %v", err)
	}
}

// Cerrar la conexión detiene la respuesta y deja el motor libre.
func TestCharlaCortada(t *testing.T) {
	m := montar(t, t.TempDir(), func(_ *Config, m *montaje) { m.ia.listo = true; m.ia.m.pausa = 20 * time.Millisecond })
	ctx, cortar := context.WithCancel(context.Background())
	r, err := m.pag.pedir(ctx, "POST", "/local/chat", `{"mensajes":[{"rol":"usuario","texto":"cuento largo"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	b := bufio.NewReader(r.Body)
	for {
		l, err := b.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(l, "event: trozo") {
			break
		}
	}
	cortar()
	r.Body.Close()
	time.Sleep(200 * time.Millisecond)
	f := m.ia.m.fichas.Load()
	time.Sleep(200 * time.Millisecond)
	if g := m.ia.m.fichas.Load(); g != f {
		t.Fatalf("sigue escribiendo para nadie: %d fichas", g-f)
	}
	if n := m.a.reparto.Personas(); n != 0 {
		t.Fatalf("quedan %d charlas", n)
	}
}

func TestFallosConRazon(t *testing.T) {
	m := montar(t, t.TempDir(), func(_ *Config, m *montaje) {
		m.ia.bajar = func(context.Context, func(string, int64, int64)) error {
			return &Averia{Motivo: "disco", Detalle: "Hacen falta 3,6 GB libres y quedan 1,0 GB."}
		}
	})
	m.manda("/local/empezar", `{"acepta":"1"}`)
	e := m.hasta("error de disco", faseEs("error", "disco"))
	if e.Detalle == nil || !strings.Contains(*e.Detalle, "3,6 GB") || !e.Encendido {
		t.Fatalf("%s", jsonDe(e))
	}
	m.manda("/local/parar", "{}")
	m.hasta("parado", faseEs("parado", ""))
}

func TestSalir(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))
	m.manda("/local/salir", "{}")
	select {
	case err := <-m.fin:
		if err != nil {
			t.Fatal(err)
		}
		m.fin <- nil
	case <-time.After(10 * time.Second):
		t.Fatal("no se cierra")
	}
	if !m.ia.m.cerrado.Load() {
		t.Fatal("el motor se ha quedado abierto")
	}
	if _, err := os.Stat(filepath.Join(m.dir, ficheroInstancia)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("queda el fichero de instancia")
	}
}

// --- Reparto del motor ---

func peticionLarga(n int) motor.Peticion {
	return motor.Peticion{Entrada: []int32{9, 8, 7}, MaxFichas: n, Muestreo: motor.Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 42}}
}

// La persona interrumpe una tarea, contesta enseguida, y la tarea acaba igual que si nadie la hubiera tocado.
func TestLaPersonaPrimero(t *testing.T) {
	m := nuevoMotorDePrueba(2*time.Millisecond, 0)
	quiero, err := m.Generar(context.Background(), peticionLarga(120), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := NuevoReparto(m)
	var mu sync.Mutex
	var vistas []int32
	hecho := make(chan motor.Respuesta, 1)
	go func() {
		x, err := r.Tareas().Generar(context.Background(), peticionLarga(120), func(f int32, _ string) { mu.Lock(); vistas = append(vistas, f); mu.Unlock() })
		if err != nil {
			t.Error(err)
		}
		hecho <- x
	}()
	for range 3 {
		time.Sleep(40 * time.Millisecond)
		ini := time.Now()
		p, soltar, err := r.Persona(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(ini); d > 100*time.Millisecond {
			t.Errorf("la persona ha esperado %v", d)
		}
		if _, err := p.Generar(context.Background(), peticionLarga(10), nil); err != nil {
			t.Error(err)
		}
		soltar()
		soltar() // soltar dos veces no rompe nada
	}
	x := <-hecho
	if fmt.Sprint(x) != fmt.Sprint(quiero) {
		t.Fatalf("la tarea interrumpida no da lo mismo\n%v\n%v", x, quiero)
	}
	if fmt.Sprint(vistas) != fmt.Sprint(quiero.Fichas) {
		t.Fatalf("fichas repetidas o perdidas: %d de %d", len(vistas), len(quiero.Fichas))
	}
	if m.choques.Load() > 0 {
		t.Fatal("dos a la vez")
	}
}

// Un nodo que se queda quieto dentro de su función no puede impedir que la persona use la IA.
func TestNodoParadoNoEstorba(t *testing.T) {
	r := NuevoReparto(nuevoMotorDePrueba(time.Millisecond, 0))
	atasco, hecho := make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := r.Tareas().Generar(context.Background(), peticionLarga(50), func(int32, string) { <-atasco })
		hecho <- err
	}()
	time.Sleep(20 * time.Millisecond)
	ctx, fin := context.WithTimeout(context.Background(), 2*time.Second)
	defer fin()
	_, soltar, err := r.Persona(ctx)
	if err != nil {
		t.Fatal("la persona no ha podido entrar:", err)
	}
	soltar()
	close(atasco)
	if err := <-hecho; err != nil {
		t.Fatal(err)
	}
}

func TestPausaDeTareas(t *testing.T) {
	m := nuevoMotorDePrueba(time.Millisecond, 0)
	quiero, _ := m.Generar(context.Background(), peticionLarga(60), nil)
	rev, err := m.Revisar(context.Background(), peticionLarga(60), quiero)
	if err != nil {
		t.Fatal(err)
	}
	r := NuevoReparto(m)
	g, v := make(chan motor.Respuesta, 1), make(chan any, 1)
	go func() { x, _ := r.Tareas().Generar(context.Background(), peticionLarga(60), nil); g <- x }()
	time.Sleep(20 * time.Millisecond)
	r.Pausar(true, false)
	time.Sleep(20 * time.Millisecond)
	f := m.fichas.Load()
	time.Sleep(100 * time.Millisecond)
	if m.fichas.Load() != f {
		t.Fatal("en pausa sigue calculando")
	}
	r.Pausar(false, false)
	if x := <-g; fmt.Sprint(x) != fmt.Sprint(quiero) {
		t.Fatal("la pausa ha cambiado el resultado")
	}
	antes := m.fichas.Load()
	go func() { x, _ := r.Tareas().Revisar(context.Background(), peticionLarga(60), quiero); v <- x }()
	time.Sleep(20 * time.Millisecond)
	r.Pausar(true, false)
	time.Sleep(20 * time.Millisecond)
	f = m.fichas.Load()
	time.Sleep(100 * time.Millisecond)
	if m.fichas.Load() != f {
		t.Fatal("el repaso no respeta la pausa")
	}
	r.Pausar(false, false)
	if x := <-v; fmt.Sprint(x) != fmt.Sprint(rev) {
		t.Fatal("el repaso pausado no da lo mismo")
	}
	if n := int(m.fichas.Load() - antes); n > len(quiero.Fichas)+3 {
		t.Fatalf("el repaso pausado ha vuelto a empezar: %d pasos para %d fichas", n, len(quiero.Fichas))
	}
	// Cancelar durante una pausa vuelve enseguida.
	r.Pausar(true, false)
	ctx, fin := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer fin()
	if _, err := r.Tareas().Generar(ctx, peticionLarga(10), nil); err == nil {
		t.Fatal("debía cancelarse")
	}
}

func TestVariasPersonasALaVez(t *testing.T) {
	m := montar(t, t.TempDir(), func(_ *Config, m *montaje) { m.ia.listo = true })
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))
	var g sync.WaitGroup
	for range 6 {
		g.Go(func() {
			r, err := m.pag.preguntar(context.Background(), "hola")
			if err != nil || r.Respuesta == "" {
				t.Errorf("%v %+v", err, r)
			}
		})
	}
	g.Wait()
	if m.ia.abiertos != 1 {
		t.Fatalf("la IA se ha abierto %d veces", m.ia.abiertos)
	}
}

func TestEstadoTieneTodosLosCampos(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	r, err := m.pag.pedir(context.Background(), "GET", "/local/estado", "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var v map[string]any
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"v", "version", "sistema", "funciones", "encendido", "fase", "motivo", "detalle", "desde_ms", "sigue_en_s", "despierto", "progreso",
		"modelo", "equipo", "hoy", "monedas", "red", "actualizacion", "ensenar", "avisos"} {
		if _, hay := v[k]; !hay {
			t.Errorf("falta %s", k)
		}
	}
}

// otraCartera es una cartera distinta de la de siempre.
type otraCartera struct{ carteraDePrueba }

func (otraCartera) Cuenta() string { return "0x00000000000000000000000000000000000000c2" }

func (m *montaje) aviso(codigo string) string {
	m.t.Helper()
	for _, a := range m.estado().Avisos {
		if a.Codigo == codigo {
			return a.Texto
		}
	}
	return ""
}

// Si en la carpeta aparece otra cartera, haber apuntado las palabras de la primera no vale para ella, y se dice.
func TestCarteraCambiada(t *testing.T) {
	dir := t.TempDir()
	apuntadas := func(m *montaje) bool {
		t.Helper()
		var c EstadoCartera
		if err := m.pag.json(context.Background(), "GET", "/local/cartera", "", &c); err != nil {
			t.Fatal(err)
		}
		return c.PalabrasApuntadas
	}
	m := montar(t, dir, nil)
	m.manda("/local/cartera/apuntadas", "{}")
	if !apuntadas(m) || m.aviso("cartera_cambiada") != "" {
		t.Fatal("la primera cartera es la de siempre")
	}
	m.cerrar()
	otra := func(c *Config, _ *montaje) { c.Cartera = func() (Cartera, error) { return otraCartera{}, nil } }
	for range 2 { // el aviso sigue aunque se cierre el programa
		m = montar(t, dir, otra)
		if apuntadas(m) {
			t.Fatal("dice que las palabras de la cartera nueva están apuntadas, y nadie las ha visto")
		}
		if s := m.aviso("cartera_cambiada"); !strings.Contains(s, "0x000000…0000c1") || !strings.Contains(s, "0x000000…0000c2") {
			t.Fatalf("no avisa de que la cartera es otra: %q", s)
		}
		m.cerrar()
	}
	m = montar(t, dir, otra)
	m.manda("/local/cartera/apuntadas", "{}")
	if !apuntadas(m) || m.aviso("cartera_cambiada") != "" {
		t.Fatal("apuntadas las nuevas, ya no hay nada que avisar")
	}
}

// Con la cartera estropeada la persona tiene que enterarse, y de la razón verdadera.
func TestCarteraQueNoAbre(t *testing.T) {
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		c.Cartera = func() (Cartera, error) { return nil, errors.New("el fichero de la cartera está estropeado") }
	})
	if s := m.aviso("cartera"); s != "No puedo abrir tu cartera: el fichero de la cartera está estropeado." {
		t.Fatalf("la página no lo dice: %q", s)
	}
	if s := m.orden("/local/cartera/palabras", `{"confirmo":true}`, nil); !strings.Contains(s, "está estropeado") {
		t.Fatal(s)
	}
}

// Quien solo usa la IA en privado no ha aceptado que nada suyo sea público: ni siquiera se pregunta por su cartera.
func TestSinAceptarNoSePreguntaPorLaCartera(t *testing.T) {
	var veces atomic.Int32
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		c.Dinero = func(context.Context) (Dinero, error) { veces.Add(1); return Dinero{}, nil }
	})
	time.Sleep(300 * time.Millisecond)
	if n := veces.Load(); n != 0 {
		t.Fatalf("la dirección de la cartera ha salido %d veces sin permiso", n)
	}
	m.manda("/local/empezar", `{"acepta":"1"}`)
	for i := 0; veces.Load() == 0; i++ {
		if i > 200 {
			t.Fatal("tras aceptar no se leen las monedas")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Con el disco lleno nada queda a medias: ni dice que ayuda sin ayudar, ni que gasta monedas si no lo ha guardado.
func TestDiscoLleno(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "datos")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := montar(t, dir, nil)
	if err := os.Rename(dir, dir+"-lleno"); err != nil { // no se puede escribir ningún fichero nuevo
		t.Skip(err)
	}
	for ruta, cuerpo := range map[string]string{"/local/empezar": `{"acepta":"1"}`, "/local/ajustes": `{"usar_monedas":true}`, "/local/cartera/apuntadas": "{}"} {
		if s := m.orden(ruta, cuerpo, nil); !strings.Contains(s, "500") {
			t.Fatalf("%s: %q", ruta, s)
		}
	}
	if err := os.Rename(dir+"-lleno", dir); err != nil {
		t.Fatal(err)
	}
	var a Ajustes
	if err := m.pag.json(context.Background(), "GET", "/local/ajustes", "", &a); err != nil || a.UsarMonedas || a.AvisoAceptado != nil {
		t.Fatalf("se ha quedado con ajustes que no ha guardado: %+v %v", a, err)
	}
	var c EstadoCartera
	if err := m.pag.json(context.Background(), "GET", "/local/cartera", "", &c); err != nil || c.PalabrasApuntadas {
		t.Fatalf("dice que las palabras están apuntadas, y mañana dirá que no: %v", err)
	}
	if e := m.estado(); e.Encendido || e.Fase != "parado" {
		t.Fatalf("dice que ayuda y no es verdad: %s", jsonDe(e))
	}
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabajando", faseEs("trabajando", "examinando"))
}

// La IA bajada se ha estropeado en el disco: mide lo mismo y no es la misma. Tiene que poder bajarse otra vez.
func TestModeloEstropeado(t *testing.T) {
	const bueno, malo = "los pesos del modelo", "los pesos del modulo"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "m.gguf", time.Time{}, strings.NewReader(bueno))
	}))
	defer s.Close()
	dir, mot := t.TempDir(), t.TempDir()
	man := manifiestoDePrueba()
	man.Motor, man.Modelo.Bytes, man.Modelo.Fuentes = "", int64(len(bueno)), []string{s.URL}
	man.Modelo.Sha256 = sobre.ID([]byte(bueno))
	ruta := filepath.Join(dir, "modelos", man.Modelo.Archivo)
	for _, n := range []string{"llama-server", "llama-server.exe"} {
		if err := os.WriteFile(filepath.Join(mot, n), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Mkdir(filepath.Dir(ruta), 0o755), os.WriteFile(ruta, []byte(malo), 0o644)); err != nil {
		t.Fatal(err)
	}
	m := montar(t, dir, func(c *Config, _ *montaje) { c.IA = &IALocal{Datos: dir, Dentro: [][]byte{jsonDe(man)}, Carpeta: mot} })
	if _, err := m.pag.preguntar(context.Background(), "hola"); err == nil || !strings.Contains(err.Error(), "bajarlo otra vez") {
		t.Fatalf("no dice qué pasa ni qué hacer: %v", err)
	}
	if e := m.estado(); e.Modelo.Listo {
		t.Fatal("sigue dando por buena una IA estropeada")
	}
	m.manda("/local/modelo/bajar", "{}")
	m.hasta("bajada", func(e Estado) bool { return e.Modelo.Listo })
	if b, err := os.ReadFile(ruta); err != nil || string(b) != bueno {
		t.Fatalf("%q %v", b, err)
	}
}

// Una bajada cortada sigue aunque el resto quepa justo: lo que ya está en el disco no se pide otra vez.
func TestSeguirUnaBajadaCortada(t *testing.T) {
	dir := t.TempDir()
	libre, err := SitioLibre(dir)
	if err != nil {
		t.Skip(err)
	}
	m := montar(t, dir, func(_ *Config, m *montaje) { m.ia.manifiest.Modelo.Bytes = libre + 2*margenDisco })
	bajar := func() Estado {
		m.manda("/local/modelo/bajar", "{}")
		return m.hasta("algo", func(e Estado) bool { return e.Fase == "error" || e.Modelo.Listo })
	}
	if e := bajar(); e.Motivo == nil || *e.Motivo != "disco" {
		t.Fatalf("no cabe y no lo dice: %s", jsonDe(e))
	}
	// Casi todo está ya bajado. El fichero de la prueba no ocupa de verdad: solo dice su tamaño.
	x := m.ia.manifiest.Modelo
	parcial := filepath.Join(dir, "modelos", x.Archivo+"."+x.Sha256[:12]+".parcial")
	if err := errors.Join(os.Mkdir(filepath.Dir(parcial), 0o755), os.WriteFile(parcial, nil, 0o644), os.Truncate(parcial, x.Bytes-margenDisco)); err != nil {
		t.Skip(err)
	}
	if e := bajar(); !e.Modelo.Listo {
		t.Fatalf("hay sitio de sobra para lo que falta y no sigue: %s", *e.Detalle)
	}
}

// La red cambia de IA con el programa abierto: se cambia sola, sin cortar una charla a medias y sin tener nunca dos abiertas. Si
// después pasa a una que no cabe, se dice, solo se entrega lo pendiente y la de antes sigue sirviendo en privado.
func TestCambiaDeIASola(t *testing.T) {
	uno, dos := manifiestoDePrueba(), manifiestoDePrueba()
	dos.Modelo.Nombre, dos.Modelo.Sha256 = "Otro modelo", strings.Repeat("b", 64)
	primero, segundo := nuevoMotorDePrueba(20*time.Millisecond, 0), nuevoMotorDePrueba(time.Millisecond, 0)
	var fase atomic.Int32 // 0 = la primera; 1 = la segunda; 2 = una que no cabe
	var sinMotor atomic.Int32
	m := montar(t, t.TempDir(), func(c *Config, m *montaje) {
		m.ia.m = primero
		m.ia.cambia = func(sha string) {
			if sha != sobre.ID(jsonDe(dos)) || !primero.cerrado.Load() {
				t.Errorf("cambia a %s con la de antes abierta", sha)
			}
			m.ia.manifiest, m.ia.m = dos, segundo
		}
		c.Vigente = func(context.Context) (string, *Averia, error) {
			switch fase.Load() {
			case 0:
				return sobre.ID(jsonDe(uno)), nil, nil
			case 1:
				return sobre.ID(jsonDe(dos)), nil, nil
			}
			return "", &Averia{Motivo: "memoria", Detalle: "La red usa ahora otra IA que no cabe aquí."}, nil
		}
		c.NuevoNodo = func(_ context.Context, mo motor.Motor, _ int) (Nodo, error) {
			if mo == nil {
				sinMotor.Add(1)
			}
			return &nodoQueCambia{nodoDePrueba{m: mo}, &fase, fase.Load()}, nil
		}
	})
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabaja con la primera", func(e Estado) bool { return e.Fase == "trabajando" && e.Modelo.Nombre == "Modelo de prueba" })
	charla := make(chan ResultadoPrueba, 1)
	go func() {
		r, err := m.pag.preguntar(context.Background(), "hola")
		if err != nil {
			t.Error(err)
		}
		charla <- r
	}()
	for primero.fichas.Load() == 0 || func() bool { m.a.mu.Lock(); defer m.a.mu.Unlock(); return m.a.usosIA < 2 }() {
		time.Sleep(5 * time.Millisecond)
	}
	fase.Store(1)
	if r := <-charla; r.Modelo != sobre.ID(jsonDe(uno)) || r.Fichas == 0 {
		t.Fatalf("la charla a medias termina con la IA con la que empezó: %+v", r)
	}
	e := m.hasta("pasa a la segunda", func(e Estado) bool { return e.Modelo != nil && e.Modelo.Nombre == "Otro modelo" && e.Modelo.Listo })
	if e.Fase == "error" {
		t.Fatalf("%s", jsonDe(e))
	}
	if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Modelo != sobre.ID(jsonDe(dos)) {
		t.Fatal(r, err)
	}
	fase.Store(2)
	e = m.hasta("dice que no cabe", faseEs("error", "memoria"))
	if e.Detalle == nil || !strings.Contains(*e.Detalle, "no cabe aquí") || !e.Encendido {
		t.Fatalf("%s", jsonDe(e))
	}
	for sinMotor.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Modelo != sobre.ID(jsonDe(dos)) {
		t.Fatal("en privado sigue sirviendo la que hay:", r, err)
	}
}

// Si la IA que pasa a usar la red no se puede bajar todavía, se dice y se vuelve a intentar; mientras, la de antes sigue sirviendo para las preguntas de la persona, y se ve que contesta ella.
func TestMientrasNoBajaLaNuevaSirveLaDeAntes(t *testing.T) {
	uno, dos := manifiestoDePrueba(), manifiestoDePrueba()
	dos.Modelo.Nombre, dos.Modelo.Sha256 = "Otro modelo", strings.Repeat("b", 64)
	segundo := nuevoMotorDePrueba(time.Millisecond, 0)
	var fase atomic.Int32
	var llega atomic.Bool
	m := montar(t, t.TempDir(), func(c *Config, m *montaje) {
		m.ia.m = nuevoMotorDePrueba(time.Millisecond, 0)
		m.ia.otra = &iaDePrueba{manifiest: dos, bajar: func(context.Context, func(string, int64, int64)) error {
			if !llega.Load() {
				return &Averia{Motivo: "descarga", Detalle: "Nadie da el fichero."}
			}
			return nil
		}}
		m.ia.cambia = func(string) {
			if !llega.Load() {
				t.Error("quita la de antes sin tener la nueva")
			}
			m.ia.manifiest, m.ia.m = dos, segundo
		}
		c.Vigente = func(context.Context) (string, *Averia, error) {
			return sobre.ID(jsonDe([]tipos.Manifiesto{uno, dos}[fase.Load()])), nil, nil
		}
		c.NuevoNodo = func(_ context.Context, mo motor.Motor, _ int) (Nodo, error) {
			return &nodoQueCambia{nodoDePrueba{m: mo}, &fase, fase.Load()}, nil
		}
	})
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabaja con la primera", func(e Estado) bool { return e.Fase == "trabajando" })
	fase.Store(1)
	e := m.hasta("dice que no la puede bajar", faseEs("error", "descarga"))
	if e.Detalle == nil || !strings.Contains(*e.Detalle, "sigue aquí la de antes") || !e.Modelo.Listo {
		t.Fatalf("%s", jsonDe(e))
	}
	if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Modelo != sobre.ID(jsonDe(uno)) {
		t.Fatal(r, err)
	}
	llega.Store(true)
	m.hasta("pasa a la segunda", func(e Estado) bool { return e.Modelo != nil && e.Modelo.Nombre == "Otro modelo" && e.Modelo.Listo })
	if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Modelo != sobre.ID(jsonDe(dos)) {
		t.Fatal(r, err)
	}
}

// La IA mejorada es solo para las preguntas de la persona. Al empezar a ayudar vuelve la de la red, al parar vuelve la mejorada, y se recuerda
// al abrir el programa otro día.
func TestIAMejorada(t *testing.T) {
	red, mejor := manifiestoDePrueba(), manifiestoDePrueba()
	mejor.Parche = &tipos.Parche{Tipo: "lora", Archivo: "mejora.gguf", Bytes: 7, Sha256: strings.Repeat("c", 64), Etiqueta: "experimental"}
	var ayuda atomic.Bool
	poner := func(c *Config, m *montaje) {
		c.Oficial, c.Mejora = sobre.ID(jsonDe(red)), sobre.ID(jsonDe(mejor))
		m.ia.cambia = func(sha string) {
			m.ia.manifiest = map[string]tipos.Manifiesto{c.Oficial: red, c.Mejora: mejor}[sha]
		}
		c.NuevoNodo = func(_ context.Context, mo motor.Motor, _ int) (Nodo, error) {
			if x, _, _ := m.ia.Manifiesto(context.Background()); x.Parche != nil {
				t.Error("ayuda con la mejorada: los demás darían su trabajo por malo")
			}
			ayuda.Store(true)
			return &nodoDePrueba{m: mo}, nil
		}
	}
	dir := t.TempDir()
	m := montar(t, dir, poner)
	con := func(mejorada bool) func(Estado) bool {
		return func(e Estado) bool { return e.Modelo != nil && (e.Modelo.Parche != nil) == mejorada }
	}
	pregunta := func(quiero tipos.Manifiesto) {
		t.Helper()
		m.manda("/local/modelo/bajar", "{}")
		m.hasta("está bajada", func(e Estado) bool { return e.Modelo != nil && e.Modelo.Listo })
		if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Modelo != sobre.ID(jsonDe(quiero)) {
			t.Fatal(r, err)
		}
	}
	if e := m.hasta("empieza con la de siempre", con(false)); !slices.Contains(e.Funciones, "mejora") {
		t.Fatal("la página no sabe que hay una mejorada", e.Funciones)
	}
	pregunta(red)
	m.manda("/local/ajustes", `{"mejora":true}`)
	m.hasta("pasa a la mejorada", con(true))
	pregunta(mejor)
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("ayuda con la de la red", func(e Estado) bool { return ayuda.Load() && con(false)(e) }) // tras una charla descansa un rato, pero ya está
	m.manda("/local/parar", "{}")
	m.hasta("al parar vuelve la mejorada", con(true))
	pregunta(mejor)
	m.cerrar()

	m = montar(t, dir, poner)
	m.hasta("se recuerda", con(true))
	pregunta(mejor)
	m.manda("/local/ajustes", `{"mejora":false}`)
	m.hasta("vuelve la de siempre", con(false))
	pregunta(red)
}

// nodoQueCambia trabaja hasta que la red pasa a otra IA.
type nodoQueCambia struct {
	nodoDePrueba
	fase *atomic.Int32
	mia  int32
}

func (n *nodoQueCambia) Correr(ctx context.Context) error {
	c, fin := context.WithCancel(ctx)
	defer fin()
	go func() {
		for c.Err() == nil && n.fase.Load() == n.mia {
			time.Sleep(5 * time.Millisecond)
		}
		fin()
	}()
	if n.m == nil {
		<-c.Done()
	} else {
		n.nodoDePrueba.Correr(c)
	}
	if ctx.Err() == nil {
		return ErrOtroModelo
	}
	return ctx.Err()
}

// En un ordenador pequeño se abre otra IA para hablar en privado. La página tiene que decir cuál es la de la red, y que esa aquí no cabe: si no, promete lo que no se puede cumplir.
func TestLaIADeLaRedNoSeConfundeConLaDeAqui(t *testing.T) {
	grande := []byte(`{"modelo":{"nombre":"la grande"}}`)
	sha := sobre.ID(grande)
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		c.DeLaRed = func() (string, string) { return sha, "hacen falta 32 GB" }
		c.Ficha = func(s string) []byte {
			if s == sha {
				return grande
			}
			return nil
		}
	})
	var r struct{ Modelo string }
	if err := m.pag.json(context.Background(), "GET", m.pag.camino+"v1/red", "", &r); err != nil || r.Modelo != sha {
		t.Errorf("dice que la de la red es %q: %v", r.Modelo, err)
	}
	var f struct{ Modelo struct{ Nombre string } }
	if err := m.pag.json(context.Background(), "GET", m.pag.camino+"v1/ficheros/"+sha, "", &f); err != nil || f.Modelo.Nombre != "la grande" {
		t.Errorf("no da su ficha: %+v %v", f, err)
	}
	if err := m.pag.json(context.Background(), "GET", m.pag.camino+"v1/ficheros/"+sobre.ID([]byte("otra")), "", nil); err == nil {
		t.Error("da una ficha que no tiene")
	}
	if e := m.a.Estado(); e.Red == nil || e.Red.NoCabe != "hacen falta 32 GB" {
		t.Errorf("no dice que no cabe: %+v", e.Red)
	}
}

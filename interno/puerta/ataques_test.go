//go:build pruebas

package puerta

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// crudo envía unos bytes cualesquiera y devuelve el código HTTP.
func (x *prueba) crudo(metodo, ruta string, cuerpo []byte, cab ...string) (int, string) {
	r, err := http.NewRequest(metodo, x.s.URL+ruta, bytes.NewReader(cuerpo))
	if err != nil {
		x.t.Fatal(err)
	}
	for i := 0; i+1 < len(cab); i += 2 {
		r.Header.Set(cab[i], cab[i+1])
	}
	resp, err := x.c.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, string(b)
}

func TestCuerposMalHechos(t *testing.T) {
	var diario bytes.Buffer
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		c.Registro = slog.New(slog.NewTextHandler(&diario, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	id := strings.Repeat("ab", 32)
	rutas := []string{"/v1/objetos", "/v1/finales", "/v1/sondeo", "/v1/preguntas", "/v1/preguntas/" + id + "/trozos", "/v1/diag"}
	az := rand.New(rand.NewPCG(1, 2))
	cuerpos := []string{"", "{", "null", "[]", "{}", `{"sobre":null}`, `{"sobre":{"t":"recibo","c":"%%%","f":"0x"}}`, `{"sobre":{"t":"nodo","c":"","f":""}}`,
		`{"sobre":{"t":"` + strings.Repeat("x", 5000) + `"}}`, strings.Repeat("[", 20000), `{"id":"../../etc/passwd","nodo":"0x0","enc":"","ct":""}`, "\x00\x01\x02", `{"id":1e999}`, `"texto"`}
	for range 60 {
		b := make([]byte, az.IntN(300))
		for i := range b {
			b[i] = byte(az.Uint32())
		}
		cuerpos = append(cuerpos, string(b))
	}
	for _, ruta := range rutas {
		for _, c := range cuerpos {
			if n, b := x.crudo("POST", ruta, []byte(c), "Content-Type", "application/json"); n < 400 || n >= 500 || !strings.Contains(b, `"error"`) || !strings.Contains(b, `"detalle"`) {
				t.Fatalf("%s con %.40q: %d %s", ruta, c, n, b)
			}
		}
		if n, _ := x.crudo("POST", ruta, []byte("no es gzip"), "Content-Encoding", "gzip"); n != 400 {
			t.Fatal(ruta, "gzip falso:", n)
		}
		if n, _ := x.crudo("POST", ruta, []byte("x"), "Content-Encoding", "br"); n != 415 {
			t.Fatal(ruta, "compresión desconocida:", n)
		}
		var o bytes.Buffer
		w := gzip.NewWriter(&o)
		w.Write(bytes.Repeat([]byte(" "), 80<<20))
		w.Close()
		ini := time.Now()
		if n, _ := x.crudo("POST", ruta, o.Bytes(), "Content-Encoding", "gzip"); n != 413 || time.Since(ini) > 3*time.Second {
			t.Fatal(ruta, "bomba comprimida:", n, time.Since(ini))
		}
	}
	for _, ruta := range []string{"/v1/hola", "/v1/hola?reto=zz", "/v1/hola?reto=" + strings.Repeat("a", 200), "/v1/ficheros/x", "/v1/ficheros/..%2f..%2fetc%2fpasswd", "/v1/repasos/x/y", "/v1/repasos/1/0x1",
		"/v1/repasos/18446744073709551615/" + falsos.Dir(falsos.Clave()), "/v1/preguntas/corta/flujo", "/v1/preguntas/" + id + "/flujo?desde=-1", "/v1/preguntas/" + id + "/flujo?desde=99999999999999999999",
		"/v1/cuentas/0x1", "/v1/cuentas/../../x", "/v1/nada"} {
		if n, b := x.crudo("GET", ruta, nil); n < 400 || n >= 500 {
			t.Fatalf("%s: %d %.80s", ruta, n, b)
		}
	}
	// Métodos que no tocan.
	if n, _ := x.crudo("DELETE", "/v1/objetos", nil); n != 404 && n != 405 {
		t.Fatal(n)
	}
	if strings.Contains(diario.String(), "fallo interno") {
		t.Fatal(diario.String())
	}
	if n, b := x.crudo("GET", "/v1/salud", nil); n != 200 || b != "ok" {
		t.Fatal("la puerta ya no contesta")
	}
}

func TestCORS(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), nil)
	r, _ := http.NewRequest("OPTIONS", x.s.URL+"/v1/preguntas", nil)
	r.Header.Set("Origin", "https://otra.example")
	r.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := x.c.Do(r)
	if err != nil || resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(strings.ToLower(resp.Header.Get("Access-Control-Allow-Headers")), "content-type") {
		t.Fatal(err, resp.StatusCode, resp.Header)
	}
	if resp, err = x.c.Get(x.s.URL + "/v1/estado"); err != nil || resp.Header.Get("Access-Control-Allow-Origin") != "*" || resp.Header.Get("X-Peticion") == "" {
		t.Fatal(err, resp.Header)
	}
}

func TestSondeosAjenosYRepetidos(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.EsperaSondeo = 300 * time.Millisecond
		c.Limites = &l
	})
	hacer := func(k *ecdsa.PrivateKey, cu enlace.CuerpoSondeo) string {
		s, _ := sobre.Cerrar(k, tipos.TSondeo, cu)
		return codigo(x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: s}, nil))
	}
	l := red.Red.Contratos.Liquidador
	ahora := time.Now().UnixMilli()
	yo := x.nombre()
	bueno := enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: ahora, Libres: 1}
	if c := hacer(red.Contestador, bueno); c != "" {
		t.Fatal(c)
	}
	if c := hacer(red.Contestador, bueno); c != "repetido" {
		t.Fatal("una puerta que copie un sondeo no puede usarlo otra vez:", c)
	}
	for _, c := range []struct {
		cu enlace.CuerpoSondeo
		q  string
	}{
		{enlace.CuerpoSondeo{V: 1, Red: falsos.Dir(falsos.Clave()), Puerta: yo, Ms: ahora, Libres: 1}, "otra_red"},
		{enlace.CuerpoSondeo{V: 1, Red: l, Puerta: "otra.example", Ms: ahora, Libres: 1}, "otra_puerta"},
		{enlace.CuerpoSondeo{V: 1, Red: l, Ms: ahora, Libres: 1}, "otra_puerta"},
		{enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: ahora - 200000, Libres: 1}, "reloj"},
		{enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: ahora + 200000, Libres: 1}, "reloj"},
		{enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: ahora, Libres: -1}, "libres"},
	} {
		if q := hacer(red.Contestador, c.cu); q != c.q {
			t.Fatal(q, "en vez de", c.q)
		}
	}
	// Un desconocido puede esperar, pero nunca recibe la pregunta de otro.
	q, _ := x.pregunta("secreto")
	go hacer(red.Contestador, enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: time.Now().UnixMilli(), Libres: 0})
	time.Sleep(50 * time.Millisecond)
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	otro := falsos.Clave()
	s, _ := sobre.Cerrar(otro, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: l, Puerta: yo, Ms: time.Now().UnixMilli(), Libres: 5})
	var r enlace.RespuestaSondeo
	if err := x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: s}, &r); err != nil || r.Pregunta != nil {
		t.Fatal("un equipo ajeno ha recibido una pregunta", err)
	}
	// Ni puede mandar trozos por el equipo de verdad.
	s, _ = sobre.Cerrar(otro, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: l, ID: q.ID, Sal: strings.Repeat("a", 32), Trozos: []enlace.TrozoCifrado{{Ct: "AAAA"}}})
	if c := codigo(x.pedir("POST", "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: s}, nil)); c != "equipo_desconocido" {
		t.Fatal(c)
	}
	// Una pregunta para alguien que no está en red.json no se admite.
	q2 := q
	q2.ID, q2.Nodo = strings.Repeat("cd", 32), falsos.Dir(otro)
	if c := codigo(x.pedir("POST", "/v1/preguntas", q2, nil)); c != "equipo_desconocido" {
		t.Fatal(c)
	}
	// Mismo identificador con otro contenido.
	q3, _ := x.pregunta("otra")
	q3.ID = q.ID
	if c := codigo(x.pedir("POST", "/v1/preguntas", q3, nil)); c != "repetida" {
		t.Fatal(c)
	}
}

func TestPreguntaQueNadieAcepta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.PlazoAcepta, l.SinNoticias, l.EsperaSondeo = 500*time.Millisecond, 1500*time.Millisecond, 2*time.Second
		c.Limites = &l
	})
	recoger := func() chan string {
		c := make(chan string, 1)
		go func() {
			var r enlace.RespuestaSondeo
			x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: x.sondeo(1)}, &r)
			if r.Pregunta != nil {
				c <- r.Pregunta.ID
			} else {
				c <- ""
			}
		}()
		time.Sleep(60 * time.Millisecond)
		return c
	}
	a := recoger()
	q, _ := x.pregunta("hola")
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	if <-a != q.ID {
		t.Fatal("no ha llegado")
	}
	// El equipo la recogió y calla (o una puerta tramposa robó el sondeo): se entrega otra vez.
	if b := <-recoger(); b != q.ID {
		t.Fatalf("no se ha vuelto a entregar: %q", b)
	}
	// La acepta y desaparece: quien pregunta recibe un error claro, no una espera eterna.
	sal, _ := cifrado.NuevaSal()
	if err := x.pedir("POST", "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: x.trozos(q.ID, sal, 0)}, nil); err != nil {
		t.Fatal(err)
	}
	ev, err := x.flujo(context.Background(), q.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	ult := ""
	for e := range ev {
		ult = e.tipo + e.datos
	}
	if !strings.Contains(ult, "equipo_caido") {
		t.Fatal(ult)
	}
}

func TestLimitesPorOrigen(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		p := c.Red.Perfil
		p.Nombre = "ensayo-publico"
		l := LimitesNormales(p)
		l.Peticiones, l.Rafaga, l.MaxFlujos, l.FlujosPorRed, l.EsperaExtrana = 1, 30, 10, 3, 10*time.Second
		c.Limites = &l
	})
	n429 := 0
	for range 60 {
		if n, b := x.crudo("GET", "/v1/salud", nil); n == 429 {
			n429++
			if !strings.Contains(b, "Espera") {
				t.Fatal(b)
			}
		}
	}
	if n429 < 25 || n429 > 31 {
		t.Fatal("peticiones frenadas:", n429)
	}
	// A quien se frena mirando la página se le dice con una página, y con sus cabeceras.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5"
	r.Header.Set("Accept", "text/html")
	if x.p.Rutas().ServeHTTP(w, r); w.Code != 429 || !strings.Contains(w.Body.String(), "<p>Espera unos segundos.</p>") || w.Header().Get("Content-Security-Policy") != politica {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
	// El límite es por red de origen, no global.
	p := x.p
	uno := func(o string) int {
		w := &respuestaInterna{cab: http.Header{}}
		r, _ := http.NewRequest("GET", "http://x/v1/salud", nil)
		r.RemoteAddr = o
		p.Rutas().ServeHTTP(w, r)
		return w.estado
	}
	if uno("127.0.0.77:5") != 429 || uno("203.0.113.9:5") != 200 || uno("[2001:db8:1:2::3]:5") != 200 {
		t.Fatal("límite mal repartido")
	}
	for range 40 {
		uno("[2001:db8:1:7::9]:5")
	}
	if uno("[2001:db8:1:ffff::1]:9") != 429 || uno("[2001:db8:2::1]:9") != 200 {
		t.Fatal("en IPv6 el límite es por /48")
	}
	if o := enlace.Origen(&http.Request{RemoteAddr: "1.2.3.4:55"}); o != netip.MustParsePrefix("1.2.3.0/24") {
		t.Fatal(o)
	}
}

// Dos mil equipos esperando a la vez y, entre ellos, el que contesta de verdad.
func TestDosMilEsperas(t *testing.T) {
	const N, MAX = 2000, 1500
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.MaxSinProbar, l.EsperaSondeo = MAX, 20*time.Second
		c.Limites = &l
	})
	var antes, despues runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&antes)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxConnsPerHost, tr.MaxIdleConnsPerHost = 0, 10
	h := &http.Client{Transport: tr}
	ctx, fin := context.WithCancel(context.Background())
	defer fin()
	var llenas, errores atomic.Int64
	var g sync.WaitGroup
	hueco := make(chan struct{}, 64)
	for range N {
		hueco <- struct{}{}
		g.Go(func() {
			s, _ := sobre.Cerrar(falsos.Clave(), tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: red.Red.Contratos.Liquidador, Puerta: x.nombre(), Ms: time.Now().UnixMilli(), Libres: 1})
			time.AfterFunc(100*time.Millisecond, func() { <-hueco })
			_, err := enlace.Pedir(ctx, h, "POST", x.s.URL+"/v1/sondeo", enlace.ConSobre{Sobre: s}, nil, 1<<16)
			switch {
			case codigo(err) == "espera":
				llenas.Add(1)
			case err != nil && ctx.Err() == nil:
				if errores.Add(1) == 1 {
					t.Log("primer error:", err)
				}
			}
		})
	}
	for i := 0; x.p.sondeos.Load() < MAX || llenas.Load() < N-MAX; i++ {
		if i > 300 {
			t.Fatal("esperando:", x.p.sondeos.Load(), "llenas:", llenas.Load(), "errores:", errores.Load())
		}
		time.Sleep(50 * time.Millisecond)
	}
	runtime.GC()
	runtime.ReadMemStats(&despues)
	porUno := float64(despues.HeapInuse+despues.StackInuse-antes.HeapInuse-antes.StackInuse) / MAX / 1024
	t.Logf("%d esperas a la vez, %d rechazadas con educación, %.0f KB por espera (cliente y servidor juntos)", x.p.sondeos.Load(), llenas.Load(), porUno)
	// El equipo identificado siempre tiene sitio y la pregunta le llega enseguida.
	r := make(chan enlace.RespuestaSondeo, 1)
	go func() {
		var v enlace.RespuestaSondeo
		if err := x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: x.sondeo(1)}, &v); err != nil {
			t.Error(err)
		}
		r <- v
	}()
	time.Sleep(100 * time.Millisecond)
	q, _ := x.pregunta("hola")
	ini := time.Now()
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	if v := <-r; v.Pregunta == nil || v.Pregunta.ID != q.ID {
		t.Fatal("no le ha llegado")
	}
	t.Logf("la pregunta ha llegado en %s con la puerta llena", time.Since(ini).Round(time.Millisecond))
	if time.Since(ini) > time.Second {
		t.Fatal("demasiado lento")
	}
	fin()
	g.Wait()
	for i := 0; x.p.sondeos.Load() > 0; i++ {
		if i > 200 {
			t.Fatal("quedan sitios ocupados:", x.p.sondeos.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e := errores.Load(); e > 0 {
		t.Fatal("errores:", e)
	}
}

// Quien abre la conexión y no manda la cabecera, o manda el cuerpo gota a gota, no se queda para siempre.
func TestVisitasLentas(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.LecturaCuerpo, l.EscrituraLenta = time.Second, time.Second
		c.Limites = &l
	})
	dir := x.s.Listener.Addr().String()
	c, err := net.Dial("tcp", dir)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "GET /v1/salud HTTP/1.1\r\nHost: x\r\nX-Lento: ")
	c.SetReadDeadline(time.Now().Add(8 * time.Second))
	ini := time.Now()
	io.ReadAll(c)
	if d := time.Since(ini); d > 7*time.Second {
		t.Fatal("cabecera lenta aceptada durante", d)
	}
	// Tampoco si la ruta no existe o no espera ningún cuerpo.
	for _, r := range []string{"POST /v1/objetos", "POST /v1/nada", "GET /v1/salud", "POST /", "PUT /v1/objetos"} {
		c, _ = net.Dial("tcp", dir)
		io.WriteString(c, r+" HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\n{")
		c.SetReadDeadline(time.Now().Add(8 * time.Second))
		ini = time.Now()
		b, err := io.ReadAll(c)
		if d := time.Since(ini); d > 4*time.Second || err != nil || !bytes.HasPrefix(b, []byte("HTTP/1.1 ")) {
			t.Fatalf("%s con cuerpo lento: %s %v %.60s", r, d, err, b)
		}
		c.Close()
	}
	// Quien no lee su respuesta pierde la conexión, y su lentitud no ocupa memoria.
	q, _ := x.pregunta("hola")
	sal, _ := cifrado.NuevaSal()
	relleno := strings.Repeat("A", 60000)
	c, _ = net.Dial("tcp", dir)
	c.(*net.TCPConn).SetReadBuffer(4096)
	var ts []enlace.TrozoCifrado
	for range 3 {
		ts = append(ts, enlace.TrozoCifrado{Ct: relleno})
	}
	for i := range 5 {
		if err := x.pedir("POST", "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: x.trozos(q.ID, sal, i*3, ts...)}, nil); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Fprintf(c, "GET /v1/preguntas/%s/flujo?desde=0 HTTP/1.1\r\nHost: x\r\n\r\n", q.ID)
	for i := 0; x.p.flujos.Load() == 0; i++ {
		if i > 100 {
			t.Fatal("no se abre")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Mientras tanto, otro lector recibe todo sin esperar al lento.
	ctx, fin := context.WithTimeout(context.Background(), 3*time.Second)
	defer fin()
	ev, err := x.flujo(ctx, q.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for e := range ev {
		if e.tipo == "trozo" {
			if n++; n == 15 {
				break
			}
		}
	}
	if n != 15 {
		t.Fatal("el lector normal ha recibido", n, "de 15 trozos")
	}
	c.Close()
}

func TestApagadoConOrden(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), nil)
	hecho := make(chan error, 1)
	go func() {
		hecho <- x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: x.sondeo(1)}, nil)
	}()
	for x.p.sondeos.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	ini := time.Now()
	x.p.Cerrar()
	x.p.Cerrar()
	if err := <-hecho; err != nil || time.Since(ini) > time.Second {
		t.Fatal(err, time.Since(ini))
	}
}

func TestDiagnosticoFirmado(t *testing.T) {
	admin := falsos.Clave()
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		c.Administradores = []string{falsos.Dir(admin)}
		c.Diario = func() []string { return []string{"una línea"} }
	})
	hacer := func(k *ecdsa.PrivateKey, dir string, cuando time.Time) (int, string) {
		b, err := FirmarDiag(func(t string, v any) (tipos.Sobre, error) { return sobre.Cerrar(k, t, v) }, red.Red.Contratos.Liquidador, dir, cuando)
		if err != nil {
			t.Fatal(err)
		}
		return x.crudo("POST", "/v1/diag", b)
	}
	ahora := time.Now()
	if n, b := hacer(admin, x.p.Dir(), ahora); n != 200 || !strings.Contains(b, "una línea") {
		t.Fatal(n, b)
	}
	if n, _ := hacer(admin, x.p.Dir(), ahora); n != 409 {
		t.Fatal("repetida:", n)
	}
	if n, _ := hacer(falsos.Clave(), x.p.Dir(), ahora); n != 403 {
		t.Fatal(n)
	}
	if n, _ := hacer(admin, falsos.Dir(falsos.Clave()), ahora); n != 409 {
		t.Fatal("la petición para otra puerta no vale aquí:", n)
	}
	if n, _ := hacer(admin, x.p.Dir(), ahora.Add(-time.Hour)); n != 409 {
		t.Fatal(n)
	}
}

func TestNadaPrivadoEnElRegistro(t *testing.T) {
	var d bytes.Buffer
	r := slog.New(slog.NewTextHandler(&d, nil))
	s := Servidor(http.NotFoundHandler(), slog.New(slog.NewTextHandler(&d, &slog.HandlerOptions{Level: slog.LevelDebug})))
	s.ErrorLog.Print("http: TLS handshake error from 81.44.12.9:51234: EOF")
	s.ErrorLog.Print("http: panic serving [2a02:9130:1234:5678::9]:443: boom")
	escritorRegistro{r}.Write([]byte("obtaining 1.2.3.4 failed"))
	for _, x := range []string{"81.44", "2a02", "1.2.3.4"} {
		if strings.Contains(d.String(), x) {
			t.Fatal(d.String())
		}
	}
}

// La página Estado no puede decir que un puesto está en línea si no lo está, ni inventar ordenadores.
func TestEstadoSincero(t *testing.T) {
	red := falsos.NuevaRed(1, 2, 2, 20)
	red.Puestos[4].Apagado.Store(true)
	x := montar(t, red, func(c *Config) {
		c.Puestos[7] = http.NotFoundHandler() // un servidor cualquiera que no es un puesto
		c.Red.CuentasEmpresa = []string{falsos.Dir(falsos.Clave())}
	})
	leer := func() (e struct {
		Ordenadores *ordenadores `json:"ordenadores"`
		Puestos     []struct {
			EnLinea bool   `json:"en_linea"`
			Visto   *int64 `json:"visto_ms"`
		} `json:"puestos"`
		Contestadores []struct {
			EnLinea bool `json:"en_linea"`
		} `json:"contestadores"`
		Epocas any `json:"epocas"`
	}) {
		if err := x.pedir("GET", "/v1/estado", nil, &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	time.Sleep(2500 * time.Millisecond)
	e := leer()
	for i, p := range e.Puestos {
		if quiero := i != 4 && i != 7; p.EnLinea != quiero || quiero != (p.Visto != nil) {
			t.Errorf("puesto %d: %+v", i+1, p)
		}
	}
	if len(e.Contestadores) != 1 || e.Contestadores[0].EnLinea || e.Epocas != nil || e.Ordenadores == nil || e.Ordenadores.Otros != 0 {
		t.Fatalf("%+v", e)
	}
	// Un ordenador se da de alta de verdad y aparece en el turno en el que empieza.
	al := x.alta(1, x.p.turno()+1)
	for i := 0; ; i++ {
		var r enlace.RespuestaObjeto
		x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: al}, &r)
		ac := &enlace.Acuses{Red: red.Red.Contratos.Liquidador, T: tipos.TNodo, ID: r.ID, Puestos: Puestos(red.Red)}
		if ac.Suma(r.Acuses) >= 6 {
			if err := x.pedir("POST", "/v1/finales", ac.Final(), nil); err != nil {
				t.Fatal(err)
			}
			break
		}
		if i > 5 {
			t.Fatal("alta imposible", r.Rechazos)
		}
		al = x.alta(1, x.p.turno()+2)
	}
	for i := 0; ; i++ {
		if e := leer(); e.Ordenadores != nil && e.Ordenadores.Otros == 1 && e.Ordenadores.Nuestros == 0 {
			break
		}
		if i > 200 {
			t.Fatalf("no aparece: %+v", leer().Ordenadores)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

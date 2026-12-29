//go:build pruebas

package puerta

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/tipos"
)

// Escenarios de la revisión de seguridad: una sola persona con pocas conexiones contra una puerta con los
// límites del perfil público.

func publico(cambiar func(*Config)) func(*Config) {
	return func(c *Config) {
		p := c.Red.Perfil
		p.Nombre = "ensayo-publico"
		l := LimitesNormales(p)
		c.Limites = &l
		if cambiar != nil {
			cambiar(c)
		}
	}
}

// desde hace una petición como si llegara de esa dirección.
func (x *prueba) desde(dir, ruta string, cuerpo []byte, gz bool) (int, string) {
	r, _ := http.NewRequest("POST", "http://"+x.nombre()+ruta, bytes.NewReader(cuerpo))
	r.RemoteAddr = dir
	if gz {
		r.Header.Set("Content-Encoding", "gzip")
	}
	w := &respuestaInterna{cab: http.Header{}}
	x.p.Rutas().ServeHTTP(w, r)
	return w.estado, w.b.String()
}

// Antes: 60 envíos de 3 KB a medias ocupaban 237 MB durante 20 segundos.
func TestCuerposAMediasNoOcupan(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), publico(func(c *Config) { c.Limites.LecturaCuerpo = 3 * time.Second }))
	var o bytes.Buffer
	w, _ := gzip.NewWriterLevel(&o, 9)
	w.Write(bytes.Repeat([]byte(" "), 3<<20-1000))
	w.Flush()
	var antes, despues runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&antes)
	const N = 60
	var cs []net.Conn
	ini := time.Now()
	for range N {
		c, err := net.Dial("tcp", x.s.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "POST /v1/objetos HTTP/1.1\r\nHost: x\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n", o.Len()+100)
		c.Write(o.Bytes())
		cs = append(cs, c)
	}
	for i := 0; x.p.entrada.Ocupado() < N*3000; i++ {
		if i > 400 {
			t.Fatal("no llegan", x.p.entrada.Ocupado())
		}
		time.Sleep(5 * time.Millisecond)
	}
	runtime.GC()
	runtime.ReadMemStats(&despues)
	mb := float64(int64(despues.HeapAlloc)-int64(antes.HeapAlloc)) / 1e6
	t.Logf("%d envíos a medias ocupan %.1f MB", N, mb)
	if mb > 15 {
		t.Error("demasiada memoria")
	}
	b, _ := io.ReadAll(cs[0])
	if d := time.Since(ini); d > 6*time.Second || !bytes.HasPrefix(b, []byte("HTTP/1.1 400")) {
		t.Errorf("cortado a los %s: %.60q", d, b)
	}
}

// Antes: 3 KB que se abren a 3 MB daban 231 ms de trabajo tantas veces como se quisiera.
func TestLoQueSeAbreTieneUnRitmo(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), publico(nil))
	b, _ := json.Marshal(enlace.ConSobre{Sobre: tipos.Sobre{T: tipos.TRecibo, C: strings.Repeat("A", 2900<<10), F: "0x"}})
	gz := enlace.Comprimir(b)
	cuenta := map[int]int{}
	for range 25 {
		n, s := x.desde("203.0.113.7:4000", "/v1/objetos", gz, true)
		cuenta[n]++
		if n == 429 && !strings.Contains(s, "demasiados datos") {
			t.Fatal(s)
		}
	}
	if pasan := cuenta[401]; pasan < 10 || pasan > 13 || pasan+cuenta[429] != 25 { // la firma es falsa, pero se ha mirado
		t.Fatalf("con %d bytes por envío, admitidos: %v", len(gz), cuenta)
	}
	if n, _ := x.desde("198.51.100.7:4000", "/v1/objetos", gz, true); n != 401 {
		t.Fatal("otra red no tiene la culpa:", n)
	}
	if n := x.p.entrada.Ocupado(); n != 0 {
		t.Fatal("sin soltar:", n)
	}
}

// Con HTTP/2 muchas peticiones comparten conexión: la que se queda callada se corta sola, sin tocar a las demás.
func TestCuerpoLentoPorHTTP2(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), publico(func(c *Config) { c.Limites.LecturaCuerpo = time.Second }))
	s := httptest.NewUnstartedServer(nil)
	s.Config = Servidor(x.p.Rutas(), nil)
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	lee, escribe := io.Pipe()
	defer escribe.Close()
	go escribe.Write([]byte(`{"sobre":`))
	lenta := make(chan string, 1)
	ini := time.Now()
	go func() {
		r, err := s.Client().Post(s.URL+"/v1/objetos", "application/json", lee)
		if err != nil {
			lenta <- err.Error()
			return
		}
		r.Body.Close()
		lenta <- r.Proto + " " + r.Status
	}()
	for n := 0; ; n++ {
		select {
		case z := <-lenta:
			if d := time.Since(ini); z != "HTTP/2.0 400 Bad Request" || d > 4*time.Second || n < 3 {
				t.Fatal(z, d, n)
			}
			if n := x.p.entrada.Ocupado(); n != 0 {
				t.Fatal("sin soltar:", n)
			}
			return
		default:
			r, err := s.Client().Get(s.URL + "/v1/salud")
			if err != nil || r.StatusCode != 200 || r.ProtoMajor != 2 {
				t.Fatal(err)
			}
			r.Body.Close()
			time.Sleep(100 * time.Millisecond)
		}
	}
}

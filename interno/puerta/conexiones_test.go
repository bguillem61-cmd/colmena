//go:build pruebas

package puerta

import (
	"bytes"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

func TestConexionesPorDireccion(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		x := nuevasConexiones(4, 6)
		var diario bytes.Buffer
		soltar := make(chan struct{})
		s := httptest.NewUnstartedServer(nil)
		s.Config = Servidor(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/larga" {
				w.WriteHeader(200)
				http.NewResponseController(w).Flush()
				<-soltar
			}
		}), slog.New(slog.NewTextHandler(&diario, &slog.HandlerOptions{Level: slog.LevelDebug})))
		var mu sync.Mutex
		de := map[string]netip.Prefix{} // cada conexión hace como que viene de la última dirección elegida
		ahora := netip.MustParsePrefix("203.0.113.7/32")
		s.Config.ConnState = func(c net.Conn, st http.ConnState) {
			mu.Lock()
			k := c.RemoteAddr().String()
			if st == http.StateNew {
				de[k] = ahora
			}
			d := de[k]
			mu.Unlock()
			x.apunta(d, c, st)
		}
		s.EnableHTTP2 = h2
		s.StartTLS()
		cliente := func() *http.Client { // cada uno, una conexión nueva
			tr := s.Client().Transport.(*http.Transport).Clone()
			t.Cleanup(tr.CloseIdleConnections)
			return &http.Client{Transport: tr, Timeout: 5 * time.Second}
		}
		pedir := func(c *http.Client, ruta string) error {
			r, err := c.Get(s.URL + ruta)
			if err == nil && ruta != "/larga" {
				io.Copy(io.Discard, r.Body)
				r.Body.Close()
			}
			return err
		}
		n := func() int { x.mu.Lock(); defer x.mu.Unlock(); return x.n }
		// Diez visitas que dejan la conexión abierta: nadie se queda fuera, se cierran las paradas más viejas.
		var cs []*http.Client
		for i := range 10 {
			c := cliente()
			if err := pedir(c, "/"); err != nil {
				t.Fatalf("h2=%t visita %d: %v", h2, i, err)
			}
			cs = append(cs, c)
			time.Sleep(20 * time.Millisecond) // que el servidor la dé por parada
		}
		if n() > 4 {
			t.Fatalf("h2=%t: %d abiertas", h2, n())
		}
		// Con todas trabajando no cabe otra de la misma dirección; de otra, sí.
		for i := range 4 {
			if err := pedir(cs[9-i], "/larga"); err != nil {
				t.Fatalf("h2=%t larga %d: %v", h2, i, err)
			}
		}
		if err := pedir(cliente(), "/"); err == nil {
			t.Fatalf("h2=%t: ha entrado una quinta", h2)
		}
		mu.Lock()
		ahora = netip.MustParsePrefix("198.51.100.7/32")
		mu.Unlock()
		for i := range 4 { // el servidor solo admite seis: la que más tiene cede sus paradas, si le quedan
			if err := pedir(cliente(), "/"); err != nil {
				t.Fatalf("h2=%t otra dirección, %d: %v", h2, i, err)
			}
			time.Sleep(20 * time.Millisecond)
		}
		if n() > 6 {
			t.Fatalf("h2=%t: %d abiertas en total", h2, n())
		}
		close(soltar)
		s.CloseClientConnections()
		s.Close()
		if n() != 0 || len(x.de) != 0 {
			t.Fatalf("h2=%t: quedan apuntadas %d de %d direcciones", h2, n(), len(x.de))
		}
		if strings.Contains(diario.String(), "127.0.0.1") {
			t.Fatal("hay direcciones en el registro: " + diario.String())
		}
	}
	if s := Servidor(nil, nil); s.ConnState == nil {
		t.Fatal("el servidor de verdad no lleva la cuenta")
	}
}

// Peticiones por HTTP/2 que no dejan contestar: la ventana es de cero bytes. Las que pasan del tope de una red se cortan, y las demás redes siguen entrando.
func TestPeticionesQueNoSeDejanContestar(t *testing.T) {
	const tope, conexiones, flujos = 60, 3, 100
	x := nuevasEnVuelo(tope, 1000)
	red, otra := netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("198.51.100.0/24")
	x.origen = func(r *http.Request) netip.Prefix {
		if r.Header.Get("X-Otra") != "" {
			return otra
		}
		return red
	}
	s := httptest.NewUnstartedServer(nil)
	s.Config = Servidor(nil, nil)
	s.Config.Handler = x.poner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	defer s.CloseClientConnections()
	antes := runtime.NumGoroutine()
	for range conexiones {
		c, err := tls.Dial("tcp", s.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2"}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		io.WriteString(c, http2.ClientPreface)
		f := http2.NewFramer(c, c)
		f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 0})
		go func() {
			for {
				if _, err := f.ReadFrame(); err != nil {
					return
				}
			}
		}()
		var b bytes.Buffer
		e := hpack.NewEncoder(&b)
		for i := range flujos {
			b.Reset()
			for _, k := range [][2]string{{":method", "GET"}, {":scheme", "https"}, {":authority", "x"}, {":path", "/"}} {
				e.WriteField(hpack.HeaderField{Name: k[0], Value: k[1]})
			}
			f.WriteHeaders(http2.HeadersFrameParam{StreamID: uint32(2*i + 1), BlockFragment: b.Bytes(), EndStream: true, EndHeaders: true})
		}
	}
	quedan := func() int { x.mu.Lock(); defer x.mu.Unlock(); return x.n }
	for i := 0; i < 100 && quedan() < tope; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if n, g := quedan(), runtime.NumGoroutine()-antes; n != tope || g > tope+10*conexiones+10 {
		t.Errorf("de %d peticiones sin ventana se quedan %d, con %d gorrutinas; el tope es %d", conexiones*flujos, n, g, tope)
	}
	r, _ := http.NewRequest("GET", s.URL, nil)
	r.Header.Set("X-Otra", "1")
	if y, err := s.Client().Do(r); err != nil || y.StatusCode != http.StatusOK {
		t.Error("a otra red no se le contesta: ", err)
	}
	if n := quedan(); n != tope {
		t.Error("no se suelta el sitio al acabar: ", n)
	}
}

// Quien abre y cuelga conexiones sin parar no gasta el procesador en saludos: pasado el tope se le cuelga antes. A los demás no les quita nada.
func TestQuienLlamaSinParar(t *testing.T) {
	x := nuevasConexiones(conexionesPorDireccion, conexionesTotal)
	ahora := time.Now()
	x.ahora = func() time.Time { return ahora }
	una, otra := netip.MustParsePrefix("203.0.113.7/32"), netip.MustParsePrefix("198.51.100.7/32")
	llama := func(d netip.Prefix, veces int) (entran int) {
		for range veces {
			c, lejos := net.Pipe()
			x.apunta(d, c, http.StateNew)
			if l := x.de[d]; l != nil && len(l.desde) > 0 {
				entran++
			}
			x.apunta(d, c, http.StateClosed)
			lejos.Close()
		}
		return entran
	}
	if n := llama(una, 3000); n != llamadasSeguidas {
		t.Errorf("de 3.000 seguidas entran %d", n)
	}
	if n := llama(otra, 100); n != 100 {
		t.Errorf("a otra dirección le entran %d de 100", n)
	}
	if ahora = ahora.Add(time.Second); llama(una, 100) != llamadasPorSeg {
		t.Error("un segundo después no le entran las que le tocan")
	}
	if x.n != 0 {
		t.Error("quedan apuntadas ", x.n)
	}
}

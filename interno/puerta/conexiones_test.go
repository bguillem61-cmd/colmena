//go:build pruebas

package puerta

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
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

package enlace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// Un servidor cuenta como uno, tenga los nombres y los puertos que tenga.
func TestServidor(t *testing.T) {
	nada := netip.Addr{}
	for _, x := range []struct {
		u  string
		a  netip.Addr
		es string
	}{
		{"https://malo.example", nada, "malo.example"},
		{"https://a.b.malo.example:8443", nada, "malo.example"},
		{"https://P7.MALO.example", nada, "malo.example"},
		{"https://p7.malo.example", netip.MustParseAddr("8.8.4.7"), "8.8.4.0/24"},
		{"https://otro.example", netip.MustParseAddr("::ffff:8.8.4.200"), "8.8.4.0/24"},
		{"https://8.8.4.9:444", nada, "8.8.4.0/24"},
		{"https://1-2-3-4.sslip.io", nada, "1.2.3.0/24"},
		{"https://yo.que.se.1.2.3.99.nip.io", nada, "1.2.3.0/24"},
		{"https://loquesea-1-2-3-9.sslip.io", nada, "1.2.3.0/24"},
		{"https://sin-numeros.sslip.io", nada, "sslip.io"},
		{"https://[2606:4700:4700::1111]", nada, "2606:4700:4700::/48"},
		{"http://127.0.0.1:8101", nada, "127.0.0.1:8101"},
		{"http://localhost:8102", netip.MustParseAddr("127.0.0.1"), "localhost:8102"},
	} {
		if s := Servidor(x.u, x.a); s != x.es {
			t.Errorf("%s (%v): %q y era %q", x.u, x.a, s, x.es)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer s.Close()
	for range 2 { // la segunda, con la conexión que ya estaba abierta
		ctx, dir := VerDireccion(context.Background(), s.URL)
		if _, err := Pedir(ctx, NuevoHTTP(true), "GET", s.URL, nil, nil, 1<<10); err != nil || !dir().IsLoopback() {
			t.Fatal(err, dir())
		}
	}
}

func TestLimpiarPuerta(t *testing.T) {
	for s, es := range map[string]string{
		" https://Puerta.Ejemplo.org/ ": "https://puerta.ejemplo.org", "https://puerta.ejemplo.org:443": "https://puerta.ejemplo.org",
		"https://puerta.ejemplo.org.": "https://puerta.ejemplo.org", "https://puerta.ejemplo.org:8443": "https://puerta.ejemplo.org:8443",
		"https://puerta.ejemplo.org/1": "", "https://puerta.ejemplo.org//x/": "", "https://puerta.ejemplo.org?x": "", "http://puerta.ejemplo.org": "",
		"https://yo@puerta.ejemplo.org": "", "https://127.0.0.1": "", "file:///etc/passwd": "", "https:puerta.ejemplo.org": "", "": "",
	} {
		if r, err := LimpiarPuerta(s, false); r != es || (err == nil) != (es != "") {
			t.Errorf("%q: %q %v", s, r, err)
		}
	}
	if r, err := LimpiarPuerta("http://127.0.0.1:8101/", true); r != "http://127.0.0.1:8101" || err != nil {
		t.Error(r, err)
	}
	if _, err := LimpiarPuerta("http://127.0.0.1:8101/7", true); err == nil {
		t.Error("tampoco en la red de pruebas valen carpetas")
	}
}

//go:build pruebas

package puerta

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Una puerta tramposa recibe el sondeo firmado del equipo y lo repite en otra. Antes se quedaba con las
// preguntas de las puertas honradas.
func TestSondeoParaOtraPuerta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		l := LimitesNormales(c.Red.Perfil)
		l.EsperaSondeo = 200 * time.Millisecond
		c.Limites = &l
	})
	ms := x.red.Reloj.Ahora().UnixMilli()
	firmar := func(para string) []byte {
		ms++
		s, _ := sobre.Cerrar(red.Contestador, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: red.Red.Contratos.Liquidador, Puerta: para, Ms: ms, Libres: 1})
		b, _ := json.Marshal(enlace.ConSobre{Sobre: s})
		return b
	}
	s := httptest.NewUnstartedServer(x.p.Rutas())
	s.StartTLS()
	defer s.Close()
	_, puerto, _ := net.SplitHostPort(s.Listener.Addr().String())
	// enviar conecta con un nombre (el que pide el certificado) y pone la cabecera Host que quiera.
	enviar := func(sni, host string, b []byte) (int, string) {
		tr := &http.Transport{TLSClientConfig: &tls.Config{ServerName: sni, InsecureSkipVerify: true}}
		defer tr.CloseIdleConnections()
		r, _ := http.NewRequest("POST", s.URL+"/v1/sondeo", bytes.NewReader(b))
		r.Host = host
		resp, err := tr.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var f enlace.Fallo
		json.NewDecoder(resp.Body).Decode(&f)
		return resp.StatusCode, f.Codigo
	}
	for _, c := range []struct {
		nombre, sni, host, para string
		quiero                  int
	}{
		{"la suya", "honrada.example", "honrada.example", "honrada.example", 204},
		{"la suya, con puerto y mayúsculas", "honrada.example", "honrada.example", "Honrada.example:" + puerto, 204},
		{"repetido por otra", "honrada.example", "honrada.example", "tramposa.example", 409},
		{"repetido con la cabecera cambiada", "honrada.example", "tramposa.example", "tramposa.example", 409},
		{"sin decir para quién", "honrada.example", "honrada.example", "", 409},
		{"por su dirección numérica", "127.0.0.1", "127.0.0.1", "127.0.0.1:" + puerto, 204},
		{"la dirección de otra", "127.0.0.1", "203.0.113.9", "203.0.113.9", 409},
		{"un nombre, pero se llega por la dirección", "127.0.0.1", "tramposa.example", "tramposa.example", 409},
	} {
		n, cod := enviar(c.sni, c.host, firmar(c.para))
		if n != c.quiero || n == 409 && cod != "otra_puerta" {
			t.Errorf("%s: %d %s", c.nombre, n, cod)
		}
	}
}

// La puerta firma en su saludo el nombre por el que se ha llegado a ella. Otra que lo repita se delata.
func TestSaludoConSuNombre(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	s := httptest.NewUnstartedServer(x.p.Rutas())
	s.StartTLS()
	defer s.Close()
	_, puerto, _ := net.SplitHostPort(s.Listener.Addr().String())
	// saluda a base; la conexión acaba en la puerta de verdad pidiendo el nombre sni, como haría quien repite.
	saluda := func(base, sni string) enlace.Saludo {
		tr := &http.Transport{TLSClientConfig: &tls.Config{ServerName: sni, InsecureSkipVerify: true},
			DialContext: func(ctx context.Context, red, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, red, s.Listener.Addr().String())
			}}
		defer tr.CloseIdleConnections()
		z, err := enlace.Hola(context.Background(), &http.Client{Transport: tr}, base, red.Red.Contratos.Liquidador, time.Now)
		if err != nil {
			t.Fatal(base, err)
		}
		return z
	}
	for _, c := range []struct {
		base, sni string
		suyo      bool
	}{
		{"https://honrada.example", "honrada.example", true}, {"https://Honrada.example:" + puerto, "honrada.example", true},
		{"https://127.0.0.1:" + puerto, "127.0.0.1", true}, {"https://127.0.0.1", "127.0.0.1", true},
		{"https://tramposa.example", "honrada.example", false}, {"https://tramposa.example", "127.0.0.1", false},
		{"https://203.0.113.9", "127.0.0.1", false}, {"https://203.0.113.9", "honrada.example", false},
	} {
		if z := saluda(c.base, c.sni); z.SuNombre != c.suyo || z.Dir != x.p.Dir() {
			t.Errorf("%s por %s: %+v", c.base, c.sni, z)
		}
	}
	if z, err := enlace.Hola(context.Background(), x.c, x.s.URL, red.Red.Contratos.Liquidador, time.Now); err != nil || !z.SuNombre {
		t.Errorf("sin cifrar, en la red de pruebas: %+v %v", z, err)
	}
	// Un programa de antes no lo pide, y rechazaría un saludo con datos que no conoce.
	var c enlace.ConSobre
	var viejo struct {
		V                  int
		Red, Reto, Version string
		Ms                 int64
	}
	if err := x.pedir("GET", "/v1/hola?reto=0123456789abcdef", nil, &c); err != nil {
		t.Fatal(err)
	}
	if _, err := sobre.AbrirEn(c.Sobre, tipos.THola, &viejo); err != nil || viejo.Reto != "0123456789abcdef" {
		t.Error("un programa de antes no entiende el saludo:", err)
	}
}

// Detrás de un reparto de direcciones un servidor no sabe cuál es la suya: no se queda con lo que va para otra.
func TestSinSaberSuDireccion(t *testing.T) {
	for local, quiero := range map[string]bool{"10.0.0.5:443": false, "[fd00::5]:443": false, "203.0.113.9:443": true, "[::ffff:203.0.113.9]:443": true, "198.51.100.7:443": false} {
		ap := netip.MustParseAddrPort(local)
		r := &http.Request{Host: "203.0.113.9", TLS: &tls.ConnectionState{}}
		r = r.WithContext(context.WithValue(context.Background(), http.LocalAddrContextKey, net.Addr(net.TCPAddrFromAddrPort(ap))))
		if es := enlace.MismoNombre("203.0.113.9", miNombre(r)); es != quiero {
			t.Errorf("%s: %t", local, es)
		}
	}
	if enlace.MismoNombre("", miNombre(&http.Request{TLS: &tls.ConnectionState{}})) {
		t.Error("sin saber nada no puede decir que sí")
	}
}

package enlace

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDireccionesInternas(t *testing.T) {
	malas := []string{"127.0.0.1", "127.8.9.1", "0.0.0.0", "10.0.0.1", "172.16.5.4", "172.31.255.255", "192.168.1.1", "169.254.169.254", "100.100.100.200",
		"100.64.0.1", "192.0.0.192", "198.18.0.1", "224.0.0.1", "255.255.255.255", "240.0.0.1", "::1", "::", "fe80::1", "fc00::1", "fd00:ec2::254", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:169.254.169.254", "::7f00:1", "64:ff9b::a9fe:a9fe", "64:ff9b::7f00:1", "2002:7f00:1::", "2002:a9fe:a9fe::1", "2001:db8::1", "2001::1", "fec0::1", "64:ff9b:1::1"}
	for _, s := range malas {
		if !EsInterna(netip.MustParseAddr(s)) {
			t.Errorf("%s debería ser interna", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111", "100.63.255.255", "100.128.0.1", "172.32.0.1", "64:ff9b::101:101", "2002:101:101::1"} {
		if EsInterna(netip.MustParseAddr(s)) {
			t.Errorf("%s es de internet", s)
		}
	}
	if !EsInterna(netip.Addr{}) {
		t.Error("una dirección vacía no se visita")
	}
}

func TestURLsQueNoSeVisitan(t *testing.T) {
	for _, s := range []string{
		"http://ejemplo.org/", "https://127.0.0.1/", "https://[::1]/", "https://localhost/", "https://LOCALHOST./", "https://metadata.google.internal/",
		"https://169.254.169.254/latest/meta-data/", "https://usuario:clave@ejemplo.org/", "https://2130706433/", "https://0x7f000001/", "https://127.1/", "https://0177.0.0.1/",
		"https://interno/", "https://puesto.local/", "https://[::ffff:7f00:1]/", "https://[fe80::1%25eth0]/", "ftp://ejemplo.org/", "file:///etc/passwd", "https:///x", "https://10.0.0.1:8443/a1",
	} {
		u, err := url.Parse(s)
		if err != nil {
			continue // ni siquiera es una dirección
		}
		if ComprobarURL(u) == nil {
			t.Errorf("se ha admitido %s", s)
		}
	}
	for _, s := range []string{"https://ejemplo.org/", "https://1-2-3-4.sslip.io/a1", "https://1.1.1.1/", "https://[2606:4700:4700::1111]:443/"} {
		u, _ := url.Parse(s)
		if err := ComprobarURL(u); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// Un nombre de internet que apunta a una dirección interna, y una redirección hacia dentro.
func TestNoSaleHaciaDentro(t *testing.T) {
	var visitas atomic.Int64
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visitas.Add(1) }))
	defer s.Close()
	c := NuevoHTTP(false)
	v := c.Transport.(*vigilado)
	v.base.Proxy = nil // sin intermediario: conecta este mismo proceso
	v.base.TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	_, puerto, _ := net.SplitHostPort(s.Listener.Addr().String())
	// localtest.me y similares resuelven a 127.0.0.1; aquí se simula con un resolvedor propio.
	viejo := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dnsFalso(netip.MustParseAddr("127.0.0.1")), nil
	}}
	defer func() { net.DefaultResolver = viejo }()
	ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	r, _ := http.NewRequestWithContext(ctx, "GET", "https://trampa.example.com:"+puerto+"/", nil)
	if _, err := c.Do(r); !errors.Is(err, ErrInterna) {
		t.Fatalf("debía negarse por la dirección final: %v", err)
	}
	// Redirección: la segunda petición también se comprueba.
	r, _ = http.NewRequestWithContext(ctx, "GET", "https://ejemplo.org/", nil)
	saltos := &http.Client{CheckRedirect: c.CheckRedirect, Transport: rt(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "ejemplo.org" {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://169.254.169.254/latest/"}}, Body: http.NoBody, Request: r}, nil
		}
		return c.Transport.RoundTrip(r)
	})}
	if _, err := saltos.Do(r); !errors.Is(err, ErrInterna) {
		t.Fatalf("debía negarse a seguir la redirección: %v", err)
	}
	if visitas.Load() != 0 {
		t.Fatal("ha llegado a conectar")
	}
	// En pruebas locales sí se puede.
	l := NuevoHTTP(true)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visitas.Add(1) }))
	defer h.Close()
	if resp, err := l.Get(h.URL); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
}

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// dnsFalso contesta a cualquier pregunta con la misma dirección.
func dnsFalso(a netip.Addr) net.Conn {
	x, y := net.Pipe()
	go func() {
		defer y.Close()
		b := make([]byte, 1500)
		for {
			n, err := y.Read(b)
			if err != nil {
				return
			}
			q, tcp := b[:n], false
			if n > 2 && int(q[0])<<8|int(q[1]) == n-2 {
				q, tcp = q[2:], true
			}
			r := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:]...)
			i := 12
			for q[i] != 0 {
				i += int(q[i]) + 1
			}
			tipo := int(q[i+1])<<8 | int(q[i+2])
			r = r[:i+5]
			if tipo == 1 {
				ip := a.As4()
				r[7] = 1
				r = append(r, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, ip[0], ip[1], ip[2], ip[3])
			}
			if tcp {
				r = append([]byte{byte(len(r) >> 8), byte(len(r))}, r...)
			}
			if _, err := y.Write(r); err != nil {
				return
			}
		}
	}()
	return x
}

func TestBombaComprimida(t *testing.T) {
	var o bytes.Buffer
	w := gzip.NewWriter(&o)
	w.Write(make([]byte, 50<<20))
	w.Close()
	if _, err := Descomprimir(bytes.NewReader(o.Bytes()), 1<<20); !errors.Is(err, ErrGrande) {
		t.Fatal(err)
	}
	if b, err := Descomprimir(bytes.NewReader(Comprimir([]byte("hola"))), 4); err != nil || string(b) != "hola" {
		t.Fatal(err)
	}
	if _, err := Descomprimir(strings.NewReader("no es gzip"), 100); err == nil {
		t.Fatal("basura admitida")
	}
}

func TestOrden(t *testing.T) {
	p := []string{"https://a", "https://b/", "https://c"}
	vistos := map[string]int{}
	for i := range 300 {
		id := strings.Repeat("0", 60) + string([]byte{'a' + byte(i%26), 'a' + byte(i/26%26), '0' + byte(i%10), 'x'})
		x, y := Orden(id, p), Orden(id, []string{"https://c/", "https://a/", "https://b"})
		for k := range x {
			if strings.TrimRight(x[k], "/") != strings.TrimRight(y[k], "/") {
				t.Fatal("dos programas deben calcular el mismo orden")
			}
		}
		vistos[x[0]]++
	}
	for _, u := range p {
		if vistos[u] < 60 {
			t.Fatal("reparto desigual", vistos)
		}
	}
	if p[0] != "https://a" {
		t.Fatal("no se debe tocar la lista original")
	}
}

// Las puertas que ya contestaron se recuerdan, y quien llegue después con cientos no las echa mientras contesten.
func TestPuertasVistas(t *testing.T) {
	d := t.TempDir()
	apunta := func(ahora int64, us ...string) {
		t.Helper()
		if err := ApuntarVistas(d, ahora, us...); err != nil {
			t.Fatal(err)
		}
	}
	if l := PuertasVistas(d, false); len(l) != 0 {
		t.Fatal(l)
	}
	const dia = 86400
	apunta(1*dia, "https://vieja.ejemplo.org", "https://muda.ejemplo.org")
	apunta(2*dia, "https://otra.ejemplo.org", "http://127.0.0.1:8101")
	if l := PuertasVistas(d, false); len(l) != 3 || l[0] != "https://otra.ejemplo.org" {
		t.Fatal("primero la última que contestó, y ninguna de dentro:", l)
	}
	if l := PuertasVistas(d, true); len(l) != 4 {
		t.Fatal(l)
	}
	var cientos []string
	for i := range 300 {
		cientos = append(cientos, fmt.Sprintf("https://n%d.gracioso.ejemplo.org", i))
	}
	for i := range int64(100) {
		apunta((3+i)*dia, append([]string{"https://vieja.ejemplo.org"}, cientos...)...)
	}
	l := PuertasVistas(d, false)
	if len(l) != maxVistas || !slices.Contains(l, "https://vieja.ejemplo.org") || slices.Contains(l, "https://muda.ejemplo.org") {
		t.Fatal("se queda con las de siempre y olvida la que lleva 90 días callada:", len(l), l[:3])
	}
	if err := os.WriteFile(filepath.Join(d, "puertas-vistas.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if apunta(200*dia, "https://nueva.ejemplo.org"); len(PuertasVistas(d, false)) != 1 {
		t.Fatal("un fichero estropeado no puede impedir seguir")
	}
}

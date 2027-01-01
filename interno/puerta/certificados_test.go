//go:build pruebas

package puerta

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"colmena/interno/certificado"
	"colmena/interno/puerta/falsos"

	"github.com/caddyserver/certmagic"
)

// guardarCertificado deja un certificado de prueba donde lo dejaría Let's Encrypt, para no pedirlo.
func guardarCertificado(t *testing.T, dir, nombre string, dura time.Duration) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: nombre}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(dura),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	if ip := net.ParseIP(nombre); ip != nil {
		p.IPAddresses = []net.IP{ip}
	} else {
		p.DNSNames = []string{nombre}
	}
	der, err := x509.CreateCertificate(rand.Reader, p, p, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	s := &certmagic.FileStorage{Path: dir}
	clave := "acme-v02.api.letsencrypt.org-directory"
	ctx := context.Background()
	for ruta, b := range map[string][]byte{
		certmagic.StorageKeys.SiteCert(clave, nombre):       pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		certmagic.StorageKeys.SitePrivateKey(clave, nombre): pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}),
		certmagic.StorageKeys.SiteMeta(clave, nombre):       []byte(`{"sans":["` + nombre + `"],"issuer_data":{"url":"https://example.org/x"}}`),
	} {
		if err := s.Store(ctx, ruta, b); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDosCertificadosIndependientes(t *testing.T) {
	const nombre, ip = "1-2-3-4.sslip.io", "1.2.3.4"
	dir := t.TempDir()
	guardarCertificado(t, dir, nombre, 80*24*time.Hour)
	guardarCertificado(t, dir, ip, 6*24*time.Hour)
	ctx, fin := context.WithCancel(context.Background())
	defer fin()
	l, err := EscucharTLS(ctx, ConfigTLS{Dir: dir, Nombres: []string{nombre}, IP: ip, HTTPS: "127.0.0.1:0", HTTP: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	s := Servidor(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.Proto)) }), nil)
	go s.Serve(l)
	defer s.Close()
	mirar := func(sni string) *x509.Certificate {
		t.Helper()
		var c *tls.Conn
		for i := 0; ; i++ { // se cargan del disco por detrás
			if c, err = tls.Dial("tcp", l.Addr().String(), &tls.Config{ServerName: sni, InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}}); err == nil {
				break
			}
			if i > 50 {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		defer c.Close()
		if p := c.ConnectionState().NegotiatedProtocol; p != "h2" {
			t.Fatal("protocolo", p)
		}
		return c.ConnectionState().PeerCertificates[0]
	}
	if c := mirar(nombre); len(c.DNSNames) != 1 || c.DNSNames[0] != nombre {
		t.Fatal(c.DNSNames)
	}
	// Sin nombre (navegar a https://1.2.3.4) llega el de la dirección.
	if c := mirar(""); len(c.IPAddresses) != 1 || c.IPAddresses[0].String() != ip {
		t.Fatal(c.IPAddresses, c.DNSNames)
	}
	for _, c := range []ConfigTLS{{Dir: dir}, {Dir: dir, IP: "192.168.1.4"}, {Dir: dir, IP: "no soy una ip"}} {
		c.HTTP, c.HTTPS = "127.0.0.1:0", "127.0.0.1:0"
		if _, err := EscucharTLS(ctx, c); err == nil {
			t.Fatalf("admitido: %+v", c)
		}
	}
}

func TestDeHTTPaHTTPS(t *testing.T) {
	for _, c := range [][3]string{{"ejemplo.org", "/a?b=1", "https://ejemplo.org/a?b=1"}, {"ejemplo.org:80", "/", "https://ejemplo.org/"}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://x"+c[1], nil)
		r.Host = c[0]
		aHTTPS(w, r)
		if w.Code != 301 || w.Header().Get("Location") != c[2] {
			t.Error(w.Code, w.Header())
		}
	}
	for _, h := range []string{"malo.org/@otro", "", "a b"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = h
		if aHTTPS(w, r); w.Code != 400 {
			t.Error(h, w.Code)
		}
	}
}

// Una puerta nueva sin ficheros los copia de otra, y no acepta los que no son.
func TestCopiaLosFicherosDeOtra(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	a := montar(t, red, nil)
	mentirosa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"v":1}`)) }))
	defer mentirosa.Close()
	b := montar(t, red, func(c *Config) {
		c.Ficheros = nil
		c.Red.Puertas = []string{mentirosa.URL, a.s.URL}
	})
	for i := 0; len(b.p.FaltanFicheros()) > 0; i++ {
		if i > 100 {
			t.Fatal(b.p.FaltanFicheros())
		}
		time.Sleep(50 * time.Millisecond)
	}
	var x []byte
	if err := b.pedir("GET", "/v1/ficheros/"+red.Campana.Banco, nil, &x); err != nil || !bytes.Equal(x, red.Ficheros[2]) {
		t.Fatal(err)
	}
	// A quien se le cortó puede pedir solo lo que le falta.
	q, _ := http.NewRequest(http.MethodGet, b.s.URL+"/v1/ficheros/"+red.Campana.Banco, nil)
	q.Header.Set("Range", "bytes=10-")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if resto, _ := io.ReadAll(r.Body); r.StatusCode != http.StatusPartialContent || !bytes.Equal(resto, red.Ficheros[2][10:]) {
		t.Errorf("contesta %d con %d bytes de %d", r.StatusCode, len(resto), len(red.Ficheros[2])-10)
	}
}

// Lo copiado de otra puerta se guarda: si después se apagan las demás y esta se reinicia, lo sigue dando. Si no, se perdería para todos.
func TestLoCopiadoSobreviveAUnReinicio(t *testing.T) {
	red, dir := falsos.NuevaRed(1, 200, 2, 20), t.TempDir()
	a := montar(t, red, nil)
	con := func(puertas ...string) func(*Config) {
		return func(c *Config) {
			c.Ficheros, c.Red.Puertas = []string{dir}, puertas
			c.Guardar = func(sha string, b []byte) {
				if err := os.WriteFile(filepath.Join(dir, sha), b, 0o600); err != nil {
					t.Error(err)
				}
			}
		}
	}
	b := montar(t, red, con(a.s.URL))
	for i := 0; len(b.p.FaltanFicheros()) > 0; i++ {
		if i > 100 {
			t.Fatal(b.p.FaltanFicheros())
		}
		time.Sleep(50 * time.Millisecond)
	}
	a.s.Close()
	if otra := montar(t, red, con("http://127.0.0.1:1")); len(otra.p.FaltanFicheros()) > 0 {
		t.Fatal("al reiniciarse, le faltan", otra.p.FaltanFicheros())
	}
}

// En la carpeta puede haber claves: nunca se sirve nada que red.json no nombre.
func TestNoSirveClaves(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		for _, n := range []string{"claves.json", "otra.json", "cartera.json"} {
			os.WriteFile(filepath.Join(c.Ficheros[0], n), []byte(`{"secreto":"`+n+`"}`), 0o600)
		}
	})
	if len(x.p.fich.m) != 3 {
		t.Fatal(len(x.p.fich.m), "ficheros")
	}
	b, _ := json.Marshal(x.p.Diagnostico())
	if strings.Contains(string(b), "secreto") {
		t.Fatal(string(b))
	}
}

func init() { certificado.Primera = 400 * time.Millisecond } // para todas: cambiarlo con otra prueba en marcha sería una carrera

// Si al encender no se puede leer la carpeta de los certificados, la biblioteca lo apunta y no vuelve a mirar. El servidor sí: en cuanto se puede, sirve el que hay, sin reiniciarlo. Mientras, avisa, y por http lo explica.
func TestElCertificadoLlegaSinReiniciar(t *testing.T) {
	const nombre = "1-2-3-4.sslip.io"
	dir := filepath.Join(t.TempDir(), "certificados")
	if err := os.WriteFile(dir, []byte("esto no es una carpeta"), 0o600); err != nil {
		t.Fatal(err)
	}
	libre, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	libre.Close()
	avisos := make(chan string, 20)
	l, err := EscucharTLS(t.Context(), ConfigTLS{Dir: dir, Nombres: []string{nombre}, HTTPS: "127.0.0.1:0", HTTP: libre.Addr().String(), Avisa: func(n, texto string) { avisos <- n + ": " + texto }})
	if err != nil {
		t.Fatal(err)
	}
	s := Servidor(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hola")) }), nil)
	go s.Serve(l)
	defer s.Close()
	entra := func() bool {
		c, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{ServerName: nombre, InsecureSkipVerify: true})
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	porHTTP := func() (int, string) {
		c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := c.Get("http://" + libre.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	time.Sleep(100 * time.Millisecond)
	if n, dice := porHTTP(); entra() || n != http.StatusServiceUnavailable || !strings.Contains(dice, "todavía no tiene su certificado") {
		t.Fatal("sin certificado: ", n, dice)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	guardarCertificado(t, dir, nombre, 80*24*time.Hour)
	for _, x := range []string{"todavía no tengo certificado para " + nombre, nombre + ": "} {
		select {
		case a := <-avisos:
			if !strings.Contains(a, x) || strings.HasPrefix(x, nombre) && a != x {
				t.Errorf("avisa de «%s» y se esperaba «%s»", a, x)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no avisa de «%s»", x)
		}
	}
	if n, _ := porHTTP(); !entra() || n != http.StatusMovedPermanently {
		t.Error("ya hay certificado y no se puede entrar: ", n)
	}
}

// «listen tcp :443: bind: address already in use» no le dice nada a quien pone su primer servidor.
func TestUnPuertoQueNoSeAbreDiceQueHacer(t *testing.T) {
	otro, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer otro.Close()
	_, puerto, _ := net.SplitHostPort(otro.Addr().String())
	const libre = "127.0.0.1:0"
	for _, c := range []ConfigTLS{{HTTPS: libre, HTTP: otro.Addr().String()}, {HTTPS: otro.Addr().String(), HTTP: libre}} {
		c.Dir, c.Nombres = t.TempDir(), []string{"1-2-3-4.sslip.io"}
		guardarCertificado(t, c.Dir, c.Nombres[0], 80*24*time.Hour)
		if _, err := EscucharTLS(t.Context(), c); !errors.As(err, new(PuertoOcupado)) || !strings.Contains(err.Error(), "el puerto "+puerto+" ya lo usa otro programa") || strings.Contains(err.Error(), "bind") {
			t.Errorf("%v", err)
		}
	}
	err = NoSeAbre(":443", &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", syscall.EACCES)})
	if s := err.Error(); !strings.Contains(s, "el puerto 443") || !strings.Contains(s, "sudo") || strings.Contains(s, "bind") {
		t.Error(s)
	}
}

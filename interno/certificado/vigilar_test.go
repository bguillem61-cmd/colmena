package certificado

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caddyserver/certmagic"
	"go.uber.org/zap"
)

// autoridad de mentira: firma lo que le pidan, salvo las veces que tiene que fallar.
type autoridad struct {
	ca         *x509.Certificate
	clave      crypto.Signer
	fallan     atomic.Int32
	pedidos    atomic.Int32
	elCertDura time.Duration
}

func (a *autoridad) IssuerKey() string { return "mentira" }

func (a *autoridad) Issue(_ context.Context, csr *x509.CertificateRequest) (*certmagic.IssuedCertificate, error) {
	a.pedidos.Add(1)
	if a.fallan.Add(-1) >= 0 {
		return nil, certmagic.ErrNoRetry{Err: errors.New("la autoridad no puede entrar por el puerto 80")}
	}
	b, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: csr.DNSNames, IPAddresses: csr.IPAddresses,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(a.elCertDura)}, a.ca, csr.PublicKey, a.clave)
	if err != nil {
		return nil, err
	}
	return &certmagic.IssuedCertificate{Certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b})}, nil
}

// discoMalo falla las primeras veces que se escribe en él.
type discoMalo struct {
	certmagic.Storage
	fallan atomic.Int32
}

func (d *discoMalo) Store(ctx context.Context, clave string, b []byte) error {
	if d.fallan.Add(-1) >= 0 {
		return errors.New("no se puede escribir en el disco")
	}
	return d.Storage.Store(ctx, clave, b)
}

func nuevo(t *testing.T, falla, noDa int32) (*certmagic.Cache, *certmagic.Config, *autoridad) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mentira"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true}
	a := &autoridad{ca: ca, clave: k, elCertDura: 12 * time.Hour}
	a.fallan.Store(noDa)
	d := &discoMalo{Storage: &certmagic.FileStorage{Path: t.TempDir()}}
	d.fallan.Store(falla)
	var c *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{Logger: zap.NewNop(), GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return c, nil }})
	t.Cleanup(cache.Stop)
	c = certmagic.New(cache, certmagic.Config{Storage: d, Logger: zap.NewNop(), OCSP: certmagic.OCSPConfig{DisableStapling: true}})
	c.Issuers = []certmagic.Issuer{a}
	return cache, c, a
}

func conPrisa(t *testing.T, p, u time.Duration) {
	antes, antesU := Primera, Ultima
	Primera, Ultima = p, u
	t.Cleanup(func() { Primera, Ultima = antes, antesU })
}

const nombre = "1-2-3-4.sslip.io"

func espera(t *testing.T, que string, plazo time.Duration, f func() bool) {
	t.Helper()
	for fin := time.Now().Add(plazo); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(fin) {
			t.Fatal("no llega: ", que)
		}
	}
}

// Al encender falla el disco una vez. La biblioteca no vuelve a probar; el vigía sí, y el certificado llega sin reiniciar nada. Mientras falta lo cuenta, y cuando llega deja de contarlo.
func TestSiAlEncenderFallaElDiscoLoVuelveAPedir(t *testing.T) {
	conPrisa(t, 300*time.Millisecond, time.Second)
	tiene, k, a := nuevo(t, 1, 0)
	ctx, fin := context.WithCancel(t.Context())
	defer fin()
	if err := k.ManageAsync(ctx, []string{nombre}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if Vale(tiene, nombre) || a.pedidos.Load() != 0 {
		t.Fatal("la prueba no prueba nada: con el disco mal, no se puede haber pedido")
	}
	var dicho []string
	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		Vigilar(ctx, tiene, k, nombre, func(s string) { dicho = append(dicho, s) })
	}()
	espera(t, "el certificado, sin reiniciar", 5*time.Second, func() bool { return Vale(tiene, nombre) })
	time.Sleep(50 * time.Millisecond)
	fin()
	<-hecho
	if len(dicho) != 2 || !strings.Contains(dicho[0], "todavía no tengo certificado para "+nombre) || !strings.Contains(dicho[0], "a las ") || dicho[1] != "" {
		t.Errorf("tiene que decir una vez que falta, y después que ya está: %q", dicho)
	}
	if n := a.pedidos.Load(); n != 1 {
		t.Errorf("se ha pedido %d veces", n)
	}
}

// Si quien no lo da es la autoridad, no se le pide sin parar: cada espera es el doble de la anterior, hasta el tope.
func TestLasEsperasCrecen(t *testing.T) {
	conPrisa(t, 100*time.Millisecond, 400*time.Millisecond)
	tiene, k, a := nuevo(t, 0, 1000)
	ctx, fin := context.WithTimeout(t.Context(), 1750*time.Millisecond)
	defer fin()
	n := 0
	Vigilar(ctx, tiene, k, nombre, func(s string) {
		if s != "" {
			n++
		}
	})
	// A los 100, 300, 700, 1.100 y 1.500 ms.
	if p := a.pedidos.Load(); p < 3 || p > 5 || n != int(p) {
		t.Errorf("en 1.750 ms lo pide %d veces y lo cuenta %d", p, n)
	}
}

// Con el certificado puesto, el vigía no pide nada ni dice que falte.
func TestConCertificadoNoPide(t *testing.T) {
	conPrisa(t, 20*time.Millisecond, 20*time.Millisecond)
	tiene, k, a := nuevo(t, 0, 0)
	if err := k.ManageAsync(t.Context(), []string{nombre}); err != nil {
		t.Fatal(err)
	}
	espera(t, "el primero", 5*time.Second, func() bool { return Vale(tiene, nombre) })
	ctx, fin := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer fin()
	Vigilar(ctx, tiene, k, nombre, func(s string) {
		if s != "" {
			t.Error("dice que falta: ", s)
		}
	})
	if n := a.pedidos.Load(); n != 1 {
		t.Errorf("se ha pedido %d veces", n)
	}
	if Vale(tiene, "otro.sslip.io") {
		t.Error("vale para un nombre que no es el suyo")
	}
}

// Sin certificado, por http se explica lo que pasa; en cuanto lo hay, se manda a https como siempre.
func TestSinCertificadoLoExplica(t *testing.T) {
	hay := false
	h := AlPrincipio(func() bool { return hay }, http.RedirectHandler("https://ejemplo.org/", http.StatusMovedPermanently))
	pide := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		return w
	}
	if w := pide(); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "todavía no tiene su certificado") {
		t.Error(w.Code, w.Body)
	}
	if hay = true; pide().Code != http.StatusMovedPermanently {
		t.Error("con certificado ya no manda a https")
	}
}

package descarga

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type sitioDePega struct {
	b      []byte
	corta  int64 // tras tantos bytes de cada petición se corta la conexión
	parado bool  // da el principio y se calla
	veces  int32 // cuántas peticiones contesta; 0 = todas
	bytes  atomic.Int64
	van    atomic.Int32
}

func (s *sitioDePega) abrir(t *testing.T) string {
	x := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.b == nil || s.van.Add(1) > s.veces && s.veces > 0 {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(&contada{ResponseWriter: w, s: s, r: r}, r, "", time.Time{}, bytes.NewReader(s.b))
	}))
	t.Cleanup(x.Close)
	return x.URL
}

type contada struct {
	http.ResponseWriter
	s  *sitioDePega
	r  *http.Request
	va int64
}

func (c *contada) Write(b []byte) (int, error) {
	if c.s.corta > 0 && c.va+int64(len(b)) > c.s.corta {
		n, _ := c.ResponseWriter.Write(b[:c.s.corta-c.va])
		c.s.bytes.Add(int64(n))
		panic(http.ErrAbortHandler)
	}
	if c.s.parado && c.va > 0 {
		c.ResponseWriter.(http.Flusher).Flush()
		<-c.r.Context().Done()
		return 0, errors.New("se ha ido")
	}
	n, err := c.ResponseWriter.Write(b)
	c.va += int64(n)
	c.s.bytes.Add(int64(n))
	return n, err
}

func ruidoDe(n int, semilla byte) []byte {
	b := make([]byte, n)
	rand.NewChaCha8([32]byte{semilla}).Read(b)
	return b
}

func shaDe(b []byte) string { x := sha256.Sum256(b); return hex.EncodeToString(x[:]) }

func deprisa(t *testing.T) {
	a, b, c, d, e := sinDatos, esperaCorta, ventana, plazoSaber, otrosMas
	sinDatos, esperaCorta, ventana, plazoSaber, otrosMas = 2*time.Second, time.Millisecond, 300*time.Millisecond, 300*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { sinDatos, esperaCorta, ventana, plazoSaber, otrosMas = a, b, c, d, e })
}

// Es lo que pasó el 31-12-2026: 77 MB desde el otro lado del mundo no llegaban en su plazo, y cada intento empezaba de cero.
func TestSoloConElSha(t *testing.T) {
	deprisa(t)
	bueno := ruidoDe(3<<20, 1)
	sha := shaDe(bueno)
	nada, mentira := &sitioDePega{}, &sitioDePega{b: ruidoDe(5<<20, 2)}
	buena, corta, parada := &sitioDePega{b: bueno}, &sitioDePega{b: bueno, corta: 1 << 20}, &sitioDePega{b: bueno, parado: true}
	uNada, uMentira, uBuena, uCorta, uParada := nada.abrir(t), mentira.abrir(t), buena.abrir(t), corta.abrir(t), parada.abrir(t)
	for _, c := range []struct {
		que     string
		fuentes []string
	}{
		{"una que no lo tiene y otra que sí", []string{uNada, uBuena}},
		{"la primera da otra cosa, de otro tamaño", []string{uMentira, uBuena}},
		{"una se calla a mitad", []string{uParada, uBuena}},
		{"una corta cada poco", []string{uCorta}},
		{"y nadie contesta en una", []string{"http://127.0.0.1:1", uBuena}},
	} {
		d := t.TempDir()
		f, err := PorSha(t.Context(), nil, d, "x.dat", sha, 8<<20, c.fuentes, nil)
		if err != nil {
			t.Errorf("%s: %v", c.que, err)
			continue
		}
		if b, _ := os.ReadFile(f); !bytes.Equal(b, bueno) {
			t.Errorf("%s: no es lo que era", c.que)
		}
		if l, _ := filepath.Glob(filepath.Join(d, "*")); len(l) != 1 {
			t.Errorf("%s: sobran ficheros: %v", c.que, l)
		}
	}
	// Lo que se llevaba se aprovecha la vez siguiente, aunque lo dé otra.
	d, muere := t.TempDir(), &sitioDePega{b: bueno, corta: 2 << 20, veces: 2} // contesta cuánto ocupa, da dos MB y desaparece
	if _, err := PorSha(t.Context(), nil, d, "x.dat", sha, 8<<20, []string{muere.abrir(t)}, nil); err == nil {
		t.Fatal("no podía acabar")
	}
	antes := buena.bytes.Load()
	if _, err := PorSha(t.Context(), nil, d, "x.dat", sha, 8<<20, []string{uBuena}, nil); err != nil {
		t.Fatal(err)
	}
	if n := buena.bytes.Load() - antes; n > 1<<20+100 || n == 0 {
		t.Errorf("faltaba un MB, y ha tenido que bajar %d bytes", n)
	}
	// Ni más de lo que se admite, ni sin nadie.
	for _, c := range [][]string{{uMentira}, {uNada}, nil} {
		if _, err := PorSha(t.Context(), nil, t.TempDir(), "x.dat", sha, 4<<20, c, nil); err == nil {
			t.Error("no puede salir de", c)
		}
	}
	if err := Esta(t.Context(), http.DefaultClient, int64(len(bueno)), []string{uNada, uBuena}); err != nil {
		t.Error(err)
	}
	if err := Esta(t.Context(), http.DefaultClient, int64(len(bueno)), []string{uNada, uMentira}); err == nil || strings.Contains(fmt.Sprint(err), "nil") {
		t.Error("ahí no está")
	}
}

package vigencias

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
)

// lenta da un fichero grande a un ritmo, y cuenta lo que da.
type lenta struct {
	b      []byte
	porMs  int
	dado   atomic.Int64
	veces  atomic.Int32
	mienta []byte // lo que da en vez de eso
}

func (l *lenta) abrir(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := l.b
		if l.mienta != nil {
			b = l.mienta
		}
		if b == nil || !strings.HasSuffix(r.URL.Path, sobre.ID(l.b)) {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(&aPoquitos{w, l}, r, "", time.Time{}, strings.NewReader(string(b)))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

type aPoquitos struct {
	http.ResponseWriter
	l *lenta
}

func (a *aPoquitos) Write(b []byte) (int, error) {
	if len(b) > 1 {
		a.l.veces.Add(1)
	}
	if a.l.porMs > 0 {
		time.Sleep(time.Duration(len(b)/a.l.porMs) * time.Millisecond)
	}
	n, err := a.ResponseWriter.Write(b)
	a.l.dado.Add(int64(n))
	return n, err
}

func grande(semilla byte) []byte {
	b := make([]byte, 3<<20)
	rand.NewChaCha8([32]byte{semilla}).Read(b)
	return b
}

// Los tres puestos de un servidor piden lo mismo a la vez: se baja una. A quien se le acaba el tiempo se le dice por dónde va, y la bajada sigue: la vez siguiente ya está.
func TestUnaBajadaParaTodos(t *testing.T) {
	x := &lenta{b: grande(1), porMs: 4000}
	u, sha := x.abrir(t), sobre.ID(x.b)
	b := &Bajadas{HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return []string{u} }, Dir: filepath.Join(t.TempDir(), "bajadas"), Vive: t.Context(), Espera: 300 * time.Millisecond}
	var g sync.WaitGroup
	var bajando atomic.Int32
	for range 3 {
		g.Go(func() {
			if _, err := b.Traer(t.Context(), sha, ""); errors.Is(err, ErrBajando) && strings.Contains(err.Error(), "MB") {
				bajando.Add(1)
			}
		})
	}
	g.Wait()
	if bajando.Load() != 3 {
		t.Fatalf("a los tres hay que decirles que sigue: %d", bajando.Load())
	}
	for fin := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		c, err := b.Traer(t.Context(), sha, "")
		if err == nil {
			if string(c) != string(x.b) {
				t.Fatal("no es lo que era")
			}
			break
		}
		if !errors.Is(err, ErrBajando) || time.Now().After(fin) {
			t.Fatal(err)
		}
	}
	if n := x.dado.Load(); n > int64(len(x.b))*5/4 {
		t.Errorf("se ha bajado %.1f veces", float64(n)/float64(len(x.b)))
	}
	// Ya está aquí: no se baja otra vez, pero quien va a firmar quiere saber que sigue ahí.
	antes := x.dado.Load()
	if _, err := b.Traer(t.Context(), sha, ""); err != nil || x.dado.Load()-antes > 1000 {
		t.Error(err, x.dado.Load()-antes)
	}
	b.Puertas = func() []string { return []string{"http://127.0.0.1:1"} }
	if _, err := b.Traer(t.Context(), sha, ""); err == nil {
		t.Error("ya no la da nadie")
	}
	if c, err := b.DeCualquiera(t.Context(), sha, ""); err != nil || len(c) != len(x.b) {
		t.Error("para mirar lo que hay dentro basta con tenerlo:", err)
	}
}

// Quien lo publicó está muy lejos o ya no está: lo da cualquier otra puerta. Y si a quien esperaba no le vale lo que buscaba otro, busca en lo suyo.
func TestDeCualquieraQueLoTenga(t *testing.T) {
	x, sin := &lenta{b: grande(2)}, &lenta{b: grande(2), mienta: []byte("otra cosa")}
	u, sha := x.abrir(t), sobre.ID(x.b)
	mala := sin.abrir(t) + "/v1/ficheros/" + sha
	b := &Bajadas{HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return []string{u} }, Dir: t.TempDir(), Vive: t.Context()}
	if _, err := b.Traer(t.Context(), sha, mala); err == nil {
		t.Error("una dirección concreta se mira solo en esa")
	}
	if c, err := b.DeCualquiera(t.Context(), sha, "http://127.0.0.1:1/x"); err != nil || len(c) != len(x.b) {
		t.Error(err)
	}
	// Uno pequeño que alguien dice que es enorme sale igual, y no deja nada en el disco.
	poco := &lenta{b: []byte("poca cosa")}
	miente := &lenta{b: poco.b, mienta: grande(3)}
	b.Dir = t.TempDir()
	us := []string{miente.abrir(t), poco.abrir(t)}
	b.Puertas = func() []string { return us }
	antes := impaciencia
	impaciencia = time.Millisecond
	defer func() { impaciencia = antes }()
	if c, err := b.Traer(t.Context(), sobre.ID(poco.b), ""); err != nil || string(c) != "poca cosa" {
		t.Error(string(c), err)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, sobre.ID(poco.b))); err == nil {
		t.Error("lo pequeño no se guarda aquí")
	}
	// Sin carpeta, para una orden suelta, también vale para lo grande.
	if c, err := DePuertas(enlace.NuevoHTTP(true), func() []string { return []string{u} })(context.Background(), sha, ""); err != nil || len(c) != len(x.b) {
		t.Error(err)
	}
}

// Una orden suelta no tiene carpeta: baja lo grande a una de paso. Esa carpeta tiene que seguir ahí cuando se lee, y no quedar ninguna después, tampoco si lo piden varios a la vez.
func TestLoGrandeSinCarpetaSeLeeSiempre(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	x := &lenta{b: grande(2)}
	u, sha := x.abrir(t), sobre.ID(x.b)
	trae := DePuertas(enlace.NuevoHTTP(true), func() []string { return []string{u} })
	for vez := range 40 {
		var w sync.WaitGroup
		for range 4 {
			w.Go(func() {
				if c, err := trae(t.Context(), sha, ""); err != nil || len(c) != len(x.b) {
					t.Errorf("vez %d: %v", vez, err)
				}
			})
		}
		w.Wait()
		if l, _ := filepath.Glob(filepath.Join(os.TempDir(), "bajada-*")); len(l) > 0 && os.TempDir() == dir {
			t.Fatalf("vez %d: han quedado %d carpetas de paso", vez, len(l))
		}
	}
}

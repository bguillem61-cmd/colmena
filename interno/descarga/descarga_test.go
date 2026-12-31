package descarga

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/tipos"
)

func init() { esperaCorta = 5 * time.Millisecond }

func datos(n int) ([]byte, string) {
	b := make([]byte, n)
	r := rand.New(rand.NewPCG(1, uint64(n)))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	h := sha256.Sum256(b)
	return b, hex.EncodeToString(h[:])
}

// servidorDe da un fichero con trozos y cuenta los bytes que ha enviado.
func servidorDe(t *testing.T, b []byte, enviados *atomic.Int64) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &cuenta{ResponseWriter: w, n: enviados}
		http.ServeContent(c, r, "x", time.Time{}, bytes.NewReader(b))
	}))
	t.Cleanup(s.Close)
	return s
}

type cuenta struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c *cuenta) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	if c.n != nil {
		c.n.Add(int64(n))
	}
	return n, err
}

func comprueba(t *testing.T, ruta string, b []byte) {
	t.Helper()
	x, err := os.ReadFile(ruta)
	if err != nil || !bytes.Equal(x, b) {
		t.Fatal("contenido distinto", err, len(x), len(b))
	}
	r, _ := filepath.Glob(filepath.Join(filepath.Dir(ruta), "*.parcial"))
	if len(r) != 0 {
		t.Fatal("queda basura:", r)
	}
}

func TestBajaYNoRepite(t *testing.T) {
	b, sha := datos(3 << 20)
	var n atomic.Int64
	s := servidorDe(t, b, &n)
	d := t.TempDir()
	var ult int64
	ruta, err := Fichero(context.Background(), d, "m.gguf", strings.ToUpper(sha), int64(len(b)), []string{s.URL}, func(h, to int64) {
		if h < ult || to != int64(len(b)) {
			t.Errorf("avance raro: %d de %d tras %d", h, to, ult)
		}
		ult = h
	})
	if err != nil || ult != int64(len(b)) {
		t.Fatal(err, ult)
	}
	comprueba(t, ruta, b)
	antes := n.Load()
	if _, err = Fichero(context.Background(), d, "m.gguf", sha, int64(len(b)), []string{s.URL}, nil); err != nil || n.Load() != antes {
		t.Fatal("volvió a bajar lo que ya tenía", err)
	}
}

func TestNuncaPorElNombre(t *testing.T) {
	b, sha := datos(1 << 20)
	s := servidorDe(t, b, nil)
	d := t.TempDir()
	falso := bytes.Clone(b)
	falso[500]++
	if err := os.WriteFile(filepath.Join(d, "m.gguf"), falso, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Comprobar(context.Background(), filepath.Join(d, "m.gguf"), sha, int64(len(b))); !errors.Is(err, ErrContenido) {
		t.Fatal(err)
	}
	ruta, err := Fichero(context.Background(), d, "m.gguf", sha, int64(len(b)), []string{s.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	// Alguien lo cambia después, con el mismo tamaño y otra fecha.
	if err := os.WriteFile(ruta, falso, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(ruta, time.Now(), time.Now().Add(time.Minute))
	if err := Comprobar(context.Background(), ruta, sha, 0); !errors.Is(err, ErrContenido) {
		t.Fatal("no se enteró del cambio", err)
	}
}

// Conexión que se corta una y otra vez: se continúa sin repetir lo bajado.
func TestSigueTrasLosCortes(t *testing.T) {
	b, sha := datos(4 << 20)
	var n atomic.Int64
	veces := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		veces++
		desde := 0
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &desde)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", desde, len(b)-1, len(b)))
		w.Header().Set("Content-Length", strconv.Itoa(len(b)-desde))
		w.WriteHeader(http.StatusPartialContent)
		h := min(len(b), desde+400_000)
		c, _ := w.Write(b[desde:h])
		n.Add(int64(c))
		if h < len(b) {
			panic(http.ErrAbortHandler)
		}
	}))
	defer s.Close()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{s.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if n.Load() > int64(len(b))*3/2 || veces < 10 {
		t.Fatal("repitió demasiado:", n.Load(), veces)
	}
}

func TestSigueEnOtraEjecucion(t *testing.T) {
	b, sha := datos(5 << 20)
	var n atomic.Int64
	d := t.TempDir()
	ctx, parar := context.WithCancel(context.Background())
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b[:3<<20])
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		parar()
		<-r.Context().Done()
	}))
	defer lento.Close()
	if _, err := Fichero(ctx, d, "m.gguf", sha, int64(len(b)), []string{lento.URL}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s := servidorDe(t, b, &n)
	primero := int64(-1)
	ruta, err := Fichero(context.Background(), d, "m.gguf", sha, int64(len(b)), []string{s.URL}, func(h, _ int64) {
		if primero < 0 {
			primero = h
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if primero < 1<<20 || n.Load() > int64(len(b))-1<<20 {
		t.Fatal("no aprovechó lo bajado:", primero, n.Load())
	}
}

func TestFuentesMalas(t *testing.T) {
	b, sha := datos(2 << 20)
	malo := bytes.Clone(b)
	malo[len(malo)-1]++
	var delMalo atomic.Int64
	bueno, mentiroso := servidorDe(t, b, nil), servidorDe(t, malo, &delMalo)
	corto := servidorDe(t, b[:1<<20], nil)
	var delGrande atomic.Int64
	grande := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(1<<30))
		for i := 0; i < 1<<10; i++ {
			n, err := w.Write(b[:1<<20])
			if delGrande.Add(int64(n)); err != nil {
				return
			}
		}
	}))
	defer grande.Close()
	no := httptest.NewServer(http.NotFoundHandler())
	defer no.Close()
	cae := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer cae.Close()
	sinTrozos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	}))
	defer sinTrozos.Close()
	otroTrozo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 5-%d/%d", len(b)-1, len(b)))
		w.WriteHeader(206)
		w.Write(b[5:])
	}))
	defer otroTrozo.Close()
	medio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // da medio fichero malo y se va
		if r.Header.Get("Range") != "bytes=0-" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(malo[:10])
		w.Write([]byte("veneno"))
		w.Write(b[:1<<20])
	}))
	defer medio.Close()
	baja := func(f ...string) error {
		d := t.TempDir()
		ruta, err := Fichero(context.Background(), d, "m.gguf", sha, int64(len(b)), f, nil)
		if err == nil {
			comprueba(t, ruta, b)
		} else if existe, _ := filepath.Glob(filepath.Join(d, "m.gguf")); len(existe) != 0 {
			t.Error("dejó un fichero malo con el nombre bueno")
		}
		return err
	}
	for i, f := range [][]string{
		{bueno.URL}, {mentiroso.URL, bueno.URL}, {corto.URL, bueno.URL}, {grande.URL, bueno.URL}, {no.URL, cae.URL, bueno.URL},
		{sinTrozos.URL}, {otroTrozo.URL, bueno.URL}, {medio.URL, bueno.URL}, {medio.URL, sinTrozos.URL}, {"ftp://x/y", "::", bueno.URL},
		{"http://93.184.216.34/x", bueno.URL}, {medio.URL, mentiroso.URL, bueno.URL},
	} {
		if err := baja(f...); err != nil {
			t.Errorf("caso %d: %v", i, err)
		}
	}
	if delGrande.Load() > 32<<20 { // lo que cabe en las memorias intermedias del sistema
		t.Error("bajó de más de una fuente con otro tamaño:", delGrande.Load())
	}
	for i, f := range [][]string{{mentiroso.URL}, {corto.URL}, {no.URL}, {cae.URL}, {medio.URL, mentiroso.URL}, {}} {
		err := baja(f...)
		if err == nil {
			t.Errorf("caso %d: debía fallar", i)
		}
		t.Log(err)
	}
	if delMalo.Load() > int64(len(b))*8 {
		t.Error("insiste demasiado con una fuente mentirosa:", delMalo.Load())
	}
}

func TestFuenteParada(t *testing.T) {
	antes := sinDatos
	sinDatos = 150 * time.Millisecond
	defer func() { sinDatos = antes }()
	b, sha := datos(1 << 20)
	parada := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b[:100_000])
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	defer parada.Close()
	ini := time.Now()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{parada.URL, servidorDe(t, b, nil).URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if time.Since(ini) > 10*time.Second {
		t.Fatal("se queda esperando a una fuente parada", time.Since(ini))
	}
}

// gotean da fuentes que dicen que tienen el fichero y después dan un byte de vez en cuando, y malo. Con cortando, cierran tras cada uno.
func gotean(t *testing.T, n, bytes int, cortando bool) (l []string, pedidas *atomic.Int64) {
	pedidas = new(atomic.Int64)
	for range n {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pedidas.Add(1)
			desde := 0
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &desde)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", desde, bytes-1, bytes))
			w.Header().Set("Content-Length", strconv.Itoa(bytes-desde))
			w.WriteHeader(http.StatusPartialContent)
			for r.Context().Err() == nil {
				w.Write([]byte("x"))
				w.(http.Flusher).Flush()
				if cortando {
					panic(http.ErrAbortHandler)
				}
				time.Sleep(30 * time.Millisecond)
			}
		}))
		t.Cleanup(s.Close)
		l = append(l, s.URL)
	}
	return l, pedidas
}

func conVentana(t *testing.T, v time.Duration) {
	antes := ventana
	ventana = v
	t.Cleanup(func() { ventana = antes })
}

// Cualquiera puede apuntar puertas que contestan bien y después dan un byte cada mucho. Cada una pierde el turno una vez y no vuelve.
func TestFuentesQueGotean(t *testing.T) {
	conVentana(t, 150*time.Millisecond)
	b, sha := datos(2 << 20)
	for _, cortando := range []bool{false, true} {
		malas, pedidas := gotean(t, 8, len(b), cortando)
		var n atomic.Int64
		ini := time.Now()
		ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), append(malas, servidorDe(t, b, &n).URL), nil)
		if err != nil {
			t.Fatal(cortando, err)
		}
		comprueba(t, ruta, b)
		if d := time.Since(ini); d > 5*time.Second || !cortando && pedidas.Load() != 8 {
			t.Fatal("vuelve a las que gotean, o espera de más:", cortando, d, pedidas.Load())
		}
		if n.Load() != int64(len(b)) {
			t.Fatal("los bytes malos de las que gotean han obligado a empezar otra vez:", n.Load())
		}
	}
	// Si no hay ninguna otra, se dice; no se espera para siempre.
	malas, _ := gotean(t, 2, len(b), false)
	ini := time.Now()
	_, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), malas, nil)
	if err == nil || !strings.Contains(err.Error(), "demasiado despacio") || time.Since(ini) > 10*time.Second {
		t.Fatal(err, time.Since(ini))
	}
}

// Quien tiene una conexión lenta también acaba: todas le van despacio, así que se queda con la que más da.
func TestConexionLenta(t *testing.T) {
	conVentana(t, 300*time.Millisecond)
	b, sha := datos(80_000)
	lenta := func(porSegundo int) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			desde := 0
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &desde)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", desde, len(b)-1, len(b)))
			w.Header().Set("Content-Length", strconv.Itoa(len(b)-desde))
			w.WriteHeader(http.StatusPartialContent)
			for i := desde; i < len(b) && r.Context().Err() == nil; i += porSegundo / 50 {
				w.Write(b[i:min(len(b), i+porSegundo/50)])
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
			}
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	malas, _ := gotean(t, 2, len(b), false)
	ini := time.Now()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{malas[0], lenta(8_000), lenta(24_000), malas[1]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if d := time.Since(ini); d > 8*time.Second { // con la peor tardaría 10 s ella sola
		t.Fatal("no se ha quedado con la que más da:", d)
	}
}

// aEsePaso da el fichero a tantos bytes por segundo, según los segundos que lleve. enviados son los que ha mandado.
func aEsePaso(t *testing.T, b []byte, enviados *atomic.Int64, paso func(lleva time.Duration) int) string {
	var empezo atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			empezo.CompareAndSwap(0, time.Now().UnixNano())
		}
		desde, hasta := 0, len(b)-1
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &desde, &hasta)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", desde, hasta, len(b)))
		w.Header().Set("Content-Length", strconv.Itoa(hasta+1-desde))
		w.WriteHeader(http.StatusPartialContent)
		for i := desde; i <= hasta && r.Context().Err() == nil; {
			n := max(1, paso(time.Duration(time.Now().UnixNano()-empezo.Load()))/100)
			k, err := w.Write(b[i:min(hasta+1, i+n)])
			if err != nil {
				return
			}
			enviados.Add(int64(k))
			i += k
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func siempre(n int) func(time.Duration) int { return func(time.Duration) int { return n } }

// Lo que pasó el 31-12-2026 en la prueba de verdad: quien daba 77 MB iba a 130 KB por segundo, y nadie probó con otro. Si a ese paso se tarda más de la cuenta, se prueba con los demás, y lo bajado vale.
func TestSiUnaVaDespacioSePruebaConOtra(t *testing.T) {
	conVentana(t, 200*time.Millisecond)
	antes := buenPlazo
	buenPlazo = time.Second
	defer func() { buenPlazo = antes }()
	b, sha := datos(2 << 20)
	var deLenta, deBuena atomic.Int64
	lenta, buena := aEsePaso(t, b, &deLenta, siempre(200_000)), aEsePaso(t, b, &deBuena, siempre(40_000_000))
	ini := time.Now()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m", sha, int64(len(b)), []string{lenta, buena}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if d := time.Since(ini); d > 4*time.Second { // con la lenta sola, diez segundos
		t.Error("se ha quedado con la lenta: ", d)
	}
	if x, y := deLenta.Load(), deBuena.Load(); x < 10_000 || y >= int64(len(b)) || x+y > int64(len(b))+500_000 {
		t.Errorf("no ha aprovechado lo que llevaba: %d de la lenta y %d de la buena", x, y)
	}
}

// Si todas van despacio se sigue con la que más da, y se cambia si empeora. Nunca se deja de bajar por eso.
func TestSiTodasVanDespacioNoSeRinde(t *testing.T) {
	conVentana(t, 100*time.Millisecond)
	antes := buenPlazo
	buenPlazo = 100 * time.Millisecond
	defer func() { buenPlazo = antes }()
	b, sha := datos(400_000)
	var x, y, z atomic.Int64
	empeora := aEsePaso(t, b, &x, func(d time.Duration) int { // empieza siendo la mejor y se queda en nada
		if d < 700*time.Millisecond {
			return 150_000
		}
		return 5_000
	})
	regular, peor := aEsePaso(t, b, &y, siempre(100_000)), aEsePaso(t, b, &z, siempre(20_000))
	ini := time.Now()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m", sha, int64(len(b)), []string{peor, empeora, regular}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if d := time.Since(ini); d > 9*time.Second || y.Load() < 150_000 {
		t.Errorf("no ha seguido con la que más daba: %s, y de la regular solo %d", d, y.Load())
	}
	if n := x.Load() + y.Load() + z.Load(); n > int64(len(b))+200_000 {
		t.Error("ha tirado lo que llevaba: ", n)
	}
}

func TestEnPartes(t *testing.T) {
	b, sha := datos(3<<20 + 17)
	uno, dos, tres := servidorDe(t, b[:1<<20], nil), servidorDe(t, b[1<<20:1<<20+5], nil), servidorDe(t, b[1<<20+5:], nil)
	ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{uno.URL + "|" + dos.URL + " | " + tres.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
	if _, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{uno.URL + "|" + tres.URL}, nil); err == nil {
		t.Fatal("falta una parte y no se queja")
	}
	// Empieza una fuente entera, se corta, y sigue la que está en partes.
	corta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b[:1<<20+2])
	}))
	defer corta.Close()
	ruta, err = Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{corta.URL, uno.URL + "|" + dos.URL + "|" + tres.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	comprueba(t, ruta, b)
}

func TestPaseAnonimo(t *testing.T) {
	b, sha := datos(1 << 20)
	var s *httptest.Server
	pases := 0
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pase" {
			pases++
			if r.URL.Query().Get("scope") != "repository:a/b:pull" {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"token":"abc"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer abc" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+s.URL+`/pase",service="registro",scope="repository:a/b:pull"`)
			w.WriteHeader(401)
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(b))
	}))
	defer s.Close()
	ruta, err := Fichero(context.Background(), t.TempDir(), "m.gguf", sha, int64(len(b)), []string{s.URL + "/v2/a/b/blobs/sha256:" + sha}, nil)
	if err != nil || pases != 1 {
		t.Fatal(err, pases)
	}
	comprueba(t, ruta, b)
}

func TestDosALaVez(t *testing.T) {
	b, sha := datos(6 << 20)
	var n atomic.Int64
	s := servidorDe(t, b, &n)
	d := t.TempDir()
	var g sync.WaitGroup
	for range 4 {
		g.Go(func() {
			ruta, err := Fichero(context.Background(), d, "m.gguf", sha, int64(len(b)), []string{s.URL}, nil)
			if err != nil {
				t.Error(err)
				return
			}
			if x, _ := os.ReadFile(ruta); !bytes.Equal(x, b) {
				t.Error("contenido distinto")
			}
		})
	}
	g.Wait()
	comprueba(t, filepath.Join(d, "m.gguf"), b)
	if n.Load() > int64(len(b))*3/2 {
		t.Fatal("se bajó varias veces:", n.Load())
	}
}

func TestPeticionesNoValidas(t *testing.T) {
	_, sha := datos(10)
	for _, n := range []string{"", "..", "../x", "a/b", `a\b`, "c:x", "CON", "con.gguf", "LPT1.txt", ".oculto", "x\x00y", "a?", "fin."} {
		if NombreValido(n) {
			t.Errorf("nombre admitido: %q", n)
		}
		if _, err := Fichero(context.Background(), t.TempDir(), n, sha, 10, []string{"https://x"}, nil); err == nil {
			t.Errorf("nombre admitido: %q", n)
		}
	}
	for _, n := range []string{"gemma-4-E2B-it-q4_0-exact.gguf", "ñ con espacios.gguf", "COMIDA.gguf", "llama-b13368-bin-ubuntu-x64.tar.gz"} {
		if !NombreValido(n) {
			t.Errorf("nombre rechazado: %q", n)
		}
	}
	if _, err := Fichero(context.Background(), t.TempDir(), "x", "abc", 10, []string{"https://x"}, nil); err == nil {
		t.Error("sin sha256")
	}
	if _, err := Fichero(context.Background(), t.TempDir(), "x", sha, 0, []string{"https://x"}, nil); err == nil {
		t.Error("sin tamaño")
	}
	if _, err := Fichero(context.Background(), t.TempDir(), "x", sha, 1<<60, []string{"https://x"}, nil); !errors.Is(err, ErrEspacio) {
		t.Error("no cabe en ningún disco", err)
	}
}

// --- extracción ---

type entrada struct {
	nombre, enlace string
	tipo           byte
	datos          string
	modo           int64
}

func hacerTar(t *testing.T, es ...entrada) string {
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	for _, e := range es {
		if e.tipo == 0 {
			e.tipo = tar.TypeReg
		}
		if e.modo == 0 {
			e.modo = 0o755
		}
		if err := w.WriteHeader(&tar.Header{Name: e.nombre, Linkname: e.enlace, Typeflag: e.tipo, Mode: e.modo, Size: int64(len(e.datos))}); err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, e.datos)
	}
	w.Close()
	g.Close()
	r := filepath.Join(t.TempDir(), "x.tar.gz")
	if err := os.WriteFile(r, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

func hacerZip(t *testing.T, es ...entrada) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, e := range es {
		h := &zip.FileHeader{Name: e.nombre, Method: zip.Deflate}
		if e.tipo == tar.TypeSymlink {
			h.SetMode(os.ModeSymlink | 0o777)
			e.datos = e.enlace
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(f, e.datos)
	}
	w.Close()
	r := filepath.Join(t.TempDir(), "x.zip")
	if err := os.WriteFile(r, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExtraerBien(t *testing.T) {
	d := filepath.Join(t.TempDir(), "motor", "llama")
	a := hacerTar(t, entrada{nombre: "llama-b13368/", tipo: tar.TypeDir}, entrada{nombre: "llama-b13368/libggml.so", enlace: "libggml.so.1", tipo: tar.TypeSymlink},
		entrada{nombre: "llama-b13368/llama-server", datos: "uno"}, entrada{nombre: "llama-b13368/libggml.so.1", enlace: "libggml.so.1.3.0", tipo: tar.TypeSymlink},
		entrada{nombre: "llama-b13368/libggml.so.1.3.0", datos: "dos"}, entrada{nombre: "llama-b13368/LICENSE", datos: "MIT", modo: 0o644})
	for range 2 { // la segunda vez sustituye a la primera
		if err := Extraer(context.Background(), a, d); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(d, "libggml.so")); err != nil || string(b) != "dos" {
		t.Fatal(string(b), err)
	}
	if i, _ := os.Stat(filepath.Join(d, "llama-server")); i == nil || runtime.GOOS != "windows" && i.Mode()&0o100 == 0 { // Windows no tiene ese permiso
		t.Fatal("el motor no se puede ejecutar")
	}
	if err := ComprobarMotor(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(d, "llama-server")); err != nil {
		t.Fatal(err)
	}
	if err := ComprobarMotor(context.Background(), d); err == nil {
		t.Fatal("no nota que falta un fichero")
	}
	if r, _ := filepath.Glob(filepath.Join(filepath.Dir(d), ".extrayendo*")); len(r) != 0 {
		t.Fatal("queda basura", r)
	}
	z := hacerZip(t, entrada{nombre: "llama-server.exe", datos: "uno"}, entrada{nombre: "sub/otro.dll", datos: "dos"})
	if err := Extraer(context.Background(), z, d); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(d, "sub", "otro.dll")); err != nil || string(b) != "dos" {
		t.Fatal(string(b), err)
	}
}

func TestExtraerTrampas(t *testing.T) {
	ok := entrada{nombre: "llama-b13368/llama-server", datos: "x"}
	s := byte(tar.TypeSymlink)
	casos := map[string][]entrada{
		"sale con ..":           {ok, {nombre: "llama-b13368/../../fuera", datos: "x"}},
		"ruta absoluta":         {ok, {nombre: "/tmp/fuera", datos: "x"}},
		"barra invertida":       {ok, {nombre: `llama-b13368\..\..\fuera`, datos: "x"}},
		"disco de Windows":      {ok, {nombre: "C:/fuera", datos: "x"}},
		"nombre reservado":      {ok, {nombre: "llama-b13368/CON", datos: "x"}},
		"enlace fuera":          {ok, {nombre: "llama-b13368/a", enlace: "../../fuera", tipo: s}},
		"enlace absoluto":       {ok, {nombre: "llama-b13368/a", enlace: "/etc/passwd", tipo: s}},
		"enlace a carpeta":      {ok, {nombre: "llama-b13368/d", tipo: tar.TypeDir}, {nombre: "llama-b13368/a", enlace: "d", tipo: s}},
		"enlace roto":           {ok, {nombre: "llama-b13368/a", enlace: "b", tipo: s}},
		"enlaces en círculo":    {ok, {nombre: "llama-b13368/a", enlace: "b", tipo: s}, {nombre: "llama-b13368/b", enlace: "a", tipo: s}},
		"escribir por enlace":   {ok, {nombre: "llama-b13368/a", enlace: "llama-server", tipo: s}, {nombre: "llama-b13368/a", datos: "veneno"}},
		"enlace duro":           {ok, {nombre: "llama-b13368/a", enlace: "llama-b13368/llama-server", tipo: tar.TypeLink}},
		"tubería":               {ok, {nombre: "llama-b13368/a", tipo: tar.TypeFifo}},
		"dispositivo":           {ok, {nombre: "llama-b13368/a", tipo: tar.TypeChar}},
		"repetido":              {ok, ok},
		"vacío":                 {},
		"cambia la lista":       {ok, {nombre: "llama-b13368/.contenido.json", datos: "{}"}},
		"carpeta que es enlace": {ok, {nombre: "llama-b13368/a", enlace: "llama-server", tipo: s}, {nombre: "llama-b13368/a/b", datos: "x"}},
	}
	for n, es := range casos {
		raiz := t.TempDir()
		d := filepath.Join(raiz, "uno", "dos")
		if err := Extraer(context.Background(), hacerTar(t, es...), d); err == nil {
			t.Errorf("%s: admitido", n)
		}
		if _, err := os.Lstat(d); err == nil {
			t.Errorf("%s: dejó la carpeta a medias", n)
		}
		_ = filepath.Walk(raiz, func(p string, i os.FileInfo, _ error) error {
			if i != nil && !i.IsDir() {
				t.Errorf("%s: dejó %s", n, p)
			}
			return nil
		})
	}
	for n, es := range map[string][]entrada{
		"zip sale con ..":  {{nombre: "../fuera", datos: "x"}},
		"zip con enlace":   {{nombre: "llama-server.exe", datos: "x"}, {nombre: "a", enlace: "/etc/passwd", tipo: s}},
		"zip con absoluta": {{nombre: "/fuera", datos: "x"}},
	} {
		if err := Extraer(context.Background(), hacerZip(t, es...), filepath.Join(t.TempDir(), "d")); err == nil {
			t.Errorf("%s: admitido", n)
		}
	}
	// Un archivo malo no estropea el motor que ya funcionaba.
	d := filepath.Join(t.TempDir(), "d")
	if err := Extraer(context.Background(), hacerTar(t, ok), d); err != nil {
		t.Fatal(err)
	}
	if err := Extraer(context.Background(), hacerTar(t, casos["enlace fuera"]...), d); err == nil {
		t.Fatal("admitido")
	}
	if err := ComprobarMotor(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x.tar.gz"), []byte("no soy un archivo"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListaDeMotores(t *testing.T) {
	vistos := map[string]bool{}
	for _, a := range Motores {
		if !reSha.MatchString(a.Sha256) || a.Bytes < 10<<20 || !NombreValido(a.Nombre) || vistos[a.Sha256] || !strings.HasPrefix(a.Fuentes()[0], "https://") {
			t.Errorf("entrada mala: %+v", a)
		}
		vistos[a.Sha256] = true
		x, err := MotorPara(a.SO, a.Arq, a.Variante)
		if err != nil || x != a {
			t.Error(a, err)
		}
	}
	for _, x := range [][2]string{{"darwin", "amd64"}, {"windows", "arm64"}, {"freebsd", "amd64"}} {
		if _, err := MotorPara(x[0], x[1], ""); err == nil {
			t.Error(x)
		} else {
			t.Log(err)
		}
	}
}

// Con ARCHIVOS_MOTOR=carpeta abre los archivos oficiales de verdad de todos los sistemas.
func TestArchivosOficiales(t *testing.T) {
	c := os.Getenv("ARCHIVOS_MOTOR")
	if c == "" {
		t.Skip("falta ARCHIVOS_MOTOR")
	}
	for _, a := range Motores {
		r := filepath.Join(c, a.Nombre)
		if err := Comprobar(context.Background(), r, a.Sha256, a.Bytes); err != nil {
			t.Error(err)
			continue
		}
		d := filepath.Join(t.TempDir(), a.Nombre)
		if err := Extraer(context.Background(), r, d); err != nil {
			t.Error(a.Nombre, err)
			continue
		}
		e := "llama-server"
		if a.SO == "windows" {
			e += ".exe"
		}
		if i, err := os.Stat(filepath.Join(d, e)); err != nil || i.Size() == 0 {
			t.Error(a.Nombre, err)
		}
		if err := ComprobarMotor(context.Background(), d); err != nil {
			t.Error(err)
		}
		l, _ := os.ReadDir(d)
		t.Logf("%s: %d ficheros", a.Nombre, len(l))
	}
}

// Con DESCARGA_REAL=1 baja un modelo pequeño de sus fuentes de verdad: empieza por la última, se corta
// a mitad y termina con la primera.
func TestDescargaReal(t *testing.T) {
	if os.Getenv("DESCARGA_REAL") != "1" {
		t.Skip("falta DESCARGA_REAL=1")
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "spec", "manifiestos", "prueba-qwen3-0.6b.json"))
	if err != nil {
		t.Fatal(err)
	}
	var man tipos.Manifiesto
	if err := json.Unmarshal(b, &man); err != nil {
		t.Fatal(err)
	}
	x, d := man.Modelo, t.TempDir()
	ctx, parar := context.WithCancel(context.Background())
	ini, corte := time.Now(), int64(0)
	_, err = Fichero(ctx, d, x.Archivo, x.Sha256, x.Bytes, x.Fuentes[len(x.Fuentes)-1:], func(h, to int64) {
		if h > to/3 {
			corte = h
			parar()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	t.Logf("%s: %s en %.0f s", servidor(x.Fuentes[len(x.Fuentes)-1]), Tamano(corte), time.Since(ini).Seconds())
	ini = time.Now()
	primero := int64(-1)
	r, err := Fichero(context.Background(), d, x.Archivo, x.Sha256, x.Bytes, x.Fuentes[:1], func(h, _ int64) {
		if primero < 0 {
			primero = h
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: sigue desde %s y termina en %.0f s: %s", servidor(x.Fuentes[0]), Tamano(primero), time.Since(ini).Seconds(), r)
	if primero < corte/2 {
		t.Error("no aprovechó lo bajado")
	}
}

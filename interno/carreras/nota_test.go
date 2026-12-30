package carreras

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
)

type azarFijo struct{}

func (azarFijo) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	return azar.Valor{Ronda: ronda, Azar: [32]byte{0xab}}, nil
}

func paquete(ficheros ...string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	for _, f := range ficheros {
		x := []byte("de " + f)
		if err := t.WriteHeader(&tar.Header{Name: f, Mode: 0o644, Size: int64(len(x)), Typeflag: tar.TypeReg}); err != nil {
			panic(err)
		}
		t.Write(x)
	}
	t.Close()
	z.Close()
	return b.Bytes()
}

// Una nota solo sale si las preguntas son de después de lo aprendido, el examen es el que se publicó y la cuenta da lo mismo.
func TestRepetirUnaNota(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("el programa de mentira es un guion de sh")
	}
	d := t.TempDir()
	guion := filepath.Join(d, "python")
	// Dice lo que haya en el fichero «dice» y sale con lo que ponga «sale», pero solo si le llega lo que tiene que llegarle.
	os.WriteFile(guion, fmt.Appendf(nil, `#!/bin/sh
test "$2 $3 $5 $7" = "premios.nota comprobar --ronda --azar" || { echo "mal llamado: $*" >&2; exit 9; }
test "$6" = "100" && test "$8" = "ab%s" && test "$(cat "$4/respuestas/base/respuestas.jsonl")" = "de respuestas/base/respuestas.jsonl" || { echo "NO SALE: no es ese examen" >&2; exit 1; }
test -z "$SECRETO" || { echo "ve los secretos" >&2; exit 9; }
cat %s/dice; cat %s/error >&2; exit $(cat %s/sale)
`, strings.Repeat("00", 31), d, d, d), 0o755)
	t.Setenv("SECRETO", "clave")
	contesta := func(dice, falla, sale string) {
		for n, x := range map[string]string{"dice": dice, "error": falla, "sale": sale} {
			os.WriteFile(filepath.Join(d, n), []byte(x), 0o644)
		}
	}
	bueno := paquete(deUnExamen...)
	da, ms := bueno, azar.Instante(100)*1000-1
	r := Repetidor{Azar: azarFijo{}, Preparar: func(context.Context) (Entorno, error) { return Entorno{Python: guion, Codigo: d}, nil },
		Traer:  func(context.Context, string, string) ([]byte, error) { return da, nil },
		Apunte: func(context.Context, string, string) (int64, error) { return ms, nil }}
	n := notas.Nota{Ronda: 100, Examen: sobre.ID(bueno), Mejora: 4210}
	mira := func(que, dice string) {
		t.Helper()
		err := r.Repetir(t.Context(), n)
		if dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Errorf("%s: %v", que, err)
		}
	}
	contesta("Preparando…\n"+`{"mejora": 4210, "preguntas": 1500}`+"\n", "", "0")
	mira("la buena", "")
	ms++
	mira("la ronda sale justo al acabar", "antes de acabar lo que se examina")
	ms--
	contesta(`{"mejora": 4209}`, "", "0")
	mira("sale otra mejora", "dice que mejora 4210 milésimas, y al repetir la cuenta salen 4209")
	contesta(`{}`, "", "0")
	mira("no dice la mejora", "no dice cuánto mejora")
	contesta("", "NO SALE: las preguntas no son las que salen de esa ronda\n", "1")
	if err := r.Repetir(t.Context(), n); !errors.Is(err, ErrNota) || !strings.Contains(err.Error(), "las preguntas no son") {
		t.Error(err)
	}
	var m Memoria
	veces, traer := 0, r.Traer
	r.Traer = func(ctx context.Context, sha, donde string) ([]byte, error) { veces++; return traer(ctx, sha, donde) }
	for range 3 {
		if err := m.Repetir(t.Context(), r, n); !errors.Is(err, ErrNota) {
			t.Error(err)
		}
	}
	if otra := n; veces != 1 {
		t.Errorf("la misma nota se ha mirado %d veces", veces)
	} else if otra.Mejora++; !errors.Is(m.Repetir(t.Context(), r, otra), ErrNota) || veces != 2 {
		t.Error("otra nota no se ha mirado")
	}
	contesta("", "Traceback\nMemoryError\n", "1")
	for range 2 {
		if otra := n; m.Repetir(t.Context(), r, func() notas.Nota { otra.Semana = 99; return otra }()) == nil {
			t.Error("vale sin haberla podido mirar")
		}
	}
	if veces != 4 {
		t.Errorf("un fallo de aquí se da por visto: %d veces", veces)
	}
	if err := r.Repetir(t.Context(), n); err == nil || errors.Is(err, ErrNota) {
		t.Error("un fallo del programa no es culpa de la nota:", err)
	}
	contesta(`{"mejora": 4210}`, "", "0")
	da = paquete(deUnExamen[1:]...)
	mira("otro paquete", "su sha256 es otro")
	for que, x := range map[string][]string{"faltan": deUnExamen[1:], "algo que no toca": append([]string{"../../fuera.txt"}, deUnExamen...), "dos veces": append([]string{deUnExamen[0]}, deUnExamen...)} {
		da = paquete(x...)
		n.Examen = sobre.ID(da)
		mira(que, map[string]string{"faltan": "le faltan ficheros"}[que]+map[bool]string{true: "", false: "algo que no toca"}[que == "faltan"])
	}
	da = []byte("no es un paquete")
	n.Examen = sobre.ID(da)
	mira("basura", "bien comprimido")
	if _, err := os.Stat(filepath.Join(filepath.Dir(os.TempDir()), "fuera.txt")); err == nil {
		t.Error("se ha escrito fuera de su carpeta")
	}
}

// La hora de un paso se puede mirar en la puerta de cualquier puesto, y no vale que se la invente.
func TestLaHoraDeUnPasoEnLaPuertaDeOtro(t *testing.T) {
	c := deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	g.Paso(t.Context())
	m := http.NewServeMux()
	g.Rutas(m)
	s := httptest.NewServer(m)
	defer s.Close()
	u, _ := g.La(c.ID)
	dos := u.Registros.Cadena[1].ID
	if ms, err := HoraEn(t.Context(), http.DefaultClient, s.URL, c.ID, dos); err != nil || ms != 2000 {
		t.Error(ms, err)
	}
	if ms, ok := g.HoraDe(c.ID, dos); !ok || ms != 2000 {
		t.Error(ms, ok)
	}
	if _, err := HoraEn(t.Context(), http.DefaultClient, s.URL, c.ID, strings.Repeat("a", 64)); !errors.Is(err, premios.ErrOtraCadena) {
		t.Error(err)
	}
	otra := falsa.Nueva(t.TempDir(), "otra", quien("x"), "")
	if _, err := HoraEn(t.Context(), http.DefaultClient, s.URL, otra.ID, dos); err == nil {
		t.Error("da la hora de una carrera que no tiene")
	}
}

package ensenar

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// carpetaReal es donde se baja de verdad, con internet: solo si se pide con ENSENAR_REAL=CARPETA. Se queda, para no bajarlo dos veces.
func carpetaReal(t *testing.T) string {
	d := os.Getenv("ENSENAR_REAL")
	if d == "" {
		t.Skip("baja cientos de MB de internet: se pide con ENSENAR_REAL=CARPETA")
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func enPython(t *testing.T, python, codigo string, args ...string) string {
	t.Helper()
	q := exec.Command(python, append([]string{"-s"}, args...)...)
	q.Dir, q.Env = codigo, append(entornoLimpio(nil), "PYTHONDONTWRITEBYTECODE=1")
	b, err := q.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return string(b)
}

func medido(t *testing.T) (func(hechos, total int64), func(fase, detalle string)) {
	var ultimo time.Time
	return func(h, n int64) {
			if time.Since(ultimo) > 5*time.Second || h == n {
				ultimo = time.Now()
				t.Logf("%s  %d de %d MB", ultimo.Format("15:04:05"), h/1e6, n/1e6)
			}
		}, func(f, d string) {
			t.Logf("%s  %s %s", time.Now().Format("15:04:05"), f, d)
		}
}

func TestLigeroReal(t *testing.T) {
	d := carpetaReal(t)
	a, f := medido(t)
	python, codigo, err := ligeroCon(context.Background(), d, a, f)
	if err != nil {
		t.Fatal(err)
	}
	s := enPython(t, python, codigo, "-c", "import sys, numpy, tokenizers, banco.gimnasio, enjambre.mesa, enjambre.relevo, enjambre.cadena, enjambre.encontrar, premios.reparto, abierto.decidir_grande; print(sys.prefix, 'torch' in sys.modules)")
	if !strings.Contains(s, filepath.Join(d, "ensenar")) || !strings.Contains(s, "False") {
		t.Fatalf("no usa su propio Python: %s", s)
	}
	ficha, err := os.ReadFile("../../spec/manifiestos/qwen3.6-35b-a3b.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := Probar(context.Background(), d, ficha, nil); err != nil {
		t.Fatal(err)
	}
	// La segunda vez no baja nada.
	ini := time.Now()
	if p2, _, err := Ligero(context.Background(), d); err != nil || p2 != python || time.Since(ini) > 2*time.Second {
		t.Fatalf("la segunda vez ha tardado %s: %v", time.Since(ini), err)
	}
}

func TestPlenoReal(t *testing.T) {
	d := carpetaReal(t)
	if os.Getenv("ENSENAR_PLENO") == "" {
		t.Skip("baja 3,3 GB: se pide además con ENSENAR_PLENO=1")
	}
	a, f := medido(t)
	p := nuevoPreparador(d, a, f)
	python, err := p.python(context.Background(), pleno)
	if err != nil {
		t.Fatal(err)
	}
	codigo, err := ponerCodigo(d)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(enPython(t, python, codigo, "-c", "import torch, transformers, peft, trl, datasets, numpy, banco.gimnasio, enjambre.equipo, enjambre.equipo_cuenta, enjambre.aprender; print(torch.__version__, transformers.__version__, peft.__version__)"))
	t.Log(enPython(t, python, codigo, "-c", "import importlib.metadata as m; print(m.version('unsloth'), m.version('reasoning-gym'), len(list(m.distributions())))"))
}

// El motor suelto, sin la imagen de nadie: que se abran sus dos ficheros en una carpeta, arranque y diga su versión. Ver la tarjeta solo puede quien la tiene.
func TestMotorReal(t *testing.T) {
	d := carpetaReal(t)
	a, f := medido(t)
	p := nuevoPreparador(d, a, f)
	c, err := p.motor(context.Background())
	if err != nil {
		var v *Averia
		if !errors.As(err, &v) || !v.Fija {
			t.Fatal(err)
		}
		t.Logf("sin tarjeta, como se esperaba: %v", err)
		c = carpetaCUDA(d, 0)
	}
	q := exec.Command(filepath.Join(c, "llama-server"), "--version")
	q.Env = append(entornoLimpio(nil), "LD_LIBRARY_PATH="+c)
	b, err := q.CombinedOutput()
	if err != nil || !strings.Contains(string(b), strings.TrimPrefix(ficha().Motor.Version, "b")) {
		t.Fatalf("%v: %s", err, b)
	}
	t.Logf("%s", b)
}

package carreras

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"colmena/interno/azar"
)

// cadenas escribe, con el programa de la carrera, una que publica el azar que salió (aquí, el sha256 de su número) y otra que se separa de ella en el tercer
// paso, sigue más tiempo y publica el que le conviene.
const cadenas = `
import json, sys
from pathlib import Path
d, mejora = Path(sys.argv[1]), Path(sys.argv[2])
sys.path[:0] = [str(mejora), str(mejora / "enjambre/pruebas"), str(mejora / "entrenar/pruebas")]
import relevistas as rv
from enjambre import cuentas as cu
from test_relevo import cadena_a_mano

class Dice(dict):
    def __init__(self, f): self.f = f
    def __contains__(self, _): return True
    def get(self, r, otro=None): return otro or self.f(r)

salio, inventado = (lambda r: cu.sha(str(r).encode())), (lambda r: cu.sha(f"el que me conviene {r}".encode()))
carpeta, mesa = rv.crear(d, segundos=1.0, relevo={"azar": "drand", "desde": 0})
conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(3)]
def escribe(f, pasos, azar, de=None):
    cad, paso, _ = cadena_a_mano(conf, mesa, de)
    for _ in range(pasos):
        cad.azar.memo = Dice(azar)
        paso(k, ms=4000, repasan=True)
    (carpeta / f).write_text("".join(cu.linea(e.s) + "\n" for e in cad.es))
    return cad
buena = escribe("apuntes.jsonl", 6, salio)
otra = escribe("otra.jsonl", 9, inventado, buena.hasta(3))
rv.vocabulario(d / "v.json")
rondas = lambda c: sorted({r for e in c.es for r, _ in e.c["azar"]})
print(json.dumps({"carpeta": str(carpeta), "ultimo": buena.ultimo, "rondas": rondas(buena), "todas": sorted({*rondas(buena), *rondas(otra)}), "son": {str(r): v for e in buena.es for r, v in e.c["azar"]}}))
`

// pythonDeVerdad da uno que tenga lo que usan las pruebas de «mejora».
func pythonDeVerdad(t *testing.T, mejora string) string {
	for _, p := range []string{os.Getenv("RED_PYTHON_PRUEBAS"), "/root/herr/venv-entrenar/bin/python", "/root/herr/venv-grande/bin/python", "python3"} {
		if p == "" {
			continue
		}
		c := exec.Command(p, "-c", "import numpy, pytest, enjambre.cadena")
		if c.Dir = mejora; c.Run() == nil {
			return p
		}
	}
	t.Skip("no hay un Python con lo de mejora/requisitos: di cuál en RED_PYTHON_PRUEBAS")
	return ""
}

type otroAzar struct{ azarContado }

func (a *otroAzar) Pedir(ctx context.Context, r uint64) (azar.Valor, error) {
	return a.azarContado.Pedir(ctx, r+1)
}

// Las dos mitades casan: el programa de verdad dice qué rondas le faltan, este se las da y con ellas distingue el azar que salió del inventado. Si cambia la opción, el
// código con el que sale o cómo lo escribe, esto falla.
func TestElAzarConElProgramaDeVerdad(t *testing.T) {
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	python, d, ctx := pythonDeVerdad(t, mejora), t.TempDir(), t.Context()
	c := exec.Command(python, "-c", cadenas, d, mejora)
	c.Dir = d
	sale, err := c.Output()
	var x struct {
		Carpeta, Ultimo string
		Rondas, Todas   []uint64
		Son             map[string]string
	}
	if err == nil {
		err = json.Unmarshal([]byte(ultimaLinea(sale)), &x)
	}
	if err != nil || len(x.Rondas) < 3 || len(x.Todas) <= len(x.Rondas) {
		var mal *exec.ExitError
		errors.As(err, &mal)
		t.Fatalf("no se han podido escribir las cadenas: %v %+v %v", err, x, mal)
	}
	for _, r := range x.Rondas { // que sea el mismo en los dos lados no puede ser casualidad de la prueba
		if x.Son[strconv.FormatUint(r, 10)] != deRonda(r) {
			t.Fatalf("la ronda %d", r)
		}
	}
	entorno := func(f azar.Fuente) func(context.Context) (Entorno, error) {
		a := &Azares{Fuente: f}
		return func(context.Context) (Entorno, error) {
			return Entorno{Python: python, Codigo: mejora, Vocabulario: filepath.Join(d, "v.json"), Corrector: "relevistas:corregir", Azares: a,
				Rutas: []string{filepath.Join(mejora, "enjambre/pruebas"), filepath.Join(mejora, "entrenar/pruebas")}}, nil
		}
	}
	pedidas := func(a *azarContado) (l []uint64) {
		for r, n := range a.van {
			if n != 1 {
				t.Errorf("la ronda %d se ha pedido %d veces", r, n)
			}
			l = append(l, r)
		}
		slices.Sort(l)
		return l
	}
	fuente := &azarContado{van: map[uint64]int{}}
	comprobar, mejor := ConPython(entorno(fuente)), MejorConPython(entorno(fuente))
	r, err := comprobar(ctx, x.Carpeta, 1<<60, 1<<61)
	if err != nil || r.Ultimo != x.Ultimo || !slices.Equal(pedidas(fuente), x.Rondas) {
		t.Fatalf("la buena: %+v %v; pedidas %v de %v", r, err, pedidas(fuente), x.Rondas)
	}
	ajustes, buena, otra := filepath.Join(x.Carpeta, "mesa.json"), filepath.Join(x.Carpeta, "apuntes.jsonl"), filepath.Join(x.Carpeta, "otra.jsonl")
	fuente.van = map[uint64]int{}
	if si, err := mejor(ctx, ajustes, buena, otra); err != nil || si {
		t.Errorf("la inventada no sustituye a la buena: %v %v", si, err)
	}
	if si, err := mejor(ctx, ajustes, otra, buena); err != nil || !si {
		t.Errorf("y a quien tenga la inventada se le cambia: %v %v", si, err)
	}
	if !slices.Equal(pedidas(fuente), x.Todas) {
		t.Errorf("pedidas %v de %v", pedidas(fuente), x.Todas)
	}
	// Con un azar que no es el que publica, no cuadra; y si no se consigue, no se dice ni que sí ni que no.
	if _, err := ConPython(entorno(&otroAzar{azarContado{van: map[uint64]int{}}}))(ctx, x.Carpeta, 1<<60, 1<<61); !errors.Is(err, ErrNoCuadra) || !strings.Contains(err.Error(), "no es el que salió") {
		t.Errorf("con otro azar: %v", err)
	}
	if _, err := ConPython(entorno(&azarContado{van: map[uint64]int{}, mala: x.Rondas[1]}))(ctx, x.Carpeta, 1<<60, 1<<61); err == nil || errors.Is(err, ErrNoCuadra) {
		t.Errorf("sin una ronda: %v", err)
	}
	sin := func(context.Context) (Entorno, error) { e, _ := entorno(fuente)(ctx); e.Azares = nil; return e, nil }
	if _, err := ConPython(sin)(ctx, x.Carpeta, 1<<60, 1<<61); err == nil || errors.Is(err, ErrNoCuadra) {
		t.Errorf("sin nadie que dé el azar no se puede dar por buena: %v", err)
	}
}

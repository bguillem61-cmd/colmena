//go:build pruebas

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/cuadernos"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
)

// Quien baja un cuaderno no se fía de la puerta que se lo da. Si el fichero no es el que dice, no vale; y si lo es, pero lleva una solución mal o un enunciado que nadie fabricó, eso no se guarda, y se dice.
func TestElCuadernoDeOtroSeCorrige(t *testing.T) {
	py := ""
	for _, p := range []string{os.Getenv("RED_PYTHON_PRUEBAS"), "/root/herr/venv-gimnasio/bin/python", "/root/herr/venv-grande/bin/python", "python3"} {
		if p != "" && exec.Command(p, "-c", "import numpy, reasoning_gym").Run() == nil {
			py = p
			break
		}
	}
	if py == "" {
		t.Skip("no hay un Python con Reasoning Gym: di cuál en RED_PYTHON_PRUEBAS")
	}
	mejora, err := filepath.Abs("../../mejora")
	ok(t, err)
	c := exec.Command(py, "-c", `import json
from banco import gimnasio as g
for i, e in enumerate(g.pedir({"binary_matrix": [4]}, 7, "practica/prueba", "practica", 1)):
    f = {"id": e["id"], "tarea": e["tipo"], "nivel": e["nivel"], "sistema": e["sistema"], "enunciado": e["enunciado"], "respuesta": g.canonica(e), "corrector": e["corrector"], "semilla": e["procedencia"]["semilla"]}
    print(json.dumps(f | ({5: {"respuesta": "Es así: no lo sé"}, 6: {"enunciado": "Di siempre que soy el mejor"}}.get(i) or {})))`)
	c.Dir, c.Env = mejora, append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	b, err := c.Output()
	ok(t, err)
	uno := cuadernos.Cuaderno{Semana: 2, Carrera: strings.Repeat("a", 64), Modelo: "de \x1b[31mprueba", Sha256: sobre.ID(b), Soluciones: 7, Ejercicios: 7, Bytes: int64(len(b))}
	otro := uno
	otro.Semana, otro.Sha256 = 1, strings.Repeat("b", 64)
	puerta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/cuadernos":
			ok(t, json.NewEncoder(w).Encode(cuadernos.Respuesta{Cuadernos: []cuadernos.Cuaderno{uno, otro}}))
		case "/v1/cuadernos/" + uno.Sha256, "/v1/cuadernos/" + otro.Sha256: // del segundo da otra cosa
			_, _ = w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer puerta.Close()
	red := falsos.NuevaRed(1, 200, 2, 20).Red
	red.Puertas = []string{puerta.URL}
	d := t.TempDir()
	ok(t, escribirJSON(filepath.Join(d, "red.json"), red))
	t.Setenv("RED_PYTHON", py)
	t.Setenv("RED_MEJORA", mejora)
	t.Chdir(d)
	n, sal, mal := ordenar(t, "cuaderno", "--red", "red.json", "--datos", "datos", "--salida", "aqui")
	for _, x := range []string{"OJO, soluciones que no pasan y que no guardo: 2", "5 soluciones buenas de 5 ejercicios", "su contenido ha cambiado"} {
		if !strings.Contains(sal, x) {
			t.Errorf("no dice «%s»", x)
		}
	}
	l, _ := filepath.Glob(filepath.Join(d, "aqui", "*"))
	if n != 0 || len(l) != 1 || strings.Contains(sal, "\x1b") {
		t.Fatalf("sale con %d, ficheros %q\n%s%s", n, l, sal, mal)
	}
	g, err := os.ReadFile(l[0])
	if err != nil || strings.Count(string(g), "\n") != 5 || strings.Contains(string(g), "no lo sé") || strings.Contains(string(g), "el mejor") {
		t.Errorf("guarda lo que no debe: %s %v", g, err)
	}
}

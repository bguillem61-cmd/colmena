package ensenar

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// El examen pregunta también lo que nadie practica, y fabricar esas preguntas abre ficheros que no hacían falta para nada más. Con el código que lleva el programa, y no con el del repositorio, tiene que poder
// fabricarlas y corregirlas: si falta uno, nadie puede contestar ningún examen.
func TestElProgramaLlevaLoQuePideElExamen(t *testing.T) {
	py := ""
	for _, p := range []string{os.Getenv("RED_PYTHON_PRUEBAS"), "/root/herr/venv-gimnasio/bin/python", "/root/herr/venv-grande/bin/python", "python3"} {
		if p != "" && exec.Command(p, "-c", "import reasoning_gym").Run() == nil {
			py = p
			break
		}
	}
	if py == "" {
		t.Skip("no hay un Python con Reasoning Gym: di cuál en RED_PYTHON_PRUEBAS")
	}
	d, err := ponerCodigo(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(py, "-B", "-c", "from abierto import examen_semana as es\nfrom premios import nota\nq = es.preguntas('ab' * 32, 20, 390)\nnota.funciona(q)\nprint(len(q))")
	c.Dir = d
	if b, err := c.CombinedOutput(); err != nil || strings.TrimSpace(string(b)) != "410" {
		t.Fatalf("%v: %s", err, b)
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"colmena/interno/app"
	"colmena/interno/sobre"
)

// Los manifiestos de dentro del programa deben ser los de spec, byte a byte: su resumen es su nombre.
func TestManifiestosIguales(t *testing.T) {
	fs, err := manifiestosDentro.ReadDir("manifiestos")
	if err != nil || len(fs) == 0 {
		t.Fatal("no hay manifiestos dentro", err)
	}
	for _, f := range fs {
		a, err := manifiestosDentro.ReadFile("manifiestos/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "spec", "manifiestos", f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s no es igual que el de spec: cópialo otra vez (cp spec/manifiestos/*.json cmd/red/manifiestos/)", f.Name())
		}
	}
	m, err := leerManifiestos()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range m {
		if _, err := app.LeerManifiesto(b); err != nil {
			t.Error(err)
		}
	}
}

// La IA mejorada de prueba es la del modelo de siempre. Con el grande no se ofrece ninguna: lo que aprende lo pone la red para todos.
func TestQueMejoradaSeOfrece(t *testing.T) {
	m, err := leerManifiestos()
	if err != nil {
		t.Fatal(err)
	}
	if _, mejora := deSiempreYMejorada(&app.IALocal{Dentro: m}); mejora == "" {
		t.Error("para el de siempre hay una")
	}
	for _, b := range m[1:] {
		if oficial, mejora := deSiempreYMejorada(&app.IALocal{Dentro: m, Sha: sobre.ID(b)}); mejora != "" || oficial != sobre.ID(b) {
			t.Errorf("con %s se ofrece %s", oficial[:12], mejora[:12])
		}
	}
}

// Los errores al escribir una orden salen enteros en español.
func TestErroresEnEspanol(t *testing.T) {
	fs := opciones("prueba")
	fs.Int("cola", 0, "")
	fs.Bool("si", false, "")
	for _, c := range [][2]string{
		{"--cola=x", `valor no válido "x" en la opción -cola (mira «red prueba --help»)`},
		{"--cola=99999999999999999999", `valor no válido "99999999999999999999" en la opción -cola: es demasiado grande (mira «red prueba --help»)`},
		{"--nada", `no existe la opción -nada (mira «red prueba --help»)`},
		{"--cola", `falta el valor de la opción -cola (mira «red prueba --help»)`},
	} {
		if err := leer(fs, []string{c[0]}); err == nil || err.Error() != c[1] {
			t.Errorf("%s: %v", c[0], err)
		}
	}
}

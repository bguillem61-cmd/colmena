package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Pedir ayuda no puede dejar una clave privada en la carpeta donde se está, que suele ser la del código público.
func TestPedirAyudaNoCreaUnaClave(t *testing.T) {
	d := t.TempDir()
	t.Chdir(d)
	for _, x := range []string{"--help", "-h"} {
		if correr([]string{"crear", x}) == nil {
			t.Error(x)
		}
	}
	if l, err := os.ReadDir(d); err != nil || len(l) != 0 {
		t.Fatal("ha creado", l, err)
	}
	if err := correr([]string{"crear", filepath.Join(d, "clave")}); err != nil {
		t.Fatal(err)
	}
}

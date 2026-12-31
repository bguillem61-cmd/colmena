package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/versiones"
)

// Quien publica se entera de a quién deja fuera antes de pedir firmas.
func TestPublicarAvisaDeLoQueFalta(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"red-0.3.0-linux-x64.tar.gz", "red-0.3.0-linux-x64.deb", "red-0.3.0-codigo.tar.gz", "otra-cosa.txt"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	leer := func(mas ...string) versiones.Ficha {
		t.Helper()
		if err := publicar(append(mas, "-url", "https://red.ejemplo.org/0.3.0", d)); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(d, "version.json"))
		if err != nil {
			t.Fatal(err)
		}
		f, err := versiones.Leer(b)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := leer()
	l := avisos(f)
	if len(f.Ficheros) != 3 || len(l) != 1 || !strings.Contains(l[0], "no hay paquete para windows-amd64, instalador; windows-amd64, zip; darwin-arm64, app; linux-arm64, deb; linux-arm64, tgz") || strings.Contains(l[0], "-minima") {
		t.Fatal(f, l)
	}
	if l = avisos(leer("-minima", "0.2.0")); len(l) != 1 || !strings.Contains(l[0], "dejaría de trabajar") {
		t.Fatal(l)
	}
	if err := os.Remove(filepath.Join(d, "red-0.3.0-codigo.tar.gz")); err != nil {
		t.Fatal(err)
	}
	if l = avisos(leer()); len(l) != 2 || !strings.Contains(l[0], "Sin el código") {
		t.Fatal(l)
	}
}

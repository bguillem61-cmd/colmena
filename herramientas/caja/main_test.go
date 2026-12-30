package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/copia"
)

const (
	palabras = "legal winner thank year wave sausage worth useful legal winner thank yellow" // públicas, de ejemplo
	otras    = "test test test test test test test test test test test junk"
)

func TestSoloLaAbrenSusPalabras(t *testing.T) {
	d := t.TempDir()
	w, err := cartera.DePalabras(palabras)
	if err != nil {
		t.Fatal(err)
	}
	k, err := w.ClaveCopia()
	if err != nil {
		t.Fatal(err)
	}
	var rutas []string
	for n, s := range map[string]string{"k1.hex": "uno", "estado.json": "{}\n", "vacio": ""} {
		r := filepath.Join(d, n)
		if err := os.WriteFile(r, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		rutas = append(rutas, r)
	}
	caja := filepath.Join(d, "caja.json")
	if err := cerrar(copia.Codigo(k.PublicKey()), caja, rutas, time.Now()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(caja); strings.Contains(string(b), "uno") {
		t.Fatal("se ve lo de dentro")
	}
	if cerrar(copia.Codigo(k.PublicKey()), caja, rutas, time.Now()) == nil {
		t.Fatal("ha pisado una caja")
	}
	if err := abrir(caja, filepath.Join(d, "no"), otras); err == nil || !strings.Contains(err.Error(), "otra cartera") {
		t.Fatal(err)
	}
	sal := filepath.Join(d, "si")
	if err := abrir(caja, sal, palabras); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(sal, "k1.hex")); err != nil || string(b) != "uno" {
		t.Fatal(string(b), err)
	}
	if abrir(caja, sal, palabras) == nil {
		t.Fatal("ha pisado una carpeta")
	}
	// Dentro de un repositorio, aunque se llegue por un enlace, las claves se podrían publicar sin querer.
	if err := os.MkdirAll(filepath.Join(d, "codigo/.git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(d, "codigo"), filepath.Join(d, "enlace")); err != nil {
		t.Skip("aquí no hay enlaces")
	}
	for _, r := range []string{"codigo/claves", "enlace/claves"} {
		if err := abrir(caja, filepath.Join(d, r), palabras); err == nil || !strings.Contains(err.Error(), "repositorio") {
			t.Fatal(r, err)
		}
		if _, err := os.Stat(filepath.Join(d, r)); err == nil {
			t.Fatal("ha creado", r)
		}
	}
	// Cambiar lo que se lee por fuera también se nota.
	c, err := leer(caja)
	if err != nil {
		t.Fatal(err)
	}
	c.Ficheros[0] = "../fuera"
	b, _ := json.Marshal(c)
	rota := filepath.Join(d, "rota.json")
	if err := os.WriteFile(rota, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if abrir(rota, filepath.Join(d, "x"), palabras) == nil {
		t.Fatal("abre una caja cambiada")
	}
}

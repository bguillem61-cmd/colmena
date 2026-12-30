package main

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// casa es un ordenador con sus manifiestos ya bajados y con los ficheros de modelos que se le digan.
type casa struct {
	t   *testing.T
	dir string
	red perfil.Red
}

func nuevaCasa(t *testing.T) *casa {
	c := &casa{t: t, dir: t.TempDir(), red: perfil.Red{Perfil: perfil.Perfiles["definitivo"]}}
	motor := filepath.Join(c.dir, "un-motor")
	os.MkdirAll(motor, 0o755)
	for _, n := range []string{"llama-server", "llama-server.exe"} {
		os.WriteFile(filepath.Join(motor, n), nil, 0o755)
	}
	t.Setenv("RED_MOTOR", motor)
	return c
}

// vigencia con un modelo que ocupa un fichero, y quizá una mejora. Si estan, sus ficheros quedan en el disco.
func (c *casa) vigencia(n int, estan bool, modelo, mejora string, cambia ...func(*tipos.Manifiesto)) vigencias.Vigencia {
	c.t.Helper()
	m := tipos.Manifiesto{V: 1, Motor: descarga.VersionMotor}
	sha := func(s string) string { return sobre.ID([]byte(s)) }
	m.Modelo.Nombre, m.Modelo.Archivo, m.Modelo.Bytes, m.Modelo.Sha256 = modelo, modelo, 3, sha(modelo)
	if mejora != "" {
		m.Parche = &tipos.Parche{Archivo: mejora, Bytes: 3, Sha256: sha(mejora)}
	}
	for _, f := range cambia {
		f(&m)
	}
	b, _ := json.Marshal(m)
	os.MkdirAll(filepath.Join(c.dir, "ficheros"), 0o755)
	os.WriteFile(filepath.Join(c.dir, "ficheros", sobre.ID(b)+".json"), b, 0o600)
	for _, f := range []string{modelo, mejora} {
		if estan && f != "" {
			c.poner(f)
		}
	}
	return vigencias.Vigencia{N: n, Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Manifiesto: sobre.ID(b)}}}
}

func (c *casa) poner(f string) {
	os.MkdirAll(descarga.CarpetaModelos(c.dir), 0o755)
	if err := os.WriteFile(filepath.Join(descarga.CarpetaModelos(c.dir), f), []byte("abc"), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *casa) hay(quiero ...string) {
	c.t.Helper()
	l, _ := os.ReadDir(descarga.CarpetaModelos(c.dir))
	var n []string
	for _, x := range l {
		n = append(n, x.Name())
	}
	if !slices.Equal(n, quiero) {
		c.t.Fatalf("en el disco: %v; debía haber %v", n, quiero)
	}
}

// Se borra solo lo que la red mandó bajar y ya no usa nadie, y nunca antes de tener lo que lo sustituye.
func TestQuitarModelos(t *testing.T) {
	c := nuevaCasa(t)
	c.poner("de-la-persona.gguf")
	v0, v1 := c.vigencia(0, true, "base.gguf", "mejora-1.gguf"), c.vigencia(1, true, "base.gguf", "mejora-2.gguf")
	v2 := c.vigencia(2, false, "otro.gguf", "")
	if err := quitarModelo(t.Context(), v0, []vigencias.Vigencia{v1, v2}, c.red, c.dir); err == nil || !strings.Contains(err.Error(), "todavía no está aquí") {
		t.Fatal(err)
	}
	c.hay("base.gguf", "de-la-persona.gguf", "mejora-1.gguf", "mejora-2.gguf")
	if err := quitarModelo(t.Context(), v0, []vigencias.Vigencia{v1}, c.red, c.dir); err != nil {
		t.Fatal(err)
	}
	c.hay("base.gguf", "de-la-persona.gguf", "mejora-2.gguf") // la base la sigue usando la siguiente
	c.poner("otro.gguf")
	for range 2 { // la segunda vez ya no hay nada que borrar
		if err := quitarModelo(t.Context(), v1, []vigencias.Vigencia{v2}, c.red, c.dir); err != nil {
			t.Fatal(err)
		}
		c.hay("de-la-persona.gguf", "otro.gguf")
	}
}

func TestNoPuedeConElModeloNuevo(t *testing.T) {
	c := nuevaCasa(t)
	s := vigencias.NuevoSeguidor(c.red, nil, nil, "", slog.New(slog.DiscardHandler))
	enorme := func(m *tipos.Manifiesto) { m.Modelo.Nombre, m.Modelo.Memoria = "Modelo enorme", 1<<50 }
	for _, x := range []struct {
		v    vigencias.Vigencia
		dice string
	}{
		{c.vigencia(0, false, "a.gguf", "", enorme), ""}, // el de red.json se intenta siempre, como hasta ahora
		{c.vigencia(1, false, "b.gguf", ""), ""},
		{c.vigencia(1, false, "c.gguf", "", enorme), "Modelo enorme, y no cabe aquí"},
	} {
		q, err := noPuede(t.Context(), s, x.v, c.red, c.dir)
		if err != nil || (x.dice == "") != (q == "") || !strings.Contains(q, x.dice) || q != "" && !strings.Contains(q, "Lo que ya has ganado no se pierde") {
			t.Errorf("%s: %q %v", x.dice, q, err)
		}
	}
}

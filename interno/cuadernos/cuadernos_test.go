package cuadernos

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/sobre"
)

func deLa(semana uint32, n int) (Cuaderno, []byte) {
	b := []byte(fmt.Sprintf("cuaderno %d de la semana %d%s", n, semana, strings.Repeat(".", 100)))[:100]
	return Cuaderno{Semana: semana, Carrera: fmt.Sprintf("%064x", 1000*int(semana)+n), Sha256: sobre.ID(b), Soluciones: 1, Ejercicios: 1}, b
}

// Cuando no caben todos se tiran los más viejos. Y otras puertas no pueden llenarlo: de cada semana se admiten unos pocos, además de los hechos aquí.
func TestTopes(t *testing.T) {
	d := t.TempDir()
	g := &Guarda{Dir: d, Hoy: func() uint32 { return 50 }, Registro: slog.New(slog.DiscardHandler), tope: 1000}
	if err := g.Abrir(); err != nil {
		t.Fatal(err)
	}
	for i := range 9 {
		c, b := deLa(7, i)
		if err := g.Poner(c, b, i > 6); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(g.Todos()); n != porSemana+2 {
		t.Errorf("de una semana guarda %d", n)
	}
	for s := range uint32(8) {
		c, b := deLa(10+s, 0)
		if err := g.Poner(c, b, false); err != nil {
			t.Fatal(err)
		}
	}
	l := g.Todos()
	if len(l) != 10 || l[0].Semana != 17 || l[7].Semana != 10 || l[9].Semana != 7 {
		t.Errorf("no tira los más viejos: %+v", l)
	}
	for i, x := range l[8:] {
		if !g.m[x.Sha256].Propio {
			t.Errorf("se queda con el %d de otro y tira uno hecho aquí", i)
		}
	}
	if c, b := deLa(6, 0); g.cabe(Cuaderno{Semana: 6, Sha256: c.Sha256, Bytes: int64(len(b))}) {
		t.Error("bajaría uno que habría que tirar enseguida")
	}
	if f, _ := filepath.Glob(filepath.Join(d, "*")); len(f) != 20 {
		t.Errorf("en el disco quedan %d ficheros", len(f))
	}
	// Uno que se cortó a medias mientras se guardaba no cuenta al volver.
	if err := os.WriteFile(filepath.Join(d, l[0].Sha256+".jsonl"), []byte("a medias"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.Abrir(); err != nil || len(g.Todos()) != 9 {
		t.Errorf("%d %v", len(g.Todos()), err)
	}
	// Sin carpeta no se guarda nada, y no falla.
	g = &Guarda{Hoy: g.Hoy}
	c, b := deLa(3, 0)
	if err := errors.Join(g.Abrir(), g.Poner(c, b, true)); err != nil || len(g.Todos()) != 0 {
		t.Error(err, g.Todos())
	}
}

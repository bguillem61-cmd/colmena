package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestProbarCopiaPorLaPagina(t *testing.T) {
	var vio string
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		c.ProbarCopia = func(b []byte, palabras []string) (CopiaLlaves, error) {
			if vio = string(b); vio == "rota" {
				return CopiaLlaves{}, errors.New("ese fichero no es una copia")
			}
			n := 9
			if vio == "coja" {
				n = 8
			}
			return CopiaLlaves{Huella: "0a1b2c3d", Codigo: carteraDePrueba{}.CodigoCopia(), Puestos: n, Abre: len(palabras) > 0}, nil
		}
	})
	if !slices.Contains(m.estado().Funciones, "copia") {
		t.Fatal("la página no sabe que se puede")
	}
	var v struct {
		Huella            string
		Entera, Mia, Abre bool
		Malas             []int
	}
	probar := func(cuerpo string) string {
		v.Abre, v.Malas = false, nil
		return m.orden("/local/copia/probar", cuerpo, &v)
	}
	if mal := probar(`{"fichero":"buena"}`); mal != "" || v.Huella != "0a1b2c3d" || !v.Entera || !v.Mia || v.Abre || v.Malas == nil || vio != "buena" {
		t.Fatalf("%s %+v", mal, v)
	}
	if mal := probar(`{"fichero":"buena","palabras":["a"]}`); mal != "" || !v.Abre {
		t.Fatalf("%s %+v", mal, v)
	}
	// Una copia a la que le falta un puesto no sirve aunque se abra.
	if mal := probar(`{"fichero":"coja","palabras":["a"]}`); mal != "" || v.Entera || v.Abre {
		t.Fatalf("%s %+v", mal, v)
	}
	if mal := probar(`{"fichero":"rota"}`); !strings.Contains(mal, "400") || !strings.Contains(mal, "Ese fichero no es una copia") {
		t.Fatal(mal)
	}
	// Quien no lleva servidores ni la ve.
	m = montar(t, t.TempDir(), func(*Config, *montaje) {})
	if slices.Contains(m.estado().Funciones, "copia") || !strings.Contains(m.orden("/local/copia/probar", `{}`, nil), "501") {
		t.Fatal("sin la pieza, dice que puede")
	}
}

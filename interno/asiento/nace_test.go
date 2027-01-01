package asiento

import (
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// La carrera de la IA con la que nació la red se guarda aunque esa IA no venga en el programa ni la haya presentado nadie. Hasta que se consigue su fichero, no se puede saber si es de ella.
func TestInteresaLaDeLaIAConLaQueNacioLaRed(t *testing.T) {
	f := redfalsa.Nueva(redfalsa.Opciones{})
	ia := falsa.IA("la primera")
	red := f.Red
	red.Aspirante, red.Perfil.Ensenar = ia.ID(), perfil.Ensenar{Parte: 700, Meta: 1000, Receta: ia.Receta, Vocabulario: ia.Vocabulario}
	r, _, err := libro.Cargar(red, f.FCampana, f.FManifiesto, f.FBanco)
	if err != nil {
		t.Fatal(err)
	}
	suya, otra := falsa.De(ia, filepath.Join(t.TempDir(), "una"), "una", redfalsa.Clave("quien"), ""), falsa.De(falsa.IA("otra"), filepath.Join(t.TempDir(), "otra"), "otra", redfalsa.Clave("quien"), "")
	interesa := func(b []byte) bool {
		c, err := premios.LeerConf(b)
		if err != nil {
			t.Fatal(err)
		}
		return Interesa(r)(c)
	}
	if interesa(suya.Conf) {
		t.Fatal("la prueba no prueba nada: ya la conocía")
	}
	r.PonerIA(ia)
	if !interesa(suya.Conf) || interesa(otra.Conf) {
		t.Error("no se guarda la carrera de la IA de la red, o se guarda la de una que no conoce nadie")
	}
}

// Una carrera de la misma IA, con sus mismos ajustes, que se abrió para otra red: ni se guarda ni se paga aquí.
func TestLaDeOtraRedNoInteresa(t *testing.T) {
	f := redfalsa.Nueva(redfalsa.Opciones{})
	ia := falsa.IA("la primera")
	red := f.Red
	red.Aspirante, red.Perfil.Ensenar = ia.ID(), perfil.Ensenar{Parte: 700, Meta: 1000, Receta: ia.Receta, Vocabulario: ia.Vocabulario}
	r, _, err := libro.Cargar(red, f.FCampana, f.FManifiesto, f.FBanco)
	if err != nil {
		t.Fatal(err)
	}
	r.PonerIA(ia)
	c, err := premios.LeerConf(falsa.De(ia, filepath.Join(t.TempDir(), "una"), "una", redfalsa.Clave("quien"), "").Conf)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		red      string
		interesa bool
	}{{"", true}, {strings.ToLower(red.Contratos.Liquidador), true}, {"0x" + strings.Repeat("c1", 20), false}} {
		if c.Red = x.red; Interesa(r)(c) != x.interesa {
			t.Errorf("de la red «%s»: interesa %v", x.red, !x.interesa)
		}
	}
}

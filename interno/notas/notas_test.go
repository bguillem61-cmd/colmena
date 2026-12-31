package notas

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
)

func buena() Nota {
	s := func(c string) string { return strings.Repeat(c, 64) }
	return Nota{V: 1, Red: "0x" + strings.Repeat("ab", 20), Semana: 7, Carrera: s("1"), Apunte: s("2"), Antes: s("3"), Despues: s("4"), Ronda: 35289824, Examen: s("5"), Donde: "https://red.ejemplo/notas/7/examen.tar.gz?a=1&b=<ñ>", Mejora: 36810}
}

// Una nota solo se admite escrita de una manera, y el otro programa, en Python, admite y rechaza las mismas.
func TestSoloHayUnaFormaDeEscribirla(t *testing.T) {
	n := buena()
	sin := n
	sin.Antes = ""
	cambiar := func(f func(*Nota)) []byte { x := buena(); f(&x); return x.Fichero() }
	l := []struct {
		que string
		b   []byte
		ok  bool
	}{
		{"la buena", n.Fichero(), true}, {"sin nada antes", sin.Fichero(), true}, {"sin mejora", cambiar(func(n *Nota) { n.Mejora = 0 }), true},
		{"con espacios", []byte(strings.Replace(string(n.Fichero()), ",", ", ", 1)), false},
		{"con un campo de más", []byte(strings.Replace(string(n.Fichero()), `{"v":1`, `{"v":1,"w":2`, 1)), false},
		{"con un campo vacío escrito", []byte(strings.Replace(string(n.Fichero()), `"antes":"`+n.Antes+`"`, `"antes":""`, 1)), false},
		{"en otro orden", []byte(strings.Replace(string(n.Fichero()), `"v":1,"red":"`+n.Red+`"`, `"red":"`+n.Red+`","v":1`, 1)), false},
		{"con un decimal", []byte(strings.Replace(string(n.Fichero()), `36810`, `36810.0`, 1)), false},
		{"mejora negativa", cambiar(func(n *Nota) { n.Mejora = -1 }), false}, {"mejora imposible", cambiar(func(n *Nota) { n.Mejora = MaxMejora + 1 }), false},
		{"sin carrera", cambiar(func(n *Nota) { n.Carrera = "" }), false}, {"otra versión", cambiar(func(n *Nota) { n.V = 2 }), false}, {"sin ronda", cambiar(func(n *Nota) { n.Ronda = 0 }), false},
		{"un sha256 en mayúsculas", cambiar(func(n *Nota) { n.Apunte = strings.Repeat("A", 64) }), false}, {"vacía", nil, false}, {"una lista", []byte("[]"), false},
	}
	py, err := exec.LookPath("python3")
	d := t.TempDir()
	for i, x := range l {
		if _, err := Leer(x.b); (err == nil) != x.ok {
			t.Errorf("%s: %v", x.que, err)
		}
		os.WriteFile(filepath.Join(d, string(rune('a'+i))), x.b, 0o644)
	}
	if err != nil {
		t.Skip("sin Python no se puede comparar con el otro programa")
	}
	c := exec.Command(py, "-B", "-c", "import sys\nfrom pathlib import Path\nfrom premios.nota import leer\nprint(''.join('sn'[leer(f.read_bytes()) is None] for f in sorted(Path(sys.argv[1]).iterdir())))", d)
	c.Dir = "../../mejora"
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	for i, x := range l {
		if (b[i] == 's') != x.ok {
			t.Errorf("para el otro programa, %s: %c", x.que, b[i])
		}
	}
}

type registro struct {
	ahora int64
	a     cadena.Aprobacion
	err   error
}

func (r registro) Ahora(context.Context) (int64, error) { return r.ahora, nil }
func (r registro) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	if que != Clave(7) {
		return cadena.Aprobacion{}, nil
	}
	return r.a, r.err
}

// La nota que cuenta es la misma se pregunte cuando se pregunte, en cuanto se pueden cerrar las cuentas.
func TestSoloCuentaLaQueLlegaATiempo(t *testing.T) {
	const madura = 1000
	n := buena()
	red := perfil.Red{Contratos: perfil.Contratos{Liquidador: strings.ToUpper(n.Red[:2]) + n.Red[2:]}}
	red.Contratos.Liquidador = "0x" + strings.ToUpper(n.Red[2:])
	b := n.Fichero()
	traer := func(_ context.Context, sha, donde string) ([]byte, error) {
		if donde != "" { // solo está donde se publicó
			return b, nil
		}
		return nil, errors.New("las puertas no lo tienen")
	}
	con := func(x []byte, cuando int64) cadena.Aprobacion {
		h, _ := hex.DecodeString(sobre.ID(x))
		return cadena.Aprobacion{SHA256: [32]byte(h), Cuando: cuando, URI: "https://red.ejemplo/nota.json"}
	}
	for _, x := range []struct {
		que        string
		r          registro
		semana     uint32
		hay, firme bool
	}{
		{"todavía no", registro{ahora: 900}, 7, false, false},
		{"no la hubo", registro{ahora: madura}, 7, false, true},
		{"a tiempo", registro{ahora: 950, a: con(b, 940)}, 7, true, true},
		{"a tiempo, preguntando mucho después", registro{ahora: 99_999, a: con(b, madura-1)}, 7, true, true},
		{"justo tarde", registro{ahora: 99_999, a: con(b, madura)}, 7, false, true},
		{"otra semana", registro{ahora: madura, a: con(b, 940)}, 8, false, true},
	} {
		a, firme, err := DeLaSemana(t.Context(), red, x.r, traer, x.semana, madura)
		if err != nil || (a != nil) != x.hay || firme != x.firme || a != nil && (a.Mejora != n.Mejora || a.Sha256 != sobre.ID(b)) {
			t.Errorf("%s: %+v %v %v", x.que, a, firme, err)
		}
	}
	otra := n
	otra.Red = "0x" + strings.Repeat("cd", 20)
	b = otra.Fichero()
	if a, firme, err := DeLaSemana(t.Context(), red, registro{ahora: 950, a: con(b, 940)}, traer, 7, madura); a != nil || !firme || err != nil {
		t.Error("vale una nota de otra red", err)
	}
	// Aprobada y sin que nadie enseñe el fichero no es lo mismo que no haberla: hay que esperar.
	if _, _, err := DeLaSemana(t.Context(), red, registro{ahora: 950, a: con([]byte("otra cosa"), 940)}, traer, 7, madura); err == nil {
		t.Error("sin su fichero parece que no hay nota")
	}
}

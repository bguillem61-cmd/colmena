package notas

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// Una mejora se paga una sola vez, y el otro programa, en Python, resta lo mismo: unos casos escogidos y mil historias al azar.
func TestUnaMejoraSePagaUnaVez(t *testing.T) {
	type vista struct {
		Semana uint32 `json:"semana"`
		Antes  string `json:"antes,omitempty"`
		Mejora int64  `json:"mejora"`
	}
	paga := func(h []vista) (l []int64) { // lo que se paga por cada nota de una historia
		for _, v := range h {
			m, err := SinLoYaDicho(t.Context(), &Aprobada{Nota: Nota{Semana: v.Semana, Antes: v.Antes, Mejora: v.Mejora}}, func(_ context.Context, w uint32) (*Aprobada, error) {
				i := slices.IndexFunc(h, func(x vista) bool { return x.Semana == w })
				if i < 0 {
					return nil, nil
				}
				return &Aprobada{Nota: Nota{Semana: w, Antes: h[i].Antes, Mejora: h[i].Mejora}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			l = append(l, m)
		}
		return l
	}
	casos := []struct {
		que string
		h   []vista
		da  []int64
	}{
		{"la primera", []vista{{0, "", 5000}}, []int64{5000}},
		{"no se aprende nada más", []vista{{5, "", 16_400}, {6, "", 17_900}, {7, "", 17_600}}, []int64{16_400, 1500, 0}},
		{"cada semana un poco", []vista{{5, "", 2000}, {6, "", 5000}, {7, "", 9000}}, []int64{2000, 3000, 4000}},
		{"una mala por medio no se cobra después", []vista{{5, "", 6000}, {6, "", 0}, {7, "", 6500}}, []int64{6000, 0, 500}},
		{"la IA de todos cambia", []vista{{5, "", 6000}, {6, "x", 3000}, {7, "x", 4000}, {8, "", 7000}}, []int64{6000, 3000, 1000, 1000}},
		{"a las 40 semanas todavía cuenta", []vista{{3, "", 6000}, {43, "", 6000}}, []int64{6000, 0}},
		{"y a las 41, no", []vista{{3, "", 6000}, {44, "", 6000}}, []int64{6000, 6000}},
	}
	for _, x := range casos {
		if da := paga(x.h); !slices.Equal(da, x.da) {
			t.Errorf("%s: se paga %v, y toca %v", x.que, da, x.da)
		}
	}
	falla := errors.New("no se consigue")
	if _, err := SinLoYaDicho(t.Context(), &Aprobada{Nota: Nota{Semana: 4, Mejora: 1}}, func(context.Context, uint32) (*Aprobada, error) { return nil, falla }); !errors.Is(err, falla) {
		t.Error("sin una de las anteriores da una cuenta como si no la hubiera: ", err)
	}
	r := rand.New(rand.NewPCG(31, 12))
	var hs [][]vista
	var quiero [][]int64
	for range 1000 {
		var h []vista
		for w := range uint32(60) {
			if r.IntN(4) > 0 {
				h = append(h, vista{w, []string{"", "x", "y"}[r.IntN(3)], max(0, r.Int64N(30_000)-5000)})
			}
		}
		hs, quiero = append(hs, h), append(quiero, paga(h))
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("sin Python no se puede comparar con el otro programa")
	}
	c := exec.Command(py, "-B", "-c", "import json, sys\nfrom premios.semana import sin_lo_ya_dicho as f\nprint(json.dumps([[f(n, {x['semana']: x for x in h}.get) for n in h] for h in json.load(sys.stdin)]))")
	c.Dir = "../../mejora"
	b, _ := json.Marshal(hs)
	c.Stdin = strings.NewReader(string(b))
	sale, err := c.CombinedOutput()
	var suyo [][]int64
	if err != nil || json.Unmarshal(sale, &suyo) != nil || len(suyo) != len(quiero) {
		t.Fatalf("%v: %.500s", err, sale)
	}
	for i := range quiero {
		if !slices.Equal(suyo[i], quiero[i]) {
			t.Fatalf("no coinciden en %v: %v y %v", hs[i], quiero[i], suyo[i])
		}
	}
}

// La de una aspirante lleva su nombre y cuánto supera a la IA de la red, y se aprueba con otra clave: ninguna tapa a otra. Los dos programas admiten las mismas.
func TestLaDeUnaAspirante(t *testing.T) {
	de := func(f func(*Nota)) Nota {
		n := buena()
		n.Aspirante, n.Supera = strings.Repeat("6", 64), 40_000
		f(&n)
		return n
	}
	py, _ := exec.LookPath("python3")
	for _, x := range []struct {
		que string
		n   Nota
		ok  bool
	}{
		{"la buena", de(func(*Nota) {}), true}, {"no supera a nadie", de(func(n *Nota) { n.Mejora, n.Supera = 0, 0 }), true}, {"empeora", de(func(n *Nota) { n.Mejora, n.Supera, n.Empeora = 0, 0, true }), true},
		{"supera sin haber mejorado", de(func(n *Nota) { n.Mejora = 0 }), true}, {"mejora más de lo que supera", de(func(n *Nota) { n.Supera = n.Mejora - 1 }), false},
		{"la de la red no supera a nadie", de(func(n *Nota) { n.Aspirante = "" }), false}, {"empeora y mejora a la vez", de(func(n *Nota) { n.Empeora = true }), false},
		{"con respaldo", de(func(n *Nota) { n.Respaldo = 1 << 40 }), true}, {"un respaldo imposible", de(func(n *Nota) { n.Respaldo = -1 }), false},
		{"la de la red no lleva respaldo", de(func(n *Nota) { n.Aspirante, n.Supera, n.Respaldo = "", 0, 5 }), false},
		{"supera lo imposible", de(func(n *Nota) { n.Supera = MaxMejora + 1 }), false}, {"un nombre que no lo es", de(func(n *Nota) { n.Aspirante = "ella" }), false},
	} {
		_, err := Leer(x.n.Fichero())
		if (err == nil) != x.ok {
			t.Errorf("%s: %v", x.que, err)
		}
		if py == "" {
			continue
		}
		c := exec.Command(py, "-B", "-c", "import sys\nfrom premios.nota import leer\nprint(leer(sys.stdin.buffer.read()) is not None)")
		c.Dir, c.Stdin = "../../mejora", strings.NewReader(string(x.n.Fichero()))
		if b, err := c.CombinedOutput(); err != nil || strings.TrimSpace(string(b)) != map[bool]string{true: "True", false: "False"}[x.ok] {
			t.Errorf("para el otro programa, %s: %s %v", x.que, b, err)
		}
	}
	n := de(func(*Nota) {})
	if ClaveDe("", 7) != Clave(7) || ClaveDe(n.Aspirante, 7) == Clave(7) || ClaveDe(n.Aspirante, 7) != cadena.Version("rv1/nota/"+n.Aspirante, 7) {
		t.Error("la clave no es la que toca")
	}
	h, _ := hex.DecodeString(sobre.ID(n.Fichero()))
	r := deCadaUna{ahora: 950, a: map[[32]byte]cadena.Aprobacion{ClaveDe(n.Aspirante, 7): {SHA256: [32]byte(h), Cuando: 940}}}
	traer := func(context.Context, string, string) ([]byte, error) { return n.Fichero(), nil }
	red := perfil.Red{Contratos: perfil.Contratos{Liquidador: n.Red}}
	if a, _, err := DeLaSemana(t.Context(), red, r, traer, 7, 1000, n.Aspirante); err != nil || a == nil || a.Supera != 40_000 {
		t.Error("no encuentra la de una aspirante: ", a, err)
	}
	if a, _, err := DeLaSemana(t.Context(), red, r, traer, 7, 1000); err != nil || a != nil {
		t.Error("da la de una aspirante como si fuera la de la red: ", a, err)
	}
	r.a[Clave(7)] = r.a[ClaveDe(n.Aspirante, 7)] // aprobada con la clave de la red
	if a, _, err := DeLaSemana(t.Context(), red, r, traer, 7, 1000); err != nil || a != nil {
		t.Error("la nota de una aspirante vale como la de la red: ", a, err)
	}
}

// deCadaUna es un Registro con varias cosas aprobadas.
type deCadaUna struct {
	ahora int64
	a     map[[32]byte]cadena.Aprobacion
}

func (r deCadaUna) Ahora(context.Context) (int64, error) { return r.ahora, nil }
func (r deCadaUna) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	return r.a[que], nil
}

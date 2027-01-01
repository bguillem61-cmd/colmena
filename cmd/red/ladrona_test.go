package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/guarda"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

// A qué carrera de una IA que aspira se va depende de quién ha cobrado ya por enseñar. Sale de las cuentas pagadas que hay en este ordenador.
func TestQuienHaCobradoPorEnsenarSaleDeLasCuentasGuardadas(t *testing.T) {
	d := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	red := perfil.Red{}
	red.Perfil.Dia, red.Contratos.Liquidador = 1000, d(9)
	red.Contratos.Genesis = time.Now().Unix() - 20*red.Perfil.Epoca() - 10 // va por la semana 20
	datos := t.TempDir()
	pon := func(e int, texto string) {
		t.Helper()
		f := filepath.Join(guarda.Carpeta(datos, red.Contratos.Liquidador), fmt.Sprint(e)+".gz")
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, enlace.Comprimir([]byte(texto)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cobran := func(e, a, b int) string { // esas dos, por enseñar, y la 7, por otra cosa
		sha := func(c string) string { return strings.Repeat(c, 64) }
		return fmt.Sprintf("rv1/resumen e=%d red=%s u=10 uso=0 meta=9 ref=-\nn %s %s %s 4210 30 10\ne %s 10\ne %s 20\np %s 0 57 0\np %s 0 113 0\np %s 5 0 0\n", e, d(9), sha("a"), sha("b"), sha("c"), d(a), d(b), d(a), d(b), d(7))
	}
	pon(4, cobran(4, 1, 2)) // hace demasiado
	pon(5, cobran(5, 2, 3))
	pon(8, fmt.Sprintf("rv1/resumen e=8 red=%s u=1 uso=0 meta=9 ref=-\nn %s %s - 0 30 0\ne %s 30\np %s 0 17 0\n", d(9), strings.Repeat("a", 64), strings.Repeat("b", 64), d(8), d(6))) // enseñó la 8, ella sola, y no cobró
	pon(9, "esto no son unas cuentas")
	ve := conHistoria(datos, red)
	mira := func(que string, quiere ...int) {
		t.Helper()
		var l []string
		for _, n := range quiere {
			l = append(l, d(n))
		}
		if hay := slices.Sorted(maps.Keys(ve())); !slices.Equal(hay, l) {
			t.Errorf("%s: %v, y son %v", que, hay, l)
		}
	}
	mira("de lo guardado", 2, 3)
	pon(13, cobran(13, 4, 5)) // se acaba de pagar
	mira("con una semana más", 2, 3, 4, 5)
}

// Y de quién la presentó. Lo dicen las puertas, pero lo prueba una firma; y si no dicen todas lo mismo, lo que digan más.
func TestQuienPresentoUnaIA(t *testing.T) {
	ia, otra := falsa.IA("la que aspira"), falsa.IA("otra")
	red, ajena := perfil.Red{}, perfil.Red{}
	red.Contratos.Liquidador, ajena.Contratos.Liquidador = "0x"+strings.Repeat("Ab", 20), "0x"+strings.Repeat("cd", 20)
	puerta := func(quien string, red perfil.Red, a aspirantes.Aspirante, dice string) string {
		k := redfalsa.Clave(quien)
		p, err := aspirantes.Presentar(red, a, time.Now(), func(x string) (string, error) { return sobre.FirmarTexto(k, x) })
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			json.NewEncoder(w).Encode(aspirantes.Respuesta{Aspirantes: []aspirantes.EnLista{{ID: ia.ID(), Nombre: "x", Cuenta: dice, Sobre: p.Sobre}}})
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	de := func(quien string) string {
		return strings.ToLower(sobre.Dir(crypto.PubkeyToAddress(redfalsa.Clave(quien).PublicKey)))
	}
	ana := puerta("ana", red, ia, de("ana"))
	ladrona, miente := puerta("ladrona", red, ia, de("ladrona")), puerta("ladrona", red, ia, de("ana"))
	deOtraRed, deOtraIA := puerta("ladrona", ajena, ia, de("ladrona")), puerta("ladrona", red, otra, de("ladrona"))
	for _, x := range []struct {
		que     string
		puertas []string
		quiere  string
	}{
		{"lo dicen más", []string{ladrona, ana, ana}, de("ana")},
		{"cuenta la firma, no el nombre que pone la puerta", []string{miente}, de("ladrona")},
		{"firmas para otra red, o para otra IA", []string{deOtraRed, deOtraRed, deOtraIA, deOtraIA, ana}, de("ana")},
		{"no lo sabe ninguna", []string{deOtraIA}, ""},
	} {
		if q := quienPresento(t.Context(), red, enlace.NuevoHTTP(true), x.puertas, ia.ID()); q != x.quiere {
			t.Errorf("%s: %q, y es %q", x.que, q, x.quiere)
		}
	}
}

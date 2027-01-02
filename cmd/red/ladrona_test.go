package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/guarda"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// A qué carrera se va depende de quién enseñaba ya, y cuánto. Sale de las cuentas pagadas que hay en este ordenador, con la misma cuenta que hacen los puestos para elegir cuál se examina: la última semana de cada puesto y, mientras falten
// puestos por abrir la primera, la lista con la que nació la red.
func TestLaGenteConocidaSaleDeLasCuentasGuardadas(t *testing.T) {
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
	cobran := func(e, a, b, puesto int) string { // esas dos, por enseñar, y la 7, por otra cosa
		sha := func(c string) string { return strings.Repeat(c, 64) }
		return fmt.Sprintf("rv1/resumen e=%d red=%s u=10 uso=0 meta=9 ref=-\nn %s %s %s 4210 30 10 %d\ne %s 10\ne %s 20\np %s 0 57 0\np %s 0 113 0\np %s 5 0 0\n", e, d(9), sha("a"), sha("b"), sha("c"), puesto, d(a), d(b), d(a), d(b), d(7))
	}
	pon(2, cobran(2, 7, 8, 3)) // del mismo puesto que la 5: no cuenta
	pon(4, cobran(4, 1, 2, 1))
	pon(5, cobran(5, 2, 3, 3))
	pon(8, fmt.Sprintf("rv1/resumen e=8 red=%s u=1 uso=0 meta=9 ref=-\nn %s %s - 0 30 0 1\ne %s 30\np %s 0 17 0\n", d(9), strings.Repeat("a", 64), strings.Repeat("b", 64), d(8), d(6))) // enseñó la 8, ella sola, y no cobró
	pon(9, "esto no son unas cuentas")
	ve := conocidosDe(datos, red, nil)
	mira := func(que string, quiere map[int]int64) {
		t.Helper()
		l := map[common.Address]int64{}
		for n, x := range quiere {
			l[common.HexToAddress(d(n))] = x
		}
		if hay := ve(); !maps.Equal(hay, l) {
			t.Errorf("%s: %v, y son %v", que, hay, l)
		}
	}
	mira("de lo guardado, la media de la última de cada puesto", map[int]int64{1: 5, 2: 15, 3: 10})
	pon(13, cobran(13, 4, 5, 9))
	mira("con una semana más", map[int]int64{1: 3, 2: 10, 3: 6, 4: 3, 5: 6})
	pon(14, cobran(14, 6, 6, 2)) // los puestos no la cuentan hasta la semana que viene: puede no estar cerrada en todos
	mira("una demasiado nueva no cuenta", map[int]int64{1: 3, 2: 10, 3: 6, 4: 3, 5: 6})
	// Con la lista con la que nació: faltan seis puestos, y a la lista le quedan 32 semanas. La normal es 30: 30·6·32/(52·3) = 36,9 entre sus dos cuentas, 10 a 30.
	b, err := libro.EscribirInicial(map[string]int64{d(1): 10, d(10): 30})
	if err != nil {
		t.Fatal(err)
	}
	apagada, pedidas := true, 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if pedidas++; apagada {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	defer s.Close()
	red.Historia = sobre.ID(b)
	ve = conocidosDe(datos, red, func() []string { return []string{s.URL} })
	mira("si ninguna puerta da la lista, lo que hay", map[int]int64{1: 3, 2: 10, 3: 6, 4: 3, 5: 6})
	apagada = false
	ve = conocidosDe(datos, red, func() []string { return []string{s.URL} })
	for range 2 {
		mira("con la lista", map[int]int64{1: 3 + 10, 2: 10, 3: 6, 4: 3, 5: 6, 10: 28})
	}
	if pedidas != 2 {
		t.Errorf("ha pedido la lista %d veces", pedidas)
	}
}

// Mientras nadie haya cobrado por enseñar, la gente conocida es la lista con la que nació la red. Si aquí no se sabe si ha cobrado alguien, no se sabe de nadie: con la lista de hace meses se iría a otra carrera que los demás.
func TestLasPrimerasSemanasLaGenteConocidaEsLaDeLaLista(t *testing.T) {
	uno := redfalsa.Dir(redfalsa.Clave("uno"))
	b, err := libro.EscribirInicial(map[string]int64{sobre.Dir(uno): 500})
	if err != nil {
		t.Fatal(err)
	}
	pedidas := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { pedidas++; _, _ = w.Write(b) }))
	defer s.Close()
	puertas := func() []string { return []string{s.URL} }
	red := perfil.Red{Historia: sobre.ID(b)}
	red.Perfil.Dia, red.Contratos.Liquidador = 1000, "0x"+strings.Repeat("9", 40)
	en := func(semana int64) { red.Contratos.Genesis = time.Now().Unix() - semana*red.Perfil.Epoca() - 10 }
	en(3)
	ve := conocidosDe(t.TempDir(), red, puertas)
	for range 2 {
		if l := ve(); len(l) != 1 || l[uno] != 500 {
			t.Errorf("la semana 3: %v", l)
		}
	}
	if pedidas != 1 {
		t.Errorf("ha pedido la lista %d veces", pedidas)
	}
	en(8)
	datos := t.TempDir()
	if l := conocidosDe(datos, red, puertas)(); len(l) != 0 {
		t.Errorf("la semana 8, sin las cuentas de las dos primeras, dice %v", l)
	}
	for e := range 2 { // las dos pasaron sin que se pagara nada, y consta
		f := filepath.Join(guarda.Carpeta(datos, red.Contratos.Liquidador), fmt.Sprint(e)+".gz")
		if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o700), os.WriteFile(f, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if l := conocidosDe(datos, red, puertas)(); l[uno] != 500 {
		t.Errorf("la semana 8, y todavía no ha cobrado nadie: %v", l)
	}
	red.Historia = ""
	if l := conocidosDe(t.TempDir(), red, nil)(); len(l) != 0 {
		t.Errorf("una red que nace sin lista: %v", l)
	}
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

package aspirantes

import (
	"crypto/ecdsa"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

const dia = 24 * time.Hour

func deRed(liquidador string) (r perfil.Red) {
	r.Contratos.Liquidador, r.Perfil.Dia = liquidador, int64(dia/time.Second)
	return r
}

// otra es una aspirante distinta de las que trae el programa: con otro nombre ya es otra.
func otra(t *testing.T, i int) Aspirante {
	t.Helper()
	a := Dentro()[0]
	a.Nombre = fmt.Sprintf("Prueba %d", i)
	if b, err := Leer(a.Fichero()); err != nil || b.ID() == Dentro()[0].ID() {
		t.Fatal(err)
	}
	return a
}

func clave() *ecdsa.PrivateKey {
	k, err := crypto.GenerateKey()
	if err != nil {
		panic(err)
	}
	return k
}

func codigo(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Codigo
	}
	return fmt.Sprint(err)
}

func TestGuarda(t *testing.T) {
	ahora := time.UnixMilli(1_800_000_000_000)
	red := deRed("0x" + strings.Repeat("Ab", 20))
	usan := []string{}
	nueva := func(dir string) *Guarda {
		g := &Guarda{Red: red, Ahora: func() time.Time { return ahora }, Dir: dir, EnUso: func() []string { return usan }}
		if err := g.Abrir(); err != nil {
			t.Fatal(err)
		}
		return g
	}
	de := func(k *ecdsa.PrivateKey, a Aspirante, r perfil.Red) Presentacion {
		p, err := Presentar(r, a, ahora, func(s string) (string, error) { return sobre.FirmarTexto(k, s) })
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	dir := filepath.Join(t.TempDir(), "aspirantes")
	g, k := nueva(dir), clave()
	p := de(k, otra(t, 1), red)
	if n, err := g.Poner(p, "a"); !n || err != nil {
		t.Fatal(n, err)
	}
	if n, err := g.Poner(p, "a"); n || err != nil {
		t.Error("la misma otra vez no es nueva ni es un error", n, err)
	}
	if c := codigo(func() error { _, err := g.Poner(de(k, otra(t, 2), red), "b"); return err }()); c != "una_al_dia" {
		t.Error("dos de la misma cuenta el mismo día:", c)
	}

	// Lo que no vale.
	cambiada := p
	cambiada.Fichero = string(otra(t, 3).Fichero())
	sinFirma := de(clave(), otra(t, 4), red)
	sinFirma.Sobre.F = "0x" + strings.Repeat("00", 65)
	deDentro := de(clave(), Dentro()[1], red)
	ajena := de(clave(), otra(t, 5), deRed("0x"+strings.Repeat("cd", 20)))
	ahora = ahora.Add(time.Hour)
	delFuturo := de(clave(), otra(t, 6), red)
	ahora = ahora.Add(-time.Hour)
	for c, x := range map[string]Presentacion{"aspirante": cambiada, "mensaje": sinFirma, "dentro": deDentro, "otra_red": ajena, "hora": delFuturo, "tamano": {Fichero: strings.Repeat("x", MaxFichero+1)}} {
		if _, err := g.Poner(x, "c"); codigo(err) != c {
			t.Errorf("%s: %v", c, err)
		}
	}
	if l := g.Todas(); len(l) != 1 || l[0].Cuenta != sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) || l[0].Ms != ahora.UnixMilli() {
		t.Fatalf("%+v", l)
	}

	// Al volver a arrancar sigue ahí, aunque quien la presentó no vuelva. Lo estropeado no cuenta y no estorba.
	os.WriteFile(filepath.Join(dir, "x.json"), []byte("{"), 0o600)
	g = nueva(dir)
	id := otra(t, 1).ID()
	if b, hay := g.Fichero(id); !hay || sobre.ID(b) != id || len(g.Todas()) != 1 {
		t.Fatal("no la recuerda")
	}
	if _, hay := g.De(Dentro()[0].ID()); !hay {
		t.Error("no encuentra las que trae el programa")
	}

	// Sin nadie que le enseñe se olvida a los 28 días; con una carrera, no.
	usan = []string{id}
	ahora = ahora.Add(20 * dia)
	g.Poner(de(clave(), otra(t, 7), red), "d")
	usan = nil
	ahora = ahora.Add(20 * dia)
	g.Poner(de(clave(), otra(t, 8), red), "d")
	if _, hay := g.De(id); !hay || len(g.Todas()) != 3 {
		t.Error("olvida una a la que enseñaban hace veinte días", len(g.Todas()))
	}
	ahora = ahora.Add(9 * dia)
	g.Poner(de(clave(), otra(t, 9), red), "d")
	if _, hay := g.De(id); hay || len(g.Todas()) != 2 {
		t.Error("no la olvida, ni a la otra que nadie ha usado", len(g.Todas()))
	}
	if _, err := os.Stat(g.ruta(id)); !os.IsNotExist(err) {
		t.Error("deja su fichero en el disco")
	}
}

// Llenar la lista no echa a ninguna a la que alguien esté enseñando, y desde una misma red no se puede llenar.
func TestLlenarLaLista(t *testing.T) {
	ahora := time.UnixMilli(1_800_000_000_000)
	buena := otra(t, 0).ID()
	g := &Guarda{Red: deRed("0x" + strings.Repeat("ab", 20)), Ahora: func() time.Time { return ahora }, EnUso: func() []string { return []string{buena} }}
	g.Abrir()
	pon := func(i int, origen string) error {
		k := clave()
		p, err := Presentar(g.Red, otra(t, i), ahora, func(s string) (string, error) { return sobre.FirmarTexto(k, s) })
		if err == nil {
			_, err = g.Poner(p, origen)
		}
		return err
	}
	for i := range maxGuardadas + 5 {
		ahora = ahora.Add(time.Second)
		if err := pon(i, fmt.Sprint("red ", i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, hay := g.De(buena); !hay || len(g.Todas()) != maxGuardadas {
		t.Error("la primera, con gente, se ha perdido, o hay de más:", len(g.Todas()))
	}
	if _, hay := g.De(otra(t, 1).ID()); hay {
		t.Error("no ha quitado la más vieja de las que nadie usa")
	}
	g.m = map[string]*guardada{}
	for i := range porRed {
		if err := pon(i, "una sola"); err != nil {
			t.Fatal(err)
		}
	}
	if c := codigo(pon(99, "una sola")); c != "por_red" {
		t.Error("desde una sola red:", c)
	}
}

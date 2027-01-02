package claves

import (
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestNacenUnaVezYNoSeEnsenan(t *testing.T) {
	d := filepath.Join(t.TempDir(), "x")
	a, err := AbrirOCrear(d, []int{0, 3, 6})
	if err != nil {
		t.Fatal(err)
	}
	b, err := AbrirOCrear(d, []int{1}) // la segunda vez manda lo guardado
	if err != nil {
		t.Fatal(err)
	}
	pa, pb := a.Publicas("p"), b.Publicas("p")
	if pa.Puestos[0] != pb.Puestos[0] || len(pb.Puestos) != 3 || pa.ClaveX != pb.ClaveX || pa.Nodo != pb.Nodo {
		t.Fatal("las claves han cambiado al volver a abrir")
	}
	for _, x := range []string{pa.Servicio, pa.Puerta, pa.Nodo, pa.Arbitro, pa.Puestos[0], pa.Puestos[3]} {
		if len(x) != 42 || x != strings.ToLower(x) {
			t.Fatalf("dirección no canónica: %s", x)
		}
	}
	f, err := os.Stat(filepath.Join(d, "claves.json"))
	if err != nil || runtime.GOOS != "windows" && f.Mode().Perm() != 0o600 {
		t.Fatalf("permisos %v %v", f.Mode(), err)
	}
	if err := os.WriteFile(filepath.Join(d, "claves.json"), []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AbrirOCrear(d, nil); err == nil {
		t.Fatal("un fichero dañado debe avisar, no crear claves nuevas encima")
	}
}

func TestAnadirNuncaPisa(t *testing.T) {
	k := func() *ecdsa.PrivateKey {
		x, err := crypto.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	d := filepath.Join(t.TempDir(), "nuevo")
	uno, cuatro := k(), k()
	if err := Anadir(d, map[int]*ecdsa.PrivateKey{1: uno}); err != nil { // la carpeta no existía
		t.Fatal(err)
	}
	antes, err := Leer(d)
	if err != nil || len(antes.Puestos) != 1 || !antes.Puestos[1].Equal(uno) {
		t.Fatal(antes, err)
	}
	ruta := filepath.Join(d, "claves.json")
	if err := os.Chmod(ruta, 0o644); err != nil {
		t.Fatal(err)
	}
	// Otra vez la misma y una más: lo que había sigue, y nadie más puede leerlo aunque el fichero estuviera abierto a todos.
	if err := Anadir(d, map[int]*ecdsa.PrivateKey{1: uno, 4: cuatro}); err != nil {
		t.Fatal(err)
	}
	c, err := Leer(d)
	if err != nil || len(c.Puestos) != 2 || !c.Puestos[1].Equal(uno) || !c.Puestos[4].Equal(cuatro) || !c.Servicio.Equal(antes.Servicio) || !c.X.Equal(antes.X) {
		t.Fatal(c, err)
	}
	if runtime.GOOS != "windows" {
		for x, espera := range map[string]os.FileMode{ruta: 0o600, d: 0o700} {
			if i, err := os.Stat(x); err != nil || i.Mode().Perm() != espera {
				t.Errorf("%s: %v %v", x, i.Mode(), err)
			}
		}
	}
	if err := Anadir(d, map[int]*ecdsa.PrivateKey{4: k(), 7: k()}); err == nil || !strings.Contains(err.Error(), "ya hay otra llave para el puesto 5") {
		t.Fatal("ha pisado una llave:", err)
	}
	if c, err = Leer(d); err != nil || len(c.Puestos) != 2 || !c.Puestos[4].Equal(cuatro) {
		t.Fatal("si se niega no cambia nada:", err)
	}
	if l, _ := filepath.Glob(filepath.Join(d, ".claves-*")); len(l) != 0 {
		t.Error("quedan llaves en ficheros sueltos:", l)
	}
}

// Uno vacío, como lo dejaba la versión anterior al llenarse el disco, se rehace. Si tiene algo, aunque no se entienda, no se toca: pueden ser llaves.
func TestSoloRehaceElQueEstaVacioDeVerdad(t *testing.T) {
	for dentro, rehace := range map[string]bool{"": true, " ": false, `{"v":1,"servi`: false} {
		d := t.TempDir()
		ruta := filepath.Join(d, "claves.json")
		if err := os.WriteFile(ruta, []byte(dentro), 0o600); err != nil {
			t.Fatal(err)
		}
		k, err := AbrirOCrear(d, []int{4})
		if b, _ := os.ReadFile(ruta); rehace != (err == nil) || rehace && len(k.Puestos) != 1 || !rehace && string(b) != dentro {
			t.Errorf("con «%s» dentro: %v, y queda «%s»", dentro, err, b)
		}
		if l, _ := os.ReadDir(d); len(l) != 1 {
			t.Errorf("con «%s» dentro deja %v", dentro, l)
		}
	}
}

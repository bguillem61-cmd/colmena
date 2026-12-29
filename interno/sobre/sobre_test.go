package sobre

import (
	"strings"
	"testing"

	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestVector(t *testing.T) {
	k, _ := crypto.HexToECDSA(strings.Repeat("0", 63) + "1")
	s, err := CerrarBytes(k, "boleto", []byte(`{"v":1}`))
	if err != nil {
		t.Fatal(err)
	}
	const f = "0xaa81b98a58707aa0669fd740e80c7050cb33660421bef757c3640b9ffc8d9c7d1ec6a47d13402dc1ca538755a40ba38acd07f67742c923ce4697ab23f856ea241c"
	if s.F != f {
		t.Fatalf("firma %s", s.F)
	}
	a, err := Abrir(s, "boleto")
	if err != nil || Dir(a.Quien) != "0x7e5f4552091a69125d5dfcb7b8c2659029395bdf" {
		t.Fatalf("%v %s", err, Dir(a.Quien))
	}
	if _, err := Abrir(s, "recibo"); err == nil {
		t.Fatal("otro tipo no debe valer")
	}
	s2 := s
	s2.C = B64.EncodeToString([]byte(`{"v":2}`))
	b, err := Abrir(s2, "boleto")
	if err == nil && b.Quien == a.Quien {
		t.Fatal("un cuerpo cambiado no puede conservar al firmante")
	}
}

func TestCamposDesconocidosYMaleables(t *testing.T) {
	k, _ := crypto.GenerateKey()
	s, _ := CerrarBytes(k, tipos.TAcuse, []byte(`{"v":1,"red":"x","t":"recibo","id":"a","ms":5,"extra":1}`))
	var a tipos.Acuse
	if _, err := AbrirEn(s, tipos.TAcuse, &a); err == nil {
		t.Fatal("campo desconocido aceptado")
	}
	for _, f := range []string{"", "0x", "0x" + strings.Repeat("00", 65), "0x" + strings.Repeat("ff", 65), strings.Repeat("a", 132)} {
		if _, err := QuienFirmoTexto("hola", f); err == nil {
			t.Fatalf("firma imposible aceptada: %q", f)
		}
	}
}

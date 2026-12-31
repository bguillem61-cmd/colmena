package sobre

import (
	"runtime"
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

// Tres megas de ceros, que comprimidos son tres KB, no pueden pedir cientos de megas de memoria.
func TestUnCuerpoPequenoNoLlenaLaMemoria(t *testing.T) {
	una := func(f string) string { return `{"f":[` + f + `],"w":123456,"x":"eog"}` }
	fichas := strings.TrimSuffix(strings.Repeat("7,", 1024), ",")
	tarea := `{"j":0,"e":"mates/00001","r":[` + strings.TrimSuffix(strings.Repeat(una(fichas)+",", 15), ",") + `]}`
	entero := `{"v":1,"tareas":[` + strings.TrimSuffix(strings.Repeat(tarea+",", 64), ",") + `]}`
	vacias := `{"v":1,"tareas":[` + strings.TrimSuffix(strings.Repeat(`{"j":0,"e":"m","r":[`+strings.TrimSuffix(strings.Repeat(una("")+",", 256), ",")+`]},`, 64), ",") + `]}`
	ids := `{"finales":[` + strings.TrimSuffix(strings.Repeat(`"`+strings.Repeat("a", 64)+`",`, 200_000), ",") + `]}`
	for que, b := range map[string]string{"un trabajo de los más grandes": entero, "con muchas respuestas vacías": vacias, "una propuesta": ids} {
		if DeMas([]byte(b)) {
			t.Errorf("%s, de %d KB, no pasa", que, len(b)>>10)
		}
	}
	k, _ := crypto.HexToECDSA(strings.Repeat("0", 63) + "1")
	for _, x := range []string{"0,", "null,", "{},", `"",`} {
		b := []byte(`{"v":1,"tareas":[` + strings.Repeat(x, 2<<20/len(x)) + `0],"f":[1,2]}`)
		s, err := CerrarBytes(k, tipos.TRecibo, b)
		if err != nil {
			t.Fatal(err)
		}
		var antes, luego runtime.MemStats
		runtime.ReadMemStats(&antes)
		var r tipos.Recibo
		_, err = AbrirEn(s, tipos.TRecibo, &r)
		if runtime.ReadMemStats(&luego); err == nil || luego.TotalAlloc-antes.TotalAlloc > 24<<20 {
			t.Errorf("con %q: pide %d MB (%v)", x, (luego.TotalAlloc-antes.TotalAlloc)>>20, err)
		}
	}
}

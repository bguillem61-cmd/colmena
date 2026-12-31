package perfil

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func redDe(t *testing.T, nombre string, cambiar func(*Red)) (Red, error) {
	t.Helper()
	r := Red{V: 1, Perfil: Perfiles[nombre], Azar: "drand", CuentasEmpresa: []string{"0xEEEE000000000000000000000000000000000001"}}
	for i := range 9 {
		r.Puestos = append(r.Puestos, Puesto{Dir: fmt.Sprintf("0x%040d", i+1)})
	}
	cambiar(&r)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return Interpretar(b)
}

// La prueba cerrada crea en la cadena de verdad una moneda que se puede enviar y no caduca: no puede llamarse como la
// de ensayo, ni admitir a cualquiera. En una red pública, en cambio, no puede haber lista.
func TestLaPruebaCerradaNoSeConfundeConElEnsayo(t *testing.T) {
	n, s := Perfiles["ensayo-cerrado"].Moneda()
	if n != "PRUEBA CERRADA SIN VALOR" || s != "PRUEBA" || strings.Contains(n+s, "ENSAYO") {
		t.Fatalf("la moneda de la prueba cerrada se llama %q (%q)", n, s)
	}
	if n, s := Perfiles["ensayo-publico"].Moneda(); n != "ENSAYO SIN VALOR" || s != "ENSAYO" {
		t.Fatalf("la de ensayo se llama %q (%q)", n, s)
	}
	nuestra, ajena := "0xAbCd000000000000000000000000000000000002", "0x0000000000000000000000000000000000000099"
	lista := func(r *Red) { r.CuentasAdmitidas = []string{" " + nuestra} }
	r, err := redDe(t, "ensayo-cerrado", lista)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admite(nuestra) || !r.Admite(strings.ToLower(nuestra)) || !r.Admite(strings.ToLower(r.CuentasEmpresa[0])) || r.Admite(ajena) {
		t.Fatal("solo se admiten las cuentas de la lista y las del proyecto")
	}
	if r, err := redDe(t, "ensayo-cerrado", func(*Red) {}); err != nil || !r.Admite(ajena) {
		t.Fatal("sin lista se admite a cualquiera:", err)
	}
	for _, p := range []string{"ensayo-publico", "definitivo"} {
		if _, err := redDe(t, p, lista); err == nil {
			t.Errorf("%s: una red pública no puede tener lista de cuentas", p)
		}
		if _, err := redDe(t, p, func(*Red) {}); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := redDe(t, "ensayo-cerrado", func(r *Red) { r.CuentasAdmitidas = []string{"0x12"} }); err == nil {
		t.Error("una cuenta mal escrita debe avisar: si no, se quedaría fuera sin saberlo")
	}
}

// La red definitiva paga por enseñar, y dice qué carreras y con qué vocabulario se corrigen: sin eso no se puede abrir.
func TestLaDefinitivaPagaPorEnsenar(t *testing.T) {
	p := Perfiles["definitivo"]
	if p.Ensenar.Parte != 700 || len(p.Ensenar.Receta) != 64 || len(p.Ensenar.Vocabulario) != 64 || p.Ensenar.revisar(p) != nil {
		t.Errorf("%+v %v", p.Ensenar, p.Ensenar.revisar(p))
	}
	p.Ensenar.Receta = ""
	if p.Ensenar.revisar(p) == nil {
		t.Error("se puede abrir sin decir qué carreras se pagan")
	}
	for _, n := range []string{"local", "ensayo-cerrado", "ensayo-publico"} {
		if Perfiles[n].Ensenar != (Ensenar{}) {
			t.Errorf("en %s lo dice cada prueba", n)
		}
	}
}

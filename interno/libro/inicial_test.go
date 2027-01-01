package libro_test

import (
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Con la historia con la que nació la red se repasa y se cobra igual que con la de una época pagada, y en las cuentas pone de dónde ha salido.
func TestHistoriaInicial(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 4)
	desde, _ := e.r.Reglas.Turnos(e.e)
	for _, n := range nodos {
		o := e.pon(n.Recibo(desde, 1))
		x := e.r.Sorteado(o)
		for _, q := range e.repasan(o, nodos) {
			e.pon(e.r.Repaso(q.K, tipos.TDictamen, o, x.J, x.A, libro.Bien))
		}
	}
	de1 := e.cerrar()
	e.ref = &libro.Referencia{Inicial: true, Puntos: e.ref.Puntos}
	k := e.cerrar()
	if quiere := strings.Replace(string(de1.Resumen), " ref=1\n", " ref=h\n", 1); string(k.Resumen) != quiere || len(pagados(k)) == 0 {
		t.Fatalf("no son las mismas cuentas:\n%s\n%s", de1.Resumen, k.Resumen)
	}
	l, err := libro.LeerResumen(k.Resumen)
	if err != nil || !l.Inicial || l.Ref != -1 || l.Perdida || l.Repasos == 0 {
		t.Fatalf("%v %+v", err, l)
	}
	for _, mal := range []string{" ref=H\n", " ref=-h\n", " ref=h1\n", " ref=\n"} {
		if _, err := libro.LeerResumen([]byte(strings.Replace(string(k.Resumen), " ref=h\n", mal, 1))); err == nil {
			t.Errorf("se entiende%s", mal)
		}
	}
}

func TestFicheroDeLaHistoriaInicial(t *testing.T) {
	a, b := "0x"+strings.Repeat("a1", 20), "0x"+strings.Repeat("0b", 20)
	f, err := libro.EscribirInicial(map[string]int64{a: 5, b: 1 << 48})
	if quiere := `{"v":1,"puntos":{"` + b + `":281474976710656,"` + a + `":5}}`; err != nil || string(f) != quiere {
		t.Fatalf("%v %s", err, f)
	}
	r := nueva(t)
	r.Reglas.Red.Historia = sobre.ID(f)
	if r.Reglas.FaltaInicial() == nil {
		t.Fatal("no se echa en falta")
	}
	if _, err := r.Reglas.Cerrar(libro.Entrada{}); err == nil {
		t.Fatal("se hacen cuentas sin ella")
	}
	if err := r.Reglas.Empezar(f); err != nil || r.Reglas.FaltaInicial() != nil || len(r.Reglas.Inicial().Puntos) != 2 {
		t.Fatal(err)
	}
	for que, x := range map[string]string{
		"otro orden": `{"v":1,"puntos":{"` + a + `":5,"` + b + `":1}}`, "otra versión": `{"v":2,"puntos":{"` + a + `":5}}`, "nadie": `{"v":1,"puntos":{}}`, "sin puntos": `{"v":1,"puntos":{"` + a + `":0}}`,
		"en mayúsculas": `{"v":1,"puntos":{"0x` + strings.Repeat("A1", 20) + `":5}}`, "demasiados": `{"v":1,"puntos":{"` + a + `":281474976710657}}`, "algo más": `{"v":1,"puntos":{"` + a + `":5},"x":1}`, "otra cosa": `[]`,
	} {
		r.Reglas.Red.Historia = sobre.ID([]byte(x)) // aunque sea el de red.json
		if err := r.Reglas.Empezar([]byte(x)); err == nil {
			t.Errorf("vale con %s", que)
		}
	}
}

package libro

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"colmena/interno/perfil"
	"colmena/interno/tipos"
)

// Una carrera sigue desde lo aprendido tal como salió de entrenar, y el motor abre otro fichero con los mismos números: la ficha dice los dos. En la semana en que
// cambia el modelo vale partir de cualquiera de los que se usaron.
func TestDeDondeParteUnaCarrera(t *testing.T) {
	r := &Reglas{Red: perfil.Red{Perfil: perfil.Perfil{Dia: 86400, RondasTurno: 200}, Contratos: perfil.Contratos{Genesis: 1_800_000_000}}}
	sha := func(c string) string { return strings.Repeat(c, 64) }
	con := func(p *tipos.Parche) []*Trabajo { return []*Trabajo{{Manifiesto: tipos.Manifiesto{Parche: p}}} }
	r.vigencias.Store(&[]Vigencia{{Trabajos: con(nil)}})
	_, fin0 := r.Turnos(0)
	_, fin1 := r.Turnos(1)
	r.PonerVigencias([]Vigencia{{Desde: fin0 - 10, Trabajos: con(&tipos.Parche{Sha256: sha("A")})}, {Desde: fin1, Trabajos: con(&tipos.Parche{Sha256: sha("b"), Aprendido: sha("C")})}})
	for e, quiero := range [][]string{{"", sha("a")}, {sha("a")}, {sha("c")}, {sha("c")}} {
		if l := r.Parches(uint32(e)); !slices.Equal(l, quiero) {
			t.Errorf("en la semana %d: %v", e, l)
		}
	}
}

// La regla de cuánto se crea por enseñar, con sus esquinas.
func TestPorEnsenar(t *testing.T) {
	l := big.NewInt(1_000_000)
	for _, x := range []struct{ t, meta, mejora, sale int64 }{
		{0, 100, 10_000, 0}, {100, 100, 10_000, 1_000_000}, {1000, 100, 10_000, 1_000_000}, {100, 100, 50_000, 1_000_000}, // con diez puntos o más, todo
		{100, 100, 0, 250_000}, {100, 100, -7, 250_000}, {50, 100, 0, 125_000}, // sin mejora, la cuarta parte
		{100, 100, 5000, 625_000}, {1, 3, 1, 83_358}, // 1.000.000·1·10.003/120.000 = 83.358,3…
	} {
		if u := PorEnsenar(l, x.t, x.meta, x.mejora); u.Int64() != x.sale {
			t.Errorf("t=%d meta=%d mejora=%d: salen %s y tocan %d", x.t, x.meta, x.mejora, u, x.sale)
		}
	}
	if u := PorEnsenar(new(big.Int).Lsh(big.NewInt(1), 150), 1<<52, 1<<53, 10_000); u.Cmp(new(big.Int).Lsh(big.NewInt(1), 149)) != 0 {
		t.Error("con números enormes se pierde algo:", u)
	}
}

// Las líneas «n» y «e» solo se admiten escritas de una manera, y en su sitio.
func TestLeerLoEnsenado(t *testing.T) {
	d := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	sha := func(c string) string { return strings.Repeat(c, 64) }
	cab := func(u int) string { return fmt.Sprintf("rv1/resumen e=3 red=%s u=%d uso=0 meta=9 ref=-\n", d(9), u) }
	n := func(m, t, u int) string {
		return fmt.Sprintf("n %s %s %s %d %d %d 7\n", sha("a"), sha("b"), sha("c"), m, t, u)
	}
	bueno := cab(10) + n(4210, 30, 10) + "e " + d(1) + " 10\ne " + d(2) + " 20\np " + d(1) + " 0 57 0\np " + d(2) + " 0 113 0\n"
	r, err := LeerResumen([]byte(bueno))
	if err != nil {
		t.Fatal(err)
	}
	if x := r.Ensenado; x == nil || x.Carrera != sha("a") || x.Ultimo != sha("b") || x.Nota != sha("c") || x.Puesto != 7 || x.Mejora != 4210 || x.T != 30 || x.U.Int64() != 10 || len(x.Cuentas) != 2 || x.Cuentas[1].Unidades != 20 {
		t.Fatalf("lo enseñado no se lee bien: %+v", r.Ensenado)
	}
	if r.Minimo() || !r.SinPuntos() || r.Puntos != 0 || len(r.Referencia().Puntos) != 0 {
		t.Error("una semana en la que solo cobra quien enseña paga a alguien, pero no da a nadie el poder de repasar")
	}
	if r, err := LeerResumen([]byte(strings.Replace(bueno, " 10 7\n", " 10 -\n", 1))); err != nil || r.Ensenado.Puesto != 0 {
		t.Error("con nota vale una que no sea de ninguno de los nueve:", err)
	}
	if r, err := LeerResumen([]byte(strings.Replace(strings.Replace(bueno, sha("c")+" 4210", "- 0", 1), " 10 7\n", " 10 -\n", 1))); err != nil || r.Ensenado.Puesto != 0 {
		t.Error("y sin nota también: la pudo tomar otra mesa con los votos de casi nadie:", err)
	}
	nada := cab(1) + "n - - - 0 0 0 -\np " + d(7) + " 0 17 0\n"
	if r, err := LeerResumen([]byte(nada)); err != nil || !r.Minimo() || r.Ensenado == nil || r.Ensenado.Carrera != "" {
		t.Error("sin carrera que pagar y sin trabajo no cobra nadie:", err)
	}
	for que, malo := range map[string]string{
		"la suma de las cuentas no es el total": strings.Replace(bueno, " 30 10 ", " 31 10 ", 1),
		"una cuenta que enseña sin carrera":     cab(1) + "e " + d(1) + " 10\n",
		"dos carreras":                          cab(1) + n(0, 0, 0) + strings.Replace(n(0, 0, 0), sha("a"), sha("d"), 1),
		"mejora de más de diez puntos":          strings.Replace(bueno, " 4210 ", " 10001 ", 1),
		"mejora sin nota":                       strings.Replace(bueno, sha("c")+" 4210", "- 4210", 1),
		"mejora negativa":                       strings.Replace(bueno, " 4210 ", " -1 ", 1),
		"carrera sin último apunte":             strings.Replace(bueno, sha("b"), "-", 1),
		"monedas sin que nadie enseñe":          cab(5) + n(0, 0, 5),
		"una cuenta con cero":                   strings.Replace(bueno, " 20\n", " 0\n", 1),
		"las cuentas, desordenadas":             cab(10) + n(4210, 30, 10) + "e " + d(2) + " 20\ne " + d(1) + " 10\n",
		"la línea «n» después de los pagos":     cab(1) + "p " + d(7) + " 0 17 0\nn - - - 0 0 0 -\n",
		"un cero de más":                        strings.Replace(bueno, " 30 10 ", " 030 10 ", 1),
		"sin decir qué puesto la abrió":         strings.Replace(bueno, " 10 7\n", " 10\n", 1),
		"la abrió el puesto 0":                  strings.Replace(bueno, " 10 7\n", " 10 0\n", 1),
		"la abrió el puesto 10":                 strings.Replace(bueno, " 10 7\n", " 10 10\n", 1),
		"la abrió uno que no es un número":      strings.Replace(bueno, " 10 7\n", " 10 :\n", 1),
		"un puesto sin carrera":                 cab(1) + "n - - - 0 0 0 7\np " + d(7) + " 0 17 0\n",
	} {
		if malo == bueno {
			t.Fatal("la prueba no cambia nada:", que)
		}
		if _, err := LeerResumen([]byte(malo)); err == nil {
			t.Errorf("se admite: %s", que)
		}
	}
}

// La cola de unas cuentas conserva quién enseñó: es lo que queda cuando se borran los trabajos.
func TestLaColaGuardaLoEnsenado(t *testing.T) {
	d := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	var b strings.Builder
	fmt.Fprintf(&b, "rv1/resumen e=3 red=%s u=30 uso=0 meta=9 ref=-\n", d(9))
	for i := range 40 {
		fmt.Fprintf(&b, "r %064x %s %s 7 5\n", i+1, d(1), d(1))
	}
	fmt.Fprintf(&b, "c %s 5 0\nn %s %s - 0 30 10 4\ne %s 30\np %s 200 340 0\np %s 0 170 0\n", d(1), strings.Repeat("a", 64), strings.Repeat("b", 64), d(2), d(1), d(2))
	entero, err := LeerResumen([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	c := Cola([]byte(b.String()))
	if !EsCola(c) || len(c) > 1200 {
		t.Fatalf("la cola ocupa %d bytes", len(c))
	}
	r, err := LeerResumen(c)
	if err != nil {
		t.Fatal(err)
	}
	if r.Raiz() != entero.Raiz() || r.Ensenado == nil || r.Ensenado.T != 30 || r.Ensenado.Puesto != 4 || len(r.Ensenado.Cuentas) != 1 || r.Unidades.Int64() != 30 {
		t.Errorf("la cola no dice lo mismo que las cuentas enteras: %+v", r)
	}
}

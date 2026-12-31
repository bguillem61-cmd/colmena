package asiento

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// Cómo cobrar sin enseñar, quitarle a otros lo suyo o parar los pagos con una aspirante. Cada prueba es un intento que antes salía.

// Con cuentas nuevas y trabajo inventado se abre otra carrera de la misma aspirante, para examinarse y cobrar en lugar de la buena; y con una sola cuenta que sí enseñaba antes, tres aspirantes más, para llenar
// los sitios del examen.
func TestNadieSuplantaNiTapaALaBuena(t *testing.T) {
	ctx := t.Context()
	var ias []aspirantes.Aspirante
	for i := range 4 {
		ias = append(ias, falsa.IA(fmt.Sprint("la ", i)))
	}
	x, _, _, u := enLaSemana7(t, nil, nil, ias...)
	us := []string{u}
	pon := func(ia int, nombre string, hacen map[string]int) *falsa.Carrera {
		c, u := x.ponen(ias[ia], nombre, 7, hacen)
		us = append(us, u)
		return c
	}
	buena := pon(0, "la buena", map[string]int{"b": 50, "d": 250})
	pon(0, "la que la suplanta", map[string]int{"nueva 1": 100_000, "nueva 2": 100_000})
	for i := range 3 {
		pon(i+1, fmt.Sprint("inventada ", i), map[string]int{"nueva 3": 500_000, "a": 300})
	}
	x.todas(us...)
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	conf, _ := premios.LeerConf(buena.Conf)
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		a.ParaExaminarAspirantes(ctx, 7, hora)
		a.pasoAspirantes(ctx)
		l, err := a.ParaExaminarAspirantes(ctx, 7, hora)
		if err != nil || len(l) != 3 {
			t.Fatalf("puesto %d: %d, %v", i, len(l), err)
		}
		esta := false
		for _, y := range l {
			if y.Aspirante == conf.Aspirante {
				esta = y.Carrera == buena.ID && y.Respaldo == 50
			}
		}
		if !esta {
			t.Errorf("puesto %d: la buena no se examina, o se examina otra en su lugar: %+v", i, l)
		}
	}
}

// Quien lleva la carrera de una aspirante con nota la alarga después, con trabajo de cuentas suyas, y enseña a unos puestos un final y a otros otro. Y quien lleva la de otra parte su cadena en dos, para que
// a unos puestos les falten los registros de su nota. Los nueve hacen las mismas cuentas, cobran los de verdad, y sin esperar.
func TestEnsenarACadaPuestoOtraCosaNoParaElPago(t *testing.T) {
	una, dos := falsa.IA("una"), falsa.IA("dos")
	x, p, red, u0 := enLaSemana7(t, nil, nil, una, dos)
	hace := func(quien string, n int) falsa.Aporte {
		return falsa.Aporte{Quien: x.alumno(quien), Fichas: n, Por: x.alumno("quien repasa")}
	}
	sirve := func(c *falsa.Carrera) string {
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		return s.URL
	}
	// La mejor: las dos versiones tienen lo que se examina, y después cada una lo suyo.
	mejor := falsa.De(una, t.TempDir(), "la mejor", x.alumno("quien ataca"), "")
	mejor.Paso(x.ms(7, 0.3), false, []falsa.Aporte{hace("b", 50), hace("d", 250), hace("e", 80)})
	mejor.Paso(x.ms(7, 0.4), false, nil)
	examinado, mejor2 := mejor.Ultimo(), mejor.Rama(t.TempDir())
	mejor.Paso(x.ms(7, 0.5), true, []falsa.Aporte{hace("nueva 1", 1_000_000)})
	mejor2.Paso(x.ms(7, 0.5), true, []falsa.Aporte{hace("nueva 2", 2_000_000)})
	// La otra: a cuatro puestos no les llega nunca lo que se examinó.
	otra := falsa.De(dos, t.TempDir(), "la otra", x.alumno("quien ataca"), "")
	otra.Paso(x.ms(7, 0.3), false, []falsa.Aporte{hace("a", 500), hace("d", 500)})
	otra2 := otra.Rama(t.TempDir())
	otra.Paso(x.ms(7, 0.4), true, nil)
	otra2.Paso(x.ms(7, 0.45), true, nil)
	unos, otros := []string{u0, sirve(mejor), sirve(otra)}, []string{u0, sirve(mejor2), sirve(otra2)}
	for i := range x.mesas {
		if x.mesas[i] = unos; i%2 == 1 {
			x.mesas[i] = otros
		}
	}
	x.reloj.en(max(x.r.Reglas.FinEpoca(7)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, 7, red, 4000, 0, 0)
	x.aprobarNota(p, 7, mejor, 6500, 7200, 50, examinado)
	x.aprobarNota(p, 7, otra, 300, 300, 300)
	x.alCorte(7)
	x.alDia(7)
	x.madurar(7)
	x.hastaPagada(7, 60)
	r := x.iguales(7)
	if y := r.Aspirante; y == nil || y.Carrera != mejor.ID || y.T != 380 || len(y.Cuentas) != 3 {
		t.Fatalf("cobra %+v", y)
	}
	if x.reloj.ahora().Unix() >= x.as[0].esperoHasta(7) {
		t.Error("ha hecho esperar a la semana")
	}
}

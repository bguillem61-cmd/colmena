package libro_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/tipos"
)

// El orden de los puestos de una semana, con dos azares fijos: los mismos números que en mejora/premios/pruebas/test_turno.py y en el protocolo.
func TestElOrdenDeLosPuestosEnUnaSemana(t *testing.T) {
	var ab [32]byte
	for i := range ab {
		ab[i] = 0xab
	}
	for _, x := range []struct {
		azar   [32]byte
		quiero []int // los puestos, desde 1, del que va el primero al que va el último
	}{{[32]byte{}, []int{5, 9, 4, 1, 2, 8, 3, 7, 6}}, {ab, []int{5, 4, 6, 7, 3, 1, 9, 2, 8}}} {
		sale := make([]int, tipos.NumPuestos)
		for i, s := range libro.OrdenDeLaSemana(x.azar) {
			sale[s] = i + 1
		}
		if !slices.Equal(sale, x.quiero) {
			t.Errorf("sale %v, y es %v", sale, x.quiero)
		}
	}
	// A cada puesto le toca ir el primero más o menos lo mismo: una semana de cada nueve.
	z, primero := rand.New(rand.NewPCG(1, 2)), [tipos.NumPuestos]int{}
	const veces = 9000
	for range veces {
		var a [32]byte
		for i := range a {
			a[i] = byte(z.Uint32())
		}
		primero[slices.Index(slices.Collect(func(yield func(int) bool) {
			for _, s := range libro.OrdenDeLaSemana(a) {
				if !yield(s) {
					return
				}
			}
		}), 0)]++
	}
	for i, n := range primero {
		if n < 850 || n > 1150 {
			t.Errorf("el puesto %d va el primero %d de %d semanas", i+1, n, veces)
		}
	}
}

// Cuál va antes: con un DIA o más manda el sitio; con menos, lo que duró.
func TestQueCarreraVaAntes(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "turno"}).Reglas
	dia := 1000 * r.Red.Perfil.Dia
	de := func(id string, sitio int, dura int64) libro.Turno {
		return r.TurnoDe(id, sitio, false, 5000, 5000+dura)
	}
	fue := func(id string, sitio int, dura int64) libro.Turno { return r.TurnoDe(id, sitio, true, 5000, 5000+dura) } // quien la abrió ya no tenía el puesto al acabar
	for _, x := range []struct {
		que   string
		antes libro.Turno
		despu libro.Turno
	}{
		{"las dos duran un DIA: la del que va antes, aunque dure menos", de("b", 2, dia), de("a", 3, 6*dia)},
		{"por un milisegundo no llega: la que sí", de("b", 8, dia), de("a", 0, dia-1)},
		{"del mismo puesto, la que más dura", de("b", 4, 3*dia), de("a", 4, 2*dia)},
		{"del mismo puesto y lo mismo, la de identificador menor", de("a", 4, 2*dia), de("b", 4, 2*dia)},
		{"ninguna llega a un DIA: la que más dura", de("b", 8, dia/2), de("a", 0, dia/2-1)},
		{"y si duran lo mismo, la del que va antes", de("b", 1, dia/2), de("a", 2, dia/2)},
		{"y si son del mismo puesto, la de identificador menor", de("a", 1, dia/2), de("b", 1, dia/2)},
		{"una que dice que se abrió después de su último paso", de("b", 5, 0), de("a", 0, -1)},
		{"el puesto cambió de manos: la de quien lo tiene, aunque dure menos", de("b", 4, dia), fue("a", 4, 6*dia)},
		{"pero eso solo es entre las dos: la del puesto que va antes sigue yendo antes", fue("b", 3, dia), de("a", 4, 6*dia)},
		{"y si la de quien llega no dura un DIA, la otra", fue("b", 4, 6*dia), de("a", 4, dia-1)},
		{"si no lo duran, solo desempata", fue("b", 4, dia/2+1), de("a", 4, dia/2)},
		{"y desempata", de("b", 4, dia/2), fue("a", 4, dia/2)},
	} {
		if !x.antes.Antes(x.despu) || x.despu.Antes(x.antes) {
			t.Errorf("%s: %+v y %+v", x.que, x.antes, x.despu)
		}
	}
}

// Ataque: a una honrada que llegó a durar un DIA solo se la quita quien va antes que ella, escriba lo que escriba en las suyas. Y el malo no se lleva más semanas que las que le tocan: una, dos o tres de cada nueve.
func TestSoloSeLaQuitaQuienVaAntes(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "turno"}).Reglas
	z, dia := rand.New(rand.NewPCG(3, 4)), 1000*r.Red.Perfil.Dia
	desde, hasta := 1000*r.InicioEpoca(0), 1000*r.FinEpoca(0)
	for malos := 1; malos <= 3; malos++ {
		const semanas = 20_000
		suyas := 0
		for n := range semanas {
			var a [32]byte
			for i := range a {
				a[i] = byte(z.Uint32())
			}
			sitio, puestos := libro.OrdenDeLaSemana(a), z.Perm(tipos.NumPuestos)
			honrado := puestos[malos] // la abre el honrado que va antes: los demás honrados la siguen
			for _, i := range puestos[malos:] {
				if sitio[i] < sitio[honrado] {
					honrado = i
				}
			}
			abrio := desde + z.Int64N(hasta-desde-dia)
			buena := r.TurnoDe("m", sitio[honrado], false, abrio, abrio+dia+z.Int64N(hasta-abrio-dia))
			vale, delante := buena, false
			for _, i := range puestos[:malos] {
				delante = delante || sitio[i] < sitio[honrado]
				for range 1 + z.IntN(3) { // las que quiera: la que dura toda la semana, y otras de cualquier manera
					abre := []int64{desde - 1000*r.CortesiaCarreras(), desde + z.Int64N(hasta-desde)}[min(1, z.IntN(3))]
					if x := r.TurnoDe([]string{"a", "z"}[z.IntN(2)], sitio[i], false, abre, hasta-1); x.Antes(vale) {
						vale = x
					}
				}
			}
			if vale != buena {
				if suyas++; !delante {
					t.Fatalf("semana %d: el malo va detrás y se la lleva: %+v y %+v", n, vale, buena)
				}
			}
		}
		if p := float64(suyas) / semanas; p > float64(malos)/9+.01 {
			t.Errorf("con %d de nueve puestos se lleva el %.1f %% de las semanas", malos, 100*p)
		} else {
			t.Logf("con %d de nueve puestos se lleva el %.1f %% de las semanas", malos, 100*p)
		}
	}
}

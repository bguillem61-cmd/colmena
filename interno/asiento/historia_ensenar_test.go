package asiento

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

// De punta a punta, con los nueve puestos: por enseñar se cobró en las semanas 0 y 1, las dos con nota, y en la 8 cobra una aspirante. De cada cuenta cuenta la media de las dos, las cuentas dicen de cuáles sale, y desde fuera sale lo mismo.
func TestElRespaldoSaleDeVariasSemanas(t *testing.T) {
	una, p := falsa.IA("una"), &publicos{m: map[string][]byte{}}
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, una))
	x.conNotas(p)
	var us []string
	for e, fichas := range []int{100, 41} { // a 300 y b 100; después, a 123 y b 41
		c, u := x.carrera(fmt.Sprint("la de la semana ", e), x.r.Puestos[0], uint32(e), fichas)
		us = append(us, u)
		x.todas(us...)
		x.epoca(uint32(e), x.nodos(3))
		x.notaSinMejora(p, uint32(e), c)
	}
	for e := range uint32(2) {
		x.madurar(e)
		x.hastaPagada(e, 60)
	}
	red, u0 := x.carrera("de la red", x.r.Puestos[1], 8, 60)
	mejor, u1 := x.ponen(una, "la mejor", 8, map[string]int{"a": 1000, "b": 50, "d": 250})
	x.todas(u0, u1)
	x.reloj.en(max(x.r.Reglas.FinEpoca(8)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, 8, red, 4000, 0, 0)
	x.aprobarNota(p, 8, mejor, 6500, 7200, 261)
	x.alCorte(8)
	x.alDia(8)
	x.madurar(8)
	x.hastaPagada(8, 60)
	quiero := []libro.Ensena{{Cuenta: x.dir("a"), Unidades: 211}, {Cuenta: x.dir("b"), Unidades: 50}} // de a, la media de 300 y 123; de b, lo que hizo, que es menos que la suya, 70
	slices.SortFunc(quiero, func(a, b libro.Ensena) int { return a.Cuenta.Cmp(b.Cuenta) })
	if y := x.iguales(8).Aspirante; y == nil || y.Carrera != mejor.ID || y.Semana != 1 || y.Semanas != 2 || y.R != 261 || !slices.Equal(y.Cuentas, quiero) {
		t.Fatalf("%+v", y)
	}
	x.igualDesdeFuera(p, 8)
}

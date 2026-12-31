package libro_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
)

// Olvidar las altas viejas no cambia nada de las semanas que quedan: ni las que entran en sus cuentas ni la que vale en cada turno.
func TestOlvidarAltasViejas(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{})
	z := rand.New(rand.NewPCG(1, 2))
	total := 0
	for vez := range 50 {
		a, b := libro.NuevasAltas(), libro.NuevasAltas()
		_, fin := r.Reglas.Turnos(5)
		for i := range 1 + z.IntN(6) {
			n := r.Nodo(fmt.Sprint(vez, i))
			for range z.IntN(12) {
				o := r.Leer(n.Alta(z.Uint64N(fin), 1+z.IntN(5)))
				a.Poner(o)
				b.Poner(o)
			}
		}
		e := uint32(z.IntN(5))
		desde, _ := r.Reglas.Turnos(e)
		antes := b.Cuantas()
		quita := b.Olvidar(desde)
		total += quita
		if b.Cuantas() != antes-quita || a.Cuantas() != antes || b.Olvidar(desde) != 0 || len(a.Nodos()) != len(b.Nodos()) {
			t.Fatalf("había %d, quita %d y quedan %d", antes, quita, b.Cuantas())
		}
		for x := e; x < 6; x++ {
			if fmt.Sprint(r.Reglas.DeEpoca(a, x)) != fmt.Sprint(r.Reglas.DeEpoca(b, x)) {
				t.Fatalf("olvidando lo de antes de la época %d cambian las altas de la %d", e, x)
			}
		}
		for turno := desde; turno < fin; turno++ {
			for _, n := range a.Nodos() {
				if a.En(n, turno) != b.En(n, turno) {
					t.Fatalf("cambia el alta que vale en el turno %d", turno)
				}
			}
		}
	}
	if total == 0 {
		t.Fatal("no ha olvidado ninguna")
	}
}

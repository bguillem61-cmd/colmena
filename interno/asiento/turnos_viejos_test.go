package asiento

import (
	"slices"
	"testing"
)

// Preguntar por los repasos de turnos que ya se cerraron no da ningún trabajo: no le sirven a nadie, y los pide quien quiera, por cualquier puerta y de mil turnos distintos.
func TestLosTurnosCerradosNoDanTrabajo(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(5)
	desde, hasta := b.r.Reglas.Turnos(e)
	g, a := b.r.Reglas, b.as[3]
	b.sinArbitro(desde, nodos, 2)
	tocan := 0
	for _, n := range nodos { // mientras se puede repasar, se dice a quién le toca
		l, err := a.Repasos(t.Context(), desde, n.Dir())
		if err != nil {
			t.Fatal(err)
		}
		tocan += len(l)
	}
	if tocan == 0 {
		t.Fatal("no le toca repasar a nadie: la prueba no prueba nada")
	}
	for x := desde + 1; x < hasta; x++ {
		b.sinArbitro(x, nodos, 1)
	}
	b.reloj.en(max(g.LimiteDictamen(hasta-1)+1, b.reloj.ahora().Unix()), 0)
	a.repasos = &tablas{}
	for x := desde; x < hasta; x++ {
		if l, err := a.Repasos(t.Context(), x, nodos[0].Dir()); err != nil || len(l) > 0 {
			t.Fatalf("turno %d: %d repasos, %v", x, len(l), err)
		}
	}
	a.repasos.mu.Lock()
	defer a.repasos.mu.Unlock()
	if len(a.repasos.m) > 0 {
		t.Errorf("ha rehecho las listas de %d turnos cerrados: %v", len(a.repasos.m), slices.Sorted(func(si func(uint64) bool) {
			for x := range a.repasos.m {
				if !si(x) {
					return
				}
			}
		}))
	}
}

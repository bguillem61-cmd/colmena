package guarda

import (
	"testing"
	"time"
)

// Con los días de verdad, un ordenador que se enciende un rato por la tarde también tiene que llegar a guardar las cuentas de todos. Después, sin prisa y cada uno a su hora.
func TestSeGuardaAlPocoDeEncender(t *testing.T) {
	distintas := map[time.Duration]bool{}
	for range 500 {
		if d := Espera(86400, 0); d < 5*time.Minute || d > 15*time.Minute {
			t.Fatal("al encender espera ", d)
		} else {
			distintas[d] = true
		}
		if d := Espera(86400, 1); d < 3*time.Hour || d > 9*time.Hour {
			t.Fatal("después espera ", d)
		}
		for vuelta := range 2 { // en las redes de prueba, como siempre
			if d := Espera(48, vuelta); d < 24*time.Second || d > 72*time.Second {
				t.Fatal("con un DIA de 48 segundos espera ", d)
			}
		}
	}
	if len(distintas) < 100 {
		t.Error("todos los ordenadores preguntarían a la vez")
	}
}

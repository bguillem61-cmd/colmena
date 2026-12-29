package sorteo

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func dirN(i int) common.Address { return common.BytesToAddress([]byte{byte(i >> 8), byte(i), 7}) }

func azN(i int) (a [32]byte) { a[0], a[1], a[2] = byte(i), byte(i>>8), byte(i>>16); return a }

// Quien inventa una parte del recibo se descubre tantas veces como puntos pretende cobrar de más.
func TestQuePesaPorPuntos(t *testing.T) {
	p := []int64{0, 100, 300, 0}
	var n [4]int
	const N = 40000
	for i := range N {
		n[Que(azN(i), "r", p)]++
	}
	for i, x := range p {
		espero := float64(N) * float64(PesoBase+x) / 432
		if d := float64(n[i]) - espero; d > 400 || d < -400 {
			t.Fatalf("intento %d: sale %d veces y debían ser unas %.0f", i, n[i], espero)
		}
	}
	if Que(azN(1), "r", nil) != -1 {
		t.Fatal("un recibo sin intentos no se repasa")
	}
}

// Partirse en mil cuentas no da más repasos; ni la cuenta del recibo ni una repetida salen.
func TestElegidosPorHistoria(t *testing.T) {
	h := map[common.Address]int64{dirN(1): 5000, dirN(2): 3000, dirN(3): 1000, dirN(9): 0}
	for i := 100; i < 1100; i++ { // mil cuentas con un punto cada una: 10 % entre todas
		h[dirN(i)] = 1
	}
	H := NuevaHistoria(h)
	if H.Tiene(dirN(9)) || !H.Tiene(dirN(3)) {
		t.Fatal("la historia no guarda a quien debe")
	}
	nodos := func(c common.Address) []common.Address {
		if c == dirN(3) {
			return nil // no está encendido
		}
		return []common.Address{c}
	}
	falsos, total := 0, 0
	for i := range 20000 {
		r := Elegidos(azN(i), fmt.Sprintf("%064x", i), dirN(1), H, nodos)
		if len(r) != MaxRevisores {
			t.Fatalf("salen %d", len(r))
		}
		for k, n := range r {
			if n == dirN(1) || n == dirN(3) || k > 0 && (n == r[0] || k == 2 && n == r[1]) {
				t.Fatalf("no podía salir %s en %v", n, r)
			}
		}
		total++
		if r[0] != dirN(2) {
			falsos++
		}
	}
	// Entre los que pueden salir hay 3000 puntos de uno y 1000 de mil: el primero es de las mil el 25 % de las veces.
	if q := float64(falsos) / float64(total); q < .23 || q > .27 {
		t.Fatalf("las mil cuentas salen primeras el %.1f %% de las veces", 100*q)
	}
	if Elegidos(azN(1), "x", dirN(1), nil, nodos) != nil || Elegidos(azN(1), "x", dirN(1), NuevaHistoria(nil), nodos) != nil {
		t.Fatal("sin historia no hay repasadores")
	}
}

// Valores fijos: el segundo calculador, en otro lenguaje, tiene que dar lo mismo.
func TestVectoresDeHistoria(t *testing.T) {
	h := NuevaHistoria(map[common.Address]int64{dirN(1): 7, dirN(2): 11, dirN(3): 13, dirN(4): 17})
	id := fmt.Sprintf("%064x", 77)
	r := Elegidos(azN(5), id, dirN(2), h, func(c common.Address) []common.Address {
		if c == dirN(1) {
			return []common.Address{c}
		}
		return []common.Address{c, common.BytesToAddress(append([]byte{1}, c[17:]...))}
	})
	s := fmt.Sprintf("que=%d", Que(azN(5), id, []int64{3, 0, 250, 41}))
	for _, x := range r {
		s += " " + strings.ToLower(x.Hex())
	}
	const vale = "que=2 0x0000000000000000000000000000000001000307 0x0000000000000000000000000000000000000107 0x0000000000000000000000000000000001000407"
	if s != vale {
		t.Fatalf("\n  sale  %s\n  debía %s", s, vale)
	}
}

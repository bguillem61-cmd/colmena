package libro

import (
	"math/big"
	"math/rand"
	"testing"
)

func TestReparto(t *testing.T) {
	g := rand.New(rand.NewSource(3))
	for range 2000 {
		n := 1 + g.Intn(20)
		p := make([]*big.Int, n)
		s := new(big.Int)
		for i := range p {
			p[i] = big.NewInt(int64(g.Intn(1000)))
			s.Add(s, p[i])
		}
		if s.Sign() == 0 {
			continue
		}
		total := new(big.Int).Rand(g, big.NewInt(1<<60))
		suma := new(big.Int)
		for i, x := range repartir(total, n, func(i int) *big.Int { return p[i] }) {
			suma.Add(suma, x)
			if p[i].Sign() == 0 && x.Sign() != 0 {
				t.Fatal("quien no tiene puntos no cobra ni lo que sobra")
			}
		}
		if suma.Cmp(total) != 0 {
			t.Fatalf("se reparte %s de %s", suma, total)
		}
	}
}

package cadena

import (
	"context"
	"math/big"
	"testing"
)

// Lo que se creó en cada época es lo mismo en los contratos y en Memoria, también cuando se salta alguna, y entre todas suman todo lo creado.
func TestCreado(t *testing.T) {
	p := perfilPrueba
	p.Dia = 1000
	d := nuevoDuelo(t, p, 3)
	ctx := context.Background()
	pagadas, saltadas := 0, 0
	for i := 0; pagadas < 3 || saltadas == 0; i++ {
		if i == 400 {
			t.Fatalf("la prueba no sirve: %d pagadas y %d saltadas", pagadas, saltadas)
		}
		d.paso()
		prox, err := d.mem.ProximaEpoca(ctx)
		debe(t, err)
		pagadas = len(d.mem.n.epocas)
		saltadas = int(prox) - pagadas
	}
	prox, err := d.mem.ProximaEpoca(ctx)
	debe(t, err)
	suma := new(big.Int)
	for e := range prox + 2 {
		a, err := d.m.c.Creado(ctx, e)
		debe(t, err)
		b, err := d.mem.Creado(ctx, e)
		debe(t, err)
		igual(t, "creado", a, b)
		raiz, err := d.mem.Raiz(ctx, e)
		debe(t, err)
		if (raiz != [32]byte{}) != (a.Sign() > 0) {
			t.Fatalf("época %d: raíz %x, creado %s", e, raiz, a)
		}
		suma.Add(suma, a)
	}
	m, err := d.mem.Moneda(ctx)
	debe(t, err)
	igual(t, "la suma", suma.Mul(suma, big.NewInt(20)), m.Creadas)
	t.Logf("%d pagadas y %d saltadas", pagadas, saltadas)
}

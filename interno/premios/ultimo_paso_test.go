package premios_test

import (
	"crypto/ecdsa"
	"maps"
	"testing"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Lo que entra en el último paso no llega a sortearse, así que nadie puede repasarlo: no se paga hasta que otro paso trae el azar de su sorteo, se ve que no le tocaba y pasan dos más, que es lo que se
// tarda en echar a quien le toca y ha inventado.
func TestLoDelUltimoPasoNoSePaga(t *testing.T) {
	a, b, mesa := redfalsa.Clave("una"), redfalsa.Clave("otra"), redfalsa.Clave("mesa")
	dir := func(k *ecdsa.PrivateKey) common.Address { return crypto.PubkeyToAddress(k.PublicKey) }
	c := falsa.Nueva(t.TempDir(), "x", mesa, "")
	c.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}, {Quien: b, Fichas: 10, Por: a}})
	c.Paso(2000, false, []falsa.Aporte{{Quien: a, Fichas: 20}, {Quien: b, Fichas: 30}})
	mira := func(que string, quiero map[common.Address]int64) {
		t.Helper()
		r, err := premios.Abrir(c.Dir, "")
		if err != nil {
			t.Fatal(err)
		}
		u, err := r.Unidades(0, 1<<60, func(string) bool { return false }, func(common.Address) bool { return true })
		if err != nil || !maps.Equal(u, quiero) {
			t.Errorf("%s: cobran %v, y es %v (%v)", que, u, quiero, err)
		}
	}
	mira("sin el sorteo del último paso", map[common.Address]int64{dir(a): 10, dir(b): 10})
	c.Paso(3000, false, nil)
	mira("con él, y no les toca", map[common.Address]int64{dir(a): 10, dir(b): 10})
	c.Paso(4000, false, nil)
	mira("un paso después", map[common.Address]int64{dir(a): 10, dir(b): 10})
	c.Paso(5000, true, nil)
	mira("dos pasos después", map[common.Address]int64{dir(a): 30, dir(b): 40})
}

//go:build pruebas

package puerta

import (
	"context"
	"math/big"
	"net/netip"
	"testing"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"

	"github.com/ethereum/go-ethereum/common"
)

// vacias es una cadena en la que solo tiene monedas una cuenta.
type vacias struct {
	*inagotable
	con common.Address
}

func (v vacias) Saldo(_ context.Context, d common.Address) (*big.Int, error) {
	if d == v.con {
		return monedas(10), nil
	}
	return new(big.Int), nil
}

// Firmar una recarga sin tener monedas no cuesta nada, y con claves recién inventadas se pueden firmar las que se quiera. No gastan ninguna comisión: no pueden acabar con las que esta puerta entrega al día.
func TestLasRecargasSinMonedasNoGastanLasDelDia(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), func(c *Config) { c.Red.Perfil.Nombre = "ensayo-publico" })
	rica := common.HexToAddress("0x9999")
	cad := vacias{&inagotable{hubo: map[common.Address]int{}}, rica}
	g := nuevasRecargas(x.p, ConfigRecargas{Cadena: cad, Comision: func(context.Context) (*big.Int, error) { return big.NewInt(1e18), nil }})
	recarga := func(de common.Address, red netip.Prefix) *enlace.Fallo {
		e := cartera.Envio{Autorizacion: cadena.Autorizacion{De: de, Valor: monedas(1), Desde: 1, Hasta: 1500}}
		h, _, mal := g.apuntar(e, red)
		if mal != nil {
			return mal
		}
		g.entregar(context.Background(), e, h, red)
		return h.mal
	}
	origen := func(i int) netip.Prefix {
		return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24)
	}
	raros := map[string]int{}
	for i := range recargasPorDia + 60 { // desde doce redes
		if mal := recarga(common.BigToAddress(big.NewInt(int64(i+1))), origen(i%12)); mal != nil {
			raros[mal.Codigo]++
		}
	}
	if raros["sin_saldo"] != 12*recargasPorRed {
		t.Fatalf("han contestado %v", raros)
	}
	if mal := recarga(rica, origen(200)); mal != nil {
		t.Fatalf("quien tiene monedas ya no puede recargar hoy: %v", mal)
	}
	if mal := recarga(common.HexToAddress("0x8888"), origen(3)); mal == nil || mal.Codigo != "espera" {
		t.Fatalf("a una sola red se le siguen leyendo saldos sin parar: %v", mal)
	}
}

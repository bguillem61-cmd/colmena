package cadena

import (
	"context"
	"errors"
	"math/big"
	"os"
	"testing"
	"time"

	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
)

// Solo lecturas en la red de verdad. No se ejecuta sola: RED_VIVA=1 go test -run RedViva -v
func TestRedViva(t *testing.T) {
	if os.Getenv("RED_VIVA") == "" {
		t.Skip("pon RED_VIVA=1 para probar con la red de verdad (solo lee)")
	}
	rpc := []string{"https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com", "https://arbitrum.drpc.org"}
	ctx, fin := context.WithTimeout(context.Background(), 90*time.Second)
	defer fin()
	g, err := nuevoGrupo(rpc, CadenaArbitrum)
	debe(t, err)
	for range 5 {
		t0 := time.Now()
		b, err := g.ultimo(ctx)
		debe(t, err)
		t.Logf("bloque %d, hora %d (%d s de diferencia con este reloj), tarifa %s wei, en %s", b.numero, b.hora, time.Now().Unix()-b.hora, b.base, time.Since(t0).Round(time.Millisecond))
		t0 = time.Now()
		// Un contrato muy usado de esa red, el de ETH envuelto: solo sirve para tener algo que leer.
		k, err := g.codigo(ctx, b.numero, common.HexToAddress("0x82aF49447D8a07e3bd95BD0d56f35241523fBab1"))
		debe(t, err)
		n, err := g.ver(ctx, b.numero, common.Address{}, common.HexToAddress("0x82aF49447D8a07e3bd95BD0d56f35241523fBab1"), common.FromHex("0x18160ddd"))
		debe(t, err)
		if len(k) == 0 || new(big.Int).SetBytes(n).Sign() == 0 {
			t.Fatal("sin código o sin total")
		}
		t.Logf("código y total por mayoría en %s", time.Since(t0).Round(time.Millisecond))
		time.Sleep(1100 * time.Millisecond)
	}
	for _, p := range g.estado() {
		t.Logf("%+v", p)
	}
	// Una llamada que el contrato rechaza se distingue de un fallo de la red.
	b, err := g.ultimo(ctx)
	debe(t, err)
	_, err = g.ver(ctx, b.numero, common.Address{0xa1}, common.HexToAddress("0x82aF49447D8a07e3bd95BD0d56f35241523fBab1"),
		common.FromHex("0xa9059cbb000000000000000000000000000000000000000000000000000000000000dead0000000000000000000000000000000000000000000000000000000000000001"))
	if _, si := EsRechazo(err); !si {
		t.Fatalf("debía ser un rechazo: %v", err)
	}
	t.Log("rechazo:", err)

	// Cuánto costaría de verdad crear los contratos, con una cartera vacía inventada ahora. No se envía nada.
	k, _ := clave(t)
	_, emp := clave(t)
	cfg := ConfigDespliegue{Perfil: perfil.Perfiles["ensayo-publico"], RPC: rpc, Clave: k, Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: emp}
	for i := range cfg.Asientos {
		_, cfg.Asientos[i] = clave(t)
	}
	e, err := EstimarDespliegue(ctx, cfg)
	var sin *ErrSinComision
	if !errors.As(err, &sin) {
		t.Fatalf("una cartera vacía no puede desplegar: %v", err)
	}
	t.Logf("gas %d, previsto %s, como mucho %s", e.Gas, Ether(e.Previsto), Ether(e.Maximo))
	t.Log(err)
}

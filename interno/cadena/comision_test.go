package cadena

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"testing"
	"time"

	"colmena/interno/simulacro"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"

	"os"
	"path/filepath"
	"strings"
)

func TestRepartirComision(t *testing.T) {
	ctx := context.Background()
	url := anvil(t)
	g, err := nuevoGrupo([]string{url}, 42161)
	debe(t, err)
	g.frescor = 0
	saldo := func(a common.Address) *big.Int {
		t.Helper()
		n, err := g.saldoComision(ctx, a)
		debe(t, err)
		return n
	}
	hasta := big.NewInt(500_000_000_000_000) // 0,0005 ETH
	poner := func(a common.Address, porCiento int64) {
		n := new(big.Int).Mul(hasta, big.NewInt(porCiento))
		_, err := pedir(url, "anvil_setBalance", a, "0x"+n.Quo(n, big.NewInt(100)).Text(16))
		debe(t, err)
	}
	_, vacia := clave(t)
	_, casi := clave(t)
	_, justa := clave(t)
	_, sobra := clave(t)
	poner(casi, 79)
	poner(justa, 80)
	poner(sobra, 300)
	lista := []common.Address{vacia, casi, vacia, justa, sobra, casi}
	paga := pagador(t, url)

	p, err := PlanearComision(ctx, []string{url}, 42161, crypto.PubkeyToAddress(paga.PublicKey), lista, hasta)
	debe(t, err)
	if len(p.Rellenos) != 4 || p.Rellenos[0].Manda.Cmp(hasta) != 0 || p.Rellenos[2].Manda.Sign() != 0 || p.Rellenos[3].Manda.Sign() != 0 {
		t.Fatalf("plan: %+v", p)
	}
	igual(t, "planear no envía nada", saldo(vacia), new(big.Int))

	// Quien paga no llega para todos: no se manda nada a nadie.
	pobre, dir := clave(t)
	_, err = pedir(url, "anvil_setBalance", dir, "0x"+new(big.Int).Add(hasta, big.NewInt(1)).Text(16))
	debe(t, err)
	var sin *ErrSinComision
	if l, err := RepartirComision(ctx, []string{url}, 42161, pobre, lista, hasta); !errors.As(err, &sin) || len(l) != 0 {
		t.Fatalf("%v %v", l, err)
	}
	igual(t, "nada enviado", saldo(vacia), new(big.Int))

	antes := saldo(crypto.PubkeyToAddress(paga.PublicKey))
	l, err := RepartirComision(ctx, []string{url}, 42161, paga, lista, hasta)
	debe(t, err)
	if len(l) != 2 || !l[0].Bien || !l[1].Bien {
		t.Fatalf("debían ser dos envíos: %+v", l)
	}
	igual(t, "vacía", saldo(vacia), hasta)
	igual(t, "casi", saldo(casi), hasta)
	igual(t, "justa", saldo(justa), new(big.Int).Quo(new(big.Int).Mul(hasta, big.NewInt(80)), big.NewInt(100)))
	igual(t, "sobra", saldo(sobra), new(big.Int).Mul(hasta, big.NewInt(3)))
	gastado := new(big.Int).Sub(antes, saldo(crypto.PubkeyToAddress(paga.PublicKey)))
	debia := new(big.Int).Add(p.Total, new(big.Int).Add(l[0].Coste(), l[1].Coste()))
	igual(t, "gastado", gastado, debia)

	// Repetir no vuelve a mandar.
	if l, err := RepartirComision(ctx, []string{url}, 42161, paga, lista, hasta); err != nil || len(l) != 0 {
		t.Fatalf("%v %v", l, err)
	}
	for nombre, f := range map[string]func() error{
		"vacía": func() error {
			_, err := RepartirComision(ctx, []string{url}, 42161, paga, []common.Address{{}}, hasta)
			return err
		},
		"a sí": func() error {
			_, err := RepartirComision(ctx, []string{url}, 42161, pobre, []common.Address{dir}, hasta)
			return err
		},
		"nadie": func() error { _, err := RepartirComision(ctx, []string{url}, 42161, paga, nil, hasta); return err },
		"cero": func() error {
			_, err := RepartirComision(ctx, []string{url}, 42161, paga, lista, new(big.Int))
			return err
		},
		"sin pagar": func() error { _, err := RepartirComision(ctx, []string{url}, 42161, nil, lista, hasta); return err },
		"cadena":    func() error { _, err := RepartirComision(ctx, []string{url}, 1, paga, lista, hasta); return err },
	} {
		if err := f(); err == nil {
			t.Errorf("se ha aceptado: %s", nombre)
		} else {
			t.Logf("%s: %v", nombre, err)
		}
	}
}

// El servidor puede romper a propósito su acceso a la cadena: con uno que miente todo sigue igual, sin
// ninguno se dice claramente, y al terminar el simulacro se recupera solo.
func TestSimulacro(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	verdad := todasLasLecturas(t, m.c, m.empresa)
	a, b := nuevoEspejo(t, m.url, nil), nuevoEspejo(t, m.url, nil)
	m.red.RPC = []string{m.url, a.url(), b.url()}

	ruta := filepath.Join(t.TempDir(), "averia")
	av := simulacro.Nueva(ruta)
	EnvolverTransporte = func(rt http.RoundTripper) http.RoundTripper {
		return av.Cadena(rt, strings.TrimPrefix(m.url, "http://"))
	}
	defer func() { EnvolverTransporte = nil }()
	romper := func(tipo string) {
		debe(t, os.WriteFile(ruta, []byte(simulacro.Texto(tipo, time.Now().Unix()+600)), 0o600))
		time.Sleep(600 * time.Millisecond) // el simulacro mira el fichero cada medio segundo
	}
	romper(simulacro.CadenaMentirosa)
	c := m.abrir(m.servicio) // también al arrancar en mitad de un simulacro
	if r := todasLasLecturas(t, c, m.empresa); r["Moneda"] != verdad["Moneda"] || r["Asientos"] != verdad["Asientos"] || r["Presupuesto"] != verdad["Presupuesto"] {
		t.Fatalf("el simulacro ha cambiado algo: %v", r)
	}
	if e := c.Puntos()[0]; !e.Apartado {
		t.Fatalf("no se ha descubierto al que miente: %+v", e)
	}
	tx, err := c.mandar(context.Background(), cBoveda, "anotar")
	bien(t, tx, err)

	romper(simulacro.SinCadena)
	_, err = c.Pendiente(context.Background())
	esperaError(t, err, ErrNadieResponde)

	romper("")
	debe(t, os.Remove(ruta))
	for _, p := range c.g.puntos { // como si ya hubiera pasado el tiempo que están apartados
		p.mu.Lock()
		p.hasta = time.Time{}
		p.mu.Unlock()
	}
	for range 3 {
		_, err = c.Pendiente(context.Background())
		debe(t, err)
	}
	if e := c.Puntos()[0]; e.Motivo == motivoOtraCadena {
		t.Fatalf("sigue apartado por el simulacro: %+v", e)
	}
}

// Un puesto sin ETH recibe lo justo de la cartera de servicio y ya puede dar señales de vida.
func TestRellenarComisionDeUnPuesto(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx, hasta := context.Background(), big.NewInt(1_000_000_000_000_000)
	silla := m.abrir(m.sillas[4])
	var sin *ErrSinComision
	if _, err := silla.Presente(ctx); !errors.As(err, &sin) {
		t.Fatalf("sin ETH no puede enviar: %v", err)
	}
	quien, _ := silla.Paga()
	tx, err := m.c.RellenarComision(ctx, quien, hasta)
	bien(t, tx, err)
	s, err := m.c.SaldoComision(ctx, quien)
	debe(t, err)
	igual(t, "saldo del puesto", s, hasta)
	if tx, err := m.c.RellenarComision(ctx, quien, hasta); tx != "" || err != nil {
		t.Fatalf("ya tenía bastante: %q %v", tx, err)
	}
	m.pasar(5)
	antes, err := m.c.Asientos(ctx)
	debe(t, err)
	tx, err = silla.Presente(ctx)
	bien(t, tx, err)
	despues, err := m.c.Asientos(ctx)
	debe(t, err)
	if despues[4].Vivo <= antes[4].Vivo {
		t.Fatal("no se ha renovado")
	}
	if _, err := m.abrir(nil).RellenarComision(ctx, quien, hasta); !errors.Is(err, ErrSoloLectura) {
		t.Fatal(err)
	}
}

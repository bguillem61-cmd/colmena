package cadena

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"colmena/interno/merkle"

	"github.com/ethereum/go-ethereum/common"
)

// Un árbol con dos cuentas imposibles (la dirección vacía y una que pide más que el bote): se paga a
// todas las demás y se dice exactamente cuáles no.
func TestCobrosConHojasImposibles(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx := context.Background()
	u := PresupuestoDe(cero, 0)
	bote := new(big.Int).Mul(u, big.NewInt(17))
	parte := new(big.Int).Quo(bote, big.NewInt(100))
	_, avara := clave(t)
	var l []merkle.Pago
	for range 20 {
		_, a := clave(t)
		l = append(l, merkle.Pago{Epoca: 0, Cuenta: a, Nuevas: parte, Uso: cero})
	}
	l = append(l, merkle.Pago{Epoca: 0, Cuenta: common.Address{}, Nuevas: parte, Uso: cero}, merkle.Pago{Epoca: 0, Cuenta: avara, Nuevas: bote, Uso: cero})
	l[3], l[20], l[11], l[21] = l[20], l[3], l[21], l[11] // en medio de la lista
	arbol, err := merkle.Nuevo(l)
	debe(t, err)
	var cobros []Cobro
	for _, p := range l {
		x, err := arbol.Prueba(p.Cuenta)
		debe(t, err)
		cobros = append(cobros, Cobro{p, x})
	}
	mem, err := MemoriaDe(m.red, m.empresa)
	debe(t, err)
	hora := m.red.Contratos.Genesis + 37*m.red.Perfil.Dia
	m.ir(hora)
	debe(t, mem.PonerHora(hora))
	i := Informe{Epoca: 0, U: u, Uso: cero, Raiz: arbol.Raiz()}
	for nombre, c := range map[string]Cadena{"contratos": m.c, "memoria": mem} {
		r, err := c.ResumenInforme(ctx, i)
		debe(t, err)
		tx, err := c.Publicar(ctx, i, firmas(t, m.sillas, r, seis...))
		bien(t, tx, err)
		if c == Cadena(mem) {
			debe(t, mem.Avanzar(3*m.red.Perfil.Dia))
		} else {
			m.pasar(3 * m.red.Perfil.Dia)
		}
		tx, err = c.Finalizar(ctx)
		bien(t, tx, err)

		antes := uint64(0)
		if c == Cadena(m.c) {
			antes, err = m.c.em.numero(ctx)
			debe(t, err)
		}
		tx, err = c.Cobrar(ctx, cobros)
		var malos *ErrCobros
		if tx == "" || !errors.As(err, &malos) || len(malos.Malos) != 2 {
			t.Fatalf("%s: %q %v", nombre, tx, err)
		}
		t.Logf("%s: %v", nombre, err)
		vistos := map[common.Address]bool{}
		for _, x := range malos.Malos {
			vistos[x.Cobro.Pago.Cuenta] = true
			if _, si := EsRechazo(x.Causa); !si {
				t.Errorf("%s: sin motivo: %v", nombre, x.Causa)
			}
		}
		if !vistos[common.Address{}] || !vistos[avara] {
			t.Fatalf("%s: se ha señalado a otras: %v", nombre, vistos)
		}
		for _, p := range l {
			s, err := c.Saldo(ctx, p.Cuenta)
			debe(t, err)
			debia := p.Nuevas
			if vistos[p.Cuenta] {
				debia = cero
			}
			igual(t, nombre+": saldo de "+p.Cuenta.Hex(), s, debia)
		}
		if c == Cadena(m.c) {
			n, err := m.c.em.numero(ctx)
			debe(t, err)
			t.Logf("pagado en %d transacciones; las que fallaban no se han llegado a enviar", n-antes)
		}
		// Repetir la misma lista solo vuelve a señalar a las dos.
		if tx, err := c.Cobrar(ctx, cobros); tx != "" || !errors.As(err, &malos) || len(malos.Malos) != 2 {
			t.Fatalf("%s: repetir: %q %v", nombre, tx, err)
		}
	}
	// Una época que todavía no está pagada tampoco estropea nada.
	otra := cobros[0]
	otra.Pago.Epoca = 9
	if _, err := m.c.Cobrar(ctx, []Cobro{otra}); !errors.Is(err, ErrEpocaSinPagar) {
		t.Fatal(err)
	}
}

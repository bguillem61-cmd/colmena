package cadena

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"math/big"
	"slices"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// El relevo por mayoría contra los contratos de verdad: firmas de varias cuentas, en dos entregas, y lo que no se admite.
func TestRelevo(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	dia, lib := m.red.Perfil.Dia, m.c.Direccion(cLiquidador)
	type persona struct {
		k *ecdsa.PrivateKey
		a common.Address
	}
	var l []persona
	for range 5 {
		k, a := clave(t)
		l = append(l, persona{k, a})
	}
	slices.SortFunc(l, func(a, b persona) int { return a.a.Cmp(b.a) })
	var cuentas []common.Address
	for _, p := range l {
		cuentas = append(cuentas, p.a)
	}
	cobros := m.publicarYFinalizar(0, big.NewInt(1000), cero, cuentas...)
	tx, err := m.c.Cobrar(ctx, cobros[1:]) // la primera hoja se queda sin cobrar
	bien(t, tx, err)
	sin := cobros[0].Pago.Cuenta
	g, err := m.c.Ganado(ctx, cuentas...)
	debe(t, err)
	for i, a := range cuentas {
		if a == sin != (g[i].Sign() == 0) {
			t.Fatalf("lo ganado por %s es %s", a.Hex(), g[i])
		}
	}
	k, err := m.c.Moneda(ctx)
	debe(t, err)
	if x := MitadGanada(k.Creadas); x.Int64() != 17*1000/2 {
		t.Fatalf("la mitad es %s", x)
	}

	firmar := func(r Relevo, quienes ...int) (f []Apoyo) {
		t.Helper()
		h, err := m.c.ResumenRelevo(ctx, r)
		debe(t, err)
		for _, i := range quienes {
			b, err := FirmarResumen(l[i].k, h)
			debe(t, err)
			f = append(f, Apoyo{l[i].a, b})
		}
		return f
	}
	r := Relevo{Caduca: m.red.Contratos.Genesis + 366*dia}
	for i := range r.Nuevos {
		r.Nuevos[i] = m.c.lector(t, i)
	}
	r.Nuevos[2], r.Nuevos[7] = l[0].a, l[4].a
	tx, err = m.c.Relevar(ctx, r, firmar(r, 0, 1, 2, 3, 4))
	esperaRechazo(t, err, "DemasiadoPronto")
	m.ir(m.red.Contratos.Genesis + DiasSinRelevo*dia)

	largo := r
	largo.Caduca = m.hora() + DiasFirmaRelevo*dia + 1000
	esperaRechazo(t, m.c.ProbarRelevo(ctx, largo, firmar(largo, 0)), "PlazoExcesivo")
	desorden := firmar(r, 1, 0)
	esperaRechazo(t, m.c.ProbarRelevo(ctx, r, desorden), "CuentasDesordenadas")
	ajena := firmar(r, 0, 1)
	ajena[0].Firma = ajena[1].Firma
	esperaRechazo(t, m.c.ProbarRelevo(ctx, r, ajena), "FirmaInvalida")

	// Dos entregas de la misma cuenta. La segunda, solo con direcciones mayores.
	h, err := m.c.ResumenRelevo(ctx, r)
	debe(t, err)
	tx, err = m.c.Relevar(ctx, r, firmar(r, 0, 1))
	bien(t, tx, err)
	yo, _ := m.c.Paga()
	suma, ultima, err := m.c.Entregado(ctx, h, yo)
	debe(t, err)
	if ultima != l[1].a || suma.Cmp(new(big.Int).Add(g[0], g[1])) != 0 {
		t.Fatalf("lleva %s hasta %s", suma, ultima.Hex())
	}
	_, err = m.c.Relevar(ctx, r, firmar(r, 1, 2))
	esperaRechazo(t, err, "CuentasDesordenadas")
	tx, err = m.c.Relevar(ctx, r, firmar(r, 2, 3, 4))
	bien(t, tx, err)
	s, err := m.c.Asientos(ctx)
	debe(t, err)
	for i, a := range s {
		if a.Quien != r.Nuevos[i] || !a.Merito || a.Hasta != a.Vivo+365*dia {
			t.Fatalf("silla %d: %+v", i, a)
		}
	}
	c, err := m.c.Cambios(ctx)
	debe(t, err)
	if len(c) != 18 {
		t.Fatalf("%d cambios de silla", len(c))
	}

	// Lo firmado antes ya no vale, y lo dice antes de firmar.
	if n, err := m.c.Relevos(ctx); err != nil || n != 1 {
		t.Fatalf("%d relevos (%v)", n, err)
	}
	_, err = m.c.ResumenRelevo(ctx, r)
	esperaError(t, err, ErrRelevoViejo)
	if _, err := ResumenDeRelevo(1, lib, Relevo{Caduca: 1 << 40}); err == nil {
		t.Fatal("ha admitido una fecha que no cabe")
	}
	if _, err := m.c.Relevar(ctx, r, make([]Apoyo, FirmasPorEntrega+1)); err == nil {
		t.Fatal("ha admitido más firmas de las que caben")
	}
	// Una entrega llena cabe en una transacción de Arbitrum.
	lleno := make([]Apoyo, FirmasPorEntrega)
	for i := range lleno {
		lleno[i].Firma = bytes.Repeat([]byte{0xff}, 65)
	}
	a, f := separar(lleno)
	d, err := empaquetar(cLiquidador, "relevar", r.abi(), a, f)
	debe(t, err)
	if len(d) > 90_000 {
		t.Fatalf("una entrega llena ocupa %d bytes", len(d))
	}
}

// lector dice quién ocupa ahora una silla.
func (c *Cliente) lector(t *testing.T, i int) common.Address {
	t.Helper()
	l, err := c.Asientos(context.Background())
	debe(t, err)
	return l[i].Quien
}

// Quién ha dicho que acepta un puesto, según el propio contrato.
func TestHaAceptado(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	k, a := clave(t)
	dinero(t, m.url, a)
	mira := func(quien common.Address, debe_ bool) {
		t.Helper()
		if si, sabe, err := m.c.HaAceptado(ctx, quien); err != nil || !sabe || si != debe_ {
			t.Fatalf("%t %t %v", si, sabe, err)
		}
	}
	mira(a, false)
	mira(crypto.PubkeyToAddress(m.sillas[4].PublicKey), true) // ya tiene uno
	tx, err := m.abrir(k).Presente(ctx)
	bien(t, tx, err)
	mira(a, true)
	m.pasar(60*m.red.Perfil.Dia + 10)
	mira(a, false)
}

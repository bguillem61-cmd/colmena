package cadena

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"math/big"
	"slices"
	"strings"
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
	g, piden, err := m.c.Pesos(ctx, cuentas...)
	debe(t, err)
	for i, a := range cuentas {
		if x := g[i]; a == sin != (x.Ganado.Sign() == 0) || a == sin != (x.Semanas == 0) || a == sin == x.Suma(piden) {
			t.Fatalf("%s pesa %+v y se piden %d semanas", a.Hex(), x, piden)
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
	r := Relevo{Caduca: m.red.Contratos.Genesis + (DiasSinRelevo+1)*dia}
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
	if ultima != l[1].a || suma.Cmp(new(big.Int).Add(g[0].Ganado, g[1].Ganado)) != 0 {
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

// Solo suma quien ha cobrado las semanas que pide el contrato, y el programa lo calcula igual: con diez pagadas piden seis, y si la red
// lleva parada más de 240 DIA, una.
func TestPesosConPocasSemanas(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	dia := m.red.Perfil.Dia
	ka, ana := clave(t)
	kb, berto := clave(t)
	for e := uint32(63); e < 73; e++ { // Ana cobra las seis últimas antes del DIA 548; Berto, cinco
		cuentas := []common.Address{{0xaa}}
		if e >= 67 {
			cuentas = append(cuentas, ana)
		}
		if e >= 68 {
			cuentas = append(cuentas, berto)
		}
		tx, err := m.c.Cobrar(ctx, m.publicarYFinalizar(e, big.NewInt(1000), cero, cuentas...))
		bien(t, tx, err)
	}
	p, piden, err := m.c.Pesos(ctx, ana, berto)
	debe(t, err)
	if piden != 6 || p[0].Semanas != 6 || !p[0].Suma(piden) || p[1].Semanas != 5 || p[1].Suma(piden) || p[1].Ganado.Sign() == 0 {
		t.Fatalf("piden %d semanas y pesan %+v", piden, p)
	}
	m.ir(m.red.Contratos.Genesis + DiasSinRelevo*dia)
	r := Relevo{Caduca: m.hora() + dia}
	h, err := m.c.ResumenRelevo(ctx, r)
	debe(t, err)
	fa, err := FirmarResumen(ka, h)
	debe(t, err)
	fb, err := FirmarResumen(kb, h)
	debe(t, err)
	l := []Apoyo{{ana, fa}, {berto, fb}}
	slices.SortFunc(l, func(a, b Apoyo) int { return a.Cuenta.Cmp(b.Cuenta) })
	tx, err := m.c.Relevar(ctx, r, l)
	bien(t, tx, err)
	yo, _ := m.c.Paga()
	suma, ultima, err := m.c.Entregado(ctx, h, yo)
	debe(t, err)
	if suma.Cmp(p[0].Ganado) != 0 || ultima != l[1].Cuenta {
		t.Fatalf("el contrato suma %s hasta %s, y Ana ha ganado %s", suma, ultima.Hex(), p[0].Ganado)
	}
	// La semana 73 sigue sin pagar: 240 DIA después de que empezara todavía piden seis, y un segundo más tarde, una.
	parada := m.red.Contratos.Genesis + (73*7+240)*dia
	for _, x := range []struct {
		t    int64
		debe uint32
	}{{parada, 6}, {parada + 1, 1}} {
		m.ir(x.t)
		if p, piden, err = m.c.Pesos(ctx, ana, berto); err != nil || piden != x.debe || !p[0].Suma(piden) || p[1].Suma(piden) != (x.debe == 1) {
			t.Fatalf("a los %d segundos piden %d (%v)", x.t-parada, piden, err)
		}
	}
}

// Una cuenta que es un contrato dice ella si una firma vale. Lo que no es un contrato, o contesta otra cosa, no.
func TestFirmaDeContrato(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	h := [32]byte{1, 2, 3}
	exigente, otraCosa, muda := common.HexToAddress("0x1111"), common.HexToAddress("0x2222"), common.HexToAddress("0x3333")
	for quien, codigo := range map[common.Address]string{
		// Contesta que sí solo si la firma mide 65 bytes y empieza por 0x11; si no, falla sin decir nada.
		exigente: "0x6044356041146064355f1a601114166015575f5ffd5b7f1626ba7e" + strings.Repeat("00", 28) + "5f5260205ff3",
		otraCosa: "0x60015f5260205ff3", // contesta 1
		muda:     "0x00",               // no contesta nada
	} {
		_, err := pedir(m.url, "anvil_setCode", quien, codigo)
		debe(t, err)
	}
	m.pasar(1)
	buena, mala := bytes.Repeat([]byte{0x11}, 65), bytes.Repeat([]byte{0x22}, 65)
	for _, x := range []struct {
		quien common.Address
		firma []byte
		debe  bool
	}{{exigente, buena, true}, {exigente, mala, false}, {exigente, buena[:64], false}, {otraCosa, buena, false}, {muda, buena, false}, {common.HexToAddress("0x4444"), buena, false}} {
		if vale, err := m.c.FirmaDeContrato(ctx, x.quien, h, x.firma); err != nil || vale != x.debe {
			t.Fatalf("%s con %x…: %v (%v)", x.quien.Hex(), x.firma[:2], vale, err)
		}
	}
}

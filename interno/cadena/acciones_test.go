package cadena

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// aprobar es una acción que aprueba algo en el Registro. Cada nombre es una cosa distinta.
func (m *mundo) aprobar(nombre string, caduca int64) Accion {
	return Accion{Destino: m.c.Direccion(cRegistro), Valor: new(big.Int), Sal: crypto.Keccak256Hash([]byte("sal " + nombre)), Caduca: caduca,
		Datos: DatosDeAprobar(crypto.Keccak256Hash([]byte(nombre)), [32]byte{7}, "https://ejemplo.invalid/"+nombre)}
}

func (m *mundo) firmarAccion(a Accion, quienes ...int) [9][]byte {
	m.t.Helper()
	r, err := m.c.ResumenAccion(context.Background(), a)
	debe(m.t, err)
	return firmas(m.t, m.sillas, r, quienes...)
}

// comoVa dice cómo va ahora una acción según la cadena. Vacío = no está anunciada.
func (m *mundo) comoVa(a Accion) (x Anuncio, estado string) {
	m.t.Helper()
	id, err := IDDeAccion(a)
	debe(m.t, err)
	l, err := m.c.Acciones(context.Background(), 0)
	debe(m.t, err)
	for _, x := range l {
		if x.ID == id {
			return x, x.Estado(m.hora(), m.red.Perfil.Dia)
		}
	}
	return x, ""
}

// Lo que admite el contrato y lo que no, con las palabras que verá quien envía.
func TestAnunciarUnaAccion(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	dia := m.red.Perfil.Dia
	a := m.aprobar("uno", m.hora()+2*dia)
	debe(t, m.c.SePuedeAnunciar(ctx, a))
	debe(t, m.c.ProbarAccion(ctx, a))
	buenas := m.firmarAccion(a, seis...)
	manda := func(a Accion, f [9][]byte) error { _, err := m.c.Programar(ctx, a, f); return err }

	cinco := buenas
	cinco[5] = nil
	esperaRechazo(t, manda(a, cinco), "FaltanFirmas")
	repetida := cinco
	repetida[6] = buenas[0] // la misma firma no cuenta por dos puestos
	esperaRechazo(t, manda(a, repetida), "FirmaInvalida")
	ajena, _ := clave(t)
	r, err := m.c.ResumenAccion(ctx, a)
	debe(t, err)
	extrana := cinco
	extrana[5], err = FirmarResumen(ajena, r)
	debe(t, err)
	esperaRechazo(t, manda(a, extrana), "FirmaInvalida")
	for nombre, b := range map[string]Accion{
		"otros datos":       {a.Destino, a.Valor, m.aprobar("dos", 0).Datos, a.Sal, a.Firme, a.Caduca},
		"otra caducidad":    {a.Destino, a.Valor, a.Datos, a.Sal, a.Firme, a.Caduca + 100*dia},
		"otra sal":          {a.Destino, a.Valor, a.Datos, [32]byte{1}, a.Firme, a.Caduca},
		"otro destino":      {m.c.Direccion(cMoneda), a.Valor, a.Datos, a.Sal, a.Firme, a.Caduca},
		"con dinero dentro": {a.Destino, big.NewInt(1), a.Datos, a.Sal, a.Firme, a.Caduca},
	} {
		if err := manda(b, buenas); err == nil {
			t.Fatalf("%s: han valido las firmas de otra acción", nombre)
		} else {
			esperaRechazo(t, err, "FirmaInvalida")
		}
	}
	if x, e := m.comoVa(a); e != "" {
		t.Fatalf("%s %+v", e, x)
	}

	bien(t, "sí", manda(a, buenas))
	x, e := m.comoVa(a)
	if e != AccionEspera || !x.EnPie(m.hora(), dia) || x.Cuando != m.hora()+DiasAviso*dia {
		t.Fatalf("%s %+v", e, x)
	}
	if tx, err := m.c.Programar(ctx, a, buenas); tx != "" || err != nil {
		t.Fatal("anunciarla otra vez no es un fallo ni gasta nada:", tx, err)
	}
	esperaRechazo(t, m.c.SePuedeAnunciar(ctx, a), "SalUsada")
	if _, err := m.c.HacerAccion(ctx, a); err == nil {
		t.Fatal("se ha hecho antes de tiempo")
	}
	m.ir(x.Cuando - 1)
	if _, e := m.comoVa(a); e != AccionEspera {
		t.Fatal(e)
	}
	m.ir(x.Cuando)
	if _, e := m.comoVa(a); e != AccionLista {
		t.Fatal(e)
	}
	tx, err := m.c.HacerAccion(ctx, a)
	bien(t, tx, err)
	if x, e := m.comoVa(a); e != AccionHecha || x.EnPie(m.hora(), dia) {
		t.Fatalf("%s %+v", e, x)
	}
	if tx, err := m.c.HacerAccion(ctx, a); tx != "" || err != nil {
		t.Fatal(tx, err)
	}
	if p, err := m.c.Aprobado(ctx, crypto.Keccak256Hash([]byte("uno"))); err != nil || p.SHA256 != [32]byte{7} || p.Cuando < x.Cuando {
		t.Fatalf("%+v %v", p, err)
	}
	// Aprobar otra vez lo mismo: el contrato no deja, y se sabe antes de firmar.
	esperaRechazo(t, m.c.ProbarAccion(ctx, m.aprobar("uno", m.hora()+dia)), "YaAprobado")
	b := m.aprobar("tarde", m.hora()-1)
	esperaRechazo(t, m.c.SePuedeAnunciar(ctx, b), "FirmasCaducadas")
	esperaRechazo(t, manda(b, m.firmarAccion(b, seis...)), "FirmasCaducadas")
}

func TestVetarUnaAccion(t *testing.T) {
	m, ctx := nuevoMundo(t, perfilPrueba), context.Background()
	dia := m.red.Perfil.Dia
	a := m.aprobar("mala", m.hora()+dia)
	firme := a
	firme.Sal, firme.Firme = [32]byte{2}, true
	esperaRechazo(t, m.c.SePuedeAnunciar(ctx, firme), "SinVetoPrevio")
	tx, err := m.c.Programar(ctx, a, m.firmarAccion(a, seis...))
	bien(t, tx, err)
	id, err := IDDeAccion(a)
	debe(t, err)
	veto := func(quienes ...int) [9][]byte {
		return firmas(t, m.sillas, ResumenDeVeto(m.red.CadenaID, m.c.Direccion(cLiquidador), id), quienes...)
	}
	_, err = m.c.VetarAccion(ctx, id, veto(6, 7))
	esperaRechazo(t, err, "FaltanFirmas")
	tx, err = m.c.VetarAccion(ctx, id, veto(6, 7, 8))
	bien(t, tx, err)
	if x, e := m.comoVa(a); e != AccionVetada || x.EnPie(m.hora(), dia) {
		t.Fatalf("%s %+v", e, x)
	}
	if tx, err := m.c.VetarAccion(ctx, id, veto(0, 1, 2)); tx != "" || err != nil {
		t.Fatal("vetada ya por otro: no es un fallo", tx, err)
	}
	if _, err := m.c.Programar(ctx, a, m.firmarAccion(a, seis...)); err == nil {
		t.Fatal("una acción vetada no se puede volver a anunciar con las mismas firmas")
	}

	// Con ocho firmas se confirma, y ya no hay veto.
	firme.Caduca = m.hora() + dia
	debe(t, m.c.SePuedeAnunciar(ctx, firme))
	_, err = m.c.Programar(ctx, firme, m.firmarAccion(firme, seis...))
	esperaRechazo(t, err, "FaltanFirmas")
	tx, err = m.c.Programar(ctx, firme, m.firmarAccion(firme, 0, 1, 2, 3, 4, 5, 6, 7))
	bien(t, tx, err)
	idFirme, err := IDDeAccion(firme)
	debe(t, err)
	_, err = m.c.VetarAccion(ctx, idFirme, firmas(t, m.sillas, ResumenDeVeto(m.red.CadenaID, m.c.Direccion(cLiquidador), idFirme), 0, 1, 2, 3))
	esperaRechazo(t, err, "NoSePuedeVetar")

	// Si nadie la hace en 28 DIA, ya no vale. Al segundo.
	x, _ := m.comoVa(firme)
	m.ir(x.Hasta(dia))
	if _, e := m.comoVa(firme); e != AccionLista {
		t.Fatal(e)
	}
	m.ir(x.Hasta(dia) + 1)
	if x, e := m.comoVa(firme); e != AccionPasada || x.EnPie(m.hora(), dia) {
		t.Fatalf("%s %+v", e, x)
	}
	_, err = m.c.HacerAccion(ctx, firme)
	esperaRechazo(t, err, "AccionCaducada")
}

// Solo se entiende lo que es exactamente una llamada a una función del contrato.
func TestLeerDatos(t *testing.T) {
	a, b := common.Address{1}, common.Address{2}
	d := DatosDeNombrar(4, a, b)
	n, args, ok := LeerDatos(cLiquidador, d)
	if !ok || n != "nombrar" || args[0].(*big.Int).Int64() != 4 || args[1] != a || args[2] != b {
		t.Fatal(n, args, ok)
	}
	for nombre, x := range map[string][]byte{"con algo detrás": append(append([]byte{}, d...), 0), "a medias": d[:50], "de otra función": append([]byte{1, 2, 3, 4}, d[4:]...), "vacíos": nil} {
		if n, _, ok := LeerDatos(cLiquidador, x); ok {
			t.Errorf("%s: se ha entendido como %s", nombre, n)
		}
	}
	sucia := append([]byte{}, d...)
	sucia[4+32] = 9 // bytes que sobran delante de una dirección: el contrato los rechaza
	if _, _, ok := LeerDatos(cLiquidador, sucia); ok {
		t.Error("una dirección mal rellenada no es esa dirección")
	}
}

package asiento

import (
	"context"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
)

// conArbitros son las reglas de quien tiene otra lista de árbitros en su red.json: la de antes, o la de después.
func (b *banco) conArbitros(l ...string) *libro.Reglas {
	b.t.Helper()
	red := b.r.Red
	red.Arbitros = l
	g, _, err := libro.Cargar(red, b.r.FCampana, b.r.FManifiesto, b.r.FBanco)
	if err != nil {
		b.t.Fatal(err)
	}
	return g
}

// La lista de árbitros va dentro del programa y cambia con las versiones. Quien repasa una semana con otra lista que la de los puestos no puede dar las cuentas por buenas, pero tampoco puede
// decir que son falsas: dice con quién no coinciden las dos listas.
func TestComprobarConOtraListaDeArbitros(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(5) // en la época 0 no la había: solo contó lo que dijo el árbitro
	arbitro, otro := sobre.Dir(redfalsa.Dir(b.r.Arbitro)), sobre.Dir(redfalsa.Dir(redfalsa.Clave("otro árbitro")))
	mira := func(e uint32, g *libro.Reglas) *Comprobacion {
		t.Helper()
		c := b.comprobador()
		c.Reglas = g
		r, err := c.Epoca(context.Background(), e)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := mira(0, b.conArbitros(otro))
	if r.Coincide || !slices.Equal(r.OtraLista, []string{arbitro}) || r.Cuentas.Raiz != r.EnCadena || !strings.Contains(r.Detalle, "sale de los trabajos firmados, pero solo con otra lista") {
		t.Fatalf("con la lista de antes: coincide %v, %v, %s", r.Coincide, r.OtraLista, r.Detalle)
	}
	if r := mira(0, b.conArbitros(otro, arbitro)); !r.Coincide || len(r.OtraLista)+len(r.Avisos) != 0 {
		t.Fatalf("con uno más, que esa semana no dijo nada: %+v", r)
	}
	// Quien repasaba como voluntario es árbitro en la versión siguiente: con ella, sus repasos de entonces no valdrían.
	b.turnoRepasado(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 200)
	if r := mira(e, b.r.Reglas); !r.Coincide || len(r.Avisos) != 0 || r.Repasos == 0 {
		t.Fatalf("con la suya: %+v", r)
	}
	ascendido := sobre.Dir(nodos[0].Dir())
	if r := mira(e, b.conArbitros(arbitro, ascendido)); r.Coincide || !slices.Equal(r.OtraLista, []string{ascendido}) || r.Cuentas.Raiz != r.EnCadena {
		t.Fatalf("con la lista de después: coincide %v, %v, %s", r.Coincide, r.OtraLista, r.Detalle)
	}
}

//go:build pruebas

package puerta

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
)

const firmaMillon = "83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe72" // de la ronda un millón de drand

// laMillon es un azar del que solo se consigue esa ronda. Cuenta las que se le piden.
type laMillon struct {
	veces int
	falla bool
}

func (l *laMillon) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	if l.veces++; ronda != 1_000_000 || l.falla {
		return azar.Valor{}, errors.New("no llego a drand")
	}
	f, _ := hex.DecodeString(firmaMillon)
	a, err := azar.Comprobar(ronda, f)
	return azar.Valor{Ronda: ronda, Firma: f, Azar: a}, err
}

type sinDrand struct{}

func (sinDrand) Pedir(context.Context, uint64) (azar.Valor, error) {
	return azar.Valor{}, errors.New("no llego a drand")
}

// Una puerta da el azar del que sale el orden de los puestos a quien no llega a drand. Solo el de estas semanas: no se la puede poner a pedir otras rondas, ni una que no ha salido.
func TestLaPuertaDaElAzarDelOrden(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	dura := red.Red.Perfil.Epoca()
	// Que el orden de la segunda semana salga de la ronda un millón.
	red.Red.Contratos.Genesis = azar.Instante(1_000_000) + (&libro.Reglas{Red: red.Red}).CortesiaCarreras() - dura
	reglas, f := &libro.Reglas{Red: red.Red}, &laMillon{}
	if n := reglas.RondaDelOrden(1); n != 1_000_000 {
		t.Fatal("el orden de la segunda semana sale de la ronda ", n)
	}
	ahora := time.Unix(reglas.InicioEpoca(1)+dura/2, 0)
	x := montar(t, red, func(c *Config) { c.Azar, c.Ahora = f, func() time.Time { return ahora } })
	casa := enlace.ConPuertas{Azar: sinDrand{}, HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return []string{x.s.URL} }}
	v, err := casa.Pedir(t.Context(), 1_000_000)
	de, _ := (&laMillon{}).Pedir(t.Context(), 1_000_000)
	if err != nil || v.Azar != de.Azar || libro.OrdenDeLaSemana(v.Azar) != libro.OrdenDeLaSemana(de.Azar) {
		t.Fatalf("quien enseña en casa no lo consigue: %+v %v", v, err)
	}
	veces := f.veces
	for que, n := range map[string]uint64{"otra cualquiera": 999_999, "la de la semana que viene, que no ha salido": reglas.RondaDelOrden(2), "la de dentro de mucho": reglas.RondaDelOrden(40)} {
		if c := codigo(x.pedir("GET", fmt.Sprint("/v1/azar/", n), nil, nil)); c != "ronda" {
			t.Errorf("%s: %q", que, c)
		}
	}
	if c := codigo(x.pedir("GET", "/v1/azar/mil", nil, nil)); c != "ronda" || f.veces != veces {
		t.Errorf("algo que no es una ronda: %q, y ha pedido %d más", c, f.veces-veces)
	}
	for que, pasa := range map[string]struct {
		e  uint32
		da string
	}{"una semana después": {2, ""}, "dos semanas después": {3, "ronda"}} {
		if ahora = time.Unix(reglas.InicioEpoca(pasa.e)+dura/2, 0); codigo(x.pedir("GET", "/v1/azar/1000000", nil, nil)) != pasa.da {
			t.Errorf("%s no contesta %q", que, pasa.da)
		}
	}
	ahora, f.falla = time.Unix(reglas.InicioEpoca(1)+dura/2, 0), true
	if c := codigo(x.pedir("GET", "/v1/azar/1000000", nil, nil)); c != "azar" {
		t.Errorf("si ella tampoco llega: %q", c)
	}
}

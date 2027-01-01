package cadena

import (
	"math/big"
	"testing"

	"colmena/interno/perfil"
)

func eth(milesimas int64) *big.Int { // milésimas de milésima de ETH
	return new(big.Int).Mul(big.NewInt(milesimas), big.NewInt(1_000_000_000_000))
}

// El dinero se calcula para el ensayo entero. Con lo que se repartía antes (0,0005 ETH por servidor) no llegaba ni para
// publicar tres semanas.
func TestElDineroSeCuentaHastaElFinal(t *testing.T) {
	p := perfil.Perfiles["ensayo-publico"]
	genesis := int64(1_800_000_000)
	fin := genesis + p.DuracionDias*86400
	if x := Prever(p, fin, genesis, 9, nil); x.Epocas != 181 || x.Parte != 181 || x.Con(10).Cmp(eth(8000)) > 0 {
		t.Fatalf("en el ensayo público cada día es una semana: %d épocas, %s", x.Epocas, Ether(x.Con(10)))
	}
	p.Dia = 1800 // lo demás se mira con muchas semanas más, de tres horas y media
	x := Prever(p, fin, genesis, 3, nil)
	if x.Epocas != 1235 || x.Parte != 412 {
		t.Fatalf("épocas %d, su parte %d", x.Epocas, x.Parte)
	}
	if x.Reserva.Cmp(eth(7000)) < 0 || x.Reserva.Cmp(eth(8000)) > 0 {
		t.Fatalf("reserva: %s", Ether(x.Reserva))
	}
	if n := x.Cobros(eth(500)); n != 0 {
		t.Fatalf("con 0,0005 ETH no sobra nada para cobros de otros: %d", n)
	}
	// Con lo que se pide para 25 personas por época hay para 25 desde el primer día.
	con := x.Con(25)
	if n := x.Cobros(con); n < 25 {
		t.Fatalf("con %s solo salen %d cobros", Ether(con), n)
	}
	// Nadie vacía la cartera: aunque aparezcan mil cuentas en cada época, siempre queda lo de publicar.
	saldo, gastado := new(big.Int).Set(con), 0
	for e := range x.Parte {
		y := Prever(p, fin, genesis+3*e*p.Epoca(), 3, nil)
		n := y.Cobros(saldo)
		saldo.Sub(saldo, new(big.Int).Mul(big.NewInt(int64(n)*50_000), precioNormal)) // cobros a precio normal
		saldo.Sub(saldo, new(big.Int).Mul(big.NewInt(567_000), precioNormal))         // publicar y finalizar una época
		gastado += n
		if saldo.Sign() < 0 {
			t.Fatalf("la cartera se queda sin dinero en su época %d", e)
		}
	}
	if gastado < 25*int(x.Parte)/2 {
		t.Fatalf("se entregan muy pocos: %d", gastado)
	}
	if x := Prever(p, fin, fin+1, 3, nil); x.Epocas != 0 || x.Reserva.Sign() != 0 {
		t.Fatalf("terminado el ensayo no hace falta nada: %+v", x)
	}
	// Una moneda sin fin guarda lo de un año, y si la red se encarece se guarda más.
	a, b := Prever(perfil.Perfiles["definitivo"], 0, 0, 9, nil), Prever(perfil.Perfiles["definitivo"], 0, 0, 9, big.NewInt(200_000_000))
	if a.Epocas != 52 || a.Parte != 52 || new(big.Int).Mul(a.Reserva, big.NewInt(10)).Cmp(b.Reserva) != 0 {
		t.Fatalf("%+v %+v", a, b)
	}
	if n := a.Cobros(new(big.Int).Add(a.Reserva, big.NewInt(1e18))); n != maxCobrosEpoca {
		t.Fatalf("el tope fijo por época no se pasa ni con mucho dinero: %d", n)
	}
}

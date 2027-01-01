package asiento

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync/atomic"
	"testing"

	"colmena/interno/cadena"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// cuentaLecturas cuenta cuántas veces se mira en la cadena lo recargado por alguien.
type cuentaLecturas struct {
	cadena.Cadena
	n *atomic.Int64
}

func (c cuentaLecturas) Cargado(ctx context.Context, d common.Address) (*big.Int, error) {
	c.n.Add(1)
	return c.Cadena.Cargado(ctx, d)
}

// Cualquiera firma vales con claves recién inventadas. Un ordenador que mande miles no puede dejar a un puesto sin lecturas de la cadena, que son con las que cierra las cuentas y para unas falsas. Mientras tanto, a
// quien ya había recargado se le siguen admitiendo los suyos, y al que no se le dice que espere: con un 503, las puertas darían el puesto por caído y dejarían de llevarle los trabajos de todos.
func TestLosValesInventadosNoGastanLaCadena(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	desde, _ := b.r.Reglas.Turnos(b.proxima())
	b.cargarA(nodos[0], 1000)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	if f := b.entregar(b.valeDe(nodos[0], nodos[1], desde, 1, 100)); len(f.Acuses) != 9 {
		t.Fatalf("%d acuses", len(f.Acuses))
	}
	a := b.as[4]
	lee := cuentaLecturas{a.c.Cadena, new(atomic.Int64)}
	a.c.Cadena = lee
	manda := func(s tipos.Sobre, de string) (tipos.Sobre, error) {
		return a.Recibir(context.WithValue(t.Context(), deQuien{}, de), s, b.reloj.ahora())
	}
	const cuantos = 3000
	raros := map[string]int{}
	for i := range cuantos {
		k := redfalsa.Clave(fmt.Sprint("inventada ", i))
		c := sobre.Dir(redfalsa.Dir(k))
		s := redfalsa.Cerrar(k, tipos.TVale, tipos.Vale{V: 1, Red: b.r.Red.Contratos.Liquidador, Turno: desde, Cuenta: c, Nodo: sobre.Dir(nodos[1].Dir()), Pregunta: fmt.Sprintf("%064x", i), Fichas: 1})
		_, err := manda(s, "203.0.113.0/24")
		z, _ := err.(*Rechazo)
		if z == nil {
			t.Fatalf("%v", err)
		}
		raros[fmt.Sprint(z.Estado, " ", z.Codigo)]++
	}
	if n := lee.n.Load(); n > cuantos/10 {
		t.Errorf("%d vales inventados han gastado %d lecturas de la cadena", cuantos, n)
	}
	for k := range raros {
		if k != "402 sin_saldo" && k != "429 espera" {
			t.Errorf("ha contestado %v", raros)
		}
	}
	// Otra red de internet sigue teniendo su parte, y quien ya había recargado no la necesita.
	antes := lee.n.Load()
	if _, err := manda(b.valeDe(nodos[0], nodos[1], desde, 2, 100), "198.51.100.0/24"); err != nil || lee.n.Load() != antes+1 {
		t.Errorf("desde otra red: %v, %d lecturas", err, lee.n.Load()-antes)
	}
	antes = lee.n.Load()
	if _, err := manda(b.valeDe(nodos[0], nodos[1], desde, 3, 100), "203.0.113.0/24"); err != nil {
		t.Errorf("quien ya había recargado: %v", err)
	}
	if _, err := manda(b.valeDe(nodos[0], nodos[1], desde, 4, 900), "203.0.113.0/24"); err == nil && lee.n.Load() == antes {
		t.Error("le ha admitido más de lo que había recargado, sin mirarlo")
	}
}

// Y preguntar sin parar por cuentas al azar no impide que siga pagando quien ya ha pagado alguna vez.
func TestPreguntarPorCuentasAlAzarNoImpidePagar(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	desde, _ := b.r.Reglas.Turnos(b.proxima())
	b.cargarA(nodos[0], 1000)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	b.entregar(b.valeDe(nodos[0], nodos[1], desde, 1, 100))
	a, agotadas := b.as[4], false
	for i := range 2000 {
		if _, err := a.Credito(t.Context(), common.BigToAddress(big.NewInt(int64(i+1)))); errors.Is(err, errLecturas) {
			agotadas = true
			break
		}
	}
	if !agotadas {
		t.Fatal("la prueba no ha gastado las lecturas")
	}
	if n, err := a.Credito(t.Context(), nodos[0].DirCuenta()); err != nil || n.Cmp(fichas(900)) != 0 {
		t.Fatalf("quien ya había pagado: %v %v", n, err)
	}
	if _, err := a.Credito(t.Context(), nodos[2].DirCuenta()); !errors.Is(err, errLecturas) {
		t.Fatalf("de quien no se sabe nada no se inventa: %v", err)
	}
}

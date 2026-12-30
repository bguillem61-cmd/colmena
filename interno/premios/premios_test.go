package premios

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
)

func debe[T any](t testing.TB) func(T, error) T {
	return func(x T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
}

func ejemplo(t testing.TB) (string, map[string]common.Address, Semana, map[string]*big.Int) {
	t.Helper()
	d := func(n string) string { return filepath.Join("testdata", n) }
	return d("carrera-inventada"), debe[map[string]common.Address](t)(LeerCuentas(d("cuentas.json"))), debe[Semana](t)(LeerSemana(d("semana.json"))),
		debe[map[string]*big.Int](t)(LeerParecido(d("parecido.json")))
}

// La misma carrera la comprueba el de Python (mejora/premios/pruebas/test_reparto.py). Las cifras están hechas a mano.
func TestEjemplo(t *testing.T) {
	c, cuentas, s, parecido := ejemplo(t)
	r := debe[*Reparto](t)(Calcular(c, cuentas, s, parecido))
	for n, tiene := range map[string]string{"resumen.txt": string(r.Texto), "segundo.txt": string(r.Segundo), "esperado.txt": fmt.Sprintf("0x%x\n", r.Raiz)} {
		if b := debe[[]byte](t)(os.ReadFile(filepath.Join("testdata", n))); string(b) != tiene {
			t.Errorf("%s:\n%s\ny debería ser\n%s", n, tiene, b)
		}
	}
	// a: 40 fichas repasadas y 432 que no, de las que cuentan 360. b: 40. Quien se llama como su cuenta: 40. Expulsado, en duda, repetido y tarde: 0.
	// T = 480; u = 1.000.000 · 480/1000 · (0,25 + 0,75 · 0,53) = 310.800; entre las tres, 17·u = 5.283.600.
	texto := string(r.Texto)
	pagos := texto[strings.Index(texto, "\np ")+1:]
	if !strings.HasPrefix(texto, "rv1/resumen e=3 red=0x"+strings.Repeat("11", 20)+" u=310800 uso=0 meta=1000 ref=-\n") || pagos !=
		"p 0x"+strings.Repeat("0", 38)+"a1 400 4403000 0\np 0x"+strings.Repeat("0", 38)+"b2 40 440300 0\np 0x"+strings.Repeat("ab", 20)+" 40 440300 0\n" {
		t.Errorf("no es lo que sale a mano:\n%s", texto)
	}
	// Con el parecido: a, 400 · 10.000; b, negativo; la otra, 40 · 20.000 (lo que repitió sigue sin sumar).
	if string(r.Segundo) != "s 0x"+strings.Repeat("0", 38)+"a1 4000000 4403000\ns 0x"+strings.Repeat("ab", 20)+" 800000 880600\n" {
		t.Errorf("segundo reparto:\n%s", r.Segundo)
	}
}

// Cualquiera puede sacar de las cuentas la prueba con la que se cobra, con lo que ya hay en el programa de la red.
func TestLasCuentasLasLeeLaRed(t *testing.T) {
	c, cuentas, s, _ := ejemplo(t)
	r := debe[*Reparto](t)(Calcular(c, cuentas, s, nil))
	x := debe[*libro.Resumen](t)(libro.LeerResumen(r.Texto))
	if x.Raiz() != r.Raiz || x.Puntos != 480 || len(x.Pagos) != 3 || x.Recibos != 17 || r.Segundo != nil {
		t.Fatalf("%+v", x)
	}
	for _, p := range x.Pagos {
		if _, prueba, hay := x.Prueba(p.Cuenta); !hay || len(prueba) == 0 {
			t.Fatal("sin prueba para", p.Cuenta)
		}
	}
}

func TestCuantasMonedas(t *testing.T) {
	s := Semana{Presupuesto: big.NewInt(1_000_000), Meta: 1000}
	for _, x := range []struct{ t, mejora, u int64 }{{100, 0, 25_000}, {100, 5_000, 62_500}, {100, 12_000, 100_000}, {100, -3_000, 25_000}, {1000, 0, 250_000}, {5000, 10_000, 1_000_000}, {1, 1, 250}, {0, 10_000, 0}} {
		if s.Mejora = x.mejora; s.U(big.NewInt(x.t)).Int64() != x.u {
			t.Errorf("%+v: sale %s", x, s.U(big.NewInt(x.t)))
		}
	}
}

// Quien paga no habla con ninguna cadena que no esté en este ordenador.
func TestNoSaleDeAqui(t *testing.T) {
	for _, u := range []string{"https://arb1.arbitrum.io/rpc", "http://192.168.1.2:8545", "http://127.0.0.1.ejemplo.invalid", "https://127.0.0.1:1", ""} {
		if _, err := Desplegar(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "de este ordenador") {
			t.Errorf("%q: %v", u, err)
		}
	}
}

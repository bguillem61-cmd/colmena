package merkle

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

func TestIgualQueOpenZeppelin(t *testing.T) {
	b, err := os.ReadFile("../../spec/vectores/merkle.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Casos []struct {
			Hojas   [][]any             `json:"hojas"`
			Raiz    string              `json:"raiz"`
			Pruebas map[string][]string `json:"pruebas"`
		} `json:"casos"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Casos {
		var ps []Pago
		por := map[common.Address]Pago{}
		for _, h := range c.Hojas {
			n, _ := new(big.Int).SetString(h[2].(string), 10)
			u, _ := new(big.Int).SetString(h[3].(string), 10)
			p := Pago{uint32(h[0].(float64)), common.HexToAddress(h[1].(string)), n, u}
			ps = append(ps, p)
			por[p.Cuenta] = p
		}
		a, err := Nuevo(ps)
		if err != nil {
			t.Fatal(err)
		}
		r := a.Raiz()
		if "0x"+hex.EncodeToString(r[:]) != c.Raiz {
			t.Fatalf("%d hojas: raíz %x, se esperaba %s", len(ps), r, c.Raiz)
		}
		for d, esperada := range c.Pruebas {
			q, _ := a.Prueba(common.HexToAddress(d))
			if len(q) != len(esperada) {
				t.Fatal("prueba de otra longitud")
			}
			for i := range q {
				if "0x"+hex.EncodeToString(q[i][:]) != esperada[i] {
					t.Fatal("prueba distinta")
				}
			}
			if !Comprobar(r, por[common.HexToAddress(d)], q) {
				t.Fatal("prueba buena rechazada")
			}
			mala := por[common.HexToAddress(d)]
			mala.Nuevas = new(big.Int).Add(mala.Nuevas, big.NewInt(1))
			if Comprobar(r, mala, q) {
				t.Fatal("una cantidad cambiada no debe valer")
			}
		}
	}
}

func TestRepetidasYVacio(t *testing.T) {
	if _, err := Nuevo(nil); err == nil {
		t.Fatal("vacío")
	}
	p := Pago{1, common.HexToAddress("0x1"), big.NewInt(1), big.NewInt(0)}
	if _, err := Nuevo([]Pago{p, p}); err == nil {
		t.Fatal("cuenta repetida")
	}
}

// Un millón de cuentas: simulación de tamaño, no una prueba con personas reales.
func TestMillon(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	n := 1_000_000
	ps := make([]Pago, n)
	for i := range ps {
		ps[i] = Pago{3, common.BigToAddress(big.NewInt(int64(i + 1))), big.NewInt(int64(i) * 1e9), new(big.Int)}
	}
	t0 := time.Now()
	a, err := Nuevo(ps)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := a.Prueba(ps[777777].Cuenta)
	if !Comprobar(a.Raiz(), ps[777777], q) {
		t.Fatal("prueba")
	}
	t.Logf("un millón de cuentas en %v, prueba de %d pasos", time.Since(t0), len(q))
}

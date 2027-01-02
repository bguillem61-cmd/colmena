package libro_test

import (
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// La gente conocida de una semana es la que dice la historia de enseñar y, mientras no la haya, la lista con la que nació la red. Una semana en la que ya cobró alguien no mezcla las dos.
func TestQuienEsGenteConocida(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{}).Reglas
	uno, otra := common.HexToAddress("0x01"), common.HexToAddress("0x02")
	if l := r.Conocida(nil); len(l) != 0 {
		t.Errorf("una red que nace sin lista y en la que no ha cobrado nadie: %v", l)
	}
	b, err := libro.EscribirInicial(map[string]int64{sobre.Dir(uno): 7})
	if err != nil {
		t.Fatal(err)
	}
	r.Red.Historia = sobre.ID(b)
	if err := r.Empezar(b); err != nil {
		t.Fatal(err)
	}
	lista, err := libro.LeerConocidos(b)
	if err != nil || !maps.Equal(r.Conocida(nil), lista) || lista[uno] != 7 || len(lista) != 1 {
		t.Errorf("las primeras semanas: %v, %v, %v", r.Conocida(nil), lista, err)
	}
	if l := r.Conocida(&libro.Ensenaban{De: map[common.Address]int64{otra: 3}}); len(l) != 1 || l[otra] != 3 {
		t.Errorf("cuando ya ha cobrado alguien: %v", l)
	}
	if _, err := libro.LeerConocidos(append(b, ' ')); err == nil {
		t.Error("vale una lista que no está escrita en la forma acordada")
	}
}

// Los mismos datos, dichos en otro orden, dan lo mismo: si no, dos puestos pedirían examinar carreras distintas. Y lo más que puede sumar la lista más larga cabe de sobra, también al doblarlo.
func TestElApoyoNoDependeDelOrden(t *testing.T) {
	az := rand.New(rand.NewPCG(1, 1))
	d := func(i int) common.Address { return common.BigToAddress(big.NewInt(int64(i + 1))) }
	type hecho struct {
		carrera string
		quien   common.Address
		n       int64
	}
	for vez := range 200 {
		conocida, hechos := map[common.Address]int64{}, []hecho{}
		for i := range 12 {
			if az.IntN(3) > 0 {
				conocida[d(i)] = az.Int64N(5)
			}
			for c := range 4 {
				if az.IntN(2) > 0 {
					hechos = append(hechos, hecho{fmt.Sprint("carrera ", c), d(i), az.Int64N(4)}) // pocos valores: que haya muchos empates
				}
			}
		}
		var una map[string]libro.Apoyo
		for range 5 {
			az.Shuffle(len(hechos), func(i, j int) { hechos[i], hechos[j] = hechos[j], hechos[i] })
			hizo := map[string]map[common.Address]int64{}
			for _, h := range hechos {
				if hizo[h.carrera] == nil {
					hizo[h.carrera] = map[common.Address]int64{}
				}
				hizo[h.carrera][h.quien] = h.n
			}
			sale := libro.Apoyos(conocida, hizo)
			if una == nil {
				una = sale
			}
			if !maps.Equal(una, sale) {
				t.Fatalf("la vez %d, en otro orden: %v y %v", vez, una, sale)
			}
			var todo int64
			for _, a := range sale {
				todo += a.Peso
			}
			if suma := libro.ApoyoDe(conocida, maps.Keys(conocida)); todo > suma.Peso {
				t.Fatalf("la vez %d, alguna cuenta cuenta dos veces: %d de %d", vez, todo, suma.Peso)
			}
		}
	}
	muchos := map[common.Address]int64{}
	for i := range 10_000 {
		muchos[common.BigToAddress(big.NewInt(int64(i+1)))] = 1 << 48
	}
	if a := libro.ApoyoDe(muchos, slices.Values(slices.Collect(maps.Keys(muchos)))); a.Mayor != 1<<48 || a.Peso != 10_000<<48 || 2*a.Peso < a.Peso {
		t.Errorf("la lista más larga: %+v", a)
	}
}

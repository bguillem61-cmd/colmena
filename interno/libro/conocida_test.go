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

// La gente conocida de una semana es la que dice la historia de enseñar. Mientras no la haya, la lista con la que nació la red; y mientras falten puestos por abrir su primera semana, la lista está en su sitio, igualada a una semana normal y con
// menos peso cada vez, hasta la 52. Contado a mano.
func TestQuienEsGenteConocida(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{}).Reglas
	uno, dos, otra := d(1), d(2), d(3)
	if l := r.Conocida(nil); len(l) != 0 {
		t.Errorf("una red que nace sin lista y en la que no ha cobrado nadie: %v", l)
	}
	b, err := libro.EscribirInicial(map[string]int64{sobre.Dir(uno): 300, sobre.Dir(dos): 101})
	if err != nil {
		t.Fatal(err)
	}
	sinLista := redfalsa.Nueva(redfalsa.Opciones{}).Reglas
	r.Red.Historia = sobre.ID(b)
	if err := r.Empezar(b); err != nil {
		t.Fatal(err)
	}
	lista, err := libro.LeerConocidos(b)
	if err != nil || !maps.Equal(r.Conocida(nil), lista) || !maps.Equal(lista, fichas{uno: 300, dos: 101}) {
		t.Errorf("las primeras semanas: %v, %v, %v", r.Conocida(nil), lista, err)
	}
	if l := r.Conocida(&libro.Ensenaban{}); len(l) != 0 {
		t.Errorf("mientras no se sabe si ha cobrado alguien no vale la lista: %v", l)
	}
	una := []*libro.Resumen{0: abre(1, pagaron(fichas{otra: 1000, uno: 40}, 1, nil)), 60: nil}
	dosSemanas := slices.Clone(una)
	dosSemanas[13] = abre(2, pagaron(fichas{otra: 500}, 1, nil))
	nueve, ochoYUna := slices.Clone(una), slices.Clone(una)
	for i := range 8 {
		nueve[1+i] = abre(2+i, pagaron(fichas{otra: 1000, uno: 40}, 1, nil))
		ochoYUna[1+i] = abre((2+i)%9, pagaron(fichas{otra: 1000, uno: 40}, 1, nil)) // la última no es de ninguno de los nueve: no ocupa ningún sitio
	}
	for _, x := range []struct {
		que     string
		e       int
		semanas []*libro.Resumen
		de      fichas
	}{
		// La normal es 1.040 y faltan ocho puestos: entre todos los de la lista, 1.040·8·45/52 = 7.200. De uno, ⌈300·7200/401⌉ = 5.387 y los 40 que tenía; de dos, ⌈101·7200/401⌉ = 1.814.
		{"con una semana", 7, una, fichas{otra: 1000, uno: 5427, dos: 1814}},
		{"y la siguiente pesa un poco menos", 8, una, fichas{otra: 1000, uno: 40 + 5267, dos: 1774}}, // ·44/52: 7.040
		// La normal es 500, la menor de las dos, y la de 1.040 se queda en 750: otra, (721+500)/2, y uno, 28/2. Faltan siete: 500·7·32/(52·2) = 1.076,9 para los de la lista.
		{"con dos", 20, dosSemanas, fichas{otra: 610, uno: 14 + 806, dos: 272}},
		{"la última que cuenta la lista", 51, dosSemanas, fichas{otra: 610, uno: 14 + 26, dos: 9}},
		{"y ya no", 52, dosSemanas, fichas{otra: 610, uno: 14}},
		{"con las de los nueve", 16, nueve, fichas{otra: 1000, uno: 40}},
		{"con las de ocho y una que no es de ninguno, falta uno", 16, ochoYUna, fichas{otra: 1000, uno: 40 + 68, dos: 23}}, // 1.040·36/(52·8) = 90 para los de la lista
	} {
		h := historiaDe(t, x.e, x.semanas)
		if l := r.Conocida(h); !maps.Equal(l, x.de) {
			t.Errorf("%s, la %d: %v, y son %v", x.que, x.e, l, x.de)
		}
		// Lo que se cobra por enseñar a una que aspira no cuenta la lista, y sin ella tampoco cambia la gente conocida.
		if n := h.Suma(fichas{uno: 1 << 40, dos: 1 << 40}); n != h.De[uno] || n > 40 {
			t.Errorf("%s: su respaldo es %d", x.que, n)
		}
		if l := sinLista.Conocida(h); !maps.Equal(l, h.De) {
			t.Errorf("%s, sin lista: %v, y la historia es %v", x.que, l, h.De)
		}
	}
	// Trampa: abrir con una semana casi vacía, para que la lista igualada a ella se quede en nada. Cada cuenta de la lista sigue contando.
	for e, casi := range map[int]fichas{7: {otra: 1}, 51: {otra: 3}} {
		if l := r.Conocida(historiaDe(t, e, []*libro.Resumen{abre(1, pagaron(casi, 1, nil)), 60: nil})); l[uno] < 1 || l[dos] < 1 {
			t.Errorf("con una semana de %v, en la %d: %v", casi, e, l)
		}
	}
	const mayor = 1<<63 - 1
	if l := r.Conocida(historiaDe(t, 7, []*libro.Resumen{abre(1, pagaron(fichas{uno: mayor}, 1, nil))})); l[uno] != mayor || l[dos] <= 0 {
		t.Errorf("con cantidades que no junta nadie: %v", l)
	}
	if _, err := libro.LeerConocidos(append(b, ' ')); err == nil {
		t.Error("vale una lista que no está escrita en la forma acordada")
	}
}

// Para saber quién examina, la gente conocida va por puestos: los que enseñaron en la última semana con nota de cada uno, con lo que hicieron y sin recortar; y en el sitio de cada puesto que falta, la lista con la que nació la red,
// hasta la 52. De las que no son de ninguno, nadie. Lo que cuenta para una semana no cambia la media, ni lo que se cobra.
func TestDeQuePuestoVieneCadaUno(t *testing.T) {
	uno, dos, otra, suya := d(1), d(2), d(3), d(0xf1)
	lista := fichas{uno: 300, dos: 101}
	l := []*libro.Resumen{
		0:  abre(3, pagaron(fichas{uno: 9}, 1, nil)),
		1:  abre(1, pagaron(fichas{uno: 40, dos: 30}, 1, fichas{dos: 70, otra: 5})), // por la que aspira, lo mayor de las dos cosas
		2:  abre(9, pagaron(fichas{suya: 1 << 50, uno: 1}, 1, nil)),
		3:  abre(3, pagaron(fichas{otra: 50}, 1, nil)), // la 0 era del mismo
		4:  pagaron(fichas{dos: 60}, 1, nil),
		5:  abre(9, sinNota(pagaron(fichas{suya: 1 << 40}, 1, nil))),
		6:  nil,
		60: nil,
	}
	del := func(puesto int, hizo fichas) libro.DePuesto { return libro.DePuesto{Puesto: puesto, Hizo: hizo} }
	enElSitioDe := func(puestos ...int) (x []libro.DePuesto) {
		for _, p := range puestos {
			x = append(x, libro.DePuesto{Puesto: p, Lista: true, Hizo: lista})
		}
		return x
	}
	primera, del1, del3, del9 := del(3, fichas{uno: 9}), del(1, fichas{uno: 40, dos: 70, otra: 5}), del(3, fichas{otra: 50}), del(9, fichas{suya: 1 << 50, uno: 1})
	for _, x := range []struct {
		que      string
		e        int
		historia []libro.DePuesto // lo que sale si la red nació sin lista
		lista    []libro.DePuesto // y si nació con ella, lo que se suma
	}{
		{"todavía no hay historia", 6, nil, []libro.DePuesto{{Lista: true, Hizo: lista}}},
		{"solo ha abierto el 3", 7, []libro.DePuesto{primera}, enElSitioDe(1, 2, 4, 5, 6, 7, 8, 9)},
		{"tres puestos, y del 3 la última", 10, []libro.DePuesto{del1, del3, del9}, enElSitioDe(2, 4, 5, 6, 7, 8)},
		{"y una que no es de ninguno, que no cuenta. La que no tuvo nota no le quita el sitio a la del 9", 12, []libro.DePuesto{del1, del3, del9}, enElSitioDe(2, 4, 5, 6, 7, 8)},
		{"la última con lista", 51, []libro.DePuesto{del1, del3, del9}, enElSitioDe(2, 4, 5, 6, 7, 8)},
		{"y ya no", 52, []libro.DePuesto{del1, del3, del9}, nil},
	} {
		h := historiaDe(t, x.e, l)
		for que, y := range map[string][2][]libro.DePuesto{"con lista": {h.PorPuestos(lista), slices.Concat(x.historia, x.lista)}, "sin ella": {h.PorPuestos(nil), x.historia}} {
			orden := func(a, b libro.DePuesto) int { return a.Puesto - b.Puesto }
			slices.SortFunc(y[0], orden)
			slices.SortFunc(y[1], orden)
			if !slices.EqualFunc(y[0], y[1], func(a, b libro.DePuesto) bool {
				return a.Puesto == b.Puesto && a.Lista == b.Lista && maps.Equal(a.Hizo, b.Hizo)
			}) {
				t.Errorf("%s, %s: %v, y era %v", x.que, que, y[0], y[1])
			}
		}
	}
	if x := (&libro.Ensenaban{}).PorPuestos(lista); len(x) != 0 {
		t.Errorf("mientras no se sabe si ha cobrado alguien no vale la lista: %v", x)
	}
	// La de la red es la misma: con su lista, si nació con ella.
	r := redfalsa.Nueva(redfalsa.Opciones{}).Reglas
	if x := r.PorPuestos(nil); len(x) != 0 {
		t.Errorf("sin lista ni historia: %v", x)
	}
	b, err := libro.EscribirInicial(map[string]int64{sobre.Dir(uno): 300, sobre.Dir(dos): 101})
	if err != nil {
		t.Fatal(err)
	}
	r.Red.Historia = sobre.ID(b)
	if err := r.Empezar(b); err != nil {
		t.Fatal(err)
	}
	if x := r.PorPuestos(nil); len(x) != 1 || !x[0].Lista || x[0].Puesto != 0 || !maps.Equal(x[0].Hizo, lista) {
		t.Errorf("las primeras semanas: %v", x)
	}
	if x := r.PorPuestos(historiaDe(t, 7, l)); len(x) != 9 {
		t.Errorf("en la 7: %v", x)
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

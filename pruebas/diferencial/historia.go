package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// semana es una de las seguidas de una red inventada. Lo que se había enseñado y pagado antes no se dice: cada programa lo saca de las cuentas de las otras.
type semana struct {
	Semilla     string          `json:"semilla"`
	Red         perfil.Red      `json:"red"`
	Manifiesto  json.RawMessage `json:"manifiesto"`
	Campana     json.RawMessage `json:"campana"`
	Epoca       uint32          `json:"epoca"`
	Presupuesto string          `json:"presupuesto"`
	Ensenanza   *ensenanza      `json:"ensenanza"`
	Historia    *[3]any         `json:"historia_e"` // la que sale: la semana más nueva, cuántas son y lo de cada cuenta; null = nadie enseñaba, o no se sabe
	SeSabe      bool            `json:"se_sabe"`    // no, si de una de las semanas que hacían falta nadie tiene las cuentas
	Ya          *int64          `json:"ya"`         // null = no se sabe
	Pagada      bool            `json:"pagada"`
	Perdida     bool            `json:"perdida"` // se pagó, y desde ahora no las tiene nadie
	Resumen     string          `json:"resumen"`
	Raiz        string          `json:"raiz"`
}

var errNadieLasTiene = errors.New("no las tiene nadie")

// veces multiplica sin pasar de 2^50, que es más de lo que puede juntar un puesto en una semana. Con más, lo de todos no cabría en 64 bits y las cuentas saldrían negativas.
func veces(n, v int64) int64 { return min(n, 1<<50/v) * v }

// seguidas inventa las semanas de una red en las que solo se enseña: cuentas que llegan, faltan una temporada y vuelven, o hacen de golpe lo de muchas; gente que se pasa a la aspirante, semanas sin nadie, y alguna que no se paga.
func seguidas(num, cuantas int) (l []semana) {
	z := rand.New(rand.NewPCG(uint64(num), 12))
	una := func(l ...int64) int64 { return l[z.IntN(len(l))] }
	pf := perfil.Perfiles["local"]
	pf.MinNodosPago = 1 + z.IntN(4)
	pf.Ensenar = perfil.Ensenar{Parte: una(700, 700, 1, 1000), Meta: una(7, 1000, 20_000, 1<<50)}
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: fmt.Sprintf("seguidas-%d", num), Perfil: &pf})
	type alumno struct {
		d       common.Address
		esta    bool
		cambia  int   // en qué semana vuelve o se va
		suele   int64 // lo que hace una semana normal
		conCual int   // 0: la IA de la red; 1: una aspirante; 2: las dos
	}
	var gente []*alumno
	for i := range 3 + z.IntN(10) {
		gente = append(gente, &alumno{d: redfalsa.Dir(redfalsa.Clave(fmt.Sprintf("%s/alumno/%d", r.Semilla, i))), esta: z.IntN(3) > 0, cambia: 1 + z.IntN(20), suele: 1 + z.Int64N(una(3, 50, 5000, 5000, 1<<40))})
	}
	pagadas, perdidas := map[uint32]*libro.Resumen{}, map[uint32]bool{}
	de := func(w uint32) (*libro.Resumen, error) {
		if perdidas[w] {
			return nil, errNadieLasTiene
		}
		return pagadas[w], nil
	}
	conPerdidas := z.IntN(4) == 0
	llevan := una(9, 9, 9, 9, 6, 3, 1) // cuántos de los nueve puestos abren carreras en esta red
	for e := range uint32(cuantas) {
		x := semana{Semilla: r.Semilla, Red: r.Red, Manifiesto: r.FManifiesto, Campana: r.FCampana, Epoca: e, Presupuesto: "0"}
		p := new(big.Int).Mul(big.NewInt(1+int64(z.IntN(1<<30))), big.NewInt(1+int64(z.IntN(1<<30))))
		if z.IntN(20) == 0 {
			p.SetInt64(int64(z.IntN(3)))
		}
		x.Presupuesto = p.String()
		de0 := func(que string) string { return sobre.ID(fmt.Appendf(nil, "%s/%d/%s", r.Semilla, e, que)) }
		deLaRed, aElla := map[common.Address]int64{}, map[common.Address]int64{}
		nadie := z.IntN(9) == 0
		hincha := una(1, 1, 1, 1, 2, 20, 1000, 1<<20) // en la semana que abre, un puesto apunta a cuentas suyas lo que quiera
		for i, y := range gente {
			if int(e) == y.cambia {
				y.esta, y.cambia, y.conCual = !y.esta, int(e)+1+z.IntN(20), int(una(0, 0, 1, 1, 2))
			}
			if !y.esta || nadie || z.IntN(10) == 0 {
				continue
			}
			n := z.Int64N(2*y.suele) + 1
			if z.IntN(12) == 0 {
				n *= 8
			}
			if i == 0 {
				n = veces(n, hincha)
			}
			if y.conCual != 1 {
				deLaRed[y.d] = n
			}
			if y.conCual != 0 {
				aElla[y.d] = veces(n, una(1, 1, 1, 1000)) // en su carrera se puede escribir de más
			}
		}
		en := &libro.Ensenanza{}
		x.Ensenanza = &ensenanza{Unidades: map[string]int64{}}
		if len(deLaRed) > 0 {
			nota := de0("nota")
			en = &libro.Ensenanza{Carrera: de0("carrera"), Ultimo: de0("último"), Nota: nota, Puesto: 1 + int(z.Int64N(llevan)), Mejora: una(0, 0, 1000, z.Int64N(12_000)), Unidades: deLaRed}
			x.Ensenanza.Carrera, x.Ensenanza.Ultimo, x.Ensenanza.Nota, x.Ensenanza.Puesto = &en.Carrera, &en.Ultimo, &nota, &en.Puesto
			switch z.IntN(12) {
			case 0, 1, 2, 3: // no la tuvo: se paga la cuarta parte, y esa semana no cuenta para saber quién enseñaba
				en.Nota, en.Mejora, x.Ensenanza.Nota = "", 0, nil
			}
			if z.IntN(9) == 0 { // no es de ninguno de los nueve: no la abrió ninguno, o la tomó otra mesa con los votos de casi nadie. Se paga, y no da historia
				en.Puesto, x.Ensenanza.Puesto = 0, nil
			}
			x.Ensenanza.Mejora = en.Mejora
			for d, n := range deLaRed {
				x.Ensenanza.Unidades[sobre.Dir(d)] = n
			}
		}
		h, err := libro.HistoriaDeEnsenar(e, de)
		if x.SeSabe = err == nil; h != nil {
			suya := map[string]int64{}
			for d, n := range h.De {
				suya[sobre.Dir(d)] = n
			}
			x.Historia = &[3]any{h.Semana, h.Semanas, suya}
		}
		ya, seSabe := int64(0), true
		for w := e - min(e, 40); w < e; w++ {
			y, err := de(w)
			ya, seSabe = libro.YaPagado(ya, y), seSabe && err == nil
		}
		if seSabe {
			x.Ya = &ya
		}
		if seSabe && h != nil && len(aElla) > 0 {
			y := aspirante{ID: de0("aspirante"), Carrera: de0("la suya"), Ultimo: de0("su último"), Nota: de0("su nota"), Supera: ya + una(0, 1, 700, 5000, 9000), Unidades: map[string]int64{}}
			y.Mejora = min(y.Supera, una(1, 5000, 20_000))
			for d, n := range aElla {
				y.Unidades[sobre.Dir(d)] = n
			}
			x.Ensenanza.Aspirantes = []aspirante{y}
			en.Aspirantes = []libro.DeAspirante{{Aspirante: y.ID, Carrera: y.Carrera, Ultimo: y.Ultimo, Nota: y.Nota, Mejora: y.Mejora, Supera: y.Supera, Unidades: aElla}}
			h.Ya, en.Antes = ya, h
		}
		k, err := r.Reglas.Cerrar(libro.Entrada{Ensenanza: en, Epoca: e, Azar: r.Azar, Presupuesto: p})
		if err != nil {
			panic(err)
		}
		x.Resumen, x.Raiz = string(k.Resumen), "0x"+hex.EncodeToString(k.Raiz[:])
		if x.Pagada = k.Raiz != [32]byte{} && z.IntN(15) > 0; x.Pagada {
			if pagadas[e], err = libro.LeerResumen(k.Resumen); err != nil {
				panic(err)
			}
			x.Perdida = conPerdidas && z.IntN(40) == 0
			perdidas[e] = x.Perdida
		}
		l = append(l, x)
	}
	return l
}

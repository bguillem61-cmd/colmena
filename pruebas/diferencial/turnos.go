package main

import (
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"slices"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// casoTurno es una semana con varias carreras que se podrían pagar: de qué semana es cada una y cuál va antes, según el programa. pruebas/diferencial.py lo vuelve a decir con el segundo.
type casoTurno struct {
	Red      perfil.Red            `json:"red"`
	Epoca    uint32                `json:"epoca"`
	Ronda    uint64                `json:"ronda"` // la de azar de la que sale el orden de los puestos
	Azar     string                `json:"azar"`
	Sitios   [tipos.NumPuestos]int `json:"sitios"`
	Carreras []carreraDeTurno      `json:"carreras"`
	Semanas  map[string]*uint32    `json:"semanas"` // null = de ninguna
	Orden    []string              `json:"orden"`   // las de esa semana, con algún paso dentro
}

type carreraDeTurno struct {
	ID     string  `json:"id"`
	Puesto int     `json:"puesto"` // desde 0
	Desde  int64   `json:"desde"`  // cuándo dice que se abrió, en milésimas
	Pasos  []int64 `json:"pasos"`
	Pocos  int64   `json:"pocos"` // cuándo la tomó otra mesa con los votos de casi nadie; 0 = nunca
	Fue    bool    `json:"fue"`   // quien la abrió ya no tenía el puesto al acabar la semana
}

// turnos inventa una: carreras de uno o de varios puestos, que se abren y acaban donde más se puede equivocar quien haga la cuenta. Justo cuando una semana da paso a otra, a un milisegundo de durar un DIA, y muchas iguales.
func turnos(num int) casoTurno {
	z := rand.New(rand.NewPCG(uint64(num), 31))
	pf := perfil.Perfiles[[]string{"local", "ensayo-publico"}[z.IntN(2)]]
	if z.IntN(3) == 0 {
		pf.Dia = []int64{1, 2, 3, 12, 61, 3600}[z.IntN(6)]
	}
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: fmt.Sprintf("turnos-%d", num), Perfil: &pf}).Reglas
	e := uint32(z.IntN(60) * z.IntN(2))
	c := casoTurno{Red: r.Red, Epoca: e, Ronda: r.RondaDelOrden(e), Semanas: map[string]*uint32{}, Orden: []string{}}
	var azar [32]byte
	for i := range azar {
		azar[i] = byte(z.Uint32())
	}
	c.Azar, c.Sitios = hex.EncodeToString(azar[:]), libro.OrdenDeLaSemana(azar)
	dia, cortesia := 1000*pf.Dia, 1000*r.CortesiaCarreras()
	desde, hasta := 1000*r.InicioEpoca(e), 1000*r.FinEpoca(e)
	una := func(l ...int64) int64 { return l[z.IntN(len(l))] }
	va := map[string]libro.Turno{}
	for range 1 + z.IntN(8) {
		k := carreraDeTurno{ID: sobre.ID(fmt.Appendf(nil, "%d/%d", num, z.IntN(1<<40))), Puesto: []int{0, 4, z.IntN(9)}[z.IntN(3)]}
		k.Desde = una(desde-cortesia, desde, desde+dia*z.Int64N(7), desde+z.Int64N(hasta-desde), desde-cortesia+z.Int64N(cortesia+1), hasta-cortesia, desde-dia*z.Int64N(20)) + una(0, 0, 0, 1, -1)
		if z.IntN(40) == 0 {
			k.Desde = una(0, 1, -7, 1<<62, 1<<63-1)
		}
		ultimo := una(k.Desde, k.Desde+dia, k.Desde+dia, k.Desde+5*dia, k.Desde+z.Int64N(hasta-desde), hasta, hasta-1, desde, desde-1) + una(0, 0, 1, -1)
		if k.Desde < 0 || k.Desde > hasta+10*dia { // una hora que no es de la red
			ultimo = desde + z.Int64N(hasta-desde)
		}
		for range z.IntN(3) {
			k.Pasos = append(k.Pasos, max(0, ultimo-z.Int64N(8*dia)))
		}
		if k.Pasos = append(k.Pasos, max(0, ultimo)); z.IntN(3) == 0 {
			k.Pasos = append(k.Pasos, max(0, ultimo)+z.Int64N(2*dia))
		}
		slices.Sort(k.Pasos)
		if k.Fue = z.IntN(3) == 0; z.IntN(3) == 0 {
			k.Pocos = max(1, k.Pasos[z.IntN(len(k.Pasos))]+una(0, 1, -1, z.Int64N(3*dia), -z.Int64N(3*dia)))
		}
		c.Carreras = append(c.Carreras, k)
		w, ok := r.SemanaDeCarrera(k.Desde)
		if c.Semanas[k.ID] = &w; !ok {
			c.Semanas[k.ID] = nil
			continue
		}
		dentro := slices.DeleteFunc(slices.Clone(k.Pasos), func(ms int64) bool { return ms >= hasta })
		if w != e || len(dentro) == 0 || dentro[len(dentro)-1] < desde {
			continue // no tiene ningún paso en esa semana
		}
		// Lo que duró llega hasta el último paso de la semana o, si antes la tomó otra mesa sin la gente, hasta el último de antes: lo mismo que turnoCon, en interno/asiento.
		ultimo = k.Desde
		for _, ms := range dentro {
			if k.Pocos == 0 || ms < k.Pocos {
				ultimo = ms
			}
		}
		va[k.ID] = r.TurnoDe(k.ID, c.Sitios[k.Puesto], k.Fue, k.Desde, ultimo)
		c.Orden = append(c.Orden, k.ID)
	}
	slices.SortFunc(c.Orden, func(a, b string) int {
		if va[a].Antes(va[b]) {
			return -1
		}
		return 1
	})
	return c
}

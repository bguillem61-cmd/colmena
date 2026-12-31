package asiento

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	"colmena/interno/notas"
	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// casoDeComienzo es una carrera, aquellas a las que sigue y lo que se sabe de cada semana. Las semanas duran siete segundos.
type casoDeComienzo struct {
	Nombre   string
	E        uint32
	Carrera  string
	Carreras map[string]struct {
		ParteDe string `json:"parte_de"`
		SigueA  string `json:"sigue_a"`
		Huella  string
		Receta  string
		Abre    string  // «puesto», o cualquier otro
		Pasos   [][]any // [ms, huella, id], o [ms, "", id] si es un relevo
		Fin     bool
	}
	Parches [][]string           // por semana
	Pagadas map[string]string    // semana → carrera
	Notas   map[string][2]string // semana → carrera y apunte
	Sale    string               // vale, no o falta
}

func (x casoDeComienzo) sale(t *testing.T) string {
	puesto := common.HexToAddress("0x01")
	registros := func(id string) (*premios.Registros, bool) {
		c, ok := x.Carreras[id]
		if !ok {
			return nil, false
		}
		quien := puesto
		if c.Abre != "puesto" {
			quien = common.HexToAddress("0x02")
		}
		r := &premios.Registros{Conf: premios.Conf{ID: id, ParteDe: c.ParteDe, SigueA: c.SigueA, Huella: c.Huella, Receta: c.Receta}}
		for i, p := range c.Pasos {
			h := p[1].(string)
			r.Cadena = append(r.Cadena, &premios.Apunte{ID: p[2].(string), Ms: int64(p[0].(float64)), Huella: h, Paso: h != "", Quien: quien, Fin: c.Fin && i == len(c.Pasos)-1})
		}
		return r, true
	}
	c := Comienzos{Receta: "buena", Registros: registros, Parches: func(e uint32) []string { return x.Parches[min(int(e), len(x.Parches)-1)] },
		EpocaEn: func(seg int64) (uint32, bool) { return uint32(seg / 7), seg >= 0 }, Sentado: func(q common.Address, _ int64) bool { return q == puesto },
		Pagada: func(_ context.Context, e uint32) string { return x.Pagadas[strconv.Itoa(int(e))] },
		Nota: func(_ context.Context, e uint32) (*notas.Aprobada, error) {
			n, ok := x.Notas[strconv.Itoa(int(e))]
			if !ok {
				return nil, nil
			}
			return &notas.Aprobada{Nota: notas.Nota{Carrera: n[0], Apunte: n[1]}}, nil
		}}
	r, ok := registros(x.Carrera)
	if !ok {
		t.Fatal(x.Nombre, ": no está la carrera de la que se pregunta")
	}
	err := c.Vale(t.Context(), r, x.E)
	switch {
	case err == nil:
		return "vale"
	case errors.Is(err, ErrFaltaLaAnterior):
		return "falta"
	}
	t.Logf("%s: %v", x.Nombre, err)
	return "no"
}

// De dónde puede partir una carrera. Los casos son los mismos que mira el otro calculador (mejora/premios/semana.py, mal_comienzo), escrito aparte. Con RED_COMIENZOS=fichero,
// otros: pruebas/encadenar.py los fabrica al azar.
func TestDeDondeParteUnaCarrera(t *testing.T) {
	f := os.Getenv("RED_COMIENZOS")
	if f == "" {
		f = "../../mejora/premios/pruebas/comienzos.json"
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var l []casoDeComienzo
	if err := json.Unmarshal(b, &l); err != nil || len(l) == 0 {
		t.Fatal("no hay casos: ", err)
	}
	cuenta := map[string]int{}
	for _, x := range l {
		s := x.sale(t)
		if cuenta[s]++; s != x.Sale {
			t.Errorf("%s: sale «%s» y toca «%s»", x.Nombre, s, x.Sale)
		}
	}
	t.Logf("%d casos: %v", len(l), cuenta)
}

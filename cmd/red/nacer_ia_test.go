package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Una red puede nacer con otra de las IA que trae el programa: la campaña se escribe para su modelo, y se pagan sus carreras y no las de la de siempre.
func TestNacerConOtraIA(t *testing.T) {
	de := "../../despliegue/"
	b, err := leerTrabajoDeRed("../../spec/manifiestos/qwen3.6-35b-a3b.json,"+filepath.Join(de, "campanas/definitiva.json")+","+filepath.Join(de, "campanas/banco-definitivo.jsonl"), nil)
	if err != nil {
		t.Skipf("no están los ejercicios de la definitiva: %v", err)
	}
	for _, a := range aspirantes.Dentro() {
		ia, err := iaDeNacer(a.ID()[:8])
		if err != nil || ia.ID() != a.ID() {
			t.Fatal(err)
		}
		if ia, err = iaDeNacer(strings.ToUpper(a.Nombre)); err != nil || ia.ID() != a.ID() {
			t.Fatal(err)
		}
		suya, err := leerTrabajoDeRed(filepath.Join(de, "campanas/definitiva.json")+","+filepath.Join(de, "campanas/banco-definitivo.jsonl"), ia)
		if err != nil {
			t.Fatal(err)
		}
		var antes, c tipos.Campana
		if json.Unmarshal(b[1], &antes) != nil || json.Unmarshal(suya[1], &c) != nil {
			t.Fatal("la campaña no se entiende")
		}
		if antes.Manifiesto = c.Manifiesto; string(suya[0]) != a.Manifiesto || c.Manifiesto != sobre.ID([]byte(a.Manifiesto)) || antes != c || string(suya[2]) != string(b[2]) {
			t.Errorf("%s: cambia algo más que el modelo: %+v", a.Nombre, c)
		}
		if err := seAbrenCon(suya); err != nil {
			t.Error(err)
		}
		p := perfil.Perfiles["definitivo"]
		meta := p.Ensenar.Meta
		if err := ponerEnsenar(&p, 0, ia); err != nil || p.Ensenar.Receta != a.Receta || p.Ensenar.Vocabulario != a.Vocabulario || p.Ensenar.Meta != meta {
			t.Errorf("%v %+v", err, p.Ensenar)
		}
		if ponerEnsenar(&p, 5, ia) == nil {
			t.Error("en la de verdad se puede cambiar la meta")
		}
	}
	if perfil.Perfiles["definitivo"].Ensenar.Receta == aspirantes.Dentro()[1].Receta && perfil.Perfiles["definitivo"].Ensenar.Receta == aspirantes.Dentro()[0].Receta {
		t.Error("al elegir otra IA ha cambiado el perfil de todas las redes")
	}
	if _, err := iaDeNacer("otra"); err == nil || !strings.Contains(err.Error(), "4.000 millones") {
		t.Errorf("no dice cuáles hay: %v", err)
	}
	p := perfil.Perfiles["local"]
	if ponerEnsenar(&p, 0, &aspirantes.Aspirante{}) == nil || ponerEnsenar(&p, 700, nil) != nil || p.Ensenar.Parte != 700 || p.Ensenar.Meta != 700 {
		t.Errorf("en una prueba hay que decir la meta: %+v", p.Ensenar)
	}
}

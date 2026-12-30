package motor

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"colmena/interno/tipos"
)

// cortado deja de contestar cuando ya ha dado unas cuantas posiciones, como cuando una persona pregunta.
type cortado struct {
	Opciones
	quedan int
	pedida [][]int32 // con qué se le ha llamado
}

var errCorte = errors.New("corte")

func (c *cortado) Siguientes(ctx context.Context, f []int32) ([]Paso, error) {
	if c.quedan == 0 {
		return nil, errCorte
	}
	c.quedan--
	c.pedida = append(c.pedida, slices.Clone(f))
	return c.Opciones.Siguientes(ctx, f)
}

// Un repaso cortado en cualquier sitio y guardado en el disco da al seguir lo mismo que hecho de una vez: a mitad de un
// tramo, en su borde, en la última ficha y justo antes de comprobar el final. No se mira ninguna posición dos veces.
func TestRepasoReanudado(t *testing.T) {
	b := NuevaBase(variado{}, []int32{1}, []int32{0})
	finales, marcas := map[string]int{}, map[string]int{}
	for sem := range int64(60) {
		p := Peticion{Entrada: []int32{2, 5, int32(sem) + 9}, MaxFichas: 100, Muestreo: Muestreo{TMil: []int{1000, 700, 0}[sem%3], MinPMil: 100, K: 64, Semilla: sem, Marca: sem%4 == 0}}
		r, err := b.Generar(context.Background(), p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(r.Fichas); sem%2 == 1 && n > 3 { // y con algo cambiado: que haya qué sumar
			r.Fichas[n/2] = []int32{r.Fichas[n/2]%900 + 2, 0}[sem/2%2]
		}
		quiero, err := b.Revisar(context.Background(), p, r)
		if err != nil {
			t.Fatal(err)
		}
		finales[r.Fin]++
		marcas[quiero.Marca]++
		pasos := len(r.Fichas)
		if r.Fin == "eog" {
			pasos++
		}
		for corte := range pasos + 1 {
			x := &cortado{Opciones: b.Ops, quedan: corte}
			otra := Base{Ops: x, Fin: b.Fin, Prohibidas: b.Prohibidas}
			r.Avance = &Avance{}
			if _, err := otra.Revisar(context.Background(), p, r); corte < pasos && !errors.Is(err, errCorte) || corte == pasos && err != nil {
				t.Fatal(err)
			}
			if r.Avance.Hechas != corte {
				t.Fatalf("cortado en %d dice que va por la %d", corte, r.Avance.Hechas)
			}
			d, err := json.Marshal(r.Avance)
			if err != nil {
				t.Fatal(err)
			}
			r.Avance = &Avance{}
			if err := json.Unmarshal(d, r.Avance); err != nil {
				t.Fatal(err)
			}
			x.quedan = pasos - corte
			v, err := otra.Revisar(context.Background(), p, r)
			if err != nil || v != quiero {
				t.Fatalf("semilla %d, cortado en %d de %d: %v\n%+v\n%+v", sem, corte, pasos, err, v, quiero)
			}
			for i, f := range x.pedida {
				if len(f) != len(p.Entrada)+i {
					t.Fatalf("en el paso %d pide %d fichas", i, len(f))
				}
			}
		}
	}
	if len(finales) < 2 || marcas["fin"] == 0 || marcas["prohibida"] == 0 || marcas[""] == 0 {
		t.Fatal("la prueba no pasa por todo:", finales, marcas)
	}
}

// Un avance que no es de esta respuesta no se aprovecha, y mientras se repasa se avisa de vez en cuando para guardarlo.
func TestAvanceAjeno(t *testing.T) {
	b := NuevaBase(mentira{1000}, nil, nil)
	p := Peticion{Entrada: []int32{2, 5, 9}, MaxFichas: 80, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 77}}
	r, err := b.Generar(context.Background(), p, nil)
	if err != nil || len(r.Fichas) != 80 {
		t.Fatal(err, len(r.Fichas))
	}
	quiero := revisa(t, b, p, r.Fichas, r.Fin)
	quiero.Dicha = r.W
	for _, a := range []Avance{{Hechas: 200, Lp: make([]byte, 200)}, {Hechas: -1}, {Hechas: 40, SumaM: 9}, {Hechas: 3, Lp: make([]byte, 2)}} {
		var guardadas []int
		a.Guardar = func() { guardadas = append(guardadas, a.Hechas) }
		r.Avance = &a
		if v, err := b.Revisar(context.Background(), p, r); err != nil || v != quiero {
			t.Fatalf("%v\n%+v\n%+v", err, v, quiero)
		}
		if !slices.Equal(guardadas, []int{tipos.PosicionesTramo, 2 * tipos.PosicionesTramo}) {
			t.Fatal("se guarda en", guardadas)
		}
	}
}

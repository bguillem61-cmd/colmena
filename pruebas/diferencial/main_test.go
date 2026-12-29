package main

import (
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Comparar dos calculadores solo dice algo si las épocas inventadas pasan de verdad por cada regla.
func TestPasaPorTodasLasReglas(t *testing.T) {
	n := 160
	if testing.Short() {
		n = 60
	}
	falta := map[string]bool{}
	for _, m := range []string{ // de por qué no cobra un recibo, y de lo que se ve en los resúmenes
		"ya contaba otro", "el árbitro repitió", "de la empresa", "fáciles de adivinar", "no le salió lo mismo", "otro trabajo de este ordenador", "repasó mal un trabajo de otra persona",
		"nadie llegó a comprobar ningún", "nueve veces", "lista de ejercicios", "otro modelo", "seguidas", "respuestas por tarea", "ejercicio que tocaba",
		"más trabajo del que cabe", "vacía", "de baja", "más tareas de las que", "por largo",
		"un recibo que cobra", "un repaso que cobra", "un repaso de un árbitro", "sin ningún árbitro", "con historia", "sin historia", "historia de nadie", "historia de una cuenta", "historia de dos", "sin informe",
	} {
		falta[m] = true
	}
	hay := func(s string) {
		for m := range falta {
			if strings.Contains(s, m) {
				delete(falta, m)
			}
		}
	}
	for i := range n {
		c, k := uno(1000 + i)
		for _, f := range k.Filas {
			switch {
			case f.PorQueCero != "":
				hay(f.PorQueCero)
			case f.Tipo == tipos.TDictamen:
				hay("un repaso que cobra")
			default:
				hay("un recibo que cobra")
			}
		}
		if c.Historia.Ref == nil {
			hay("sin historia")
		} else {
			hay([]string{"historia de nadie", "historia de una cuenta", "historia de dos", "con historia"}[min(len(c.Historia.Puntos), 3)])
		}
		for _, o := range c.Objetos {
			var d tipos.Dictamen
			if _, err := sobre.AbrirEn(o.S, tipos.TDictamen, &d); o.T == tipos.TDictamen && err == nil && slices.Contains(c.Red.Arbitros, d.Nodo) {
				hay("un repaso de un árbitro")
			}
		}
		if c.Motivo != "" {
			hay("sin informe")
		} else if !slices.ContainsFunc(c.Objetos, func(o objeto) bool { return o.T == tipos.TArbitraje }) {
			hay("sin ningún árbitro")
		}
		if r, err := libro.LeerResumen([]byte(c.Resumen)); err != nil || (r.Ref < 0) != (c.Historia.Ref == nil) {
			t.Fatalf("caso %d: %v", 1000+i, err)
		}
	}
	if len(falta) > 0 && !testing.Short() {
		t.Fatalf("en %d épocas no aparece nunca: %v", n, falta)
	}
	t.Logf("sin aparecer: %v", falta)
}

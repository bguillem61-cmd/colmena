package premios

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

// Contar las respuestas repetidas con ficheros da lo mismo que con todas en la memoria, haya las que haya, y no deja nada en el disco.
func TestLasRepetidasSeCuentanIgualEnElDisco(t *testing.T) {
	defer func(n int) { enMemoria = n }(enMemoria)
	for semilla := range uint64(40) {
		z := rand.New(rand.NewPCG(semilla, 3))
		var todos [][]ejercicio
		for range 1 + z.IntN(60) {
			var es []ejercicio
			for range z.IntN(12) {
				e := ejercicio{hueco: uint64(z.IntN(3))<<31 | uint64(z.IntN(4))*511 + uint64(z.IntN(70)), ensena: z.IntN(4) > 0}
				for range 4 {
					f := make([]int64, z.IntN(4))
					for i := range f {
						f[i] = int64(z.IntN(6)) // se repiten a menudo, también en el mismo aporte
					}
					e.respuestas = append(e.respuestas, f)
				}
				es = append(es, e)
			}
			todos = append(todos, es)
		}
		nueva := func() *carrera { return &carrera{huecos: gastados{}, vistas: map[[32]byte]bool{}} }
		var deSiempre []int64
		c := nueva()
		for _, es := range todos {
			deSiempre = append(deSiempre, c.contar(es))
		}
		for _, enMemoria = range []int{1 << 30, 100, 1} {
			dir := t.TempDir()
			if err := os.Mkdir(dir+"/"+carpetaDe+"vieja", 0o755); err != nil {
				t.Fatal(err)
			}
			c, v := nueva(), &respuestas{dir: dir}
			var as []*aporte
			for _, es := range todos {
				as = append(as, &aporte{})
				if err := v.contar(c, es, as[len(as)-1]); err != nil {
					t.Fatal(err)
				}
			}
			if err := v.sumar(); err != nil {
				t.Fatal(err)
			}
			v.cerrar()
			var salen []int64
			for _, a := range as {
				salen = append(salen, a.fichas)
			}
			if !slices.Equal(salen, deSiempre) {
				t.Fatalf("semilla %d, con %d en memoria: %v, y son %v", semilla, enMemoria, salen, deSiempre)
			}
			if l, _ := os.ReadDir(dir); v.fs != nil && len(l) != 0 {
				t.Errorf("deja %v en el disco", l)
			}
		}
	}
}

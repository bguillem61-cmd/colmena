package asiento

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"colmena/interno/premios/falsa"
)

// Inventarse carreras no deja sin cobrar a quien enseña. Es el ataque del 31-12-2026: ocho mesas que contestan sin haber dado un paso ocupaban los ocho sitios que
// tenía cada puesto para guardar registros, la carrera de verdad ya no cabía en ninguno y la semana se cerraba sin pagar a nadie. Aquí van cuarenta, y la mitad con
// pasos firmados por quien las inventa.
func TestLasCarrerasInventadasNoQuitanElSitio(t *testing.T) {
	x := nuevaAula(t, nil)
	var humo []string
	for i := range 40 {
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("humo ", i), x.alumno(fmt.Sprint("listo ", i%7)), "")
		if i%2 == 1 {
			c.Paso(x.ms(0, 0.1), false, []falsa.Aporte{{Quien: x.alumno("listo 1"), Fichas: 5000, Por: x.alumno("listo 2")}})
		}
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		humo = append(humo, s.URL)
	}
	x.todas(humo...)
	for i := range x.g {
		x.g[i].Paso(t.Context())
		if n := len(x.g[i].Todas()); n > 4 {
			t.Fatalf("el puesto %d guarda %d carreras inventadas", i, n)
		}
	}
	buena, u := x.carrera("la de verdad", x.r.Puestos[2], 0, 100)
	x.todas(append(humo, u)...)
	x.epoca(0, x.nodos(3))
	x.alCorte(0)
	x.madurar(0)
	x.hastaPagada(0, 60)
	tienen := 0
	for i := range x.g {
		if _, ok := x.g[i].La(buena.ID); ok {
			tienen++
		}
	}
	if y := x.iguales(0).Ensenado; y == nil || y.Carrera != buena.ID || y.T != 400 || len(y.Cuentas) != 2 {
		t.Fatalf("guardan la carrera de verdad %d de 9 puestos, y se paga %+v", tienen, y)
	}
}

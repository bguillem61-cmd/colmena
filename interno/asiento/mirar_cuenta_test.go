package asiento

import (
	"reflect"
	"testing"

	"colmena/interno/libro"
)

// Al mirar su cuenta, quien lleva un año tiene cincuenta semanas cobradas. De cada una se lee solo el final de sus cuentas: enteras son decenas de megas, y cada mirada tendría ocupado al puesto muchos segundos. Lo que se
// le enseña, y con lo que cobra, es lo mismo.
func TestMirarUnaCuentaNoLeeLasSemanasEnteras(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	a := b.as[4]
	s, _, err := a.alm.epoca(0)
	if err != nil {
		t.Fatal(err)
	}
	texto, err := a.Resumen(0, s.Datos)
	if err != nil || libro.EsCola(texto) {
		t.Fatal("el puesto tenía que guardarlas enteras", err)
	}
	enteras, err := libro.LeerResumen(texto)
	if err != nil {
		t.Fatal(err)
	}
	a.leidos.l = nil
	v, err := a.Cuenta(t.Context(), nodos[0].DirCuenta())
	if err != nil || len(v.Pagos) != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	r, err := a.resumenPagado(0, s.Datos)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Cola {
		t.Error("ha leído las cuentas enteras")
	}
	if r.Datos != enteras.Datos || r.Raiz() != enteras.Raiz() || !reflect.DeepEqual(r.Pagos, enteras.Pagos) || !reflect.DeepEqual(r.Usados, enteras.Usados) {
		t.Error("del final no sale lo mismo que de las enteras")
	}
	for _, n := range nodos {
		p, h, ok := r.Prueba(n.DirCuenta())
		q, g, ok2 := enteras.Prueba(n.DirCuenta())
		if !ok || !ok2 || !reflect.DeepEqual(p, q) || !reflect.DeepEqual(h, g) {
			t.Errorf("la prueba para cobrar no es la misma: %v %v", p, q)
		}
	}
}

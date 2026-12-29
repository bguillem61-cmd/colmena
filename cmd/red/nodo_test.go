package main

import (
	"testing"

	"colmena/interno/nodo"
)

// Lo que hace un voluntario no cuenta hasta que otros lo comprueban, y eso se dice siempre.
func TestLoEntregadoEstaPorComprobar(t *testing.T) {
	s := lineaDeEstado(nodo.Estado{Detalle: "Espero el próximo turno.", Aviso: "El reloj va mal.", Pendientes: 2,
		Hoy: nodo.CuentaDelDia{Tareas: 12, Repasos: 3, Fichas: 4512}})
	if s != "Espero el próximo turno. El reloj va mal. Entregado hoy, pendiente de comprobar: 12 tareas, 3 repasos, 4512 fichas. Por entregar: 2." {
		t.Fatal(s)
	}
}

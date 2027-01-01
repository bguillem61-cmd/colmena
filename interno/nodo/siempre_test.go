package nodo

import (
	"testing"
	"time"
)

// Lo hecho desde el primer día no se borra al cambiar de día ni al cerrar el programa; lo de hoy, al cambiar de día, sí.
func TestCuentaDeSiempre(t *testing.T) {
	dir := t.TempDir()
	d, err := abrirDisco(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := &Nodo{disco: d, rel: horaFija(time.Date(2027, 1, 1, 23, 0, 0, 0, time.UTC))}
	dia1 := n.dia()
	n.estado.Hoy = d.cuentaDelDia(dia1)
	n.estado.Siempre = d.cuentaDeSiempre(n.estado.Hoy)
	n.contar(func(c *CuentaDelDia) { c.Tareas += 3; c.Segundos += 60 })
	n.rel = horaFija(time.Date(2027, 1, 2, 0, 5, 0, 0, time.UTC))
	n.contar(func(c *CuentaDelDia) { c.Tareas++; c.Repasos += 2 })
	if h, s := n.estado.Hoy, n.estado.Siempre; h.Tareas != 1 || h.Repasos != 2 || h.Segundos != 0 || s.Tareas != 4 || s.Repasos != 2 || s.Segundos != 60 || s.Dia != dia1 {
		t.Fatalf("hoy %+v, siempre %+v", h, s)
	}
	otro, err := abrirDisco(dir) // se cierra el programa y se vuelve a abrir
	if err != nil {
		t.Fatal(err)
	}
	if s := otro.cuentaDeSiempre(otro.cuentaDelDia(n.dia())); s != n.estado.Siempre {
		t.Fatalf("tras reabrir: %+v y era %+v", s, n.estado.Siempre)
	}
	// Quien viene de un programa que no la llevaba empieza por lo que ya llevaba hoy.
	viejo, err := abrirDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := viejo.escribirJSON(viejo.ruta("hoy.json"), CuentaDelDia{Dia: dia1, Tareas: 7}); err != nil {
		t.Fatal(err)
	}
	if s := viejo.cuentaDeSiempre(viejo.cuentaDelDia(dia1)); s.Tareas != 7 || s.Dia != dia1 {
		t.Fatalf("desde un programa de antes: %+v", s)
	}
}

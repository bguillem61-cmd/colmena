//go:build pruebas

package nodo

import (
	"context"
	"testing"
	"time"

	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
)

// Al cerrarse para abrir la versión nueva no se da de baja: la que se abre sigue con la misma alta y trabaja en el turno siguiente. Si se despidiera, para ese turno ya no podría firmar otra y lo perdería entero.
func TestAlActualizarseNoPierdeElTurnoSiguiente(t *testing.T) {
	c := nuevoCampo(t, 1, 4, 1, 60, 1) // turnos de 12 s
	k, cuenta, dir := falsos.Clave(), falsos.Clave(), t.TempDir()
	altas := func() (l []tipos.Nodo) {
		for _, s := range c.red.Finales(tipos.TNodo) {
			var n tipos.Nodo
			sobre.AbrirEn(s, tipos.TNodo, &n)
			l = append(l, n)
		}
		return l
	}
	hizo := func(turno uint64) bool {
		for _, s := range c.red.Finales(tipos.TRecibo) {
			var r tipos.Recibo
			if sobre.AbrirEn(s, tipos.TRecibo, &r); r.Turno == turno {
				return true
			}
		}
		return false
	}
	viejo, err := Nuevo(c.config(k, cuenta, dir, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cerrar := context.WithCancelCause(context.Background())
	hecho := make(chan error, 1)
	go func() { hecho <- viejo.Correr(ctx) }()
	hastaQue(t, "de alta", 40*time.Second, func() bool { return len(altas()) == 1 })
	desde := altas()[0].Desde
	hastaQue(t, "empieza su turno", 20*time.Second, func() bool { return viejo.turno() >= desde })
	turno := viejo.turno()
	cerrar(versiones.ErrSeActualiza)
	select {
	case err := <-hecho:
		if err != nil {
			t.Fatal(err) // es un cierre como otro
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no se cierra")
	}
	c.poner(c.config(k, cuenta, dir, 1, 0))
	hastaQue(t, "trabaja en el turno siguiente", 40*time.Second, func() bool { return hizo(turno + 1) })
	if l := altas(); len(l) != 1 {
		t.Errorf("ha firmado otra: %+v", l)
	}
}

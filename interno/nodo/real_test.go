//go:build pruebas

package nodo

import (
	"context"
	"os"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/motor"
	"colmena/interno/puerta/falsos"
	"colmena/interno/tipos"
)

// TestReal usa el motor y el modelo de verdad, el azar público de verdad y turnos reales de 42 s. Dos
// ordenadores comparten el único motor, hacen sus tareas y se repasan. Solo se ejecuta si se pide:
//
//	RED_REAL=1 RED_MOTOR=<carpeta> RED_MODELO=<fichero.gguf> RED_MANIFIESTO=<json> \
//	  flock /tmp/modelo.lock go test -tags pruebas -run TestReal -v ./interno/nodo
func TestReal(t *testing.T) {
	if os.Getenv("RED_REAL") == "" {
		t.Skip("necesita el modelo de verdad")
	}
	bm, err := os.ReadFile(os.Getenv("RED_MANIFIESTO"))
	if err != nil {
		t.Fatal(err)
	}
	drand := azar.Nuevo()
	const intentos, maxFichas = 2, 32
	c := campoCon(t, falsos.NuevaRedCon(bm, drand, 1, 14, intentos, maxFichas), 2)
	m, err := motor.AbrirLlama(motor.CfgLlama{Manifiesto: c.red.Manifiesto, Carpeta: os.Getenv("RED_MOTOR"), Modelo: os.Getenv("RED_MODELO"), Datos: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Cerrar()
	var vs []*voluntario
	for range 2 {
		cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
		cf.Motor, cf.Azar = m, drand
		vs = append(vs, c.poner(cf))
	}
	fin := time.Now().Add(230 * time.Second)
	for len(c.red.Finales(tipos.TDictamen)) < 2 && time.Now().Before(fin) {
		time.Sleep(time.Second)
	}
	for _, v := range vs {
		e := v.n.Estado()
		t.Logf("%s: %d tareas, %d repasos, %d fichas, %.1f fichas/s. Último error: %q", v.n.Dir()[:8], e.Hoy.Tareas, e.Hoy.Repasos, e.Hoy.Fichas, float64(e.VelocidadMil)/1000, e.UltimoError)
		if err := v.parar(); err != nil {
			t.Error(err)
		}
	}
	for id, s := range c.red.Finales(tipos.TRecibo) {
		o, err := c.red.Reglas.Leer(s)
		if err != nil || o.Recibo.Malo != "" {
			t.Fatalf("recibo no válido: %v %+v", err, o)
		}
		var r tipos.Recibo
		c.leerCuerpo(s, &r)
		for _, x := range r.Tareas[0].R {
			txt, _ := m.Texto(context.Background(), x.F)
			t.Logf("turno %d %s %s (%s, %d fichas): %q", r.Turno, id[:8], r.Tareas[0].E, x.X, len(x.F), txt)
		}
	}
	ds := c.dictamenes()
	for _, d := range ds {
		t.Logf("repaso de %s: %s (n=%d m=%d w=%d d=%d %q)", d.Recibo[:8], d.Veredicto, d.Revision.N, d.Revision.SumaM, d.Revision.SumaW, d.Revision.MaxD, d.Revision.Marca)
		if d.Veredicto != "bien" {
			t.Errorf("un trabajo honrado marcado «%s»", d.Veredicto)
		}
	}
	if len(ds) < 2 {
		t.Errorf("solo %d repasos", len(ds))
	}
}

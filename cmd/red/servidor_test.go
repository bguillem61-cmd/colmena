package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/tipos"
)

func TestSoloSirveLoAcordado(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"descargas.json", "orden.json", "claves.json", "red.json"} {
		os.WriteFile(filepath.Join(d, n), []byte("{}"), 0o600)
	}
	s := soloEstos{d, ficherosPublicos}
	for _, n := range []string{"/descargas.json", "/orden.json"} { // con el segundo se sabe si un servidor ha obedecido
		if f, err := s.Open(n); err != nil {
			t.Fatal(err)
		} else {
			f.Close()
		}
	}
	for _, n := range []string{"/claves.json", "/red.json", "/", "/../claves.json", "/x/../claves.json", "claves.json", "/hechos.json"} {
		if f, err := s.Open(n); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v %v", n, f, err)
		}
	}
	var _ http.FileSystem = s
}

func TestDiarioNoCrece(t *testing.T) {
	d := &diario{max: 10}
	for i := range 100 {
		fmt.Fprintf(d, "línea %d\n", i)
	}
	if l := d.lineas(); len(l) != 10 || l[9] != "línea 99" || l[0] != "línea 90" {
		t.Fatal(l)
	}
}

// motorDePrueba tarda lo que se le diga y respeta la cancelación.
type motorDePrueba struct {
	motor.Motor
	orden chan string
}

func (m motorDePrueba) Info() motor.Info { return motor.Info{Motor: "prueba", MaxCtx: 7} }
func (m motorDePrueba) Cerrar() error    { return nil }
func (m motorDePrueba) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	select {
	case <-time.After(time.Duration(p.MaxFichas) * time.Millisecond):
		m.orden <- fmt.Sprint(p.MaxFichas)
		return motor.Respuesta{Fin: "eog"}, nil
	case <-ctx.Done():
		return motor.Respuesta{}, ctx.Err()
	}
}

// El motor de un servidor puede tardar en llegar; quien lo pide espera. Las personas pasan delante.
func TestMotorCompartido(t *testing.T) {
	f := nuevoMotorFuturo(tipos.Manifiesto{Motor: "b1"})
	if f.tareas().Info().Motor != "b1" {
		t.Fatal("antes de arrancar se conoce el motor acordado")
	}
	c, fin := context.WithTimeout(context.Background(), 30*time.Millisecond)
	if _, err := f.tareas().Generar(c, motor.Peticion{}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	fin()
	m := motorDePrueba{orden: make(chan string, 9)}
	hecho := make(chan error, 2)
	go func() {
		_, err := f.tareas().Generar(context.Background(), motor.Peticion{MaxFichas: 300}, nil)
		hecho <- err
	}()
	time.Sleep(20 * time.Millisecond)
	f.poner(m)
	time.Sleep(60 * time.Millisecond)
	go func() {
		_, err := f.personas().Generar(context.Background(), motor.Peticion{MaxFichas: 50}, nil)
		hecho <- err
	}()
	for range 2 {
		if err := <-hecho; err != nil {
			t.Fatal(err)
		}
	}
	if a, b := <-m.orden, <-m.orden; a != "50" || b != "300" {
		t.Fatal("orden:", a, b)
	}
	f.Cerrar()
}

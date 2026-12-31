package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/vigencias"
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
	cual     string
	orden    chan string
	abiertas *atomic.Int32
}

func (m motorDePrueba) Info() motor.Info {
	return motor.Info{Motor: "prueba", Modelo: m.cual, MaxCtx: 7}
}
func (m motorDePrueba) Cerrar() error { m.abiertas.Add(-1); return nil }
func (m motorDePrueba) Fichas(context.Context, string) ([]int32, error) {
	return []int32{1}, nil
}
func (m motorDePrueba) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	select {
	case <-time.After(time.Duration(p.MaxFichas) * time.Millisecond):
		m.orden <- fmt.Sprint(m.cual, p.MaxFichas)
		return motor.Respuesta{Fin: "eog"}, nil
	case <-ctx.Done():
		return motor.Respuesta{}, ctx.Err()
	}
}

// Si la IA que pasa a usar la red no está aquí todavía, se sigue contestando con la de antes, que no se borra, y se pasa a la nueva en cuanto llega.
func TestMientrasNoLlegaLaNuevaContestaLaDeAntes(t *testing.T) {
	ctx, fin := context.WithTimeout(t.Context(), time.Minute)
	defer fin()
	x := nuevaIADeTodos(perfil.Red{Perfil: perfil.Perfiles["local"]}, t.TempDir(), "", func(string) [][]byte { return nil }, slog.New(slog.DiscardHandler))
	x.empieza = 20 * time.Millisecond
	vieja, nueva := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var abiertas atomic.Int32
	llega := func(sha, cual string) {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.listas[sha] = func(context.Context) (motor.Motor, error) {
			if abiertas.Add(1) != 1 {
				t.Error("hay dos IA a la vez en la memoria")
			}
			return motorDePrueba{cual: cual, abiertas: &abiertas}, nil
		}
	}
	llega(vieja, "vieja")
	var usa atomic.Value
	usa.Store(vieja)
	s := enUso{func() vigencias.Vigencia {
		return vigencias.Vigencia{Trabajos: []vigencias.Trabajo{{Manifiesto: usa.Load().(string)}}}
	}, func() []vigencias.Vigencia { return nil }}
	var con []string
	x.contestar(ctx, nodo.Config{}, s, func(ctx context.Context, c nodo.Config) error {
		con = append(con, fmt.Sprintf("%s %.1s", c.Motor.Info().Modelo, c.Con))
		switch len(con) {
		case 1: // la red cambia de IA
			usa.Store(nueva)
		case 2:
			if !x.hace(vieja) || x.hace(nueva) || c.Basta() {
				t.Errorf("no sabe con cuál contesta: %v %v %v", x.hace(vieja), x.hace(nueva), c.Basta())
			}
			llega(nueva, "nueva")
			for ctx.Err() == nil && !c.Basta() {
				time.Sleep(5 * time.Millisecond)
			}
		case 3:
			if x.hace(vieja) {
				t.Error("la de antes ya no hace falta")
			}
			fin()
		}
		return nodo.ErrOtroModelo
	}, slog.New(slog.DiscardHandler))
	if quiero := []string{"vieja ", "vieja a", "nueva "}; !slices.Equal(con, quiero) {
		t.Errorf("ha contestado con %q, y es %q", con, quiero)
	}
}

// Quien trabaja para la red no se apaga porque la IA nueva tarde en poderse bajar; si lo que falla es lo primero, sí lo dice y acaba.
func TestQuienTrabajaEsperaALaIANueva(t *testing.T) {
	sin := errors.New("no llega")
	pasa := []error{nodo.ErrOtroModelo, sin, sin, nil}
	veces := 0
	una := func() error { veces++; return pasa[veces-1] }
	if err := siempre(t.Context(), una, time.Millisecond, slog.New(slog.DiscardHandler)); err != nil || veces != 4 {
		t.Error(err, veces)
	}
	pasa, veces = []error{sin, nil}, 0
	if err := siempre(t.Context(), una, time.Millisecond, slog.New(slog.DiscardHandler)); !errors.Is(err, sin) || veces != 1 {
		t.Error(err, veces)
	}
}

// En un servidor hay una sola IA en memoria aunque el árbitro necesite la de antes y las personas la de ahora. Las personas pasan
// delante, y no se cambia otra vez de IA hasta que llevan un rato calladas.
func TestUnaSolaIAEnMemoria(t *testing.T) {
	red := perfil.Red{Perfil: perfil.Perfiles["local"]}
	x := nuevaIADeTodos(red, "", "", nil, slog.New(slog.DiscardHandler))
	orden := make(chan string, 9)
	var abiertas, veces atomic.Int32
	vieja, nueva := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for sha, cual := range map[string]string{vieja: "vieja", nueva: "nueva"} {
		x.listas[sha] = func(context.Context) (motor.Motor, error) {
			if abiertas.Add(1) != 1 {
				t.Error("hay dos IA a la vez en la memoria")
			}
			veces.Add(1)
			return motorDePrueba{cual: cual, orden: orden, abiertas: &abiertas}, nil
		}
	}
	hecho := make(chan error, 2)
	usa := func(m motor.Motor, ms int) {
		_, err := m.Generar(context.Background(), motor.Peticion{MaxFichas: ms}, nil)
		hecho <- err
	}
	go usa(x.tareas(vieja), 300)
	time.Sleep(60 * time.Millisecond)
	for i := range 2 { // la segunda pregunta llega enseguida: no hay que abrir nada
		usa(x.personas(nueva), 50)
		if err := <-hecho; err != nil || <-orden != "nueva50" || veces.Load() != 2 {
			t.Fatal(i, err, veces.Load())
		}
		time.Sleep(60 * time.Millisecond)
	}
	if i := x.personas(nueva).Info(); i.Modelo != "nueva" || i.MaxCtx != 7 {
		t.Fatalf("%+v", i)
	}
	if err := <-hecho; err != nil || <-orden != "vieja300" || veces.Load() != 3 {
		t.Fatal(err, veces.Load())
	}
	// Días antes de un cambio se ensaya la nueva y se vuelve a la de ahora.
	usa(x.personas(nueva), 1)
	<-hecho
	<-orden
	x.mu.Lock()
	x.hablo = time.Time{}
	x.mu.Unlock()
	antes := veces.Load()
	if err := x.ensayar(context.Background(), vieja); err != nil || x.cual != nueva || veces.Load() != antes+2 {
		t.Fatal(err, x.cual, veces.Load()-antes)
	}
	// Si el cambio llega mientras se ensaya, se queda abierta la nueva: volver a la de antes haría esperar a la siguiente persona a que se cargue otra vez.
	abrir := x.listas[vieja]
	x.mu.Lock()
	x.hablo = time.Time{}
	x.listas[vieja] = func(ctx context.Context) (motor.Motor, error) {
		x.mu.Lock()
		x.charla = vieja
		x.mu.Unlock()
		return abrir(ctx)
	}
	x.mu.Unlock()
	antes = veces.Load()
	if err := x.ensayar(context.Background(), vieja); err != nil || x.cual != vieja || veces.Load() != antes+1 {
		t.Fatal("vuelve a la de antes: ", err, x.cual, veces.Load()-antes)
	}
	x.listas[vieja] = abrir

	// Si una no arranca, a la persona se le dice enseguida; el árbitro espera, porque un fallo le haría dar el trabajo por imposible.
	rota := strings.Repeat("c", 64)
	abre := func(context.Context) (motor.Motor, error) { return nil, errors.New("sin memoria") }
	x.listas[rota] = abre
	if _, err := x.personas(rota).Generar(context.Background(), motor.Peticion{}, nil); !errors.Is(err, errNoAbre) {
		t.Fatal(err)
	}
	x.mu.Lock()
	x.listas[rota], x.hablo = abre, time.Time{}
	x.mu.Unlock()
	c, fin := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer fin()
	if _, err := x.tareas(rota).Generar(c, motor.Peticion{}, nil); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errNoAbre) {
		t.Fatal(err)
	}
	x.Cerrar()
	if abiertas.Load() != 0 {
		t.Fatal("se ha quedado una abierta")
	}
	if _, err := x.tareas(vieja).Generar(context.Background(), motor.Peticion{}, nil); err == nil {
		t.Fatal("cerrada, no se vuelve a abrir")
	}
}

// A un servidor no se puede entrar: lo que le queda de disco y de memoria solo se ve con el diagnóstico firmado.
func TestElDiagnosticoDiceElDiscoYLaMemoria(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("los servidores son Linux")
	}
	m := maquinaDe(t.TempDir())().(map[string]uint64)
	if m["disco"] == 0 || m["disco_libre"] == 0 || m["disco_libre"] > m["disco"] || m["memoria"] == 0 || m["memoria_libre"] == 0 || m["memoria_libre"] > m["memoria"] {
		t.Fatal(m)
	}
}

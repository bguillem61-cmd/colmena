package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/versiones"
)

// lento tarda en parar, como quien entrega lo que tenía a medias.
type lento struct {
	ensenanteDePrueba
	tarda time.Duration
}

func (x *lento) Correr(ctx context.Context) error {
	x.pon(ensenar.Escribiendo, true)
	<-ctx.Done()
	x.pon(ensenar.Parando, true)
	time.Sleep(x.tarda)
	return ctx.Err()
}

func conLento(tarda time.Duration, cambiar func(*Config)) func(*Config, *montaje) {
	return func(c *Config, _ *montaje) {
		c.Ensenar = &Ensenanza{Puede: func() ensenar.Respuesta { return ensenar.Respuesta{Puede: true} }, Bajado: func() int64 { return 0 },
			Nuevo: func(func(context.Context) error) (Ensenante, error) { return &lento{tarda: tarda}, nil }}
		if cambiar != nil {
			cambiar(c)
		}
	}
}

// Una copia del programa en otro proceso, para las pruebas de abajo. Con RED_COPIA=vieja enseña, y tarda en parar lo que dice RED_TARDA. Si recibe una línea, se actualiza a la que dice: esa es la otra copia.
func TestCopiaAparte(t *testing.T) {
	que, dir := os.Getenv("RED_COPIA"), os.Getenv("RED_DONDE")
	if que == "" {
		t.Skip("solo la lanza otra prueba")
	}
	tarda, err := time.ParseDuration(os.Getenv("RED_TARDA"))
	if err != nil {
		t.Fatal(err)
	}
	m := preparar(t, dir, conLento(tarda, func(c *Config) { c.Esperar = que == "nueva, que espera" }))
	if que == "vieja" {
		go func() {
			for m.a.Ensena("2026-12-30") != nil || m.a.Estado().Ensenar.Fase != ensenar.Escribiendo {
				time.Sleep(50 * time.Millisecond)
			}
			println("ENSEÑA")
			b, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil {
				return
			}
			instalarla = func(_ context.Context, ruta, _ string, _ []string) error {
				return copia("nueva, que espera", dir, "0s").Start()
			}
			h := sha256.Sum256([]byte("un paquete"))
			m.a.mu.Lock()
			m.a.avisos.local = true
			m.a.mu.Unlock()
			if err := m.a.instalarVersion(&oferta{hallada: hallada{Ficha: versiones.Ficha{Version: "0.2.0", Caduca: time.Now().Add(time.Hour).Unix()}},
				fich: versiones.Fichero{Nombre: "red.tar.gz", Bytes: 10, Sha256: hex.EncodeToString(h[:]), Fuentes: []string{strings.TrimSpace(b)}}}); err != nil {
				println(err.Error())
			}
		}()
	}
	if err := m.a.Correr(t.Context()); err != nil && !errors.Is(err, ErrYaAbierto) {
		t.Fatal(err)
	}
}

func copia(que, dir, tarda string) *exec.Cmd {
	c := exec.Command(os.Args[0], "-test.run=^TestCopiaAparte$", "-test.timeout=10m")
	c.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RED_") }), "RED_COPIA="+que, "RED_DONDE="+dir, "RED_TARDA="+tarda)
	return c
}

// Ana enseña, y actualiza o cierra y vuelve a abrir enseguida. Entregar lo hecho tarda 45 segundos: antes la copia nueva se cansaba de esperar, le enseñaba la página de la vieja, y un rato después no quedaba ninguna.
func TestSiempreQuedaUnaAbierta(t *testing.T) {
	if testing.Short() {
		t.Skip("tarda casi un minuto")
	}
	for _, como := range []string{"actualiza", "cierra y vuelve a abrir"} {
		t.Run(como, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			vieja := copia("vieja", dir, "45s")
			dice, err := vieja.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			manda, err := vieja.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := vieja.Start(); err != nil {
				t.Fatal(err)
			}
			defer vieja.Process.Kill()
			for l := bufio.NewScanner(dice); ; {
				if !l.Scan() {
					t.Fatal("la vieja no llega a enseñar")
				}
				if l.Text() == "ENSEÑA" {
					break
				}
			}
			i, err := leerInstancia(dir)
			if err != nil {
				t.Fatal(err)
			}
			empezo := time.Now()
			if como == "actualiza" {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("un paquete")) }))
				defer s.Close()
				if _, err := manda.Write([]byte(s.URL + "\n")); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := i.pedir(t.Context(), "salir"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second)
				nueva := copia("nueva", dir, "0s")
				if err := nueva.Start(); err != nil {
					t.Fatal(err)
				}
				go nueva.Wait()
			}
			if err := vieja.Wait(); err != nil || time.Since(empezo) < 40*time.Second {
				t.Fatalf("la vieja se ha cerrado en %s: %v", time.Since(empezo), err)
			}
			for fin := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				if j, err := leerInstancia(dir); err == nil && j.PID != i.PID {
					if _, err := j.pedir(t.Context(), "abrir"); err == nil {
						defer CerrarAbierto(context.Background(), dir, func(string) {})
						return
					}
				}
				if time.Now().After(fin) {
					t.Fatal("no queda ninguna copia abierta")
				}
			}
		})
	}
}

// Mientras se cierra, a quien pide su página le dice que se está cerrando, y «red cerrar» espera a que acabe. Si no acaba nunca, las dos se cansan y dicen qué hacer.
func TestCerrandoLoDice(t *testing.T) {
	defer func(a, b time.Duration) { esperaCierre, esperaRespuesta = a, b }(esperaCierre, esperaRespuesta)
	esperaRespuesta = 50 * time.Millisecond
	m := montar(t, t.TempDir(), conLento(1500*time.Millisecond, nil))
	m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`)
	m.hasta("enseñando", func(e Estado) bool { return e.Ensenar != nil && e.Ensenar.Fase == ensenar.Escribiendo })
	i, err := leerInstancia(m.dir)
	if err != nil {
		t.Fatal(err)
	}
	m.manda("/local/salir", "{}")
	for {
		if _, err = i.pedir(t.Context(), "abrir"); err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("no dice que se está cerrando: %v", err)
	}
	esperaCierre = 0
	otra := preparar(t, m.dir, nil)
	ctx, fin := context.WithTimeout(t.Context(), 10*time.Second)
	defer fin()
	if err := otra.a.Correr(ctx); err == nil || !strings.Contains(err.Error(), "reinicia el ordenador") {
		t.Errorf("si no acaba de cerrarse hay que decir qué hacer: %v", err)
	}
	esperaCierre = time.Minute
	empezo := time.Now()
	if habia, err := CerrarAbierto(t.Context(), m.dir, func(string) {}); err != nil || !habia || time.Since(empezo) < 500*time.Millisecond {
		t.Errorf("«red cerrar» no espera a que entregue: %v %v, %s", habia, err, time.Since(empezo))
	}
}

package motor

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

var preguntasAutoprueba = []struct {
	texto   string
	semilla int64
}{
	{"Inventa el principio de un cuento sobre un faro que habla con los barcos perdidos.", 101},
	{"Ana compra 3 cuadernos de 2 euros y un libro de 11 euros. Paga con 20 euros. ¿Cuánto le devuelven? Explícalo paso a paso.", 202},
	{"Escribe un mensaje simpático para invitar a tus vecinos a limpiar la playa el domingo.", 303},
}

// Crea (con MOTOR_ESCRIBIR=1) o comprueba las respuestas de referencia incluidas en el programa.
func TestRealAutoprueba(t *testing.T) {
	m, cfg := abrirReal(t)
	ctx := context.Background()
	man := cfg.Manifiesto
	if os.Getenv("MOTOR_ESCRIBIR") == "1" {
		n := juego{Motor: VersionMotor, Modelo: man.Modelo.Sha256}
		if man.Parche != nil {
			n.Parche = man.Parche.Sha256
		}
		for _, p := range preguntasAutoprueba {
			e, err := Entrada(ctx, m, man, []Mensaje{{"usuario", p.texto}})
			if err != nil {
				t.Fatal(err)
			}
			q := Peticion{Entrada: e, MaxFichas: 60, Muestreo: muestreo(man, p.semilla, false)}
			r, err := m.Generar(ctx, q, nil)
			if err != nil {
				t.Fatal(err)
			}
			s, _ := m.Texto(ctx, r.Fichas)
			t.Logf("%s (%s)", s, r.Fin)
			n.Casos = append(n.Casos, referencia{Entrada: e, TMil: q.Muestreo.TMil, MinPMil: q.Muestreo.MinPMil, K: q.Muestreo.K,
				Semilla: strconv.FormatInt(p.semilla, 10), Max: q.MaxFichas, Fichas: r.Fichas, Fin: r.Fin})
		}
		guardarJuego(t, n)
	}
	r, err := Autoprueba(ctx, m, man)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", r)
	if !r.Bien {
		t.Fatal("este ordenador no repite las respuestas de referencia")
	}
	w := int64(0)
	for _, c := range r.Casos {
		w += c.SumaW
	}
	if w < 20000 {
		t.Errorf("las referencias dan poca evidencia: %d", w)
	}
}

func guardarJuego(t *testing.T, n juego) {
	l, err := juegos()
	if err != nil {
		t.Fatal(err)
	}
	var otros []juego
	for _, j := range l {
		if j.Modelo != n.Modelo || j.Parche != n.Parche || j.Motor != n.Motor {
			otros = append(otros, j)
		}
	}
	b, err := json.Marshal(append(otros, n))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("autotest.json", append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	autotestJSON = b
}

func TestRealVelocidad(t *testing.T) {
	m, cfg := abrirReal(t)
	v, err := MedirVelocidad(context.Background(), m, cfg.Manifiesto, 20*1e9)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v; huecos con turnos de 10 min, 4 intentos y 512 fichas: %d", v, v.HuecosRecomendados(Carga{SegundosTurno: 600, Intentos: 4, MaxFichas: 512}))
	t.Logf("%+v", EsteEquipo())
	if err := EsteEquipo().Apto(cfg.Manifiesto); err != nil {
		t.Log("apto:", err)
	}
}

// Compara cuánto escribe el motor según lo que esperan despiertos sus hilos (solo Linux). Lo normal de
// fábrica son unas 300.000 vueltas.
func TestRealEspera(t *testing.T) {
	if os.Getenv("MOTOR_ESPERA") != "1" {
		t.Skip("solo con MOTOR_ESPERA=1")
	}
	antes := vueltasEspera
	defer func() { vueltasEspera = antes }()
	carga := func() string { b, _ := os.ReadFile("/proc/loadavg"); return strings.Fields(string(b) + " ?")[0] }
	for vuelta := range 2 {
		for _, v := range []string{"300000", "10000", "1000", "0"} {
			vueltasEspera = v
			cfg, _ := real(t)
			m, err := AbrirLlamaCtx(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			e, err := Entrada(context.Background(), m, cfg.Manifiesto, []Mensaje{{"usuario", "Cuenta una historia larga."}})
			if err != nil {
				t.Fatal(err)
			}
			c, parar := context.WithTimeout(context.Background(), 30*time.Second)
			n, ini := 0, time.Now()
			_, _ = m.Generar(c, Peticion{Entrada: e, MaxFichas: 40, Muestreo: muestreo(cfg.Manifiesto, 5, false)}, func(int32, string) {
				if n++; n == 1 {
					ini = time.Now()
				}
			})
			parar()
			t.Logf("vuelta %d, %6s vueltas de espera: %.1f fichas por segundo (carga del ordenador %s)", vuelta+1, v, float64(n-1)/time.Since(ini).Seconds(), carga())
			m.Cerrar()
		}
	}
}

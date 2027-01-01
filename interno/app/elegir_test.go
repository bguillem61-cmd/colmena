package app

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
)

// La persona elige a qué IA enseña. Se recuerda al volver a abrir el programa, no se cambia mientras se enseña, y si ya no se encuentra no se enseña a otra sin decirlo.
func TestElegirAQuienSeEnsena(t *testing.T) {
	const otra = "una-que-aspira"
	var elegida, presentada atomic.Value
	var perdida atomic.Bool
	con := func(c *Config, m *conEnsenar) {
		elegida.Store("")
		c.Ensenar.Cuales = func() []Ensenable {
			return []Ensenable{{Nombre: "La de la red", Pide: aspirantes.Pide{Tarjeta: 16, Memoria: 15}, Respuesta: ensenar.Respuesta{Puede: true}}, {ID: otra, Nombre: "Otra", Bytes: 7}}
		}
		c.Ensenar.Elige = func(id string) error {
			if id != "" && (id != otra || perdida.Load()) {
				return errors.New("no encuentro esa IA")
			}
			elegida.Store(id)
			return nil
		}
		c.Ensenar.Presenta = func(_ context.Context, b []byte) (string, string, error) {
			if presentada.Store(string(b)); string(b) == "mal" {
				return "", "", errors.New("eso no es una aspirante")
			}
			return "id", "La mía", nil
		}
	}
	dir := t.TempDir()
	m := montarEnsenar(t, dir, con)
	e := m.hasta("sabe entre cuáles", func(e EstadoEnsenar) bool { return len(e.Cuales) == 2 })
	if e.A != "" || e.Cuales[0].Nombre != "La de la red" || !e.Cuales[0].Puede || e.Cuales[1].Bytes != 7 {
		t.Fatalf("%s", jsonDe(e))
	}
	if s := m.manda("/local/ensenar/elegir", `{"a":"ninguna"}`); !strings.Contains(s, "No encuentro esa IA") {
		t.Errorf("%q", s)
	}
	if s := m.manda("/local/ensenar/elegir", `{"a":"`+otra+`"}`); s != "" || elegida.Load() != otra {
		t.Fatal(s, elegida.Load())
	}
	if s := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); s != "" {
		t.Fatal(s)
	}
	if e := m.hasta("enseñando", fase(ensenar.Escribiendo)); e.A != otra {
		t.Errorf("%s", jsonDe(e))
	}
	if s := m.manda("/local/ensenar/elegir", `{"a":""}`); !strings.Contains(s, "409") || elegida.Load() != otra {
		t.Errorf("la cambia mientras enseña: %q", s)
	}
	if s := m.manda("/local/aspirantes/presentar", `{"fichero":"{}"}`); s != "" || presentada.Load() != "{}" {
		t.Errorf("%q %v", s, presentada.Load())
	}
	if s := m.manda("/local/aspirantes/presentar", `{"fichero":"mal"}`); !strings.Contains(s, "Eso no es una aspirante") {
		t.Errorf("%q", s)
	}
	m.cerrar()
	// Al volver a abrirlo sigue con la misma.
	m = montarEnsenar(t, dir, con)
	if e := m.hasta("sigue", fase(ensenar.Escribiendo)); e.A != otra || elegida.Load() != otra {
		t.Errorf("%s %v", jsonDe(e), elegida.Load())
	}
	m.cerrar()
	// Y si ya no está, lo dice y se queda parado.
	perdida.Store(true)
	m = montarEnsenar(t, dir, con)
	if e := m.hasta("lo dice", fase(ensenar.ConFallo)); e.A != "" || e.Encendido || !strings.Contains(e.Error, "Elige otra vez") || len(m.hechos) != 0 {
		t.Errorf("%s", jsonDe(e))
	}
}

package app

import (
	"context"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/tipos"
)

// Con el motor y un modelo de verdad: prueba de bienvenida entera, trabajo y una charla en medio.
//
//	RED_REAL_DATOS=<carpeta con modelos/> RED_REAL_MANIFIESTO=<fichero> flock /tmp/modelo.lock \
//	  go test ./interno/app -run TestReal -v -count=1
func TestReal(t *testing.T) {
	datos, fich := os.Getenv("RED_REAL_DATOS"), os.Getenv("RED_REAL_MANIFIESTO")
	if datos == "" || fich == "" {
		t.Skip("solo a mano, con un modelo de verdad")
	}
	b, err := os.ReadFile(fich)
	if err != nil {
		t.Fatal(err)
	}
	var visto tipos.Manifiesto
	if visto, err = LeerManifiesto(b); err != nil {
		t.Fatal(err)
	}
	var huecos int64
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) {
		c.IA = &IALocal{Datos: datos, Dentro: [][]byte{b}, Carpeta: os.Getenv("RED_MOTOR")}
		c.DuraPrueba, c.SinLimites, c.Registro = 0, false, log.New(io.Discard, "", 0)
		c.Huecos = func(_ context.Context, v int64) (int, error) { huecos = v; return 4, nil }
	})
	ini := time.Now()
	m.manda("/local/empezar", `{"acepta":"1"}`)
	fases, ultima := []string{}, ""
	var e Estado
	for time.Since(ini) < 4*time.Minute {
		e = m.estado()
		if f := Frase(e); f != ultima {
			ultima = f
			fases = append(fases, time.Since(ini).Round(time.Second).String()+" "+f)
		}
		if e.Fase == "trabajando" || e.Fase == "error" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, f := range fases {
		t.Log(f)
	}
	if e.Fase != "trabajando" || e.Equipo.FichasSMil == nil || *e.Equipo.FichasSMil != huecos || time.Since(ini) > limitePrueba+30*time.Second {
		t.Fatalf("tras %v: %s", time.Since(ini), jsonDe(e))
	}
	t.Logf("%s: %d milésimas de ficha por segundo, referencias propias: %v", visto.Modelo.Nombre, huecos, motor.TieneReferencias(visto))
	// El nodo de prueba usa el motor sin parar: la persona tiene que entrar igual, y enseguida.
	time.Sleep(time.Second)
	ini = time.Now()
	r, err := m.pag.preguntar(context.Background(), "¿Cuál es la capital de Francia? Contesta en una frase corta.")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("charla en medio del trabajo: %q en %v", r.Respuesta, time.Since(ini).Round(time.Millisecond))
	// Tras una charla se espera medio minuto, por si la persona pregunta otra cosa, y se sigue solo.
	hechas := m.nodo.hechas.Load()
	ini = time.Now()
	for m.nodo.hechas.Load() == hechas {
		if time.Since(ini) > 2*time.Minute {
			t.Fatalf("no sigue trabajando después de la charla: %s", jsonDe(m.estado()))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if d := time.Since(ini); d < esperaCharla-time.Second {
		t.Fatalf("vuelve a trabajar demasiado pronto: %v", d)
	}
	t.Logf("sigue trabajando solo %v después", time.Since(ini).Round(time.Second))
}

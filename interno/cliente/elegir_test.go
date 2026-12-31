//go:build pruebas

package cliente

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/contestadores"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/puerta"
	"colmena/interno/puerta/falsos"

	"github.com/ethereum/go-ethereum/common"
)

// forastero enciende un equipo que contesta sin estar en red.json. Devuelve su nodo y cómo apagarlo.
func (c *campo) forastero(nombre string) (*nodo.Nodo, func()) {
	c.t.Helper()
	m, err := motor.NuevoFalso(0)
	if err != nil {
		c.t.Fatal(err)
	}
	k, cuenta := falsos.Clave(), falsos.Clave()
	f, err := cartera.FirmarCuenta(cuenta, common.HexToAddress(falsos.Dir(k)))
	if err != nil {
		c.t.Fatal(err)
	}
	cf := nodo.Config{Red: c.red.Red, Datos: c.t.TempDir(), Clave: k, Cuenta: falsos.Dir(cuenta), FirmaCuenta: f, SoloContesta: true, Motor: lento{m, time.Millisecond}, Azar: c.red.Azar}
	if _, err := nodo.Nuevo(cf); err == nil || !strings.Contains(err.Error(), "quién responde") {
		c.t.Fatal("sin decir quién responde no se puede contestar:", err)
	}
	cf.Responde = nodo.Responde{Responsable: nombre, Contacto: "hola@example.org", Pais: "FR"}
	n, err := nodo.Nuevo(cf)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, fin := context.WithCancel(context.Background())
	hecho := make(chan error, 1)
	go func() { hecho <- n.Correr(ctx) }()
	parar := func() { fin(); <-hecho }
	c.t.Cleanup(fin)
	return n, parar
}

func (c *campo) espera(que string, f func() bool) {
	c.t.Helper()
	for i := 0; !f(); i++ {
		if i > 200 {
			c.t.Fatal("no llega: " + que)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Un equipo que no está en red.json contesta a quien lo elige. Cuando el elegido no contesta, se dice y se cuenta que hay otros, pero la
// pregunta no va a ninguno.
func TestPreguntaAQuienSeElige(t *testing.T) {
	c := montarCon(t, 2, time.Millisecond, 200, func(cp *puerta.Config) { // un equipo apagado se da por ausente enseguida
		l := puerta.LimitesNormales(cp.Red.Perfil)
		l.EsperaSondeo, l.EnLinea = time.Second, 3*time.Second
		cp.Limites = &l
	})
	c.listo()
	n, parar := c.forastero("Taller de Ana")
	datos := t.TempDir()
	g := contestadores.NuevaGuia(contestadores.ConfigGuia{Red: c.red.Red, Datos: datos})
	x, err := Con(c.red.Red, g)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var ana contestadores.Responsable
	c.espera("Ana en la lista, con sus dos puertas", func() bool {
		g.Mirar(ctx)
		for _, r := range g.Responsables() {
			if r.Nombre == "Taller de Ana" && r.EnLinea {
				ana = r
			}
		}
		return ana.ID != "" && len(g.PuertasDe(n.Dir())) == 2
	})
	// Sin elegir, el de red.json.
	if _, r, err := c.preguntar(x, Opciones{MaxFichas: 40}); err != nil || r.Responsable != "Pruebas, S.L." {
		t.Fatal(r, err)
	}
	if s, r, err := c.preguntar(x, Opciones{MaxFichas: 40, Responsable: ana.ID}); err != nil || s == "" || r.Nodo != n.Dir() || r.Responsable != "Taller de Ana" || r.Contacto != "hola@example.org" || r.Equipos != 1 {
		t.Fatalf("%q %+v %v", s, r, err)
	}
	if _, _, err := c.preguntar(x, Opciones{Responsable: "0x00-FR"}); !errors.Is(err, ErrElegir) || !errors.Is(err, ErrSinEquipos) {
		t.Fatal(err)
	}
	// Se apaga el de red.json: no se pasa a Ana.
	c.pararN()
	sale := func(era string) *Fallo {
		_, r, err := c.preguntar(x, Opciones{MaxFichas: 40})
		var f *Fallo
		if !errors.As(err, &f) || r.Responsable != era {
			t.Fatalf("%+v %v", r, err)
		}
		return f
	}
	if f := sale("Pruebas, S.L."); !errors.Is(f, ErrSinEquipos) || f.Otros != 1 || !strings.Contains(f.Detalle, "elegir a otro") {
		t.Fatalf("%+v", f)
	}
	if h := n.Estado().Hoy; h.Preguntas != 1 {
		t.Fatalf("Ana ha recibido %d preguntas", h.Preguntas)
	}
	if _, err := g.Elegir(ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, r, err := c.preguntar(x, Opciones{MaxFichas: 40}); err != nil || r.Nodo != n.Dir() {
		t.Fatal(r, err)
	}
	// Otro día, sin puertas de red.json: las que sirvieron están guardadas.
	red := c.red.Red
	red.Puertas = []string{"http://127.0.0.1:1"}
	otro, err := Con(red, contestadores.NuevaGuia(contestadores.ConfigGuia{Red: red, Datos: datos}))
	if err != nil {
		t.Fatal(err)
	}
	if _, r, err := c.preguntar(otro, Opciones{MaxFichas: 40}); err != nil || r.Nodo != n.Dir() {
		t.Fatal(r, err)
	}
	// Ana se va: a quien la eligió tampoco se le pasa a otro.
	parar()
	c.encender()
	c.listo2("Pruebas, S.L.", g)
	if f := sale("Taller de Ana"); f.Otros != 1 || !strings.Contains(f.Detalle, "Taller de Ana") {
		t.Fatalf("%+v", f)
	}
}

func (c *campo) listo2(nombre string, g *contestadores.Guia) {
	c.t.Helper()
	c.espera(nombre+" en línea", func() bool {
		g.Mirar(context.Background())
		for _, r := range g.Responsables() {
			if r.Nombre == nombre && r.EnLinea {
				return true
			}
		}
		return false
	})
}

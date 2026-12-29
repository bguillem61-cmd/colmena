//go:build pruebas

package nodo

import (
	"context"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

type cambiosFalsos struct {
	mu   sync.Mutex
	hora func() time.Time
	l    []cadena.CambioSilla
}

func (c *cambiosFalsos) Ahora(context.Context) (int64, error) { return c.hora().Unix(), nil }
func (c *cambiosFalsos) Cambios(context.Context) ([]cadena.CambioSilla, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]cadena.CambioSilla(nil), c.l...), nil
}

// Seis puestos pasan a gente nueva que no tiene nada de lo de antes. El voluntario se entera solo, les vuelve a
// entregar lo que hizo, con los objetos enteros, y sigue trabajando con ellos.
func TestVuelveAEntregarTrasElRelevo(t *testing.T) {
	red := falsos.NuevaRed(4, 2, 2, 30)
	cad := &cambiosFalsos{hora: red.Reloj.Ahora}
	for i, p := range red.Red.Puestos {
		cad.l = append(cad.l, cadena.CambioSilla{Silla: i, Desde: red.Red.Contratos.Genesis, Quien: common.HexToAddress(p.Dir)})
	}
	sil, err := sillas.Nuevo(sillas.Config{Red: red.Red, Cadena: cad, Cada: time.Nanosecond, Ahora: red.Reloj.Ahora, HTTP: enlace.NuevoHTTP(true)})
	if err != nil {
		t.Fatal(err)
	}
	sil.AlCambiar(red.Reglas.PonerSillas)
	c := campoCon(t, red, 1, func(p *puerta.Config) { p.Sillas = sil })
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	cf.Sillas = sil
	c.poner(cf)
	hastaQue(t, "tres recibos finales", 40*time.Second, func() bool { return len(red.Finales(tipos.TRecibo)) >= 3 })
	antes := map[string]bool{}
	for _, k := range []string{tipos.TRecibo, tipos.TNodo} {
		for id := range red.Finales(k) {
			antes[id] = true
		}
	}

	cad.mu.Lock()
	corte := red.Reloj.Ahora().Unix() + 1 // lo que firmen en este segundo quienes estaban todavía vale
	for i := range 6 {
		n := red.Titular(i)
		cad.l = append(cad.l, cadena.CambioSilla{Silla: i, Desde: corte, Quien: common.HexToAddress(falsos.Dir(n.Clave()))})
		red.CambiarPuesto(i, n)
	}
	cad.mu.Unlock()
	if err := sil.Refrescar(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		c.puertas[0].p.PonerPuesto(i, red.Puestos[i].Rutas())
	}
	for i := 6; i < 9; i++ {
		red.Puestos[i].Apagado.Store(true)   // los tres que quedan tampoco contestan ya
		red.CambiarPuesto(i, red.Titular(i)) // y no se mira lo que guardaban
	}
	hastaQue(t, "lo de antes, en los puestos nuevos", 40*time.Second, func() bool {
		hay := map[string]bool{}
		for _, k := range []string{tipos.TRecibo, tipos.TNodo} {
			for id := range red.Finales(k) {
				hay[id] = true
			}
		}
		for id := range antes {
			if !hay[id] {
				return false
			}
		}
		return true
	})
	hastaQue(t, "trabajo nuevo con los seis nuevos", 40*time.Second, func() bool {
		n := 0
		for id := range red.Finales(tipos.TRecibo) {
			if !antes[id] {
				n++
			}
		}
		return n >= 2
	})
}

// Las puertas de red.json ya no existen. Con una apuntada a mano, sin reiniciar nada, vuelve a trabajar.
func TestPuertaApuntadaAMano(t *testing.T) {
	c := nuevoCampo(t, 4, 2, 2, 30, 2)
	buena := c.red.Red.Puertas[1]
	c.red.Red.Puertas = c.red.Red.Puertas[:1]
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	v := c.poner(cf)
	hastaQue(t, "un recibo final", 40*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	c.puertas[0].parar()
	time.Sleep(500 * time.Millisecond)
	antes := len(c.red.Finales(tipos.TRecibo))
	if _, err := enlace.CambiarPuertas(v.dir, buena, false); err != nil {
		t.Fatal(err)
	}
	hastaQue(t, "trabajo por la puerta nueva", 60*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= antes+2 })
}

func pruebasDe(d *disco, e uint32) (l []*prueba, err error) {
	rs, err := d.rutasPruebas(e)
	for _, r := range rs {
		p, err := leerPrueba(r)
		if err != nil {
			return nil, err
		}
		l = append(l, p)
	}
	return l, err
}

// Se guardan las últimas épocas en las que hubo trabajo, por viejas que sean, y ninguna que se pueda estar
// entregando otra vez.
func TestPruebasQueSeGuardan(t *testing.T) {
	red := falsos.NuevaRed(1, 2, 2, 30)
	c := campoCon(t, red, 1)
	n, err := Nuevo(c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	n.podarPruebas() // sin nada guardado no pasa nada
	quedan := func() []uint32 {
		l, err := n.disco.epocas()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	for e := range uint32(epocasGuardadas + 5) {
		s := falsosRecibo(uint64(e))
		if err := n.disco.guardarPrueba(&prueba{Sobre: s, Epoca: e, Final: tipos.Final{T: s.T}, Abandonada: "prueba"}); err != nil {
			t.Fatal(err)
		}
	}
	n.podarPruebas()
	if l := quedan(); len(l) != epocasGuardadas || l[0] != 5 {
		t.Fatalf("quedan %v", l)
	}
	n.podarPruebas()
	if l := quedan(); len(l) != epocasGuardadas {
		t.Fatalf("no hay nada nuevo que borrar: %v", l)
	}
}

func falsosRecibo(turno uint64) tipos.Sobre {
	s, err := sobre.Cerrar(falsos.Clave(), tipos.TRecibo, tipos.Recibo{V: 1, Turno: turno})
	if err != nil {
		panic(err)
	}
	return s
}

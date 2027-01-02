package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// cambian es una cadena de la que solo se leen los cambios de los puestos.
type cambian struct {
	l     []cadena.CambioSilla
	veces int
}

func (c *cambian) Ahora(context.Context) (int64, error) { return time.Now().Unix(), nil }
func (c *cambian) Cambios(context.Context) ([]cadena.CambioSilla, error) {
	c.veces++
	return c.l, nil
}

// Quien enseña tiene que saber cuál de los nueve puestos abrió cada carrera, también si ha cambiado de manos: de eso sale a cuál va.
func TestQueNumeroDePuestoTieneUnaCuenta(t *testing.T) {
	red := nuevePuestos()
	nueva := common.HexToAddress("0x" + strings.Repeat("bb", 20))
	c := &cambian{}
	for i, p := range red.Puestos {
		c.l = append(c.l, cadena.CambioSilla{Silla: i, Desde: 1000, Quien: common.HexToAddress(p.Dir)})
	}
	c.l = append(c.l, cadena.CambioSilla{Silla: 6, Desde: 5000, Quien: nueva})
	p := nuevosPuestos(red)
	p.lee = c
	for _, x := range []struct {
		que, cuenta string
		ms          int64
		es          int
		ok, ahora   bool // y si lo sigue teniendo
		veces       int
	}{
		{"una de las de red.json, sin leer la cadena", red.Puestos[3].Dir, 9_000_000, 3, true, true, 0},
		{"una que llegó después", strings.ToLower(sobre.Dir(nueva)), 9_000_000, 6, true, true, 1},
		{"y antes de llegar", strings.ToLower(sobre.Dir(nueva)), 2_000_000, 0, false, true, 1},
		{"la que lo dejó, cuando lo tenía", red.Puestos[6].Dir, 2_000_000, 6, true, false, 1},
		{"y después", red.Puestos[6].Dir, 9_000_000, 0, false, false, 1},
		{"una cualquiera", "0x" + strings.Repeat("cc", 20), 9_000_000, 0, false, false, 1}, // no se vuelve a leer a cada pregunta
		{"algo que no es una cuenta", "", 9_000_000, 0, false, false, 1},
	} {
		if i, ok := p.cual(x.cuenta, x.ms); i != x.es || ok != x.ok || p.es(x.cuenta) != x.ahora || c.veces != x.veces {
			t.Errorf("%s: el %d, %v; ahora, %v; la cadena se ha leído %d veces", x.que, i, ok, p.es(x.cuenta), c.veces)
		}
	}
}

// azarDeCadaRonda da a cada ronda el suyo. No es el de «falso:», que solo lo llevan los programas hechos con -tags pruebas: estas pruebas se pasan también con el que se publica.
type azarDeCadaRonda struct{}

func (azarDeCadaRonda) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	return azar.Valor{Ronda: ronda, Azar: sha256.Sum256(fmt.Append(nil, "ronda ", ronda))}, nil
}

// El que enseña, la mesa de una persona y los servidores van a la misma: el orden que usa el programa de la gente es el de las cuentas, y sale del azar público que dice red.json. Mientras se enseña a una aspirante no se usa, y desde que es la
// IA de la red, sí.
func TestElProgramaDeLaGenteUsaElOrdenDeLasCuentas(t *testing.T) {
	x := nuevaRedDePrueba(t, "orden", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	x.red.Azar, x.red.Contratos.Genesis, x.red.Puertas = "drand", time.Now().Unix()-6*x.red.Perfil.Epoca(), []string{"http://127.0.0.1:9"}
	b, _, err := buscadorDe(&x.red, nil, nil, nil, nil)
	if err != nil || b.Orden == nil {
		t.Fatal(b.Orden, err)
	}
	p, _ := b.Orden.Azar.(enlace.ConPuertas) // y quien no llega a drand lo consigue de las puertas que conoce
	if d, es := p.Azar.(*azar.Drand); !es || !slices.Equal(d.URLs, azar.Fuentes) || !slices.Equal(p.Puertas(), b.Puertas()) || len(b.Puertas()) == 0 {
		t.Fatalf("el orden no sale del azar público: %#v", b.Orden.Azar)
	}
	b.Orden.Azar = azarDeCadaRonda{} // en una prueba no se sale a internet
	r := &libro.Reglas{Red: x.red}
	for e := range uint32(5) {
		v, _ := azarDeCadaRonda{}.Pedir(t.Context(), r.RondaDelOrden(e))
		if s, err := b.Orden.De(t.Context(), int64(e)); err != nil || s != libro.OrdenDeLaSemana(v.Azar) {
			t.Errorf("semana %d: %v %v", e, s, err)
		}
	}
	for i := range tipos.NumPuestos {
		if n, ok := b.Orden.Puesto(x.red.Puestos[i].Dir, time.Now().UnixMilli()); !ok || n != i {
			t.Errorf("el puesto %d sale el %d", i, n)
		}
	}
	if b.Orden.Aspira() {
		t.Error("la de la red no aspira")
	}
	x.red.Azar = "otro"
	if b, _, err = buscadorDe(&x.red, nil, nil, nil, nil); err != nil || b.Orden != nil {
		t.Error("con un azar que este programa no conoce no hay orden, y no se usa otro en su lugar:", b.Orden, err)
	}
}

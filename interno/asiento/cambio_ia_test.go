package asiento

import (
	"context"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"
)

// conRegistro da a cada puesto sus propias reglas y su propia lectura del Registro, antes que lo demás: de ahí sale a qué IA se enseña cada semana. de: de dónde saca los ficheros cada uno.
func conRegistro(de func(i int) *publicos) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		antes := b.conf
		b.conf = func(i int, c *Config) {
			c.Reglas, c.Vigencias = b.reglasNuevas(), b.seguidor(de(i), b.mem)
			c.Vigencias.Seguir(c.Reglas)
			antes(i, c)
		}
	}
}

// aprobarIA apunta en el Registro que desde un turno la red enseña a otra IA y contesta con ella.
func (b *banco) aprobarIA(p *publicos, n int, desde uint64, w redfalsa.Trabajo, ia aspirantes.Aspirante) {
	b.t.Helper()
	p.poner(w.FCampana, w.FManifiesto, w.FBanco, ia.Fichero())
	v := vigencias.Vigencia{V: 1, Red: b.r.Red.Contratos.Liquidador, N: n, Desde: desde, Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Campana: w.SHACampana, Manifiesto: w.SHAManifiesto, FactorMil: w.Factor, Aspirante: ia.ID()}}}
	p.poner(v.Fichero())
	sha, _ := hex.DecodeString(sobre.ID(v.Fichero()))
	if err := b.mem.Aprobar(b.t.Context(), vigencias.Clave(n), [32]byte(sha), ""); err != nil {
		b.t.Fatal(err)
	}
	b.r.Reglas.PonerVigencias(append(b.r.Reglas.Vigencias()[1:], libro.Vigencia{Desde: desde, Trabajos: []*libro.Trabajo{w.Trabajo}, Aspirante: ia.ID(), Suyo: ia})) // con ellas trabajan los ordenadores que ayudan
	b.mirarRegistro()
}

// recetaDeSiempre es la de las carreras de mentira que no dicen a qué IA enseñan.
func recetaDeSiempre(t *testing.T) string {
	c, err := premios.LeerConf(falsa.Nueva(t.TempDir(), "", redfalsa.Clave("nadie"), "").Conf)
	if err != nil {
		t.Fatal(err)
	}
	return c.Receta
}

// de crea una carrera que enseña a una IA de las que tienen nombre, con dos pasos en una semana.
func (x *aula) de(ia aspirantes.Aspirante, nombre string, abre int, e uint32, fichas int) (*falsa.Carrera, string) {
	a, b := x.alumno("a"), x.alumno("b")
	c := falsa.De(ia, x.t.TempDir(), nombre, x.r.Puestos[abre], "")
	c.Paso(x.ms(e, 0.3), false, []falsa.Aporte{{Quien: a, Fichas: fichas, Por: b}, {Quien: b, Fichas: 2 * fichas, Por: a}})
	c.Paso(x.ms(e, 0.8), true, []falsa.Aporte{{Quien: a, Fichas: fichas, Por: b}})
	s := httptest.NewServer(c)
	x.t.Cleanup(s.Close)
	return c, s.URL
}

// La red pasa a otra IA cuando hay tres semanas enseñadas y ninguna pagada. Las tres se cobran igual, byte a byte, que si no hubiera cambiado, y la del cambio, con la receta de la nueva.
func TestAlCambiarDeIASeCobraLoDeAntes(t *testing.T) {
	ia := falsa.IA("otra")
	correr := func(cambia bool) (salen [4]string, x *aula, suya string, p *publicos) {
		p = &publicos{m: map[string][]byte{}}
		x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conRegistro(func(int) *publicos { return p }))
		var us []string
		for e := range uint32(4) { // las de siempre, también en la semana del cambio, y con más trabajo que las otras
			_, u := x.carrera(fmt.Sprint("la ", e), x.r.Puestos[e], e, 100+int(e))
			us = append(us, u)
		}
		_, pronto := x.de(ia, "antes de tiempo", 6, 1, 1000) // la IA nueva todavía no es la de la red
		c, u := x.de(ia, "la buena", 7, 3, 20)
		x.todas(append(us, pronto, u)...)
		nodos := x.nodos(3)
		for e := range uint32(4) {
			if e == 2 && cambia {
				lunes, _ := x.r.Reglas.Turnos(3)
				x.aprobarIA(p, 1, lunes, x.r.Otro("otra", 1000), ia)
			}
			x.epoca(e, nodos)
		}
		for e := range uint32(4) {
			x.madurar(e)
			x.hastaPagada(e, 60)
			x.iguales(e)
			_, b := x.get(0, fmt.Sprintf("/v1/epocas/%d/resumen", e))
			salen[e] = string(b)
		}
		return salen, x, c.ID, p
	}
	igual, _, _, _ := correr(false)
	salen, x, suya, p := correr(true)
	for e := range uint32(3) {
		if !strings.Contains(salen[e], "\ne "+strings.ToLower(x.dir("a").Hex())) {
			t.Fatalf("en la semana %d no cobra nadie por enseñar:\n%s", e, salen[e])
		}
		if salen[e] != igual[e] {
			t.Errorf("la semana %d no se cobra igual al cambiar de IA después:\n%s\n---\n%s", e, igual[e], salen[e])
		}
	}
	if r, err := libro.LeerResumen([]byte(salen[3])); err != nil || r.Ensenado == nil || r.Ensenado.Carrera != suya || r.Ensenado.T != 80 {
		t.Fatalf("la semana del cambio no se paga con la IA nueva: %v\n%s", err, salen[3])
	}
	if strings.Contains(igual[3], suya) {
		t.Error("sin cambio se ha pagado a la IA nueva")
	}
	// Desde fuera sale lo mismo.
	for e := range uint32(4) {
		c := x.fuera(nil)
		c.Reglas, c.Vigencias = x.reglasNuevas(), x.seguidor(p, x.mem)
		c.Vigencias.Seguir(c.Reglas)
		if r, err := c.Epoca(t.Context(), e); err != nil || !r.Coincide || r.SinMirar != "" || len(r.Avisos) != 0 {
			t.Errorf("semana %d, desde fuera: %v %+v", e, err, r)
		}
	}
	// La siguiente carrera de la IA nueva no puede partir de una de la de antes.
	if carrera, _, _, ok := x.as[0].ParaSeguir(t.Context(), 4); ok && carrera != suya {
		t.Errorf("la siguiente carrera seguiría a una de otra IA: %.12s", carrera)
	}
}

// A quien le falta el fichero de la IA nueva le falta algo: no hace las cuentas. Si las hiciera con la receta de antes, lo enseñado valdría cero. Cuando lo consigue, le sale lo de los demás.
func TestSinElFicheroDeLaIANoHayCuentas(t *testing.T) {
	ctx, ia := context.Background(), falsa.IA("otra")
	todo, sin := &publicos{m: map[string][]byte{}}, &publicos{m: map[string][]byte{}}
	x := nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conRegistro(func(i int) *publicos {
		if i == 8 {
			return sin
		}
		return todo
	}))
	c, u := x.de(ia, "la buena", 7, 1, 100)
	x.todas(u)
	nodos := x.nodos(3)
	lunes, _ := x.r.Reglas.Turnos(1)
	x.aprobarIA(todo, 1, lunes, x.r.Otro("otra", 1000), ia)
	maps.Copy(sin.m, todo.m)
	delete(sin.m, ia.ID())
	x.epoca(0, nodos)
	x.epoca(1, nodos)
	x.madurar(1)
	for _, a := range x.as {
		a.Paso(ctx)
	}
	if l, err := x.as[0].miEnsenado(ctx, 1); err != nil || l.x == nil || l.x.Carrera != c.ID {
		t.Fatalf("a quien tiene todo no le sale: %+v %v", l.x, err)
	}
	if l, err := x.as[8].miEnsenado(ctx, 1); err == nil || !strings.Contains(err.Error(), "no consigo el fichero") {
		t.Fatalf("sin saber a qué IA se enseñaba dice que toca pagar %+v (%v)", l.x, err)
	}
	// Al conseguirlo tiene que preguntar otra vez a todos: hasta ahora no bajaba las carreras de esa IA, y no puede decir que no hay ninguna.
	sin.poner(ia.Fichero())
	if l, err := x.as[8].miEnsenado(ctx, 1); err == nil || !strings.Contains(err.Error(), "todavía no he preguntado") {
		t.Fatalf("acaba de saber a qué IA se enseñaba y ya dice que toca pagar %+v (%v)", l.x, err)
	}
	x.reloj.mas(time.Second)
	x.as[8].Paso(ctx)
	if l, err := x.as[8].miEnsenado(ctx, 1); err != nil || l.x == nil || l.x.Carrera != c.ID {
		t.Fatalf("ya lo tiene y no le sale: %+v %v", l.x, err)
	}
}

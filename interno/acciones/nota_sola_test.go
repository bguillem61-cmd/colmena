package acciones

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
)

// La nota de una semana que ponen los propios puestos: cada uno la firma sin que se lo permita nadie solo si, además de salirle la cuenta, es la que toca según la regla. Y la que anuncian otros se
// deja pasar o se veta con el mismo criterio.
func TestLosPuestosFirmanSolosLaNotaQueToca(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	m.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000, Receta: strings.Repeat("a", 64)}
	s, dia := func(c string) string { return strings.Repeat(c, 64) }, m.red.Perfil.Dia
	const url = "https://red.ejemplo.org/"
	esta := map[string][]byte{}
	nota := func(semana uint32, mejora int64) (notas.Nota, Accion) {
		n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: semana, Carrera: s("1"), Apunte: s("2"), Despues: s("3"), Ronda: 9, Examen: s("4"), Donde: url + "examen", Mejora: mejora}
		sha := sobre.ID(n.Fichero())
		esta[url+sha] = n.Fichero()
		return n, Accion{V: 1, Red: m.red.Contratos.Liquidador, Nota: &Nota{semana, sha, url + sha}, Motivo: "la nota", Caduca: time.Unix(m.ahora()+3*dia, 0).UTC()}
	}
	ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()+2*dia))
	toca, a := nota(2, 4210)
	_, b := nota(1, 9000) // le sale la cuenta, pero no es la que toca: falta un examen, o examinó quien no debía
	malCuenta, c := nota(1, 100)
	var ya []bool
	mesa := func(i int) *Mesa {
		p, err := NuevaMesa(Config{Red: m.red, Clave: m.k[i], Dir: t.TempDir(), Cadena: m, Traer: func(_ context.Context, _, donde string) ([]byte, error) {
			if b, hay := esta[donde]; hay {
				return b, nil
			}
			return nil, errors.New("no está")
		}, Nota: func(_ context.Context, n notas.Nota) error {
			if n == malCuenta {
				return fmt.Errorf("%w: sale otra", carreras.ErrNota)
			}
			return nil
		}, NotaSola: func(_ context.Context, n notas.Nota, _ Accion, _ int64, anunciada bool) error {
			ya = append(ya, anunciada)
			if n != toca {
				return errors.New("falta un examen que conozco")
			}
			return nil
		}})
		ok(t, err)
		return p
	}
	firma := func(p *Mesa, a Accion) string { return p.apunte(Texto(m.id(a))).Firma }
	solas := func(l ...Accion) Decisiones { return Decisiones{NotasSolas: true, Solas: l} }

	p := mesa(0)
	_, err := p.Vuelta(ctx, solas(a, b, c), true)
	ok(t, err)
	if firma(p, a) == "" {
		t.Error("no firma sola la que toca: ", p.apunte(Texto(m.id(a))).PorQue)
	}
	if firma(p, b) != "" || !strings.Contains(p.apunte(Texto(m.id(b))).PorQue, "falta un examen que conozco") {
		t.Errorf("la que no toca: %+v", p.apunte(Texto(m.id(b))))
	}
	if firma(p, c) != "" || !strings.Contains(p.apunte(Texto(m.id(c))).PorQue, "sale otra") {
		t.Errorf("a la que no le sale la cuenta: %+v", p.apunte(Texto(m.id(c))))
	}
	// Un programa que no sabe cuál toca no firma ninguna si no se la permite una persona. Si se la permite, sí.
	q := mesa(1)
	q.c.NotaSola = nil
	_, err = q.Vuelta(ctx, solas(a), true)
	ok(t, err)
	if firma(q, a) != "" || !strings.Contains(q.apunte(Texto(m.id(a))).PorQue, "la tiene que permitir una persona") {
		t.Errorf("sin saber cuál toca: %+v", q.apunte(Texto(m.id(a))))
	}
	q.reintent = map[string]intento{}
	_, err = q.Vuelta(ctx, Decisiones{Permitidas: crudas(a)}, true)
	ok(t, err)
	if firma(q, a) == "" {
		t.Error("no firma la que le permite su dueño: ", q.apunte(Texto(m.id(a))).PorQue)
	}
	// Las que ya han anunciado otros.
	m.anunciar(a)
	m.anunciar(b)
	con, sin := mesa(2), mesa(3)
	ya = nil
	for range 2 {
		_, err = con.Vuelta(ctx, solas(), true)
		ok(t, err)
		_, err = sin.Vuelta(ctx, Decisiones{}, true)
		ok(t, err)
		ok(t, m.PonerHora(m.ahora()+dia+1))
	}
	veta := func(p *Mesa, a Accion) bool { return p.apunte(Texto(m.id(a))).Veto != "" }
	if veta(con, a) || !veta(con, b) || !veta(sin, a) || !veta(sin, b) {
		t.Errorf("con el ajuste: %v y %v; sin él: %v y %v", veta(con, a), veta(con, b), veta(sin, a), veta(sin, b))
	}
	for _, x := range ya {
		if !x {
			t.Error("mira una anunciada como si fuera nueva")
		}
	}
}

// Un puesto al que le falta algo para comprobar una nota anunciada no la veta enseguida: lo vuelve a mirar hasta el último DIA de aviso. Entonces, si sigue sin poder, sí.
func TestQuienNoPuedeComprobarUnaNotaEsperaAVetarla(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	m.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000, Receta: strings.Repeat("a", 64)}
	s, dia := func(c string) string { return strings.Repeat(c, 64) }, m.red.Perfil.Dia
	const url = "https://red.ejemplo.org/nota"
	ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()+2*dia))
	n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: 2, Carrera: s("1"), Apunte: s("2"), Despues: s("3"), Ronda: 9, Examen: s("4"), Donde: url, Mejora: 4210}
	a := Accion{V: 1, Red: m.red.Contratos.Liquidador, Nota: &Nota{2, sobre.ID(n.Fichero()), url}, Motivo: "la nota", Caduca: time.Unix(m.ahora()+3*dia, 0).UTC()}
	m.anunciar(a)
	falla := map[string]error{"no se baja": errors.New("no contesta"), "no puede contar": errors.New("aquí no hay Python"), "no sabe qué toca": AunNo(errors.New("faltan registros")), "no es la que toca": errors.New("falta un examen")}
	mesas := map[string]*Mesa{}
	i := 0
	for que := range falla {
		p, err := NuevaMesa(Config{Red: m.red, Clave: m.k[i], Dir: t.TempDir(), Cadena: m,
			Traer: func(context.Context, string, string) ([]byte, error) {
				if que == "no se baja" && falla[que] != nil {
					return nil, falla[que]
				}
				return n.Fichero(), nil
			},
			Nota: func(context.Context, notas.Nota) error {
				if que == "no puede contar" {
					return falla[que]
				}
				return nil
			},
			NotaSola: func(context.Context, notas.Nota, Accion, int64, bool) error {
				if que == "no sabe qué toca" || que == "no es la que toca" {
					return falla[que]
				}
				return nil
			}})
		ok(t, err)
		mesas[que] = p
		i++
	}
	vuelta := func(quiero map[string]bool) {
		t.Helper()
		for que, p := range mesas {
			_, err := p.Vuelta(ctx, Decisiones{NotasSolas: true}, true)
			ok(t, err)
			if veta := p.apunte(Texto(m.id(a))).Veto != ""; veta != quiero[que] {
				t.Errorf("%s: veta %v", que, veta)
			}
		}
	}
	vuelta(nil)
	ok(t, m.PonerHora(m.ahora()+dia+1))
	vuelta(map[string]bool{"no es la que toca": true})
	ok(t, m.PonerHora(m.ahora()+3*dia))
	falla["no se baja"] = nil // ya contesta
	vuelta(map[string]bool{"no es la que toca": true})
	ok(t, m.PonerHora(m.ahora()+2*dia))
	vuelta(map[string]bool{"no es la que toca": true, "no puede contar": true, "no sabe qué toca": true})
}

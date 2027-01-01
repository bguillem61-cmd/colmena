package acciones

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"colmena/interno/aprendido/mentira"
	"colmena/interno/carreras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
)

// Una semana en la que nadie de los de siempre enseña a la que ha ganado no la deja sin su sitio: ni otra carrera suya que abra cualquiera sin enseñarle nada, ni una copia de lo que aprendió. Si la que viene detrás
// sí trae apoyo, manda ella.
func TestUnaNotaSinApoyoNoQuitaLoGanado(t *testing.T) {
	sabe, _ := mentira.Uno(1)
	pesos := strings.Repeat("0", 64)
	for _, x := range []struct {
		que      string
		de       string
		supera   int64
		respaldo int64
		gana     string
	}{
		{"otra carrera suya, sin nadie", "una", 0, 0, "una"},
		{"otra suya, con algo menos de la mitad", "una", 0, 449, "una"},
		{"otra suya, con la mitad", "una", 0, 450, ""},
		{"otra suya, y sigue ganando", "una", 6000, 0, "una"},
		{"una copia sin nadie", "copia", 9000, 0, "una"},
		{"una copia con algo menos de la mitad", "copia", 30_000, 449, "una"},
		{"otra con la mitad", "copia", 5000, 450, "copia"},
	} {
		m := nuevoConAspirantes(t)
		ids := map[string]string{"una": m.ella("una", pesos, 24).ID(), "copia": m.ella("copia", pesos, 24).ID()}
		m.nota(ids["una"], 1, 0, 8000, sabe, 900)
		m.nota(ids[x.de], 2, 0, x.supera, sabe, x.respaldo)
		if g := m.gana(); g != x.gana {
			t.Errorf("%s: gana «%s» y tenía que ganar «%s»", x.que, g, x.gana)
		}
	}
}

// Las dos notas de la aspirante que ganó en la red de prueba del 31 de diciembre de 2026, con otro modelo: en la semana 9, 21,512 puntos y un respaldo de 6.131; en la 10, 26,745 y 53.610. Los puestos propusieron
// el relevo con la de la semana 10. Con el apoyo al revés saldría la de la 9 solo si la de la 8 también la superara.
func TestElRelevoDelFinDeAno(t *testing.T) {
	nueve, _ := mentira.Uno(1)
	diez, _ := mentira.Uno(2)
	ocho, _ := mentira.Uno(3)
	for _, x := range []struct {
		que     string
		r9, r10 int64
		con8    bool
		semana  uint32
		sabe    []byte
	}{
		{"como fue", 6131, 53_610, false, 10, diez},
		{"con el apoyo al revés, y sin la de la 8", 53_610, 6131, false, 10, diez},
		{"con el apoyo al revés, y la de la 8", 53_610, 6131, true, 9, nueve},
	} {
		m := nuevoConAspirantes(t)
		ok(t, m.PonerHora(m.red.Contratos.Genesis+11*m.red.Perfil.Epoca()+1))
		ella := m.ella("la grande", "", 24)
		if x.con8 {
			m.nota(ella.ID(), 8, 0, 9000, ocho, x.r9)
		}
		m.nota(ella.ID(), 9, 0, 21_512, nueve, x.r9)
		m.nota(ella.ID(), 10, 1620, 26_745, diez, x.r10)
		r, err := ElRelevo(t.Context(), Config{Red: m.red, Cadena: m, Traer: m.traer}, m.lista())
		if err != nil || r == nil || r.Ella.ID() != ella.ID() || r.Nota.Semana != x.semana || r.Nota.Despues != sobre.ID(x.sabe) {
			t.Errorf("%s: %+v, %v", x.que, r, err)
		}
	}
}

// Un puesto al que no le caben los registros de una aspirante no puede comprobar su nota. Lo dice, y ni la firma ni la para, tampoco el último DIA: si la pararan tres con poco disco, los que sí pueden mirarla no
// contarían. Con la misma nota, el que la ha mirado y no le sale la para.
func TestQuienNoTieneSitioNiFirmaNiVeta(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	m.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000, Receta: strings.Repeat("a", 64)}
	s, dia := func(c string) string { return strings.Repeat(c, 64) }, m.red.Perfil.Dia
	const url = "https://red.ejemplo.org/nota"
	ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()+2*dia))
	n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: 2, Carrera: s("1"), Apunte: s("2"), Despues: s("3"), Ronda: 9, Examen: s("4"), Donde: url, Mejora: 4210}
	a := Accion{V: 1, Red: m.red.Contratos.Liquidador, Nota: &Nota{2, sobre.ID(n.Fichero()), url}, Motivo: "la nota", Caduca: time.Unix(m.ahora()+3*dia, 0).UTC()}
	m.anunciar(a)
	noSale := false // al repetir la cuenta
	mesa := func(i int, falla error, cabe bool) *Mesa {
		p, err := NuevaMesa(Config{Red: m.red, Clave: m.k[i], Dir: t.TempDir(), Cadena: m, Traer: func(context.Context, string, string) ([]byte, error) { return n.Fichero(), nil },
			Nota: func(context.Context, notas.Nota) error {
				if noSale {
					return carreras.ErrNota
				}
				return nil
			}, NotaSola: func(context.Context, notas.Nota, Accion, int64, bool) error { return falla },
			NoPuede: func(x notas.Nota) error {
				if x.Carrera != n.Carrera || cabe {
					return nil
				}
				return errors.New("no hay sitio")
			}})
		ok(t, err)
		return p
	}
	leFalta, otraCosa, conSitio := mesa(0, AunNo(errors.New("faltan registros")), false), mesa(1, errors.New("no es la que toca"), false), mesa(2, errors.New("no es la que toca"), true)
	for range 7 {
		for _, p := range []*Mesa{leFalta, otraCosa} {
			r, err := p.Vuelta(ctx, Decisiones{NotasSolas: true}, true)
			ok(t, err)
			if x := p.apunte(Texto(m.id(a))); x.Veto != "" || x.Firma != "" {
				t.Fatal("sin poder mirarla, la firma o la para")
			}
			if len(r.Avisos) != 1 || !strings.Contains(r.Avisos[0], "no puede comprobar") || !strings.Contains(r.Avisos[0], "no hay sitio") {
				t.Errorf("no lo dice: %q", r.Avisos)
			}
		}
		_, err := conSitio.Vuelta(ctx, Decisiones{NotasSolas: true}, true)
		ok(t, err)
		ok(t, m.PonerHora(m.ahora()+dia-60))
	}
	if conSitio.apunte(Texto(m.id(a))).Veto == "" {
		t.Error("quien sí ha podido mirarla no la para")
	}
	// Si la cuenta de la nota no sale, es falsa, y para saberlo no hacen falta los registros de su carrera: ese la para igual.
	a.Motivo, a.Caduca, noSale = "la nota falsa", time.Unix(m.ahora()+3*dia, 0).UTC(), true
	m.anunciar(a)
	sinSitio := mesa(3, nil, false)
	for range 7 {
		_, err := sinSitio.Vuelta(ctx, Decisiones{NotasSolas: true}, true)
		ok(t, err)
		ok(t, m.PonerHora(m.ahora()+dia-60))
	}
	if sinSitio.apunte(Texto(m.id(a))).Veto == "" {
		t.Error("una nota falsa no se para por falta de sitio")
	}
}

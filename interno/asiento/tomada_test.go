package asiento

import (
	"fmt"
	"testing"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

// Ataque: de una carrera de la que se fueron todos se queda con el mando quien quiera, con el voto de una cuenta suya que trabajara algo en ella, y después la llena a solas. La de un puesto que va antes se puede vaciar adrede: el que va el primero pone de
// cebo una que no da trabajo a nadie, y a ella se pasan todos los servidores. Como el cebo no tiene trabajo, se paga la del segundo, y constaba como suya: el malo se quedaba con su parte del peso y con la del otro. Ahora se paga igual, y no es de nadie.
func TestLaQueSeTomaConPocosVotosNoDaHistoriaANadie(t *testing.T) {
	gente, suyas := []string{"a", "b", "c", "suya 1"}, []string{"suya 1", "suya 2", "suya 3", "suya 4"}
	for _, y := range []struct {
		que    string
		toma   func(c *falsa.Carrera, x *aula, quien int)
		notaEn int // tras cuántos pasos de los de después está lo que se examina; 0 = el final
		esSuya bool
	}{
		{"con los votos de casi nadie", func(c *falsa.Carrera, x *aula, quien int) { c.RelevoDePocos(x.ms(0, .07), x.r.Puestos[quien]) }, 0, false},
		{"en los primeros pasos, los vote quien los vote", func(c *falsa.Carrera, x *aula, quien int) { c.RelevoPronto(x.ms(0, .07), x.r.Puestos[quien]) }, 0, false},
		{"la votó la gente: es la misma carrera", func(c *falsa.Carrera, x *aula, quien int) { c.Relevo(x.ms(0, .07), x.r.Puestos[quien]) }, 0, true},
		{"la toma después de lo que se examina", func(c *falsa.Carrera, x *aula, quien int) {
			x.anda(c, false, 100, gente, .07, .4, .8)
			c.RelevoDePocos(x.ms(0, .85), x.r.Puestos[quien])
		}, 3, true},
	} {
		x := nuevaAula(t, nil)
		ctx, pub, p := t.Context(), &publicos{m: map[string][]byte{}}, x.porSitio(0)
		x.conNotas(pub)
		x.epoca(0, x.nodos(3))
		malo, segundo := p[0], p[1]
		buena := x.anda(x.abreEn("la del segundo", segundo, 0), false, 100, gente, .01, .03, .05)
		cebo := x.abreEn("el cebo", malo, .06)
		cebo.Paso(x.ms(0, .061), false, nil)
		cebo.Paso(x.ms(0, .99), false, nil)
		y.toma(buena, x, malo)
		examinado := ""
		if y.notaEn > 0 {
			examinado = buena.Ultimo()
		}
		x.anda(buena, true, 2000, suyas, .9, .95, .99)
		if examinado == "" {
			examinado = buena.Ultimo()
		}
		x.ensenan([]*falsa.Carrera{buena, cebo})
		x.valen(y.que, buena)
		quiero := 0
		if y.esSuya {
			quiero = segundo + 1
		}
		x.reloj.en(x.r.Reglas.CierreEntrega(0)+1, 0)
		x.aprobarNota(pub, 0, buena, 5000, 0, 0, examinado)
		x.madurar(0)
		x.hastaPagada(0, 60)
		r := x.iguales(0)
		if e := r.Ensenado; e == nil || e.Carrera != buena.ID || e.Nota == "" || e.U.Sign() == 0 || e.Puesto != quiero {
			t.Errorf("%s: se paga %+v, y tenía que ser del puesto %d", y.que, e, quiero)
		}
		h, err := x.as[4].HistoriaDeEnsenar(ctx, 7)
		if err != nil || h != nil && h.Semanas > 0 != y.esSuya || h == nil && y.esSuya {
			t.Errorf("%s: la historia que da es %+v (%v)", y.que, h, err)
		}
		x.igualDesdeFuera(pub, 0)
		// Y lo mismo cuando un puesto ya ha dejado dicho qué pagaría, pasado el plazo (propone.go).
		if n, err := x.as[2].notaParaCerrar(ctx, 0); err != nil {
			t.Error(err)
		} else if l, err := x.as[2].laDicha(ctx, 0, buena.ID, r.Ensenado.Ultimo, n); err != nil || l.de != quiero {
			t.Errorf("%s: pasado el plazo sería del puesto %d, y tenía que ser del %d (%v)", y.que, l.de, quiero, err)
		}
	}
}

// Ataque: la carrera del puesto que va el primero se apaga a las pocas horas, con algo ya comprobado, y se abre otra. El que va el último toma el mando de la apagada con un voto suyo, le pone pasos hasta que dura más de un DIA y enseña las dos. Como era la del
// primero, les quitaba la semana a quienes habían trabajado en la otra. Lo que duró se cuenta solo hasta que la tomó: si no la votó la gente, lo de después no es la misma carrera. Si la votó, sí, también en los primeros pasos.
func TestNadieResucitaLaQueSeApago(t *testing.T) {
	gente, suyas := []string{"a", "b", "c"}, []string{"suya 1", "suya 2", "suya 3"}
	for _, y := range []struct {
		que    string
		toma   func(c *falsa.Carrera, ms int64, x *aula, quien int)
		mismo  bool // la segunda la abre el mismo puesto que la primera
		quiero string
	}{
		{"nadie la toma: la segunda", nil, false, "B"},
		{"la toma el último del orden", func(c *falsa.Carrera, ms int64, x *aula, quien int) { c.RelevoDePocos(ms, x.r.Puestos[quien]) }, false, "B"},
		{"y la segunda la abrió el mismo puesto que la primera", func(c *falsa.Carrera, ms int64, x *aula, quien int) { c.RelevoDePocos(ms, x.r.Puestos[quien]) }, true, "B"},
		{"la siguió la gente con otra mesa: la primera, que es la que iba antes", func(c *falsa.Carrera, ms int64, x *aula, quien int) { c.Relevo(ms, x.r.Puestos[quien]) }, false, "A"},
		{"y si fue en los primeros pasos, también", func(c *falsa.Carrera, ms int64, x *aula, quien int) { c.RelevoPronto(ms, x.r.Puestos[quien]) }, false, "A"},
	} {
		x := nuevaAula(t, nil)
		p := x.porSitio(0)
		a := x.anda(x.abreEn("A", p[0], 0), false, 20, append([]string{"suya 1"}, gente...), .005, .03)
		if y.toma != nil {
			y.toma(a, x.ms(0, .04), x, p[8])
			a = x.anda(a, true, 20, suyas, .05, .2, .5, .99)
		}
		otro := p[5]
		if y.mismo {
			otro = p[0]
		}
		b := x.anda(x.abreEn("B", otro, .05), true, 20, gente, .06, .2, .4, .6, .8, .99)
		x.ensenan([]*falsa.Carrera{a, b})
		// Las dos tienen trabajo: se dicen las dos, y la primera es la que vale. También si es lo primero que se mira, cuando aún no se ha comprobado ninguna.
		hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		x.as[3].pasoEnsenar(t.Context())
		if l, err := x.as[3].LasQueCompiten(t.Context(), 0, hora); err != nil || len(l) != 2 || (l[0].Carrera == a.ID) != (y.quiero == "A") {
			t.Errorf("%s: dice que compiten %+v (%v)", y.que, l, err)
		}
		x.valen(y.que, map[string]*falsa.Carrera{"A": a, "B": b}[y.quiero])
	}
}

// Ataque: a mitad de semana se le quita el puesto a quien hace trampas. Quien llega abre la suya, con toda la gente, y el de antes escribe después otra con fecha de cuando todavía lo tenía. Las dos son del mismo puesto, y valía la que más duró. Ahora, la de
// quien lo ocupaba al acabar la semana. Si él no abre ninguna que dure, sigue valiendo la de antes: puede ser la de siempre, con la gente dentro.
func TestQuienPierdeElPuestoNoSeQuedaLaSemana(t *testing.T) {
	for _, llega := range []bool{true, false} {
		ctx, x := t.Context(), nuevaAula(t, nil)
		p := x.porSitio(0)
		i, nueva := p[0], redfalsa.Clave("quien llega")
		x.reloj.en(x.ms(0, .3)/1000, 0)
		if err := x.mem.Sentar(ctx, i, redfalsa.Dir(nueva)); err != nil {
			t.Fatal(err)
		}
		buena := x.anda(falsa.Abierta(t.TempDir(), "la de quien llega", nueva, x.ms(0, .33)), true, 100, []string{"a", "b", "c"}, .34, .5, .7, .9, .99)
		mala := x.anda(falsa.Abierta(t.TempDir(), "la de quien se fue", x.r.Puestos[i], x.ms(0, .01)), true, 3000, []string{"suya 1", "suya 2", "suya 3"}, .02, .5, .99)
		hay, quiero := []*falsa.Carrera{mala}, mala
		if llega {
			hay, quiero = append(hay, buena), buena
		}
		x.ensenan(hay)
		x.reloj.en(x.r.Reglas.CierreEntrega(0)+1, 0)
		for k, a := range x.as {
			if k == i {
				continue // su programa ya no manda ahí
			}
			if err := a.sil.Refrescar(ctx); err != nil {
				t.Fatal(err)
			}
			a.pasoEnsenar(ctx)
			if l, err := a.elegir(ctx, 0); err != nil || l.x == nil || l.x.Carrera != quiero.ID || l.de != i+1 {
				t.Errorf("abre quien llega %v: el puesto %d paga %+v, del %d (%v, %v), y conoce %d carreras", llega, k+1, l.x, l.de, l.falta, err, len(a.c.Carreras.Todas()))
			}
		}
	}
}

// De dónde parte la siguiente, con las horas que dice cada carrera: las que dicen que son de mañana, o de dentro de dos semanas, no cuentan. Con eso le bastaba a cualquiera de los nueve, aunque fuera el último, para que partieran de lo suyo quienes no habían
// llevado la buena hasta el final; o de cero, y se perdía lo aprendido esa semana.
func TestLaSiguienteNoParteDeUnaQueTodaviaNoHaPasado(t *testing.T) {
	ctx, gente, suyas := t.Context(), []string{"a", "b"}, []string{"suya 1", "suya 2"}
	for _, dia := range []int64{3600, 12} {
		x := nuevaAula(t, func(p *perfil.Perfil) { p.Dia = dia })
		p := x.porSitio(0)
		buena := x.anda(x.abreEn("la buena", p[0], 0), true, 100, gente, .1, .98)
		futura := falsa.Abierta(t.TempDir(), "la de dentro de dos semanas", x.r.Puestos[p[8]], x.ms(2, 0))
		futura.Paso(x.ms(2, .01), false, x.hacen(1, suyas...))
		futura.Paso(x.ms(2, .5), false, x.hacen(1, suyas...))
		manana := falsa.Abierta(t.TempDir(), "la de la semana que empieza, con pasos de mañana", x.r.Puestos[x.porSitio(1)[8]], x.ms(0, .985))
		manana.Paso(x.ms(0, .986), false, x.hacen(1, suyas...))
		manana.Paso(x.ms(1, .2), false, x.hacen(1, suyas...))
		pasada := falsa.Abierta(t.TempDir(), "la de la semana pasada, con el último paso de mañana", x.r.Puestos[p[1]], x.ms(0, .01))
		pasada.Paso(x.ms(0, .02), false, x.hacen(1, suyas...))
		pasada.Paso(x.ms(1, .2), false, x.hacen(1, suyas...))
		hay := []*falsa.Carrera{buena, futura, manana, pasada}
		x.ensenan(hay)
		x.reloj.en(x.ms(0, .99)/1000, 0)
		for i, a := range x.as {
			if a.pasoEnsenar(ctx); len(a.c.Carreras.Todas()) != len(hay) {
				t.Fatalf("la prueba no vale: el puesto %d conoce %d carreras de %d", i+1, len(a.c.Carreras.Todas()), len(hay))
			}
			for _, suya := range []string{"", buena.ID} {
				if id, _, _, ok := a.ParaSeguir(ctx, 1, suya); !ok || id != buena.ID {
					t.Errorf("con un DIA de %d s, el puesto %d parte de %.12s (%v), y la buena es %.12s", dia, i+1, id, ok, buena.ID)
				}
			}
		}
		// Con el reloj de una mesa un poco adelantado, sí: unos minutos, o un cuarto de DIA si es menos.
		x.reloj.en(x.ms(0, .98)/1000-min(200, dia/6), 0)
		if id, _, _, ok := x.as[2].ParaSeguir(ctx, 1); !ok || id != buena.ID {
			t.Errorf("con un DIA de %d s y el último paso de dentro de un momento, parte de %.12s (%v)", dia, id, ok)
		}
	}
}

// La semana en que le toca a un puesto malo todos la llevan hasta el final, y la siguiente parte de ahí. Su nota dice que no mejora, pero siempre se sabe tarde, y las que vienen detrás ya partieron de lo suyo. En cuanto se conocen dos seguidas a cero de la
// misma línea, se vuelve a partir de lo que usa la red. Con una no, que una semana con poca gente también da cero; ni si la última que se conoce dice que mejora.
func TestConDosNotasACeroSeDejaLaLinea(t *testing.T) {
	ctx, gente := t.Context(), []string{"a", "b"}
	for _, y := range []struct {
		que   string
		notas []int64 // la mejora de la 0, la 1, la 2…; -1 = no tuvo
		sigue []bool  // al abrir la 1, la 2…
	}{
		{"ninguna mejora", []int64{0, 0, 0}, []bool{true, true, true, false}},
		{"la segunda mejora", []int64{0, 3000, 0}, []bool{true, true, true, true, true}},
		{"la primera mejoraba y las dos siguientes no", []int64{2000, 0, 0}, []bool{true, true, true, true, false}},
		{"una sin nota en medio no corta la cuenta", []int64{0, -1, 0}, []bool{true, true, true, true, false}},
	} {
		x := nuevaAula(t, nil)
		p := &publicos{m: map[string][]byte{}}
		x.conNotas(p)
		l := []*falsa.Carrera{x.anda(x.abreEn("la de la semana 0", x.porSitio(0)[0], 0), true, 300, gente, .05, .5, .97)}
		for e := uint32(1); int(e) < len(y.sigue); e++ {
			c := l[e-1].Tras(t.TempDir(), fmt.Sprint("la de la semana ", e), x.r.Puestos[x.porSitio(e)[1]], 3)
			for _, f := range []float64{.05, .5, .97} {
				c.Paso(x.ms(e, f), f == .97, x.hacen(100, gente...))
			}
			l = append(l, c)
		}
		x.ensenan(l)
		a := x.as[2]
		for i, quiero := range y.sigue {
			e := uint32(i + 1) // se abre la de esa semana, y se sabe la nota de la de tres antes
			x.reloj.en(x.ms(e-1, .992)/1000, 0)
			a.pasoEnsenar(ctx)
			if w := i - 2; w >= 0 && w < len(y.notas) && y.notas[w] >= 0 {
				x.aprobarNota(p, uint32(w), l[w], y.notas[w], 0, 0)
			}
			x.reloj.mas(1e10)
			id, _, _, ok := a.ParaSeguir(ctx, e, l[i].ID)
			if ok != quiero || ok && id != l[i].ID {
				t.Errorf("%s: al abrir la %d, sigue %v (%.12s), y tenía que ser %v", y.que, e, ok, id, quiero)
			}
		}
	}
}

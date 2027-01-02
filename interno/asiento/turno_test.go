package asiento

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios/falsa"
	"colmena/interno/tipos"
)

// Qué carrera de la IA de la red vale cuando esa semana hay varias (libro.Turno). No lo decide ninguna persona, y a los nueve puestos les sale la misma: para examinarla y para pagarla sin nota.

// porSitio da los puestos, desde 0, por su orden en una semana: primero, el que va antes.
func (x *aula) porSitio(e uint32) []int {
	x.t.Helper()
	az, ok := x.r.Azar(x.r.Reglas.RondaDelOrden(e))
	if !ok {
		x.t.Fatal("la red de la prueba no tiene azar")
	}
	l := make([]int, tipos.NumPuestos)
	for i, s := range libro.OrdenDeLaSemana(az) {
		l[s] = i
	}
	return l
}

// hacen es lo que entregan unos cuantos en un paso: cada uno lo suyo, repasado por el siguiente.
func (x *aula) hacen(fichas int, quien ...string) (l []falsa.Aporte) {
	for i, q := range quien {
		l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: fichas, Por: x.alumno(quien[(i+1)%len(quien)])})
	}
	return l
}

// abreEn es una carrera que abre un puesto en ese momento de la semana 0.
func (x *aula) abreEn(nombre string, puesto int, cuando float64) *falsa.Carrera {
	return falsa.Abierta(x.t.TempDir(), nombre, x.r.Puestos[puesto], x.ms(0, cuando))
}

// anda da un paso en cada uno de esos momentos de la semana 0.
func (x *aula) anda(c *falsa.Carrera, fin bool, fichas int, quien []string, cuando ...float64) *falsa.Carrera {
	for i, f := range cuando {
		c.Paso(x.ms(0, f), fin && i == len(cuando)-1, x.hacen(fichas, quien...))
	}
	return c
}

// ensenan pone las mesas de esas carreras, y se las dice a cada puesto en otro orden.
func (x *aula) ensenan(cs []*falsa.Carrera) {
	var us []string
	for _, c := range cs {
		s := httptest.NewServer(c)
		x.t.Cleanup(s.Close)
		us = append(us, s.URL)
	}
	x.enOtroOrden(us...)
}

// valen mira que los nueve examinen esa de la semana 0 y, sin nota, paguen la misma.
func (x *aula) valen(que string, quiero *falsa.Carrera) {
	x.t.Helper()
	ctx, hora := context.Background(), x.r.Reglas.FinEpoca(0)+x.r.Red.Perfil.Dia
	x.reloj.en(hora+1, 0)
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		if e, err := a.ParaExaminar(ctx, 0, hora); err != nil || e == nil || e.Carrera != quiero.ID {
			x.t.Errorf("%s: el puesto %d examina %+v (%v)", que, i+1, e, err)
		}
	}
	x.reloj.en(x.r.Reglas.CierreEntrega(0)+1, 0)
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		if l, err := a.elegir(ctx, 0); err != nil || l.x == nil || l.x.Carrera != quiero.ID {
			x.t.Errorf("%s: sin nota, el puesto %d paga %+v (%v)", que, i+1, l.x, err)
		}
	}
}

// Ataque: uno de los nueve puestos se inventa otra carrera. A quien va detrás no le sirve nada de lo que puede escribir: ni más trabajo, ni ponérselo a gente conocida, ni la fecha de antes, ni decir que sigue a la buena. Las semanas en las que va
// antes son suyas: es lo que cuesta que no decida nadie, y por eso se avisa (LasQueCompiten).
func TestElQueVaDetrasNoSeLlevaLaSemana(t *testing.T) {
	gente, suyas := []string{"a", "b", "c", "nuevo"}, []string{"suya 1", "suya 2", "suya 3"}
	type hay = []*falsa.Carrera
	for _, y := range []struct {
		que  string
		vale int // cuál de las que hay
		con  int // cuántas de esa semana tienen trabajo; 0 = solo la que vale
		hace func(x *aula, p []int) hay
	}{
		{"la inventada va la última, con cincuenta veces más trabajo y fecha de antes", 0, 2, func(x *aula, p []int) hay {
			return hay{x.anda(x.abreEn("la buena", p[0], 0), true, 100, gente, .05, .4, .7, .98), x.anda(x.abreEn("la mala", p[8], -.04), true, 5000, suyas, .001, .5, .99)}
		}},
		{"y apunta mucho más a la gente conocida", 0, 2, func(x *aula, p []int) hay {
			return hay{x.anda(x.abreEn("la buena", p[3], 0), true, 100, gente, .05, .4, .7, .98), x.anda(x.abreEn("la mala", p[4], 0), true, 5000, []string{"a", "b", "c", "suya 1"}, .001, .5, .99)}
		}},
		{"dice seguir a la buena mientras la buena sigue en marcha", 0, 2, func(x *aula, p []int) hay {
			c := x.anda(x.abreEn("la buena", p[1], 0), true, 100, gente, .05, .4, .7, .98)
			return hay{c, x.anda(c.TrasAbierta(x.t.TempDir(), "la mala", x.r.Puestos[p[5]], 1, x.ms(0, .1)), true, 50000, suyas, .12, .6, .99)}
		}},
		{"la buena acaba, y otro abre en el hueco del final la que dice que la sigue: ya es de la semana siguiente", 0, 0, func(x *aula, p []int) hay {
			c := x.anda(x.abreEn("la buena", p[1], 0), true, 100, gente, .05, .4, .7, .98)
			return hay{c, x.anda(c.Tras(x.t.TempDir(), "la mala", x.r.Puestos[p[5]], 4), false, 50000, suyas, .985, .995)}
		}},
		{"la abre un poco antes, para que sea de esta, y va el primero: para eso tendría que haber durado un DIA", 0, 2, func(x *aula, p []int) hay {
			c := x.anda(x.abreEn("la buena", p[1], 0), true, 100, gente, .05, .4, .7, .98)
			return hay{c, x.anda(c.TrasAbierta(x.t.TempDir(), "la mala", x.r.Puestos[p[0]], 3, x.ms(0, .94)), false, 50000, suyas, .985, .995)}
		}},
		{"en el hueco abre dos, una detrás de otra, y la de la semana siguiente ya ha empezado", 0, 0, func(x *aula, p []int) hay {
			c := x.anda(x.abreEn("la buena", p[1], 0), true, 100, gente, .05, .4, .7, .98)
			d := x.anda(c.Tras(x.t.TempDir(), "la mala", x.r.Puestos[p[5]], 4), false, 5000, suyas, .982)
			e := c.Tras(x.t.TempDir(), "la de la semana siguiente", x.r.Puestos[p[0]], 4)
			e.Paso(x.ms(0, .99), false, x.hacen(100, gente...))
			e.Paso(x.ms(1, .9), false, x.hacen(100, gente...))
			return hay{c, d, x.anda(d.Tras(x.t.TempDir(), "la otra mala", x.r.Puestos[p[5]], 1), false, 50000, suyas, .985), e}
		}},
		{"a la buena se le apagan todas las mesas al 60 %, y quien va detrás la sigue", 0, 2, func(x *aula, p []int) hay {
			c := x.anda(x.abreEn("la buena", p[1], 0), false, 100, gente, .05, .4, .6)
			return hay{c, x.anda(c.Tras(x.t.TempDir(), "la mala", x.r.Puestos[p[5]], 3), true, 50000, suyas, .62, .98)}
		}},
		{"la buena se pierde en las primeras horas, la abre otro honrado, y el malo va detrás de los dos", 1, 3, func(x *aula, p []int) hay {
			return hay{x.anda(x.abreEn("la perdida", p[0], 0), false, 100, gente, .02, .03), x.anda(x.abreEn("la segunda", p[2], .05), true, 100, gente, .06, .4, .98), x.anda(x.abreEn("la mala", p[3], -.04), true, 5000, suyas, .001, .99)}
		}},
		{"el malo va el primero y deja una sin nada comprobado, para que no cobre nadie", 0, 0, func(x *aula, p []int) hay {
			c := x.abreEn("la vacía", p[0], 0)
			c.Paso(x.ms(0, .01), false, nil)
			c.Paso(x.ms(0, .99), false, nil)
			return hay{x.anda(x.abreEn("la buena", p[7], 0), true, 100, gente, .05, .4, .98), c}
		}},
		{"el malo va el primero: esa semana es suya", 1, 2, func(x *aula, p []int) hay {
			return hay{x.anda(x.abreEn("la buena", p[1], 0), true, 100, gente, .05, .4, .98), x.anda(x.abreEn("la mala", p[0], .03), true, 300, suyas, .04, .99)}
		}},
	} {
		x := nuevaAula(t, nil)
		x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000})
		p := x.porSitio(0)
		cs := y.hace(x, p)
		x.ensenan(cs)
		x.valen(y.que, cs[y.vale])
		// Las que tienen trabajo se dicen, con qué puesto abrió cada una: la primera, la que vale.
		l, err := x.as[4].LasQueCompiten(t.Context(), 0, x.r.Reglas.FinEpoca(0)+x.r.Red.Perfil.Dia)
		if err != nil || len(l) != y.con || len(l) > 0 && l[0].Carrera != cs[y.vale].ID {
			t.Errorf("%s: dice que compiten %+v (%v), y con trabajo hay %d", y.que, l, err, y.con)
		}
		for _, k := range l {
			r, _ := x.as[4].c.Carreras.La(k.Carrera)
			if quien, _, _ := r.Registros.Abrio(); k.Puesto < 1 || quien != redfalsa.Dir(x.r.Puestos[k.Puesto-1]) {
				t.Errorf("%s: dice que la abrió el puesto %d", y.que, k.Puesto)
			}
		}
	}
}

// Las averías de una semana, de una en una. En todas vale la que se quería, menos en las tres en las que se pierde trabajo honrado porque solo se paga una: ahí se dice cuál sale.
func TestAveriasDeUnaSemana(t *testing.T) {
	gente := []string{"a", "b", "c"}
	desde := func(de, a float64) (l []float64) { // un paso cada cuatro horas y media, más o menos
		for f := de; f < a; f += .1 {
			l = append(l, f)
		}
		return append(l, a)
	}
	for _, y := range []struct {
		que, vale string
		hace      func(x *aula, p []int) map[string]*falsa.Carrera
	}{
		{"se apaga a mitad quien la abrió y otra mesa toma el mando: es la misma carrera", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			a := x.anda(x.abreEn("A", p[0], 0), false, 20, gente, desde(.01, .4)...)
			a.Relevo(x.ms(0, .41), x.r.Puestos[p[3]])
			return map[string]*falsa.Carrera{"A": x.anda(a, true, 20, gente, desde(.42, .99)...)}
		}},
		{"se apaga al final, sin cerrar el último paso", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[4], 0), false, 20, gente, desde(.01, .95)...)}
		}},
		{"se apaga al empezar, sin nada comprobado, y abre otro", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			a := x.abreEn("A", p[0], 0)
			a.Paso(x.ms(0, .005), false, []falsa.Aporte{{Quien: x.alumno("a"), Fichas: 20}})
			return map[string]*falsa.Carrera{"A": a, "B": x.anda(x.abreEn("B", p[1], .02), true, 20, gente, desde(.03, .99)...)}
		}},
		{"se apaga a las pocas horas, con algo comprobado y sin copias; abre otro, de cero", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[0], 0), false, 20, gente, .005, .03), "B": x.anda(x.abreEn("B", p[5], .05), true, 20, gente, desde(.06, .99)...)}
		}},
		{"el único que lleva mesa pierde el disco al tercer día y abre otra, de cero", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[6], 0), false, 20, gente, desde(.01, .42)...), "B": x.anda(x.abreEn("B", p[6], .45), true, 20, gente, desde(.46, .99)...)}
		}},
		{"dos honrados abren a la vez porque no se ven, y a las horas van todos a una", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[1], 0), true, 20, gente, desde(.005, .99)...), "B": x.anda(x.abreEn("B", p[2], .001), false, 20, gente, .005, .04)}
		}},
		{"dos honrados abren a la vez, y la del que va antes se muere a las horas, sin copias", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[1], 0), false, 20, gente, .005, .04), "B": x.anda(x.abreEn("B", p[2], .001), true, 20, gente, desde(.005, .99)...)}
		}},
		{"el primero del orden vuelve al quinto día sin ver la que hay, abre la suya unas horas y la deja", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[0], .7), false, 20, gente, .71, .75), "B": x.anda(x.abreEn("B", p[3], 0), true, 20, gente, desde(.01, .99)...)}
		}},
		{"un servidor se reinicia cada pocas horas y abre otra cada vez, y el que va detrás aguanta la semana", "B", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[0], 0), false, 20, gente, .01, .1), "A2": x.anda(x.abreEn("A2", p[0], .2), false, 20, gente, .21, .3), "A3": x.anda(x.abreEn("A3", p[0], .4), false, 20, gente, .41, .5),
				"B": x.anda(x.abreEn("B", p[1], .001), true, 20, gente, desde(.005, .99)...)}
		}},
		// Las que se dan por perdidas: solo se paga una, y lo hecho en la otra no se cobra.
		{"la red partida la semana entera, con dos carreras honradas completas: la del que va antes", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[1], 0), true, 20, gente, desde(.005, .99)...), "B": x.anda(x.abreEn("B", p[2], .001), true, 50, gente, desde(.005, .99)...)}
		}},
		{"se queda sin mesas a mitad, nadie tiene copia de la mesa, y otro que va detrás abre la que la sigue: la parada", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			a := x.anda(x.abreEn("A", p[2], 0), false, 20, gente, desde(.01, .3)...)
			return map[string]*falsa.Carrera{"A": a, "B": x.anda(a.TrasAbierta(x.t.TempDir(), "B", x.r.Puestos[p[7]], 2, x.ms(0, .35)), true, 20, gente, desde(.36, .99)...)}
		}},
		{"el primero del orden vuelve al quinto día sin ver la que hay, y la suya dura más de un DIA: la suya", "A", func(x *aula, p []int) map[string]*falsa.Carrera {
			return map[string]*falsa.Carrera{"A": x.anda(x.abreEn("A", p[0], .7), true, 20, gente, desde(.71, .99)...), "B": x.anda(x.abreEn("B", p[3], 0), true, 20, gente, desde(.01, .99)...)}
		}},
	} {
		x := nuevaAula(t, nil)
		cs, l := y.hace(x, x.porSitio(0)), []*falsa.Carrera{}
		for _, c := range cs {
			l = append(l, c)
		}
		x.ensenan(l)
		x.valen(y.que, cs[y.vale])
	}
}

// Cada carrera es de una sola semana, la de cuando se abrió. Con una que no acabara nunca bastaba con haber tenido un puesto una vez para entrar en todas las que vinieran después.
func TestUnaCarreraEsDeUnaSolaSemana(t *testing.T) {
	x, ctx := nuevaAula(t, nil), t.Context()
	c := falsa.Nueva(t.TempDir(), "la que no acaba", x.r.Puestos[8], "")
	for e := range uint32(2) {
		c.Paso(x.ms(e, .2), false, x.hacen(50, "a", "b"))
	}
	x.ensenan([]*falsa.Carrera{c})
	hora := x.r.Reglas.FinEpoca(1) + x.r.Red.Perfil.Dia
	x.reloj.en(hora+1, 0)
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		if e, err := a.ParaExaminar(ctx, 0, hora); err != nil || e == nil || e.Carrera != c.ID {
			t.Errorf("de su semana, el puesto %d examina %+v (%v)", i+1, e, err)
		}
		if e, err := a.ParaExaminar(ctx, 1, hora); err != nil || e != nil {
			t.Errorf("de la siguiente, el puesto %d examina %+v (%v)", i+1, e, err)
		}
		x.reloj.en(x.r.Reglas.CierreEntrega(1)+1, 0)
		a.pasoEnsenar(ctx)
		if l, err := a.elegir(ctx, 1); err != nil || l.x != nil || l.falta != nil {
			t.Errorf("la siguiente, el puesto %d la paga: %+v (%v, %v)", i+1, l.x, l.falta, err)
		}
		x.reloj.en(hora+1, 0)
	}
	// Unas cuentas que la pagaran otra vez en la siguiente, desde fuera se ve que no podían.
	for e, quiero := range []bool{true, false} {
		var m *miraAspirantes
		r := &Comprobacion{}
		u, _ := x.g[3].La(c.ID)
		dicen := &libro.Resumen{Ensenado: &libro.Ensenado{Carrera: c.ID, Ultimo: u.Registros.Antes(x.r.Reglas.CierreEntrega(uint32(e)) * 1000).Ultimo()}}
		z, sin, err := x.fuera(nil).laDeLaRed(ctx, uint32(e), dicen, r, &m)
		if a := strings.Join(r.Avisos, "; "); err != nil || sin != "" || (z != nil) != quiero || strings.Contains(a, "no es de esa semana") == quiero {
			t.Errorf("unas cuentas que la pagan en la semana %d: %+v, «%s» «%s» %v", e, z, a, sin, err)
		}
	}
	// Una que dice que se abrió fuera de las horas de la red no es de ninguna, y la cuenta no se sale de sus números.
	for _, abrio := range []int64{0, -5, 1 << 62, 1<<63 - 1} {
		if e, ok := x.r.Reglas.SemanaDeCarrera(abrio); ok {
			t.Errorf("una abierta en el %d es de la semana %d", abrio, e)
		}
	}
	// La que se abre en el último rato ya es de la siguiente, al milisegundo; y la de antes de empezar la red, de la primera.
	corte := 1000 * (x.r.Reglas.FinEpoca(0) - x.r.Reglas.CortesiaCarreras())
	for abrio, quiero := range map[int64]uint32{1: 0, 1000*x.r.Reglas.InicioEpoca(0) - 9e6: 0, 1000 * x.r.Reglas.InicioEpoca(0): 0, corte - 1: 0, corte: 1, corte + 1: 1} {
		if e, ok := x.r.Reglas.SemanaDeCarrera(abrio); !ok || e != quiero {
			t.Errorf("la que se abre %d ms después del corte es de la semana %d (%v), y era la %d", abrio-corte, e, ok, quiero)
		}
	}
}

// Con poca gente, una carrera puede cerrar tantos pasos antes de que empiece su semana como dentro: se abre en el último rato de la anterior. También es de la siguiente, y la que otro abra detrás cuando acabe no le quita nada.
func TestConPocosPasosValeLaDeSuSemana(t *testing.T) {
	ctx, gente := t.Context(), []string{"a", "b", "c"}
	for _, antes := range [][]float64{nil, {.982}, {.982, .986}, {.982, .986, .99}, {.955, .965, .975}} { // la última, antes de que acabe la carrera de esa semana
		x := nuevaAula(t, nil)
		p := x.porSitio(1)
		c := falsa.Nueva(t.TempDir(), "la buena", x.r.Puestos[p[2]], "")
		for _, f := range antes {
			c.Paso(x.ms(0, f), false, x.hacen(100, gente...))
		}
		c.Paso(x.ms(1, .5), false, x.hacen(100, gente...))
		c.Paso(x.ms(1, .98), true, x.hacen(100, gente...))
		d := c.Tras(t.TempDir(), "la del puesto malo", x.r.Puestos[p[0]], len(antes)+2)
		d.Paso(x.ms(1, .99), false, x.hacen(50000, "suya 1", "suya 2", "suya 3"))
		x.ensenan([]*falsa.Carrera{c, d})
		hora := x.r.Reglas.FinEpoca(1) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		for i, a := range x.as {
			a.pasoEnsenar(ctx)
			if e, err := a.ParaExaminar(ctx, 1, hora); err != nil || e == nil || e.Carrera != c.ID {
				t.Errorf("%d pasos antes de su semana y 2 dentro: el puesto %d examina %+v (%v)", len(antes), i+1, e, err)
			}
		}
	}
}

// Ataque: la que va la primera esconde lo que escribieron sus equipos. Se la espera los mismos DIA que siempre, para examinar y para pagar, y después se pasa a la siguiente. Si no es la primera, no se la espera nada. Y a la de
// quien tuvo un puesto y ya no lo tiene, tampoco: para pasar por suya, su primer paso tiene que ser de entonces, y eso no cuadra con que se abriera esta semana.
func TestSoloSeEsperaALaQueVaAntes(t *testing.T) {
	ctx := t.Context()
	for _, y := range []struct {
		que    string
		sitio  int     // el de quien esconde; el de la buena es el 4
		abrio  float64 // cuándo dice que la abrió; su primer paso es de .1
		espera bool
	}{{"va detrás", 8, 0, false}, {"va antes", 0, 0, true}, {"va antes, con un primer paso de antes de abrirla", 0, .2, false}} {
		x := nuevaAula(t, nil)
		p := x.porSitio(0)
		buena := x.anda(x.abreEn("la buena", p[4], 0), true, 100, []string{"a", "b"}, .1, .6, .98)
		mala := x.anda(x.abreEn("la que esconde", p[y.sitio], y.abrio), true, 5000, []string{"suya 1", "suya 2"}, .1, .6, .98)
		s := httptest.NewServer(buena)
		t.Cleanup(s.Close)
		x.enOtroOrden(s.URL, mesaQueEsconde(t, mala))
		dia := x.r.Red.Perfil.Dia
		hora := x.r.Reglas.FinEpoca(0) + dia
		mira := func(ahora int64, quiero bool) {
			t.Helper()
			x.reloj.en(ahora, 0)
			for i, a := range x.as {
				a.pasoEnsenar(ctx)
				e, err := a.ParaExaminar(ctx, 0, hora)
				if sabe := err == nil && e != nil && e.Carrera == buena.ID; sabe != quiero || !sabe && !errors.Is(err, ErrTodavia) {
					t.Errorf("la que esconde %s, %d DIA después: el puesto %d examina %+v (%v)", y.que, (ahora-hora)/dia, i+1, e, err)
				}
			}
		}
		mira(hora+1, !y.espera)
		mira(hora+diasRegistros*dia-1, !y.espera)
		mira(hora+diasRegistros*dia, true)
		// Y para pagar.
		paga := func(ahora int64, quiero bool) {
			t.Helper()
			x.reloj.en(ahora, 0)
			for i, a := range x.as {
				a.pasoEnsenar(ctx)
				if l, err := a.miEnsenado(ctx, 0, true); (err == nil) != quiero || quiero && l.x.Carrera != buena.ID {
					t.Errorf("la que esconde %s: el puesto %d pondría en su propuesta %+v (%v)", y.que, i+1, l.x, err)
				}
			}
		}
		paga(x.r.Reglas.CuentasDesde(0)+1, !y.espera)
		paga(x.as[0].esperoHasta(0), true)
	}
}

// vaciaCarreras deja a un puesto sin ninguna carrera guardada, como recién encendido.
func (x *aula) vaciaCarreras(i int) {
	x.t.Helper()
	x.cerrar(i)
	if err := os.RemoveAll(filepath.Join(x.banco.dir, fmt.Sprintf("carreras%d", i))); err != nil {
		x.t.Fatal(err)
	}
	x.abrir(i)
}

// Lo que se mira antes de firmar la propuesta de otro, sin nota: no se paga otra que la que va antes, ni una que no es de esa semana, ni una vacía que dejó el primero.
func TestAlFirmarSePideLaQueVaAntes(t *testing.T) {
	x, ctx := nuevaAula(t, nil), t.Context()
	p := x.porSitio(0)
	gente := []string{"a", "b", "c"}
	vacia := x.abreEn("la vacía", p[0], 0)
	vacia.Paso(x.ms(0, .01), false, nil)
	vacia.Paso(x.ms(0, .99), false, nil)
	buena := x.anda(x.abreEn("la buena", p[3], 0), true, 100, gente, .05, .5, .98)
	detras := x.anda(x.abreEn("la de detrás", p[6], 0), true, 9000, []string{"suya 1", "suya 2"}, .05, .5, .98)
	larga := falsa.Abierta(t.TempDir(), "la de la semana siguiente", x.r.Puestos[p[1]], x.ms(0, .99))
	larga.Paso(x.ms(0, .995), false, x.hacen(100, gente...))
	larga.Paso(x.ms(1, .9), false, x.hacen(100, gente...))
	x.ensenan([]*falsa.Carrera{vacia, buena, detras, larga})
	x.epoca(0, x.nodos(3))
	x.madurar(0)
	for i := range x.as {
		x.as[i].Paso(ctx)
	}
	x.reloj.mas(2 * x.as[0].t.Gracia)
	for _, y := range []struct {
		que  string
		c    *falsa.Carrera
		n    int
		dice string
	}{
		{"la que va antes", buena, 200, ""},
		{"la de detrás, con más trabajo", detras, 409, codRegistros},
		{"la vacía, que va la primera", vacia, 409, codRegistros},
		{"una que se abrió para la semana siguiente", larga, 409, "ensenado"},
	} {
		intento := x.as[0].intento(0, x.reloj.ahora().Unix())
		r, _ := x.as[4].c.Carreras.La(y.c.ID)
		s := x.propuestaFalsa(proponente(0, intento), 0, intento, func(p *tipos.Propuesta) {
			p.Ensenado = &tipos.Ensenado{Carrera: y.c.ID, Ultimo: r.Registros.Antes(x.r.Reglas.CierreEntrega(0) * 1000).Ultimo()}
		})
		if n, e := x.post(7, "/v1/propuestas", cuerpoSobre{s}, nil); n != y.n || e.Error != y.dice {
			t.Errorf("%s: contesta %d %+v, y se esperaba %d %s", y.que, n, e, y.n, y.dice)
		}
	}
	// Uno que acaba de arrancar y todavía no conoce ninguna: la pide, la comprueba y la firma.
	x.vaciaCarreras(2)
	intento := x.as[0].intento(0, x.reloj.ahora().Unix())
	s := x.propuestaFalsa(proponente(0, intento), 0, intento, func(p *tipos.Propuesta) { p.Ensenado = &tipos.Ensenado{Carrera: buena.ID, Ultimo: buena.Ultimo()} })
	if n, e := x.post(2, "/v1/propuestas", cuerpoSobre{s}, nil); n != 200 {
		t.Errorf("el que acaba de arrancar contesta %d %+v", n, e)
	}
	x.hastaPagada(0, 60)
	if y := x.iguales(0).Ensenado; y == nil || y.Carrera != buena.ID || y.Nota != "" {
		t.Errorf("se paga %+v", y)
	}
}

// A la que va antes, si le falta algo, también la espera quien firma: con una propuesta que pague la siguiente antes de tiempo, a los que no la tuvieran entera les bastaría con no mirar más.
func TestAlFirmarSeEsperaALaQueVaAntes(t *testing.T) {
	x, ctx := nuevaAula(t, nil), t.Context()
	p := x.porSitio(0)
	buena := x.anda(x.abreEn("la buena", p[3], 0), true, 100, []string{"a", "b"}, .05, .5, .98)
	s := httptest.NewServer(buena)
	t.Cleanup(s.Close)
	x.enOtroOrden(s.URL, mesaQueEsconde(t, x.anda(x.abreEn("la que esconde", p[1], 0), true, 100, []string{"suya 1", "suya 2"}, .05, .5, .98)))
	x.epoca(0, x.nodos(3))
	x.madurar(0)
	paga := &tipos.Ensenado{Carrera: buena.ID, Ultimo: buena.Ultimo()}
	mira := func(que string, ahora int64, firma bool) {
		t.Helper()
		x.reloj.en(ahora, 0)
		for i, a := range x.as {
			a.pasoEnsenar(ctx)
			if _, err := a.revisarEnsenado(ctx, 0, paga, (i+1)%9, x.reloj.ahora()); (err == nil) != firma || err != nil && !strings.Contains(err.Error(), "no consigue comprobar") {
				t.Errorf("%s: el puesto %d dice %v", que, i+1, err)
			}
		}
	}
	mira("antes de que acabe la espera", x.as[0].esperoHasta(0)-1, false)
	mira("después", x.as[0].esperoHasta(0), true)
}

// Quien comprueba las cuentas desde fuera ve también si la que se pagó sin nota era la que tocaba. No las hace malas: los puestos la pudieron conocer tarde.
func TestDesdeFueraSeVeSiHabiaOtraQueIbaAntes(t *testing.T) {
	x, ctx := nuevaAula(t, nil), t.Context()
	p := x.porSitio(0)
	pagada := x.anda(x.abreEn("la que se pagó", p[5], 0), true, 9000, []string{"a", "b"}, .05, .5, .98)
	x.ensenan([]*falsa.Carrera{pagada})
	x.epoca(0, x.nodos(3))
	x.madurar(0)
	x.hastaPagada(0, 60)
	if y := x.iguales(0).Ensenado; y == nil || y.Carrera != pagada.ID {
		t.Fatalf("se paga %+v", y)
	}
	dice := func() string {
		t.Helper()
		r, err := x.fuera(nil).Epoca(ctx, 0)
		if err != nil || !r.Coincide || r.SinMirar != "" {
			t.Fatalf("desde fuera no sale lo mismo: %+v %v", r, err)
		}
		return strings.Join(r.Avisos, "; ")
	}
	if a := dice(); a != "" {
		t.Errorf("con una sola avisa: %s", a)
	}
	for _, y := range []struct {
		que   string
		sitio int
		avisa string
	}{{"otra que va detrás", 7, ""}, {"una que iba antes", 2, "otra que va antes esa semana"}} {
		c := x.anda(x.abreEn(y.que, p[y.sitio], 0), true, 10, []string{"c", "nuevo"}, .05, .5, .98)
		m := httptest.NewServer(c)
		t.Cleanup(m.Close)
		x.todas(m.URL) // aparece cuando ya está pagada, y la guarda uno de los nueve
		x.reloj.mas(1e9)
		x.as[3].pasoEnsenar(ctx)
		if _, ok := x.g[3].La(c.ID); !ok {
			t.Fatalf("%s: la prueba no la consigue meter en ningún puesto", y.que)
		}
		if a := dice(); y.avisa == "" && a != "" || !strings.Contains(a, y.avisa) {
			t.Errorf("aparece %s, y dice «%s»", y.que, a)
		}
	}
}

// Sin el azar público no se sabe cuál va antes: se dice, y no se elige ninguna. Con una sola no hace falta.
func TestSinAzarNoSeElige(t *testing.T) {
	x, ctx := nuevaAula(t, nil), t.Context()
	una := x.anda(x.abreEn("una", 2, 0), true, 100, []string{"a", "b"}, .1, .98)
	x.ensenan([]*falsa.Carrera{una})
	hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
	x.reloj.en(hora+1, 0)
	a := x.as[3]
	a.c.Azar = sinAzar{}
	a.pasoEnsenar(ctx)
	if e, err := a.ParaExaminar(ctx, 0, hora); err != nil || e == nil || e.Carrera != una.ID {
		t.Errorf("con una sola: %+v (%v)", e, err)
	}
	x.ensenan([]*falsa.Carrera{una, x.anda(x.abreEn("otra", 5, 0), true, 100, []string{"a", "b"}, .1, .98)})
	x.reloj.mas(1e9)
	a.pasoEnsenar(ctx)
	if e, err := a.ParaExaminar(ctx, 0, hora); e != nil || !errors.Is(err, ErrTodavia) || !strings.Contains(err.Error(), "qué puesto va antes") {
		t.Errorf("con dos: %+v (%v)", e, err)
	}
	x.reloj.en(x.as[0].esperoHasta(0)+1, 0) // ni aunque se canse de esperar: no es que falten registros
	a.pasoEnsenar(ctx)
	if l, err := a.miEnsenado(ctx, 0, true); err == nil {
		t.Errorf("cierra la semana con %+v", l.x)
	}
}

type sinAzar struct{}

func (sinAzar) Pedir(context.Context, uint64) (azar.Valor, error) {
	return azar.Valor{}, errors.New("no contesta nadie")
}

// De dónde parte la carrera de la semana siguiente. Antes, de la que cerró su último paso más tarde: cualquiera de los nueve puestos lo cerraba un momento después que la buena, y todos seguían desde lo que dijera él que había aprendido.
func TestLaSiguienteParteDeLaQueVale(t *testing.T) {
	ctx := t.Context()
	gente, suyas := []string{"a", "b"}, []string{"suya 1", "suya 2"}
	x := nuevaAula(t, nil)
	p := &publicos{m: map[string][]byte{}}
	x.conNotas(p)
	cero, una := x.porSitio(0), x.porSitio(1)
	buena := x.anda(x.abreEn("la buena", cero[4], 0), true, 100, gente, .1, .98)
	detras := x.anda(x.abreEn("la de detrás, que cierra un momento después", cero[6], 0), true, 100, suyas, .1, .981)
	hay := []*falsa.Carrera{buena, detras}
	x.ensenan(hay)
	x.reloj.en(x.ms(0, .99)/1000, 0)
	sigue := func(que string, semana uint32, quiero *falsa.Carrera, suyas ...string) {
		t.Helper()
		for i, a := range x.as[:3] {
			if a.pasoEnsenar(ctx); len(x.g[i].Todas()) != len(hay) {
				t.Fatalf("%s: la prueba no vale, el puesto %d conoce %d carreras de %d", que, i+1, len(x.g[i].Todas()), len(hay))
			}
			id, huella, paso, ok := a.ParaSeguir(ctx, semana, suyas...)
			if quiero == nil && ok || quiero != nil && (!ok || id != quiero.ID || huella == "" || paso < 1) {
				t.Errorf("%s: el puesto %d parte de %.12s, paso %d (%v)", que, i+1, id, paso, ok)
			}
		}
	}
	sigue("otra que va detrás cierra después", 1, buena)
	sigue("la mesa de aquí llevó la de detrás", 1, detras, detras.ID)
	// Una que dice que se abrió después de su primer paso no cuadra: así la haría pasar por suya quien ya no tiene el puesto.
	rara := falsa.Abierta(t.TempDir(), "la de quien tuvo el puesto", x.r.Puestos[cero[0]], x.ms(0, .5))
	rara.Paso(x.ms(0, .02), false, x.hacen(100, suyas...))
	rara.Paso(x.ms(0, .982), true, x.hacen(100, suyas...))
	hay = append(hay, rara)
	x.ensenan(hay)
	x.reloj.mas(1e9)
	sigue("la del que va el primero no cuadra", 1, buena)
	// El que va el primero enseña la suya cuando la otra ya ha acabado: esa semana vale la suya, pero quien llevó la otra hasta el final sigue desde ahí, y lo aprendido no se pierde.
	primera := x.anda(x.abreEn("la del primero, escondida hasta el final", cero[0], .01), true, 100, suyas, .05, .97)
	hay = append(hay, primera)
	x.ensenan(hay)
	x.reloj.mas(1e9)
	sigue("aquí no se llevó ninguna", 1, primera)
	sigue("aquí se llevó la buena", 1, buena, "otra de hace tiempo", buena.ID)
	// Uno abre la de la semana que empieza antes que nadie: con unos pasos no basta para que los demás partan de lo suyo.
	pronto := falsa.Abierta(t.TempDir(), "la que se abre antes que nadie", x.r.Puestos[una[0]], x.ms(0, .96))
	pronto.Paso(x.ms(0, .985), false, x.hacen(100, suyas...))
	hay = append(hay, pronto)
	x.ensenan(hay)
	x.reloj.en(x.ms(1, .03)/1000, 0)
	sigue("otro ya ha abierto la de esta semana", 1, buena, buena.ID)
	sigue("y aquí no se llevó ninguna", 1, primera)
	// Con un DIA o más sí: si se quedan sin mesas, lo de esos días no se pierde. Pero quien llevó la de la semana anterior parte de la suya.
	pronto.Paso(x.ms(1, .3), false, x.hacen(100, suyas...))
	x.reloj.en(x.ms(1, .4)/1000, 0)
	sigue("la de esta semana ya ha durado un DIA", 1, pronto)
	sigue("y aquí se llevó la de antes", 1, buena, buena.ID)
	// Dos semanas después, la que se llevó aquí hace dos ya no es la última: partir de ella sería tirar lo de la otra semana.
	sigue("aquí se llevó la de hace dos semanas, y no la última", 2, pronto, buena.ID)
	// Y si la nota dice que no mejora, de lo que usa la red.
	x.aprobarNota(p, 0, buena, 0, 0, 0)
	x.reloj.mas(1e10)
	sigue("la que se llevó aquí no mejora", 1, nil, buena.ID)
}

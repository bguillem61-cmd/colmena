package asiento

import (
	"context"
	"errors"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/premios/falsa"
)

// Qué se examina de una semana: a los nueve les sale lo mismo, aunque conozcan mesas distintas, y no lo dicen hasta haber preguntado a todos después de esa hora. Lo que llega más tarde a la cadena no lo cambia.
func TestTodosExaminanLoMismo(t *testing.T) {
	x := nuevaAula(t, nil)
	ctx := context.Background()
	a, b := x.alumno("a"), x.alumno("b")
	c, u := x.carrera("una", x.r.Puestos[2], 0, 100)
	segundo := c.Ultimo() // su último paso de esa semana
	hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
	x.mesas[4], x.mesas[7] = []string{u}, []string{u}
	x.epoca(0, x.nodos(2))
	if _, err := x.as[4].ParaExaminar(ctx, 0, hora); !errors.Is(err, ErrTodavia) {
		t.Error("lo dice antes de tiempo: ", err)
	}
	// La carrera sigue la semana siguiente, y un paso se cierra después de la hora.
	entre, _ := c.Paso(x.ms(1, 0.01), false, []falsa.Aporte{{Quien: b, Fichas: 900, Por: a}})
	c.Paso(hora*1000+1, false, []falsa.Aporte{{Quien: b, Fichas: 5000, Por: a}})
	for x.reloj.ahora().Unix() < hora+2*x.r.Red.Perfil.Dia {
		x.pasos(3, time.Second)
	}
	var uno *Examinable
	for i := range x.as {
		e, err := x.as[i].ParaExaminar(ctx, 0, hora)
		if err != nil || e == nil {
			t.Fatalf("el puesto %d: %+v %v", i, e, err)
		}
		if uno == nil {
			uno = e
		}
		if e.Carrera != c.ID || e.Apunte != segundo || e.Huella != uno.Huella || !maps.Equal(e.Unidades, uno.Unidades) || len(e.Unidades) != 2 {
			t.Errorf("al puesto %d le sale %+v, y al primero, %+v", i, e, uno)
		}
	}
	if uno.Apunte == entre {
		t.Error("examina un paso de la semana siguiente de una carrera que sigue")
	}
	if e, err := x.as[0].ParaExaminar(ctx, 1, hora); err != nil && !errors.Is(err, ErrTodavia) || e != nil && e.Apunte == segundo {
		t.Errorf("de la semana siguiente dice %+v %v", e, err)
	}
}

// Una carrera que ya ha acabado se examina en su último paso, aunque se cerrara un poco después de acabar la semana: es el que guardan las mesas.
func TestLaQueAcabaTardeSeExaminaEnSuFinal(t *testing.T) {
	x := nuevaAula(t, nil)
	a, b := x.alumno("a"), x.alumno("b")
	c, u := x.carrera("una", x.r.Puestos[2], 0, 100)
	c.Paso(x.r.Reglas.FinEpoca(0)*1000+500, true, []falsa.Aporte{{Quien: b, Fichas: 40, Por: a}})
	hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
	x.todas(u)
	x.epoca(0, x.nodos(2))
	for x.reloj.ahora().Unix() < hora+2*x.r.Red.Perfil.Dia {
		x.pasos(3, time.Second)
	}
	if e, err := x.as[5].ParaExaminar(context.Background(), 0, hora); err != nil || e == nil || e.Apunte != c.Ultimo() {
		t.Errorf("%+v %v", e, err)
	}
	// Sin ninguna carrera no hay nada que examinar.
	y := nuevaAula(t, nil)
	y.epoca(0, y.nodos(2))
	for y.reloj.ahora().Unix() < hora+2*y.r.Red.Perfil.Dia {
		y.pasos(3, time.Second)
	}
	if e, err := y.as[5].ParaExaminar(context.Background(), 0, hora); e != nil || err != nil {
		t.Errorf("sin carrera dice %+v %v", e, err)
	}
}

// Un puesto malo abre otra carrera con un solo apunte, que dice seguir a una que no existe: nadie puede saber si se pagaría. A los demás se la espera unos días, como para pagar, y después se dice igual qué se examina.
func TestUnApunteSueltoNoFrenaLaNota(t *testing.T) {
	x := nuevaAula(t, nil)
	ctx := context.Background()
	c, u := x.carrera("la de verdad", x.r.Puestos[2], 0, 100)
	nadie := falsa.Nueva(t.TempDir(), "la que nadie ha visto", x.alumno("nadie"), "")
	g := nadie.Tras(t.TempDir(), "la del puesto malo", x.r.Puestos[8], 1)
	g.Paso(x.ms(0, 0.3), false, nil)
	m := httptest.NewServer(g)
	t.Cleanup(m.Close)
	x.todas(u, m.URL)
	x.epoca(0, x.nodos(2))
	dia := x.r.Red.Perfil.Dia
	hora := x.r.Reglas.FinEpoca(0) + dia
	for x.reloj.ahora().Unix() < hora+2*dia {
		x.pasos(3, time.Second)
	}
	if e, err := x.as[1].ParaExaminar(ctx, 0, hora); !errors.Is(err, ErrTodavia) {
		t.Errorf("no espera a la que falta: %+v %v", e, err)
	}
	for x.reloj.ahora().Unix() < hora+(diasRegistros+1)*dia {
		x.pasos(3, time.Second)
	}
	for i := range 8 {
		if e, err := x.as[i].ParaExaminar(ctx, 0, hora); err != nil || e == nil || e.Carrera != c.ID {
			t.Errorf("el puesto %d: %+v %v", i, e, err)
		}
	}
}

// Dos carreras que se podrían pagar la misma semana: la de verdad y una con más unidades en la que solo hay cuentas de quien la abrió. La regla no puede saber cuál es cuál, y no elige ninguna.
// El relevo de una a otra dentro de la semana es otra cosa: ahí sí se dice qué se examina.
func TestDosCarrerasQueNoSeRelevanNoSeExaminanSolas(t *testing.T) {
	ctx := context.Background()
	enseñan := func(x *aula, n int, quien ...string) (l []falsa.Aporte) {
		for i, q := range quien {
			l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: n, Por: x.alumno(quien[(i+1)%len(quien)])})
		}
		return l
	}
	type pide struct {
		que  string
		dos  bool // si las toma por rivales
		hace func(x *aula) (primera, segunda *falsa.Carrera)
	}
	nueva := func(x *aula, nombre string, puesto int) *falsa.Carrera {
		return falsa.Nueva(x.t.TempDir(), nombre, x.r.Puestos[puesto], "")
	}
	for _, y := range []pide{
		{"una inventada, con más unidades", true, func(x *aula) (_, _ *falsa.Carrera) {
			a, b := nueva(x, "la de verdad", 2), nueva(x, "la inventada", 8)
			a.Paso(x.ms(0, 0.3), false, enseñan(x, 100, "a", "b"))
			b.Paso(x.ms(0, 0.3), false, enseñan(x, 300, "m1", "m2", "m3", "m4"))
			return a, b
		}},
		{"una inventada, que dice seguir a la de verdad mientras sigue en marcha", true, func(x *aula) (_, _ *falsa.Carrera) {
			a := nueva(x, "la de verdad", 2)
			a.Paso(x.ms(0, 0.2), false, enseñan(x, 100, "a", "b"))
			b := a.Tras(x.t.TempDir(), "la inventada", x.r.Puestos[8], 1)
			b.Paso(x.ms(0, 0.4), false, enseñan(x, 300, "m1", "m2", "m3", "m4"))
			a.Paso(x.ms(0, 0.6), false, enseñan(x, 100, "a", "b"))
			return a, b
		}},
		{"la segunda no tiene nada comprobado", false, func(x *aula) (_, _ *falsa.Carrera) {
			a, b := nueva(x, "la de verdad", 2), nueva(x, "la vacía", 8)
			a.Paso(x.ms(0, 0.3), false, enseñan(x, 100, "a", "b"))
			b.Paso(x.ms(0, 0.3), false, nil)
			return a, b
		}},
		{"dos sueltas del mismo puesto: la buena, y una con cuentas suyas", true, func(x *aula) (_, _ *falsa.Carrera) {
			a, b := nueva(x, "la de verdad", 2), nueva(x, "la inventada", 2)
			a.Paso(x.ms(0, 0.3), false, enseñan(x, 50, "a", "b"))
			b.Paso(x.ms(0, 0.3), false, enseñan(x, 300, "m1", "m2", "m3", "m4"))
			return a, b
		}},
		{"el mismo puesto pierde su mesa y abre otra desde donde se quedó", false, func(x *aula) (_, _ *falsa.Carrera) {
			a := nueva(x, "la primera", 2)
			a.Paso(x.ms(0, 0.2), false, enseñan(x, 100, "a", "b"))
			b := a.Tras(x.t.TempDir(), "la segunda", x.r.Puestos[2], 1)
			b.Paso(x.ms(0, 0.6), false, enseñan(x, 300, "a", "b"))
			return a, b
		}},
		{"y si vuelve a fallar, otra más", false, func(x *aula) (_, _ *falsa.Carrera) {
			a := nueva(x, "la primera", 2)
			a.Paso(x.ms(0, 0.2), false, enseñan(x, 100, "a", "b"))
			b := a.Tras(x.t.TempDir(), "la segunda", x.r.Puestos[2], 1)
			b.Paso(x.ms(0, 0.4), false, enseñan(x, 100, "a", "b"))
			b.Paso(x.ms(0, 0.6), false, enseñan(x, 300, "a", "b"))
			return a, b
		}},
		{"la primera llega a su final a mitad de semana y otro puesto abre la que la sigue, con más trabajo", true, func(x *aula) (_, _ *falsa.Carrera) {
			a := nueva(x, "la primera", 2)
			a.Paso(x.ms(0, 0.2), false, enseñan(x, 100, "a", "b"))
			a.Paso(x.ms(0, 0.4), true, enseñan(x, 100, "a", "b"))
			b := a.Tras(x.t.TempDir(), "la segunda", x.r.Puestos[5], 2)
			b.Paso(x.ms(0, 0.6), false, enseñan(x, 300, "a", "b"))
			return a, b
		}},
		{"un apagón: la primera se queda a medias y otro puesto abre otra desde ahí", false, func(x *aula) (_, _ *falsa.Carrera) {
			a := nueva(x, "la primera", 2)
			a.Paso(x.ms(0, 0.2), false, enseñan(x, 300, "a", "b"))
			a.Paso(x.ms(0, 0.4), false, enseñan(x, 100, "a", "b")) // el último, que quien abre la otra no llegó a conocer
			b := a.Tras(x.t.TempDir(), "la segunda", x.r.Puestos[5], 1)
			b.Paso(x.ms(0, 0.6), false, enseñan(x, 100, "a", "b"))
			return a, b
		}},
	} {
		x := nuevaAula(t, nil)
		a, b := y.hace(x)
		var us []string
		for _, c := range []*falsa.Carrera{a, b} {
			s := httptest.NewServer(c)
			t.Cleanup(s.Close)
			us = append(us, s.URL)
		}
		x.todas(us...)
		x.epoca(0, x.nodos(2))
		hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
		for x.reloj.ahora().Unix() < hora+2*x.r.Red.Perfil.Dia {
			x.pasos(3, time.Second)
		}
		for i := range x.as {
			e, err := x.as[i].ParaExaminar(ctx, 0, hora)
			var dos *DosCarreras
			switch {
			case !y.dos && (err != nil || e == nil):
				t.Errorf("%s: el puesto %d dice %+v %v", y.que, i+1, e, err)
			case y.dos && (!errors.As(err, &dos) || e != nil):
				t.Errorf("%s: el puesto %d elige una: %+v %v", y.que, i+1, e, err)
			case y.dos && (dos.Carreras[0] == dos.Carreras[1] || !slices.Contains([][2]int{{3, 9}, {9, 3}, {6, 3}, {3, 3}}, dos.Puestos) || (dos.Puestos == [2]int{3, 3}) != strings.Contains(y.que, "del mismo puesto")):
				t.Errorf("%s: no dice bien quién abrió cada una: %v", y.que, err)
			}
		}
	}
}

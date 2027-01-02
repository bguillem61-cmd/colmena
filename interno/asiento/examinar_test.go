package asiento

import (
	"context"
	"errors"
	"maps"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/examenes"
	"colmena/interno/libro"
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
	if _, hecho, hay := x.g[5].PasoComprobado(c.ID, c.Ultimo()); !hay || !hecho { // sin eso, la red no pasa nunca a usar lo que se aprendió en ella (cmd/red, pasoComprobado)
		t.Error("lo que se examina no está comprobado hasta su final: ", hay, hecho)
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

// Un puesto malo abre otra carrera que dice seguir a una que no existe: nadie puede saber si se pagaría. Si va antes, a los demás se la espera unos días, como para pagar, y después se dice igual qué se examina. Si va detrás, no se la espera nada.
func TestUnaQueSigueAOtraQueNoExisteNoFrenaLaNota(t *testing.T) {
	for _, antes := range []bool{false, true} {
		x, ctx := nuevaAula(t, nil), t.Context()
		p := x.porSitio(0)
		suyo := p[8]
		if antes {
			suyo = p[0]
		}
		c, u := x.carrera("la de verdad", x.r.Puestos[p[4]], 0, 100)
		nadie := falsa.Nueva(t.TempDir(), "la que nadie ha visto", x.alumno("nadie"), "")
		g := nadie.Tras(t.TempDir(), "la del puesto malo", x.r.Puestos[suyo], 1)
		g.Paso(x.ms(0, 0.3), false, nil)
		g.Paso(x.ms(0, 0.9), false, nil)
		m := httptest.NewServer(g)
		t.Cleanup(m.Close)
		x.todas(u, m.URL)
		x.epoca(0, x.nodos(2))
		dia := x.r.Red.Perfil.Dia
		hora := x.r.Reglas.FinEpoca(0) + dia
		for x.reloj.ahora().Unix() < hora+2*dia {
			x.pasos(3, time.Second)
		}
		if e, err := x.as[1].ParaExaminar(ctx, 0, hora); antes != errors.Is(err, ErrTodavia) || !antes && (e == nil || e.Carrera != c.ID) {
			t.Errorf("la que falta va antes %v: %+v %v", antes, e, err)
		}
		for x.reloj.ahora().Unix() < hora+(diasRegistros+1)*dia {
			x.pasos(3, time.Second)
		}
		for i := range 8 {
			if e, err := x.as[i].ParaExaminar(ctx, 0, hora); err != nil || e == nil || e.Carrera != c.ID {
				t.Errorf("la que falta va antes %v: el puesto %d: %+v %v", antes, i, e, err)
			}
		}
	}
}

// Ataque: uno de los nueve, una semana en la que va antes, abre otra carrera y esconde lo que escribieron sus equipos. Los demás la esperan tres DIA, y hasta entonces nadie sabe qué se examina. Los plazos de quien examina empiezan a contar ahí: a los tres primeros del
// sorteo les quedan los mismos días que a los de detrás, y todavía no se ha llamado a nadie más. Antes ya se les había acabado, y ganaba quien contestara en el acto.
func TestEsconderOtraCarreraNoLeQuitaElTiempoAQuienExamina(t *testing.T) {
	x := nuevaAula(t, nil)
	va := x.porSitio(0)
	c, u := x.carrera("la buena", x.r.Puestos[va[1]], 0, 100)
	mala := x.anda(x.abreEn("la que esconde", va[0], 0), false, 10, []string{"suya 1", "suya 2"}, .1, .5)
	x.enOtroOrden(u, mesaQueEsconde(t, mala))
	p, dia := examenes.PlazosDe(x.r.Red, 0), x.r.Red.Perfil.Dia
	lo := func(ahora int64) (saben int) {
		x.reloj.en(ahora, 0)
		for _, a := range x.as {
			a.pasoEnsenar(t.Context())
			if e, err := a.ParaExaminar(t.Context(), 0, p.Abre); err == nil && e != nil && e.Carrera == c.ID {
				saben++
			} else if !errors.Is(err, ErrTodavia) {
				t.Errorf("dice %+v %v", e, err)
			}
		}
		return saben
	}
	if n := lo(p.Cuenta - 1); n != 0 {
		t.Errorf("un momento antes lo saben %d: la prueba no prueba nada", n)
	}
	if n := lo(p.Cuenta); n != 9 {
		t.Errorf("cuando empiezan a contar los plazos lo saben %d de los nueve", n)
	}
	for ahora := p.Cuenta; ahora < p.Cuenta+min(2*dia, p.Tanda); ahora++ {
		if e := (examenes.Encargo{}); !e.Toca(p, 18, 2, ahora) || e.Toca(p, 18, 3, ahora) {
			t.Fatalf("a los %d s de saberlo, ya no es solo de los tres primeros", ahora-p.Cuenta)
		}
	}
}

// unaVezMal es una cadena que no contesta una vez a una pregunta: la raíz de las cuentas de una semana.
type unaVezMal struct {
	cadena.Cadena
	falta int
}

func (c *unaVezMal) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	if c.falta > 0 {
		c.falta--
		return [32]byte{}, errors.New("el servidor de la cadena no contesta")
	}
	return c.Cadena.Raiz(ctx, e)
}

// De quién se conoce sale a quién le toca examinar: a dos puestos honrados no les puede salir otra gente. Pasados tres DIA desde que se abría el examen, a uno recién encendido le bastaba con que la cadena no le contestara una vez, o con que
// estuvieran apagados los demás, para quedarse con la lista con la que nació la red, y sin decirlo. Ahora dice que le falta algo. Solo si las cuentas las han perdido todos se hace como si nadie tuviera historia.
func TestPorUnFalloNoSaleOtraGenteConocida(t *testing.T) {
	ctx, p := t.Context(), &publicos{m: map[string][]byte{}}
	x := nuevaAula(t, nil)
	x.conNotas(p)
	x.naceCon(map[string]int64{"de la lista": 1000})
	c, u := x.carrera("la de la semana 0", x.r.Puestos[0], 0, 100) // enseñan a y b
	x.todas(u)
	x.epoca(0, x.nodos(3))
	x.notaSinMejora(p, 0, c)
	x.madurar(0)
	x.hastaPagada(0, 60)
	dia := x.r.Red.Perfil.Dia
	x.reloj.en(max(x.r.Reglas.FinEpoca(7)+(1+diasRegistros)*dia+1, x.reloj.ahora().Unix()), 0)
	const noSabe, conHistoria, soloLista = "no lo sabe", "conoce a quien enseñó", "conoce solo a la lista"
	mira := func(que string, i int, quiero string) {
		t.Helper()
		k, err := x.as[i].Conocen(ctx, 7)
		conoce := func(quien string) bool {
			return slices.ContainsFunc(k, func(y libro.DePuesto) bool { return y.Hizo[x.dir(quien)] > 0 })
		}
		dice := noSabe
		switch {
		case err == nil && conoce("a"):
			dice = conHistoria
		case err == nil && conoce("de la lista"):
			dice = soloLista
		case k != nil || !errors.Is(err, ErrTodavia):
			dice = "no dice que le falte nada"
		}
		if dice != quiero {
			t.Errorf("%s, el puesto %d %s, y se esperaba que %s: %v (%v)", que, i+1, dice, quiero, k, err)
		}
	}
	apaga := func(si bool) {
		for i := 2; i < len(x.as); i++ {
			x.apagado[i].Store(si)
		}
	}
	for _, i := range []int{0, 1} { // recién encendidos: no recuerdan nada
		x.as[i].ensenaban.m, x.as[i].ensenaban.pagadas = nil, nil
	}
	x.as[0].c.Cadena = &unaVezMal{x.as[0].c.Cadena, 1}
	mira("la cadena no contesta una vez", 0, noSabe)
	mira("y un momento después, sí", 0, conHistoria)
	x.vaciar(0, 0, 1)
	apaga(true)
	mira("empieza de cero, y los demás están apagados", 1, noSabe)
	apaga(false)
	mira("y cuando vuelven", 1, conHistoria)
	x.vaciar(0, todos()...)
	for _, a := range x.as {
		a.ensenaban.m, a.ensenaban.pagadas = nil, nil
	}
	mira("no las tiene nadie", 2, noSabe)
	x.reloj.mas(time.Duration(11*dia) * time.Second)
	mira("once DIA después", 2, noSabe)
	x.reloj.mas(time.Duration(2*dia) * time.Second)
	mira("trece DIA después", 2, soloLista)
}

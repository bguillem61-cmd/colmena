package libro_test

import (
	"errors"
	"maps"
	"math/big"
	"strings"
	"testing"

	"colmena/interno/examenes"
	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
)

type fichas = map[common.Address]int64

// pagaron son unas cuentas pagadas de una semana con nota: lo que enseñó cada cuenta a la IA de la red, lo que se creó por eso, y lo que puso cada una por la aspirante que cobró, si cobró alguna.
func pagaron(aLaRed fichas, u int64, aElla fichas) *libro.Resumen {
	l := func(m fichas) (l []libro.Ensena) {
		for d, n := range m {
			l = append(l, libro.Ensena{Cuenta: d, Unidades: n})
		}
		return l
	}
	r := &libro.Resumen{Ensenado: &libro.Ensenado{Nota: strings.Repeat("d", 64), U: big.NewInt(u), Cuentas: l(aLaRed)}}
	if aElla != nil {
		r.Aspirante = &libro.PagoAspirante{Cuentas: l(aElla)}
	}
	return r
}

// sinNota es lo mismo si la de la IA de la red no llegó a tenerla: se paga la cuarta parte.
func sinNota(r *libro.Resumen) *libro.Resumen { r.Ensenado.Nota = ""; return r }

// La media de las ocho últimas con nota en las que alguien cobró por enseñar, contada a mano: desde que hay una hasta que hay de sobra.
func TestLaHistoriaDeEnsenarEsLaMediaDeOchoSemanas(t *testing.T) {
	a, b, c := d(0xa), d(0xb), d(0xc)
	semanas := map[uint32]*libro.Resumen{
		0:  pagaron(fichas{a: 80, b: 7}, 1, nil),
		1:  nil,                                               // no se pagó: no cuenta
		2:  pagaron(fichas{a: 9000}, 0, nil),                  // eran pocas y no cobró nadie: tampoco
		3:  {},                                                // en esa red no había parte de enseñar
		4:  pagaron(fichas{a: 40}, 1, fichas{b: 100}),         // b se pasa a la aspirante
		5:  pagaron(fichas{b: 9000}, 0, fichas{a: 30, b: 50}), // solo cobra quien enseñó a la aspirante
		6:  pagaron(fichas{a: 60, c: 8}, 1, fichas{a: 50}),    // las dos cosas: lo mayor, no la suma
		7:  pagaron(fichas{a: 80}, 1, fichas{a: 81}),
		8:  pagaron(fichas{c: 800}, 1, nil),
		9:  pagaron(fichas{c: 800}, 1, nil),
		10: pagaron(fichas{c: 800}, 1, nil),
		11: pagaron(fichas{c: 800}, 1, nil),
		12: sinNota(pagaron(fichas{d(0xd): 1 << 50}, 1, nil)),      // se pagó sin nota: nadie ha mirado si es verdad
		13: sinNota(pagaron(fichas{a: 1 << 50}, 1, fichas{b: 30})), // y lo de la aspirante tampoco, aunque ella sí la tuviera
	}
	perdidas := map[uint32]bool{}
	de := func(w uint32) (*libro.Resumen, error) {
		if perdidas[w] {
			return nil, errors.New("no las tiene nadie")
		}
		return semanas[w], nil
	}
	for _, x := range []struct {
		e, nueva uint32
		cuantas  int
		de       fichas
	}{
		{6, 0, 0, nil}, // todavía no hay ninguna de hace siete
		{7, 0, 1, fichas{a: 80, b: 7}},
		{8, 0, 1, fichas{a: 80, b: 7}}, {9, 0, 1, fichas{a: 80, b: 7}}, {10, 0, 1, fichas{a: 80, b: 7}},
		{11, 4, 2, fichas{a: 60, b: 53}}, // (80+40)/2 y (7+100)/2
		{12, 5, 3, fichas{a: 50, b: 52}}, // (80+40+30)/3 y (7+100+50)/3
		{13, 6, 4, fichas{a: 52, b: 39, c: 2}},
		{14, 7, 5, fichas{a: 58, b: 31, c: 1}}, // (80+40+30+60+81)/5
		{15, 8, 6, fichas{a: 48, b: 26, c: 134}},
		{17, 10, 8, fichas{a: 36, b: 19, c: 301}},
		{18, 11, 8, fichas{a: 26, b: 18, c: 401}}, // la 0 ya no: (40+30+60+81)/8, (100+50)/8 y (8+4·800)/8
		{19, 11, 8, fichas{a: 26, b: 18, c: 401}},
		{20, 11, 8, fichas{a: 26, b: 18, c: 401}},
		{30, 11, 8, fichas{a: 26, b: 18, c: 401}}, // y si después no enseña nadie, sigue valiendo
	} {
		h, err := libro.HistoriaDeEnsenar(x.e, de)
		if err != nil {
			t.Fatal(x.e, err)
		}
		if x.cuantas == 0 {
			if h != nil {
				t.Errorf("la %d: ya hay historia: %+v", x.e, h)
			}
			continue
		}
		if h == nil || h.Semana != x.nueva || h.Semanas != x.cuantas || !maps.Equal(h.De, x.de) {
			t.Errorf("la %d: sale %+v y toca %+v", x.e, h, x)
		}
	}
	// Una pagada de la que nadie tiene las cuentas, entre las ocho: no se sabe. En cuanto hay ocho más nuevas ya no hace falta.
	perdidas[0] = true
	if h, err := libro.HistoriaDeEnsenar(17, de); err == nil || !strings.Contains(err.Error(), "época 0") {
		t.Errorf("se la inventa: %+v %v", h, err)
	}
	if h, err := libro.HistoriaDeEnsenar(18, de); err != nil || h.De[a] != 26 {
		t.Errorf("le hace falta una que ya no cuenta: %+v %v", h, err)
	}
}

// Trampa: un puesto abre otra carrera de la IA de la red con cuentas suyas y trabajo inventado. Esa semana nadie pone nota, y se paga la cuarta parte a la que más trabajo dice, que es la suya. Las cifras son las de una simulación.
// Si esa semana diera historia, sus cuatro cuentas tendrían siete después casi todas las papeletas para examinar a las aspirantes, el respaldo por el que se cobra, y el peso para llevarse a los demás y para el sorteo de otra red.
func TestUnaCarreraInventadaQueCobraSinNotaNoDaPeso(t *testing.T) {
	inventadas := fichas{d(0xf1): 1933312, d(0xf2): 1933312, d(0xf3): 1949696, d(0xf4): 1966080}
	honradas := fichas{d(1): 11374, d(2): 12004, d(3): 11184}
	r, _ := elEjemplo()
	for _, cual := range []int{0, 5, 20} { // en la primera semana, con pocas de historia y con todas
		var l []*libro.Resumen
		for e := range 40 {
			if x := pagaron(honradas, 1, nil); e != cual {
				l = append(l, x)
			} else {
				l = append(l, sinNota(pagaron(inventadas, 1, nil)))
			}
		}
		if n := l[cual].LoQueEnseno(); len(n) != 0 {
			t.Errorf("la %d, sin nota, da papeletas en el sorteo de los puestos de otra red: %v", cual, n)
		}
		for e := cual; e < 40; e++ {
			h, err := libro.HistoriaDeEnsenar(uint32(e), func(w uint32) (*libro.Resumen, error) { return l[w], nil })
			if err != nil {
				t.Fatal(err)
			}
			if h == nil { // todavía no ha pagado ninguna con nota: vale la lista con la que nació la red
				continue
			}
			for c := range inventadas {
				if h.De[c] != 0 || r.Conocida(h)[c] != 0 || examenes.Papeletas(honradas, h.De)[c] != 0 || h.Respaldo(inventadas)[c] != 0 {
					t.Fatalf("la trampa fue en la %d, y en la %d %v tiene peso: %v", cual, e, c, h.De)
				}
			}
			for c, n := range honradas {
				if h.De[c] != n {
					t.Fatalf("la trampa fue en la %d, y en la %d una honrada ha perdido el suyo: %v", cual, e, h.De)
				}
			}
		}
	}
}

// Si la IA de la red se queda sin nota unas semanas y en ellas cobra una aspirante, quien enseña a la de la red no pierde peso: no ha dejado de hacerlo. Contando solo lo de la aspirante, a las ocho no le quedaba nada.
func TestSinNotaNadieGanaNiPierdePeso(t *testing.T) {
	ana, blas := d(0xa), d(0xb)
	semanas := map[uint32]*libro.Resumen{}
	for w := range uint32(8) {
		semanas[w] = pagaron(fichas{ana: 800}, 1, fichas{blas: 100})
		semanas[w+8] = sinNota(pagaron(fichas{ana: 800}, 1, fichas{blas: 100}))
	}
	for e := uint32(14); e < 30; e++ {
		h, err := libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return semanas[w], nil })
		if err != nil || h == nil || h.Semana != 7 || !maps.Equal(h.De, fichas{ana: 800, blas: 100}) {
			t.Fatalf("la %d: %+v %v", e, h, err)
		}
	}
}

// Y si no hay nota en muchas semanas, la historia se queda como estaba: ni se pierde ni crece. Vuelve a moverse con la primera que la tenga, siete después.
func TestSinNotasLaHistoriaSeQuedaComoEstaba(t *testing.T) {
	viejas, nuevas := fichas{d(1): 100, d(2): 50}, fichas{d(2): 50, d(3): 100}
	de := func(w uint32) (*libro.Resumen, error) {
		switch {
		case w < 8:
			return pagaron(viejas, 1, nil), nil
		case w < 30:
			return sinNota(pagaron(nuevas, 1, nil)), nil
		}
		return pagaron(nuevas, 1, nil), nil
	}
	for e, quiero := range map[uint32]fichas{15: viejas, 25: viejas, 36: viejas, 37: {d(1): 87, d(2): 50, d(3): 12}, 44: nuevas} {
		if h, err := libro.HistoriaDeEnsenar(e, de); err != nil || !maps.Equal(h.De, quiero) {
			t.Errorf("la %d: %+v (%v), y tocaba %v", e, h, err, quiero)
		}
	}
	// Una red que no ha tenido ninguna nota no tiene historia: vale la lista con la que nació.
	if h, err := libro.HistoriaDeEnsenar(30, func(uint32) (*libro.Resumen, error) { return sinNota(pagaron(nuevas, 1, nil)), nil }); h != nil || err != nil {
		t.Errorf("sin ninguna nota sale %+v (%v)", h, err)
	}
}

// red de mentira, semana a semana: lo que hace cada cuenta por la IA de la red y lo que dice haber hecho por la aspirante, que cobra todas las semanas y no da más que lo que tenga de historia.
func semanasSeguidas(cuantas int, hace func(e int) (aLaRed, aElla fichas)) (l []*libro.Resumen, historias []*libro.Ensenaban) {
	for e := range cuantas {
		h, _ := libro.HistoriaDeEnsenar(uint32(e), func(w uint32) (*libro.Resumen, error) { return l[w], nil })
		aLaRed, aElla := hace(e)
		l, historias = append(l, pagaron(aLaRed, 1, h.Respaldo(aElla))), append(historias, h)
	}
	return l, historias
}

// Trampa: juntar en una semana el trabajo de ocho. Da el mismo peso que repartirlo, y no más, en las papeletas con las que se sortea quién examina y en el respaldo.
func TestJuntarElTrabajoEnUnaSemanaNoDaMas(t *testing.T) {
	junta, reparte, resto := d(1), d(2), d(3)
	_, h := semanasSeguidas(60, func(e int) (fichas, fichas) {
		l := fichas{reparte: 50, resto: 900}
		if e%8 == 3 {
			l[junta] = 8 * 50
		}
		return l, nil
	})
	for e := 14; e < 60; e++ { // ya con ocho semanas
		if h[e].De[junta] != 50 || h[e].De[reparte] != 50 {
			t.Fatalf("la %d: %v", e, h[e].De)
		}
		// En las semanas en que no hace nada, su parte es la mitad de la de quien sigue: esa semana solo cuenta la historia.
		p := examenes.Papeletas(fichas{reparte: 50, resto: 900}, h[e].De)
		if total := p[junta] + p[reparte] + p[resto]; 100*p[junta] > 3*total || p[reparte] != 100 {
			t.Fatalf("la %d: papeletas %v", e, p)
		}
	}
}

// Trampa: quien lleva la carrera de la aspirante que cobra apunta en ella a sus cuentas todo lo que admiten. Una sigue trabajando además para la IA de la red y la otra no hace nada: la primera se queda como estaba, y la
// segunda conserva lo que tenía. Ninguna crece, ni en dos años.
func TestApuntarseDeMasEnLaAspiranteNoAumentaLaHistoria(t *testing.T) {
	trabaja, solo, honrada, seVa := d(1), d(2), d(3), d(4)
	_, h := semanasSeguidas(104, func(e int) (fichas, fichas) {
		l := fichas{trabaja: 100, honrada: 100}
		if e < 20 {
			l[solo], l[seVa] = 100, 100
		}
		return l, fichas{trabaja: 1 << 50, solo: 1 << 50}
	})
	for e := 7; e < 104; e++ {
		if x := h[e].De; x[trabaja] != 100 || x[solo] != 100 || x[honrada] != 100 {
			t.Fatalf("la %d: %v", e, x)
		}
	}
	if n, si := h[103].De[seVa]; si { // y quien se va sin más la pierde
		t.Errorf("le quedan %d", n)
	}
}

// Quien falta dos meses no se queda sin historia de golpe, y al volver la recupera poco a poco: un octavo por semana, contado siete después.
func TestQuienFaltaDosMesesYVuelve(t *testing.T) {
	va, sigue := d(1), d(2)
	_, h := semanasSeguidas(60, func(e int) (fichas, fichas) {
		l := fichas{sigue: 80}
		if e < 20 || e >= 29 { // falta nueve semanas
			l[va] = 80
		}
		return l, nil
	})
	for e, quiero := range map[int]int64{26: 80, 27: 70, 29: 50, 30: 40, 33: 10, 34: 0, 35: 0, 36: 10, 40: 50, 43: 80, 59: 80} {
		if n := h[e].De[va]; n != quiero || h[e].De[sigue] != 80 {
			t.Errorf("la %d: %d, y tocaban %d", e, n, quiero)
		}
	}
}

// Poca compara con toda la gente que enseñaba, también la que se pasó a la aspirante: si solo contara a los que siguen con la IA de la red, a las quince semanas los pocos que quedan ya no parecerían pocos.
func TestLosQueQuedanSiguenSiendoPocos(t *testing.T) {
	queda := d(1)
	quedan := fichas{queda: 100}
	_, h := semanasSeguidas(60, func(e int) (fichas, fichas) {
		todos := fichas{queda: 100}
		for i := 2; i <= 9; i++ {
			todos[d(i)] = 100
		}
		if e < 20 {
			return todos, nil
		}
		return quedan, todos // los otros ocho enseñan a la aspirante, que cobra cada semana
	})
	for e := 20; e < 60; e++ {
		if !examenes.Poca(quedan, h[e].De) {
			t.Fatalf("la %d: uno de nueve ya parece bastante: %v", e, h[e].De)
		}
	}
}

// De cuántas semanas sale se escribe en las cuentas, y tiene que poder ser.
func TestDeCuantasSemanasPuedeSalir(t *testing.T) {
	for _, x := range []struct {
		semana  uint32
		semanas int
		vale    bool
	}{{13, 8, true}, {13, 1, true}, {13, 9, false}, {13, 0, false}, {14, 8, false}, {6, 7, true}, {6, 8, false}, {0, 1, true}, {0, 2, false}} {
		r, en := elEjemplo()
		en.Epoca, en.Ensenanza.Antes.Semana, en.Ensenanza.Antes.Semanas = 20, x.semana, x.semanas
		k, err := r.Cerrar(en)
		if (err == nil) != x.vale {
			t.Errorf("%+v: %v", x, err)
		}
		if err != nil {
			continue
		}
		if s, err := libro.LeerResumen(k.Resumen); err != nil || s.Aspirante.Semana != x.semana || s.Aspirante.Semanas != x.semanas {
			t.Errorf("%+v: se lee %+v %v", x, s, err)
		}
	}
}

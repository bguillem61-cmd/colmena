package libro_test

import (
	"errors"
	"maps"
	"math/big"
	"slices"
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

// abre dice qué puesto abrió la carrera de esas cuentas. Sin decirlo, ninguno.
func abre(puesto int, r *libro.Resumen) *libro.Resumen { r.Ensenado.Puesto = puesto; return r }

// turno es el puesto que abre una semana, si abren los nueve por orden.
func turno(e int) int { return 1 + e%9 }

// historiaDe es la de una semana, con las de antes en l.
func historiaDe(t *testing.T, e int, l []*libro.Resumen) *libro.Ensenaban {
	t.Helper()
	h, err := libro.HistoriaDeEnsenar(uint32(e), func(w uint32) (*libro.Resumen, error) {
		if int(w) >= len(l) {
			t.Fatalf("la historia de la %d mira la %d", e, w)
		}
		return l[w], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// parte es la que tienen esas cuentas de todo el peso.
func parte(de fichas, suyas ...common.Address) float64 {
	var suyo, todo float64
	for c, n := range de {
		if todo += float64(n); slices.Contains(suyas, c) {
			suyo += float64(n)
		}
	}
	if todo == 0 {
		return 0
	}
	return suyo / todo
}

// La media de la última semana con nota de cada puesto en la que alguien cobró por enseñar, contada a mano: desde que hay una hasta que hay de sobra. pruebas/prueba_contable2.py tiene el mismo ejemplo.
func TestLaHistoriaDeEnsenarEsLaMediaDeLaUltimaDeCadaPuesto(t *testing.T) {
	a, b, c, x := d(0xa), d(0xb), d(0xc), d(0xd)
	semanas := []*libro.Resumen{
		0:  abre(1, pagaron(fichas{a: 80, b: 7}, 1, nil)),
		1:  nil,                                                        // no se pagó: no cuenta
		2:  abre(2, pagaron(fichas{a: 9000}, 0, nil)),                  // eran pocas y no cobró nadie: tampoco
		3:  {},                                                         // en esa red no había parte de enseñar
		4:  abre(2, pagaron(fichas{a: 40}, 1, fichas{b: 100})),         // b se pasa a la aspirante
		5:  abre(3, pagaron(fichas{b: 9000}, 0, fichas{a: 30, b: 50})), // solo cobra quien enseñó a la aspirante
		6:  abre(1, pagaron(fichas{a: 60, c: 8}, 1, fichas{a: 50})),    // las dos cosas: lo mayor, no la suma. Y la 0 ya no cuenta: era del mismo puesto
		7:  abre(4, pagaron(fichas{a: 80}, 1, fichas{a: 81})),
		8:  abre(5, pagaron(fichas{c: 800}, 1, nil)),
		9:  abre(5, pagaron(fichas{b: 900}, 1, nil)),
		10: abre(6, pagaron(fichas{a: 10}, 1, nil)),
		11: pagaron(fichas{b: 90}, 1, fichas{x: 90}),                        // no es de ninguno de los nueve: no cuenta nada, ni lo de la aspirante
		12: abre(4, sinNota(pagaron(fichas{x: 1 << 50}, 1, nil))),           // se pagó sin nota: nadie ha mirado si es verdad. Ni cuenta, ni le quita el sitio a la 7
		13: abre(7, sinNota(pagaron(fichas{a: 1 << 50}, 1, fichas{b: 30}))), // y lo de la aspirante tampoco, aunque ella sí la tuviera
		14: abre(7, pagaron(fichas{a: 100}, 1, nil)),
		15: abre(8, pagaron(fichas{a: 100}, 1, nil)),
		16: abre(9, pagaron(fichas{a: 100}, 1, nil)), // ya están los nueve
		17: abre(1, pagaron(fichas{b: 60}, 1, nil)),
		18: abre(2, pagaron(fichas{b: 50}, 1, nil)),
		19: abre(3, pagaron(fichas{b: 50}, 1, nil)),
		20: abre(4, pagaron(fichas{b: 50}, 1, nil)),
		21: abre(5, pagaron(fichas{b: 50}, 1, nil)),
		22: abre(6, pagaron(fichas{b: 50}, 1, nil)),
		90: nil,
	}
	perdidas := map[uint32]bool{}
	de := func(w uint32) (*libro.Resumen, error) {
		if perdidas[w] {
			return nil, errors.New("no las tiene nadie")
		}
		return semanas[w], nil
	}
	for _, y := range []struct {
		e, nueva uint32
		cuantas  int
		normal   int64
		de       fichas
	}{
		{6, 0, 0, 0, nil}, // todavía no hay ninguna de hace siete
		{7, 0, 1, 87, fichas{a: 80, b: 7}},
		{8, 0, 1, 87, fichas{a: 80, b: 7}}, {9, 0, 1, 87, fichas{a: 80, b: 7}}, {10, 0, 1, 87, fichas{a: 80, b: 7}},
		{11, 4, 2, 87, fichas{a: 58, b: 53}},                                                     // de 87 y 140, la normal es la menor. La de 140 pasa de 130,5: los 40 de a se quedan en ⌊40·261/280⌋ = 37, y los 100 de b, que puso por la aspirante, no se tocan. (80+37)/2 y (7+100)/2
		{12, 5, 3, 87, fichas{a: 49, b: 52}},                                                     // de 80, 87 y 140, la del medio: (80+37+30)/3 y (7+100+50)/3
		{13, 6, 3, 80, fichas{a: 41, b: 50, c: 2}},                                               // de 68, 80 y 140: los 40 de a son ⌊40·240/280⌋ = 34. (60+30+34)/3, (50+100)/3 y 8/3
		{14, 7, 4, 80, fichas{a: 51, b: 37, c: 2}},                                               // de 68, 80, 81 y 140, la menor de las dos del medio: (81+60+30+34)/4
		{15, 8, 5, 81, fichas{a: 41, b: 30, c: 25}},                                              // los 800 de c son vez y media 81, 121: (8+121)/5
		{16, 9, 5, 81, fichas{a: 41, b: 54, c: 1}},                                               // y los 900 de b, lo mismo: (121+50+100)/5
		{17, 10, 6, 80, fichas{a: 35, b: 45, c: 1}},                                              // de 10, 68, 80, 81, 140 y 900: (120+50+100)/6
		{18, 10, 6, 80, fichas{a: 35, b: 45, c: 1}},                                              // la que no es de ninguno
		{19, 10, 6, 80, fichas{a: 35, b: 45, c: 1}}, {20, 10, 6, 80, fichas{a: 35, b: 45, c: 1}}, // las dos sin nota
		{21, 14, 7, 81, fichas{a: 45, b: 38, c: 1}}, // de 10, 68, 80, 81, 100, 140 y 900, la del medio: (100+10+81+60+30+34)/7 y (121+50+100)/7
		{22, 15, 8, 81, fichas{a: 51, b: 33, c: 1}},
		{23, 16, 9, 100, fichas{a: 57, b: 33}}, // los nueve. La de 140 ya no se recorta, y los 900 de b son 150: (3·100+10+81+60+30+40)/9 y (150+50+100)/9
		{24, 17, 9, 100, fichas{a: 51, b: 40}},
		{25, 18, 9, 81, fichas{a: 46, b: 31}}, // la de 140 ya no cuenta: (3·100+10+81+30)/9 y (50+60+121+50)/9
		{29, 22, 9, 50, fichas{a: 25, b: 34}}, // los nueve están entre la 14 y la 22. Las de 100 se quedan en 75: 3·75/9 y (5·50+60)/9
		{40, 22, 9, 50, fichas{a: 25, b: 34}}, // y si después no enseña nadie, sigue valiendo
		{73, 22, 9, 50, fichas{a: 25, b: 34}}, // hasta que pasa un año: se mira de la 66 a la 14
		{74, 22, 8, 50, fichas{a: 18, b: 38}}, // y ahora hasta la 15: 2·75/8 y 310/8
		{81, 22, 1, 50, fichas{b: 50}},
		{82, 0, 0, 0, nil},
	} {
		h, err := libro.HistoriaDeEnsenar(y.e, de)
		if err != nil {
			t.Fatal(y.e, err)
		}
		if y.cuantas == 0 {
			if h != nil {
				t.Errorf("la %d: ya hay historia: %+v", y.e, h)
			}
			continue
		}
		if h == nil || h.Semana != y.nueva || h.Semanas != y.cuantas || h.Para != y.e || h.Normal.Int64() != y.normal || !maps.Equal(h.De, y.de) {
			t.Errorf("la %d: sale %+v y toca %+v", y.e, h, y)
		}
	}
	// Una pagada de la que nadie tiene las cuentas: no se sabe, mientras falte algún puesto por encontrar. En cuanto están los nueve ya no hace falta.
	perdidas[0] = true
	if h, err := libro.HistoriaDeEnsenar(22, de); err == nil || !strings.Contains(err.Error(), "época 0") {
		t.Errorf("se la inventa: %+v %v", h, err)
	}
	if h, err := libro.HistoriaDeEnsenar(23, de); err != nil || h.De[a] != 57 {
		t.Errorf("le hace falta una que ya no cuenta: %+v %v", h, err)
	}
	// Ni cuando ya ha pasado un año, aunque algún puesto no abra nunca: si no, unas cuentas perdidas paraban a las aspirantes para siempre.
	perdidas[14] = true
	if _, err := libro.HistoriaDeEnsenar(73, de); err == nil {
		t.Error("se inventa la 14")
	}
	if h, err := libro.HistoriaDeEnsenar(74, de); err != nil || h.De[a] != 18 {
		t.Errorf("le hace falta una de hace más de un año: %+v %v", h, err)
	}
}

// En una red que crece de diez personas a mil, cinco de los nueve puestos dejan de llevar mesa cuando eran pocas. Sus semanas son más de la mitad, así que lo normal seguía siendo lo de entonces, para siempre: a cada uno se le reconocía la décima parte de
// lo que hacía. Ahora se arregla solo al año. Y quien tenía uno de esos puestos y ya no enseña, lo mismo: deja de pesar.
func TestLaSemanaDeQuienYaNoLlevaMesaCaducaAlAno(t *testing.T) {
	const M = 1000
	suya := d(0xf1)
	var l []*libro.Resumen
	for e := range 90 {
		m, puesto := fichas{}, turno(e)
		personas := 10
		if e > 8 {
			personas, puesto = 1000, 1+e%4
		}
		for i := range personas {
			m[d(0x1000+i)] = M
		}
		if e == 8 {
			m[suya] = 5 * M
		}
		l = append(l, abre(puesto, pagaron(m, 1, nil)))
	}
	for _, y := range []struct {
		e        int
		reconoce int64 // a cada uno de los que llegaron
		conserva bool  // si pesa quien se fue
	}{{20, 9, true}, {63, 9, true}, {64, 11, true}, {65, 4 * M / 7, true}, {66, 4 * M / 6, true}, {67, 4 * M / 5, true}, {68, M, false}} { // las pequeñas son de la 4 a la 8
		if h := historiaDe(t, y.e, l); h.De[d(0x1000+500)] != y.reconoce || h.De[suya] > 0 != y.conserva {
			t.Errorf("la %d, con %d semanas: a cada uno se le reconocen %d de %d, y a quien se fue, %d", y.e, h.Semanas, h.De[d(0x1000+500)], M, h.De[suya])
		}
	}
}

// Trampa: un puesto apunta a cuentas suyas el trabajo que quiera en las semanas que abre, y consigue que tengan nota. Con la media de las ocho últimas, fueran de quien fueran, a las quince semanas el peso era suyo entero. Ahora tiene una semana de
// nueve, y como mucho vale vez y media una normal: espere su turno o no, y apunte lo que apunte, no pasa de 1,5 de 9,5. Mientras las de los demás no caduquen: si en un año solo fueran suyas todas, se quedaría con todo. Eso lo impide el orden de cada
// semana (Turno), con que abra alguna vez uno solo de los que llevan mesa.
func TestQuienAbreTodasLasSemanasTieneUnaDeNueve(t *testing.T) {
	honradas := fichas{d(1): 10_000, d(2): 12_000, d(3): 8_000}
	suyas := []common.Address{d(0xf1), d(0xf2), d(0xf3)}
	for _, hincha := range []int64{15_000, 20_000, 2_000_000, 1 << 50} { // vez y media, el doble, doscientas veces y lo que quepa
		for que, suya := range map[string]func(e int) bool{"espera su turno": func(e int) bool { return turno(e) == 9 }, "abre siempre desde la 20": func(e int) bool { return turno(e) == 9 || e >= 20 }} {
			for _, conGente := range []bool{true, false} { // dejando sitio a los demás, o a nadie
				var l []*libro.Resumen
				mayor := 0.0
				for e := range 70 { // la 11 es la más vieja de las que cuentan de los demás, y caduca en la 71
					if h := historiaDe(t, e, l); e >= 9+7 {
						mayor = max(mayor, parte(h.De, suyas...))
						if h.Semanas != 9 || examenes.Poca(honradas, h.De) { // ni hace que una semana de las de siempre parezca poca, que pararía las mejoras de la IA
							t.Fatalf("%s, %d: en la %d cuentan %d semanas, o 30.000 ya parece poco: %v", que, hincha, e, h.Semanas, h.De)
						}
					}
					if !suya(e) {
						l = append(l, abre(turno(e), pagaron(honradas, 1, nil)))
						continue
					}
					m := fichas{}
					if conGente {
						maps.Copy(m, honradas)
					}
					for _, c := range suyas {
						m[c] = hincha
					}
					l = append(l, abre(9, pagaron(m, 1, nil)))
				}
				if mayor > 1.5/9.5+1e-4 || mayor < 0.09 {
					t.Errorf("%s, %d cada una, con gente %v: llega al %.1f %% del peso", que, hincha, conGente, 100*mayor)
				}
			}
		}
	}
}

// Ninguna semana pesa más de vez y media una normal, mientras la normal no sea suya: con k de las n que cuentan, 1,5·k de n + k/2. La normal es suya si tiene más de la mitad. Ahí deja de haber tope, y lo dice docs/limites.md. Con la mitad justa
// llega al 60 %: cuando la normal era la mayor de las dos del medio, también era suya, y se quedaba con más del 90 %.
func TestCuantoPesanVariosPuestosJuntos(t *testing.T) {
	honradas, suya := fichas{d(1): 10_000, d(2): 12_000, d(3): 8_000}, d(0xf1)
	for n := 1; n <= 9; n++ {
		for k := 1; k <= n; k++ {
			for _, hincha := range []int64{45_000, 60_000, 1 << 50} {
				var l []*libro.Resumen
				for i := range n {
					m := honradas
					if i >= n-k {
						m = fichas{suya: hincha}
					}
					l = append(l, abre(1+i, pagaron(m, 1, nil)))
				}
				p, tope := parte(historiaDe(t, n-1+7, l).De, suya), 1.5*float64(k)/(float64(n)+float64(k)/2)
				if 2*k > n {
					if hincha == 1<<50 && p < .999 {
						t.Errorf("%d de %d: la normal es suya, y se queda en el %.1f %%. Si ya no es así, hay que cambiar lo que dicen los textos", k, n, 100*p)
					}
				} else if p > tope+1e-4 {
					t.Errorf("%d de %d, apuntando %d: tiene el %.2f %% y el tope es el %.2f %%", k, n, hincha, 100*p, 100*tope)
				}
			}
		}
	}
}

// Trabajar más nunca da menos peso, ni una unidad de más le quita a nadie la mitad del suyo. Con el tope de antes, pasar del doble de la normal bajaba la semana entera de golpe: una cuenta que pasaba de 30.000 a 30.001 caía de 15.000 a 7.500, y
// las demás, de 10.000 a 7.499.
func TestElTopeNoTieneEscalon(t *testing.T) {
	peso := func(grande int64) (suyo, otra int64) {
		var l []*libro.Resumen
		for e := range 9 {
			m := fichas{d(1): 10_000, d(2): 10_000, d(3): 10_000}
			if e%2 == 1 { // la cuenta grande enseña una semana sí y otra no
				m[d(9)] = grande
			}
			l = append(l, abre(turno(e), pagaron(m, 1, nil)))
		}
		h := historiaDe(t, 15, l)
		return h.De[d(9)], h.De[d(1)]
	}
	a, b := peso(100)
	for n := int64(200); n <= 60_000; n += 100 {
		c, e := peso(n)
		if c < a || e > b || b-e > 20 {
			t.Fatalf("de %d a %d, ella pasa de %d a %d, y las demás de %d a %d", n-100, n, a, c, b, e)
		}
		a, b = c, e
	}
	c, e := peso(15_001) // una más de la que hace que esas semanas pasen de vez y media
	if a, b := peso(15_000); a != 4*15_000/9 || b != 10_000 || c != a || b-e > 1 {
		t.Errorf("con 15.000, %d y %d; con una más, %d y %d", a, b, c, e)
	}
}

// Las cantidades más grandes que se pueden escribir en unas cuentas: la suma de varias semanas no cabe en 64 bits, y la media sí. Con la suma en 64 bits, dos semanas de 2^62 daban −2^62 en este programa y 2^62 en el otro.
func TestLaHistoriaConNumerosEnormes(t *testing.T) {
	const mayor = 1<<63 - 1
	a, b := d(1), d(2)
	for _, x := range []struct {
		cuantas int
		n       int64
	}{{2, 1 << 62}, {9, 1 << 62}, {9, mayor}} {
		var l []*libro.Resumen
		for i := range x.cuantas {
			l = append(l, abre(1+i, pagaron(fichas{a: x.n, b: 3}, 1, fichas{b: x.n})))
		}
		if h := historiaDe(t, x.cuantas-1+7, l); h.De[a] != x.n || h.De[b] != x.n || h.Normal.Cmp(new(big.Int).Lsh(big.NewInt(x.n), 1)) != 0 {
			t.Errorf("%d semanas de %d: %+v", x.cuantas, x.n, h)
		}
	}
	// Y recortando: de tres, dos de 2 y una con la mayor, que se queda en vez y media.
	l := []*libro.Resumen{abre(1, pagaron(fichas{a: 2}, 1, nil)), abre(2, pagaron(fichas{a: 2}, 1, nil)), abre(3, pagaron(fichas{a: mayor}, 1, nil))}
	if h := historiaDe(t, 9, l); h.De[a] != (2+2+3)/3 {
		t.Errorf("recortada: %+v", h)
	}
}

// Quien enseña de verdad, pero solo mientras casi no hay nadie, no se queda con la parte que tuvo cuando llegan cien veces más. Vale mientras las semanas pequeñas sean menos de la mitad: con la mitad o más, lo normal es eso, las grandes se recortan
// hasta ahí y tiene más de la sexta parte. Es lo que cuesta que la normal sea la menor de las dos del medio cuando los puestos que han abierto son pares; con los nueve, la del medio es una sola.
func TestQuienEnsenoCuandoNoHabiaNadieNoSeQuedaConElPeso(t *testing.T) {
	const M = 1_000_000
	suyas := []common.Address{d(0xf1), d(0xf2), d(0xf3)}
	for _, y := range [][2]int{{9, 1}, {9, 2}, {9, 3}, {9, 4}, {9, 5}, {8, 3}, {8, 4}, {4, 1}, {4, 2}} {
		n, pocas := y[0], y[1]
		var l []*libro.Resumen
		for e := range n {
			m := fichas{}
			if e < pocas { // cinco personas honradas, y él con lo de otras cinco
				for i := range 5 {
					m[d(1+i)] = M
				}
				for _, c := range suyas {
					m[c] = 5 * M / 3
				}
			} else { // mil honradas, y él nada
				for i := range 1000 {
					m[d(0x1000+i)] = M
				}
			}
			l = append(l, abre(turno(e), pagaron(m, 1, nil)))
		}
		if p := parte(historiaDe(t, n-1+7, l).De, suyas...); 2*pocas < n && p > .006 || 2*pocas >= n && p < .16 {
			t.Errorf("con %d semanas pequeñas de %d tiene el %.1f %%", pocas, n, 100*p)
		}
	}
}

// Trampa: abrir con una semana casi vacía, para que lo normal sea eso y a todos les quede casi nada, y con ello casi nada que cobrar por una aspirante. Hacen falta las de la mitad de los puestos que han abierto alguna, o más: mientras solo hayan
// abierto dos, basta con uno. Lo dice docs/limites.md.
func TestUnaSemanaCasiVaciaNoDejaATodosSinNada(t *testing.T) {
	for n := 2; n <= 9; n++ {
		for k := 1; k < n; k++ {
			var l []*libro.Resumen
			for i := range n {
				m := fichas{d(1): 1_000_000, d(2): 1_000_000, d(3): 1_000_000}
				if i >= n-k {
					m = fichas{d(0xf1): 100, d(0xf2): 100, d(0xf3): 100}
				}
				l = append(l, abre(1+i, pagaron(m, 1, nil)))
			}
			queda, media := historiaDe(t, n-1+7, l).De[d(1)], 1_000_000*int64(n-k)/int64(n)
			if baja := 2*k >= n; !baja && queda != media || baja && queda > 200 {
				t.Errorf("%d casi vacías de %d: a cada uno le quedan %d de %d", k, n, queda, media)
			}
		}
	}
}

// Con casi nadie enseñando, la red no cambia sola de IA (examenes.Poca): esa nota la habrían puesto los pocos que quedan. Aquí queda una persona de diez. Avisa mientras las semanas flojas no sean más de la mitad; después lo normal ya es eso.
func TestPocaAvisaHastaQueLoFlojoEsLoNormal(t *testing.T) {
	muchas, pocas := fichas{d(1): 10_000}, fichas{d(1): 10_000}
	for i := 2; i <= 10; i++ {
		muchas[d(i)] = 10_000
	}
	for flojas := range 9 {
		var l []*libro.Resumen
		for w := range 9 {
			m := muchas
			if w >= 9-flojas {
				m = pocas
			}
			l = append(l, abre(turno(w), pagaron(m, 1, nil)))
		}
		if avisa := examenes.Poca(pocas, historiaDe(t, 15, l).De); avisa != (flojas <= 4) {
			t.Errorf("con %d semanas flojas de nueve, avisa %v", flojas, avisa)
		}
	}
}

// Lo que se pone por una aspirante no se baja: ya no pasa de lo que tenía cada uno. Así, quien le enseña conserva lo suyo aunque alguien hinche una semana o se vaya casi toda la gente.
func TestQuienEnsenaAUnaAspiranteConservaLoSuyo(t *testing.T) {
	pasa, sigue, hincha := d(1), d(2), d(0xf)
	for que, hace := range map[string]func(e int) fichas{
		"hinchan una de cada cinco": func(e int) fichas {
			l := fichas{sigue: 500}
			if e > 20 && e%5 == 0 {
				l[hincha] = 1 << 40
			}
			return l
		},
		"se va casi toda la gente": func(e int) fichas {
			if e < 40 {
				return fichas{sigue: 9000}
			}
			return fichas{sigue: 10}
		},
	} {
		_, h := semanasSeguidas(104, func(e int) (fichas, fichas) {
			l := hace(e)
			if e < 15 {
				l[pasa] = 100
				return l, nil
			}
			return l, fichas{pasa: 1 << 40}
		})
		for e := 7; e < 104; e++ {
			if h[e].De[pasa] != 100 {
				t.Fatalf("%s: en la %d le quedan %d", que, e, h[e].De[pasa])
			}
		}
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
			if x := abre(turno(e), pagaron(honradas, 1, nil)); e != cual {
				l = append(l, x)
			} else {
				l = append(l, abre(turno(e), sinNota(pagaron(inventadas, 1, nil))))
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
				if h.De[c] != 0 || r.Conocida(h)[c] != 0 || h.Respaldo(inventadas)[c] != 0 {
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

// Si la IA de la red se queda sin nota unas semanas y en ellas cobra una aspirante, quien enseña a la de la red no pierde peso: no ha dejado de hacerlo. Contando solo lo de la aspirante, a las nueve no le quedaba nada.
func TestSinNotaNadieGanaNiPierdePeso(t *testing.T) {
	ana, blas := d(0xa), d(0xb)
	semanas := map[uint32]*libro.Resumen{}
	for w := range uint32(9) {
		semanas[w] = abre(turno(int(w)), pagaron(fichas{ana: 800}, 1, fichas{blas: 100}))
		semanas[w+9] = abre(turno(int(w)), sinNota(pagaron(fichas{ana: 800}, 1, fichas{blas: 100})))
	}
	for e := uint32(15); e < 30; e++ {
		h, err := libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return semanas[w], nil })
		if err != nil || h == nil || h.Semana != 8 || h.Semanas != 9 || !maps.Equal(h.De, fichas{ana: 800, blas: 100}) {
			t.Fatalf("la %d: %+v %v", e, h, err)
		}
	}
}

// Y si no hay nota en muchas semanas, la historia se queda como estaba: ni se pierde ni crece. Vuelve a moverse con la primera que la tenga, siete después.
func TestSinNotasLaHistoriaSeQuedaComoEstaba(t *testing.T) {
	viejas, nuevas := fichas{d(1): 100, d(2): 50}, fichas{d(2): 50, d(3): 100}
	de := func(w uint32) (*libro.Resumen, error) {
		switch {
		case w < 9:
			return abre(turno(int(w)), pagaron(viejas, 1, nil)), nil
		case w < 30:
			return abre(turno(int(w)), sinNota(pagaron(nuevas, 1, nil))), nil
		}
		return abre(turno(int(w)), pagaron(nuevas, 1, nil)), nil
	}
	for e, quiero := range map[uint32]fichas{16: viejas, 25: viejas, 36: viejas, 37: {d(1): 88, d(2): 50, d(3): 11}, 44: {d(1): 11, d(2): 50, d(3): 88}, 45: nuevas} {
		if h, err := libro.HistoriaDeEnsenar(e, de); err != nil || !maps.Equal(h.De, quiero) {
			t.Errorf("la %d: %+v (%v), y tocaba %v", e, h, err, quiero)
		}
	}
	// Una red que no ha tenido ninguna nota no tiene historia: vale la lista con la que nació.
	if h, err := libro.HistoriaDeEnsenar(30, func(uint32) (*libro.Resumen, error) { return sinNota(pagaron(nuevas, 1, nil)), nil }); h != nil || err != nil {
		t.Errorf("sin ninguna nota sale %+v (%v)", h, err)
	}
}

// red de mentira, semana a semana: los nueve puestos abren por turno, y se dice lo que hace cada cuenta por la IA de la red y lo que dice haber hecho por la aspirante, que cobra todas las semanas y no da más que lo que tenga de historia.
func semanasSeguidas(cuantas int, hace func(e int) (aLaRed, aElla fichas)) (l []*libro.Resumen, historias []*libro.Ensenaban) {
	for e := range cuantas {
		h, _ := libro.HistoriaDeEnsenar(uint32(e), func(w uint32) (*libro.Resumen, error) { return l[w], nil })
		aLaRed, aElla := hace(e)
		l, historias = append(l, abre(turno(e), pagaron(aLaRed, 1, h.Respaldo(aElla)))), append(historias, h)
	}
	return l, historias
}

// Trampa: juntar en una semana el trabajo de nueve. Da el mismo peso que repartirlo, y no más, para examinar y en el respaldo.
func TestJuntarElTrabajoEnUnaSemanaNoDaMas(t *testing.T) {
	junta, reparte, resto := d(1), d(2), d(3)
	_, h := semanasSeguidas(60, func(e int) (fichas, fichas) {
		l := fichas{reparte: 50, resto: 900}
		if e%9 == 3 {
			l[junta] = 9 * 50
		}
		return l, nil
	})
	for e := 15; e < 60; e++ { // ya con nueve semanas
		if h[e].De[junta] != 50 || h[e].De[reparte] != 50 {
			t.Fatalf("la %d: %v", e, h[e].De)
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

// Quien falta dos meses no se queda sin historia de golpe, y al volver la recupera poco a poco: un noveno por semana si los puestos abren por turno, contado siete después.
func TestQuienFaltaDosMesesYVuelve(t *testing.T) {
	va, sigue := d(1), d(2)
	_, h := semanasSeguidas(60, func(e int) (fichas, fichas) {
		l := fichas{sigue: 90, d(3): 900}
		if e < 20 || e >= 29 { // falta nueve semanas
			l[va] = 90
		}
		return l, nil
	})
	for e, quiero := range map[int]int64{26: 90, 27: 80, 29: 60, 30: 50, 33: 20, 34: 10, 35: 0, 36: 10, 40: 50, 43: 80, 44: 90, 59: 90} {
		if n := h[e].De[va]; n != quiero || h[e].De[sigue] != 90 {
			t.Errorf("la %d: %d, y tocaban %d", e, n, quiero)
		}
	}
}

// Poca compara con toda la gente que enseñaba, también la que se pasó a la aspirante: si solo contara a los que siguen con la IA de la red, a los tres meses los pocos que quedan ya no parecerían pocos.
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
		epoca, semana uint32
		semanas       int
		vale          bool
	}{{20, 13, 9, true}, {20, 13, 1, true}, {20, 13, 10, false}, {20, 13, 0, false}, {20, 14, 9, false}, {20, 7, 8, true}, {20, 7, 9, false}, {20, 0, 1, true}, {20, 0, 2, false},
		{100, 41, 1, true}, {100, 40, 1, false}, {100, 42, 2, true}, {100, 42, 3, false}} { // de hace más de un año, ninguna
		r, en := elEjemplo()
		en.Epoca, en.Ensenanza.Antes.Semana, en.Ensenanza.Antes.Semanas = x.epoca, x.semana, x.semanas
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

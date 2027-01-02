package asiento

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

// De punta a punta, con los nueve puestos: por enseñar se cobró en las semanas 0 y 1, las dos con nota, y en la 8 cobra una aspirante. De cada puesto cuenta la última que abrió, las cuentas dicen de cuántas sale, y desde fuera sale lo mismo. Si
// en la primera se enseñó más de vez y media que en la segunda, que es la normal, se queda en eso.
func TestElRespaldoSaleDeLaUltimaSemanaDeCadaPuesto(t *testing.T) {
	for _, z := range []struct {
		que      string
		abre     int // quién abre la segunda; la primera, el 0
		segunda  int // lo de la semana 1: a hace el triple, y b, esto. En la 0, a 300 y b 100
		semanas  int
		a, b, de int64
	}{
		{"la media de las dos", 1, 70, 2, 255, 50, 305},                                 // de a, la media de 300 y 210; de b, lo que hizo, que es menos que la suya, 85
		{"la primera, hinchada, cuenta vez y media la segunda", 1, 41, 2, 153, 50, 203}, // en la 0 se hizo 400, más de vez y media los 164 de la 1: vale 184 y 61. Las medias son ⌊307/2⌋ y 51
		{"las dos del mismo puesto: solo la segunda", 0, 41, 1, 123, 41, 164},
	} {
		t.Run(z.que, func(t *testing.T) {
			una, p := falsa.IA("una"), &publicos{m: map[string][]byte{}}
			var x *aula
			x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, una))
			x.conNotas(p)
			var us []string
			for e, fichas := range []int{100, z.segunda} {
				c, u := x.carrera(fmt.Sprint("la de la semana ", e), x.r.Puestos[e*z.abre], uint32(e), fichas)
				us = append(us, u)
				x.todas(us...)
				x.epoca(uint32(e), x.nodos(3))
				x.notaSinMejora(p, uint32(e), c)
			}
			for e := range uint32(2) {
				x.madurar(e)
				x.hastaPagada(e, 60)
			}
			red, u0 := x.carrera("de la red", x.r.Puestos[1], 8, 60)
			mejor, u1 := x.ponen(una, "la mejor", 8, map[string]int{"a": 1000, "b": 50, "d": 250})
			x.todas(u0, u1)
			x.reloj.en(max(x.r.Reglas.FinEpoca(8)+1, x.reloj.ahora().Unix()), 0)
			x.pasos(2, time.Second)
			x.aprobarNota(p, 8, red, 4000, 0, 0)
			x.aprobarNota(p, 8, mejor, 6500, 7200, z.de)
			x.alCorte(8)
			x.alDia(8)
			x.madurar(8)
			x.hastaPagada(8, 60)
			quiero := []libro.Ensena{{Cuenta: x.dir("a"), Unidades: z.a}, {Cuenta: x.dir("b"), Unidades: z.b}}
			slices.SortFunc(quiero, func(a, b libro.Ensena) int { return a.Cuenta.Cmp(b.Cuenta) })
			if y := x.iguales(8).Aspirante; y == nil || y.Carrera != mejor.ID || y.Semana != 1 || y.Semanas != z.semanas || y.R != z.de || !slices.Equal(y.Cuentas, quiero) {
				t.Fatalf("%+v", y)
			}
			x.igualDesdeFuera(p, 8)
		})
	}
}

// Trampa: nadie mira si a quien abre la carrera le tocaba abrirla, y los demás puestos la siguen, la examinan y la pagan. El 9 abre todas las semanas desde la segunda, antes que nadie, con cuentas suyas y el doble de trabajo inventado. De él
// cuenta una sola, hasta vez y media la normal, y en el sitio de los siete que no han abierto ninguna está la lista con la que nació la red: no llega a la quinta parte del peso, y a los nueve les sale lo mismo. Contando las últimas, fueran de
// quien fueran, tenía cuatro quintos. Para saber quién examina (Conocen), los suyos son una fila de nueve.
func TestQuienAbreTodasLasSemanasNoSeQuedaConElPeso(t *testing.T) {
	p := &publicos{m: map[string][]byte{}}
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, falsa.IA("una")))
	x.conNotas(p)
	x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000, "d": 1000})
	var us []string
	const cuantas = 3
	for e := range uint32(cuantas) {
		abre, hacen := 2, map[string]int{"a": 1000, "b": 1000, "c": 1000}
		if e > 0 {
			abre, hacen = 8, map[string]int{"suya 1": 1000, "suya 2": 2000, "suya 3": 3000}
		}
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("la de la semana ", e), x.r.Puestos[abre], "")
		var l []falsa.Aporte
		quienes := slices.Sorted(maps.Keys(hacen))
		for i, q := range quienes {
			l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: hacen[q], Por: x.alumno(quienes[(i+1)%3])})
		}
		c.Paso(x.ms(e, 0.01), false, l) // en cuanto empieza la semana
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		us = append(us, s.URL)
		x.todas(us...)
		x.epoca(e, x.nodos(3))
		hora := x.r.Reglas.FinEpoca(e) + x.r.Red.Perfil.Dia
		x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
		for i, a := range x.as[:8] { // los otros ocho, los suyos
			a.pasoEnsenar(t.Context())
			if k, err := a.ParaExaminar(t.Context(), e, hora); err != nil || k == nil || k.Carrera != c.ID {
				t.Fatalf("semana %d: el puesto %d no examina la que hay: %+v %v", e, i+1, k, err)
			}
		}
		x.notaSinMejora(p, e, c)
	}
	for e := range uint32(cuantas) {
		x.madurar(e)
		x.hastaPagada(e, 60)
	}
	// La normal es la menor de las dos, 3.000. De la suya cuentan 4.500 de 6.000, y la media de cada cuenta es la mitad. La lista está en siete sitios, a 43 semanas de acabarse: 3.000·7·43/(52·2), y a cada uno de los cuatro, ⌈2.170,7⌉.
	quiero := map[string]int64{"a": 500 + 2171, "b": 500 + 2171, "c": 500 + 2171, "d": 2171, "suya 1": 375, "suya 2": 750, "suya 3": 1125}
	suyo, todo := int64(0), int64(0)
	for q, n := range quiero {
		if todo += n; q[:1] == "s" {
			suyo += n
		}
	}
	if 5*suyo > todo {
		t.Errorf("tiene %d de %d", suyo, todo)
	}
	for i, a := range x.as {
		h, err := a.HistoriaDeEnsenar(t.Context(), cuantas+6)
		sale := a.r.Conocida(h)
		if err != nil || len(sale) != len(quiero) {
			t.Fatalf("al puesto %d le salen %v (%v)", i+1, sale, err)
		}
		for q, n := range quiero {
			if sale[x.dir(q)] != n {
				t.Errorf("para el puesto %d, %s pesa %d, y son %d", i+1, q, sale[x.dir(q)], n)
			}
		}
		filas, err := a.Conocen(t.Context(), cuantas+6)
		if err != nil || len(filas) != 9 {
			t.Fatalf("al puesto %d le salen las filas %v (%v)", i+1, filas, err)
		}
		for _, f := range filas {
			son := map[string]int64{"a": 1000, "b": 1000, "c": 1000, "d": 1000} // la lista, en el sitio de los que no han abierto ninguna
			switch f.Puesto {
			case 3:
				delete(son, "d")
			case 9:
				son = map[string]int64{"suya 1": 1000, "suya 2": 2000, "suya 3": 3000}
			}
			bien := f.Lista == (f.Puesto != 3 && f.Puesto != 9) && len(f.Hizo) == len(son)
			for q, n := range son {
				bien = bien && f.Hizo[x.dir(q)] == n
			}
			if !bien {
				t.Errorf("para el puesto %d, en la fila del %d están %v, y son %v", i+1, f.Puesto, f.Hizo, son)
			}
		}
	}
}

// sinPagar es una cadena en la que pasaron doscientas semanas sin que se pagara ninguna. Cuenta lo que se le pregunta.
type sinPagar struct {
	cadena.Cadena
	proximas, raices int
}

func (c *sinPagar) ProximaEpoca(context.Context) (uint32, error) { c.proximas++; return 200, nil }
func (c *sinPagar) Raiz(context.Context, uint32) ([32]byte, error) {
	c.raices++
	return [32]byte{}, nil
}

// Para saber quién enseñaba se va hacia atrás hasta encontrar la última semana de cada puesto: si alguno no abre nunca, un año entero. De cada una se pregunta una sola vez.
func TestLasSemanasDeHaceMuchoSeLeenUnaVez(t *testing.T) {
	x := nuevaAula(t, nil)
	c := &sinPagar{Cadena: x.as[0].c.Cadena}
	x.as[0].c.Cadena = c
	for _, e := range []uint32{206, 205, 120, 206} {
		if h, err := x.as[0].HistoriaDeEnsenar(t.Context(), e); h != nil || err != nil {
			t.Fatalf("la %d: %+v %v", e, h, err)
		}
	}
	if c.raices != 53+1+53 || c.proximas != 1 { // de la 199 a la 147, la 146, y de la 113 a la 61
		t.Errorf("ha preguntado %d veces por una semana y %d por cuál es la próxima", c.raices, c.proximas)
	}
	if h, err := x.as[0].HistoriaDeEnsenar(t.Context(), 207); !errors.Is(err, errSinCerrar) {
		t.Errorf("dice quién enseñaba sin haberse cerrado la última semana de la que sale: %+v %v", h, err)
	}
}

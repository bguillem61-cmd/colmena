package ensenar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const unDia = 86400

// sinAzar: nadie da el azar público.
type sinAzar struct{}

func (sinAzar) Pedir(context.Context, uint64) (azar.Valor, error) {
	return azar.Valor{}, errors.New("no hay red")
}

// contado cuenta las veces que se pide.
type contado struct{ veces int }

func (c *contado) Pedir(ctx context.Context, r uint64) (azar.Valor, error) {
	c.veces++
	return azarDeRonda{}.Pedir(ctx, r)
}

// losPuestos son sus cuentas de prueba: la del puesto 3 se llama «puesto 3».
var losPuestos = sync.OnceValue(func() (l []string) {
	for i := range tipos.NumPuestos {
		l = append(l, cuentaDe(fmt.Sprintf("puesto %d", i)))
	}
	return l
})

func puestoDe(cuenta string, _ int64) (int, bool) {
	i := slices.Index(losPuestos(), cuenta)
	return max(i, 0), i >= 0
}

// dePuesto es lo que mira si se paga en estas pruebas: que la abriera un puesto.
func dePuesto(m Mesa) string {
	if _, ok := puestoDe(m.Abre, 0); !ok {
		return "no la abrió ningún puesto"
	}
	return ""
}

// aDia da una red en la que ahora van esos segundos de la semana 30, con su orden, y qué puesto va en cada sitio.
func aDia(t testing.TB, van int64) (o *Orden, quien [tipos.NumPuestos]int, empezo int64) {
	o = &Orden{Semana: Semana{Dura: 7 * unDia}, Azar: azarDeRonda{}, Puesto: puestoDe}
	empezo = time.Now().Unix() - van
	o.Semana.Genesis = empezo - 30*o.Semana.Dura
	sitio, err := o.De(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range sitio {
		quien[n] = i
	}
	return o, quien, empezo
}

// El orden por el que se abre y se sigue tiene que ser el mismo con el que se paga (libro): si no, la gente enseñaría en una y se pagaría otra. Y para un azar conocido, el que sale de la regla escrita.
func TestElOrdenEsElMismoConElQueSePaga(t *testing.T) {
	for _, x := range []struct {
		azar  [32]byte
		orden []int
	}{{[32]byte{}, []int{5, 9, 4, 1, 2, 8, 3, 7, 6}}, {[32]byte([]byte(strings.Repeat("\xab", 32))), []int{5, 4, 6, 7, 3, 1, 9, 2, 8}}} {
		for i, n := range libro.OrdenDeLaSemana(x.azar) {
			if x.orden[n] != i+1 {
				t.Errorf("el puesto %d va en el sitio %d, y tenía que ir el %d", i+1, n, x.orden[n])
			}
		}
	}
	for _, dia := range []int64{unDia, 3600, 1800, 12, 3} {
		red := perfil.Red{Contratos: perfil.Contratos{Genesis: 1_800_000_000}, Perfil: perfil.Perfil{Dia: dia}}
		r, s := &libro.Reglas{Red: red}, Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}
		for e := range int64(40) {
			if a, b := s.ronda(e), r.RondaDelOrden(uint32(e)); a != b {
				t.Fatalf("con DIA de %d s, el de la semana %d sale de la ronda %d, y se paga con la %d", dia, e, a, b)
			}
		}
	}
	c := &contado{}
	o := &Orden{Semana: Semana{Genesis: 1_800_000_000, Dura: 7 * unDia}, Azar: c}
	vistos := map[[9]int]bool{}
	for range 3 {
		for e := range int64(20) {
			s, err := o.De(t.Context(), e)
			if v, _ := (azarDeRonda{}).Pedir(t.Context(), o.Semana.ronda(e)); err != nil || s != libro.OrdenDeLaSemana(v.Azar) {
				t.Fatal(s, err)
			}
			vistos[s] = true
		}
	}
	if c.veces != 20 || len(vistos) < 19 {
		t.Errorf("se pide %d veces el azar de 20 semanas, y salen %d órdenes distintos", c.veces, len(vistos))
	}
	if _, err := (&Orden{Semana: o.Semana, Azar: sinAzar{}}).De(t.Context(), 3); err == nil {
		t.Error("sin azar no hay orden")
	}
}

// Cuando hay varias de la IA de la red, servidores, mesas y equipos van a la del puesto que va antes esa semana. No cambia nada de lo que diga una mesa: cuántos pasos lleva, cuánta gente, a qué hora se abrió ni a quién conoce la red.
// Todo eso se lo puede inventar el puesto malo, que es quien la lleva.
func TestConVariasSeVaALaDelPuestoQueVaAntes(t *testing.T) {
	type una struct {
		sitio int
		abre  float64 // en DIA desde que empezó la semana
		pasos int
		f     func(*mesaDePega)
	}
	hasta := func(dias float64) func(*mesaDePega) {
		return func(m *mesaDePega) { m.hasta = m.desde + int64(dias*unDia*1000) }
	}
	for _, c := range []struct {
		que string
		van float64 // los DIA que han pasado de la semana
		hay []una   // gana la primera
	}{
		{"el malo la abrió antes que nadie, y dice que lleva cien veces más pasos y más gente", 2, []una{{0, .1, 3, nil}, {5, -.1, 300, func(m *mesaDePega) { m.equipos = 90 }}}},
		{"la que va antes acaba de abrirse y no ha dado ningún paso", 2, []una{{2, 1.99, 0, nil}, {3, 0, 190, nil}}},
		{"hay tres", 3, []una{{1, 2, 90, nil}, {4, 0, 280, nil}, {8, 0, 290, nil}}},
		{"la que va antes se abrió cuando quedaba menos de un DIA: no llegaría a durarlo", 6.5, []una{{7, 1, 500, nil}, {0, 6.2, 9, nil}}},
		{"las dos se abrieron en el último DIA", 6.5, []una{{1, 6.3, 5, nil}, {4, 6.1, 9, nil}}},
		{"las dos son del mismo puesto: la que se abrió antes", 3, []una{{3, 1, 5, nil}, {3, 2, 90, nil}}},
		{"en el último rato de una semana, la que va antes la próxima no se lleva a la gente de la de esta", 6.9, []una{{8, 0, 600, hasta(6.95)}, {0, 6.89, 3, nil}}},
		{"ni la que dice que se abrirá la semana que viene", 2, []una{{8, 0, 180, nil}, {0, 9, 3, nil}}},
		{"ni la que dice que se abrió la semana pasada", 2, []una{{8, 0, 180, nil}, {0, -3, 900, nil}}},
		{"ni una de la semana que acaba, pasada la hora de acabar", -0.01, []una{{6, -0.02, 2, nil}, {1, -2, 400, nil}}},
	} {
		o, quien, empezo := aDia(t, int64(c.van*unDia))
		if c.van < 0 { // ya se abre la de la semana 30, y es otra la que acaba: el orden es el de cada una
			s, err := o.De(t.Context(), 29)
			if err != nil {
				t.Fatal(err)
			}
			for i, n := range s {
				if n == 0 {
					quien[1] = i
				}
			}
		}
		var urls []string
		for i, x := range c.hay {
			m := mesaDePega{nombre: strconv.Itoa(i), manifiesto: conocido, formato: "q4", abierta: true, paso: x.pasos, equipos: 2, desde: 1000*empezo + int64(x.abre*unDia*1000)}.abiertaPor(fmt.Sprintf("puesto %d", quien[x.sitio]))
			if x.f != nil {
				x.f(&m)
			}
			urls = append(urls, m.abrir(t))
		}
		todos := map[common.Address]int64{common.HexToAddress(cuentaDe(fmt.Sprintf("puesto %d", quien[c.hay[len(c.hay)-1].sitio]))): 1000} // la única persona conocida es el malo
		b := &Buscador{Todas: true, Paga: dePuesto, Vive: func(m Mesa) bool { return o.Semana.Vive(m.Desde/1000, time.Now().Unix()) }, EsPuesto: func(c string) bool { _, ok := puestoDe(c, 0); return ok }, Orden: o,
			Conocidos: func() map[common.Address]int64 { return todos }}
		al := slices.Clone(urls)
		slices.Reverse(al)
		for _, conoce := range [][]string{urls, al} { // y da igual en qué orden se conozcan
			b.Fijas = conoce
			if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != "0" {
				t.Errorf("%s: %+v %v", c.que, l, err)
			}
			for i, u := range urls { // quien ya está en una se pasa, o se queda
				m, err := b.mirar(t.Context(), u)
				if err != nil {
					t.Fatal(err)
				}
				if otra := b.Mejor(t.Context(), m); (len(otra) > 0) != (i > 0) {
					t.Errorf("%s: quien está en la %d se cambia: %v", c.que, i, len(otra) > 0)
				}
			}
		}
	}
}

// Sin el azar no se sabe quién va antes, y se elige como siempre: por la gente conocida, los pasos y la hora. En las de una aspirante, que las abre cualquiera, también, aunque se sepa. Y quien solo ve una no pregunta nada.
func TestSinElOrdenSeEligeComoSiempre(t *testing.T) {
	o, quien, empezo := aDia(t, 2*unDia)
	de := func(nombre string, sitio int, abre int64, pasos int) string {
		return mesaDePega{nombre: nombre, manifiesto: conocido, formato: "q4", abierta: true, paso: pasos, equipos: 2, desde: 1000 * (empezo + abre)}.abiertaPor(fmt.Sprintf("puesto %d", quien[sitio])).abrir(t)
	}
	primera, detras := de("la del que va antes", 0, 3600, 150), de("la del que va detrás", 6, 60, 180)
	cuenta := &contado{}
	for _, c := range []struct {
		que    string
		orden  *Orden
		hay    []string
		va     string
		veces  int
		conoce string
	}{
		{"con el orden", &Orden{Azar: cuenta}, []string{detras, primera}, "la del que va antes", 1, ""},
		{"sin azar", &Orden{Azar: sinAzar{}}, []string{detras, primera}, "la del que va detrás", 0, ""},
		{"sin azar, y a quien va antes lo conoce la red", &Orden{Azar: sinAzar{}}, []string{detras, primera}, "la del que va antes", 0, fmt.Sprintf("puesto %d", quien[0])},
		{"no se sabe nada del orden", nil, []string{detras, primera}, "la del que va detrás", 0, ""},
		{"se enseña a una aspirante", &Orden{Azar: cuenta, Aspira: func() bool { return true }}, []string{detras, primera}, "la del que va detrás", 0, ""},
		{"solo hay una", &Orden{Azar: cuenta}, []string{detras}, "la del que va detrás", 0, ""},
	} {
		if c.orden != nil {
			c.orden.Semana, c.orden.Puesto = o.Semana, puestoDe
		}
		cuenta.veces = 0
		b := &Buscador{Todas: true, Paga: dePuesto, Orden: c.orden, Fijas: c.hay, Conocidos: func() map[common.Address]int64 {
			if c.conoce == "" {
				return nil
			}
			return map[common.Address]int64{common.HexToAddress(cuentaDe(c.conoce)): 9}
		}}
		for range 3 {
			if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != c.va {
				t.Errorf("%s: va a «%s» (%v)", c.que, l[0].Nombre, err)
			}
		}
		if cuenta.veces != c.veces {
			t.Errorf("%s: pide el azar %d veces", c.que, cuenta.veces)
		}
	}
}

// En red.json puede haber mesas. Si en ellas ya hay una carrera, la del puesto que va antes puede conocerse solo por las puertas: se pregunta también. Con una aspirante, como siempre: basta la primera que contesta.
func TestSePreguntaALasPuertasAunqueRedJsonTraigaMesas(t *testing.T) {
	o, quien, empezo := aDia(t, 2*unDia)
	m := func(sitio int) string {
		return mesaDePega{nombre: strconv.Itoa(sitio), manifiesto: conocido, formato: "q4", abierta: true, paso: 9, desde: 1000 * empezo}.abiertaPor(fmt.Sprintf("puesto %d", quien[sitio])).abrir(t)
	}
	puerta := puertaCon(t, m(1))
	b := &Buscador{Local: true, Todas: true, Paga: dePuesto, Orden: o, DeRed: []string{m(7)}, Puertas: func() []string { return []string{puerta} }}
	if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != "1" {
		t.Errorf("%+v %v", l, err)
	}
	o.Aspira = func() bool { return true }
	if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != "7" {
		t.Errorf("con una aspirante: %+v %v", l, err)
	}
}

// Quien está enseñando deja la del que va detrás por la del que va antes en cuanto la ve, y al revés no. Si en la del que va antes no le dan trabajo, se va a la otra, como siempre.
func TestQuienEnsenaSePasaALaDelPuestoQueVaAntes(t *testing.T) {
	o, quien, empezo := aDia(t, 2*unDia)
	de := func(sitio, pasos int) string {
		return mesaDePega{nombre: strconv.Itoa(sitio), manifiesto: conocido, formato: "q4", abierta: true, paso: pasos, equipos: 2, desde: 1000 * empezo}.abiertaPor(fmt.Sprintf("puesto %d", quien[sitio])).abrir(t)
	}
	antes, detras := de(2, 1), de(5, 400)
	b := &Buscador{Todas: true, Paga: dePuesto, Orden: o, Fijas: []string{antes, detras}}
	for _, c := range []struct {
		en   string
		deja bool
	}{{detras, true}, {antes, false}} {
		m, err := b.mirar(t.Context(), c.en)
		if err != nil {
			t.Fatal(err)
		}
		x, sinVer := &Ensenador{cfg: Config{Buscador: b, Firmante: deMentira{}}}, 0
		if deja := x.hayOtraMejor(t.Context(), []Mesa{m}, &sinVer); deja != c.deja {
			t.Errorf("la %s: la deja %v", m.Nombre, deja)
		}
		if !c.deja {
			b.NoDeja(m.Carrera)
			if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != "5" {
				t.Errorf("no le dan trabajo, y vuelve a %+v (%v)", l, err)
			}
		}
	}
}

// puertaCon es una puerta que conoce esas mesas.
func puertaCon(t testing.TB, mesas ...string) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"mesas": mesas})
	}))
	t.Cleanup(s.Close)
	return s.URL
}

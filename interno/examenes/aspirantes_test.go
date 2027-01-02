package examenes

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
)

// deElla es el encargo de una aspirante, de la misma semana.
func deElla(e Encargo, quien string) Encargo {
	x := func(c string) string { return strings.Repeat(c, 64) }
	e.Carrera, e.Antes, e.Aspirante, e.Suyas, e.Fuera, e.Usa, e.DeLaRed = x("8"), "", x(quien), 3, 5, x("1"), x("7")
	return e
}

// contestadoPorElla son las líneas de su examen: a lo de fuera solo contestan ella y la IA de la red.
func contestadoPorElla(e Encargo, dice string) string {
	j, _ := json.Marshal(dice)
	r := fmt.Sprintf(`{"fichas":9,"final":"fin","texto":%s}`, j)
	var b strings.Builder
	for i := range e.Total() {
		mas := ""
		if i >= e.Fuera && e.DeLaRed != "" {
			mas += `"carrera":` + r + ","
		}
		if i >= e.Fuera && e.ConFabrica() {
			mas += `"fabrica":` + r + ","
		}
		mas += fmt.Sprintf(`"id":"%032d",`, i)
		if i >= e.Fuera && e.PartidaEs == "" {
			mas += `"partida":` + r + ","
		}
		fmt.Fprintf(&b, "{%s\"red\":%s,\"suya\":%s}\n", mas, r, r)
	}
	return b.String()
}

// Los exámenes de cada aspirante van aparte: ninguna tapa ni borra los de la IA de la red, ni los de otra. Se llaman seis a la vez, y en el sorteo salen otros.
func TestLosDeCadaAspiranteVanAparte(t *testing.T) {
	x := nuevaAula(t, 12)
	az := sha256.Sum256([]byte("azar"))
	u := map[common.Address]int64{}
	for i := range 12 {
		u[common.HexToAddress(cuenta(fmt.Sprint("equipo", i)))] = int64(100 + i)
	}
	ok(t, x.entrega(t, x.orden[0], "lo de la red"))
	una, otra := deElla(x.e, "5"), deElla(x.e, "6")
	for _, e := range []Encargo{una, otra} {
		ok(t, x.Para(e.Aspirante).Poner(e, az, nil, u))
	}
	s, _ := x.Para(una.Aspirante).De(3)
	por := map[string]string{}
	for i := range 12 {
		por[cuenta(fmt.Sprint("equipo", i))] = fmt.Sprint("equipo", i)
	}
	da := func(e Encargo, lugar int, en string) error {
		b := append(Cabeza{e, s.Orden[lugar]}.Linea(), "\n"+contestadoPorElla(e, "lo de ella")...)
		return Entregar(t.Context(), http.DefaultClient, x.url, 3, firmado(t, e, por[s.Orden[lugar]], b), Comprimir(b), en)
	}
	ok(t, da(una, 5, una.Aspirante)) // la sexta del sorteo ya puede
	deOtra, _ := x.Para(otra.Aspirante).De(3)
	if slices.Equal(deOtra.Orden, s.Orden) {
		t.Error("a las dos las examinan los mismos, por el mismo orden")
	}
	for i, dice := range map[int]string{8: "<nil>", 9: "turno"} { // y las tres siguientes, por si en otro puesto van antes
		if _, err := x.Para(otra.Aspirante).LeToca(3, deOtra.Orden[i], x.ahora); codigo(err) != dice {
			t.Errorf("a la que sale en el lugar %d le dice %v", i+1, err)
		}
	}
	if c := codigo(da(una, 9, una.Aspirante)); c != "turno" {
		t.Error("a la décima todavía no le toca, y dice: ", c)
	}
	if c := codigo(da(una, 1, otra.Aspirante)); c != "firma" && c != "examen" {
		t.Error("coge para una el examen de otra: ", c)
	}
	if c := codigo(da(una, 1, "")); c != "firma" && c != "examen" && c != "repetido" && c != "turno" {
		t.Error("coge como de la red el de una aspirante: ", c)
	}
	if c := codigo(da(una, 1, strings.Repeat("9", 64))); c != "semana" {
		t.Error("de una que aquí no se examina dice: ", c)
	}
	l, err := Ver(t.Context(), http.DefaultClient, x.url)
	ok(t, err)
	if len(l.Examenes) != 3 || l.Examenes[0].Encargo != x.e || l.Examenes[1].Encargo != una || l.Examenes[2].Encargo != otra {
		t.Fatalf("no los enseña todos: %+v", l)
	}
	cuantos := func(g *Guarda) (n []int) {
		for _, y := range g.Guardas() {
			z, _ := y.De(3)
			n = append(n, len(z.Tengo))
		}
		return n
	}
	if n := fmt.Sprint(cuantos(x.Guarda)); n != "[1 1 0]" {
		t.Error("tiene ", n)
	}
	// Al volver a abrir el programa siguen ahí, y uno que se corrige se encuentra desde la de la red.
	y := NuevaGuarda(x.dir, x.red, slog.New(slog.DiscardHandler))
	if n := fmt.Sprint(cuantos(y)); n != "[1 1 0]" {
		t.Error("al volver a abrir tiene ", n)
	}
	if _, hay := y.La(strings.Repeat("9", 64)); hay || len(y.Guardas()) != 3 {
		t.Error("abre sitio para una que solo han nombrado otros")
	}
	y.Olvidar(3 + semanasGuardadas)
	if n := fmt.Sprint(cuantos(y)); n != "[1 0 0]" {
		t.Error("no olvida los viejos de las aspirantes, o borra los de la red: ", n)
	}
}

func TestLasRespuestasDeUnaAspiranteTraenSuForma(t *testing.T) {
	e := deElla(encargo(), "5")
	bien := contestadoPorElla(e, "algo")
	mira := func(e Encargo, dice string) error {
		b := append(Cabeza{e, cuenta("ana")}.Linea(), "\n"+dice...)
		return Revisar(e, firmado(t, e, "ana", b), b)
	}
	ok(t, mira(e, bien))
	igual := e
	igual.PartidaEs = "red" // partió de lo mismo que usa la red: no contesta dos veces
	ok(t, mira(igual, contestadoPorElla(igual, "algo")))
	sola := igual
	sola.DeLaRed = "" // y la red no ha aprendido nada
	ok(t, mira(sola, contestadoPorElla(sola, "algo")))
	aprendida := e // partió de algo ya aprendido: contesta también su modelo tal como es
	aprendida.Antes = strings.Repeat("4", 64)
	ok(t, mira(aprendida, contestadoPorElla(aprendida, "algo")))
	comoLaRed := aprendida // que ya lo contesta la IA de la red
	comoLaRed.Usa, comoLaRed.FabricaEs, comoLaRed.Respaldo = "", "red", 1<<40
	ok(t, mira(comoLaRed, contestadoPorElla(comoLaRed, "algo")))
	for que, x := range map[string]struct {
		e    Encargo
		dice string
	}{
		"falta lo de la carrera de la red": {e, strings.ReplaceAll(bien, `"carrera"`, `"antes"`)},
		"como las de la red":               {e, contestado(e, "algo")},
		"una partida que no toca":          {igual, bien},
		"sin su modelo tal como es":        {aprendida, bien},
		"con uno que no toca":              {e, contestadoPorElla(aprendida, "algo")},
		"una de menos":                     {e, bien[strings.Index(bien, "\n")+1:]},
		"todas de fuera":                   {e, strings.Repeat(bien[:strings.Index(bien, "\n")+1], e.Total())},
	} {
		if mira(x.e, x.dice) == nil {
			t.Error("admite un examen con ", que)
		}
	}
	con := e
	con.Tareas, con.SusTareas = `{"a":[1,2],"b":[7]}`, `{"c":[3]}`
	ok(t, mira(con, contestadoPorElla(con, "algo")))
	for que, f := range map[string]func(*Encargo){
		"de nadie y con lo que usa la red": func(e *Encargo) { e.Aspirante = "" }, "un nombre que no lo es": func(e *Encargo) { e.Aspirante = "ella" }, "más suyas que de todos": func(e *Encargo) { e.Suyas = e.Preguntas + 1 },
		"parte de la carrera, y no la hay": func(e *Encargo) { e.DeLaRed, e.PartidaEs = "", "carrera" }, "parte de nadie": func(e *Encargo) { e.PartidaEs = "otra" },
		"con un modelo que ya contesta la red, y usa algo aprendido": func(e *Encargo) { e.Antes, e.FabricaEs = e.Usa, "red" }, "que partió de su modelo tal como es, y lo dice dos veces": func(e *Encargo) { e.Usa, e.FabricaEs = "", "red" },
		"con un respaldo imposible": func(e *Encargo) { e.Respaldo = -1 }, "de la red y con respaldo": func(e *Encargo) { *e = encargo(); e.Respaldo = 1 },
		"con una lista mal escrita": func(e *Encargo) { e.Tareas = `{"b":[1], "a":[2]}` }, "con una lista vacía": func(e *Encargo) { e.Tareas = "{}" }, "con las suyas mal": func(e *Encargo) { e.SusTareas = "nada" },
	} {
		mal := e
		f(&mal)
		if mal.vale() == nil {
			t.Error("vale un encargo ", que)
		}
	}
}

func TestLoQueSaleDeVarios(t *testing.T) {
	c := func(mejora, supera int64, empeora bool) Corregido {
		return Corregido{Mejora: mejora, Supera: supera, Empeora: empeora}
	}
	for _, x := range []struct {
		l    []Corregido
		sale Resultado
		hay  bool
	}{
		{[]Corregido{c(5, 9, false)}, Resultado{}, false},
		{[]Corregido{c(5, 9, false), c(7, 8, false)}, Resultado{5, 8, false}, true},
		{[]Corregido{c(5, 9, false), c(7, 8, false), c(100_000, 100_000, false)}, Resultado{7, 9, false}, true},
		{[]Corregido{c(0, 0, true), c(7, 8, false), c(9, 9, false)}, Resultado{7, 8, false}, true}, // uno solo no la hunde
		{[]Corregido{c(0, 0, true), c(0, 0, true), c(9, 9, false)}, Resultado{0, 0, true}, true},
		{[]Corregido{c(0, 0, false), c(0, 0, true), c(9, 9, false)}, Resultado{0, 0, false}, true}, // es cero porque no mejora
		{[]Corregido{c(0, 0, true), c(9, 9, false)}, Resultado{0, 0, true}, true},
	} {
		if s, hay := Sale(x.l); s != x.sale || hay != x.hay {
			t.Errorf("de %v sale %+v %v", x.l, s, hay)
		}
	}
}

func TestCuantasSuyas(t *testing.T) {
	red := map[string][]int{"a": {1}, "b": {1, 2}, "c": {5}, "d": {1}, "e": {1}, "f": {1}, "g": {1}}
	for _, x := range []struct {
		ella map[string][]int
		n    int
	}{{red, 0}, {map[string][]int{"a": {1}}, 0}, {map[string][]int{"a": {1, 2}}, 17}, {map[string][]int{"a": {2}, "z": {1, 2, 3}}, 34},
		{map[string][]int{"h": {1}, "i": {1}, "j": {1}, "k": {1}, "l": {1}, "m": {1}, "n": {1}, "o": {1}}, 120}} {
		if n := Suyas(120, x.ella, red); n != x.n {
			t.Errorf("con %v son %d, y tenían que ser %d", x.ella, n, x.n)
		}
	}
}

// Ataque: proponer una IA que casi nadie puede abrir. Los demás llamados no contestan, y si el sorteo bajara hasta dar con la gente de quien la propuso, la examinarían ellos solos. Es una simulación: 40 personas honradas y una que ataca, con su parte
// repartida en 20 cuentas, que enseñan todas las semanas. De los demás contestan, y el mismo día, los que la pueden abrir. Los números van en el protocolo y en docs/limites.md.
func TestUnaQueNadiePuedeAbrirNoLaExaminaSoloQuienLaPropuso(t *testing.T) {
	const veces, total = 1500, int64(1_000_000)
	ella := deElla(encargo(), "5")
	for _, x := range []struct {
		que     string
		conocen bool    // se conoce ya a gente
		tanto   int64   // de cada cien, lo que hace él en las semanas de todos, y en la que se examina
		puesto  bool    // tiene uno de los nueve, y los de su última semana son suyos
		abre    bool    // y esa semana ha abierto él la carrera de la red: el relleno es suyo
		pueden  float64 // qué parte de los demás la puede abrir
		e       Encargo
		tope    float64 // de cada cien semanas, en cuántas son suyos dos de los tres, como mucho
	}{
		{"si no se conoce a nadie, con el 5 %", false, 5, false, false, 0, ella, 4},
		{"con el 10 %", false, 10, false, false, 0, ella, 16},
		{"si se conoce a la gente, con el 5 %", true, 5, false, false, 0, ella, 8},
		{"con el 10 %", true, 10, false, false, 0, ella, 31},
		{"con un puesto", true, 0, true, false, 0, ella, 0},
		{"con un puesto, y abre él", true, 0, true, true, 0, ella, 0},
		{"con un puesto y el 5 %", true, 5, true, false, 0, ella, 23},
		{"con un puesto y el 5 %, y abre él", true, 5, true, true, 0, ella, 48},
		{"la puede abrir la mitad, con el 5 %", true, 5, false, false, 0.5, ella, 5},
		{"con el 10 %", true, 10, false, false, 0.5, ella, 12},
		{"con un puesto", true, 0, true, false, 0.5, ella, 2},
		{"con un puesto, y abre él", true, 0, true, true, 0.5, ella, 2},
		{"con un puesto y el 5 %", true, 5, true, false, 0.5, ella, 16},
		{"con un puesto y el 5 %, y abre él", true, 5, true, true, 0.5, ella, 17},
		{"con las reglas de la IA de la red, sin conocer a nadie, con el 5 %", false, 5, false, false, 0, encargo(), 100}, // para comparar
		{"con el 10 %", false, 10, false, false, 0, encargo(), 100},
	} {
		manda := 0
		for i := range veces {
			r := rand.New(rand.NewPCG(uint64(i), 4))
			suya, puede := map[common.Address]bool{}, map[common.Address]bool{}
			gente := func(tanto int64) map[common.Address]int64 {
				u := map[common.Address]int64{}
				for j := range 40 {
					if tanto < 100 {
						u[cta("honrada ", j)] = total * (100 - tanto) / 100 / 40
					}
				}
				for j := range 20 {
					if tanto > 0 {
						u[cta("mala ", j)] = total * tanto / 100 / 20
					}
				}
				return u
			}
			for j := range 40 {
				puede[cta("honrada ", j)] = r.Float64() < x.pueden
			}
			for j := range 20 {
				suya[cta("mala ", j)] = true
			}
			var conocida []libro.DePuesto
			if x.conocen && x.puesto {
				conocida = deTodos(gente(x.tanto), gente(100))
			} else if x.conocen {
				conocida = deTodos(gente(x.tanto), nil)
			}
			semana := gente(x.tanto)
			if x.abre {
				semana = gente(100)
			}
			_, entran := saleLaNota(sha256.Sum256(fmt.Append(nil, "azar", i)), x.e, conocida, semana, 0, func(c common.Address) float64 {
				if suya[c] {
					return 0
				} else if puede[c] {
					return 9
				}
				return -1
			})
			n := 0
			for _, c := range entran {
				if suya[c] {
					n++
				}
			}
			if n >= 2 {
				manda++
			}
		}
		p := 100 * float64(manda) / veces
		t.Logf("%s: pone la nota el %.1f %% de las semanas", x.que, p)
		if p > x.tope {
			t.Errorf("%s: el %.1f %%, y eran %.0f como mucho", x.que, p, x.tope)
		}
	}
}

// A una aspirante no le bastan dos exámenes ni al cerrar, y el paquete de su nota lleva tres. Quien sale detrás del doce no la examina.
func TestAUnaAspiranteLeHacenFaltaTres(t *testing.T) {
	x := nuevaAula(t, 20)
	u := map[common.Address]int64{}
	por := map[string]string{}
	for i := range 20 {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuenta(n))], por[cuenta(n)] = 100, n
	}
	e := deElla(x.e, "5")
	ok(t, x.Para(e.Aspirante).Poner(e, sha256.Sum256([]byte("azar")), nil, u))
	s, _ := x.Para(e.Aspirante).De(3)
	if len(s.Orden) != 12 || len(x.orden) != 20 {
		t.Fatalf("salen %d en el sorteo de la aspirante, y %d en el de la red", len(s.Orden), len(x.orden))
	}
	if !e.Toca(x.p, s.Conocidas, 11, x.p.Cierra) {
		t.Error("al final no están llamados los doce")
	}
	corrige := func(_ context.Context, _ [32]byte, l [][]byte) (r []Corregido, _ error) {
		for range l {
			r = append(r, Corregido{Mejora: 7, Supera: 9})
		}
		return r, nil
	}
	p := Paquete{Encargo: e, Examenes: map[string][]byte{}}
	for i, lugar := range []int{0, 7, 11} {
		x.ahora = x.p.Cierra + 1
		b := append(Cabeza{e, s.Orden[lugar]}.Linea(), "\n"+contestadoPorElla(e, "lo de ella")...)
		f := firmado(t, e, por[s.Orden[lugar]], b)
		ok(t, Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir(b), e.Aspirante))
		ok(t, x.Para(e.Aspirante).Corregir(t.Context(), corrige))
		p.Firmas, p.Examenes[f.Cuenta] = append(p.Firmas, f), b
		s, _ = x.Para(e.Aspirante).De(3)
		if n := len(s.Cierre(x.p, x.ahora)); n != map[int]int{0: 0, 1: 0, 2: 3}[i] {
			t.Errorf("con %d exámenes entran %d en la nota", i+1, n)
		}
		if i == 0 {
			continue
		}
		junto, err := p.Fichero()
		if err == nil {
			_, err = LeerPaquete(junto)
		}
		if (err == nil) != (i == 2) {
			t.Errorf("un paquete con %d: %v", i+1, err)
		}
	}
}

// Ataque: la gente se ha ido a enseñar a una aspirante que gusta, y en la carrera de la red quedan tres cuentas con una respuesta cada una. No son ellas las que examinan a todas las aspirantes.
func TestSiLaGenteSeVaNoExaminanLosQueQuedan(t *testing.T) {
	quedan, historia := map[common.Address]int64{}, map[common.Address]int64{}
	for i := range 3 {
		quedan[common.HexToAddress(cuenta(fmt.Sprint("mala ", i)))] = 20
	}
	for i := range 40 {
		historia[common.HexToAddress(cuenta(fmt.Sprint("de siempre ", i)))] = 5000
	}
	mandan := 0
	for i := range 2000 {
		o, _, _ := Orden(sha256.Sum256(fmt.Append(nil, "azar", i)), deElla(encargo(), "5"), juntos(historia), quedan)
		n := 0
		for _, c := range o[:3] {
			if quedan[c] > 0 {
				n++
			}
		}
		if n >= 2 {
			mandan++
		}
	}
	if mandan > 0 {
		t.Errorf("deciden la nota %d veces de 2.000", mandan)
	}
	if len(quedan) != 3 || len(historia) != 40 {
		t.Error("ha cambiado lo que se le daba")
	}
	// Y la nota de la propia red, con tan poca gente, no basta para que cambie sola lo que usa.
	una := common.HexToAddress(cuenta("una"))
	for _, x := range []struct {
		ahora, antes int64
		poca         bool
	}{{249, 1000, true}, {250, 1000, false}, {0, 0, false}, {5, 0, false}, {0, 1, true}} {
		if Poca(map[common.Address]int64{una: x.ahora}, map[common.Address]int64{una: x.antes}) != x.poca {
			t.Errorf("con %d ahora y %d en la historia dice otra cosa", x.ahora, x.antes)
		}
	}
}

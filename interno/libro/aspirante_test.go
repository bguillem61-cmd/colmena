package libro_test

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
)

func d(n int) common.Address { return common.BigToAddress(big.NewInt(int64(n))) }
func sha(c string) string    { return strings.Repeat(c, 64) }

// elEjemplo es el que está hecho a mano en el acuerdo entre las piezas: lo usan los dos programas de cuentas. a = 0x…0a, y así hasta f.
func elEjemplo() (*libro.Reglas, libro.Entrada) {
	p := perfilPrueba()
	p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 10_000}
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "aspirante", Perfil: p})
	return r.Reglas, libro.Entrada{Epoca: 8, Azar: r.Azar, Presupuesto: big.NewInt(1_000_000), // 700.000 para enseñar
		Ensenanza: &libro.Ensenanza{Carrera: sha("1"), Ultimo: sha("2"), Nota: sha("3"), Puesto: 5, Mejora: 4000, Unidades: map[common.Address]int64{d(0xa): 3000, d(0xb): 2000, d(0xc): 1000},
			Aspirantes: []libro.DeAspirante{{Aspirante: sha("4"), Carrera: sha("5"), Ultimo: sha("6"), Nota: sha("7"), Mejora: 6500, Supera: 7200,
				Unidades: map[common.Address]int64{d(0xb): 500, d(0xd): 2500, d(0xe): 800, d(0xf): 200}}},
			Antes: &libro.Ensenaban{Semana: 1, Semanas: 2, De: map[common.Address]int64{d(0xa): 5000, d(0xb): 1500, d(0xd): 1000}}}}
}

// Las líneas de una semana en la que cobra una aspirante, y lo que toca a cada cual, contados a mano.
func TestElEjemploHechoAMano(t *testing.T) {
	r, en := elEjemplo()
	k, err := r.Cerrar(en)
	if err != nil {
		t.Fatal(err)
	}
	l := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	quiero := strings.Join([]string{
		fmt.Sprintf("rv1/resumen e=8 red=%s u=282187 uso=0 meta=1000 ref=-", r.TextoRed()), // 231.000 + 51.187
		"n " + sha("1") + " " + sha("2") + " " + sha("3") + " 4000 6000 231000 5",
		"e " + l(0xa) + " 3000", "e " + l(0xb) + " 2000", "e " + l(0xc) + " 1000",
		"a " + sha("4") + " " + sha("5") + " " + sha("6") + " " + sha("7") + " 6500 4000 1 2 1500 51187", // su respaldo: 500 de b y, de d, los 1.000 que hizo entonces
		"x " + l(0xb) + " 500", "x " + l(0xd) + " 1000", // e y f no enseñaban antes a la IA de la red: no cobran
		"p " + l(0xa) + " 0 1963500 0", // 17 · 231.000 · 3 / 6
		"p " + l(0xb) + " 0 1599060 0", // 1.309.000 por la de la red y 290.060 por ella: lo que sobra al repartir es para la primera
		"p " + l(0xc) + " 0 654500 0",
		"p " + l(0xd) + " 0 580119 0", ""}, "\n")
	if string(k.Resumen) != quiero {
		t.Fatalf("sale\n%s\ny toca\n%s", k.Resumen, quiero)
	}
	s, err := libro.LeerResumen(k.Resumen)
	if err != nil {
		t.Fatal(err)
	}
	if x := s.Aspirante; x == nil || x.Aspirante != sha("4") || x.T != 4000 || x.R != 1500 || x.Semana != 1 || x.Semanas != 2 || x.U.Int64() != 51_187 || len(x.Cuentas) != 2 || s.Raiz() != k.Raiz {
		t.Errorf("no se lee bien: %+v", s.Aspirante)
	}
	// Lo de enseñar no da el poder de repasar, tampoco a una aspirante, y su historia es solo la de la IA de la red.
	if !s.SinPuntos() || s.Minimo() || s.Ensenado.T != 6000 || len(s.Referencia().Puntos) != 0 {
		t.Errorf("%+v", s)
	}
	suma := new(big.Int)
	for _, p := range s.Pagos {
		if n := s.PorEnsenar(p.Cuenta); n.Cmp(p.Nuevas) != 0 {
			t.Errorf("%s cobra %s y se le dice que %s es por enseñar", p.Cuenta, p.Nuevas, n)
		}
		suma.Add(suma, p.Nuevas)
	}
	if suma.Int64() != 17*282_187 {
		t.Error("los pagos no suman lo que se crea:", suma)
	}
	// En la cola también está.
	var trabajos strings.Builder
	for i := range 20 {
		fmt.Fprintf(&trabajos, "r %064x %s %s 7 0\n", i+1, l(1), l(1))
	}
	c, err := libro.LeerResumen(libro.Cola([]byte(strings.Replace(string(k.Resumen), "\nn ", "\n"+trabajos.String()+"n ", 1))))
	if err != nil || !c.Cola || c.Aspirante == nil || c.Aspirante.U.Int64() != 51_187 || len(c.Aspirante.Cuentas) != 2 {
		t.Errorf("la cola no la guarda: %v %+v", err, c)
	}
}

// deLaRed son las líneas de la IA de la red.
func deLaRed(resumen []byte) string {
	return strings.Join(slices.DeleteFunc(strings.Split(string(resumen), "\n"), func(l string) bool { return !strings.HasPrefix(l, "n ") && !strings.HasPrefix(l, "e ") }), "\n")
}

// Cuándo no cobra una aspirante, y entonces las cuentas salen byte a byte como si no la hubiera. Y nunca cambia lo que cobran los demás.
func TestCuantoCobraUnaAspirante(t *testing.T) {
	r, _ := elEjemplo()
	for que, x := range map[string]struct { // 700.000 · respaldo · 3 · mejora / 400.000.000
		u      int64
		cambia func(en *libro.Ensenanza, x *libro.DeAspirante)
	}{
		"el ejemplo":                             {51_187, func(*libro.Ensenanza, *libro.DeAspirante) {}},
		"no mejora":                              {0, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Mejora = 0 }},
		"empeora":                                {0, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Mejora = -5 }},
		"no supera a la de la red":               {0, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Supera = 0 }},
		"mejora más de lo que supera":            {15_750, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Supera = 2000 }},
		"mejora más de diez puntos":              {78_750, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Mejora, x.Supera = 90_000, 95_000 }},
		"nadie enseñaba antes a la IA de la red": {0, func(en *libro.Ensenanza, _ *libro.DeAspirante) { en.Antes.De = map[common.Address]int64{d(1): 9000} }},
		"no hay historia":                        {0, func(en *libro.Ensenanza, _ *libro.DeAspirante) { en.Antes = nil }},
		"con mucha historia manda lo de ahora":   {102_375, func(en *libro.Ensenanza, _ *libro.DeAspirante) { en.Antes.De[d(0xd)] = 1 << 50 }}, // respaldo, 3.000
		"un veterano que solo pasó por allí":     {17_096, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Unidades[d(0xd)] = 1 }},          // 501: su historia entera no cuenta
		"solo dos cuentas":                       {0, func(_ *libro.Ensenanza, x *libro.DeAspirante) { delete(x.Unidades, d(0xe)); x.Unidades[d(0xf)] = 0 }},
		"declara muchísimo sin haber hecho nada": {51_187, func(_ *libro.Ensenanza, x *libro.DeAspirante) { x.Unidades[d(0xf)] = 1 << 50 }},
		"no cabe: la de la red se lo lleva casi todo": {17_535, func(en *libro.Ensenanza, x *libro.DeAspirante) { // la red, 700.000 · 38.998 / 40.000 = 682.465
			en.Unidades[d(0xa)], en.Mejora = 1<<40, 9_666
			x.Mejora, x.Supera, en.Antes.De[d(0xd)], x.Unidades[d(0xd)] = 10_000, 10_000, 1<<40, 1<<40
		}},
		"sin carrera de la IA de la red": {51_187, func(en *libro.Ensenanza, _ *libro.DeAspirante) {
			*en = libro.Ensenanza{Aspirantes: en.Aspirantes, Antes: en.Antes}
		}},
		"la de la red se lo lleva todo": {0, func(en *libro.Ensenanza, _ *libro.DeAspirante) { en.Unidades[d(0xa)], en.Mejora = 1<<40, 10_000 }},
	} {
		_, en := elEjemplo()
		x.cambia(en.Ensenanza, &en.Ensenanza.Aspirantes[0])
		k, err := r.Cerrar(en)
		if err != nil {
			t.Fatal(que, err)
		}
		if y, mirar := r.Cobra(en.Presupuesto, en.Ensenanza); (y != nil) != (x.u > 0) || mirar >= 0 {
			t.Errorf("%s: no se sabe de antemano si cobraría", que)
		}
		en.Ensenanza.Aspirantes = nil
		sin, err := r.Cerrar(en)
		if err != nil {
			t.Fatal(que, err)
		}
		if x.u == 0 {
			if k.Aspirante != nil || string(k.Resumen) != string(sin.Resumen) {
				t.Errorf("%s: no se crea nada y las cuentas cambian:\n%s", que, k.Resumen)
			}
			continue
		}
		if k.Aspirante == nil || k.Aspirante.U.Int64() != x.u {
			t.Errorf("%s: %+v, y tocan %d", que, k.Aspirante, x.u)
			continue
		}
		if new(big.Int).Add(k.Ensenado.U, k.Aspirante.U).Int64() > 700_000 {
			t.Errorf("%s: entre las dos se pasan de lo que hay para enseñar", que)
		}
		// Lo de la IA de la red, línea a línea igual; y lo que cobra cada cual, nunca menos.
		cobran := map[common.Address]*big.Int{}
		for _, p := range k.Pagos {
			cobran[p.Cuenta] = p.Nuevas
		}
		for _, p := range sin.Pagos {
			if sin.Motivo == "" && (cobran[p.Cuenta] == nil || cobran[p.Cuenta].Cmp(p.Nuevas) < 0) {
				t.Errorf("%s: %s cobra menos porque hay una aspirante", que, p.Cuenta)
			}
		}
		if deLaRed(k.Resumen) != deLaRed(sin.Resumen) {
			t.Errorf("%s: cambian las líneas de la IA de la red", que)
		}
	}
}

// Las líneas «a» y «x» solo se admiten escritas de una manera, y en su sitio.
func TestLeerLoDeUnaAspirante(t *testing.T) {
	r, en := elEjemplo()
	k, err := r.Cerrar(en)
	if err != nil {
		t.Fatal(err)
	}
	bueno := string(k.Resumen)
	linea := func(letra string) string { // la primera que empieza así
		i := strings.Index(bueno, "\n"+letra+" ") + 1
		return bueno[i : i+strings.Index(bueno[i:], "\n")+1]
	}
	a, x, p := linea("a"), linea("x"), linea("p")
	for que, malo := range map[string]string{
		"dos aspirantes":                      strings.Replace(bueno, a, a+strings.Replace(a, sha("4"), sha("5"), 1), 1),
		"la aspirante después de los pagos":   strings.Replace(bueno, a, "", 1) + a,
		"delante de la IA de la red":          strings.Replace(strings.Replace(bueno, a, "", 1), "\nn ", "\n"+a+"n ", 1),
		"quien la enseña, sin decir a cuál":   strings.Replace(bueno, a, "", 1),
		"la suma no es su respaldo":           strings.Replace(bueno, " 1500 51187", " 1501 51187", 1),
		"una cuenta de menos":                 strings.Replace(bueno, x, "", 1),
		"una cuenta con cero":                 strings.Replace(bueno, " 1000\np", " 0\np", 1),
		"no se crea nada":                     strings.Replace(bueno, " 1500 51187", " 1500 0", 1),
		"más respaldo que trabajo":            strings.Replace(bueno, " 1500 51187", " 4001 51187", 1),
		"nadie enseñaba antes":                strings.Replace(bueno, " 1500 51187", " 0 51187", 1),
		"sin mejora":                          strings.Replace(bueno, " 6500 4000 ", " 0 4000 ", 1),
		"una mejora de más de diez puntos":    strings.Replace(bueno, " 6500 4000 ", " 10001 4000 ", 1),
		"una semana de hace muy poco":         strings.Replace(bueno, " 4000 1 2 1500", " 4000 2 2 1500", 1),
		"sin decir cuántas semanas":           strings.Replace(bueno, " 4000 1 2 1500", " 4000 1 1500", 1),
		"de ninguna semana":                   strings.Replace(bueno, " 4000 1 2 1500", " 4000 1 0 1500", 1),
		"de más semanas de las que ha habido": strings.Replace(bueno, " 4000 1 2 1500", " 4000 1 3 1500", 1),
		"sin nota":                            strings.Replace(bueno, sha("7"), "-", 1),
		"un campo de más":                     strings.Replace(bueno, "51187\n", "51187 1\n", 1),
		"un cero delante":                     strings.Replace(bueno, " 4000 1 2 ", " 4000 01 2 ", 1),
		"las cuentas desordenadas":            strings.Replace(bueno, x, "", 1)[:strings.Index(strings.Replace(bueno, x, "", 1), "\np ")+1] + x + strings.Replace(bueno, x, "", 1)[strings.Index(strings.Replace(bueno, x, "", 1), "\np ")+1:],
		"en una red que no paga por enseñar":  strings.Replace(bueno, bueno[strings.Index(bueno, "\nn ")+1:strings.Index(bueno, "\na ")+1], "", 1),
		"un pago entre medias de las cuentas": strings.Replace(bueno, x, x+p, 1),
	} {
		if malo == bueno {
			t.Fatal("la prueba no cambia nada:", que)
		}
		if _, err := libro.LeerResumen([]byte(malo)); err == nil {
			t.Errorf("se admite: %s", que)
		}
	}
	for que, cambia := range map[string]func(en *libro.Ensenanza){
		"sin nota": func(en *libro.Ensenanza) { en.Aspirantes[0].Nota = "" }, "sin nombre": func(en *libro.Ensenanza) { en.Aspirantes[0].Aspirante = "ella" },
		"con un puesto que no existe": func(en *libro.Ensenanza) { en.Puesto = 10 }, "con un puesto sin carrera": func(en *libro.Ensenanza) { en.Carrera, en.Ultimo, en.Nota = "", "", "" },
		"con historia de hace muy poco": func(en *libro.Ensenanza) { en.Antes.Semana = 2 }, "con la misma dos veces": func(en *libro.Ensenanza) { en.Aspirantes = append(en.Aspirantes, en.Aspirantes[0]) },
	} {
		_, en := elEjemplo()
		if cambia(en.Ensenanza); func() bool { _, err := r.Cerrar(en); return err == nil }() {
			t.Errorf("se hacen cuentas %s", que)
		}
	}
}

// Cobra la que más saca, y a cada una se le quita lo que superan solo las que tienen al menos su respaldo. Lo que aprende una es público: copiarlo en otra no da nada, ni se lo quita a la primera.
func TestCualCobra(t *testing.T) {
	r, base := elEjemplo()
	ella := base.Ensenanza.Aspirantes[0] // respaldo 1.500, supera 7.200
	// otra es una con ese nombre a la que han enseñado c, que no enseñaba antes, y d, que hace lo que se diga: hasta 1.000 es respaldo.
	otra := func(nombre string, mejora, supera, respaldo int64) libro.DeAspirante {
		return libro.DeAspirante{Aspirante: sha(nombre), Carrera: sha("8"), Ultimo: sha("9"), Nota: sha("a"), Mejora: mejora, Supera: supera, Unidades: map[common.Address]int64{d(0xc): 1 << 40, d(0xd): respaldo, d(0xe): 1}}
	}
	// apoyada es como otra, con b además: hasta 2.500 es respaldo.
	apoyada := func(nombre string, mejora, supera, respaldo int64) libro.DeAspirante {
		x := otra(nombre, mejora, supera, 1000)
		x.Unidades[d(0xb)] = respaldo - 1000
		return x
	}
	mejorada := ella
	mejorada.Mejora = 9000
	for que, x := range map[string]struct {
		hay    []libro.DeAspirante
		cobra  string // la cifra de su nombre
		mejora int64
	}{
		"una copia que sale mejor por azar no tapa a la buena": {[]libro.DeAspirante{ella, otra("0", 7300, 7300, 200)}, "4", 6500},
		"ni si la buena mejora todo lo que supera":             {[]libro.DeAspirante{mejorada, otra("0", 7300, 7300, 200)}, "4", 7200},
		"una copia con tanto apoyo como la buena":              {[]libro.DeAspirante{ella, apoyada("0", 7200, 7200, 1500)}, "", 0},
		"una con más apoyo que supera menos":                   {[]libro.DeAspirante{ella, apoyada("0", 0, 3000, 2000)}, "4", 4200},
		"una con más apoyo que supera más":                     {[]libro.DeAspirante{ella, apoyada("0", 9000, 9000, 2000)}, "0", 9000},
		"saca más la que supera menos, con mucho más apoyo":    {[]libro.DeAspirante{otra("0", 8000, 8000, 10), ella}, "4", 6500},
		"empatan: la de nombre menor":                          {[]libro.DeAspirante{otra("b", 2000, 2000, 1000), otra("0", 4000, 6000, 500)}, "0", 4000}, // las dos sacan 10.500
		"empatan, al revés":                                    {[]libro.DeAspirante{otra("0", 2000, 2000, 1000), otra("b", 4000, 6000, 500)}, "0", 2000},
	} {
		_, en := elEjemplo()
		en.Ensenanza.Aspirantes = x.hay
		for range 2 { // da igual en qué orden se digan
			k, err := r.Cerrar(en)
			if err != nil {
				t.Fatal(que, err)
			}
			if y := k.Aspirante; x.cobra == "" && y != nil || x.cobra != "" && (y == nil || y.Aspirante != sha(x.cobra) || y.Mejora != x.mejora) {
				t.Errorf("%s: %+v", que, y)
			}
			slices.Reverse(en.Ensenanza.Aspirantes)
		}
		// Con lo que dicen las notas sale lo mismo, y no hay que mirar los registros de ninguna otra.
		sin := *en.Ensenanza
		sin.Aspirantes = nil
		for _, y := range x.hay {
			y.Respaldo, y.Unidades = en.Ensenanza.Antes.Suma(y.Unidades), nil
			sin.Aspirantes = append(sin.Aspirantes, y)
		}
		y, mirar := r.Cobra(en.Presupuesto, &sin)
		if x.cobra == "" {
			if y != nil || mirar >= 0 {
				t.Errorf("%s, solo con las notas: %+v %d", que, y, mirar)
			}
			continue
		}
		if y == nil || y.Aspirante != sha(x.cobra) || y.Mejora != x.mejora || mirar != slices.IndexFunc(x.hay, func(z libro.DeAspirante) bool { return z.Aspirante == sha(x.cobra) }) {
			t.Errorf("%s, solo con las notas: %+v %d", que, y, mirar)
			continue
		}
		en.Ensenanza = &sin
		if _, err := r.Cerrar(en); err == nil {
			t.Errorf("%s: se hacen cuentas sin saber qué se le enseñó", que)
		}
		if sin.Aspirantes[mirar].Unidades = x.hay[mirar].Unidades; func() bool {
			k, err := r.Cerrar(en)
			return err != nil || k.Aspirante == nil || k.Aspirante.Aspirante != sha(x.cobra)
		}() {
			t.Errorf("%s: no basta con mirar los registros de la que cobra", que)
		}
	}
}

// Por encima de la IA de la red no se pagan más puntos de los que hay: lo ya pagado se resta, se llame como se llame la aspirante, menos lo que haya mejorado ella desde entonces.
func TestNoSePaganMasPuntosDeLosQueHay(t *testing.T) {
	n, a := func(m int64) *libro.Resumen { return &libro.Resumen{Ensenado: &libro.Ensenado{Mejora: m}} }, func(m int64) *libro.Resumen { return &libro.Resumen{Aspirante: &libro.PagoAspirante{Mejora: m}} }
	for que, x := range map[string]struct {
		semanas []*libro.Resumen
		ya      int64
	}{
		"una semana sin nada, y otra que no se pagó": {[]*libro.Resumen{{}, nil}, 0},
		"lo de dos semanas se suma":                  {[]*libro.Resumen{a(4000), a(500)}, 4500},
		"lo que mejora la de la red se descuenta":    {[]*libro.Resumen{a(4000), n(1500)}, 2500},
		"y nunca queda por debajo de cero":           {[]*libro.Resumen{a(1000), n(1500), a(300)}, 300},
		"primero lo que mejora, después lo pagado":   {[]*libro.Resumen{a(1000), {Ensenado: &libro.Ensenado{Mejora: 5000}, Aspirante: &libro.PagoAspirante{Mejora: 700}}}, 700},
	} {
		ya := int64(0)
		for _, y := range x.semanas {
			ya = libro.YaPagado(ya, y)
		}
		if ya != x.ya {
			t.Errorf("%s: sale %d y es %d", que, ya, x.ya)
		}
	}
	for que, x := range map[string]struct{ mejora, supera, ya, red, sale int64 }{
		"la del acuerdo: a la semana siguiente, con otro nombre": {7200, 7200, 6500, 0, 700},
		"no queda nada por pagar":                                {7200, 7200, 7200, 0, 0},
		"la de siempre, que mejora lo mismo que la red":          {1000, 4000, 4000, 1000, 1000},
		"la red mejora y ella no":                                {0, 3000, 4000, 1000, 0},
		"la red ya mejoró más de lo que se había pagado":         {300, 300, 2000, 2500, 300},
	} {
		r, en := elEjemplo()
		en.Ensenanza.Mejora, en.Ensenanza.Antes.Ya, en.Ensenanza.Aspirantes[0].Mejora, en.Ensenanza.Aspirantes[0].Supera = x.red, x.ya, x.mejora, x.supera
		k, err := r.Cerrar(en)
		if err != nil {
			t.Fatal(que, err)
		}
		if y := k.Aspirante; y == nil && x.sale != 0 || y != nil && y.Mejora != x.sale {
			t.Errorf("%s: sale %+v y es %d", que, y, x.sale)
		}
	}
}

// Cuando nadie tiene las cuentas de la época anterior, sus puntos salen de lo que se creó en esta, y son exactos: con lo de enseñar por medio y sin ello. Si no cambiaban nada, o no se puede saber, da 0.
func TestPuntosAntesSaleDeLoCreado(t *testing.T) {
	_, ejemplo := elEjemplo()
	p := perfilPrueba()
	p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 10_000}
	red := redfalsa.Nueva(redfalsa.Opciones{Semilla: "aspirante", Perfil: p})
	e := &escena{t: t, r: red, e: 8}
	desde, _ := red.Reglas.Turnos(8)
	for _, n := range e.nodos(4) {
		e.bueno(n.Recibo(desde, 2))
	}
	cerrar := func(antes int64, x *libro.Ensenanza) *libro.Cuentas {
		t.Helper()
		en := e.entrada()
		en.UAnterior, en.Ensenanza = antes, x
		k, err := red.Reglas.Cerrar(en)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	for nombre, x := range map[string]*libro.Ensenanza{"sin enseñar": nil, "con lo de enseñar": ejemplo.Ensenanza} {
		sin := cerrar(0, x)
		if sin.Puntos == 0 || (x != nil) != (sin.Ensenado != nil && sin.Ensenado.U.Sign() > 0) || (x != nil) != (sin.Aspirante != nil) {
			t.Fatalf("%s: la prueba no sirve: %+v", nombre, sin)
		}
		for _, d := range []int64{sin.Divisor + 1, 2 * sin.Divisor, 7*sin.Divisor + 3, 1_000_003 * sin.Divisor, 1e12 + 39} {
			if n := red.Reglas.PuntosAntes(sin, cerrar(d, x).Unidades); n != d {
				t.Errorf("%s: sale %d y eran %d", nombre, n, d)
			}
		}
		for _, d := range []int64{0, 1, sin.Divisor} { // no mandaban ellos
			if n := red.Reglas.PuntosAntes(sin, cerrar(d, x).Unidades); n != 0 {
				t.Errorf("%s: con %d no cambia nada, y sale %d", nombre, d, n)
			}
		}
		for que, u := range map[string]*big.Int{"no está pagada": new(big.Int), "no se sabe": nil, "se creó menos que solo por enseñar": big.NewInt(1)} {
			if n := red.Reglas.PuntosAntes(sin, u); n != 0 {
				t.Errorf("%s: %s, y sale %d", nombre, que, n)
			}
		}
	}
}

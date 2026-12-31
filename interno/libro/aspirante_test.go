package libro_test

import (
	"fmt"
	"maps"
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
		Ensenanza: &libro.Ensenanza{Carrera: sha("1"), Ultimo: sha("2"), Nota: sha("3"), Mejora: 4000, Unidades: map[common.Address]int64{d(0xa): 3000, d(0xb): 2000, d(0xc): 1000},
			Aspirante: &libro.DeAspirante{Aspirante: sha("4"), Carrera: sha("5"), Ultimo: sha("6"), Nota: sha("7"), Mejora: 6500, Semana: 1,
				Unidades: map[common.Address]int64{d(0xb): 500, d(0xd): 2500, d(0xe): 800, d(0xf): 200},
				Antes:    map[common.Address]int64{d(0xa): 5000, d(0xb): 1500, d(0xd): 1000}}}}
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
		fmt.Sprintf("rv1/resumen e=8 red=%s u=316312 uso=0 meta=1000 ref=-", r.TextoRed()), // 231.000 + 85.312
		"n " + sha("1") + " " + sha("2") + " " + sha("3") + " 4000 6000 231000",
		"e " + l(0xa) + " 3000", "e " + l(0xb) + " 2000", "e " + l(0xc) + " 1000",
		"a " + sha("4") + " " + sha("5") + " " + sha("6") + " " + sha("7") + " 6500 4000 1 2500 85312",
		"x " + l(0xb) + " 500", "x " + l(0xd) + " 2500", "x " + l(0xe) + " 800", "x " + l(0xf) + " 200",
		"p " + l(0xa) + " 0 1963500 0", // 17 · 231.000 · 3 / 6
		"p " + l(0xb) + " 0 1490289 0", // 1.309.000 por la de la red y 181.289 por ella: lo que sobra al repartir es para la primera
		"p " + l(0xc) + " 0 654500 0",
		"p " + l(0xd) + " 0 906440 0", "p " + l(0xe) + " 0 290060 0", "p " + l(0xf) + " 0 72515 0", ""}, "\n")
	if string(k.Resumen) != quiero {
		t.Fatalf("sale\n%s\ny toca\n%s", k.Resumen, quiero)
	}
	s, err := libro.LeerResumen(k.Resumen)
	if err != nil {
		t.Fatal(err)
	}
	if x := s.Aspirante; x == nil || x.Aspirante != sha("4") || x.T != 4000 || x.R != 2500 || x.Semana != 1 || x.U.Int64() != 85_312 || len(x.Cuentas) != 4 || s.Raiz() != k.Raiz {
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
	if suma.Int64() != 17*316_312 {
		t.Error("los pagos no suman lo que se crea:", suma)
	}
	// En la cola también está.
	var trabajos strings.Builder
	for i := range 20 {
		fmt.Fprintf(&trabajos, "r %064x %s %s 7 0\n", i+1, l(1), l(1))
	}
	c, err := libro.LeerResumen(libro.Cola([]byte(strings.Replace(string(k.Resumen), "\nn ", "\n"+trabajos.String()+"n ", 1))))
	if err != nil || !c.Cola || c.Aspirante == nil || c.Aspirante.U.Int64() != 85_312 || len(c.Aspirante.Cuentas) != 4 {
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
	for que, x := range map[string]struct {
		u      int64
		cambia func(en *libro.Entrada, x *libro.DeAspirante)
	}{
		"el ejemplo":                {85_312, func(*libro.Entrada, *libro.DeAspirante) {}},
		"no mejora":                 {0, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Mejora = 0 }},
		"empeora":                   {0, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Mejora = -5 }},
		"mejora más de diez puntos": {131_250, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Mejora = 90_000 }}, // 700.000 · 2.500 · 30.000 / 400.000.000
		"nadie enseñaba antes a la IA de la red": {0, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Antes = map[common.Address]int64{d(1): 9000} }},
		"no hay historia":                        {0, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Antes = nil }},
		"con mucha historia manda lo de ahora":   {136_500, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Antes[d(0xd)] = 1 << 50 }}, // 700.000 · 4.000 · 19.500 / 400.000.000
		"solo dos cuentas":                       {0, func(_ *libro.Entrada, x *libro.DeAspirante) { delete(x.Unidades, d(0xe)); x.Unidades[d(0xf)] = 0 }},
		"declara muchísimo sin haber hecho nada": {85_312, func(_ *libro.Entrada, x *libro.DeAspirante) { x.Unidades[d(0xf)] = 1 << 50 }},
		"no cabe: la de la red se lo lleva casi todo": {17_535, func(en *libro.Entrada, x *libro.DeAspirante) { // la red, 700.000 · 38.998 / 40.000 = 682.465
			en.Ensenanza.Unidades[d(0xa)], en.Ensenanza.Mejora = 1<<40, 9_666
			x.Mejora, x.Antes[d(0xd)], x.Unidades[d(0xd)] = 10_000, 1<<40, 1<<40
		}},
		"sin carrera de la IA de la red": {85_312, func(en *libro.Entrada, x *libro.DeAspirante) { *en.Ensenanza = libro.Ensenanza{Aspirante: x} }},
		"la de la red se lo lleva todo": {0, func(en *libro.Entrada, x *libro.DeAspirante) {
			en.Ensenanza.Unidades[d(0xa)], en.Ensenanza.Mejora = 1<<40, 10_000
		}},
	} {
		_, en := elEjemplo()
		x.cambia(&en, en.Ensenanza.Aspirante)
		k, err := r.Cerrar(en)
		if err != nil {
			t.Fatal(que, err)
		}
		if r.Cobra(en.Presupuesto, en.Ensenanza) != (x.u > 0) {
			t.Errorf("%s: no se sabe de antemano si cobraría", que)
		}
		en.Ensenanza.Aspirante = nil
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
		"la suma no es el total":              strings.Replace(bueno, " 6500 4000 ", " 6500 4001 ", 1),
		"una cuenta de menos":                 strings.Replace(bueno, x, "", 1),
		"una cuenta con cero":                 strings.Replace(bueno, " 200\np", " 0\np", 1),
		"no se crea nada":                     strings.Replace(bueno, " 2500 85312", " 2500 0", 1),
		"nadie enseñaba antes":                strings.Replace(bueno, " 2500 85312", " 0 85312", 1),
		"sin mejora":                          strings.Replace(bueno, " 6500 4000 ", " 0 4000 ", 1),
		"una mejora de más de diez puntos":    strings.Replace(bueno, " 6500 4000 ", " 10001 4000 ", 1),
		"una semana de hace muy poco":         strings.Replace(bueno, " 4000 1 2500", " 4000 2 2500", 1),
		"sin nota":                            strings.Replace(bueno, sha("7"), "-", 1),
		"un campo de más":                     strings.Replace(bueno, "85312\n", "85312 1\n", 1),
		"un cero delante":                     strings.Replace(bueno, " 4000 1 ", " 4000 01 ", 1),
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
	for que, cambia := range map[string]func(x *libro.DeAspirante){
		"sin nota": func(x *libro.DeAspirante) { x.Nota = "" }, "sin nombre": func(x *libro.DeAspirante) { x.Aspirante = "ella" }, "una semana de hace muy poco": func(x *libro.DeAspirante) { x.Semana = 2 },
	} {
		_, en := elEjemplo()
		x := *en.Ensenanza.Aspirante
		x.Unidades, x.Antes = maps.Clone(x.Unidades), maps.Clone(x.Antes)
		cambia(&x)
		if en.Ensenanza.Aspirante = &x; func() bool { _, err := r.Cerrar(en); return err == nil }() {
			t.Errorf("se hacen cuentas %s", que)
		}
	}
}

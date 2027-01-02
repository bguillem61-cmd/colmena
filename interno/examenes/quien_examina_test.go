package examenes

// Cuántas semanas hay nota, y cuántas la ponen dos de acuerdo, con el sorteo, los plazos, el cierre y la historia de enseñar de verdad. Lo inventado es la gente: cuánta se va, cuánta contesta y lo que tarda. Con la primera
// versión de esta regla se quedaban sin nota redes en las que nadie hacía trampas, y se la ponía quien contestara antes que nadie.

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// cta es una cuenta cualquiera, siempre la misma para lo mismo.
func cta(x ...any) common.Address {
	h := sha256.Sum256(fmt.Append(nil, x...))
	return common.BytesToAddress(h[:20])
}

const unDia = 86400

// saleLaNota dice a qué DIA de abrirse un examen sale la nota, y quiénes entran; -1 si no sale. tarda da las horas que le cuesta contestar a cada cuenta desde que puede empezar: -1, nunca; 0, en cuanto un puesto se lo coja, aunque todavía no le
// toque. sabe son los DIA que pasan, desde Abre, hasta que los puestos coinciden en qué se examina: antes de Cuenta, da igual.
func saleLaNota(az [32]byte, e Encargo, conocida []libro.DePuesto, semana map[common.Address]int64, sabe float64, tarda func(common.Address) float64) (dia float64, entran []common.Address) {
	p := PlazosDe(laRed(unDia), e.Semana)
	s := Semana{Encargo: e}
	orden, n, de := Orden(az, e, conocida, semana)
	s.Conocidas, s.De = n, de
	horas := []int64{p.Cierra}
	for i := range maxOrden / PorTanda {
		horas = append(horas, p.Cuenta+int64(i+1)*p.Tanda)
	}
	llega := map[string]int64{}
	for i, c := range orden {
		s.Orden = append(s.Orden, dir(c))
		h, lugar := tarda(c), i
		if h < 0 {
			continue
		}
		if h == 0 && i < n {
			lugar = max(i-PorTanda, 0) // Admite
		}
		t := max(p.Abre+int64(sabe*unDia), e.llama(p, n, lugar)) + int64(h*3600)
		if h > 0 && t+3*3600+unDia > p.Tope { // si no le da tiempo, el programa ni lo empieza (cmd/red, examinador.enTiempo)
			continue
		}
		llega[dir(c)], horas = t, append(horas, t)
	}
	slices.Sort(horas)
	for _, t := range horas {
		if t >= p.Tope {
			break
		}
		s.Tengo = nil
		for c, cuando := range llega {
			if cuando <= t {
				s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: c}, Nota: &Corregido{}})
			}
		}
		if l := s.Cierre(p, t); l != nil {
			for _, r := range l {
				entran = append(entran, common.HexToAddress(r.Cuenta))
			}
			return float64(t-p.Abre) / unDia, entran
		}
	}
	return -1, nil
}

// pagada es una semana con lo que enseñó cada cuenta, para libro.HistoriaDeEnsenar. Los nueve puestos abren por turno.
func pagada(w uint32, unidades map[common.Address]int64, conNota bool) *libro.Resumen {
	x := &libro.Ensenado{U: big.NewInt(1), Puesto: 1 + int(w)%tipos.NumPuestos}
	if conNota {
		x.Nota = "x"
	}
	for c, n := range unidades {
		x.Cuentas = append(x.Cuentas, libro.Ensena{Cuenta: c, Unidades: n})
	}
	return &libro.Resumen{Ensenado: x}
}

// historiaEn es la de enseñar de una semana, según las de antes.
func historiaEn(t *testing.T, e uint32, pagadas map[uint32]*libro.Resumen) *libro.Ensenaban {
	h, err := libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return pagadas[w], nil })
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// conocidaEn es la gente conocida de una semana, según las de antes y la lista con la que nació la red.
func conocidaEn(t *testing.T, e uint32, pagadas map[uint32]*libro.Resumen, lista map[common.Address]int64) []libro.DePuesto {
	return historiaEn(t, e, pagadas).PorPuestos(lista)
}

// juntos es gente conocida que viene toda del mismo sitio, como la de la lista con la que nace una red: entre ella, el sorteo va solo por lo que hizo cada una.
func juntos(hizo map[common.Address]int64) []libro.DePuesto {
	return []libro.DePuesto{{Lista: true, Hizo: hizo}}
}

// deTodos es la gente conocida de una red en la que enseñan siempre los mismos: los de una lista en la última semana de cada puesto honrado y, si hay uno malo, los suyos en la de él, que es la del 9.
func deTodos(honrada, suya map[common.Address]int64) (l []libro.DePuesto) {
	for i := 1; i <= tipos.NumPuestos; i++ {
		x := libro.DePuesto{Puesto: i, Hizo: honrada}
		if i == tipos.NumPuestos && suya != nil {
			x.Hizo = suya
		}
		l = append(l, x)
	}
	return l
}

// La red nace con una lista de gente que ya enseñaba. Si casi ninguno viene, la nota la ponen al final los que sí enseñan, y a las pocas semanas ya se los conoce. Con treinta o más en la lista y el sorteo lleno de ellos, no había nota nunca.
func TestConUnaListaQueNoVieneHayNota(t *testing.T) {
	const semanas, veces = 40, 15
	for _, x := range []struct {
		lista  int
		vienen float64
	}{{30, 0}, {100, 0}, {100, 0.05}, {100, 0.2}} {
		sin, primera, dias := 0, 0., 0.
		for v := range veces {
			r := rand.New(rand.NewPCG(uint64(v), uint64(x.lista)))
			lista, esta, semana := map[common.Address]int64{}, map[common.Address]bool{}, map[common.Address]int64{}
			for i := range x.lista {
				c := cta("lista", v, i)
				lista[c] = 1000 + r.Int64N(4000)
				if r.Float64() < x.vienen {
					semana[c], esta[c] = 1000, true
				}
			}
			for i := range 15 { // quince personas nuevas que enseñan todas las semanas, y contestan siempre
				c := cta("nueva", v, i)
				semana[c], esta[c] = 1000, true
			}
			pagadas := map[uint32]*libro.Resumen{}
			for w := range uint32(semanas) {
				conocida := conocidaEn(t, w, pagadas, lista)
				e := encargo()
				e.Semana = w
				d, _ := saleLaNota(sha256.Sum256(fmt.Append(nil, "azar", v, w)), e, conocida, semana, 0, func(c common.Address) float64 {
					if esta[c] {
						return 4
					}
					return -1
				})
				pagadas[w] = pagada(w, semana, d >= 0)
				if dias += d; d < 0 {
					sin++
				}
				if w == 0 {
					primera += d
				}
			}
		}
		t.Logf("lista de %d, y viene el %.0f %%: sin nota %d semanas de %d; sale al DIA %.1f de media, y la primera, al %.1f", x.lista, 100*x.vienen, sin, veces*semanas, dias/(veces*semanas), primera/veces)
		if sin > 0 {
			t.Errorf("con una lista de %d de la que viene el %.0f %%, %d semanas de %d sin nota", x.lista, 100*x.vienen, sin, veces*semanas)
		}
	}
}

// redDeGente es una red en la que nadie hace trampas, y la gente va y viene.
type redDeGente struct {
	gente   int
	seVa    float64 // cada semana, qué parte lo deja para siempre y viene otra en su lugar
	deGolpe float64 // en la semana 20, qué parte se va sin que venga nadie
	llegan  int     // y cuántas personas nuevas llegan entonces
}

// sinNota dice, de las semanas 15 a 59, cuántas se quedan sin nota y a qué DIA sale de media; y cuántas se queda sin ella una aspirante que puede abrir la mitad de la gente. Quien enseña lo hace siete de cada diez semanas, y contesta si sigue ahí la
// semana siguiente.
func (x redDeGente) sinNota(t *testing.T, semilla uint64) (sin, sinElla int, dia float64) {
	r := rand.New(rand.NewPCG(semilla, 5))
	type uno struct {
		c      common.Address
		n      int64
		grande bool
	}
	var l []uno
	nace := func(w int) uno {
		return uno{cta("x", semilla, len(l), w, r.Uint64()), 500 + r.Int64N(1000), r.Float64() < 0.5}
	}
	for range x.gente {
		l = append(l, nace(0))
	}
	const fin = 62
	sigue, grande := map[common.Address]int{}, map[common.Address]bool{} // hasta qué semana sigue cada una, y si le cabe otro modelo
	var semanas []map[common.Address]int64
	for w := range fin {
		if w == 20 && x.deGolpe > 0 {
			l = slices.DeleteFunc(l, func(u uno) bool {
				if r.Float64() < x.deGolpe {
					sigue[u.c] = w
					return true
				}
				return false
			})
			for range x.llegan {
				l = append(l, nace(w))
			}
		}
		semana := map[common.Address]int64{}
		for i := range l {
			if w > 0 && r.Float64() < x.seVa {
				sigue[l[i].c], l[i] = w, nace(w)
			}
			if _, ya := sigue[l[i].c]; !ya {
				sigue[l[i].c] = fin
			}
			grande[l[i].c] = l[i].grande
		}
		for _, u := range l {
			if r.Float64() < 0.7 {
				semana[u.c] = u.n
			}
		}
		semanas = append(semanas, semana)
	}
	pagadas, con := map[uint32]*libro.Resumen{}, 0
	for w := range uint32(fin - 2) {
		e := encargo()
		e.Semana = w
		ella, az, conocida := e, sha256.Sum256(fmt.Append(nil, semilla, w)), conocidaEn(t, w, pagadas, nil)
		ella.Aspirante = "5"
		tarda := func(c common.Address) float64 {
			if sigue[c] > int(w)+1 {
				return 6
			}
			return -1
		}
		d, _ := saleLaNota(az, e, conocida, semanas[w], 0, tarda)
		de, _ := saleLaNota(az, ella, conocida, semanas[w], 0, func(c common.Address) float64 {
			if !grande[c] {
				return -1
			}
			return tarda(c)
		})
		pagadas[w] = pagada(w, semanas[w], d >= 0)
		if w < 15 {
			continue
		}
		if d < 0 {
			sin++
		} else {
			con, dia = con+1, dia+d
		}
		if de < 0 {
			sinElla++
		}
	}
	return sin, sinElla, dia / float64(max(con, 1))
}

// Una red sana tiene nota todas las semanas, se vaya la gente que se vaya. Cuando los treinta del sorteo podían ser todos conocidos, si se iba el 20 % cada semana no la había en 57 de cada 100. Si se va todo el mundo a la vez, falta solo la de esa
// semana: los que enseñaron en ella ya no están.
//
// A una aspirante sí le falta a veces. Con estas redes, sesenta de cada una: el 7, el 47 y el 93 % de las semanas, según se vaya el 4, el 10 o el 20 % de la gente. Cuando entraba también lo de esa semana en el sorteo eran el 10, el 24 y el 54 %,
// y cuando eran conocidos los doce, el 23, el 70 y el 99,6 %. Si entrara más relleno, la examinaría quien abriera esa semana la carrera de la red.
func TestEnUnaRedSanaSiempreHayNota(t *testing.T) {
	const veces, semanas = 10, 45
	for _, x := range []struct {
		que     string
		r       redDeGente
		sin     int     // de todas las semanas, cuántas como mucho
		sinElla float64 // de cada cien, cuántas como mucho se queda sin nota una aspirante que puede abrir la mitad de la gente
	}{
		{"60 personas, y se va el 4 % cada semana", redDeGente{60, 0.04, 0, 0}, 0, 18},
		{"60 personas, y se va el 10 %", redDeGente{60, 0.10, 0, 0}, 0, 55},
		{"60 personas, y se va el 20 %", redDeGente{60, 0.20, 0, 0}, 0, 98},
		{"60 personas, y se va el 30 %", redDeGente{60, 0.30, 0, 0}, 0, 100},
		{"200 personas; la semana 20 se va de golpe el 97 %, y llegan 10", redDeGente{200, 0.04, 0.97, 10}, veces, 45},
		{"60 personas; la semana 20 se van todas, y llegan 15 nuevas", redDeGente{60, 0.04, 1, 15}, veces, 50},
	} {
		sin, ella, dias := 0, 0, 0.
		for i := range uint64(veces) {
			a, b, d := x.r.sinNota(t, i)
			sin, ella, dias = sin+a, ella+b, dias+d
		}
		suya := 100 * float64(ella) / (veces * semanas)
		t.Logf("%s: sin nota %d semanas de %d; sale al DIA %.1f. Una aspirante que puede abrir la mitad de la gente, sin nota el %.1f %%", x.que, sin, veces*semanas, dias/veces, suya)
		if sin > x.sin || suya > x.sinElla {
			t.Errorf("%s: sin nota %d semanas de %d, y una aspirante, el %.1f %%", x.que, sin, veces*semanas, suya)
		}
	}
}

// suyas dice de cada cien semanas en cuántas son de las cuentas del malo dos de los tres exámenes que entran, o los dos, y cuántas se quedan sin nota. arma da la gente de cada una. El malo contesta en el acto: nadie mira si las respuestas son de
// verdad de esa IA.
func suyas(veces int, e Encargo, sabe float64, arma func(r *rand.Rand, v int) (conocida []libro.DePuesto, semana map[common.Address]int64, suya map[common.Address]bool, tarda map[common.Address]float64)) (manda, sin float64) {
	for v := range veces {
		conocida, semana, suya, tarda := arma(rand.New(rand.NewPCG(uint64(v), 7)), v)
		d, entran := saleLaNota(sha256.Sum256(fmt.Append(nil, "azar", v)), e, conocida, semana, sabe, func(c common.Address) float64 {
			if suya[c] {
				return 0
			}
			return tarda[c]
		})
		n := 0
		for _, c := range entran {
			if suya[c] {
				n++
			}
		}
		if d < 0 {
			sin++
		} else if n >= 2 {
			manda++
		}
	}
	return 100 * manda / float64(veces), 100 * sin / float64(veces)
}

// Trampa: contestar antes que nadie. Quien se inventa las respuestas no tarda nada, y a los demás les cuesta horas, o días. Cuando pasados dos días bastaba con tres exámenes de cualquiera de los llamados, con el 12 % del peso ponía la nota el 4 %
// de las semanas si los demás contestaban el mismo día, el 16 % si uno de cada tres tardaba más, y el 30 % si además abría otra carrera y escondía sus ficheros: hasta el tercer día no sabía nadie qué había que examinar. Aquí lo prueban quien hace
// de verdad el 12 % de lo que enseña todo el mundo, y quien tiene un puesto.
func TestContestarAntesNoPoneLaNota(t *testing.T) {
	mismoDia := func(r *rand.Rand) float64 { return 3 + 21*r.Float64() }
	unoDeCadaTres := func(r *rand.Rand) float64 {
		if r.Float64() < 1./3 {
			return 48 + 72*r.Float64()
		}
		return mismoDia(r)
	}
	for _, x := range []struct {
		que   string
		sabe  float64
		tarda func(*rand.Rand) float64
		ella  float64 // a la IA de la red, el 6 % como mucho; a una aspirante, esto
	}{{"todos contestan el mismo día", 0, mismoDia, 6}, {"uno de cada tres tarda entre dos y cinco", 0, unoDeCadaTres, 9}, {"los puestos tardan un día en coincidir", 4, mismoDia, 6}, {"tardan un día, y uno de cada tres también", 4, unoDeCadaTres, 9}} {
		for _, y := range []struct {
			que  string
			e    Encargo
			tope float64
		}{{"con el 12 %", encargo(), 6}, {"de una aspirante, con el 12 %", deElla(encargo(), "5"), x.ella}, {"con un puesto", encargo(), 0.5}, {"de una aspirante, con un puesto", deElla(encargo(), "5"), 2}} {
			n, sin := suyas(1000, y.e, x.sabe, func(r *rand.Rand, v int) (conocida []libro.DePuesto, semana map[common.Address]int64, suya map[common.Address]bool, tarda map[common.Address]float64) {
				buenas, malas := map[common.Address]int64{}, map[common.Address]int64{}
				suya, tarda = map[common.Address]bool{}, map[common.Address]float64{}
				for i := range 60 {
					c := cta("buena", v, i)
					buenas[c], tarda[c] = 880_000/60, x.tarda(r)
				}
				for i := range 20 {
					c := cta("suya", v, i)
					malas[c], suya[c] = 120_000/20, true
				}
				if strings.HasSuffix(y.que, "puesto") {
					return deTodos(buenas, malas), nil, suya, tarda
				}
				maps.Copy(buenas, malas) // el 12 % de lo que enseña todo el mundo, en las semanas de todos
				return deTodos(buenas, nil), nil, suya, tarda
			})
			t.Logf("%s, %s: dos de los tres son suyos el %.1f %% de las semanas", x.que, y.que, n)
			if n > y.tope || sin > 0 {
				t.Errorf("%s, %s: pone la nota el %.1f %% de las semanas, y sin nota hay un %.1f %%", x.que, y.que, n, sin)
			}
		}
	}
}

// Lo que queda, con sus números (docs/limites.md). La semana que abre él, el relleno es suyo: si de gente conocida no contesta nadie, la nota se la pone él. Si contesta uno, entra otro del relleno y vale el menor de los dos: cuando entraban dos, con dos conocidos de los que no
// contestaba uno de cada tres se la ponía el 55 % de las semanas. Que tarden no le sirve.
func TestLoQuePuedeElMaloSiLosDemasNoContestan(t *testing.T) {
	calla := func(contesta float64) func(r *rand.Rand) float64 {
		return func(r *rand.Rand) float64 {
			if r.Float64() < contesta {
				return 5
			}
			return -1
		}
	}
	lentos := func(r *rand.Rand) float64 {
		if r.Float64() < 1./3 {
			return 49 + 48*r.Float64()
		}
		return 5
	}
	for _, x := range []struct {
		que       string
		conocidos int  // de los demás
		puesto    bool // y él, los de la última semana de su puesto
		tarda     func(*rand.Rand) float64
		de, a     float64 // entre qué y qué
	}{
		{"60 conocidos y su puesto, y contestan todos", 60, true, calla(1), 0, 0},
		{"60 conocidos y su puesto, y contestan 6 de cada 10", 60, true, calla(0.6), 0, 2},
		{"60 conocidos y su puesto, y contestan 2 de cada 10", 60, true, calla(0.2), 1, 6},
		{"uno, y contesta", 1, false, calla(1), 100, 100},
		{"dos, y uno de cada tres tarda", 2, false, lentos, 0, 0},
		{"tres, y uno de cada tres tarda", 3, false, lentos, 0, 0},
		{"dos, y uno de cada tres no contesta", 2, false, calla(2. / 3), 6, 16},
		{"tres, y uno de cada tres no contesta", 3, false, calla(2. / 3), 1, 6},
		{"cinco, y uno de cada tres no contesta", 5, false, calla(2. / 3), 0, 2},
		{"diez, y uno de cada tres no contesta", 10, false, calla(2. / 3), 0, 1},
		{"tres y su puesto, y uno de cada tres no contesta", 3, true, calla(2. / 3), 1, 7},
		{"cinco y su puesto, y uno de cada tres no contesta", 5, true, calla(2. / 3), 0, 2},
		{"diez y su puesto, y uno de cada tres no contesta", 10, true, calla(2. / 3), 0, 1},
	} {
		n, sin := suyas(800, encargo(), 0, func(r *rand.Rand, v int) (conocida []libro.DePuesto, semana map[common.Address]int64, suya map[common.Address]bool, tarda map[common.Address]float64) {
			buenas, malas := map[common.Address]int64{}, map[common.Address]int64(nil)
			semana, suya, tarda = map[common.Address]int64{}, map[common.Address]bool{}, map[common.Address]float64{}
			for i := range x.conocidos {
				c := cta("buena", v, i)
				buenas[c], tarda[c] = 1000, x.tarda(r)
			}
			for i := range 30 { // la carrera la ha abierto él: los que constan en ella son suyos
				c := cta("suya", v, i)
				semana[c], suya[c] = 1<<40, true
			}
			if x.puesto {
				malas = semana
			}
			return deTodos(buenas, malas), semana, suya, tarda
		})
		t.Logf("%s: dos de los tres son suyos el %.1f %% de las semanas que abre él", x.que, n)
		if n < x.de || n > x.a || sin > 0 {
			t.Errorf("%s: pone la nota el %.1f %% de las semanas que abre, y tenía que ser entre el %.0f y el %.0f; sin nota hay un %.1f %%", x.que, n, x.de, x.a, sin)
		}
	}
}

// El relleno es otro sorteo, con otra suerte. Con la misma, los conocidos a los que no se ha llegado, que son los que han tenido mala suerte, volvían a tenerla: delante de ellos salían las cuentas nuevas, aunque hubieran hecho lo mismo.
func TestElRellenoEsOtroSorteo(t *testing.T) {
	gente, nuevas := map[common.Address]int64{}, 0
	for i := range 60 {
		gente[cta("de siempre", i)] = 1000
	}
	semana := maps.Clone(gente)
	for i := range 60 {
		semana[cta("nueva", i)] = 1000
	}
	const veces = 500
	for i := range veces {
		orden, n, _ := Orden(sha256.Sum256(fmt.Append(nil, "azar", i)), encargo(), juntos(gente), semana)
		for _, c := range orden[n:] {
			if gente[c] == 0 {
				nuevas++
			}
		}
	}
	if x := 100 * float64(nuevas) / (veces * (maxOrden - maxConocidos)); x < 55 || x > 63 { // de las 102 que quedan, 60: el 59 %
		t.Errorf("de los de detrás son nuevas el %.1f %%", x)
	}
}

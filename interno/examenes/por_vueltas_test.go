package examenes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// laDe son las cuentas que enseñaron en la semana de un puesto, todas lo mismo.
func laDe(puesto, cuantas int, hizo int64) libro.DePuesto {
	x := libro.DePuesto{Puesto: puesto, Hizo: map[common.Address]int64{}}
	for i := range cuantas {
		x.Hizo[cta("de la del ", puesto, i)] = hizo
	}
	return x
}

// Trampa: un puesto apunta en su semana a treinta cuentas suyas mil millones de veces lo que hacen los demás en las suyas. En cada vuelta sale una de cada puesto, y suya es una. El orden de los puestos cambia en cada vuelta y en cada examen: a nadie le
// toca siempre delante.
func TestDeCadaPuestoSaleUnaEnCadaVuelta(t *testing.T) {
	var l []libro.DePuesto
	de := map[common.Address]int{}
	for p := 1; p <= tipos.NumPuestos; p++ {
		x := laDe(p, 30, 1000)
		if p == tipos.NumPuestos {
			x = laDe(p, 30, 1<<40)
		}
		for c := range x.Hizo {
			de[c] = p
		}
		l = append(l, x)
	}
	const exam = 400
	primero, igual := map[int]int{}, 0
	for i := range exam {
		e := encargo()
		if i%2 == 1 {
			e = deElla(e, "5")
		}
		orden, n, _ := Orden(sha256.Sum256(fmt.Append(nil, "azar", i)), e, l, nil)
		if quiero := []int{18, 12}[i%2]; len(orden) != quiero || n != quiero {
			t.Fatalf("salen %d, y van por tandas %d", len(orden), n)
		}
		var van []int
		for _, c := range orden {
			van = append(van, de[c])
		}
		una, otra := van[:9], van[9:]
		for que, vuelta := range map[string][]int{"primera": una, "segunda": otra} {
			if x := slices.Compact(slices.Sorted(slices.Values(vuelta))); len(x) != len(vuelta) {
				t.Fatalf("en la %s vuelta salen dos del mismo puesto: %v", que, vuelta)
			}
		}
		if primero[una[0]]++; slices.Equal(una[:len(otra)], otra) {
			igual++
		}
	}
	for p := 1; p <= tipos.NumPuestos; p++ {
		if n := primero[p]; n < exam/9-25 || n > exam/9+25 {
			t.Errorf("la del puesto %d sale la primera %d veces de %d", p, n, exam)
		}
	}
	if igual > 4 { // con tres sitios de la segunda en una de una aspirante, una vez de cada quinientas por azar
		t.Errorf("la segunda vuelta va por el mismo orden que la primera %d veces de %d", igual, exam)
	}
}

// Quien enseñó en la semana de varios puestos sale una vez, y el sitio que deja lo ocupa otra cuenta de esa fila. Si una fila se acaba, siguen las demás.
func TestNadieSaleDosVecesYLasFilasSeAcaban(t *testing.T) {
	gente := laDe(1, 5, 7).Hizo
	gente[cta("nada")] = 0
	for _, x := range []struct {
		que string
		l   []libro.DePuesto
		n   int // cuántas salen
	}{
		{"los mismos cinco en las de los nueve", deTodos(gente, nil), 5},
		{"esos cinco, y el malo con veinte suyas", deTodos(gente, laDe(9, 20, 1).Hizo), 18},
		{"una fila de una y otra de cuarenta", []libro.DePuesto{laDe(1, 1, 7), laDe(2, 40, 7)}, 18},
		{"una sola fila", []libro.DePuesto{laDe(4, 40, 7)}, 18},
		{"ninguna", nil, 0},
		{"dos vacías", []libro.DePuesto{{Puesto: 1}, {Puesto: 2, Hizo: map[common.Address]int64{cta("nada"): 0}}}, 0},
	} {
		for i := range 50 {
			orden, _, _ := Orden(sha256.Sum256(fmt.Append(nil, "azar", i)), encargo(), x.l, nil)
			vistas := map[common.Address]bool{}
			for _, c := range orden {
				if vistas[c] || !slices.ContainsFunc(x.l, func(y libro.DePuesto) bool { return y.Hizo[c] > 0 }) {
					t.Fatalf("%s: %v sale dos veces, o no hizo nada", x.que, c)
				}
				vistas[c] = true
			}
			if len(orden) != x.n {
				t.Fatalf("%s: salen %d, y eran %d", x.que, len(orden), x.n)
			}
			if strings.Contains(x.que, "malo") { // en la primera vuelta salen los cinco, y una suya. Las demás suyas, detrás
				suyas := 0
				for _, c := range orden[:6] {
					if gente[c] == 0 {
						suyas++
					}
				}
				if suyas != 1 {
					t.Fatalf("%s: de las seis primeras son suyas %d", x.que, suyas)
				}
			}
		}
	}
}

// Trampa: abrir siempre desde que nace la red, para que no haya más historia que la suya. En el sitio de cada puesto que falta está la lista, y entra en cada vuelta con probabilidad (52 − semana)/52: al principio, suya es una de cada ocho cuentas; la
// lista pesa cada vez menos, y en la 52 se acaba (libro.Conocida). Si contestan todos, dos de los tres primeros no son suyos casi nunca hasta la 30, y después cada vez más. Lo dice docs/limites.md.
func TestLaListaEntraCadaVezEnMenosVueltas(t *testing.T) {
	lista, suyas := map[common.Address]int64{}, laDe(9, 40, 1<<40)
	for i := range 100 {
		lista[cta("de la lista", i)] = 1000
	}
	l := []libro.DePuesto{suyas}
	for p := 1; p < tipos.NumPuestos; p++ {
		l = append(l, libro.DePuesto{Puesto: p, Lista: true, Hizo: lista})
	}
	for _, x := range []struct {
		semana uint32
		quiero float64    // de cada cien cuentas que salen, cuántas son suyas: una por vuelta, de 1 + 8·(52 − semana)/52
		dos    [2]float64 // de cada cien veces, en cuántas son suyas dos de las tres primeras: entre estas
	}{{7, 12.6, [2]float64{0, 0}}, {20, 16.9, [2]float64{0, 1}}, {30, 22.8, [2]float64{0.4, 5}}, {40, 35.1, [2]float64{15, 28}}, {45, 48.1, [2]float64{43, 60}}, {51, 86.7, [2]float64{95, 100}}, {52, 100, [2]float64{100, 100}}, {90, 100, [2]float64{100, 100}}} {
		e, suya, dos := encargo(), 0, 0
		e.Semana = x.semana
		const veces = 500
		for i := range veces {
			orden, n, _ := Orden(sha256.Sum256(fmt.Append(nil, "azar", i)), e, l, nil)
			if n != 18 {
				t.Fatalf("en la %d salen %d", x.semana, n)
			}
			primeras := 0
			for i, c := range orden {
				if suyas.Hizo[c] > 0 {
					if suya++; i < PorTanda {
						primeras++
					}
				}
			}
			if primeras >= 2 {
				dos++
			}
		}
		if p := 100 * float64(dos) / veces; p < x.dos[0] || p > x.dos[1] {
			t.Errorf("en la %d, dos de las tres primeras son suyas %.1f veces de cada cien, y eran entre %v", x.semana, p, x.dos)
		}
		if p := 100 * float64(suya) / (18 * veces); p < x.quiero*0.95-1 || p > x.quiero*1.05+1 {
			t.Errorf("en la %d son suyas el %.1f %%, y era el %.1f", x.semana, p, x.quiero)
		}
	}
	// Mientras no haya historia, la lista está sola y entra siempre, sea la semana que sea.
	e := encargo()
	e.Semana = 200
	if _, n, _ := Orden(sha256.Sum256([]byte("azar")), e, juntos(lista), nil); n != 18 {
		t.Errorf("sin historia, en la 200 salen %d de la lista", n)
	}
}

// Trampa: quien abre la carrera elige su identificador, con solo tocarle el nombre. Probando unos cientos le salían dos de los tres que examinan en todas las semanas que abría, con un puesto y el 1 % del trabajo de los demás. En el sorteo no entra nada que
// elija él. El nombre de la aspirante, sí: es el sha256 de su fichero, que se presentó antes, y así a cada una la examinan otros.
func TestElegirLaCarreraNoCambiaQuienExamina(t *testing.T) {
	var l []libro.DePuesto
	for p := 1; p <= tipos.NumPuestos; p++ {
		l = append(l, laDe(p, 20, 1000))
	}
	az, hicieron, x := sha256.Sum256([]byte("azar")), laDe(20, 30, 5).Hizo, func(i int) string { return fmt.Sprintf("%x", sha256.Sum256([]byte{byte(i)})) }
	for _, e := range []Encargo{encargo(), deElla(encargo(), "5")} {
		quiero, n, _ := Orden(az, e, l, hicieron)
		for i := range 50 {
			otra := e
			otra.Carrera, otra.Apunte, otra.Huella, otra.Despues = x(i), x(i+50), x(i+100), x(i+150)
			if sale, m, _ := Orden(az, otra, l, hicieron); m != n || !slices.Equal(sale, quiero) {
				t.Fatalf("con otra carrera examinan otros: %v, y eran %v", sale[:3], quiero[:3])
			}
		}
		e.Aspirante = strings.Repeat("6", 64)
		if sale, _, _ := Orden(az, e, l, hicieron); slices.Equal(sale, quiero) {
			t.Error("a dos aspirantes, o a una y a la IA de la red, las examinan los mismos")
		}
	}
}

// pruebas/sorteo2.py se escribió aparte, leyendo el protocolo y con logaritmos de 60 cifras: le tienen que salir las mismas cuentas, por el mismo orden. Un caso está además escrito aquí, por si no hay python3.
func TestElMismoSorteoEnOtroPrograma(t *testing.T) {
	type caso struct {
		Azar      string                      `json:"azar"`
		Semana    uint32                      `json:"semana"`
		Aspirante string                      `json:"aspirante"`
		Filas     map[string]map[string]int64 `json:"filas"`
		Hicieron  map[string]int64            `json:"hicieron"`
	}
	con := func(m map[common.Address]int64) map[string]int64 {
		l := map[string]int64{}
		for c, n := range m {
			l[dir(c)] = n
		}
		return l
	}
	sale := func(az [32]byte, e Encargo, l []libro.DePuesto, hicieron map[common.Address]int64) (caso, string) {
		x := caso{hex.EncodeToString(az[:]), e.Semana, e.Aspirante, map[string]map[string]int64{}, con(hicieron)}
		for _, y := range l {
			nombre := "lista"
			switch {
			case !y.Lista:
				nombre = fmt.Sprint("puesto ", y.Puesto)
			case y.Puesto > 0:
				nombre = fmt.Sprint("lista ", y.Puesto)
			}
			x.Filas[nombre] = con(y.Hizo)
		}
		orden, n, _ := Orden(az, e, l, hicieron)
		dice := []string{fmt.Sprint(n)}
		for _, c := range orden {
			dice = append(dice, dir(c))
		}
		return x, strings.Join(dice, " ")
	}
	// El caso escrito, con las cuentas 0x…a1, a2… y lo que dijo el otro programa.
	de := func(ultimo byte) common.Address { return common.BytesToAddress([]byte{ultimo}) }
	lista := map[common.Address]int64{de(0xc1): 3, de(0xc2): 2, de(0xa2): 1}
	l := []libro.DePuesto{{Puesto: 2, Hizo: map[common.Address]int64{de(0xa1): 100, de(0xa2): 50, de(0xa3): 1}}, {Puesto: 9, Hizo: map[common.Address]int64{de(0xf1): 1 << 40, de(0xf2): 1 << 40, de(0xf3): 1 << 40}},
		{Puesto: 1, Hizo: map[common.Address]int64{de(0xa1): 5, de(0xb1): 70}}}
	for _, p := range []int{3, 4, 5, 6, 7, 8} {
		l = append(l, libro.DePuesto{Puesto: p, Lista: true, Hizo: lista})
	}
	e := encargo()
	e.Semana = 40
	orden, n, _ := Orden(sha256.Sum256([]byte("azar")), e, l, map[common.Address]int64{de(0xf1): 1, de(0xd1): 9, de(0xd2): 9})
	van := ""
	for _, c := range orden {
		van += fmt.Sprintf(" %x", c[19])
	}
	if van != " a2 f2 c1 b1 f1 a1 a3 c2 f3 d2 d1" || n != 9 {
		t.Errorf("salen%s, y por tandas %d", van, n)
	}
	r := rand.New(rand.NewPCG(3, 9))
	var entra bytes.Buffer
	var mios []string
	for i := range 400 {
		e := encargo()
		if e.Semana = uint32(r.IntN(60)); r.IntN(3) == 0 {
			e = deElla(e, "5")
		}
		gente := func() map[common.Address]int64 {
			m, peso := map[common.Address]int64{}, int64(1)<<r.IntN(50)
			for range r.IntN(12) {
				m[cta("alguien", r.IntN(50))] = r.Int64N(peso)
			}
			return m
		}
		lista := gente()
		var l []libro.DePuesto
		if r.IntN(8) == 0 {
			l = juntos(lista)
		} else {
			for p := 1; p <= tipos.NumPuestos; p++ {
				if r.IntN(2) == 0 {
					l = append(l, libro.DePuesto{Puesto: p, Hizo: gente()})
				} else {
					l = append(l, libro.DePuesto{Puesto: p, Lista: true, Hizo: lista})
				}
			}
		}
		x, mio := sale(sha256.Sum256(fmt.Append(nil, "azar", i)), e, l, gente())
		b, err := json.Marshal(x)
		ok(t, err)
		entra.Write(append(b, '\n'))
		mios = append(mios, mio)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no hay python3")
	}
	c := exec.Command(py, "-I", "-B", filepath.Join("..", "..", "pruebas", "sorteo2.py"), "--examen")
	c.Stdin = &entra
	b, err := c.Output()
	ok(t, err)
	d := json.NewDecoder(bytes.NewReader(b))
	for i, mio := range mios {
		var suyo []json.RawMessage
		var orden []string
		ok(t, d.Decode(&suyo))
		ok(t, json.Unmarshal(suyo[0], &orden))
		if dice := strings.Join(append([]string{string(suyo[1])}, orden...), " "); dice != mio {
			t.Fatalf("caso %d: aquí sale %s y en el otro %s", i, mio, dice)
		}
	}
}

package examenes

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// redViva es una red de sesenta personas en la que la gente se va yendo, y uno de los nueve puestos es malo. Cada puesto abre una semana de cada nueve, y en la suya el malo apunta a cinco cuentas que son de él el triple de lo que se suele enseñar entre
// todos. Él no se va nunca, contesta siempre y en el acto. De los demás contesta quien sigue ahí, y a una aspirante solo la mitad de ellos la puede abrir.
type redViva struct {
	seVa    float64 // cada semana, qué parte de la gente lo deja para siempre, y viene otra en su lugar
	trabaja float64 // qué parte de lo que se enseña en las semanas de los demás lo hacen sus cuentas, de verdad
	paran   int     // cuántos de los otros ocho puestos dejan de abrir desde la semana 30
	siempre bool    // desde entonces abre él todas, le toque o no
	dos     bool    // tiene dos de los nueve puestos, y no uno
	calla   bool    // la semana que abre él, si le conviene, sus cuentas conocidas no contestan: así faltan conocidos, y entra el relleno, que es suyo
	cobra   uint32  // lleva la mesa de una aspirante que cobra una de cada tantas semanas, y en esas apunta a sus cuentas toda la historia que tengan: constan en la de cualquier puesto. 0 = nunca
}

func (x redViva) esSuyo(puesto int) bool {
	return puesto == tipos.NumPuestos || x.dos && puesto == tipos.NumPuestos-1
}

// veces son semanas: cuántas se han mirado, en cuántas son del malo dos de los tres exámenes que entran, y cuántas se quedan sin nota. De la IA de la red y de una aspirante.
type veces struct{ semanas, suyas, sin, suyasElla, sinElla int }

func (v veces) deCada100(n int) float64 { return 100 * float64(n) / float64(max(v.semanas, 1)) }

// corre una red 130 semanas y cuenta las de la 40 en adelante: aparte, las que abre él y las que abren los demás.
func (x redViva) corre(t *testing.T, semilla uint64, el, otros *veces) {
	const fin, desde, malo = 130, 40, tipos.NumPuestos
	r := rand.New(rand.NewPCG(semilla, 11))
	type uno struct {
		c      common.Address
		n      int64
		grande bool
	}
	nace := func(w int) uno {
		return uno{cta("p", semilla, w, r.Uint64()), 500 + r.Int64N(1000), r.Float64() < 0.5}
	}
	var l []uno
	for range 60 {
		l = append(l, nace(0))
	}
	suya, seFue, grande := map[common.Address]bool{}, map[common.Address]int{}, map[common.Address]bool{}
	for i := range 5 {
		suya[cta("malo", semilla, i)] = true
	}
	var semanas []map[common.Address]int64
	var abre []int
	for w := range fin + 2 {
		for i := range l {
			if w > 0 && r.Float64() < x.seVa {
				seFue[l[i].c], l[i] = w, nace(w)
			}
			grande[l[i].c] = l[i].grande
		}
		puesto := 1 + w%malo
		if w >= 30 && x.siempre {
			puesto = malo
		} else if w >= 30 {
			puesto = 1 + x.paran + w%(malo-x.paran)
		}
		s, todo, delMalo := map[common.Address]int64{}, int64(0), x.esSuyo(puesto)
		for _, u := range l {
			if r.Float64() < 0.7 { // enseña siete de cada diez semanas
				if s[u.c], todo = u.n, todo+u.n; delMalo {
					s[u.c] = u.n / 20 // casi todo el sitio es para los suyos
				}
			}
		}
		for c := range suya {
			if delMalo {
				s[c] = 3 * todo / 5
			} else if n := int64(x.trabaja * float64(todo) / 5); n > 0 {
				s[c] = n
			}
		}
		semanas, abre = append(semanas, s), append(abre, puesto)
	}
	pagadas := map[uint32]*libro.Resumen{}
	for w := range uint32(fin) {
		h := historiaEn(t, w, pagadas)
		e, conocida := encargo(), h.PorPuestos(nil)
		e.Semana = w
		ella, az := e, sha256.Sum256(fmt.Append(nil, "viva", semilla, w))
		ella.Aspirante = "5"
		tarda := func(c common.Address) float64 {
			if cuando, seha := seFue[c]; suya[c] {
				return 0
			} else if seha && cuando <= int(w)+1 {
				return -1
			}
			return 6
		}
		manda := func(l []common.Address) int {
			n := 0
			for _, c := range l {
				if suya[c] {
					n++
				}
			}
			return n / 2 // de tres, dos
		}
		d, entran := saleLaNota(az, e, conocida, semanas[w], 0, tarda)
		if x.calla && x.esSuyo(abre[w]) && manda(entran) == 0 {
			orden, n, _ := Orden(az, e, conocida, semanas[w])
			if _, callando := saleLaNota(az, e, conocida, semanas[w], 0, func(c common.Address) float64 {
				if suya[c] && slices.Contains(orden[:n], c) {
					return -1
				}
				return tarda(c)
			}); manda(callando) > 0 {
				entran = callando
			}
		}
		d2, entran2 := saleLaNota(az, ella, conocida, semanas[w], 0, func(c common.Address) float64 {
			if !suya[c] && !grande[c] {
				return -1
			}
			return tarda(c)
		})
		pagadas[w] = pagada(w, semanas[w], d >= 0)
		pagadas[w].Ensenado.Puesto = abre[w]
		if x.cobra > 0 && w%x.cobra == 0 {
			todo := map[common.Address]int64{}
			for c := range suya {
				todo[c] = 1 << 60
			}
			pagadas[w].Aspirante = &libro.PagoAspirante{}
			for c, n := range h.Respaldo(todo) {
				pagadas[w].Aspirante.Cuentas = append(pagadas[w].Aspirante.Cuentas, libro.Ensena{Cuenta: c, Unidades: n})
			}
		}
		if w < desde {
			continue
		}
		v := otros
		if x.esSuyo(abre[w]) {
			v = el
		}
		si := func(no bool) int {
			if no {
				return 1
			}
			return 0
		}
		v.semanas, v.suyas, v.sin = v.semanas+1, v.suyas+manda(entran), v.sin+si(d < 0)
		v.suyasElla, v.sinElla = v.suyasElla+manda(entran2), v.sinElla+si(d2 < 0)
	}
}

// Trampa: quedarse cuando los demás se van. Con el sorteo por el peso de cada uno, lo que pesaba quien ya no está se repartía entre los que contestan, y él contesta siempre: con el 15 % del peso eran suyos dos de los tres en 12, 31 y 75 de cada cien
// semanas que abría él, según se fuera el 4, el 10 o el 20 % de la gente cada semana. Saliendo una cuenta de cada puesto en cada vuelta, y entrando una de cada puesto en la nota, la semana que abre otro no le pasa nunca, y la que abre él, solo si de los
// demás puestos no contesta nadie: entonces entra el relleno, que es suyo. Si sus cuentas enseñan además de verdad en las semanas de los demás, está también en las otras filas; y con dos puestos entran dos suyas. Lo mismo si lleva la mesa de la aspirante que cobra. Lo que no pasa es que falte la nota.
//
// De aquí salen los números de docs/limites.md, con más redes: «REDES=100 go test -tags pruebas -v -run CuantoPuedeUnPuestoMalo ./interno/examenes». Si cambian, hay que cambiarlos allí.
func TestCuantoPuedeUnPuestoMaloSiLaGenteSeVa(t *testing.T) {
	redes := 10
	if n, err := strconv.Atoi(os.Getenv("REDES")); err == nil && n > 0 {
		redes = n
	}
	for _, x := range []struct {
		que   string
		r     redViva
		menos float64    // de cada cien semanas que abre él, en cuántas son suyos dos de los tres: al menos estas
		mas   [2]float64 // y como mucho estas; y de las que abren los demás
		ella  [2]float64 // lo mismo, los de una aspirante
	}{
		{"no se va nadie", redViva{}, 0, [2]float64{0, 0}, [2]float64{4, 0}},
		{"se va el 4 % cada semana", redViva{seVa: 0.04}, 0, [2]float64{1, 0}, [2]float64{20, 0}},
		{"se va el 10 %", redViva{seVa: 0.10}, 0, [2]float64{4, 0}, [2]float64{50, 0}},
		{"se va el 20 %", redViva{seVa: 0.20}, 8, [2]float64{38, 0}, [2]float64{48, 0}},
		{"se va el 10 %, y calla cuando le conviene", redViva{seVa: 0.10, calla: true}, 0, [2]float64{3, 0}, [2]float64{50, 0}},
		{"se va el 20 %, y calla cuando le conviene", redViva{seVa: 0.20, calla: true}, 8, [2]float64{38, 0}, [2]float64{48, 0}},
		{"no se va nadie, y hace el 5 % del trabajo de los demás", redViva{trabaja: 0.05}, 0, [2]float64{8, 6}, [2]float64{24, 18}},
		{"se va el 4 %, y hace el 5 %", redViva{seVa: 0.04, trabaja: 0.05}, 2, [2]float64{14, 12}, [2]float64{36, 28}},
		{"se va el 10 %, y hace el 5 %", redViva{seVa: 0.10, trabaja: 0.05}, 10, [2]float64{42, 30}, [2]float64{74, 44}},
		{"se va el 20 %, y hace el 5 %", redViva{seVa: 0.20, trabaja: 0.05}, 25, [2]float64{68, 58}, [2]float64{74, 50}},
		{"se va el 4 %, y cuatro puestos dejan de abrir", redViva{seVa: 0.04, paran: 4}, 0, [2]float64{1, 0}, [2]float64{38, 0}},
		{"se va el 4 %, y abre él siempre", redViva{seVa: 0.04, siempre: true}, 30, [2]float64{65, 0}, [2]float64{80, 0}}, // al año caducan las de los demás, y desde ahí todas las notas son suyas: abre desde la 30 y se mira hasta la 130
		{"tiene dos puestos, y no se va nadie", redViva{dos: true}, 4, [2]float64{16, 12}, [2]float64{45, 42}},
		{"tiene dos puestos, y se va el 4 %", redViva{seVa: 0.04, dos: true}, 14, [2]float64{32, 28}, [2]float64{70, 66}},
		{"tiene dos puestos, y se va el 10 %", redViva{seVa: 0.10, dos: true}, 45, [2]float64{74, 70}, [2]float64{96, 94}},
		{"su aspirante cobra una de cada cuatro, y se va el 4 %", redViva{seVa: 0.04, cobra: 4}, 1, [2]float64{14, 12}, [2]float64{36, 32}},
		{"su aspirante cobra una de cada dos, y se va el 4 %", redViva{seVa: 0.04, cobra: 2}, 8, [2]float64{30, 27}, [2]float64{58, 54}},
		{"su aspirante cobra siempre, y se va el 4 %", redViva{seVa: 0.04, cobra: 1}, 45, [2]float64{82, 82}, [2]float64{96, 96}},
	} {
		var el, otros veces
		for i := range uint64(redes) {
			x.r.corre(t, i, &el, &otros)
		}
		red, ella := [2]float64{el.deCada100(el.suyas), otros.deCada100(otros.suyas)}, [2]float64{el.deCada100(el.suyasElla), otros.deCada100(otros.suyasElla)}
		t.Logf("%-56s dos de los tres son suyos en %4.1f de cada cien semanas que abre él (%d) y %4.1f de las que abren los demás (%d); sin nota, %d. De una aspirante que puede abrir la mitad, %4.1f y %4.1f, y sin nota %4.1f", x.que+":",
			red[0], el.semanas, red[1], otros.semanas, el.sin+otros.sin, ella[0], ella[1], 100*float64(el.sinElla+otros.sinElla)/float64(el.semanas+otros.semanas))
		if el.sin+otros.sin > 0 {
			t.Errorf("%s: %d semanas sin nota", x.que, el.sin+otros.sin)
		}
		if red[0] < x.menos || red[0] > x.mas[0] || red[1] > x.mas[1] || ella[0] > x.ella[0] || ella[1] > x.ella[1] {
			t.Errorf("%s: %.1f y %.1f; de la aspirante, %.1f y %.1f. Si ya no es así, hay que cambiar docs/limites.md", x.que, red[0], red[1], ella[0], ella[1])
		}
	}
}

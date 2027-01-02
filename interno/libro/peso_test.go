package libro_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"

	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
)

// Cuánto pesa quien hace trampas con los puestos que tiene, en miles de semanas inventadas y con la cuenta de verdad. De aquí salen los números de docs/limites.md, con más redes: «REDES=300 go test -tags pruebas -v -run CuantoPesaQuien
// ./interno/libro». Si cambian, hay que cambiarlos allí.

// cuantasRedes son las que se inventan, o las que diga REDES.
func cuantasRedes(n int) int {
	if x, err := strconv.Atoi(os.Getenv("REDES")); err == nil && x > 0 {
		return x
	}
	if testing.Short() {
		return max(n/4, 1)
	}
	return n
}

// redInventada es una red de treinta personas que enseñan dos de cada tres semanas, cada una lo que le parece. Cada semana abre la carrera uno de los puestos que llevan mesa, al azar.
type redInventada struct {
	llevan, suyos int     // cuántos puestos llevan mesa, y cuántos de ellos son de quien hace trampas
	desde         int     // en qué semana empieza a hacerlas
	siempre       bool    // abre él todas, le toque o no. Nadie lo mira
	impide        bool    // en las de los demás abre otra, y se quedan sin nota
	veces         float64 // cuántas veces una normal apunta en la suya a una cuenta que es suya. En ella no da trabajo a nadie más
	cobra         int     // la aspirante que lleva él cobra una de cada tantas semanas, y en ella sus cuentas de antes conservan lo que tengan. Entonces estrena una en cada semana que abre, para que se sume. 0 = nunca
	lista         bool    // la red nace con una lista de quienes enseñaban en el ensayo, todos honrados
	seVan         int     // de cada cien personas, cuántas lo dejan cada semana. Llega otra en su lugar
	cebo          int     // de las semanas en las que va el primero, una de cada tantas abre la suya; en las demás pone un cebo, y toma y llena la del segundo. 0 = nunca
	constaDelOtro bool    // y esa consta como del segundo, como pasaba antes; si no, de ninguno
}

const unaPersona = 1_000_000

// corre da la parte de la gente conocida que es suya cada semana, desde la primera en que hay historia. Y la parte de la que sigue ahí, que es la que puede contestar: las cuentas de él siguen siempre.
func (x redInventada) corre(t *testing.T, semilla uint64, semanas int) (partes, siguen []float64) {
	t.Helper()
	z := rand.New(rand.NewPCG(semilla, 2027))
	gente, suyas := make([]common.Address, 30), []common.Address{d(0xf1)}
	nueva := 0x100000
	lista := map[common.Address]int64{}
	for i := range gente {
		gente[i] = d(1 + i)
		if x.lista {
			lista[gente[i]] = 1000
		}
	}
	var l []*libro.Resumen
	var todo []int64 // lo que se enseñó en las que tuvieron nota
	vaPrimero := 0   // en cuántas ha ido el primero
	for e := range semanas {
		h := historiaDe(t, e, l)
		conocida := h.Conocida(lista)
		if h != nil {
			quedan := maps.Clone(conocida)
			maps.DeleteFunc(quedan, func(c common.Address, _ int64) bool { return !slices.Contains(gente, c) && !slices.Contains(suyas, c) })
			partes, siguen = append(partes, parte(conocida, suyas...)), append(siguen, parte(quedan, suyas...))
		}
		malo := e >= x.desde
		abreLa := 1 + z.IntN(x.llevan) // los suyos son los primeros
		if malo && x.siempre {
			abreLa = 1 + z.IntN(x.suyos)
		}
		m, x2 := fichas{}, fichas(nil)
		for i, c := range gente {
			if x.seVan > 0 && z.IntN(100) < x.seVan {
				c, nueva = d(nueva), nueva+1
				gente[i] = c
			}
			if z.IntN(100) < 65 {
				m[c] = unaPersona/2 + z.Int64N(unaPersona)
			}
		}
		es := malo && abreLa <= x.suyos
		if es {
			n := int64(unaPersona)
			if k := min(len(todo), 8); k > 0 {
				ult := slices.Sorted(slices.Values(todo[len(todo)-k:]))
				n = ult[k/2]
			}
			if x.cobra > 0 {
				suyas = append(suyas, d(0x1000+e))
			}
			m = fichas{suyas[len(suyas)-1]: max(1, int64(min(x.veces*float64(n), 1<<50)))}
		}
		if malo && x.cobra > 0 && e%x.cobra == 0 {
			x2 = fichas{}
			for _, c := range suyas {
				x2[c] = 1 << 60
			}
			x2 = h.Respaldo(x2)
		}
		if es {
			if vaPrimero++; x.cebo > 0 && vaPrimero%x.cebo != 0 {
				if abreLa = 0; x.constaDelOtro {
					abreLa = x.suyos + 1 + z.IntN(x.llevan-x.suyos)
				}
			}
		}
		r := abre(abreLa, pagaron(m, 1, x2))
		if malo && x.impide && !es {
			r = sinNota(r)
		} else {
			s := int64(0)
			for _, n := range r.LoQueEnseno() {
				s += n
			}
			todo = append(todo, s)
		}
		l = append(l, r)
	}
	return partes, siguen
}

// mide corre varias redes iguales y junta lo de las semanas que cuentan: desde que puede verse lo que hace.
func (x redInventada) mide(t *testing.T, redes, semanas int) (media, mayor, masDeLaMitad float64) {
	t.Helper()
	n, suma, pasan := 0, 0.0, 0
	for i := range redes {
		p, _ := x.corre(t, uint64(1+i), semanas)
		for _, y := range p[max(0, len(p)-(semanas-x.desde-7)):] {
			if n, suma, mayor = n+1, suma+y, max(mayor, y); y > .5 {
				pasan++
			}
		}
	}
	return suma / float64(n), mayor, float64(pasan) / float64(n)
}

// Con uno de los nueve, tiene alrededor del 15 % del peso y nunca más de la mitad. Con dos, el doble. Con tres se acerca a la mitad. Con la mitad justa de los que llevan mesa, alrededor del 60 %; cuando la normal era la mayor de las dos del medio, más
// del 90 %. Con más de la mitad lo normal es lo suyo, y se queda con casi todo. Si además fueran suyas todas las semanas, o solo tuvieran nota las suyas, medio año después sigue casi igual. Al año y poco caducan las de los demás, y todo es suyo.
func TestCuantoPesaQuienHaceTrampas(t *testing.T) {
	redes := cuantasRedes(6)
	for _, y := range []struct {
		suyos, llevan       int
		menos, mas, aLoSumo float64
	}{{1, 9, .12, .18, .25}, {2, 9, .25, .34, .5}, {3, 9, .38, .48, .7}, {1, 5, .24, .30, .5}, {1, 3, .40, .48, .6}, {1, 2, .50, .65, .75}, {2, 4, .50, .65, .75}, {4, 8, .50, .65, 1}, {4, 9, .38, .62, 1}, {5, 9, .6, 1, 1}} { // con cuatro, basta con que a uno de los demás no le toque abrir en un año
		for _, que := range []string{"espera su turno", "sin límite de trabajo inventado", "abre siempre", "impide la nota en las de los demás"} {
			x := redInventada{llevan: y.llevan, suyos: y.suyos, desde: 60, veces: 1.5, siempre: que == "abre siempre", impide: que == "impide la nota en las de los demás"}
			if que == "sin límite de trabajo inventado" {
				x.veces = 1e6
			}
			semanas, menos := 190, y.menos
			if x.siempre || x.impide {
				if 2*y.suyos >= y.llevan { // le basta con que caduque una de los demás, y lo normal ya es lo suyo
					continue
				}
				semanas, menos = x.desde+7+26, 0 // al principio aún no ha abierto ninguna
				if p, _ := x.corre(t, 1, x.desde+70); p[len(p)-1] < .999 {
					t.Errorf("%d de %d, %s: a las 70 semanas tiene el %.3f. Si ya no es así, hay que cambiar docs/limites.md", y.suyos, y.llevan, que, p[len(p)-1])
				}
			}
			media, mayor, mitad := x.mide(t, redes, semanas)
			t.Logf("%d de %d que llevan mesa, %-36s %4.1f %% de media · lo más, %4.1f %% · más de la mitad, %4.1f %% de las semanas", y.suyos, y.llevan, que+":", 100*media, 100*mayor, 100*mitad)
			if media < menos || media > y.mas || mayor > y.aLoSumo {
				t.Errorf("%d de %d, %s: %.3f de media y hasta %.3f", y.suyos, y.llevan, que, media, mayor)
			}
		}
	}
}

// Ataque: la semana en que va el primero no abre la suya. Pone de cebo una que no da trabajo a nadie, los servidores dejan la del segundo por ella, y él la toma y la llena. Constaba como del segundo, y se quedaba con su parte del peso y con la del otro. Ahora
// no es de nadie (Comienzos.deQuienEs, en interno/asiento), y le sale peor que abrir la suya.
func TestPonerUnCeboNoDaMasPeso(t *testing.T) {
	redes := cuantasRedes(8)
	for _, llevan := range []int{9, 5, 3} {
		mide := func(x redInventada) float64 {
			x.llevan, x.suyos, x.desde, x.veces = llevan, 1, 60, 1.5
			media, mayor, _ := x.mide(t, redes, 190)
			t.Logf("llevan mesa %d, cebo %d, consta del otro %-5v: %4.1f %% de media · lo más, %4.1f %%", llevan, x.cebo, x.constaDelOtro, 100*media, 100*mayor)
			return media
		}
		sin := mide(redInventada{})
		for _, cada := range []int{2, 4} {
			if con := mide(redInventada{cebo: cada}); con > sin+.005 {
				t.Errorf("llevan mesa %d: con cebo tiene el %.1f %% y sin él el %.1f %%", llevan, 100*con, 100*sin)
			}
		}
		if antes := mide(redInventada{cebo: 2, constaDelOtro: true}); antes < sin+.03 {
			t.Errorf("la prueba no enseña lo que pasaba antes: %.1f %% y %.1f %%", 100*antes, 100*sin)
		}
	}
}

// En una red recién nacida, quien abre todas las semanas desde la primera no deja que los demás lleguen a tener ninguna. Con la lista con la que nace empieza con una parte de nueve y se queda por ahí medio año, apunte muchísimo o casi nada; sin
// ella, todo sería suyo desde el principio. Pero la lista se acaba, y si en un año no ha abierto nadie más, todo es suyo: lo dice docs/limites.md.
func TestCuantoPesaQuienHaceTrampasEnUnaRecienNacida(t *testing.T) {
	redes := cuantasRedes(40)
	en := []int{7, 8, 9, 10, 12, 16, 20, 30, 40, 50, 52, 60}
	sale := map[string]map[int]float64{}
	siempre, casiNada, dos, espera, sinLista := "abre siempre", "abre siempre, casi vacías", "dos, y abren siempre", "espera su turno", "abre siempre, y no hay lista"
	for que, x := range map[string]redInventada{
		siempre:  {llevan: 9, suyos: 1, siempre: true, veces: 1e6, lista: true},
		casiNada: {llevan: 9, suyos: 1, siempre: true, lista: true},
		dos:      {llevan: 9, suyos: 2, siempre: true, veces: 1e6, lista: true},
		espera:   {llevan: 9, suyos: 1, veces: 1e6, lista: true},
		sinLista: {llevan: 9, suyos: 1, siempre: true, veces: 1e6},
	} {
		sale[que] = map[int]float64{}
		for i := range redes {
			p, _ := x.corre(t, uint64(1+i), 61)
			for _, e := range en {
				if k := e - (61 - len(p)); k >= 0 { // hay historia desde la 7
					sale[que][e] += p[k] / float64(redes)
				}
			}
		}
	}
	for _, que := range []string{siempre, casiNada, dos, espera, sinLista} {
		s := ""
		for _, e := range en {
			s += fmt.Sprintf(" la %d, %.0f %%;", e, 100*sale[que][e])
		}
		t.Logf("%-29s%s", que+":", s)
	}
	for e := 7; e <= 20; e++ {
		if p, hay := sale[siempre][e]; hay && (p < .10 || p > .18) {
			t.Errorf("abriendo siempre, en la %d tiene el %.1f %%", e, 100*p)
		}
		if p := sale[casiNada][e]; p > .18 {
			t.Errorf("abriendo siempre y sin apuntar casi nada, en la %d tiene el %.1f %%", e, 100*p)
		}
	}
	if p := sale[sinLista][7]; p < .999 {
		t.Errorf("sin lista, en la 7 tiene el %.1f %%", 100*p)
	}
	if a, b := sale[siempre][50], sale[siempre][52]; a < .5 || b < .999 {
		t.Errorf("cuando se acaba la lista tiene el %.1f y el %.1f %%: si ya no es así, hay que cambiar docs/limites.md", 100*a, 100*b)
	}
}

// La gente de las semanas de los demás se va yendo, y las cuentas de quien hace trampas siguen siempre. De la que sigue ahí, que es la que puede contestar un examen, tiene más de lo que dice el peso. Y si fueran suyas todas las semanas, los otros
// puestos no estrenan ninguna y quien llega nuevo no es nunca conocido: al año y poco, todo es suyo. Antes eran quince semanas. Lo cierra que abran los demás: qué carrera vale lo dice el orden de cada semana. Lo dice docs/limites.md.
func TestCuantoPesaQuienHaceTrampasSiLaGenteSeVa(t *testing.T) {
	redes, desde := cuantasRedes(12), 60
	en := []int{20, 33, 59, 104} // semanas después de empezar
	for _, y := range []struct {
		seVan      int
		siempre    bool
		menos, mas float64 // a las 104
		mitadAntes int     // cuándo ha pasado ya de la mitad; 0 = nunca
	}{{0, false, .12, .19, 0}, {2, false, .15, .27, 0}, {4, false, .18, .36, 0}, {0, true, .999, 1.001, 59}, {2, true, .999, 1.001, 59}, {4, true, .999, 1.001, 59}} {
		sale := map[int]float64{}
		for i := range redes {
			_, p := redInventada{llevan: 9, suyos: 1, desde: desde, siempre: y.siempre, veces: 1e6, seVan: y.seVan}.corre(t, uint64(1+i), desde+105)
			for _, k := range en {
				sale[k] += p[desde+k-7] / float64(redes)
			}
		}
		t.Logf("se va el %d %% cada semana, abre siempre %-5v: de la gente conocida que sigue tiene el %2.0f %% a las %d semanas, el %2.0f %% a las %d, el %2.0f %% a las %d y el %2.0f %% a las %d", y.seVan, y.siempre, 100*sale[20], 20, 100*sale[33], 33, 100*sale[59], 59, 100*sale[104], 104)
		if p := sale[104]; p < y.menos || p > y.mas || y.mitadAntes > 0 && sale[y.mitadAntes] < .5 {
			t.Errorf("se va el %d %%, abre siempre %v: %v. Si ya no es así, hay que cambiar docs/limites.md", y.seVan, y.siempre, sale)
		}
	}
}

// Lo que se pone por la aspirante que cobra no se recorta, y además sube la normal. Si la lleva él y cobra muchas semanas, sus cuentas conservan ahí lo que tuvieran sin trabajar, y lo de cada semana que abre se suma: cobrando siempre, en dos años
// y medio llega a cuatro quintos del peso. Lo difícil es que cobre, porque cada vez se paga solo lo que no se había pagado ya (YaPagado). Esto no lo tapa nada, y lo dice docs/limites.md.
func TestCuantoPesaQuienLlevaLaAspiranteQueCobra(t *testing.T) {
	redes := cuantasRedes(8)
	for _, y := range []struct {
		cobra              int // una de cada tantas semanas
		menos, mas, llegan float64
	}{{4, .15, .24, .40}, {2, .20, .32, .60}, {1, .38, .56, .95}} {
		media, mayor, mitad := redInventada{llevan: 9, suyos: 1, desde: 60, veces: 1e6, cobra: y.cobra}.mide(t, redes, 190)
		t.Logf("cobra una de cada %d: %4.1f %% de media en dos años y medio · lo más, %4.1f %% · más de la mitad, %4.1f %% de las semanas", y.cobra, 100*media, 100*mayor, 100*mitad)
		if media < y.menos || media > y.mas || mayor > y.llegan {
			t.Errorf("si cobra una de cada %d: %.3f de media y hasta %.3f. Si ya no es así, hay que cambiar docs/limites.md", y.cobra, media, mayor)
		}
	}
}

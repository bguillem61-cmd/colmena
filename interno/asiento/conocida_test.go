package asiento

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// La gente conocida (libro.Conocida) decide qué carrera se examina cuando hay varias. Cuánto se paga, y a quién, no cambia.

// naceCon hace que la red nazca con esa lista: nombres de alumnos, con sus puntos.
func (x *aula) naceCon(quienes map[string]int64) {
	x.t.Helper()
	l := map[string]int64{}
	for n, p := range quienes {
		l[sobre.Dir(x.dir(n))] = p
	}
	b, err := libro.EscribirInicial(l)
	if err != nil {
		x.t.Fatal(err)
	}
	x.r.Reglas.Red.Historia = sobre.ID(b)
	if err := x.r.Reglas.Empezar(b); err != nil {
		x.t.Fatal(err)
	}
}

// enOtroOrden le dice a cada puesto las mismas mesas, empezando por otra.
func (x *aula) enOtroOrden(us ...string) {
	for i := range x.mesas {
		x.mesas[i] = slices.Concat(us[i%len(us):], us[:i%len(us)])
	}
}

// Las primeras semanas no ha cobrado nadie por enseñar, y ganaba la carrera con más trabajo «comprobado», aunque se lo diera por bueno una persona a sus cinco cuentas. Visto con máquinas de verdad: los nueve puestos pidieron examinar la de
// la desconocida.
func TestLasPrimerasSemanasSeExaminaDondeEstaLaGenteDeLaLista(t *testing.T) {
	inventa := func(mas map[string]int) map[string]int {
		l := map[string]int{"suya 1": 100_000, "suya 2": 100_000, "suya 3": 100_000}
		maps.Copy(l, mas)
		return l
	}
	lista := map[string]int64{"p": 1000, "q": 1000, "tramposa": 1500, "no viene": 9000}
	for _, y := range []struct {
		que            string
		buena, ladrona map[string]int
		va             string
	}{
		{"una desconocida", map[string]int{"p": 100, "nuevo": 100}, inventa(nil), "buena"},
		{"una cuenta suya está en la lista, pero en la buena hay más", map[string]int{"p": 100, "q": 100}, inventa(map[string]int{"tramposa": 100_000}), "buena"},
		{"los de la buena pasaron un rato por la de ella", map[string]int{"p": 100, "q": 100}, inventa(map[string]int{"tramposa": 100_000, "p": 5, "q": 5}), "buena"},
		{"ella sola enseñaba más que quien está en la buena", map[string]int{"p": 100, "nuevo": 100}, inventa(map[string]int{"tramposa": 1}), "ladrona"},
		{"en la buena no hay nadie de la lista", map[string]int{"nuevo": 100, "otro nuevo": 100}, inventa(nil), "ladrona"},
	} {
		ia := falsa.IA("la que aspira")
		var x *aula
		x = nuevaAula(t, func(p *perfil.Perfil) { p.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ia))
		x.naceCon(lista)
		_, u := x.carrera("de la red", x.r.Puestos[0], 0, 100)
		b, ub := x.ponen(ia, "buena", 0, y.buena)
		l, ul := x.ponen(ia, "ladrona", 0, y.ladrona)
		x.enOtroOrden(u, ub, ul)
		hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		quiero := map[string]string{"buena": b.ID, "ladrona": l.ID}[y.va]
		for i, a := range x.as {
			a.pasoEnsenar(t.Context())
			a.ParaExaminarAspirantes(t.Context(), 0, hora)
			a.pasoAspirantes(t.Context())
			s, err := a.ParaExaminarAspirantes(t.Context(), 0, hora)
			if err != nil || len(s) != 1 || s[0].Carrera != quiero {
				t.Errorf("%s: el puesto %d examina %+v, y era la %s (%v)", y.que, i+1, s, y.va, err)
			} else if s[0].Respaldo != 0 {
				t.Errorf("%s: el respaldo va en la nota, y con él se paga: las primeras semanas es cero, y pone %d", y.que, s[0].Respaldo)
			}
		}
	}
}

// Con dos carreras de la IA de la red que se podrían pagar, los nueve dicen que lo decida una persona, enseñe quien enseñe en cada una: a la que se examina le ponen la nota los que enseñan en ella. Un día se eligió sola la que tenía más de la mitad
// de la gente conocida, y bastaba una cuenta con mucho peso, o abrir las dos y que otro puesto abriera una tercera, para que el tramposo se pusiera la nota.
func TestConDosCarrerasDeLaRedDecideUnaPersona(t *testing.T) {
	ctx := context.Background()
	hacen := func(x *aula, n int, quien ...string) (l []falsa.Aporte) {
		for i, q := range quien {
			l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: n, Por: x.alumno(quien[(i+1)%len(quien)])})
		}
		return l
	}
	de := func(x *aula, nombre string, puesto int, cuando float64, n int, quien ...string) *falsa.Carrera {
		c := falsa.Nueva(t.TempDir(), nombre, x.r.Puestos[puesto], "")
		c.Paso(x.ms(0, cuando), false, hacen(x, n, quien...))
		return c
	}
	entera := func(x *aula) *falsa.Carrera { // dura toda la semana y acaba a su hora, un rato antes que ella
		c := de(x, "la buena", 2, 0.1, 100, "a", "b", "c", "nuevo")
		for _, cuando := range []float64{0.4, 0.7} {
			c.Paso(x.ms(0, cuando), false, hacen(x, 100, "a", "b", "c", "nuevo"))
		}
		c.Paso(x.ms(0, 0.98), true, hacen(x, 100, "a", "b", "c", "nuevo"))
		return c
	}
	cuatro := map[string]int64{"a": 1000, "b": 1000, "c": 1000, "el malo": 1000}
	for _, y := range []struct {
		que   string
		lista map[string]int64
		hace  func(x *aula) []*falsa.Carrera
	}{
		{"casi todos están en la buena", cuatro, func(x *aula) []*falsa.Carrera {
			return []*falsa.Carrera{de(x, "la buena", 2, 0.3, 100, "a", "b", "c", "nuevo"), de(x, "la mala", 8, 0.05, 5000, "el malo", "suya 1", "suya 2")}
		}},
		{"una sola cuenta conocida con más de la mitad del peso, y en la buena, gente nueva", map[string]int64{"el malo": 1001, "no viene": 1000}, func(x *aula) []*falsa.Carrera {
			return []*falsa.Carrera{de(x, "la buena", 2, 0.3, 100, "n1", "n2", "n3"), de(x, "la mala", 8, 0.05, 5000, "el malo", "suya 1", "suya 2")}
		}},
		{"el puesto que abrió la buena abre otra con cuentas suyas", cuatro, func(x *aula) []*falsa.Carrera {
			return []*falsa.Carrera{de(x, "la buena", 8, 0.3, 100, "a", "b", "c", "nuevo"), de(x, "la mala", 8, 0.05, 5000, "suya 3", "suya 1", "suya 2")}
		}},
		{"lo mismo, y otro puesto abre una tercera", cuatro, func(x *aula) []*falsa.Carrera {
			return []*falsa.Carrera{de(x, "la buena", 8, 0.3, 100, "a", "b", "c", "nuevo"), de(x, "la mala", 8, 0.05, 5000, "suya 3", "suya 1", "suya 2"), de(x, "la de otro", 4, 0.2, 50, "n4", "n5", "n6")}
		}},
		{"la buena acaba a su hora, y en el hueco que queda hasta el fin de la semana otro abre la que la sigue", cuatro, func(x *aula) []*falsa.Carrera {
			c := entera(x)
			d := c.Tras(t.TempDir(), "la mala", x.r.Puestos[8], 4)
			d.Paso(x.ms(0, 0.985), false, hacen(x, 50000, "suya 3", "suya 1", "suya 2"))
			d.Paso(x.ms(0, 0.995), false, hacen(x, 50000, "suya 3", "suya 1", "suya 2"))
			return []*falsa.Carrera{c, d}
		}},
		{"lo mismo, con otra suya en medio", cuatro, func(x *aula) []*falsa.Carrera {
			c := entera(x)
			d := c.Tras(t.TempDir(), "la mala", x.r.Puestos[8], 4)
			d.Paso(x.ms(0, 0.985), false, hacen(x, 5000, "suya 3", "suya 1", "suya 2"))
			e := d.Tras(t.TempDir(), "la otra mala", x.r.Puestos[8], 1)
			e.Paso(x.ms(0, 0.995), false, hacen(x, 50000, "suya 3", "suya 1", "suya 2"))
			return []*falsa.Carrera{c, d, e}
		}},
		{"lo mismo, y la de la semana siguiente ya ha empezado", cuatro, func(x *aula) []*falsa.Carrera {
			c := entera(x)
			d := c.Tras(t.TempDir(), "la mala", x.r.Puestos[8], 4)
			d.Paso(x.ms(0, 0.985), false, hacen(x, 50000, "suya 3", "suya 1", "suya 2"))
			e := c.Tras(t.TempDir(), "la de la semana siguiente", x.r.Puestos[3], 4)
			e.Paso(x.ms(0, 0.99), false, hacen(x, 100, "a", "b", "c"))
			e.Paso(x.ms(1, 0.01), false, hacen(x, 100, "a", "b", "c"))
			return []*falsa.Carrera{c, d, e}
		}},
	} {
		x := nuevaAula(t, nil)
		x.naceCon(y.lista)
		var us []string
		for _, c := range y.hace(x) {
			s := httptest.NewServer(c)
			t.Cleanup(s.Close)
			us = append(us, s.URL)
		}
		x.enOtroOrden(us...)
		hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		for i, a := range x.as {
			a.pasoEnsenar(ctx)
			var dos *DosCarreras
			if e, err := a.ParaExaminar(ctx, 0, hora); e != nil || !errors.As(err, &dos) {
				t.Errorf("%s: el puesto %d elige él solo %+v (%v)", y.que, i+1, e, err)
			}
		}
	}
}

// Con poca gente, una carrera puede cerrar tantos pasos antes de que empiece su semana como dentro: se abre en el último rato de la anterior. Si llega a su final, la que otro abra detrás tampoco sale sola.
func TestConPocosPasosTambienDecideUnaPersona(t *testing.T) {
	ctx := context.Background()
	hacen := func(x *aula, n int, quien ...string) (l []falsa.Aporte) {
		for i, q := range quien {
			l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: n, Por: x.alumno(quien[(i+1)%len(quien)])})
		}
		return l
	}
	for _, antes := range [][]float64{nil, {0.982}, {0.982, 0.986}, {0.982, 0.986, 0.99}, {0.955, 0.965, 0.975}} { // la última, antes de que acabe la carrera de esa semana: también es ya de la siguiente
		x := nuevaAula(t, nil)
		x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000})
		c := falsa.Nueva(t.TempDir(), "la buena", x.r.Puestos[2], "")
		for _, f := range antes {
			c.Paso(x.ms(0, f), false, hacen(x, 100, "a", "b", "c"))
		}
		c.Paso(x.ms(1, 0.5), false, hacen(x, 100, "a", "b", "c"))
		c.Paso(x.ms(1, 0.98), true, hacen(x, 100, "a", "b", "c"))
		d := c.Tras(t.TempDir(), "la del puesto malo", x.r.Puestos[8], len(antes)+2)
		d.Paso(x.ms(1, 0.99), false, hacen(x, 50000, "suya 1", "suya 2", "suya 3"))
		var us []string
		for _, y := range []*falsa.Carrera{c, d} {
			s := httptest.NewServer(y)
			t.Cleanup(s.Close)
			us = append(us, s.URL)
		}
		x.enOtroOrden(us...)
		hora := x.r.Reglas.FinEpoca(1) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		for i, a := range x.as {
			a.pasoEnsenar(ctx)
			var dos *DosCarreras
			if e, err := a.ParaExaminar(ctx, 1, hora); e != nil || !errors.As(err, &dos) {
				t.Errorf("%d pasos antes de su semana y 2 dentro: el puesto %d elige él solo %+v (%v)", len(antes), i+1, e, err)
			}
		}
	}
}

// Lo que pasa en una red sana sigue saliendo solo: una carrera que acaba a su hora, la de la semana siguiente que empieza un poco antes, una mesa que cae a mitad y otra que la sigue, y la de la semana de antes que cierra tarde su último paso.
func TestEnUnaSemanaNormalLaNotaSaleSola(t *testing.T) {
	ctx := context.Background()
	hacen := func(x *aula, n int, quien ...string) (l []falsa.Aporte) {
		for i, q := range quien {
			l = append(l, falsa.Aporte{Quien: x.alumno(q), Fichas: n, Por: x.alumno(quien[(i+1)%len(quien)])})
		}
		return l
	}
	seguida := func(x *aula, c *falsa.Carrera, e uint32, acaba bool, n int, cuando ...float64) *falsa.Carrera {
		for i, q := range cuando {
			c.Paso(x.ms(e, q), acaba && i == len(cuando)-1, hacen(x, n, "a", "b", "c"))
		}
		return c
	}
	for _, y := range []struct {
		que   string
		epoca uint32
		hace  func(x *aula) (hay []*falsa.Carrera, sale *falsa.Carrera)
	}{
		{"una que acaba a su hora, y nadie más abre", 0, func(x *aula) ([]*falsa.Carrera, *falsa.Carrera) {
			c := seguida(x, falsa.Nueva(t.TempDir(), "la buena", x.r.Puestos[2], ""), 0, true, 100, 0.1, 0.5, 0.98)
			return []*falsa.Carrera{c}, c
		}},
		{"y la de la semana siguiente empieza en el hueco", 0, func(x *aula) ([]*falsa.Carrera, *falsa.Carrera) {
			c := seguida(x, falsa.Nueva(t.TempDir(), "la buena", x.r.Puestos[2], ""), 0, true, 100, 0.1, 0.5, 0.98)
			d := seguida(x, c.Tras(t.TempDir(), "la siguiente", x.r.Puestos[5], 3), 0, false, 100, 0.99)
			return []*falsa.Carrera{c, seguida(x, d, 1, false, 100, 0.1)}, c
		}},
		{"la mesa cae a mitad, y otra la sigue hasta el final", 0, func(x *aula) ([]*falsa.Carrera, *falsa.Carrera) {
			c := seguida(x, falsa.Nueva(t.TempDir(), "la primera", x.r.Puestos[2], ""), 0, false, 100, 0.1, 0.3)
			d := seguida(x, c.Tras(t.TempDir(), "la que sigue", x.r.Puestos[5], 2), 0, true, 200, 0.5, 0.7, 0.98)
			return []*falsa.Carrera{c, d}, d
		}},
		{"la de la semana de antes cierra tarde su último paso, ya en esta", 1, func(x *aula) ([]*falsa.Carrera, *falsa.Carrera) {
			c := seguida(x, falsa.Nueva(t.TempDir(), "la de antes", x.r.Puestos[2], ""), 0, false, 100, 0.1, 0.5, 0.9)
			seguida(x, c, 1, true, 100, 0.001)
			d := seguida(x, c.Tras(t.TempDir(), "la de esta", x.r.Puestos[5], 4), 1, true, 200, 0.1, 0.5, 0.98)
			return []*falsa.Carrera{c, d}, d
		}},
	} {
		x := nuevaAula(t, nil)
		x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000})
		hay, sale := y.hace(x)
		var us []string
		for _, c := range hay {
			s := httptest.NewServer(c)
			t.Cleanup(s.Close)
			us = append(us, s.URL)
		}
		x.enOtroOrden(us...)
		hora := x.r.Reglas.FinEpoca(y.epoca) + x.r.Red.Perfil.Dia
		x.reloj.en(hora+1, 0)
		for i, a := range x.as {
			a.pasoEnsenar(ctx)
			if e, err := a.ParaExaminar(ctx, y.epoca, hora); err != nil || e == nil || e.Carrera != sale.ID {
				t.Errorf("%s: el puesto %d dice %+v (%v)", y.que, i+1, e, err)
			}
		}
	}
}

// --- Con una sola carrera, que es lo normal ---

// Como se hacía antes, para compararlo: la de más respaldo, y entre aspirantes, primero las que más tienen.
func antesMasApoyada(antes *libro.Ensenaban, a, b *carreras.Semana) bool {
	x, y := antes.Suma(a.Unidades), antes.Suma(b.Unidades)
	return x > y || x == y && mejorQue(a, b)
}

func antesApoyos(antes *libro.Ensenaban, por map[string]candidata) map[string]int64 {
	donde := map[common.Address]string{}
	for ia, k := range por {
		for d, n := range k.s.Unidades {
			if y, hay := donde[d]; !hay || n > por[y].s.Unidades[d] || n == por[y].s.Unidades[d] && ia < y {
				donde[d] = ia
			}
		}
	}
	l := map[string]int64{}
	for d, ia := range donde {
		l[ia] += antes.Suma(map[common.Address]int64{d: por[ia].s.Unidades[d]})
	}
	return l
}

// Con una sola carrera de cada IA no cambia nada: ni cuál se examina, ni en qué orden van las que aspiran, ni su respaldo. Se compara con lo de antes en semanas inventadas y, si se dice dónde están (SEMANAS=carpeta), con las cuentas de
// semanas de verdad, que tienen a quién enseñó y cuánto.
func TestConUnaSolaCarreraSaleLoMismoQueAntes(t *testing.T) {
	az := rand.New(rand.NewPCG(7, 7))
	compara := func(que string, h *libro.Ensenaban, de []map[common.Address]int64) {
		t.Helper()
		viejo, nuevo := map[string]candidata{}, map[string]candidata{}
		for i, u := range de {
			k := candidata{s: &carreras.Semana{Carrera: fmt.Sprintf("%064d", i), Unidades: u}}
			for _, n := range u {
				k.s.T += n
			}
			ia := fmt.Sprint("la que aspira ", i)
			viejo[ia], nuevo[ia] = k, laDeMasApoyo((&libro.Reglas{}).Conocida(h), []candidata{k})
			if nuevo[ia].s != k.s {
				t.Errorf("%s: con una sola, elige otra", que)
			}
		}
		if a, b := antesApoyos(h, viejo), apoyos((&libro.Reglas{}).Conocida(h), nuevo); !maps.Equal(a, b) {
			t.Errorf("%s: el orden cambia: %v y %v", que, a, b)
		}
	}
	d := func(i int) common.Address { return common.Address{19: byte(i + 1)} }
	for vez := range 300 {
		h := &libro.Ensenaban{De: map[common.Address]int64{}}
		for i := range 8 {
			if az.IntN(2) > 0 {
				h.De[d(i)] = 1 + az.Int64N(1000)
			}
		}
		var de []map[common.Address]int64
		for range 1 + az.IntN(5) {
			u := map[common.Address]int64{}
			for i := range 10 {
				if az.IntN(2) > 0 {
					u[d(i)] = az.Int64N(2000)
				}
			}
			de = append(de, u)
		}
		if vez%3 == 0 {
			h = nil
		}
		compara(fmt.Sprint("semana inventada ", vez), h, de)
	}
	for _, carpeta := range filepath.SplitList(os.Getenv("SEMANAS")) {
		pagadas, n := map[uint32]*libro.Resumen{}, 0
		l, _ := filepath.Glob(filepath.Join(carpeta, "semana-*", "resumen-red.txt"))
		for _, f := range l {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			r, err := libro.LeerResumen(b)
			if err != nil {
				t.Logf("%s no se puede leer con este programa: %v", f, err) // las que pagaron a una que aspira con el del 31-12-2026 (docs/limites.md)
				continue
			}
			pagadas[r.Epoca] = r
		}
		for _, e := range slices.Sorted(maps.Keys(pagadas)) {
			h, err := libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return pagadas[w], nil })
			if err != nil {
				t.Fatal(err)
			}
			var de []map[common.Address]int64
			for _, l := range [][]libro.Ensena{enseno(pagadas[e]), aspiro(pagadas[e])} {
				u := map[common.Address]int64{}
				for _, c := range l {
					u[c.Cuenta] = c.Unidades
				}
				if len(u) > 0 {
					de = append(de, u)
				}
			}
			if len(de) > 0 {
				n++
				compara(fmt.Sprintf("%s, semana %d", carpeta, e), h, de)
			}
		}
		t.Logf("%s: %d semanas pagadas, y en %d enseñó alguien: sale lo mismo", carpeta, len(pagadas), n)
	}
}

func enseno(r *libro.Resumen) []libro.Ensena {
	if r.Ensenado == nil {
		return nil
	}
	return r.Ensenado.Cuentas
}

func aspiro(r *libro.Resumen) []libro.Ensena {
	if r.Aspirante == nil {
		return nil
	}
	return r.Aspirante.Cuentas
}

// Qué registros se guardan si no caben todos sale de lo mismo: las primeras semanas pesaban más los inventados, y el puesto que tirara los de la buena no podría examinarla.
func TestLasPrimerasSemanasPesaLaGenteDeLaLista(t *testing.T) {
	ia := falsa.IA("una")
	x := nuevaAula(t, nil)
	x.naceCon(map[string]int64{"a": 300})
	c := falsa.De(ia, t.TempDir(), "la suya", x.alumno("quien abre"), "")
	c.Paso(x.ms(0, 0.3), true, []falsa.Aporte{{Quien: x.alumno("a"), Fichas: 500}, {Quien: x.alumno("nueva"), Fichas: 1000}})
	r, err := premios.Abrir(c.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, y := range []struct {
		que       string
		ensenaban func(uint32) *libro.Ensenaban
		ya        int
		sinSaber  bool
	}{
		{"no ha cobrado nadie", func(uint32) *libro.Ensenaban { return nil }, 1, false},
		{"todavía no se sabe", func(uint32) *libro.Ensenaban { return NoSeSabe }, 0, true},
		{"ya ha cobrado alguien, y no es ella", func(uint32) *libro.Ensenaban {
			return &libro.Ensenaban{De: map[common.Address]int64{x.dir("b"): 5}}
		}, 0, false},
		{"quien rehace las cuentas desde fuera no lo mira", nil, 0, false},
	} {
		if p, suya := PesoDe(x.r.Reglas, y.ensenaban)(r); !suya || len(p.Ya) != y.ya || p.SinSaber != y.sinSaber {
			t.Errorf("%s: %+v", y.que, p)
		}
	}
}

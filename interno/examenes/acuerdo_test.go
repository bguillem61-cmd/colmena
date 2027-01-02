package examenes

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// reparto es cuántos puestos honrados tienen cada cosa, de tres que puede haber.
type reparto [3]int

func (r reparto) hay() (n int) { return r[0] + r[1] + r[2] }

// juego es una red de nueve con unos malos de acuerdo y unos apagados, y lo que puede pasar en una vuelta según lo que enseñen los malos a cada uno. Los malos lo saben todo, también quién va a ser el rey, que de verdad no lo saben hasta después.
type juego struct {
	malos, apagados int
	empiezan        reparto
	orden           []int // por qué orden van las tres, si son carreras distintas; nil: son pasos de la misma
	mantienen       int
	queda           func(v int, mio string, d Dicen, rey string, acepta func(string) bool) string // la regla
	va              map[string][]reparto
}

var cosas = []string{"A", "B", "C"}

// laDeVerdad es la regla que usan los servidores. Las otras dos, para compararla: pedir siempre tantos, o siete las cuatro primeras vueltas y después seis.
func laDeVerdad(_ int, mio string, d Dicen, rey string, acepta func(string) bool) string {
	return Queda(mio, d, rey, acepta)
}

func pidiendo(primeras, despues int) func(int, string, Dicen, string, func(string) bool) string {
	return func(v int, mio string, d Dicen, rey string, acepta func(string) bool) string {
		if m, n := MasRepetido(mio, d); v < 4 && n >= primeras || v >= 4 && n >= despues {
			return m
		} else if rey != "" && acepta(rey) {
			return rey
		}
		return mio
	}
}

// acaban da en qué repartos puede quedar la vuelta v si el rey es de los honrados que tienen cosas[rey], está apagado (-1) o es malo (-2). solo: es el único que enseñaba algo cuando se fijó. Entonces, si no lo enseñan cuatro, los demás lo cogen o no según les convenga a los malos,
// que se lo pudieron enseñar también a algunos.
func (j *juego) acaban(v int, r reparto, rey int, solo bool) []reparto {
	clave := fmt.Sprint(min(v, 4), r, rey, solo)
	if l, ya := j.va[clave]; ya {
		return l
	}
	lee := func(dicen ...string) (d Dicen) { // lo que lee un honrado si los malos le enseñan eso
		i := 0
		for k, n := range r {
			for range n {
				d[i], i = cosas[k], i+1
			}
		}
		copy(d[i+j.apagados:], dicen)
		return d
	}
	mienten := [][]string{nil} // todo lo que le pueden enseñar a uno, callar incluido
	dicen := append([]string{""}, cosas...)
	for range j.malos {
		var l [][]string
		for _, m := range mienten {
			for _, x := range dicen {
				l = append(l, append(slices.Clip(m), x))
			}
		}
		mienten = l
	}
	queda := func(a map[int]bool, mio string, d Dicen, dice string) {
		for _, otro := range []bool{true, !solo} {
			a[slices.Index(cosas, j.queda(v, mio, d, dice, func(h string) bool {
				k := slices.Index(cosas, h)
				return d.cuantos(h) >= sinComprobar || (otro || j.empiezan[k] > 1) && (j.orden == nil || d.cuantos(mio) < j.mantienen || j.orden[k] < j.orden[slices.Index(cosas, mio)])
			}))] = true
		}
	}
	pueden := map[reparto]bool{}
	con := func(reyes []string, suyos map[int]bool) { // reyes: lo que puede decir a cada uno. suyos: con qué se puede quedar el propio rey, si es honrado
		estados := map[reparto]bool{{}: true}
		suma := func(n int, a map[int]bool) {
			for range n {
				otros := map[reparto]bool{}
				for e := range estados {
					for k := range a {
						f := e
						f[k]++
						otros[f] = true
					}
				}
				estados = otros
			}
		}
		for k, n := range r {
			if rey == k {
				n--
			}
			a := map[int]bool{}
			for _, m := range mienten {
				for _, dice := range reyes {
					queda(a, cosas[k], lee(m...), dice)
				}
			}
			suma(n, a)
		}
		if rey >= 0 {
			suma(1, suyos)
		}
		maps.Copy(pueden, estados)
	}
	switch rey {
	case -1:
		con([]string{""}, nil)
	case -2:
		con(dicen, nil)
	default:
		por := map[string]map[int]bool{}
		for _, m := range mienten {
			d := lee(m...)
			dice, _ := MasRepetido(cosas[rey], d)
			if por[dice] == nil {
				por[dice] = map[int]bool{}
			}
			queda(por[dice], cosas[rey], d, dice)
		}
		for dice, suyos := range por {
			con([]string{dice}, suyos)
		}
	}
	l := slices.Collect(maps.Keys(pueden))
	j.va[clave] = l
	return l
}

// peor da, para lo mejor que pueden hacer los malos en cada vuelta, la probabilidad de que los honrados no tengan todos lo mismo al acabar las vueltas que hay, y cuántas pasan de media hasta que lo tienen.
func (j *juego) peor(vueltas int) (sin, media float64) {
	solos := 0 // puestos que empiezan con algo que no tiene nadie más
	for _, n := range j.empiezan {
		if n == 1 {
			solos++
		}
	}
	mem := map[[2]any][2]float64{}
	var mira func(n int, r reparto) [2]float64
	mira = func(n int, r reparto) (p [2]float64) {
		if slices.Max(r[:]) == r.hay() {
			return p // con la regla de verdad ya no los mueve nadie (TestYaDeAcuerdoNoLosMueveNadie)
		}
		if n == vueltas {
			return [2]float64{1, 0}
		}
		clave := [2]any{n, r}
		if x, ya := mem[clave]; ya {
			return x
		}
		sale := func(rey int, solo bool) (x [2]float64) {
			for _, o := range j.acaban(n, r, rey, solo) {
				y := mira(n+1, o)
				x[0], x[1] = max(x[0], y[0]), max(x[1], y[1])
			}
			return x
		}
		var mas [2][]float64 // lo que se pierde si el rey es uno de los solos: no se sabe qué tienen ahora, y se cuenta lo peor
		for rey := -2; rey < len(r); rey++ {
			cuantos := 0
			switch {
			case rey == -2:
				cuantos = j.malos
			case rey == -1:
				cuantos = j.apagados
			default:
				cuantos = r[rey]
			}
			if cuantos == 0 {
				continue
			}
			x := sale(rey, false)
			for i := range p {
				p[i] += x[i] * float64(cuantos) / tipos.NumPuestos
			}
			if y := sale(rey, true); rey >= 0 {
				for i := range p {
					for range min(cuantos, solos) {
						mas[i] = append(mas[i], (y[i]-x[i])/tipos.NumPuestos)
					}
				}
			}
		}
		for i := range p {
			slices.Sort(mas[i])
			for _, y := range mas[i][max(len(mas[i])-solos, 0):] {
				p[i] += y
			}
		}
		p[1]++
		mem[clave] = p
		return p
	}
	x := mira(0, j.empiezan)
	return x[0], x[1]
}

// ¿Acaban los nueve en lo mismo? Con los malos haciendo en cada vuelta lo que más les conviene de todo lo que pueden: se mira hacia atrás, desde la última. Con todos los comienzos: cuatro y cuatro, cinco y tres, tres cosas distintas. De aquí salen los números de docs/limites.md.
// Desde que se fija hasta que ya no da tiempo a aprobar la nota hay 36 vueltas. Las tres cosas pueden ser pasos de la misma carrera, que los puede coger cualquiera, o carreras distintas, y entonces nadie deja la suya por otra que va detrás mientras no la enseñen cuatro: con el peor orden.
func TestLosNueveAcabanEnLoMismo(t *testing.T) {
	p := PlazosDe(laRed(unDia), 3)
	hay := p.Vuelta(p.Tope-1) + 1
	if hay != 36 {
		t.Fatal("hay ", hay, " vueltas")
	}
	for _, x := range []struct {
		que             string
		malos, apagados int
		queda           func(int, string, Dicen, string, func(string) bool) string
		mantienen       int
		sin, media      float64 // de cada cien semanas en las que empiezan partidos, cuántas acaban sin acuerdo, y cuántas vueltas pasan de media: como mucho, estas
		atasca          float64 // y al menos estas: para ver que hace falta lo que se hace
	}{
		{"uno malo", 1, 0, laDeVerdad, mantienen, 0.0001, 1.6, 0},
		{"uno malo y uno apagado", 1, 1, laDeVerdad, mantienen, 0.0001, 2.3, 0},
		{"uno malo y dos apagados", 1, 2, laDeVerdad, mantienen, 0.0001, 1.9, 0},
		{"dos malos", 2, 0, laDeVerdad, mantienen, 0.02, 4.3, 0},
		{"dos malos y uno apagado", 2, 1, laDeVerdad, mantienen, 4.2, 10.2, 0},
		{"uno malo y uno apagado, si nadie dejara nunca la suya por otra que va detrás", 1, 1, laDeVerdad, 0, 100, 36, 90},
		{"dos malos, si bastaran siempre seis", 2, 0, pidiendo(6, 6), mantienen, 100, 36, 90},
		{"dos malos, con siete las cuatro primeras vueltas y después seis", 2, 0, pidiendo(7, 6), tipos.NumPuestos + 1, 3, 2.5, 1},
	} {
		t.Run(x.que, func(t *testing.T) {
			t.Parallel()
			n := tipos.NumPuestos - x.malos - x.apagados
			sin, media, sinDe, mediaDe := -1., -1., "", ""
			for a := 1; a < n; a++ {
				for b := 1; b <= a && a+b <= n; b++ {
					c := n - a - b
					for _, orden := range [][]int{nil, {0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
						if c > b || c == 0 && orden != nil && orden[2] != 2 {
							continue
						}
						j := &juego{malos: x.malos, apagados: x.apagados, empiezan: reparto{a, b, c}, orden: orden, mantienen: x.mantienen, queda: x.queda, va: map[string][]reparto{}}
						s, m := j.peor(hay)
						if s*100 > sin {
							sin, sinDe = s*100, fmt.Sprint(j.empiezan, orden)
						}
						if m > media {
							media, mediaDe = m, fmt.Sprint(j.empiezan, orden)
						}
					}
				}
			}
			t.Logf("en el peor comienzo %s, sin acuerdo %.6f de cada cien; en el que más tarda %s, %.2f vueltas de media", sinDe, sin, mediaDe, media)
			if sin < x.atasca || sin > x.sin || media > x.media {
				t.Errorf("sin acuerdo %.4f de cada cien, y %.2f vueltas", sin, media)
			}
		})
	}
}

// Cuando todos los honrados tienen lo mismo, hagan lo que hagan los demás se quedan así: con uno o dos malos, y con dos apagados si es uno. Y con tres, si lo de ellos es otra carrera y no va antes, también con uno de los demás apagado: cogían sin comprobarlo lo que dijeran tres, y los tres podían ser del mismo dueño.
func TestYaDeAcuerdoNoLosMueveNadie(t *testing.T) {
	for _, x := range [][2]int{{1, 0}, {1, 1}, {1, 2}, {2, 0}, {2, 1}, {3, 0}, {3, 1}} {
		todos, va := reparto{tipos.NumPuestos - x[0] - x[1]}, []int(nil)
		if x[0] == 3 {
			va = []int{0, 1, 2}
		}
		j := &juego{malos: x[0], apagados: x[1], empiezan: reparto{1, 1, 1}, orden: va, mantienen: mantienen, queda: laDeVerdad, va: map[string][]reparto{}}
		for rey := -2; rey < 1; rey++ {
			if l := j.acaban(0, todos, rey, false); len(l) != 1 || l[0] != todos {
				t.Errorf("con %d malos y %d apagados, y de rey %d, pueden quedar %v", x[0], x[1], rey, l)
			}
		}
	}
}

// --- Con los nueve servidores ---

// nueve son los nueve, cada uno en su servidor, y lo que enseña el malo a cada uno. nil: ese está apagado, o es malo. Si es el mismo en varios, los lleva un solo servidor.
type nueve struct {
	p       Plazos
	a       [tipos.NumPuestos]*Acuerdo
	semilla string
	malo    func(quien, a, vuelta int, mitad bool) *Fija // lo que enseña el puesto quien al puesto a
	vale    func(a int, f Fijado) bool                   // si el puesto a puede comprobar algo que no le salió a él
	sabia   func(a int, f Fijado) bool                   // si ya lo conocía cuando se fijó
	antes   func(a int, f Fijado) bool                   // y si no va detrás de lo suyo
	sinRed  func(a int, ahora int64) bool                // si el puesto a está sin internet
	pide    int                                          // cuántas veces se ha comprobado algo
}

func losNueve(semilla string) *nueve {
	return &nueve{p: PlazosDe(laRed(unDia), 3), semilla: semilla, vale: func(int, Fijado) bool { return false }, sabia: func(int, Fijado) bool { return false }, antes: func(int, Fijado) bool { return true }, sinRed: func(int, int64) bool { return false }}
}

// algo es una cosa que examinar, distinta para cada nombre.
func algo(nombre string) Fijado {
	e := encargo()
	e.Ronda = PlazosDe(laRed(unDia), 3).Ronda()
	e.Carrera = fmt.Sprintf("%x", sha256.Sum256([]byte(nombre)))
	return Sortea(e, sha256.Sum256([]byte("azar")), nil, map[common.Address]int64{cta("ana"): 5, cta("luis"): 7})
}

func deUna(quien, nombre string) Fijado {
	f := algo(nombre)
	f.Encargo.Aspirante = strings.Repeat(quien, 64)
	return f
}

func dice(v int, mitad bool, tiene, repite Fijado) *Fija {
	a, b := tiene.Huella(), repite.Huella()
	return &Fija{Semana: 3, Vuelta: v, Mitad: mitad, Dice: map[string]Voz{"": {a, b}}, Que: map[string]Fijado{a: tiene, b: repite}}
}

func (x *nueve) rey(v int) int {
	az, _ := x.azar(x.p.RondaDelRey(v))
	return Rey(az, 3)
}

func (x *nueve) azar(ronda uint64) ([32]byte, error) {
	return sha256.Sum256(fmt.Append(nil, x.semilla, ronda)), nil
}

// miran todos una vez a una hora. Da a quién le ha salido qué acordado.
func (x *nueve) miran(t *testing.T, ahora int64) (sale [tipos.NumPuestos][]Fijado) {
	t.Helper()
	v := x.p.Vuelta(ahora)
	for i, a := range x.a {
		if a == nil || slices.Contains(x.a[:i], a) {
			continue
		}
		var mio [tipos.NumPuestos]bool
		var dicen [tipos.NumPuestos]*Fija
		for j, b := range x.a {
			if mio[j] = a == b; x.sinRed(i, ahora) || x.sinRed(j, ahora) {
				continue
			} else if b != nil {
				f := b.VistaEn(v)
				dicen[j] = &f
			} else if x.malo != nil {
				dicen[j] = x.malo(j, i, v, ahora >= x.p.Mitad(v))
			}
		}
		l, err := a.Paso(x.p, ahora, mio, dicen, func(r uint64) ([32]byte, error) {
			if azar.Instante(r) > ahora {
				return [32]byte{}, errors.New("no ha salido")
			}
			return x.azar(r)
		}, func(f Fijado, entonces, antes bool) bool {
			x.pide++
			return x.vale(i, f) && (!entonces || x.sabia(i, f)) && (!antes || x.antes(i, f))
		})
		if err != nil && ahora > x.p.Mitad(v)+azar.Periodo {
			t.Fatal(err)
		}
		sale[i] = l
	}
	return sale
}

// vuelta entera: cada uno mira dos veces en cada mitad.
func (x *nueve) vuelta(t *testing.T, v int) (sale [tipos.NumPuestos][]Fijado) {
	t.Helper()
	l := x.p.Mitad(v) - x.p.Cuenta - int64(v)*x.p.largo()
	for _, ahora := range []int64{x.p.Mitad(v) - l + 60, x.p.Mitad(v) - l + 120, x.p.Mitad(v) + 60, x.p.Mitad(v) + 120} {
		sale = x.miran(t, ahora)
	}
	return sale
}

func (x *nueve) tienen(aspirante string) map[string]int {
	n := map[string]int{}
	for _, a := range x.a {
		if a != nil && a.Puntos[aspirante] != nil {
			n[a.Puntos[aspirante].Mio]++
		}
	}
	return n
}

// En una red sana los nueve ven lo mismo en cuanto se leen, y se empieza a llamar a la gente a los dos minutos de fijarlo. Con tres apagados, también. Uno que estaba apagado a esa hora no tiene nada, y lo coge de los demás en cuanto vuelve.
func TestEnUnaRedSanaSeAcuerdaEnseguida(t *testing.T) {
	for _, apagados := range []int{0, 2, 3} {
		x, A := losNueve("sana"), algo("A")
		for i := range tipos.NumPuestos - apagados {
			if x.a[i] = NuevoAcuerdo(3, ""); i > 0 || apagados == 3 {
				x.a[i].Digo(A)
			}
		}
		x.miran(t, x.p.Cuenta+30)
		for i, l := range x.miran(t, x.p.Cuenta+90) {
			if x.a[i] != nil && (len(l) != 1 || l[0].Huella() != A.Huella()) {
				t.Errorf("con %d apagados, minuto y medio después el puesto %d tiene acordado %v", apagados, i+1, l)
			}
		}
	}
	// Uno que no ha podido mirar en toda la primera mitad, porque estaba comprobando una carrera, lo coge en la segunda.
	z := losNueve("ocupado")
	for i := range z.a {
		z.a[i] = NuevoAcuerdo(3, "")
		z.a[i].Digo(algo("A"))
	}
	ocupado := z.a[0]
	z.a[0] = nil
	z.miran(t, z.p.Cuenta+30)
	z.miran(t, z.p.Cuenta+90)
	z.a[0] = ocupado
	if l := z.miran(t, z.p.Mitad(0)+60)[0]; len(l) != 1 {
		t.Errorf("el que mira por primera vez pasada la mitad tiene acordado %v", l)
	}
	// Y los que llevan horas comprobando otra cosa, y no han podido ni pasar de vuelta, cuentan igual con lo que ya tenían decidido.
	w, quieto := losNueve("atascados"), algo("A")
	for i := range w.a {
		w.a[i] = NuevoAcuerdo(3, "")
		w.a[i].Digo(quieto)
	}
	w.a[8] = NuevoAcuerdo(3, "")
	w.a[8].Digo(algo("B"))
	w.miran(t, w.p.Cuenta+30)
	w.vuelta(t, 0)
	if f := w.a[8].Vista(); f.Vuelta != 0 || f.Dice[""].Tiene == quieto.Huella() {
		t.Errorf("la prueba no prueba nada: %+v", f.Dice)
	}
	if f := w.a[8].VistaEn(0); fmt.Sprint(f) != fmt.Sprint(w.a[8].Vista()) {
		t.Error("en su vuelta enseña otra cosa")
	}
	for _, v := range []int{1, 5} {
		if f := w.a[8].VistaEn(v); f.Vuelta != v || f.Mitad || f.Dice[""] != (Voz{Tiene: quieto.Huella()}) || f.Que[quieto.Huella()].Huella() != quieto.Huella() {
			t.Errorf("en la vuelta %d enseña %+v", v, f)
		}
	}
	// Después de un apagón: cuatro lo fijaron, y los otros cinco vuelven cuando ya ha pasado la hora, sin nada. Con cuatro basta; con tres, los demás no saben si son todos del mismo dueño.
	for _, fijaron := range []int{3, 4} {
		y, A := losNueve("apagón"), algo("A")
		for i := range y.a {
			if y.a[i] = NuevoAcuerdo(3, ""); i < fijaron {
				y.a[i].Digo(A)
			}
		}
		for v := 2; v < 8; v++ {
			y.vuelta(t, v)
		}
		if n := y.tienen("")[A.Huella()]; n != map[int]int{3: 3, 4: 9}[fijaron] {
			t.Errorf("si lo fijaron %d, lo acaban teniendo %d", fijaron, n)
		}
	}
	// Sin nada que examinar no pasa nada, ni se le pregunta a nadie por el azar.
	x := losNueve("vacía")
	for i := range x.a {
		x.a[i] = NuevoAcuerdo(3, "")
	}
	for i, l := range x.vuelta(t, 0) {
		if len(l) != 0 || x.a[i].Puntos[""].Rey {
			t.Errorf("sin nada que examinar, el puesto %d: %v", i+1, l)
		}
	}
}

// El puesto malo enseña una cosa a la mitad un segundo antes de la hora: los ocho quedan cuatro y cuatro, y él le dice a cada uno lo suyo, también cuando es el rey. Con «lo que digan cinco» no se movía nadie nunca. Y cinco y tres: le enseña la A a tres de los cinco, para que
// vean seis. Fijándose al verlos quedaban así para siempre.
func TestElMaloLeDiceACadaUnoLoSuyo(t *testing.T) {
	A, B := algo("A"), algo("B")
	for _, con := range []int{4, 5} { // los que empiezan con la A
		total, mas := 0, 0
		const redes = 300
		for s := range redes {
			x := losNueve(fmt.Sprint("partida ", con, s))
			for i := range 8 {
				x.a[i] = NuevoAcuerdo(3, "")
				if x.a[i].Digo(B); i < con {
					x.a[i] = NuevoAcuerdo(3, "")
					x.a[i].Digo(A)
				}
			}
			x.malo = func(_, a, v int, mitad bool) *Fija {
				suyo, otro := B, A
				if x.a[a].Puntos[""].Mio == A.Huella() {
					suyo, otro = A, B
				}
				if con == 5 && !mitad && a >= 3 && a < con { // a los otros dos de los cinco, no: así se van con la B si sale uno de los tres
					return dice(v, mitad, otro, otro)
				}
				return dice(v, mitad, suyo, suyo)
			}
			v := 0
			for ; len(x.tienen("")) > 1; v++ {
				if v == 20 {
					t.Fatalf("red %d: después de 20 vueltas, %v", s, x.tienen(""))
				}
				x.vuelta(t, v)
				x.miran(t, x.p.Mitad(v)+x.p.largo()/2+30) // al empezar la siguiente se quedan con lo que salió
			}
			x.vuelta(t, v)
			for i, l := range x.vuelta(t, v+1) {
				if x.a[i] != nil && len(l) != 1 {
					t.Errorf("red %d: coinciden todos, y al puesto %d no le sale acordado", s, i+1)
				}
			}
			total, mas = total+v, max(mas, v)
		}
		t.Logf("%d y %d: coinciden los ocho en %.2f vueltas de media, y %d como mucho, en %d redes", con, 8-con, float64(total)/redes, mas, redes)
	}
}

// No entra nada que no enseñara ya alguien cuando se acababa de fijar. Dos puestos malos de acuerdo enseñan, media hora después, una carrera que pueden haber hecho sabiendo ya las preguntas. Cuadra, y los demás, que están partidos, la pueden comprobar; pero cuando sale
// uno de los dos de rey no la coge nadie. De lo que sí se enseñaba basta con poder comprobarlo: aquí no hay tres puestos que tengan lo mismo, y acaban todos con una de las que había.
func TestNoEntraLoQueNoSeEnsenabaAlFijarlo(t *testing.T) {
	hay, tarde := []Fijado{algo("A"), algo("B"), algo("C"), algo("D")}, algo("la que hicieron después")
	for s := range 60 {
		x := losNueve(fmt.Sprint("tarde ", s))
		x.vale = func(int, Fijado) bool { return true }
		for i := range 7 {
			x.a[i] = NuevoAcuerdo(3, "")
			x.a[i].Digo(hay[i/2])
		}
		x.miran(t, x.p.Cuenta+30)
		x.miran(t, x.p.Cuenta+60)
		x.malo = func(_, _, v int, mitad bool) *Fija { return dice(v, mitad, tarde, tarde) }
		x.miran(t, x.p.Cuenta+1800)
		for v := range 14 {
			if v > 0 {
				x.vuelta(t, v)
			} else {
				x.miran(t, x.p.Mitad(0)+60)
				x.miran(t, x.p.Mitad(0)+120)
			}
			if n := x.tienen("")[tarde.Huella()]; n > 0 {
				t.Fatalf("red %d, vuelta %d: %d puestos examinarían lo que se hizo después", s, v, n)
			}
		}
		if n := x.tienen(""); len(n) != 1 {
			t.Errorf("red %d: después de catorce vueltas hay %v", s, n)
		}
	}
}

// Trampa: uno de los nueve enseña a cada uno de los otros ocho una aspirante distinta, un segundo antes de la hora. Si hubiera que coincidir en la lista entera, no coincidirían dos, y ninguna tendría nota. Se va de una en una: las que tienen todos salen enseguida, y a las demás, que
// solo enseña uno, les dicen que no los otros. Y la de la IA de la red no espera por ellas.
func TestUnaAspiranteNoParaALasDemas(t *testing.T) {
	x, A, una := losNueve("aspirantes"), algo("A"), deUna("5", "la una")
	for i := range 8 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
		x.a[i].DigoLasAspirantes([]Fijado{una, deUna(fmt.Sprint(i), fmt.Sprint("suya ", i))}[:min(2, 1+(i+5)%8)], nil)
	}
	x.malo = func(_, a, v int, mitad bool) *Fija {
		f := x.a[a].Vista() // le da la razón a cada uno
		return &Fija{Semana: 3, Vuelta: v, Mitad: mitad, Todas: true, Dice: f.Dice, Que: f.Que}
	}
	for i, l := range x.vuelta(t, 0) {
		sale := []string{}
		for _, f := range l {
			sale = append(sale, f.Huella())
		}
		if x.a[i] != nil && !slices.Equal(sale, []string{A.Huella(), una.Huella()}) {
			t.Errorf("al puesto %d le salen %d acordadas", i+1, len(l))
		}
	}
	x.miran(t, x.p.Mitad(1)-60)
	for k := range x.a[0].Puntos {
		if n := x.tienen(k); k != "" && k != una.Encargo.Aspirante && (len(n) != 1 || n[nada] == 0) { // los otros siete ni la apuntan: solo la enseña uno
			t.Errorf("en la vuelta siguiente, de la aspirante %.4s… dicen %v", k, n)
		}
	}
}

// Qué cuenta de lo que enseña cada uno: lo de la misma vuelta y nada más, y de una aspirante que no nombra quien ya sabe cuáles se examinan, que no. Y pasada la mitad cada uno enseña lo que más se repite en lo que ha leído, no lo suyo: si el rey dijera lo suyo, uno de los tres que
// tienen la B movería a los que no han visto siete con la A, y quienes sí los han visto se quedarían con ella.
func TestLoQueCuentaDeLoQueEnsenaCadaUno(t *testing.T) {
	x, A, B, ella := losNueve("cuenta"), algo("A"), algo("B"), deUna("5", "ella")
	for i := range 8 {
		x.a[i] = NuevoAcuerdo(3, "")
		if x.a[i].Digo(A); i >= 5 {
			x.a[i] = NuevoAcuerdo(3, "")
			x.a[i].Digo(B)
		}
		x.a[i].DigoLasAspirantes([]Fijado{ella}[:btoi(i < 2)], nil)
	}
	x.malo = func(_, _, v int, mitad bool) *Fija { return dice(v+1, mitad, B, B) } // va por otra vuelta
	x.miran(t, x.p.Cuenta+30)
	if o := x.a[0].Puntos[ella.Encargo.Aspirante].Oido; o.cuantos(nada) != 6 { // los otros todavía no la nombran
		t.Errorf("de la aspirante, el primero que lee ve %v", o)
	}
	x.vuelta(t, 0)
	for i, a := range x.a[:8] {
		if o := a.Puntos[""].Oido; o.cuantos(A.Huella()) != 5 || o.cuantos(B.Huella()) != 3 || o[8] != "" {
			t.Errorf("el puesto %d ha leído %v", i+1, o)
		}
		if f := a.Vista(); !f.Mitad || f.Dice[""].Repite != A.Huella() || f.Que[A.Huella()].Huella() != A.Huella() {
			t.Errorf("el puesto %d no enseña que lo que más se repite es la A: %+v", i+1, f.Dice[""])
		}
		if o := a.Puntos[ella.Encargo.Aspirante].Oido; o.cuantos(ella.Huella()) != 2 || o.cuantos(nada) != 6 || o[8] != "" {
			t.Errorf("de la aspirante, el puesto %d ha leído %v", i+1, o)
		}
	}
}

// Dos puestos malos nombran mil aspirantes que no existen: se apuntan unas pocas, y la que ha salido aquí más tarde, porque se estaba comprobando, entra igual.
func TestNombrarMuchasAspirantesNoLlenaNada(t *testing.T) {
	x, A, ella := losNueve("muchas"), algo("A"), deUna("5", "ella")
	for i := range 7 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
		if i > 0 {
			x.a[i].DigoLasAspirantes([]Fijado{ella}, nil)
		}
	}
	muchas := &Fija{Semana: 3, Dice: map[string]Voz{}, Que: map[string]Fijado{}}
	for i := range 1000 {
		muchas.Dice[fmt.Sprintf("%x", sha256.Sum256([]byte{byte(i), byte(i >> 8)}))] = Voz{Tiene: A.Huella()}
	}
	x.malo = func(_, _, v int, mitad bool) *Fija { f := *muchas; f.Vuelta, f.Mitad = v, mitad; return &f }
	x.vuelta(t, 0)
	x.a[0].DigoLasAspirantes([]Fijado{deUna("6", "otra suya")}, nil)
	for i, a := range x.a[:7] {
		if n := len(a.Puntos); n > maxNombres+1 {
			t.Errorf("el puesto %d lleva la cuenta de %d", i+1, n)
		}
	}
	if f, hay := x.a[0].Tengo(strings.Repeat("6", 64)); !hay || f.Encargo.Aspirante == "" {
		t.Error("la que ha salido aquí ya no cabe")
	}
	if n := x.tienen(ella.Encargo.Aspirante); n[ella.Huella()] != 7 {
		t.Errorf("de la buena dicen %v", n)
	}
}

func btoi(si bool) int {
	if si {
		return 1
	}
	return 0
}

// Si el servidor se reinicia sigue por donde iba, y lo que enseña un puesto malo sin decir qué es, o diciendo otra cosa, no cuenta.
func TestElAcuerdoSeGuardaYNoSeCreeCualquierCosa(t *testing.T) {
	ruta, A := filepath.Join(t.TempDir(), "acuerdos", "3.json"), algo("A")
	x := losNueve("guarda")
	for i := range 7 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
	}
	x.a[0] = NuevoAcuerdo(3, ruta)
	x.a[0].Digo(A)
	x.malo = func(quien, _, v int, mitad bool) *Fija {
		f := dice(v, mitad, algo("B"), algo("B"))
		if quien == 7 {
			f.Que = nil
		} else {
			for h := range f.Que {
				f.Que[h] = algo("C")
			}
		}
		return f
	}
	x.vuelta(t, 0)
	if o := x.a[0].Puntos[""].Oido; o.cuantos(A.Huella()) != 7 || o.cuantos("") != 2 {
		t.Errorf("ha leído %v", o)
	}
	b := NuevoAcuerdo(3, ruta)
	if f, hay := b.Tengo(""); !hay || f.Huella() != A.Huella() || fmt.Sprint(b.Puntos[""]) != fmt.Sprint(x.a[0].Puntos[""]) || fmt.Sprint(b.Vista()) != fmt.Sprint(x.a[0].Vista()) {
		t.Errorf("al reiniciarse se queda con %+v", b.Puntos[""])
	}
	if c := NuevoAcuerdo(4, ruta); len(c.Que) != 0 {
		t.Error("coge lo de otra semana")
	}
}

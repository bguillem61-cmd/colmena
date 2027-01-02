package examenes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Lo que puede hacer un puesto malo, o uno solo que se equivoca, con lo que dice al acordar qué se examina.

// larga es una lista de tareas que vale, de lo más que se admite, y distinta para cada nombre.
func larga(nombre string) string {
	t := map[string][]int{nombre: {1}}
	for i := 0; ; i++ {
		t[fmt.Sprintf("%s %04d", nombre, i)] = []int{1}
		if b, _ := json.Marshal(t); len(b) > maxLista-40 {
			return string(b)
		}
	}
}

// loMasGrande es lo que más ocupa de todo lo que se admite de una aspirante.
func loMasGrande(quien, nombre string) Fijado {
	e := encargo()
	e.Ronda, e.Aspirante, e.Antes, e.Usa, e.DeLaRed, e.Tareas, e.SusTareas = PlazosDe(laRed(unDia), 3).Ronda(), quien, e.Huella, e.Huella, e.Huella, larga(nombre), larga("suya "+nombre)
	f := Sortea(e, [32]byte{1}, nil, nil)
	for i := range maxOrden {
		f.Orden, f.De = append(f.Orden, dir(cta("relleno", i))), append(f.De, "puesto 9")
	}
	f.Conocidas = maxOrden
	return f
}

// Trampa: un puesto enseña en cada lectura una cosa distinta, de lo más grande que se admite. Los demás las guardaban todas hasta el final de la vuelta, que son doce horas, y el fichero se escribía entero cada minuto: se quedaban sin memoria y sin disco. Y el nombre de una fila no tenía
// tope: cada una podía ocupar un mega.
func TestUnPuestoNoLlenaLaMemoriaNiElDiscoDeLosDemas(t *testing.T) {
	ruta, x, A := filepath.Join(t.TempDir(), "acuerdos", "3.json"), losNueve("llena"), algo("A")
	for i := range 8 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
	}
	x.a[0] = NuevoAcuerdo(3, ruta)
	x.a[0].Digo(A)
	n := 0
	x.malo = func(_, _, v int, mitad bool) *Fija {
		n++
		f := loMasGrande("", fmt.Sprint("otra ", n))
		f.Encargo.Aspirante, f.Encargo.Usa, f.Encargo.DeLaRed, f.Encargo.SusTareas = "", "", "", ""
		return dice(v, mitad, f, f)
	}
	for m := range 30 {
		x.miran(t, x.p.Cuenta+60*int64(m+1))
		i, err := os.Stat(ruta)
		if err != nil {
			t.Fatal(err)
		}
		if len(x.a[0].Que) > 2 || i.Size() > 60<<10 {
			t.Fatalf("después de %d lecturas guarda %d cosas y el fichero ocupa %d KB", m+1, len(x.a[0].Que), i.Size()>>10)
		}
	}
	if o := x.a[0].Puntos[""].Oido[8]; o == "" {
		t.Error("la prueba no prueba nada: lo que dice el malo no vale")
	}
	if b := NuevoAcuerdo(3, ruta); len(b.Que) != 2 {
		t.Errorf("al reiniciarse lee %d cosas", len(b.Que))
	}
	f := algo("A")
	f.Conocidas, f.De, f.Orden = 1, []string{strings.Repeat("a", 1000)}, f.Orden[:1]
	if f.vale(3, "") {
		t.Error("admite una fila con un nombre de mil letras")
	}
}

// Trampa: hay diez aspirantes que los puestos están comprobando, y de ellas no dicen nada. El malo dice de cada una lo más grande que se admite. Como es lo único que se dice, es lo que más se repite, y los demás lo enseñan todos en la segunda mitad de la vuelta. Tres semanas a la vez, que
// son las que puede haber entre Cuenta y Tope, tienen que caber con holgura en el mega que se lee de cada uno.
func TestAunqueUnoDigaLoMasGrandeALosDemasSeLesPuedeLeer(t *testing.T) {
	x, A := losNueve("ilegibles"), algo("A")
	var ellas []string
	for i := range 10 {
		ellas = append(ellas, fmt.Sprintf("%064x", i+1))
	}
	for i := range 8 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
		x.a[i].DigoLasAspirantes(nil, ellas)
	}
	f := &Fija{Semana: 3, Todas: true, Dice: map[string]Voz{"": {A.Huella(), A.Huella()}}, Que: map[string]Fijado{A.Huella(): A}}
	for i, k := range ellas {
		q := loMasGrande(k, fmt.Sprint("\u003c\u003c ", i))
		f.Dice[k], f.Que[q.Huella()] = Voz{q.Huella(), q.Huella()}, q
	}
	x.malo = func(_, _, v int, mitad bool) *Fija { g := *f; g.Vuelta, g.Mitad = v, mitad; return &g }
	x.vuelta(t, 0)
	b, _ := json.Marshal(x.a[0].Vista())
	t.Logf("un honrado enseña %d cosas de una semana, y ocupan %d KB", len(x.a[0].Vista().Que), len(b)>>10)
	if len(x.a[0].Vista().Que) != 11 {
		t.Error("la prueba no prueba nada: no enseña lo que dice el malo")
	}
	if 3*len(b) > 800<<10 {
		t.Error("con tres semanas así, a los demás casi no se les puede leer")
	}
}

// De lo que contesta un puesto se lee lo que puede decir uno que cumple, y lo que sobra ni se guarda. En un mega caben trescientos mil exámenes vacíos, y en la memoria de cada uno de los demás ocupaban ciento cincuenta.
func TestDeLaListaDeOtroSeLeeLoJusto(t *testing.T) {
	A := algo("A")
	buena := Lista{Examenes: []EnLista{{Encargo: A.Encargo, Azar: A.Azar, Orden: A.Orden, Tengo: []Firmado{{Cuenta: A.Orden[0]}}}}, Fijan: []Fija{*dice(2, true, A, A), {Semana: 4, Dice: map[string]Voz{}, Que: map[string]Fijado{}}}}
	b, _ := json.Marshal(buena)
	contesta := string(b)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(contesta)) }))
	defer h.Close()
	if l, err := Ver(t.Context(), h.Client(), h.URL); err != nil || fmt.Sprint(l) != fmt.Sprint(buena) { // también la de la semana de la que no dice nada: se le ha podido leer
		t.Errorf("de una buena lee %+v %v", l, err)
	}
	for _, x := range []string{"{},", "null,", "0,"} {
		contesta = `{"examenes":[` + strings.Repeat(x, (1<<20)/len(x)-20) + x[:len(x)-1] + `]}`
		var antes, luego runtime.MemStats
		runtime.ReadMemStats(&antes)
		l, _ := Ver(t.Context(), h.Client(), h.URL)
		runtime.ReadMemStats(&luego)
		if mb := (luego.TotalAlloc - antes.TotalAlloc) >> 20; len(l.Examenes) > 0 || mb > 30 {
			t.Errorf("de un mega de «%s» lee %d exámenes y pide %d MB", x, len(l.Examenes), mb)
		}
	}
	muchas := Fija{Semana: 3, Dice: map[string]Voz{}}
	for i := range 5000 {
		muchas.Dice[fmt.Sprint(i)] = Voz{}
	}
	b, _ = json.Marshal(Lista{Fijan: []Fija{muchas}, Examenes: []EnLista{{Encargo: A.Encargo, Tengo: make([]Firmado, 5000)}}})
	contesta = string(b)
	if l, err := Ver(t.Context(), h.Client(), h.URL); err != nil || len(l.Fijan)+len(l.Examenes) > 0 {
		t.Errorf("de una que dice cinco mil cosas lee %d, y %d exámenes: %v", len(l.Fijan), len(l.Examenes), err)
	}
}

// Trampa: un servidor lleva tres puestos. Los otros seis tienen lo mismo. Con tres que lo dijeran bastaba para quedarse con algo sin comprobarlo: cuando salía de rey uno de los suyos, los seis examinaban lo que él se inventara, y quien lo examinaba eran cuentas suyas. Lo mismo si lo suyo sí es
// una carrera de verdad, abierta a tiempo y que todos pueden comprobar, pero va detrás de la que tienen: lo que se paga esa semana sería para él. También si uno de los seis está apagado, o se acaba de encender y no tiene nada que decir: con ese ya serían cuatro.
func TestTresPuestosDelMismoDuenoNoPonenElExamenQueQuieren(t *testing.T) {
	A, e := algo("A"), algo("la suya").Encargo
	suya := Sortea(e, [32]byte{1}, nil, map[common.Address]int64{cta("suya 1"): 5, cta("suya 2"): 5, cta("suya 3"): 5})
	for _, c := range []struct {
		que              string
		vale, antes, van bool
	}{{"inventada", false, true, false}, {"de verdad, y va detrás", true, false, false}, {"de verdad, y va antes", true, true, true}} {
		for _, honrados := range []int{6, 5, 4} { // con cuatro, uno más que se acaba de encender
			cambian, redes := 0, 60
			for s := range redes {
				x := losNueve(fmt.Sprint("tres ", s))
				x.vale, x.antes = func(int, Fijado) bool { return c.vale }, func(int, Fijado) bool { return c.antes }
				for i := range honrados {
					x.a[i] = NuevoAcuerdo(3, "")
					x.a[i].Digo(A)
				}
				if honrados == 4 {
					x.a[4] = NuevoAcuerdo(3, "")
				}
				x.malo = func(quien, _, v int, mitad bool) *Fija {
					if quien < 6 {
						return nil
					}
					return dice(v, mitad, suya, suya)
				}
				for v := range 9 {
					x.vuelta(t, v)
				}
				if x.tienen("")[suya.Huella()] > 0 {
					cambian++
				}
			}
			if c.van != (cambian > 0) {
				t.Errorf("la suya es %s, y los demás son %d: se la quedan en %d de %d redes", c.que, honrados, cambian, redes)
			}
		}
	}
}

// dicenQueNada es lo que enseña el malo: que no hay nada que examinar, ni de la IA de la red.
func dicenQueNada(v int, mitad bool) *Fija {
	return &Fija{Semana: 3, Vuelta: v, Mitad: mitad, Todas: true, Dice: map[string]Voz{"": {nada, nada}}, Que: map[string]Fijado{}}
}

// Trampa: decir que no hay nada que examinar. Eso se aceptaba siempre, lo dijeran los que lo dijeran: si a la mitad de la vuelta los demás no habían acabado de comprobar, era lo único que se había dicho, lo repetían todos y se quedaba para siempre. De la IA de la red no lo puede decir nadie;
// de una aspirante lo tienen que decir cuatro, y basta uno honrado que no la conozca para verlo.
func TestUnSoloNadaNoDejaLaSemanaSinExamen(t *testing.T) {
	A, B, ella := algo("A"), algo("B"), deUna("5", "ella")
	k := ella.Encargo.Aspirante
	for s := range 40 {
		x := losNueve(fmt.Sprint("partidos ", s))
		for i := range 8 {
			x.a[i] = NuevoAcuerdo(3, "")
			x.a[i].Digo([]Fijado{A, B}[i/4])
		}
		x.malo = func(_, a, v int, mitad bool) *Fija { // le da la razón a cada uno y, cuando ya se sabe quién es el rey, dice que nada
			if f := x.a[a].Vista(); !mitad {
				return dice(v, mitad, f.Que[f.Dice[""].Tiene], f.Que[f.Dice[""].Tiene])
			}
			return dicenQueNada(v, mitad)
		}
		for v := range 12 {
			x.vuelta(t, v)
		}
		if n := x.tienen(""); n[nada] > 0 || len(n) != 1 {
			t.Fatalf("partidos cuatro y cuatro, red %d: acaban en %v", s, n)
		}
	}
	x := losNueve("tres dicen que nada") // de la IA de la red es como si callaran: los otros seis bastan
	for i := range 6 {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
	}
	x.malo = func(_, _, v int, mitad bool) *Fija { return dicenQueNada(v, mitad) }
	for i, l := range x.vuelta(t, 0) {
		if i < 6 && len(l) != 1 {
			t.Errorf("con tres que dicen que nada, al puesto %d no le sale acordado", i+1)
		}
	}
	for acabaron := range 4 {
		for _, honrado := range []bool{false, true} { // el noveno, de la aspirante: uno malo, o uno que no la conocía
			for s := range 20 {
				x := losNueve(fmt.Sprint("sin acabar ", acabaron, honrado, s))
				x.vale = func(int, Fijado) bool { return true }
				for i := range 8 {
					x.a[i] = NuevoAcuerdo(3, "")
					if i < acabaron {
						x.a[i].Digo(A)
						x.a[i].DigoLasAspirantes([]Fijado{ella}, nil)
					} else {
						x.a[i].DigoLasAspirantes(nil, []string{k})
					}
				}
				x.malo = func(_, _, v int, mitad bool) *Fija { return dicenQueNada(v, mitad) }
				if honrado {
					x.a[8] = NuevoAcuerdo(3, "")
					x.a[8].DigoLasAspirantes(nil, nil)
				}
				x.vuelta(t, 0)
				for i := range 8 { // al empezar la segunda vuelta acaban todos
					x.a[i].Digo(A)
					x.a[i].DigoLasAspirantes([]Fijado{ella}, nil)
				}
				for v := 1; v < 6; v++ {
					x.vuelta(t, v)
				}
				if n, m := x.tienen(""), x.tienen(k); n[A.Huella()] < 8 || m[ella.Huella()] < 8 {
					t.Fatalf("habían acabado %d, y el noveno es honrado %v: de la IA de la red acaban en %v, y de la aspirante en %v", acabaron, honrado, n, m)
				}
			}
		}
	}
}

// Trampa: quien lleva la mesa enseña a cada puesto un paso más que al anterior, justo antes de la hora. Cada uno fija el suyo, que no enseña nadie más, y no lo cogía nadie aunque lo pudiera comprobar: pasaban las 36 vueltas y no había examen. Pasadas unas vueltas, del rey se acepta lo que uno
// mismo ya conocía entonces. Lo que no conocía, ni después: lo pudo hacer sabiendo las preguntas.
func TestSiCadaUnoFijaUnPasoDistintoAcabanEnElMismo(t *testing.T) {
	var pasos []Fijado
	cual := map[string]int{}
	for k := range 9 {
		pasos = append(pasos, algo(fmt.Sprint("paso ", k)))
		cual[pasos[k].Huella()] = k
	}
	mas := 0
	for s := range 60 {
		x := losNueve(fmt.Sprint("distintos ", s))
		x.vale, x.sabia = func(int, Fijado) bool { return true }, func(a int, f Fijado) bool { return cual[f.Huella()] <= a }
		for i := range 8 {
			x.a[i] = NuevoAcuerdo(3, "")
			x.a[i].Digo(pasos[i])
		}
		x.malo = func(_, _, v int, mitad bool) *Fija { // el último paso no lo conocía nadie
			if v == 0 {
				return nil
			}
			return dice(v, mitad, pasos[8], pasos[8])
		}
		v := 0
		for ; len(x.tienen("")) > 1; v++ {
			if v == 20 {
				t.Fatalf("red %d: después de 20 vueltas, %v", s, x.tienen(""))
			}
			x.vuelta(t, v)
			x.miran(t, x.p.Mitad(v)+x.p.largo()/2+30)
		}
		if x.tienen("")[pasos[8].Huella()] > 0 {
			t.Fatal("se quedan con uno que no conocía nadie cuando se fijó")
		}
		mas = max(mas, v)
	}
	t.Logf("coinciden en %d vueltas como mucho", mas)
}

// Un servidor honrado con tres puestos se queda sin internet antes de la hora, y cuando vuelve ya están los demás de acuerdo en otra cosa: un paso que él no llegó a conocer. Si lo primero que hacía era decir lo suyo, con uno malo que le diera la razón eran cuatro, y los nueve se pasaban a lo
// suyo: los exámenes que ya había no valían. Ahora antes escucha. Y si se han quedado sin internet todos, en cuanto vuelve siguen con lo que tenían.
func TestElQueVuelveEscuchaAntesDeHablar(t *testing.T) {
	A, B := algo("A"), algo("un paso de antes")
	for s := range 150 {
		x := losNueve(fmt.Sprint("vuelve ", s))
		for i := range 5 {
			x.a[i] = NuevoAcuerdo(3, "")
			x.a[i].Digo(A)
		}
		tres := NuevoAcuerdo(3, "")
		tres.Digo(B)
		x.a[5], x.a[6], x.a[7] = tres, tres, tres
		medias := []int{2, 4, 3}[s%3] // vuelve al empezar la primera mitad de una vuelta, o la segunda
		vuelve := x.p.Cuenta + int64(medias)*x.p.largo()/2
		x.sinRed = func(a int, ahora int64) bool { return 5 <= a && a < 8 && ahora < vuelve }
		x.malo = func(_, _, v int, mitad bool) *Fija {
			if 2*v+btoi(mitad) >= medias {
				return dice(v, mitad, B, B)
			}
			return dice(v, mitad, A, A)
		}
		for v := range 8 {
			x.vuelta(t, v)
		}
		if n := x.tienen(""); n[A.Huella()] != 8 {
			t.Fatalf("red %d: cuando vuelve el de tres puestos acaban en %v", s, n)
		}
	}
	x := losNueve("todos sin internet")
	for i := range tipos.NumPuestos {
		x.a[i] = NuevoAcuerdo(3, "")
		x.a[i].Digo(A)
	}
	x.sinRed = func(_ int, ahora int64) bool { return ahora < x.p.Cuenta+3600 }
	for _, m := range []int64{30, 90, 600, 3000} {
		x.miran(t, x.p.Cuenta+m)
	}
	if f := x.a[0].Vista(); len(f.Dice) > 0 || f.Todas {
		t.Errorf("sin haber podido leer a nadie dice %+v", f)
	}
	x.miran(t, x.p.Cuenta+3600)
	x.miran(t, x.p.Cuenta+3660)
	for i, l := range x.miran(t, x.p.Cuenta+3720) {
		if len(l) != 1 || l[0].Huella() != A.Huella() {
			t.Errorf("después de quedarse todos sin internet, el puesto %d tiene acordado %v", i+1, l)
		}
	}
}

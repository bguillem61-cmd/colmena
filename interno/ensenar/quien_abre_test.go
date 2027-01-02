package ensenar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/tipos"
)

// conPuestos es un servidor con esos puestos, que mira cada minuto si le toca abrir. cuando dice a los cuántos minutos de una hora le toca, y con qué puesto; -1 si en ese rato no le toca.
func conPuestos(o *Orden, puestos ...int) *solas {
	m := map[int]Firmante{}
	for _, i := range puestos {
		m[i] = cuentaDePega(losPuestos()[i])
	}
	return &solas{ConfigSolas: ConfigSolas{Mesa: ConfigMesa{Buscador: &Buscador{Orden: o, Todas: true, SoloPaga: true, Paga: dePuesto}}, Semana: o.Semana, Turno: 5 * time.Minute, Puestos: func() map[int]Firmante { return m }}, perdidas: map[string]bool{}}
}

func (s *solas) cuando(t testing.TB, desde int64, minutos int, hay ...Mesa) (int, int) {
	for i := range minutos {
		ahora := time.Unix(desde+60*int64(i), 0)
		s.Mesa.Buscador.Orden.reloj = func() time.Time { return ahora }
		if n, err := s.toca(t.Context(), ahora, s.Puestos(), hay...); err != nil {
			t.Fatal(err)
		} else if n >= 0 {
			return i, n
		}
	}
	return -1, -1
}

// Al acabar la semana anterior, al puesto que va el primero en el orden de la nueva le toca enseguida, y a cada uno de los demás, cinco minutos después que al de delante. A los que dicen que no llevan mesa se les salta. Un servidor con
// varios puestos usa el que va antes. Y antes de esa hora no abre nadie.
func TestAQuienLeTocaAbrir(t *testing.T) {
	o, quien, _ := aDia(t, 3*unDia)
	abre := o.Semana.abre(31)
	s31, err := o.De(t.Context(), 31)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range s31 {
		quien[n] = i
	}
	no := func(sitios ...int) func(context.Context, int) bool {
		return func(_ context.Context, i int) bool { return slices.Contains(sitios, s31[i]) }
	}
	for _, c := range []struct {
		que     string
		sitios  []int // los de sus puestos
		noLleva func(context.Context, int) bool
		empezo  int64 // minutos después de que acabe la anterior
		minuto  int
		con     int
	}{
		{"el primero", []int{0}, nil, -999, 0, 0}, {"el segundo", []int{1}, nil, -999, 5, 1}, {"el último", []int{8}, nil, -999, 40, 8},
		{"con varios puestos", []int{6, 3, 8}, nil, -999, 15, 3},
		{"dos de los que van antes no llevan mesa", []int{5}, no(0, 3, 7), -999, 15, 5},
		{"no la lleva ninguno de los demás", []int{8}, no(0, 1, 2, 3, 4, 5, 6, 7), -999, 0, 8},
		{"que no la lleve él no se pregunta", []int{2}, no(2), -999, 10, 2},
		{"se acaba de encender con todos los demás", []int{2}, nil, 12, 12 + 10, 2},
	} {
		var mios []int
		for _, n := range c.sitios {
			mios = append(mios, quien[n])
		}
		s := conPuestos(o, mios...)
		s.NoLleva, s.empezo = c.noLleva, time.Unix(abre+60*c.empezo, 0)
		if i, n := s.cuando(t, abre-2*3600, 120); i >= 0 { // lo que se abriera entonces ya sería de la semana nueva
			t.Errorf("%s: abre con el %d %d minutos antes de que acabe la anterior", c.que, n, 120-i)
		}
		if i, n := s.cuando(t, abre, 60); i != c.minuto || n != quien[c.con] {
			t.Errorf("%s: le toca a los %d minutos con el puesto %d; esperaba %d y %d", c.que, i, n, c.minuto, quien[c.con])
		}
	}
	sin := conPuestos(&Orden{Semana: o.Semana, Azar: sinAzar{}, Puesto: puestoDe}, 4)
	if _, err := sin.toca(t.Context(), time.Unix(abre+9999, 0), sin.Puestos()); err == nil {
		t.Error("sin azar no se sabe a quién le toca")
	}
}

// Quien va antes abre la suya aunque haya otra en marcha, hasta mitad de semana: si no, uno que abriera siempre el primero se quedaría con todas. Después solo se abre si no se ve ninguna. Y si no se llega a la mesa de una pero los demás
// puestos enseñan que avanza, es como si se viera: un servidor que vuelve a los dos días y no llega a ella no puede llevarse a la gente y tirar lo hecho.
func TestQuienVaAntesAbreAunqueHayaOtra(t *testing.T) {
	o, quien, empezo := aDia(t, 3*unDia)
	abre, nunca := o.Semana.abre(30)-empezo, -1
	de := func(sitio int, dia float64) Mesa {
		return Mesa{Carrera: strings.Repeat(strconv.Itoa(sitio), 64), Abre: losPuestos()[quien[sitio]], Desde: 1000 * (empezo + int64(dia*unDia)), Paso: 40}
	}
	for _, c := range []struct {
		que      string
		mio      int     // el sitio del puesto de aquí
		van      int64   // los segundos que van de semana cuando empieza a mirar
		hay      []Mesa  // las que se ven en marcha
		avanzan  *[]Mesa // las que avanzan según los registros; nil = no se sabe
		perdida  bool    // y la primera se dejó porque nadie podía seguirla
		a, mirar int     // a los cuántos minutos le toca, y cuántos se mira
	}{
		{"uno de atrás se ha adelantado: el primero la abre en cuanto acaba la anterior", 0, abre, []Mesa{de(5, -.1)}, &[]Mesa{}, false, 0, 60},
		{"y el segundo, si no la abre el primero", 1, abre, []Mesa{de(5, -.1)}, &[]Mesa{}, false, 5, 60},
		{"el que va detrás de ese, no", 6, abre, []Mesa{de(5, -.1)}, &[]Mesa{}, false, nunca, 300},
		{"vuelve a los dos días y ve la de uno que va detrás: espera un turno, y los de quienes van antes que él", 2, 2 * unDia, []Mesa{de(5, 0)}, &[]Mesa{}, false, 15, 60},
		{"vuelve a los dos días y ve la de uno que va antes", 2, 2 * unDia, []Mesa{de(1, 0)}, &[]Mesa{}, false, nunca, 600},
		{"pasada la mitad de la semana, aunque vaya el primero, sigue la que hay", 0, 7 * unDia / 2, []Mesa{de(8, 0)}, &[]Mesa{}, false, nunca, 2000},
		{"pasada la mitad de la semana no se ve ninguna", 0, 5 * unDia, nil, &[]Mesa{}, false, 5, 60},
		{"no llega a la mesa, pero los registros dicen que avanza una que va antes", 3, unDia, nil, &[]Mesa{de(1, 0)}, false, 24*60 + 20, 2000}, // la espera un DIA; después, como si no la hubiera
		{"la que avanza en los registros va detrás", 3, unDia, nil, &[]Mesa{de(6, 0)}, false, 20, 60},
		{"pasada la mitad basta con que avance cualquiera, y se la espera lo que haga falta", 0, 4 * unDia, nil, &[]Mesa{de(8, 0)}, false, nunca, 2000},
		{"vuelve justo antes de la mitad: cuando se cumpla el DIA ya habrá pasado", 3, 3 * unDia, nil, &[]Mesa{de(1, 0)}, false, nunca, 3000},
		{"la que avanza es de la semana pasada", 0, unDia, nil, &[]Mesa{de(1, -5)}, false, 5, 60},
		{"la que avanza es una que aquí se dejó porque no la puede seguir nadie", 3, unDia, nil, &[]Mesa{de(1, 0)}, true, 20, 60},
		{"todavía no se ha podido preguntar por los registros", 0, unDia, nil, nil, false, nunca, 600},
		{"al empezar la semana no hay nada que mirar en ellos", 0, abre, nil, nil, false, 0, 60},
	} {
		s := conPuestos(o, quien[c.mio])
		s.Avanzan = func(context.Context) ([]Mesa, bool) {
			if c.avanzan == nil {
				return nil, false
			}
			return *c.avanzan, true
		}
		if c.perdida {
			s.perdidas[(*c.avanzan)[0].Carrera] = true
		}
		if i, _ := s.cuando(t, empezo+c.van, c.mirar, c.hay...); i != c.a {
			t.Errorf("%s: le toca a los %d minutos; esperaba %d", c.que, i, c.a)
		}
	}
	// Mientras se ve una que va antes no se cuenta el tiempo: un corte de un momento no basta para abrir otra.
	s := conPuestos(o, quien[3])
	for i := range 300 {
		ahora := time.Unix(empezo+unDia+60*int64(i), 0)
		o.reloj = func() time.Time { return ahora }
		hay := []Mesa{de(1, 0)}
		if i%15 != 0 { // se la ve un minuto de cada quince, y le tocaría a los veinte
			hay = nil
		}
		if n, err := s.toca(t.Context(), ahora, s.Puestos(), hay...); n >= 0 || err != nil {
			t.Fatalf("minuto %d: %d %v", i, n, err)
		}
	}
}

// Sin nadie malo: a la mesa del que va el primero solo llegan él y uno que enseña desde dentro, por ejemplo por su cortafuegos. Los demás servidores ven en los registros que avanza. Antes ninguno abría otra, y la gente se quedaba sin dónde enseñar
// toda la semana. Ahora la esperan un DIA, y después abre el siguiente, uno solo. Si llegan a ella aunque sea un momento cada día, no: entonces también llega la gente.
func TestALaMesaDelPrimeroSoloLleganUnosPocos(t *testing.T) {
	for _, c := range []struct {
		que     string
		cada    int64 // cada cuántas horas llega cada uno a esa mesa, un minuto; 0 = nunca
		abren   int
		con     int
		minutos int64
	}{{"no llega nadie de fuera", 0, 1, 1, 24*60 + 10}, {"llegan un momento cada veinte horas", 20, 0, 0, 0}} {
		o, quien, _ := aDia(t, 6*unDia)
		abre := o.Semana.abre(30)
		primera := Mesa{Carrera: "la del primero", Abre: losPuestos()[quien[0]], Desde: 1000 * abre, Abrio: 1000 * (abre + 900), Paso: 9}
		var otros []*solas
		for sitio := 1; sitio < tipos.NumPuestos; sitio++ {
			s := conPuestos(o, quien[sitio])
			s.Avanzan = func(context.Context) ([]Mesa, bool) { return []Mesa{primera}, true }
			otros = append(otros, s)
		}
		var otra []Mesa // la que abra uno de ellos: a esa llegan todos
		abren, lleva := 0, -1
		for m := range int64(7*24*60 - 60) {
			ahora := time.Unix(abre+60*m, 0)
			o.reloj = func() time.Time { return ahora }
			for i, s := range otros {
				hay := otra
				if c.cada > 0 && (m+int64(i))%(60*c.cada) == 0 {
					hay = []Mesa{primera} // de las que ve, la que va antes
				}
				if i == lleva { // la suya: ya no mira si le toca
					continue
				}
				n, err := s.toca(t.Context(), ahora, s.Puestos(), hay...)
				if err != nil {
					t.Fatal(err)
				}
				if n < 0 {
					continue
				}
				lleva = i
				if abren++; i+1 != c.con || m != c.minutos {
					t.Errorf("%s: abre otra el que va el %d.º, a los %d minutos; esperaba el %d.º, a los %d", c.que, i+2, m, c.con+1, c.minutos)
				}
				otra = []Mesa{{Carrera: "otra", Abre: losPuestos()[n], Desde: 1000 * ahora.Unix()}}
			}
		}
		if abren != c.abren {
			t.Errorf("%s: abren %d de los otros ocho; esperaba %d", c.que, abren, c.abren)
		}
	}
}

// Un servidor vuelve con la carrera que abrió el lunes y dejó a las pocas horas. Hasta mitad de semana sigue con ella, aunque haya otra, porque va antes. Después, solo si no hay otra o si llevaba parada un momento: con un paso más duraría desde el
// lunes, se pagaría ella, y a los que llevan toda la semana en la otra no se les pagaría nada.
func TestSiVuelveTardeNoSigueConLaSuyaVieja(t *testing.T) {
	for _, c := range []struct {
		que    string
		van    int64 // segundos de la semana
		parada time.Duration
		otra   bool
		sigue  bool
	}{
		{"al segundo día", 2 * unDia, 40 * time.Hour, true, true},
		{"al quinto día, y hay otra en marcha", 5 * unDia, 110 * time.Hour, true, false},
		{"al quinto día, y no hay ninguna", 5 * unDia, 110 * time.Hour, false, true},
		{"al quinto día, tras reiniciarse", 5 * unDia, 20 * time.Minute, true, true},
	} {
		o, quien, empezo := aDia(t, c.van)
		de := func(sitio int) mesaDePega {
			return mesaDePega{nombre: strconv.Itoa(sitio), manifiesto: conocido, formato: "q4", abierta: true, paso: 9, desde: 1000 * (empezo + 60)}.abiertaPor(fmt.Sprintf("puesto %d", quien[sitio]))
		}
		s, datos := conPuestos(o, quien[0]), t.TempDir()
		d := guardarCarrera(t, datos, carpetaPropia, de(0))
		cuando := time.Now().Add(-c.parada)
		if err := os.Chtimes(filepath.Join(d, "apuntes.jsonl"), cuando, cuando); err != nil {
			t.Fatal(err)
		}
		if c.otra {
			s.Mesa.Buscador.Fijas = []string{de(5).abrir(t)}
		}
		x, err := leerCarpeta(d)
		if err != nil {
			t.Fatal(err)
		}
		if sigue := s.laMia(t.Context(), x, d); sigue != c.sigue {
			t.Errorf("%s: sigue con la suya: %v", c.que, sigue)
		}
	}
}

// enVivo es una red inventada, de cinco en cinco minutos: nueve servidores, cada uno con un puesto, que abren y siguen con las funciones de verdad (toca y elegir), y gente que va siempre a la que le dice elegir. malos son los puestos de quien
// hace trampas: abre la suya en cuanto puede, tres horas antes de la semana y a la vista, dice que lleva muchos pasos, y a mitad de semana abre otra con fecha de antes. cae dice si un servidor está apagado en ese momento.
type enVivo struct {
	semanas, suyas, leTocaban int // las que se pagarían a quien hace trampas, y en las que va antes que todos los demás
	abiertas                  int // por los honrados
	trabajo, pagado           int // ratos de la gente en carreras honradas, y los de la que se paga
}

func (v *enVivo) corre(t testing.TB, semanas int, malos []int, cae func(puesto int, ahora int64) bool) {
	o := &Orden{Semana: Semana{Genesis: 1_800_000_000, Dura: 7 * unDia}, Azar: azarDeRonda{}, Puesto: puestoDe}
	type carrera struct {
		Mesa
		mala           bool
		sitio          int
		ratos          int
		primero, hasta int64           // cuándo trabajó alguien en ella por primera y última vez
		copias         map[string]bool // los servidores que la llevan
		abrio          string
		muerta         bool
	}
	var s []*solas
	for i := range tipos.NumPuestos {
		s = append(s, conPuestos(o, i))
	}
	buscan := s[0].Mesa.Buscador
	w := o.Semana
	for e := int64(1); e <= int64(semanas); e++ {
		sitio, err := o.De(t.Context(), e)
		if err != nil {
			t.Fatal(err)
		}
		var hay []*carrera
		nueva := func(puesto int, desde int64, mala bool) *carrera {
			c := &carrera{Mesa: Mesa{Carrera: fmt.Sprintf("%064d", 1000*e+int64(len(hay))), Abre: losPuestos()[puesto], Desde: 1000 * desde, Paso: 999}, mala: mala, sitio: sitio[puesto], copias: map[string]bool{losPuestos()[puesto]: true}, abrio: losPuestos()[puesto]}
			hay = append(hay, c)
			return c
		}
		va := map[int]*carrera{}
		for ahora := w.abre(e) - 2*3600; ahora < w.abre(e+1); ahora += 300 {
			o.reloj = func() time.Time { return time.Unix(ahora, 0) }
			if ahora == w.abre(e)-2*3600 || ahora == w.Genesis+e*w.Dura+3*unDia {
				for _, m := range malos {
					nueva(m, w.Genesis+e*w.Dura-3*3600, true)
				}
			}
			var vivas []Mesa
			for _, c := range hay {
				arriba := c.mala
				for i := range s {
					arriba = arriba || va[i] == c && !cae(i, ahora)
				}
				if !c.mala && ahora-c.Desde/1000 < 3*3600 && cae(slices.Index(losPuestos(), c.abrio), ahora) {
					c.muerta = true // en las primeras horas nadie puede tomar el mando
				}
				if arriba && !c.muerta {
					vivas = append(vivas, c.Mesa)
				}
			}
			la := func(l []Mesa) *carrera {
				return hay[slices.IndexFunc(hay, func(c *carrera) bool { return c.Carrera == l[0].Carrera })]
			}
			l, _, err := buscan.elegir(t.Context(), vivas)
			for i := range s {
				if slices.Contains(malos, i) || cae(i, ahora) || ahora < w.abre(e) {
					continue
				}
				if err == nil {
					va[i] = la(l)
					if slices.Contains(losPuestos()[i:i+1], va[i].abrio) {
						s[i].nadie = time.Time{}
						continue
					}
				}
				if n, mal := s[i].toca(t.Context(), time.Unix(ahora, 0), s[i].Puestos(), l[:min(1, len(l))]...); mal != nil {
					t.Fatal(mal)
				} else if n >= 0 {
					va[i], s[i].nadie = nueva(n, ahora, false), time.Time{}
					v.abiertas++
				}
			}
			if err == nil { // la gente enseña donde le dicen
				c := la(l)
				if c.ratos++; c.primero == 0 {
					c.primero = ahora
				}
				c.hasta = ahora + 300
			}
		}
		// Se paga la que dicen las cuentas: de las que duraron un DIA, la del puesto que va antes; si no, la que más. Una de quien hace trampas dura lo que él diga.
		var vale *carrera
		dura := func(c *carrera) int64 {
			if c.mala {
				return w.Dura
			}
			return c.hasta - c.Desde/1000
		}
		for _, c := range hay {
			if !c.mala {
				v.trabajo += c.ratos
			}
			if !c.mala && c.ratos == 0 {
				continue
			}
			if vale == nil || (dura(c) >= unDia) != (dura(vale) >= unDia) && dura(c) >= unDia || dura(c) >= unDia && dura(vale) >= unDia && c.sitio < vale.sitio || dura(c) < unDia && dura(vale) < unDia && dura(c) > dura(vale) {
				vale = c
			}
		}
		if v.semanas++; vale != nil && vale.mala {
			v.suyas++
		} else if vale != nil {
			v.pagado += vale.ratos
		}
		primero := slices.Index(sitio[:], 0)
		if slices.Contains(malos, primero) {
			v.leTocaban++
		}
	}
}

// Quien abre siempre, antes que nadie y a la vista, se queda solo con las semanas en las que va el primero: una, dos o tres de cada nueve con uno, dos o tres puestos. Con la regla de antes eran todas, porque los demás servidores seguían la
// que veían en vez de abrir la suya. Y los honrados no abren más de una por semana.
func TestQuienAbreSiempreSoloSeLlevaSusSemanas(t *testing.T) {
	nadie := func(int, int64) bool { return false }
	for _, malos := range [][]int{nil, {4}, {4, 7}, {0, 4, 7}} {
		var v enVivo
		v.corre(t, 27, malos, nadie)
		t.Logf("con %d puestos: %+v", len(malos), v)
		if v.suyas != v.leTocaban || len(malos) > 0 && (v.leTocaban == 0 || v.leTocaban > 15) {
			t.Errorf("con %d puestos se lleva %d semanas de %d, y le tocaban %d", len(malos), v.suyas, v.semanas, v.leTocaban)
		}
		if v.abiertas != v.semanas-v.leTocaban || v.pagado != v.trabajo {
			t.Errorf("los honrados abren %d en %d semanas, y se pagan %d de %d ratos", v.abiertas, v.semanas-v.leTocaban, v.pagado, v.trabajo)
		}
	}
}

// conFirma pone delante de la mesa de pega de un puerto lo que esa no sabe hacer: probar con una firma quién abrió la carrera. De eso sale el número del puesto.
func conFirma(t testing.TB, puerto int) string {
	var u string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", puerto, r.URL.Path))
		if r.URL.Path == "/cabeza" {
			q, err = http.Get(fmt.Sprintf("http://127.0.0.1:%d/config", puerto))
		}
		if err != nil {
			http.Error(w, "apagada", http.StatusBadGateway)
			return
		}
		defer q.Body.Close()
		b, _ := io.ReadAll(q.Body)
		var m Mesa
		if r.URL.Path == "/cabeza" && m.leer(b) == nil {
			i, _ := puestoDe(m.Primera, 0)
			k := claveDe(fmt.Sprintf("puesto %d", i))
			c := map[string]any{"carrera": m.Carrera, "reto": r.URL.Query().Get("reto"), "apuntes": 0, "paso": 0, "anuncio": firmado(k, "enjambre/mesa", map[string]any{"carrera": m.Carrera, "url": u})}
			b, _ = json.Marshal(map[string]any{"firmada": firmado(k, "enjambre/cabeza", c)})
		}
		w.WriteHeader(q.StatusCode)
		w.Write(b)
	}))
	t.Cleanup(s.Close)
	u = s.URL
	return u
}

// Tres servidores de verdad, con sus mesas de pega, durante dos semanas. La primera la abre quien va antes, y los demás la siguen. La segunda, el que va antes está apagado: la abre el siguiente, y cuando vuelve abre la suya y todos pasan a
// ella. Entonces se pierde, porque se va en los primeros pasos, y los otros dos vuelven a la que habían dejado, por donde iba: no abren una tercera.
func TestLosServidoresAbrenYSiguenPorElOrden(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa")
	}
	busqueda, latido := cadaBusqueda, latidoMesa
	cadaBusqueda, latidoMesa = 300*time.Millisecond, 200*time.Millisecond
	defer func() { cadaBusqueda, latidoMesa = busqueda, latido }()
	d := t.TempDir()
	python := filepath.Join(d, "python")
	if err := os.WriteFile(python, []byte(programaDePega), 0o700); err != nil {
		t.Fatal(err)
	}
	const dura = 42
	semana := Semana{Genesis: time.Now().Unix() + 2, Dura: dura}
	nuevoOrden := func() *Orden { return &Orden{Semana: semana, Azar: azarDeRonda{}, Puesto: puestoDe} }
	o := nuevoOrden()
	var s0, s1 [9]int
	for semana.Genesis%3 != 0 { // que las dos rondas no dependan del segundo en que se pase la prueba
		semana.Genesis++
	}
	o.Semana = semana
	s0, _ = o.De(t.Context(), 0)
	s1, _ = o.De(t.Context(), 1)
	// El primero de la semana 1, el que va detrás de él entre los que no abren la 0, y el primero de la 0.
	en := func(s [9]int, n int) int { return slices.Index(s[:], n) }
	quien := []int{en(s0, 0), en(s1, 0), en(s1, 1)}
	if slices.Sort(quien); len(slices.Compact(slices.Clone(quien))) < 3 {
		quien = []int{en(s1, 0), en(s1, 1), en(s1, 2)}
	}
	mejor := func(s [9]int, l ...int) int {
		return slices.MinFunc(l, func(a, b int) int { return s[a] - s[b] })
	}
	var ojo sync.Mutex
	dicho, urls, puertos := map[int][]string{}, map[int]string{}, map[int]int{}
	var todas []string
	for _, i := range quien {
		puertos[i] = puertoSuyo(t)
		urls[i] = conFirma(t, puertos[i])
		todas = append(todas, urls[i])
	}
	a := aspirantes.Dentro()[1]
	enciende := func(i int) (apaga func()) {
		c := ConfigSolas{Semana: semana, Turno: time.Second, Puestos: func() map[int]Firmante { return map[int]Firmante{i: cuentaDePega(losPuestos()[i])} },
			NoLleva: func(_ context.Context, x int) bool { return !slices.Contains(quien, x) },
			Serie: func(context.Context) (*DeSerie, error) {
				return &DeSerie{Aspirante: &a, Semana: semana, Fichas: [][]byte{[]byte(a.Manifiesto)}, Azar: func(context.Context) (uint64, []byte, error) { return 77, make([]byte, 32), nil }}, nil
			},
			Sigue: func(context.Context) (string, string, int, bool) {
				if p := UltimaAcabada(filepath.Join(d, fmt.Sprint(i)), func(Mesa) string { return "" }); p != nil {
					return p.Carrera, p.Huella, p.Paso, true
				}
				return "", "", 0, false
			},
			Mesa: ConfigMesa{Datos: filepath.Join(d, fmt.Sprint(i)), URL: urls[i], Puerto: puertos[i], Prueba: &Prueba{Python: python, Codigo: d, Disco: 1},
				Buscador: &Buscador{Local: true, Fijas: todas, Cual: func() Ensenada { return Ensenada{Aspirante: a.ID()} }, Paga: func(Mesa) string { return "" }, Orden: nuevoOrden()},
				Dice: func(s string) {
					ojo.Lock()
					defer ojo.Unlock()
					dicho[i] = append(dicho[i], fmt.Sprintf("%5.1f %s", time.Since(time.Unix(semana.Genesis, 0)).Seconds(), s))
				}}}
		c.Mesa.Buscador.Orden.Semana = semana
		ctx, cancela := context.WithCancel(t.Context())
		fin := make(chan struct{})
		go func() { defer close(fin); _ = LlevarSolas(ctx, c) }()
		return sync.OnceFunc(func() { cancela(); <-fin })
	}
	cuenta := func() (s string) {
		ojo.Lock()
		defer ojo.Unlock()
		for i, l := range dicho {
			s += fmt.Sprintf("--- el puesto %d\n%s\n", i, strings.Join(l, "\n"))
		}
		return s
	}
	// hasta que todos esos lleven la misma carrera, y cumpla eso
	hasta := func(que string, plazo float64, f func(Mesa) bool, l ...int) (m Mesa) {
		t.Helper()
		for {
			van, bien := map[string]bool{}, true
			for _, i := range l {
				x, err := estaMesa(t.Context(), fmt.Sprintf("http://127.0.0.1:%d", puertos[i]))
				if err != nil {
					bien = false
					break
				}
				m, van[x.Carrera] = x, true
			}
			if bien && len(van) == 1 && f(m) {
				return m
			}
			if time.Since(time.Unix(semana.Genesis, 0)).Seconds() > plazo {
				t.Fatalf("no llega: %s\n%s", que, cuenta())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	de := func(i int) func(Mesa) bool { return func(m Mesa) bool { return m.Primera == losPuestos()[i] } }
	apaga := map[int]func(){}
	for _, i := range quien {
		apaga[i] = enciende(i)
	}
	defer func() {
		for _, f := range apaga {
			f()
		}
	}()
	primera := hasta("la primera la abre quien va antes, y la siguen los demás", 18, de(mejor(s0, quien...)), quien...)
	time.Sleep(time.Until(time.Unix(semana.Genesis+dura/2, 0)))
	if m := hasta("y en ella siguen", dura/2+1, de(mejor(s0, quien...)), quien...); m.Carrera != primera.Carrera {
		t.Errorf("a mitad de semana llevan otra\n%s", cuenta())
	}
	antes := mejor(s1, quien...)
	apaga[antes]()
	quedan := slices.DeleteFunc(slices.Clone(quien), func(i int) bool { return i == antes })
	dejada := hasta("la segunda la abre el siguiente, porque el que va antes está apagado", dura+12, func(m Mesa) bool { return de(mejor(s1, quedan...))(m) && m.Carrera != primera.Carrera && m.Paso > 2 }, quedan...)
	apaga[antes] = enciende(antes)
	suya := hasta("el que va antes vuelve y abre la suya, y pasan todos", dura+24, func(m Mesa) bool { return de(antes)(m) && m.Paso > 0 }, quien...)
	paso := leerPaso(t, filepath.Join(d, fmt.Sprint(quedan[0])), dejada.Carrera)
	if err := os.WriteFile(filepath.Join(d, "perdida-"+suya.Carrera), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	apaga[antes]()
	otra := hasta("se pierde la del que va antes, y los otros vuelven a la que dejaron", 2*dura-1, func(m Mesa) bool { return m.Carrera == dejada.Carrera && m.Paso > paso }, quedan...)
	t.Logf("dejaron la otra en el paso %d y la siguen por el %d", paso, otra.Paso)
}

// puertoSuyo busca uno libre para una mesa de prueba, de los que el sistema no da a cualquiera que salga a la red: si no, mientras esa mesa se abre y se cierra se lo puede quedar otro programa.
func puertoSuyo(t testing.TB) int {
	for range 1000 {
		p := 20000 + rand.N(12000)
		if l, err := net.Listen("tcp4", fmt.Sprintf(":%d", p)); err == nil {
			l.Close()
			return p
		}
	}
	t.Fatal("no hay ningún puerto libre")
	return 0
}

// leerPaso es por dónde iba una carrera guardada.
func leerPaso(t testing.TB, datos, carrera string) int {
	for _, d := range Carreras(datos) {
		if m, err := leerCarpeta(d); err == nil && m.Carrera == carrera {
			return m.Paso
		}
	}
	t.Fatal("no está guardada")
	return 0
}

// Con servidores que se caen también. Cada uno, una vez por semana y un día de media: los demás siguen la carrera, o la abre el siguiente, y se paga casi todo lo que se trabaja. Y al que hace trampas le siguen tocando las semanas en las que va
// antes que los que llevan mesa: con tres que la lleven, una de cada tres.
func TestConServidoresQueSeCaenSePagaCasiTodo(t *testing.T) {
	const semanas = 40
	for _, c := range []struct {
		que         string
		malos       []int
		llevan      int
		pagado, mas float64 // qué parte de lo trabajado se paga como poco, y qué parte de las semanas se lleva como mucho quien hace trampas
	}{
		{"los nueve llevan mesa", nil, 9, .96, 0},
		{"solo tres llevan mesa", nil, 3, .96, 0},
		{"uno de los nueve hace trampas", []int{4}, 9, .96, .25},
		{"uno de los tres que llevan mesa hace trampas", []int{1}, 3, .96, .5},
	} {
		r, caido := rand.New(rand.NewPCG(1, 2)), [9][(semanas + 3) * 7 * 24]bool{}
		for i := range caido {
			for h := r.ExpFloat64() * 168; int(h) < len(caido[i]); {
				fin := h + r.ExpFloat64()*24
				for x := int(h); x < min(int(fin), len(caido[i])); x++ {
					caido[i][x] = true
				}
				h = fin + r.ExpFloat64()*168
			}
		}
		var v enVivo
		v.corre(t, semanas, c.malos, func(puesto int, ahora int64) bool {
			return puesto >= c.llevan || caido[puesto][(ahora-1_800_000_000)/3600]
		})
		pagado, suyas := float64(v.pagado)/float64(v.trabajo), float64(v.suyas)/semanas
		t.Logf("%s: se paga el %.1f %% de lo trabajado, abren %.2f por semana, y quien hace trampas se lleva el %.0f %%", c.que, 100*pagado, float64(v.abiertas)/semanas, 100*suyas)
		if pagado < c.pagado || suyas > c.mas {
			t.Errorf("%s: se paga el %.1f %%, y se lleva el %.0f %%", c.que, 100*pagado, 100*suyas)
		}
	}
}

package asiento

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// noFirma hace que un puesto se niegue a todo lo que le propongan.
func (y *partida) noFirma(i int) {
	h := *y.mano[i].Load()
	var z http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/propuestas" {
			http.Error(w, "no", http.StatusConflict)
			return
		}
		h.ServeHTTP(w, r)
	})
	y.mano[i].Store(&z)
}

// Ataque: una semana honrada, que conocen todos, lleva el plazo sin pagarse, y le toca proponer a uno que no la abrió. Con una versión escrita a solas, que cumple todas las reglas, se la quedaba él: se la firmaban los nueve. A solas solo se puede separar de
// ella tomando el mando, sin que conste que le siguiera la gente, y eso va detrás de la de verdad. Tampoco le vale decir que de la honrada él sigue otra cadena, corta, y que por eso va antes una suya.
func TestPasadoElPlazoNadieSeQuedaLaSemanaDeOtro(t *testing.T) {
	t.Parallel()
	gente := []string{"a", "b", "c"}
	for _, que := range []string{"con pocos votos", "en los primeros pasos", "detrás del último", "de la honrada tiene otra", "sin sitio para guardar los ficheros"} {
		y := nuevaPartida(t, laRegla)
		ctx, malo := t.Context(), y.p[4]
		h := y.anda(y.abreEn("la honrada", y.p[0], 0), false, 100, gente, .05)
		var suya *falsa.Carrera // lo que propone
		var de *falsa.Carrera   // y lo que dice que tiene de la honrada
		sigue := []float64{.2, .4, .6, .8, .95}
		switch que {
		case "con pocos votos", "sin sitio para guardar los ficheros":
			y.anda(h, false, 100, gente, .2)
			suya = h.Rama(t.TempDir())
			suya.RelevoDePocos(y.ms(0, .3), y.r.Puestos[malo])
			y.anda(suya, true, 50_000, suyas, .35, .6, .9)
			sigue = sigue[1:]
		case "en los primeros pasos": // y dura más que la de verdad
			suya = h.Rama(t.TempDir())
			suya.RelevoPronto(y.ms(0, .06), y.r.Puestos[malo])
			y.anda(suya, true, 50_000, suyas, .1, .6, .99)
		case "detrás del último": // la mesa se apagó antes de acabar la semana, y esto no se lo ha enseñado a nadie
			y.anda(h, false, 100, gente, sigue...)
			suya, sigue = h.Rama(t.TempDir()), nil
			suya.RelevoDePocos(y.ms(0, .96), y.r.Puestos[malo])
			y.anda(suya, true, 50_000, suyas, .97, .99)
		default:
			de = h.Rama(t.TempDir())
			de.RelevoDePocos(y.ms(0, .06), y.r.Puestos[malo])
			y.anda(de, true, 10, suyas, .07)
			suya = y.anda(y.abreEn("la del malo", malo, 0), true, 50_000, suyas, .05, .5, .97)
		}
		y.anda(h, sigue != nil, 100, gente, sigue...)
		y.epoca(0, y.nodos(3))
		y.todas(y.u[0], y.sirve(h))
		y.quieto[malo].Store(true)
		y.alCorte(0)
		y.pasos(3, time.Second)
		y.reloj.en(y.plazo(), 0)
		y.pasos(1, time.Second)
		for i, a := range y.as {
			if l, err := a.elegir(ctx, 0); err != nil || l.x == nil || l.x.Ultimo != h.Ultimo() {
				t.Fatalf("%s: la prueba no empieza como tiene que empezar: el puesto %d paga %+v (%v)", que, i+1, l.x, err)
			}
		}
		for i := range y.as {
			if strings.HasPrefix(que, "sin sitio") { // ya la ha comprobado cada uno, y la siguen todos
				y.sueltaFicheros(i, h)
			}
		}
		y.leToca(malo)
		p := y.conLa(malo, suya)
		y.enSuPuerta(malo, suya, de)
		firman := 1
		for j, a := range y.as {
			if j == malo {
				continue
			}
			var z *Rechazo
			if _, err := a.FirmarPropuesta(ctx, p, false); err == nil {
				firman++
			} else if !errors.As(err, &z) || z.Codigo != codRegistros || z.IDs[0] != h.ID {
				t.Errorf("%s: el puesto %d no firma, y no dice que va antes la honrada: %v", que, j+1, err)
			}
		}
		if firman > 1 {
			t.Errorf("%s: con una semana que no es suya, al malo le firman %d", que, firman)
		}
		y.noFirma(malo)
		y.quieto[malo].Store(false)
		y.hastaPagada(0, 90)
		if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != h.Ultimo() {
			t.Errorf("%s: se paga %+v", que, r.Ensenado)
		}
	}
}

// sueltaFicheros borra de un puesto lo que escribieron los equipos de una carrera, como cuando queda poco disco.
func (y *partida) sueltaFicheros(i int, c *falsa.Carrera) {
	l, _ := filepath.Glob(filepath.Join(y.banco.dir, fmt.Sprintf("carreras%d", i), c.ID, premios.DRespuestas, "*"))
	for _, f := range l {
		os.Remove(f)
	}
	if len(l) == 0 {
		y.t.Errorf("el puesto %d no tenía ficheros", i+1)
	}
}

// Ataque: un servidor con tres puestos tiene poco disco, y borra lo que escribieron los equipos de lo que ya ha comprobado. El malo le enseña solo a él una carrera que va antes que la de todos, y después ya no da los ficheros. Los tres se negaban a la de los demás por
// una que nadie podía comprobar, y con el malo eran cuatro: no se pagaba ninguna.
func TestNadieSeNiegaPorUnaQueNadiePuedeComprobar(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	malo := y.p[0]
	c := y.anda(y.abreEn("la del malo", malo, 0), true, 300, suyas, .01, .5, .9)
	var calla atomic.Bool
	u := y.sirve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fichero" && calla.Load() {
			http.NotFound(w, r)
			return
		}
		c.ServeHTTP(w, r)
	}))
	y.reparteA(malo, 0, []int{3, 5}, [][]string{{y.u[0], u}, {y.u[0]}})
	calla.Store(true)
	for i := range y.as {
		if _, ok := y.g[i].La(c.ID); ok {
			y.sueltaFicheros(i, c)
		}
	}
	n := y.enUnaVuelta()
	if n == 0 {
		t.Fatal("en una vuelta de los nueve no se publica nada")
	}
	t.Logf("publicada en el intento %d", n)
	y.quieto[malo].Store(false)
	y.hastaPagada(0, 60)
	if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != y.buena.Ultimo() {
		t.Errorf("se paga %+v", r.Ensenado)
	}
}

// reparteA enseña a cada puesto lo suyo justo al pasar el plazo, sin que les dé tiempo a copiarse, y cada uno deja dicho lo que pagaría. Los grupos, por orden, de los puestos que quedan: el malo no hace nada, ni firma, y algunos están apagados.
func (y *partida) reparteA(malo, apagados int, grupos []int, mesas [][]string) {
	y.t.Helper()
	y.epoca(0, y.nodos(3))
	y.reloj.en(y.plazo(), 0)
	y.quieto[malo].Store(true)
	y.noFirma(malo)
	g := 0
	for i, a := range y.as {
		if i == malo {
			continue
		} else if apagados > 0 {
			y.apagado[i].Store(true)
			apagados--
			continue
		}
		for ; grupos[g] == 0; g++ {
		}
		grupos[g]--
		y.mesas[i] = mesas[g]
		y.ensenale(i)
		if l, err := a.elegir(y.t.Context(), 0); err != nil || l.x == nil {
			y.t.Fatalf("la prueba no empieza como tiene que empezar: el puesto %d paga %+v (%v)", i+1, l.x, err)
		}
	}
	y.reloj.mas(y.as[0].t.Gracia + time.Second) // lo que supieron hace un momento no lo exigen
}

// enUnaVuelta da vueltas hasta que se publique, y dice en cuántos intentos. Tiene que ser en los que tarda en tocarles a los nueve.
func (y *partida) enUnaVuelta() int {
	y.t.Helper()
	t0, intento := y.reloj.ahora(), y.as[1].t.Intento
	for {
		y.pasos(1, 8*time.Second)
		van := y.reloj.ahora().Sub(t0)
		if f, err := y.mem.Pendiente(y.t.Context()); err == nil && f.Hay && f.Informe.Epoca == 0 {
			return 1 + int(van/intento)
		} else if p, _ := y.mem.ProximaEpoca(y.t.Context()); p > 0 {
			y.t.Fatal("la prueba no dice nada: ya estaba pagada")
		} else if van > tipos.NumPuestos*intento {
			return 0
		}
	}
}

// Que la cadena que no tomó nadie vaya antes que la que tomó otra mesa no puede servir para volver a pararlo todo. La carrera es del malo: escribe las que quiera, con relevos y sin ellos, y enseña a cada puesto una. En cada caso, con una regla que no saliera de un solo
// orden cada grupo se negaría a lo de otro, y a nadie le firmarían seis. En menos de una vuelta se paga.
func TestConCadenasTomadasYSinTomarHayUnaQueFirmanTodos(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		que      string
		apagados int
		grupos   []int
	}{
		{"una que se para, y la misma con un relevo detrás", 0, []int{4, 4}},
		{"una que tomó otra mesa con pocos votos, otra más corta que no, y otra carrera suya", 1, []int{3, 2, 2}},
		{"lo mismo, y la tomó en los primeros pasos", 1, []int{3, 2, 2}},
	} {
		y := nuevaPartida(t, laRegla)
		malo := y.p[0]
		c := y.anda(y.abreEn("la del malo", malo, 0), false, 300, suyas, .01, .02)
		tomada, sin := c.Rama(t.TempDir()), c.Rama(t.TempDir())
		otra := y.anda(y.abreEn("otra del malo", malo, 0), false, 300, suyas, .01, .5)
		switch {
		case x.apagados == 0:
			y.anda(sin, false, 300, suyas, .5)
			tomada = sin.Rama(t.TempDir())
			tomada.RelevoDePocos(y.ms(0, .6), y.alumno("cualquiera"))
		case strings.Contains(x.que, "primeros"):
			tomada.RelevoPronto(y.ms(0, .03), y.alumno("cualquiera"))
			y.anda(sin, false, 300, suyas, .4)
		default:
			y.anda(tomada, false, 300, suyas, .6)
			tomada.RelevoDePocos(y.ms(0, .65), y.alumno("cualquiera"))
			y.anda(sin, false, 300, suyas, .4)
		}
		y.anda(tomada, true, 300, suyas, .7, .9)
		y.ramas = []*falsa.Carrera{tomada, sin, otra}
		y.reparteA(malo, x.apagados, x.grupos, [][]string{{y.u[0], y.sirve(tomada)}, {y.u[0], y.sirve(sin)}, {y.u[0], y.sirve(otra)}})
		n := y.enUnaVuelta()
		if n == 0 {
			t.Errorf("%s: en una vuelta de los nueve no se publica nada", x.que)
			for i := range y.as {
				if i != malo && !y.apagado[i].Load() {
					n, porque := y.propone(i)
					t.Logf("al puesto %d le firman %d: %v", i+1, n, porque)
				}
			}
			continue
		}
		t.Logf("%s: publicada en el intento %d", x.que, n)
		y.quieto[malo].Store(false)
		y.hastaPagada(0, 60)
		y.iguales(0)
	}
}

// quejica es un puesto malo. No firma nada, y a cada uno que propone le contesta que antes va otra carrera suya, de la que le da una cadena distinta a cada uno, y lo que escribieron los equipos, una sola vez: a quien la pida primero.
type quejica struct {
	y     *partida
	h     http.Handler
	w     []*falsa.Carrera // la 0 es la que enseña a todos; las demás, una por puesto
	mu    sync.Mutex
	dados map[string]bool
	n     int // veces que se ha quejado
}

func (m *quejica) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	pre := "/v1/carrera/" + m.w[0].ID
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/propuestas":
		var c cuerpoSobre
		var p tipos.Propuesta
		cuerpo := io.Reader(r.Body)
		if r.Header.Get("Content-Encoding") == "gzip" {
			cuerpo, _ = gzip.NewReader(r.Body)
		}
		json.NewDecoder(cuerpo).Decode(&c)
		s, _ := sobre.AbrirEn(c.Sobre, tipos.TPropuesta, &p)
		quien, _ := m.y.r.Reglas.Puesto(s.Quien)
		m.mu.Lock()
		m.n++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(cuerpoError{Error: codRegistros, Detalle: "va antes otra", IDs: []string{m.w[0].ID, m.w[1+quien].Ultimo()}})
	case r.URL.Path == "/v1/carreras" && m.y.reloj.ahora().Unix() >= m.y.plazo(): // desde el plazo dice que la tiene
		z := httptest.NewRecorder()
		m.h.ServeHTTP(z, r)
		var l carreras.Lista
		json.Unmarshal(z.Body.Bytes(), &l)
		l.Carreras = append(l.Carreras, carreras.EnLista{ID: m.w[0].ID, Apuntes: 1, Ultimo: m.w[0].Ultimo()})
		json.NewEncoder(w).Encode(l)
	case strings.HasPrefix(r.URL.Path, pre):
		c := m.w[0]
		if i := slices.IndexFunc(m.w, func(x *falsa.Carrera) bool { return r.URL.Query().Get("apunte") == x.Ultimo() }); i > 0 {
			c = m.w[i]
		}
		if ruta := c.Ultimo() + r.URL.Query().Get("ruta"); strings.Contains(ruta, "respuestas") {
			m.mu.Lock()
			ya := m.dados[ruta]
			m.dados[ruta] = true
			m.mu.Unlock()
			if ya {
				http.NotFound(w, r)
				return
			}
		}
		http.StripPrefix(pre, c).ServeHTTP(w, r)
	default:
		m.h.ServeHTTP(w, r)
	}
}

// Ataque: a tres puestos les enseña de su carrera una cadena de la que esconde lo que escribieron los equipos, y a cinco, otra entera. Pasado el plazo les toca primero a los tres, a los que no les firman seis, y a cada uno le dice que antes va otra suya, que solo él va a
// poder comprobar. Si le hicieran caso, cada uno se quedaría atado a algo a lo que nadie más podría decir que sí, y no se volvería a pagar nada. A lo que propone uno no lo cambia nadie, y se paga en cuanto le toca al cuarto. Tampoco se comprueba nada por una queja. Y da
// igual que antes, cuando le tocaba a él, se la hubiera propuesto a cada uno.
func TestUnaQuejaNoAtaANadie(t *testing.T) {
	t.Parallel()
	for _, antes := range []bool{false, true} {
		y := nuevaPartida(t, laRegla)
		ctx, malo := t.Context(), y.p[0]
		tronco := y.anda(y.abreEn("la del malo", malo, 0), false, 300, suyas, .01)
		larga, otra := tronco.Rama(t.TempDir()), tronco.Rama(t.TempDir())
		for n := range 40 {
			f := .02 + .96*float64(n)/40
			y.anda(larga, n == 39, 300, suyas, f)
			y.anda(otra, n == 39, 301, suyas, f)
		}
		y.ramas = []*falsa.Carrera{larga, otra}
		// La otra carrera suya dura un poco más que la primera: va antes.
		m := &quejica{y: y, w: []*falsa.Carrera{y.anda(y.abreEn("la segunda del malo", malo, 0), false, 10, suyas, .011)}, dados: map[string]bool{}}
		for g := range tipos.NumPuestos {
			m.w = append(m.w, y.anda(m.w[0].Rama(t.TempDir()), true, 10+g, suyas, .5, .995))
		}
		y.epoca(0, y.nodos(3))
		y.quieto[malo].Store(true)
		primero := proponente(0, y.as[1].intento(0, y.plazo()))
		if antes { // empieza cuando le toca a él, y los tres son los siguientes
			primero = malo + 1
		}
		buena, esconde, l := y.u[0], mesaQueEsconde(t, otra), y.sirve(larga)
		for i := range y.as {
			if i == malo {
				continue
			}
			if y.mesas[i] = []string{buena, l}; (i+tipos.NumPuestos-primero)%tipos.NumPuestos < 3 {
				y.mesas[i][1] = esconde
			}
			y.ensenale(i)
		}
		y.alCorte(0)
		if x := y.tienen(); !slices.Equal(x, []int{5, 3}) {
			t.Fatalf("la prueba no empieza como tiene que empezar: %v", x)
		}
		y.reloj.en(y.plazo(), 0)
		m.h = y.as[malo].Rutas()
		var h http.Handler = m
		y.mano[malo].Store(&h)
		if antes {
			y.leToca(malo)
			for i, a := range y.as {
				if i != malo {
					if l, err := a.elegir(ctx, 0); err != nil || l.x == nil || l.x.Carrera == m.w[0].ID {
						t.Fatalf("la prueba no empieza como tiene que empezar: el puesto %d paga %+v (%v)", i+1, l.x, err)
					}
					if _, err := a.FirmarPropuesta(ctx, y.conLa(malo, m.w[1+i]), false); err != nil {
						t.Errorf("el puesto %d no firma la que solo le enseña a él: %v", i+1, err)
					}
				}
			}
			y.leToca(primero % tipos.NumPuestos)
		}
		n := y.enUnaVuelta()
		if n == 0 {
			t.Errorf("antes=%v: un solo puesto lo para todo", antes)
		}
		for i, a := range y.as {
			a.plazos.mu.Lock()
			if x := a.plazos.fijas[0]; x.carrera == m.w[0].ID {
				t.Errorf("antes=%v: por lo que le dice el malo, el puesto %d se queda con %.12s… hasta %.12s…", antes, i+1, x.carrera, x.ultimo)
			}
			a.plazos.mu.Unlock()
			if _, err := y.g[i].Hecha(m.w[0].ID, m.w[1+i].Ultimo(), y.ms(0, 0), y.ms(0, 1)); i != malo && !antes && !errors.Is(err, carreras.ErrSinComprobar) && !errors.Is(err, premios.ErrFaltan) {
				t.Errorf("el puesto %d ha comprobado otra cadena por una queja (%v)", i+1, err)
			}
		}
		if n == 0 {
			continue
		}
		t.Logf("antes=%v: publicada en el intento %d, con %d quejas", antes, n, m.n)
		y.quieto[malo].Store(false)
		y.hastaPagada(0, 60)
		if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != larga.Ultimo() {
			t.Errorf("antes=%v: se paga %+v", antes, r.Ensenado)
		}
	}
}

// Ataque: cuando le toca, el malo propone a cada puesto una cadena que no acaba de dar, y no cuelga. Mientras, ese puesto no miraba lo que le proponían los dos siguientes, y eso en cada vuelta: si la que va antes la tenían solo ellos, no se pagaba nunca. Lo de uno no hace
// esperar a los demás, y nadie tiene a un puesto mirando lo suyo más de lo que se espera una firma.
func TestQuienNoAcabaDeDarSuCadenaNoHaceEsperarALosDemas(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.separa(3, 40)
	malo := y.p[0]
	y.reparte(5, 4)
	y.reloj.en(y.plazo(), 0)
	y.leToca(malo)
	cuerpo, _ := json.Marshal(cuerpoSobre{y.conLa(malo, y.ramas[2])})
	h := *y.mano[malo].Load()
	var mudo http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/carrera/") {
			<-r.Context().Done()
			return
		}
		h.ServeHTTP(w, r)
	})
	y.mano[malo].Store(&mudo)
	var g sync.WaitGroup
	for i, a := range y.as {
		if a.t.Firmar = 6 * time.Second; i != malo {
			g.Go(func() {
				if r, err := http.Post(y.srv[i].URL+"/v1/propuestas", "application/json", strings.NewReader(string(cuerpo))); err == nil {
					r.Body.Close()
				}
			})
		}
	}
	time.Sleep(time.Second) // que todos la estén mirando
	t0, otro := time.Now(), (malo+1)%tipos.NumPuestos
	y.as[otro].t.Firmar = 3 * time.Second // menos de lo que les queda con la del malo
	if n, porque := y.propone(otro); n < tipos.NumPuestos-1 {
		t.Errorf("al siguiente le firman %d: %v", n, porque)
	}
	t.Logf("al siguiente le firman en %v", time.Since(t0).Round(time.Millisecond))
	acaban := make(chan bool)
	go func() { g.Wait(); close(acaban) }()
	select {
	case <-acaban:
	case <-time.After(40 * time.Second):
		t.Error("los demás siguen mirando lo del malo")
	}
}

package carreras

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
)

// reloj es uno que se pone en hora a mano, y que avanza un poco cada vez que se mira.
type reloj struct{ ms atomic.Int64 }

func (r *reloj) ahora() time.Time { return time.UnixMilli(r.ms.Add(1)) }

func conRelevo(t *testing.T, fichero string) bool {
	b, err := os.ReadFile(fichero)
	if err != nil {
		t.Error(err)
	}
	return bytes.Contains(b, []byte("enjambre/relevo"))
}

// sinRelevos es la regla de la carrera en una en la que nadie ha votado otra mesa: el relevo que aparezca se lo ha inventado alguien, y esa cadena pierde siempre.
func sinRelevos(t *testing.T) func(*Config) {
	return func(x *Config) {
		x.Reservada = delPuesto("puesto")
		x.Cumple = func(_ context.Context, _, f string) (bool, error) { return !conRelevo(t, f), nil }
		x.Mejor = func(_ context.Context, _, una, otra string) (bool, error) {
			return conRelevo(t, una) && !conRelevo(t, otra), nil
		}
	}
}

// esconde es una mesa que no da lo que escribieron los equipos.
func esconde(c http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "respuestas") {
			http.NotFound(w, r)
			return
		}
		c.ServeHTTP(w, r)
	})
}

func sirve(t *testing.T, h http.Handler) string {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func (g *Guarda) pasaPor(t *testing.T, us ...string) {
	t.Helper()
	g.c.Mesas = mesas(us...)
	g.Paso(t.Context())
}

func (g *Guarda) ultimoDe(id string) string {
	u, ok := g.La(id)
	if !ok {
		return ""
	}
	return u.Registros.Ultimo()
}

// Ataque: una persona sin puesto enseña una carrera honrada en marcha con más de treinta pasos suyos detrás, y no da los ficheros que nombran, así que nadie podría comprobarla. No entra ninguno, con relevo inventado o sin él, y la de verdad sigue. Ni uno solo, aunque quien lo hace tenga un
// puesto y abra otra carrera que dice que parte de ahí.
func TestUnaColaInventadaNoEntra(t *testing.T) {
	a, b, listo := quien("a"), quien("b"), quien("cualquiera")
	for _, caso := range []struct {
		que   string
		pasos int
		de    func(buena *falsa.Carrera) *falsa.Carrera
	}{
		{"con un relevo que no ha votado nadie", maxAtras + 1, func(buena *falsa.Carrera) *falsa.Carrera {
			mala := buena.Rama(t.TempDir())
			mala.Relevo(1001, listo)
			return mala
		}},
		{"sin relevo", maxAtras + 1, func(buena *falsa.Carrera) *falsa.Carrera { return buena.RamaDe(t.TempDir(), listo) }},
		{"un solo paso, y una carrera que parte de él", 1, func(buena *falsa.Carrera) *falsa.Carrera {
			mala := buena.Rama(t.TempDir())
			mala.Relevo(1001, listo)
			return mala
		}},
	} {
		t.Run(caso.que, func(t *testing.T) {
			buena := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
			buena.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
			mala := caso.de(buena)
			for i := range int64(caso.pasos) {
				mala.Paso(1002+i, false, []falsa.Aporte{{Quien: listo, Fichas: 1000, Por: quien("otra suya")}})
			}
			suya := mala.Tras(t.TempDir(), "la que la sigue", quien("puesto 2"), 1+caso.pasos)
			suya.Paso(1100, false, []falsa.Aporte{{Quien: a, Fichas: 2, Por: b}})
			g := guarda(t, &comprobadorFalso{}, func(x *Config) {
				sinRelevos(t)(x)
				x.Ahora, x.Reservada = relojEn(1200), delPuesto("puesto", "puesto 2")
			})
			g.pasaPor(t, sirve(t, esconde(mala)))
			if u, ok := g.La(buena.ID); !ok || len(u.Registros.Cadena) != 1 {
				t.Fatalf("de la inventada se quedan %d apuntes", len(u.Registros.Cadena))
			}
			g.pasaPor(t, sirve(t, esconde(suya)))
			buena.Paso(1150, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
			buena.Paso(1160, true, []falsa.Aporte{{Quien: b, Fichas: 100, Por: a}})
			g.pasaPor(t, sirve(t, buena), sirve(t, esconde(mala)))
			if s, err := g.Semana(t.Context(), buena.ID, buena.Ultimo(), 0, 9000); err != nil || s.T != 300 {
				t.Errorf("la de verdad no se puede pagar: %+v %v", s, err)
			}
		})
	}
}

// Ataque: los ajustes de una carrera son públicos desde que se abre, y su primer paso tarda unos minutos. Quien los copia y les pone detrás un apunte suyo no se queda con su nombre.
func TestElPrimerPasoEsDeQuienLaAbre(t *testing.T) {
	a, b := quien("a"), quien("b")
	for _, conUnPaso := range []bool{true, false} {
		buena := falsa.Abierta(t.TempDir(), "una", quien("puesto"), 900)
		mala := buena.RamaDe(t.TempDir(), quien("cualquiera"))
		if conUnPaso {
			mala.Paso(950, false, nil)
		} else {
			mala.Relevo(950, quien("cualquiera"))
		}
		g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Reservada, x.Ahora = delPuesto("puesto"), relojEn(1000) })
		g.pasaPor(t, sirve(t, mala))
		if _, ok := g.La(buena.ID); ok {
			t.Error("guarda con su nombre lo que ha firmado otro")
		}
		buena.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		if g.pasaPor(t, sirve(t, buena)); g.ultimoDe(buena.ID) != buena.Ultimo() {
			t.Error("y la de verdad ya no entra")
		}
	}
}

// Ataque: la versión escrita por adelantado. Detrás del último paso de verdad, un relevo con fecha de dentro de un rato y el resto de la semana escrito a solas: cuando llegara su hora cumpliría las reglas. No se guarda nada que vaya más de cinco minutos por delante, tampoco de la mesa que manda,
// y lo de antes sí entra.
func TestNadaDeDentroDeUnRato(t *testing.T) {
	a, b, listo := quien("a"), quien("b"), quien("x1")
	buena := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	buena.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: listo, Fichas: 10, Por: b}})
	suya := buena.Rama(t.TempDir())
	suya.Relevo(1_000_000, listo)
	for i := range int64(31) {
		suya.Paso(1_001_000+1000*i, false, nil)
	}
	var r reloj
	r.ms.Store(1100)
	miradas := 0
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		sinRelevos(t)(x)
		x.Ahora = r.ahora
		x.Cumple = func(context.Context, string, string) (bool, error) { miradas++; return true, nil } // cuando llegue su hora cumpliría las reglas
	})
	m, s := sirve(t, buena), sirve(t, suya)
	g.pasaPor(t, m, s)
	buena.Paso(300_000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}}) // una mesa con el reloj cinco minutos adelantado
	g.pasaPor(t, s, m)
	buena.Paso(400_000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	buena.Paso(800_000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}}) // y esta, demasiado
	r.ms.Store(450_000)
	g.pasaPor(t, s, m)
	if u, _ := g.La(buena.ID); len(u.Registros.Cadena) != 3 || u.Registros.Cadena[2].Ms != 400_000 || miradas != 0 {
		t.Fatalf("tiene %d apuntes, y se ha preguntado por el relevo %d veces", len(u.Registros.Cadena), miradas)
	}
	g.mu.Lock()
	if len(g.gastos) != 0 {
		t.Error("por ir adelantado el reloj se le apunta como si hiciera perder el tiempo: ", g.gastos)
	}
	g.mu.Unlock()
	r.ms.Store(940_000)
	if g.pasaPor(t, m, s); miradas != 0 { // por un relevo no se pregunta ni un minuto antes: diría que no, y quien lo enseña no tiene la culpa
		t.Error("se pregunta por un relevo antes de su hora")
	}
	r.ms.Store(2_000_000)
	if g.pasaPor(t, m, s); g.ultimoDe(buena.ID) != buena.Ultimo() || miradas != 1 {
		t.Error("no sigue la de verdad, o no se ha preguntado por el relevo: ", miradas)
	}
	if g.esBuena(s) { // no ha traído nunca nada
		t.Error("a quien la enseña se le da todo el tiempo")
	}
}

// Un relevo que de verdad votó la gente entra, con lo que la mesa nueva cierra después. Saber si vale puede tardar minutos: mientras, los demás siguen, no se pregunta dos veces por el mismo, y aunque la visita se acabe antes, la siguiente se lo encuentra hecho.
func TestUnRelevoDeVerdad(t *testing.T) {
	a, b := quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	una.Relevo(1500, quien("la que vota la gente"))
	una.Paso(1600, false, []falsa.Aporte{{Quien: b, Fichas: 50, Por: a}})
	otra := falsa.Nueva(t.TempDir(), "otra", quien("puesto"), "")
	otra.Paso(1700, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	sigue := make(chan struct{})
	var veces atomic.Int32
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Reservada, x.Ahora, x.Limites.Vuelta = delPuesto("puesto"), relojEn(3000), 300*time.Millisecond
		x.Cumple = func(ctx context.Context, _, f string) (bool, error) {
			veces.Add(1)
			b, err := os.ReadFile(f)
			if l := bytes.Split(bytes.TrimSpace(b), []byte("\n")); err != nil || len(l) != 2 || !bytes.Contains(l[1], []byte("enjambre/relevo")) {
				t.Errorf("se pregunta por otra cosa: %d apuntes, %v", len(l), err)
			}
			select {
			case <-sigue:
				return true, nil
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
	})
	u := sirve(t, una)
	t0 := time.Now()
	g.pasaPor(t, u, sirve(t, una), sirve(t, otra))
	g.pasaPor(t, u)
	if pasan := time.Since(t0); pasan > 3*time.Second || g.ultimoDe(otra.ID) != otra.Ultimo() {
		t.Errorf("mientras se mira, los demás esperan: %v", pasan)
	}
	if x, _ := g.La(una.ID); len(x.Registros.Cadena) != 1 {
		t.Fatal("entra antes de saber si vale")
	}
	close(sigue)
	for range 50 {
		if g.pasaPor(t, u); g.ultimoDe(una.ID) == una.Ultimo() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s, err := g.Semana(t.Context(), una.ID, una.Ultimo(), 0, 9000); err != nil || s.T != 150 || veces.Load() != 1 {
		t.Errorf("con el relevo: %+v %v, y se ha preguntado %d veces", s, err, veces.Load())
	}
	if l, _ := filepath.Glob(filepath.Join(g.c.Dir, una.ID, "corte-*")); len(l) != 0 {
		t.Error("deja restos: ", l)
	}
}

// pesados son pasos firmados por alguien, que ocupan mucho y pesan poco por la red. Se fabrican según se piden. letras: las de la firma de cada aporte.
type pesados struct {
	t              *testing.T
	quien          string
	letras, lleva  int // y los aportes de cada paso
	desde          int64
	ids            []string // los de antes
	antes          []json.RawMessage
	cuantos, dados atomic.Int64
}

func (p *pesados) cuerpo(n int) []byte {
	cuenta := "0x" + strings.Repeat("1", 40)
	uno := `{"cuenta":"` + cuenta + `","f":"` + strings.Repeat("a", p.letras) + `","factor":1,"id":"` + strings.Repeat("c", 64) + `","nombre":"000001-` + cuenta + `-000000000100000001.sobre","paso":1,"peso":1,"resp":"` + strings.Repeat("d", 64) + `","utiles":1}`
	return []byte(`{"anterior":"` + p.ids[n-1] + `","aportes":[` + strings.TrimSuffix(strings.Repeat(uno+",", p.lleva), ",") + `],"azar":[],"espera":[],"fin":false,"fuera":[],"huella":"` + strings.Repeat("b", 64) + `","ms":` + strconv.FormatInt(p.desde+int64(n), 10) + `,"repasos":[],"ronda":1}`)
}

func (p *pesados) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if desde, _ := strconv.Atoi(q.Get("desde")); q.Get("solo") == "ids" {
		for n := len(p.ids); n < int(p.cuantos.Load()); n++ {
			p.ids = append(p.ids, sobre.ID(p.cuerpo(n)))
		}
		w.Write(falsa.Linea(map[string]any{"ids": p.ids[min(desde, len(p.ids)):]}))
	} else {
		l := []json.RawMessage{}
		for n := desde; n < min(desde+2, int(p.cuantos.Load())); n++ {
			if n < len(p.antes) {
				l = append(l, p.antes[n])
				continue
			}
			b := p.cuerpo(n)
			s, err := sobre.CerrarBytes(quien(p.quien), "enjambre/paso", b)
			if err != nil {
				panic(err)
			}
			if len(p.ids) == n {
				p.ids = append(p.ids, sobre.ID(b))
			}
			l = append(l, falsa.Linea(s))
			p.dados.Add(1)
		}
		w.Header().Set("Content-Encoding", "gzip")
		g := gzip.NewWriter(w)
		json.NewEncoder(g).Encode(map[string]any{"apuntes": l})
		g.Close()
	}
}

func detrasDe(t *testing.T, c *falsa.Carrera, quien string, letras, aportes int, cuantos int64) *pesados {
	p := &pesados{t: t, quien: quien, letras: letras, lleva: aportes, desde: 1000}
	p.cuantos.Store(cuantos)
	for que, a := range map[string]any{"": &struct{ Apuntes *[]json.RawMessage }{&p.antes}, "&solo=ids": &struct{ Ids *[]string }{&p.ids}} {
		x := httptest.NewRecorder()
		c.ServeHTTP(x, httptest.NewRequest("GET", "/apuntes?desde=0"+que, nil))
		if err := json.Unmarshal(x.Body.Bytes(), a); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func enUso() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// Ataque: dejar sin memoria a un servidor con puesto. Quien no manda no consigue que se guarde nada suyo; ni la mesa que manda, con una firma de once millones de letras; y con pasos que sí valen, hasta el tope y ni uno más, en todos los servidores los mismos.
func TestLaCadenaTieneTopeTambienConPuesto(t *testing.T) {
	buena := falsa.Abierta(t.TempDir(), "la honrada", quien("puesto"), 900)
	buena.Paso(1000, false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	abre := func(dir, u string) *Guarda {
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Dir, x.Mesas, x.Reservada, x.Ahora, x.Memoria = dir, mesas(u), delPuesto("puesto"), relojEn(3000), 1<<30
		})
		g.l.Cadena = 2 << 20
		t.Cleanup(g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(int64) bool { return false }}))
		return g
	}
	deTodo := func(p http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/apuntes" {
				p.ServeHTTP(w, r)
				return
			}
			buena.ServeHTTP(w, r)
		})
	}
	for _, c := range []struct {
		quien           string
		letras, aportes int
		quedan          int
	}{{"cualquiera", 130, 1000, 1}, {"puesto", 11_000_000, 1, 1}, {"puesto", 130, 100, 0}} {
		p := detrasDe(t, buena, c.quien, c.letras, c.aportes, 400)
		u := sirve(t, deTodo(p))
		antes := enUso()
		g := abre(t.TempDir()+"/c", u)
		g.Paso(t.Context())
		x, _ := g.La(buena.ID)
		n, mb := len(x.Registros.Cadena), (enUso()-antes)>>20
		i, err := os.Stat(filepath.Join(g.c.Dir, buena.ID, premios.FApuntes))
		if err != nil || i.Size() > g.l.Cadena || c.quedan > 0 && n != c.quedan || c.quedan == 0 && (n < 2 || n%15 != 0) || mb > 30 {
			t.Errorf("%+v: guarda %d apuntes, %d KB en el disco, %d MB en la memoria: %v", c, n, i.Size()>>10, mb, err)
		}
		g.mu.Lock()
		apuntado := len(g.gastos) > 0
		g.mu.Unlock()
		if apuntado != (c.quedan > 0) {
			t.Errorf("%+v: a quien lo enseña se le apunta el tiempo perdido=%v", c, apuntado)
		}
		if runtime.KeepAlive(x); c.quedan > 0 {
			continue
		}
		dados := p.dados.Load()
		for range 3 { // y lo que no cabe no se vuelve a bajar
			g.Paso(t.Context())
		}
		if p.dados.Load() != dados {
			t.Error("lo que no cabe se vuelve a bajar")
		}
		otro := abre(t.TempDir()+"/c", u)
		p.cuantos.Store(300)
		otro.Paso(t.Context())
		if otro.ultimoDe(buena.ID) != g.ultimoDe(buena.ID) {
			t.Error("dos servidores la cortan en sitios distintos")
		}
	}
	for mem, mb := range map[int64]int64{0: 512, 16_000 << 20: 512, 3800 << 20: 512, 1900 << 20: 256, 950 << 20: 128, 100 << 20: 32} {
		if n := topeDeCadena(mem); mem > 0 && n>>20 != mb {
			t.Errorf("con %d MB de memoria, el tope de una cadena son %d MB", mem>>20, n>>20)
		}
	}
}

// Una cuenta con un puesto puede abrir doce carreras. Entre todas no pasan de tres veces el tope de una: se van las suyas que ya están pagadas, y si no basta, no crecen. A las de otro puesto no les quita nada.
func TestLasDeUnaMismaCuentaTienenTope(t *testing.T) {
	var us []string
	var suyas []*falsa.Carrera
	abre := func(nombre, de string, pasos int) *falsa.Carrera {
		c := falsa.Nueva(t.TempDir(), nombre, quien(de), "")
		for i := range int64(pasos) {
			c.Paso(1000*int64(len(us))+i, false, []falsa.Aporte{{Quien: quien("a"), Fichas: 2, Por: quien("b")}})
		}
		us = append(us, sirve(t, c))
		return c
	}
	for i := range 5 {
		suyas = append(suyas, abre(fmt.Sprint("suya ", i), "puesto 2", 20))
	}
	honrada := abre("la de otro", "puesto", 20)
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Reservada, x.Ahora = delPuesto("puesto", "puesto 2"), relojEn(9000) })
	pagada := int64(-1)
	defer g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return ms < pagada }})()
	g.pasaPor(t, us[0])
	una := g.carrera(suyas[0].ID).ocupaCadena()
	g.l.Cadena = una + una/10 // caben tres suyas y un poco
	for _, u := range us[1:] {
		g.pasaPor(t, u)
	}
	enteras := func() (l []int) {
		for i, c := range suyas {
			if g.ultimoDe(c.ID) == c.Ultimo() {
				l = append(l, i)
			}
		}
		return l
	}
	if l := enteras(); fmt.Sprint(l) != "[0 1 2]" || g.ultimoDe(honrada.ID) != honrada.Ultimo() {
		t.Fatal("de las suyas están enteras ", l, ", y la del otro: ", g.ultimoDe(honrada.ID) == honrada.Ultimo())
	}
	pagada = 1000 // la primera ya está pagada
	g.pasaPor(t, us[3])
	if l := enteras(); fmt.Sprint(l) != "[1 2 3]" {
		t.Error("pagada la primera, están enteras ", l)
	}
}

// Ataque: una rama distinta, larguísima, para que el servidor la tenga entera en la memoria antes de mirar si es la buena. Va al disco según llega.
func TestLaOtraRamaNoSeCargaParaMirarla(t *testing.T) {
	buena := falsa.Abierta(t.TempDir(), "una", quien("puesto"), 900)
	buena.Paso(1000, false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	p := detrasDe(t, buena, "puesto", 130, 6000, 9)
	buena.Paso(1001, false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	var ocupa, alMirar int64
	mejor := false
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Reservada, x.Ahora = delPuesto("puesto"), relojEn(3000)
		x.Mejor = func(_ context.Context, _, una, otra string) (bool, error) {
			i, err := os.Stat(otra)
			if ocupa, alMirar = i.Size(), enUso(); err != nil || conRelevo(t, una) {
				t.Error(err)
			}
			return mejor, nil
		}
	})
	g.pasaPor(t, sirve(t, buena))
	antes := enUso()
	u := sirve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apuntes" {
			p.ServeHTTP(w, r)
			return
		}
		buena.ServeHTTP(w, r)
	}))
	g.pasaPor(t, u)
	if ocupa < 20<<20 || (alMirar-antes)>>20 > ocupa>>20/3 {
		t.Errorf("antes de saber si vale, de los %d MB de la otra tiene %d en la memoria", ocupa>>20, (alMirar-antes)>>20)
	}
	if g.ultimoDe(buena.ID) != buena.Ultimo() {
		t.Error("cambia a la peor")
	}
	// Y si es la buena, entera.
	mejor, ocupa = true, 0
	p.cuantos.Store(8)
	p.ids = p.ids[:8]
	if g.pasaPor(t, u); g.ultimoDe(buena.ID) != p.ids[7] || ocupa == 0 {
		t.Error("no cambia a la buena")
	}
}

// Ataque: dar los identificadores de la rama buena, y otra cosa. Lo que se recuerda es lo que de verdad dio: si no, quien tiene la buena ya no la podría enseñar.
func TestQuienMienteConLosIdentificadoresNoTapaLaBuena(t *testing.T) {
	a, b := quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	buena, peor := una.Rama(t.TempDir()), una.Rama(t.TempDir())
	una.Paso(1100, true, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	buena.Paso(1200, true, []falsa.Aporte{{Quien: a, Fichas: 30, Por: b}})
	peor.Paso(1300, true, []falsa.Aporte{{Quien: a, Fichas: 1, Por: b}})
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Reservada, x.Ahora = delPuesto("puesto"), relojEn(3000)
		x.Mejor = func(_ context.Context, _, _, otra string) (bool, error) {
			l, err := os.ReadFile(otra)
			if err != nil {
				return false, err
			}
			l = bytes.TrimSpace(l)
			e, err := premios.LeerApunte(l[bytes.LastIndexByte(l, '\n')+1:])
			return err == nil && e.ID == buena.Ultimo(), err
		}
	})
	g.pasaPor(t, sirve(t, una))
	g.pasaPor(t, sirve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("solo") == "ids" {
			buena.ServeHTTP(w, r)
			return
		}
		peor.ServeHTTP(w, r)
	})))
	if g.pasaPor(t, sirve(t, buena)); g.ultimoDe(una.ID) != buena.Ultimo() {
		t.Error("ya no mira la buena")
	}
}

// Lo que se guardó con un programa que no miraba esto al llegar. Una cola de alguien que no mandaba se quita al arrancar; la que lleva un relevo inventado, en cuanto el programa de la carrera dice que no vale; y no se tira con ella lo bueno de antes. Un relevo de verdad se queda, y mientras no se pueda
// preguntar, también: no se sabe.
func TestLoQueYaEstabaGuardado(t *testing.T) {
	a, b, listo := quien("a"), quien("b"), quien("cualquiera")
	for _, c := range []struct {
		que            string
		relevo, cumple bool
		falla          error
		alAbrir, queda int // apuntes
	}{{"sin relevo", false, false, nil, 2, 2}, {"con uno inventado", true, false, nil, 12, 2}, {"con uno de verdad", true, true, nil, 12, 12}, {"sin poder preguntar", true, false, fmt.Errorf("no hay Python"), 12, 12}} {
		buena := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
		for i := range int64(2) {
			buena.Paso(1000+i, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
		}
		mala := buena.RamaDe(t.TempDir(), listo)
		if c.relevo {
			mala = buena.Rama(t.TempDir())
			mala.Relevo(1100, listo)
		} else {
			mala.Paso(1100, false, nil)
		}
		for i := range int64(9) {
			mala.Paso(1101+i, false, []falsa.Aporte{{Quien: listo, Fichas: 10, Por: b}})
		}
		dir := t.TempDir()
		if err := os.CopyFS(filepath.Join(dir, mala.ID), os.DirFS(mala.Dir)); err != nil {
			t.Fatal(err)
		}
		for _, f := range mala.Escritos() { // así los guarda un puesto
			de := filepath.Join(dir, mala.ID, premios.DRespuestas, f)
			l, _ := os.ReadFile(de)
			z, _ := comprimir(l)
			os.WriteFile(de+premios.Comprimido, z, 0o644)
			os.Remove(de)
		}
		veces := 0
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Dir, x.Reservada, x.Ahora = dir, delPuesto("puesto"), relojEn(3000)
			x.Cumple = func(_ context.Context, _, f string) (bool, error) { veces++; return c.cumple, c.falla }
		})
		u, _ := g.La(buena.ID)
		if n := len(u.Registros.Cadena); n != c.alAbrir {
			t.Errorf("%s: al arrancar tiene %d apuntes", c.que, n)
		}
		m := sirve(t, buena)
		g.pasaPor(t, m)
		g.pasaPor(t, m)
		u, _ = g.La(buena.ID)
		r, err := premios.Abrir(u.Registros.Carpeta, "")
		if n := len(u.Registros.Cadena); n != c.queda || err != nil || len(r.Cadena) != n || g.escritosDe(buena.ID) != min(n, 2)+max(n-3, 0) {
			t.Errorf("%s: después tiene %d apuntes, y %d ficheros: %v", c.que, n, g.escritosDe(buena.ID), err)
		}
		if quiero := map[bool]int{true: 1}[c.relevo]; c.falla == nil && veces != quiero || c.falla != nil && veces < 2 { // lo que se sabe no se pregunta más
			t.Errorf("%s: se ha preguntado %d veces", c.que, veces)
		}
		buena.Paso(1500, true, []falsa.Aporte{{Quien: b, Fichas: 100, Por: a}})
		g.pasaPor(t, m)
		if s, err := g.Semana(t.Context(), buena.ID, buena.Ultimo(), 0, 9000); c.queda == 2 && (err != nil || s.T != 300) {
			t.Errorf("%s: la de verdad no se puede pagar: %+v %v", c.que, s, err)
		}
	}
}

// Al volver a encender se sabe desde cuándo se conocía cada trozo. Si no, todo parecería recién llegado: quien arranca justo después de la hora a la que se fija qué se examina diría que no conocía ninguna carrera, y dejaría una cadena que siguió a su hora por una que alguien escribió después.
func TestAlVolverAEncenderSabeDesdeCuando(t *testing.T) {
	a, b := quien("a"), quien("b")
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}})
	tarde := una.Rama(t.TempDir())
	tarde.Paso(1500, true, []falsa.Aporte{{Quien: b, Fichas: 500, Por: a}})
	for i := range int64(maxAtras + 1) {
		una.Paso(2000+i, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	}
	var r reloj
	r.ms.Store(3000)
	dir, m, veces := t.TempDir(), sirve(t, una), 0
	abre := func() *Guarda {
		return guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Dir, x.Reservada, x.Ahora = dir, delPuesto("puesto"), r.ahora
			x.Mejor = func(context.Context, string, string, string) (bool, error) { veces++; return true, nil }
		})
	}
	g := abre()
	g.pasaPor(t, m)
	r.ms.Store(100_000)
	una.Paso(50_000, false, []falsa.Aporte{{Quien: a, Fichas: 10, Por: b}})
	g.pasaPor(t, m)
	n := maxAtras + 2
	visto := func(g *Guarda, n int) int64 { u, _ := g.La(una.ID); return u.VistoHasta(n) / 1000 }
	r.ms.Store(9 * 3600_000)
	g = abre()
	if visto(g, 1) != 3 || visto(g, n) != 3 || visto(g, n+1) != 100 || visto(g, n+2) != 0 {
		t.Errorf("al volver, de lo primero sabe desde %d s, de lo de después desde %d y %d", visto(g, 1), visto(g, n), visto(g, n+1))
	}
	if g.pasaPor(t, sirve(t, tarde)); g.ultimoDe(una.ID) != una.Ultimo() || veces != 0 {
		t.Error("deja la que siguió a su hora por una que se enseña después")
	}
	// Guardada por un programa que no lo apuntaba, vale la última vez que se escribió en ella. Y si se apuntó antes de un apagón que se comió lo último, para eso también.
	f := filepath.Join(dir, una.ID, premios.FApuntes)
	for que, quiero := range map[string][2]int64{"": {200, 200}, "[[1,3000]]": {3, 200}, "[[1,3000],[900,4000]]": {3, 200}, "{": {200, 200}} {
		if err := os.Chtimes(f, time.UnixMilli(200_000), time.UnixMilli(200_000)); err != nil {
			t.Fatal(err)
		}
		if h := filepath.Join(dir, una.ID, fHitos); que == "" {
			os.Remove(h)
		} else if err := os.WriteFile(h, []byte(que), 0o644); err != nil {
			t.Fatal(err)
		}
		if g := abre(); visto(g, 1) != quiero[0] || visto(g, n+1) != quiero[1] {
			t.Errorf("con %q: %d y %d s", que, visto(g, 1), visto(g, n+1))
		}
	}
}

// Ataque: mesas que enseñan la carrera de la red, que eso lo repite cualquiera, y contestan a gotas. A quien no trae nada nuevo se le da poco tiempo, vuelta tras vuelta; a quien lo trae, el que le haga falta. Y antes que a nadie se pregunta a los demás puestos.
func TestAQuienNoTraeNadaSeLeDaPocoTiempo(t *testing.T) {
	c := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	for i := range int64(30) {
		c.Paso(1000+i, false, []falsa.Aporte{{Quien: quien("a"), Fichas: 10, Por: quien("b")}})
	}
	var orden [2]atomic.Int64 // cuándo se preguntó por primera vez al puesto y a las mesas, en cada vuelta
	apunta := func(i int, h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			orden[i].CompareAndSwap(0, time.Now().UnixNano())
			h.ServeHTTP(w, r)
		})
	}
	despacio := apunta(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "respuestas") {
			time.Sleep(40 * time.Millisecond)
		}
		c.ServeHTTP(w, r)
	}))
	gotas := apunta(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/config" {
			<-r.Context().Done()
			return
		}
		c.ServeHTTP(w, r)
	}))
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Reservada, x.Ahora, x.Limites.Vuelta, x.Limites.Tanteo = delPuesto("puesto"), relojEn(3000), 4*time.Second, 200*time.Millisecond
		x.Puestos = func() []string {
			return []string{sirve(t, apunta(0, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })))}
		}
	})
	u := sirve(t, gotas)
	t0 := time.Now()
	g.pasaPor(t, sirve(t, despacio), u)
	if n := g.escritosDe(c.ID); n != 30 {
		t.Errorf("a quien trae algo nuevo no se le da tiempo: %d ficheros de 30", n)
	}
	if orden[0].Load() == 0 || orden[0].Load() > orden[1].Load() {
		t.Error("se pregunta antes a las mesas que a los puestos")
	}
	for range 3 {
		g.pasaPor(t, u)
	}
	if pasan := time.Since(t0); pasan > 3500*time.Millisecond {
		t.Errorf("quien contesta a gotas para la vuelta: %v", pasan)
	}
}

// Ataque: una cuenta con puesto abre doce carreras, cada una dice que partió de un paso distinto detrás de la honrada, y su servidor los enseña, o calla. Por ellas se guardan tres copias al lado y no doce; buscarlas todas no dura más que una visita, y quien calla no impide llegar a los demás. Al volver a
// encender, lo que tienen en común está en la memoria una sola vez.
func TestPocasCopiasAlLadoPorCadaCuenta(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	buena := falsa.Nueva(t.TempDir(), "la honrada", quien("puesto"), "")
	for i := range int64(40) {
		buena.Paso(1000+i, false, []falsa.Aporte{{Quien: a, Fichas: 2, Por: b}})
	}
	us, de := []string{sirve(t, buena)}, map[string]*falsa.Carrera{}
	sigue := func(nombre, abre string, ms int64) {
		rama := buena.Rama(t.TempDir())
		rama.Relevo(1400, quien(abre)) // votado, para esta prueba: cumple las reglas
		rama.Paso(1401, false, nil)
		x := rama.Tras(t.TempDir(), nombre, quien(abre), 41)
		x.Paso(ms, false, []falsa.Aporte{{Quien: a, Fichas: 2, Por: b}})
		us = append(us, sirve(t, x))
		conf, err := premios.LeerConf(x.Conf)
		if err != nil {
			t.Fatal(err)
		}
		de[conf.Huella] = rama
	}
	for i := range 12 {
		sigue(fmt.Sprint("la suya ", i), "malo", 1500)
	}
	sigue("la de otro", "puesto", 1600)
	da := func(calla bool) string {
		return sirve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := de[r.URL.Query().Get("huella")]
			if calla {
				<-r.Context().Done()
			} else if c == nil {
				http.NotFound(w, r)
			} else {
				http.StripPrefix("/v1/carrera/"+c.ID, c).ServeHTTP(w, r)
			}
		}))
	}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Reservada, x.Ahora, x.Limites.Vuelta = mesas(us...), delPuesto("puesto", "malo"), relojEn(3000), 2*time.Second
	})
	g.Paso(ctx)
	if len(g.Todas()) != 14 {
		t.Fatal("el andamio no copia las carreras: ", len(g.Todas()))
	}
	t0 := time.Now()
	g.TraerAnteriores(ctx, []string{da(true), da(true), da(false)}, "")
	if pasan := time.Since(t0); pasan > 2500*time.Millisecond {
		t.Errorf("buscarlas dura %v, y una visita son %v", pasan, g.l.Vuelta)
	}
	k := g.carrera(buena.ID)
	if n := len(k.cadenas()) - 1; n != 2*maxSeguidas-2 { // tres del malo y una del otro
		t.Errorf("al lado hay %d copias", n)
	}
	cf := g.c
	cf.Limites = &g.l
	g2, err := Nueva(cf)
	if err != nil {
		t.Fatal(err)
	}
	k2 := g2.carrera(buena.ID)
	l, mia := k2.cadenas()[1:], k2.registros().Cadena
	for _, x := range l {
		r := x.registros().Cadena
		if len(r) != 42 || r[39] != mia[39] || r[0] != mia[0] || x.propio <= 0 || x.propio > k2.ocupaCadena()/10 {
			t.Errorf("al volver a encender, lo que tienen en común está dos veces: %d apuntes, %d bytes suyos de %d", len(r), x.propio, x.ocupaCadena())
		}
	}
	if len(l) != 2*maxSeguidas-2 {
		t.Errorf("al volver a encender hay %d al lado", len(l))
	}
}

// Mientras el programa dice si vale un relevo, la carrera no se queda parada para los demás.
func TestMientrasSeMiraUnRelevoLosDemasSiguen(t *testing.T) {
	una := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	una.Paso(1000, false, nil)
	una.Relevo(1500, quien("la que vota la gente"))
	mirando, sigue := make(chan struct{}), make(chan struct{})
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Reservada, x.Ahora, x.Limites.Vuelta, x.Mesas = delPuesto("puesto"), relojEn(3000), time.Minute, mesas(sirve(t, una))
		x.Cumple = func(context.Context, string, string) (bool, error) { close(mirando); <-sigue; return true, nil }
	})
	acaba := make(chan struct{})
	go func() { g.Paso(t.Context()); close(acaba) }()
	<-mirando
	k, libre := g.carrera(una.ID), false
	for i := 0; i < 200 && !libre; i++ {
		if libre = k.mu.TryLock(); !libre {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if libre {
		k.mu.Unlock()
	} else {
		t.Error("está cogida hasta que conteste")
	}
	close(sigue)
	if <-acaba; g.ultimoDe(una.ID) != una.Ultimo() { // y quien esperaba sigue donde estaba
		t.Error("no entra el relevo")
	}
}

// Los relevos de una carrera que abrió cualquiera se los vota él, los que quiera. Preguntar por ellos no pasa por la fila de las notas y de la carrera de la red.
func TestLosRelevosDeCualquieraNoEsperanConLosDeLaRed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("el programa de mentira es de sh")
	}
	python := filepath.Join(t.TempDir(), "python")
	if err := os.WriteFile(python, []byte("#!/bin/sh\necho '{\"mejor\":\"una\",\"valen\":[true,true]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	entra := func(abre string) bool {
		c := falsa.Nueva(t.TempDir(), "la de "+abre, quien(abre), "")
		c.Paso(1000, false, nil)
		c.Relevo(1500, quien("otra"))
		g := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Reservada, x.Ahora, x.Limites.Vuelta = delPuesto("puesto"), relojEn(3000), 5*time.Second
			x.Cumple = CumpleConPython(func(context.Context) (Entorno, error) { return Entorno{Python: python, Codigo: t.TempDir()}, nil })
		})
		g.pasaPor(t, sirve(t, c))
		return g.ultimoDe(c.ID) == c.Ultimo()
	}
	cortos <- struct{}{} // se está mirando una nota
	deCualquiera, delPuesto := entra("cualquiera"), entra("puesto")
	<-cortos
	if !deCualquiera || delPuesto {
		t.Errorf("con esa fila ocupada, se mira el de cualquiera=%v y el de la carrera de la red=%v", deCualquiera, delPuesto)
	}
}

// Quien abre una carrera puede escribir muchas cadenas suyas, y larguísimas. Entre todas las que se guardan al lado no ocupan más que el tope de una, sin contar lo que tienen en común: se van las más viejas que no siga nadie, y la última siempre cabe.
func TestLasDeAlLadoTienenTopeEntreTodas(t *testing.T) {
	tronco := falsa.Nueva(t.TempDir(), "una", quien("puesto"), "")
	tronco.Paso(1000, false, nil)
	var suyas []*falsa.Carrera
	for i := range 6 {
		r := tronco.Rama(t.TempDir())
		for n := range int64(10) {
			r.Paso(1001+n, n == 9, []falsa.Aporte{{Quien: quien("a"), Fichas: 2 + 2*i, Por: quien("b")}})
		}
		suyas = append(suyas, r)
	}
	puesto := func(c *falsa.Carrera) string {
		h := guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Mesas, x.Reservada, x.Ahora = mesas(sirve(t, c)), delPuesto("puesto"), relojEn(3000)
		})
		h.Paso(t.Context())
		m := http.NewServeMux()
		h.Rutas(m)
		return sirve(t, m)
	}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Reservada, x.Ahora = mesas(sirve(t, suyas[0])), delPuesto("puesto"), relojEn(3000)
	})
	g.Paso(t.Context())
	g.l.Cadena = g.carrera(tronco.ID).ocupaCadena() * 5 / 2
	for _, c := range suyas[1:] {
		if err := g.TraerAlLado(t.Context(), puesto(c), c.ID, c.Ultimo()); err != nil {
			t.Fatal(err)
		}
	}
	var hay []int
	for i, c := range suyas {
		if _, esta := g.Con(c.ID, c.Ultimo()); esta {
			hay = append(hay, i)
		}
	}
	if fmt.Sprint(hay) != "[0 4 5]" {
		t.Error("quedan ", hay)
	}
}

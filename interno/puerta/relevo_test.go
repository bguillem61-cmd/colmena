//go:build pruebas

package puerta

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// espia apunta las peticiones de preguntas que le llegan a una puerta, y con qué cabeceras.
type espia struct {
	mu sync.Mutex
	l  []*http.Request
}

func (e *espia) delante(x *prueba) string {
	u, _ := url.Parse(x.s.URL)
	h := httputil.NewSingleHostReverseProxy(u)
	h.FlushInterval = -1
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/preguntas") {
			e.mu.Lock()
			e.l = append(e.l, r.Clone(context.Background()))
			e.mu.Unlock()
		}
		r.Host = u.Host
		h.ServeHTTP(w, r)
	}))
	x.t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s.URL
}

func (e *espia) cuantas(directas bool) (n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.l {
		if (r.URL.Query().Get("relevo") == "1") != directas {
			n++
		}
	}
	return n
}

// ya espera a que un equipo esté pidiendo preguntas.
func (f *forastero) ya() {
	f.x.t.Helper()
	for i := 0; !f.x.p.correo.estaEnLinea(f.dir()); i++ {
		if i > 200 {
			f.x.t.Fatal("no aparece en línea")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func leerFlujo(t *testing.T, base string, q enlace.Pregunta) (trozos []string, errores []string) {
	t.Helper()
	ctx, fin := context.WithTimeout(context.Background(), 15*time.Second)
	defer fin()
	r, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/preguntas/%s/flujo?nodo=%s&desde=0", base, q.ID, q.Nodo), nil)
	x, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Body.Close()
	s, tipo := bufio.NewScanner(x.Body), ""
	for s.Scan() {
		if v, es := strings.CutPrefix(s.Text(), "event: "); es {
			tipo = v
		} else if v, es := strings.CutPrefix(s.Text(), "data: "); es && tipo == "trozo" {
			var y enlace.EventoTrozo
			if json.Unmarshal([]byte(v), &y) != nil {
				t.Fatal(v)
			}
			trozos = append(trozos, y.Ct)
		} else if es && tipo == "error" {
			errores = append(errores, v)
		}
	}
	return trozos, errores
}

// Se entra por una puerta en la que quien contesta no espera. Ella se la lleva cerrada a la suya y trae la respuesta: la segunda no recibe nada que diga quién pregunta, y la primera no guarda lo que dice.
func TestRelevoCiego(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	entra, espera := montar(t, red, nil), montar(t, red, nil)
	var ve espia
	donde := ve.delante(espera)
	f := espera.forastero("Ana")
	f.c.Puertas = []string{donde}
	a := f.anuncio(0)
	for _, x := range []*prueba{entra, espera} {
		if err := x.pedir("POST", "/v1/contestadores", a, nil); err != nil {
			t.Fatal(err)
		}
	}
	llega := make(chan enlace.RespuestaSondeo, 1)
	go func() { q, _ := f.sondeo(1); llega <- q }()
	f.ya()
	q := f.pregunta(7)
	b, _ := json.Marshal(q)
	r, _ := http.NewRequest("POST", entra.s.URL+"/v1/preguntas", strings.NewReader(string(b)))
	r.Header.Set("User-Agent", "el navegador de Eva")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	r.Header.Set("Origin", "https://eva.example")
	x, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	dice, _ := io.ReadAll(x.Body)
	if x.Body.Close(); x.StatusCode != http.StatusAccepted || !strings.Contains(string(dice), q.ID) {
		t.Fatalf("%d %s", x.StatusCode, dice)
	}
	if y := <-llega; y.Pregunta == nil || y.Pregunta.ID != q.ID || y.Pregunta.Ct != q.Ct {
		t.Fatalf("%+v", y)
	}
	if err := f.trozos(q.ID, enlace.TrozoCifrado{Ct: "uno"}, enlace.TrozoCifrado{Ct: "dos"}, enlace.TrozoCifrado{Ct: "tres", Fin: true}); err != nil {
		t.Fatal(err)
	}
	if l, e := leerFlujo(t, entra.s.URL, q); !slices.Equal(l, []string{"uno", "dos", "tres"}) || len(e) > 0 {
		t.Fatalf("%v %v", l, e)
	}
	if ve.cuantas(true) != 0 || ve.cuantas(false) != 2 {
		t.Fatalf("directas %d, traídas %d", ve.cuantas(true), ve.cuantas(false))
	}
	for _, r := range ve.l {
		for k, v := range r.Header {
			if s := strings.ToLower(strings.Join(v, " ")); strings.Contains(s, "eva") || strings.Contains(s, "203.0.113") || k == "Origin" {
				t.Errorf("a la segunda puerta le llega %s: %v", k, v)
			}
		}
		if len(r.URL.Query()) > 3 {
			t.Errorf("le llega algo más de lo que hace falta: %s", r.URL)
		}
	}
	// Lo que guarda la primera: a dónde la llevó, y nada de lo que dice.
	if entra.p.correo.preguntas[cual{q.ID, q.Nodo}] != nil {
		t.Error("la puerta de entrada guarda la pregunta")
	}
}

// Un solo salto: lo que ya trae otra puerta no se lleva a ninguna más, aunque el anuncio diga que espera en ella. Si no, dos puertas se la pasarían sin parar.
func TestElRelevoEsDeUnSoloSalto(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	a, b := montar(t, red, nil), montar(t, red, nil)
	var va, vb espia
	f := a.forastero("Ana")
	f.c.Puertas = []string{va.delante(a), vb.delante(b)}
	s := f.anuncio(0)
	for _, x := range []*prueba{a, b} {
		if err := x.pedir("POST", "/v1/contestadores", s, nil); err != nil {
			t.Fatal(err)
		}
	}
	a.p.Soy(f.c.Puertas[0])
	b.p.Soy(f.c.Puertas[1])
	a.p.nacida, b.p.nacida = time.Now().Add(-time.Hour), time.Now().Add(-time.Hour) // que no esperen a que vuelva
	if c := codigo(a.pedir("POST", "/v1/preguntas", f.pregunta(1), nil)); c != "sin_equipos" {
		t.Fatal(c)
	}
	if va.cuantas(false) != 0 || vb.cuantas(false) != 1 {
		t.Fatalf("a la primera se la han devuelto %d veces y la segunda la ha recibido %d", va.cuantas(false), vb.cuantas(false))
	}
}

// Una sola casa no llena la cola de los demás tampoco entrando por otra puerta; y a la puerta que trae las de muchos no se le aplica el límite de una casa, pero solo si es de las conocidas.
func TestLimitesDelRelevo(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	l := LimitesNormales(red.Red.Perfil)
	l.Preguntas, l.RafagaPreguntas, l.ColaPorRed, l.Relevo = 1000, 1000, 2, 8
	con := func(c *Config) { c.Limites = &l }
	entra, espera := montar(t, red, con), montar(t, red, con)
	f := espera.forastero("Ana")
	f.c.Puertas = []string{espera.s.URL}
	a := f.anuncio(0)
	for _, x := range []*prueba{entra, espera} {
		if err := x.pedir("POST", "/v1/contestadores", a, nil); err != nil {
			t.Fatal(err)
		}
	}
	ocupado := make(chan struct{})
	go func() { // está contestando a otro: espera, pero no le cabe ninguna
		defer close(ocupado)
		f.sondeo(0)
	}()
	f.ya()
	conoce := func(u string) { espera.p.pares = enlace.NuevosServidores(func() []string { return []string{u} }) }
	manda := func(x *prueba, ruta string, desde, hasta int) (bien int) {
		for n := desde; n < hasta; n++ {
			if err := x.pedir("POST", ruta, f.pregunta(n), nil); err == nil {
				bien++
			} else if codigo(err) != "espera" {
				t.Fatal(err)
			}
		}
		return bien
	}
	conoce("https://192.0.2.7") // si no se la conoce, decir que las trae de otros no sirve: es como una casa más
	if n := manda(espera, "/v1/preguntas?relevo=1", 300, 310); n != 2 {
		t.Errorf("de una puerta desconocida entran %d, y caben 2", n)
	}
	conoce("http://127.0.0.1")
	if n := manda(entra, "/v1/preguntas", 100, 105); n != 2 {
		t.Errorf("de una misma casa se han llevado %d, y caben 2", n)
	}
	if n := manda(espera, "/v1/preguntas?relevo=1", 200, 210); n != espera.p.l.ColaPorEquipo/2-4 {
		t.Errorf("de una puerta conocida entran %d más, y caben %d", n, espera.p.l.ColaPorEquipo/2-4)
	}
	espera.p.Cerrar()
	<-ocupado
}

// Lo que diga quien pregunta no decide a dónde se lleva: solo el anuncio firmado de quien contesta.
func TestElRelevoSoloVaADondeDiceElAnuncio(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	visitada := false
	otra := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visitada = true }))
	defer otra.Close()
	f := x.forastero("Ana")
	if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil); err != nil {
		t.Fatal(err)
	}
	q := f.pregunta(1)
	cuerpo := map[string]any{"id": q.ID, "nodo": q.Nodo, "enc": q.Enc, "ct": q.Ct, "puertas": []string{otra.URL}, "a": otra.URL}
	if c := codigo(x.pedir("POST", "/v1/preguntas?a="+url.QueryEscape(otra.URL), cuerpo, nil)); c != "sin_equipos" || visitada {
		t.Fatal(c, visitada)
	}
	// Y un anuncio no puede nombrar una dirección de dentro de una red privada, ni más de tres puertas suyas.
	publica := red.Red
	publica.Perfil.Nombre = "definitivo"
	for _, c := range []tipos.Contestador{{Puertas: []string{"http://127.0.0.1:1"}}, {Suyas: []string{"http://10.0.0.1"}}, {Suyas: []string{"https://a.example", "https://b.example", "https://c.example", "https://d.example"}}} {
		y := f.c
		y.V, y.Red, y.Nodo, y.Ms, y.Puertas, y.Suyas = 1, strings.ToLower(publica.Contratos.Liquidador), f.dir(), time.Now().UnixMilli(), c.Puertas, c.Suyas
		s, _ := sobre.Cerrar(f.k, tipos.TContestador, y)
		if _, err := contestadores.Revisar(publica, s, time.Now()); err == nil {
			t.Errorf("vale un anuncio con %v y %v", c.Puertas, c.Suyas)
		}
	}
}

// La puerta que tenía una pregunta se apaga. Quien pregunta la vuelve a entregar por la misma entrada, y esta la lleva a otra; y si quien contesta aparece mientras tanto en la propia entrada, manda lo que haya en ella.
func TestSiSeApagaLaSegundaPuerta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	entra, uno, dos := montar(t, red, nil), montar(t, red, nil), montar(t, red, nil)
	f := uno.forastero("Ana")
	q := f.pregunta(3)
	f.c.Puertas = enlace.Orden(q.ID, []string{uno.s.URL, dos.s.URL})
	primera, segunda := uno, dos
	if f.c.Puertas[0] == dos.s.URL {
		primera, segunda = dos, uno
	}
	a := f.anuncio(0)
	for _, x := range []*prueba{entra, uno, dos} {
		if err := x.pedir("POST", "/v1/contestadores", a, nil); err != nil {
			t.Fatal(err)
		}
	}
	espera := func(x *prueba) {
		g := *f
		g.x = x
		go g.sondeo(1)
		g.ya()
	}
	espera(primera)
	if err := entra.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	primera.s.CloseClientConnections()
	primera.s.Close()
	espera(segunda)
	if l, _ := leerFlujo(t, entra.s.URL, q); len(l) != 0 {
		t.Fatalf("lee %v de una puerta apagada", l)
	}
	if err := entra.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	g := *f
	g.x = segunda
	if err := g.trozos(q.ID, enlace.TrozoCifrado{Ct: "uno", Fin: true}); err != nil {
		t.Fatal(err)
	}
	if l, _ := leerFlujo(t, entra.s.URL, q); !slices.Equal(l, []string{"uno"}) {
		t.Fatalf("por la segunda llega %v", l)
	}
	// Otra, que se llevó fuera; después quien contesta deja los trozos aquí mismo.
	q = f.pregunta(4)
	espera(segunda)
	if err := entra.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal(err)
	}
	g.x = entra
	if err := g.trozos(q.ID, enlace.TrozoCifrado{Ct: "aquí", Fin: true}); err != nil {
		t.Fatal(err)
	}
	if l, _ := leerFlujo(t, entra.s.URL, q); !slices.Equal(l, []string{"aquí"}) {
		t.Fatalf("la entrada tiene la respuesta y da %v", l)
	}
}

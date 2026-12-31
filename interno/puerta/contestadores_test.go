//go:build pruebas

package puerta

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// forastero es un equipo que no está en red.json.
type forastero struct {
	x *prueba
	k *ecdsa.PrivateKey
	c tipos.Contestador
}

func (x *prueba) forastero(nombre string) *forastero {
	k, _ := cifrado.NuevaClave()
	return &forastero{x, falsos.Clave(), tipos.Contestador{ClaveX: sobre.B64.EncodeToString(k.PublicKey().Bytes()), Responsable: nombre, Contacto: "hola@example.org", Pais: "FR"}}
}

func (f *forastero) dir() string { return falsos.Dir(f.k) }

func (f *forastero) anuncio(hace time.Duration) enlace.ConSobre {
	ahora := f.x.red.Reloj.Ahora().Add(-hace)
	s, err := contestadores.Firmar(f.k, f.x.red.Red, f.c, ahora)
	if err != nil {
		f.x.t.Fatal(err)
	}
	return enlace.ConSobre{Sobre: s}
}

func (f *forastero) sondeo(libres int) (q enlace.RespuestaSondeo, err error) {
	s, _ := sobre.Cerrar(f.k, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: f.x.red.Red.Contratos.Liquidador, Puerta: f.x.nombre(), Ms: f.x.red.Reloj.Ahora().UnixMilli(), Libres: libres})
	err = f.x.pedir("POST", "/v1/sondeo", enlace.ConSobre{Sobre: s}, &q)
	return q, err
}

func (f *forastero) trozos(id string, ts ...enlace.TrozoCifrado) error {
	s, _ := sobre.Cerrar(f.k, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: f.x.red.Red.Contratos.Liquidador, ID: id, Sal: strings.Repeat("ab", 16), Trozos: ts})
	return f.x.pedir("POST", "/v1/preguntas/"+id+"/trozos", enlace.ConSobre{Sobre: s}, nil)
}

func (f *forastero) pregunta(n int) enlace.Pregunta {
	return enlace.Pregunta{ID: fmt.Sprintf("%064x", n), Nodo: f.dir(), Enc: sobre.B64.EncodeToString(make([]byte, 32)), Ct: sobre.B64.EncodeToString(make([]byte, 528))}
}

// Un equipo que no está en red.json contesta por una puerta en cuanto se anuncia, y deja de poder cuando su anuncio caduca.
func TestContestaQuienSeAnuncia(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	reloj := falsos.NuevoReloj(1)
	var mas atomic.Int64
	x := montar(t, red, func(c *Config) { c.Ahora = func() time.Time { return reloj.Ahora().Add(time.Duration(mas.Load())) } })
	f, otro := x.forastero("Taller de Ana"), x.forastero("Otro")
	if c := codigo(x.pedir("POST", "/v1/preguntas", f.pregunta(1), nil)); c != "equipo_desconocido" {
		t.Fatal(c)
	}
	if c := codigo(f.trozos(fmt.Sprintf("%064x", 1))); c != "equipo_desconocido" {
		t.Fatal(c)
	}
	// Otro no puede anunciarse por él.
	falso := f.c
	falso.V, falso.Red, falso.Nodo, falso.Ms = 1, strings.ToLower(red.Red.Contratos.Liquidador), f.dir(), red.Reloj.Ahora().UnixMilli()
	s, _ := sobre.Cerrar(otro.k, tipos.TContestador, falso)
	if c := codigo(x.pedir("POST", "/v1/contestadores", enlace.ConSobre{Sobre: s}, nil)); c != "firma" {
		t.Fatal(c)
	}
	var n struct{ Nuevo bool }
	if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), &n); err != nil || !n.Nuevo {
		t.Fatal(err, n)
	}
	llega := make(chan enlace.RespuestaSondeo, 1)
	go func() { q, _ := f.sondeo(1); llega <- q }()
	for i := 0; !x.p.correo.estaEnLinea(f.dir()); i++ {
		if i > 100 {
			t.Fatal("no aparece en línea")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := x.pedir("POST", "/v1/preguntas", f.pregunta(2), nil); err != nil {
		t.Fatal(err)
	}
	if q := <-llega; q.Pregunta == nil || q.Pregunta.ID != f.pregunta(2).ID {
		t.Fatalf("%+v", q)
	}
	if err := f.trozos(f.pregunta(2).ID, enlace.TrozoCifrado{Ct: "AAAA", Fin: true}); err != nil {
		t.Fatal(err)
	}
	// La lista lleva el anuncio firmado, si está en línea y los de red.json aunque no se anuncien.
	time.Sleep(1100 * time.Millisecond)
	var l contestadores.Respuesta
	if err := x.pedir("GET", "/v1/contestadores", nil, &l); err != nil || len(l.Contestadores) != 2 || l.Contestadores[0].Nodo != f.dir() || !l.Contestadores[0].EnLinea ||
		l.Contestadores[0].Sobre == nil || l.Contestadores[1].Nodo != falsos.Dir(red.Contestador) || l.Contestadores[1].Sobre != nil || l.Contestadores[1].EnLinea {
		t.Fatalf("%v %+v", err, l)
	}
	mas.Store(int64(contestadores.Vale))
	if c := codigo(x.pedir("POST", "/v1/preguntas", f.pregunta(3), nil)); c != "equipo_desconocido" {
		t.Fatal("su anuncio ha caducado:", c)
	}
	if c := codigo(x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil)); c != "caducado" {
		t.Fatal(c)
	}
}

// Un equipo nuevo no puede llenar la memoria de una puerta con respuestas a preguntas que nadie ha hecho, ni quitarle el sitio al de siempre.
func TestUnNuevoNoLlenaLaPuerta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	l := LimitesNormales(red.Red.Perfil)
	l.MaxMemoria = 1 << 20
	x := montar(t, red, func(c *Config) { c.Limites = &l })
	f := x.forastero("Nuevo")
	if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil); err != nil {
		t.Fatal(err)
	}
	entran := 0
	for i := range 40 {
		if c := codigo(f.trozos(fmt.Sprintf("%064x", 1000+i))); c == "" {
			entran++
		} else if c != "llena" {
			t.Fatal(c)
		}
	}
	if entran != extranasPorNuevo {
		t.Fatalf("ha podido abrir %d", entran)
	}
	gordo := enlace.TrozoCifrado{Ct: strings.Repeat("A", 60000)}
	var ultimo string
	for i := range entran {
		s, _ := sobre.Cerrar(f.k, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: red.Red.Contratos.Liquidador, ID: fmt.Sprintf("%064x", 1000+i), Sal: strings.Repeat("ab", 16), Trozos: []enlace.TrozoCifrado{gordo, gordo}})
		ultimo = codigo(x.pedir("POST", fmt.Sprintf("/v1/preguntas/%064x/trozos", 1000+i), enlace.ConSobre{Sobre: s}, nil))
	}
	x.p.correo.mu.Lock()
	ocupa := x.p.correo.bytes
	x.p.correo.mu.Unlock()
	if ultimo != "llena" || ocupa > l.MaxMemoria/parteSueltasPorRed {
		t.Fatalf("%q, ocupa %d de %d", ultimo, ocupa, l.MaxMemoria)
	}
	// El de red.json sigue pudiendo.
	id := fmt.Sprintf("%064x", 5000)
	if err := x.pedir("POST", "/v1/preguntas/"+id+"/trozos", enlace.ConSobre{Sobre: x.trozos(id, strings.Repeat("cd", 16), 0, gordo)}, nil); err != nil {
		t.Fatal(err)
	}
}

// Una puerta tramposa ve pasar el número de una pregunta. Ni un trozo inventado ni otra pregunta con ese número la dejan sin sitio en las demás.
func TestNadieOcupaElNumeroDeOtro(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	amigo, amiga := x.forastero("Un amigo"), x.forastero("Una amiga")
	for _, f := range []*forastero{amigo, amiga} {
		if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil); err != nil {
			t.Fatal(err)
		}
	}
	recoge := func(como func() enlace.ConSobre) chan string {
		c := make(chan string, 1)
		go func() {
			var r enlace.RespuestaSondeo
			if x.pedir("POST", "/v1/sondeo", como(), &r); r.Pregunta != nil {
				c <- r.Pregunta.ID
			}
			close(c)
		}()
		return c
	}
	q, _ := x.pregunta("hola")
	if err := amigo.trozos(q.ID, enlace.TrozoCifrado{Ct: "MALO"}); err != nil {
		t.Fatal(err)
	}
	otra := amiga.pregunta(0)
	otra.ID = q.ID
	suya := recoge(func() enlace.ConSobre {
		s, _ := sobre.Cerrar(amiga.k, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: red.Red.Contratos.Liquidador, Puerta: x.nombre(), Ms: red.Reloj.Ahora().UnixMilli(), Libres: 1})
		return enlace.ConSobre{Sobre: s}
	})
	bueno := recoge(func() enlace.ConSobre { return enlace.ConSobre{Sobre: x.sondeo(1)} })
	for i := 0; !x.p.correo.estaEnLinea(q.Nodo) || !x.p.correo.estaEnLinea(amiga.dir()); i++ {
		if i > 100 {
			t.Fatal("no aparecen en línea")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := x.pedir("POST", "/v1/preguntas", otra, nil); err != nil {
		t.Fatal(err)
	}
	if err := x.pedir("POST", "/v1/preguntas", q, nil); err != nil {
		t.Fatal("la de verdad no entra:", err)
	}
	if id := <-bueno; id != q.ID {
		t.Fatalf("al equipo le ha llegado %q", id)
	}
	sal := strings.Repeat("cd", 16)
	if err := x.pedir("POST", "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: x.trozos(q.ID, sal, 0, enlace.TrozoCifrado{Ct: "BUENO", Fin: true})}, nil); err != nil {
		t.Fatal(err)
	}
	leer := func(id, nodo string) string {
		ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
		defer fin()
		r, _ := http.NewRequestWithContext(ctx, "GET", x.s.URL+"/v1/preguntas/"+id+"/flujo"+nodo, nil)
		resp, err := x.c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return string(b)
	}
	if s := leer(q.ID, "?nodo="+q.Nodo); !strings.Contains(s, "BUENO") || strings.Contains(s, "MALO") {
		t.Fatal(s)
	}
	if s := leer(q.ID, "?nodo="+falsos.Dir(falsos.Clave())); !strings.Contains(s, "no_encontrada") {
		t.Fatal(s)
	}
	if id := <-suya; id != q.ID {
		t.Fatalf("a la amiga le ha llegado %q", id)
	}
	// Quien no dice a qué equipo preguntó lee la que entró por aquí, no la suelta.
	q2, _ := x.pregunta("hola")
	amigo.trozos(q2.ID, enlace.TrozoCifrado{Ct: "MALO"})
	if err := x.pedir("POST", "/v1/preguntas", q2, nil); err != nil {
		t.Fatal(err)
	}
	x.pedir("POST", "/v1/preguntas/"+q2.ID+"/trozos", enlace.ConSobre{Sobre: x.trozos(q2.ID, sal, 0, enlace.TrozoCifrado{Ct: "BUENO", Fin: true})}, nil)
	if s := leer(q2.ID, ""); !strings.Contains(s, "BUENO") {
		t.Fatal(s)
	}
}

// Con los límites de verdad: gente con muchas conexiones guarda en una puerta todo lo que puede, de tres maneras. Una pregunta para un equipo
// recién llegado entra siempre, y lo poco que ocupa un equipo honrado no se tira.
func TestQuienLlenaLaPuertaSeQuitaElSitioASiMismo(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	gordo := strings.Repeat("A", enlace.MaxCuerpo)
	sal := strings.Repeat("ab", 16)
	for nombre, deFiar := range map[string]bool{"equipos nuevos": false, "con trabajo pagado": true} {
		for _, sueltas := range []bool{true, false} {
			x := montar(t, red, func(c *Config) { c.Red.Perfil.Nombre = "ensayo-publico" })
			c, ahora := x.p.correo, x.p.ahora()
			m := x.p.l.MaxMemoria
			manda := func(q pregunta, veces int, fin bool) (err error) {
				ts := []enlace.TrozoCifrado{}
				for range veces {
					ts = append(ts, enlace.TrozoCifrado{Ct: gordo})
				}
				if fin {
					ts = append(ts, enlace.TrozoCifrado{Ct: "AAAA", Fin: true})
				}
				_, _, err = c.sumaTrozos(q, enlace.CuerpoTrozos{ID: q.id, Sal: sal, Trozos: ts}, ahora)
				return err
			}
			entra := func(q pregunta) bool { // como postPreguntas
				c.mu.Lock()
				defer c.mu.Unlock()
				if !c.cabe(&q, 2000) {
					return false
				}
				n := &q
				n.creada, n.ultima, n.cambio, n.enc = ahora, ahora, make(chan struct{}), strings.Repeat("B", 2000)
				c.meter(n)
				c.pesa(n, 2000)
				return true
			}
			casa := netip.MustParsePrefix("192.0.2.0/24")
			ana := func(n int) pregunta { return pregunta{id: fmt.Sprintf("%064x", n), nodo: "ana", dueno: casa} }
			if err := manda(ana(1), 1, true); err != nil {
				t.Fatal(err)
			}
			for i := range 40 * 8 * 20 { // cuarenta conexiones con ocho equipos cada una, y veinte respuestas de un mega por equipo
				red := netip.MustParsePrefix(fmt.Sprintf("10.0.%d.0/24", i%40))
				q := pregunta{id: fmt.Sprintf("%064x", 1000+i), nodo: fmt.Sprintf("malo %d", i%320), deFiar: deFiar, dueno: red}
				if !sueltas && !entra(q) {
					t.Fatalf("%s: no entra la %d", nombre, i)
				}
				manda(q, 15, i%3 > 0)
				if i%100 == 0 && !entra(ana(1000000+i)) {
					t.Fatalf("%s, sueltas %v: con %d MB ocupados no entra una pregunta para Ana", nombre, sueltas, c.bytes>>20)
				}
			}
			c.mu.Lock()
			de, usa, queda := c.deFuera, c.bytes, c.preguntas[cual{ana(1).id, "ana"}]
			var suma int64
			for _, q := range c.preguntas {
				suma += q.ocupa()
			}
			c.mu.Unlock()
			t.Logf("%s, sueltas %v: ocupan %d MB (sueltas %d, de nuevos %d) de %d", nombre, sueltas, usa>>20, de.sueltas>>20, de.nuevos>>20, m>>20)
			if suma != usa || de.todo != usa || de.sueltas > m/parteSueltas || de.nuevos > m/parteNuevos || usa > m-m/parteDeCasa {
				t.Errorf("%s, sueltas %v: %+v, suman %d y se han apuntado %d", nombre, sueltas, de, suma, usa)
			}
			if queda == nil || len(queda.trozos) != 2 {
				t.Errorf("%s, sueltas %v: se ha tirado la respuesta de Ana", nombre, sueltas)
			}
			// Al equipo de red.json le queda sitio aunque los demás lo llenen todo.
			if err := manda(pregunta{id: fmt.Sprintf("%064x", 7), nodo: "casa", deCasa: true, deFiar: true}, 15, true); err != nil {
				t.Error(err)
			}
			c.mu.Lock()
			for _, q := range c.preguntas {
				c.olvidar(q)
			}
			if c.bytes != 0 || c.deFuera != (peso{}) || len(c.porRed) != 0 || len(c.numeros) != 0 {
				t.Errorf("las cuentas no cuadran: %d %+v %v", c.bytes, c.deFuera, c.porRed)
			}
			c.mu.Unlock()
		}
	}
}

// Los sitios que quedan son de quien tiene trabajo pagado: la puerta lo mira en la cadena.
func TestLaPuertaMiraQuienTieneTrabajo(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	cuenta := falsos.Clave()
	x := montar(t, red, func(c *Config) {
		c.Semanas = func(_ context.Context, a common.Address) (uint32, error) {
			if sobre.Dir(a) == falsos.Dir(cuenta) {
				return 2, nil
			}
			return 0, nil
		}
	})
	for i := range contestadores.TopesNormales.PorRed {
		if err := x.pedir("POST", "/v1/contestadores", x.forastero(fmt.Sprintf("Nuevo %d", i)).anuncio(0), nil); err != nil {
			t.Fatal(err)
		}
	}
	if c := codigo(x.pedir("POST", "/v1/contestadores", x.forastero("Uno más").anuncio(0), nil)); c != "por_red" {
		t.Fatal(c)
	}
	f := x.forastero("Veterana")
	f.c.Cuenta = falsos.Dir(cuenta)
	f.c.FirmaCuenta, _ = sobre.FirmarTexto(cuenta, sobre.TextoCuenta(common.HexToAddress(f.dir())))
	if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil); err != nil || !x.p.quienes.DeFiar(f.dir()) {
		t.Fatal(err)
	}
}

// Una puerta nueva, que no está en red.json ni en el Registro, copia los anuncios de otra y de paso se da a conocer. Una dirección en la que
// no saluda nadie con su firma no se recuerda.
func TestUnaPuertaNuevaSeDaAConocer(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	y := montar(t, red, func(c *Config) { c.Red.Puertas = []string{x.s.URL} })
	x.p.Soy(x.s.URL) // sin saber su dirección se apuntaría también a sí misma, porque se la dice la otra
	y.p.Soy(y.s.URL)
	mudo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { json.NewEncoder(w).Encode(contestadores.Respuesta{}) }))
	defer mudo.Close()
	f := x.forastero("Taller de Ana")
	if err := x.pedir("POST", "/v1/contestadores", f.anuncio(0), nil); err != nil {
		t.Fatal(err)
	}
	x.pedir("GET", "/v1/contestadores?soy="+mudo.URL, nil, nil)
	x.pedir("GET", "/v1/contestadores?soy=file:///etc/passwd", nil, nil)
	for i := 0; ; i++ {
		var a, b contestadores.Respuesta
		x.pedir("GET", "/v1/contestadores", nil, &a)
		y.pedir("GET", "/v1/contestadores", nil, &b)
		if slices.Contains(a.Puertas, y.s.URL) && y.p.quienes.Esta(f.dir()) && slices.Contains(b.Puertas, x.s.URL) {
			if len(a.Puertas) != 1 {
				t.Fatal(a.Puertas)
			}
			return
		}
		if i > 100 {
			t.Fatalf("%v %v", a.Puertas, b.Puertas)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Un trozo vacío también ocupa. Sin contarlo, unos equipos que mandaran miles sin nada dentro pasaban de lo que les toca.
func TestLosTrozosVaciosTambienOcupan(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), publico(nil))
	c, red := x.p.correo, netip.MustParsePrefix("203.0.113.0/24")
	manda := func(i int) (int, error) {
		q := pregunta{id: fmt.Sprintf("%064x", i), nodo: fmt.Sprint("nuevo", i/extranasPorNuevo), dueno: red}
		n, _, err := c.sumaTrozos(q, enlace.CuerpoTrozos{ID: q.id, Sal: strings.Repeat("ab", 16), Trozos: make([]enlace.TrozoCifrado, enlace.MaxTrozos)}, x.p.ahora())
		return n, err
	}
	if n, err := manda(0); err != nil || n != enlace.MaxTrozos || c.bytes < enlace.MaxTrozos*24 {
		t.Fatalf("%d trozos vacíos cuentan %d bytes: %v", n, c.bytes, err)
	}
	for i := range 128 {
		manda(i)
	}
	if usa, tope := c.porRed[red].sueltas, c.p.l.MaxMemoria/parteSueltasPorRed; usa > tope {
		t.Errorf("una sola red ocupa %d bytes con trozos vacíos, y el tope es %d", usa, tope)
	}
	vivos := 0
	for _, q := range c.preguntas {
		vivos += len(q.trozos)
	}
	if int64(vivos)*24 > c.p.l.MaxMemoria/parteSueltasPorRed {
		t.Errorf("quedan %d trozos vacíos en la memoria", vivos)
	}
}

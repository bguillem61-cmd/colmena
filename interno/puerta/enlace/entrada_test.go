package enlace

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// cartero recibe cuerpos con una Entrada. La cabecera X-Origen dice desde dónde se hace como que llegan.
type cartero struct {
	e        *Entrada
	s        *httptest.Server
	max      int64
	entregas chan string // error de cada cuerpo; vacío = bien
	mientras func()      // con el cuerpo ya abierto y sin soltar
}

func nuevoCartero(t *testing.T, c ConfigEntrada) *cartero {
	x := &cartero{e: NuevaEntrada(c), max: 1 << 20, entregas: make(chan string, 100)}
	x.s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := Envio{Max: x.max, Origen: netip.MustParsePrefix(r.Header.Get("X-Origen") + "/24"), Propio: r.Header.Get("X-Propio") != "", Libre: r.Header.Get("X-Propio") != ""}
		b, err := x.e.Leer(w, r, v)
		if err != nil {
			x.entregas <- err.Error()
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer b.Soltar()
		if x.mientras != nil {
			x.mientras()
		}
		x.entregas <- ""
		fmt.Fprint(w, len(b.B))
	}))
	t.Cleanup(func() { x.s.CloseClientConnections(); x.s.Close() })
	return x
}

func (x *cartero) enviar(origen string, propio bool, gz bool, b []byte) (string, error) {
	r, _ := http.NewRequest("POST", x.s.URL, bytes.NewReader(b))
	r.Header.Set("X-Origen", origen)
	if propio {
		r.Header.Set("X-Propio", "1")
	}
	if gz {
		r.Header.Set("Content-Encoding", "gzip")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	s, _ := io.ReadAll(resp.Body)
	return strings.TrimSpace(string(s)), nil
}

// aMedias anuncia un cuerpo, envía solo el principio y se calla.
func (x *cartero) aMedias(t *testing.T, origen, mas string, largo int, principio []byte) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", x.s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	fmt.Fprintf(c, "POST / HTTP/1.1\r\nHost: x\r\nX-Origen: %s\r\n%sContent-Length: %d\r\n\r\n", origen, mas, largo)
	c.Write(principio)
	return c
}

func hasta(t *testing.T, que string, f func() bool) {
	t.Helper()
	for i := 0; !f(); i++ {
		if i > 1000 {
			t.Fatal("no pasa: ", que)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var normal = ConfigEntrada{
	Otros: Sitio{2 << 20, 4 << 20}, Origen: Sitio{1 << 20, 4 << 20}, Propios: Sitio{1 << 20, 4 << 20},
	Plazo: 700 * time.Millisecond, Espera: 300 * time.Millisecond,
}

// Lo que se anuncia no ocupa nada: solo lo que ha llegado. Y quien se calla pierde el sitio enseguida.
func TestSoloOcupaLoQueLlega(t *testing.T) {
	x := nuevoCartero(t, normal)
	const N = 40
	for range N {
		x.aMedias(t, "9.9.9.0", "Content-Encoding: gzip\r\n", 1<<20, []byte{0x1f})
	}
	hasta(t, "que lleguen todos", func() bool { return x.e.Ocupado() >= N*primerBloque })
	if n := x.e.Ocupado(); n > N*primerBloque {
		t.Fatalf("%d envíos de un byte ocupan %d", N, n)
	}
	ini := time.Now()
	if s, err := x.enviar("8.8.8.0", false, true, Comprimir(bytes.Repeat([]byte("hola "), 100000))); s != "500000" {
		t.Fatal(s, err)
	}
	if d := time.Since(ini); d > 250*time.Millisecond {
		t.Fatal("ha tenido que esperar", d)
	}
	hasta(t, "que se corten", func() bool { return x.e.Ocupado() == 0 })
	if d := time.Since(ini); d > 3*time.Second {
		t.Fatal("tardan en cortarse", d)
	}
	if len(x.e.de) != 0 || len(x.e.cola) != 0 {
		t.Fatal("quedan restos", len(x.e.de), len(x.e.cola))
	}
}

// Un envío lento pero constante llega entero, aunque tarde más que el plazo de quien no envía nada.
func TestElPlazoCreceConLoQueLlega(t *testing.T) {
	c := normal
	c.Plazo = 400 * time.Millisecond
	x := nuevoCartero(t, c)
	total := 160 << 10 // a 80 KB por segundo, dos segundos
	con := x.aMedias(t, "9.9.9.0", "", total, nil)
	for range 40 {
		time.Sleep(50 * time.Millisecond)
		if _, err := con.Write(make([]byte, total/40)); err != nil {
			t.Fatal("cortado a mitad:", err)
		}
	}
	if s := <-x.entregas; s != "" {
		t.Fatal(s)
	}
	// Y uno a 200 bytes por segundo, no.
	con = x.aMedias(t, "9.9.9.0", "", total, nil)
	ini := time.Now()
	for time.Since(ini) < 3*time.Second && len(x.entregas) == 0 {
		time.Sleep(50 * time.Millisecond)
		con.Write(make([]byte, 10))
	}
	if s := <-x.entregas; s != ErrCortado.Error() || time.Since(ini) > 2*time.Second {
		t.Fatal(s, time.Since(ini))
	}
	// Ni quien manda casi todo de golpe y se calla: antes se quedaba con su sitio un segundo por cada 16 KB.
	x.aMedias(t, "9.9.9.0", "", 1<<20, make([]byte, 900<<10))
	hasta(t, "que llegue", func() bool { return x.e.Ocupado() >= 900<<10 })
	ini = time.Now()
	if s := <-x.entregas; s != ErrCortado.Error() || time.Since(ini) > 2*time.Second {
		t.Fatal(s, time.Since(ini))
	}
}

func TestComprimidosQueMienten(t *testing.T) {
	x := nuevoCartero(t, normal)
	bueno := Comprimir([]byte(strings.Repeat("a", 100000)))
	corto := bytes.Clone(bueno)
	binary.LittleEndian.PutUint32(corto[len(corto)-4:], 10) // dice que abierto ocupa 10 bytes
	largo := bytes.Clone(bueno)
	binary.LittleEndian.PutUint32(largo[len(largo)-4:], 900000)
	otro := bytes.Clone(bueno)
	otro[len(otro)-6]++ // la suma de comprobación
	var bomba bytes.Buffer
	z, _ := gzip.NewWriterLevel(&bomba, 9)
	z.Write(make([]byte, 50<<20))
	z.Close()
	for _, c := range []struct {
		nombre string
		b      []byte
		quiero string
	}{
		{"bueno", bueno, "100000"}, {"vacío por dentro", Comprimir(nil), "0"},
		{"dice menos", corto, ErrComprimido.Error()}, {"dice más", largo, ErrComprimido.Error()}, {"suma mala", otro, ErrComprimido.Error()},
		{"cortado", append(bueno[:len(bueno)-9:len(bueno)-9], 0, 0, 1, 0), ErrComprimido.Error()}, {"dos seguidos", append(bytes.Clone(bueno), bueno...), ErrComprimido.Error()},
		{"no es gzip", []byte("no es gzip"), ErrComprimido.Error()}, {"nada", nil, ErrComprimido.Error()}, {"bomba", bomba.Bytes(), ErrGrande.Error()},
	} {
		if s, err := x.enviar("9.9.9.0", false, true, c.b); s != c.quiero {
			t.Errorf("%s: %q %v", c.nombre, s, err)
		}
	}
	x.max = 5
	if s, _ := x.enviar("9.9.9.0", false, false, []byte("123456")); s != ErrGrande.Error() {
		t.Error(s)
	}
	if n := x.e.Ocupado(); n != 0 {
		t.Error("sin soltar:", n)
	}
}

// Desconocidos que llenan toda la memoria que pueden no cierran el paso a los servidores de la red, y una sola
// red de origen no cierra el paso a las demás.
func TestSitioAparte(t *testing.T) {
	c := normal
	c.Plazo = 5 * time.Second
	x := nuevoCartero(t, c)
	medio := make([]byte, 700<<10)
	for i := range 2 { // cada uno, casi todo lo que puede ocupar una red de origen
		x.aMedias(t, fmt.Sprintf("9.9.%d.0", i), "", 1<<20, medio)
	}
	hasta(t, "que lleguen", func() bool { return x.e.Ocupado() >= 2*700<<10 })
	if s, _ := x.enviar("9.9.0.0", false, false, make([]byte, 400<<10)); s != ErrOcupado.Error() {
		t.Fatal("la misma red pasa de lo suyo:", s)
	}
	if s, _ := x.enviar("7.7.7.0", false, false, make([]byte, 300<<10)); s != ErrOcupado.Error() {
		t.Fatal("lo grande no puede ocupar la parte de lo normal:", s)
	}
	if s, _ := x.enviar("7.7.7.0", false, false, []byte("una pregunta")); s != "12" {
		t.Fatal("lo normal cabe siempre:", s)
	}
	ini := time.Now()
	if s, _ := x.enviar("6.6.6.0", true, false, make([]byte, 900<<10)); s != fmt.Sprint(900<<10) || time.Since(ini) > 250*time.Millisecond {
		t.Fatal("los servidores de la red tienen su sitio:", s, time.Since(ini))
	}
	// Uno de la red más grande que su sitio espera a estar solo, pero entra.
	x.max = 8 << 20
	if s, _ := x.enviar("6.6.6.0", true, true, Comprimir(make([]byte, 5<<20))); s != fmt.Sprint(5<<20) {
		t.Fatal(s)
	}
}

// Cuerpos de 3 KB que se abren a 3 MB, desde varias redes, llenan el sitio de los grandes y dejan a otro esperando.
// Una pregunta entra igual.
func TestLoGrandeAlAbrirseNoCierraElPaso(t *testing.T) {
	c := normal
	c.Espera = 20 * time.Second // que no se vayan antes de mirar
	x := nuevoCartero(t, c)
	sigue := make(chan struct{})
	seguir := sync.OnceFunc(func() { close(sigue) })
	t.Cleanup(seguir)
	x.mientras = func() { <-sigue }
	bomba := Comprimir(make([]byte, 900<<10))
	for i := range 3 {
		go x.enviar(fmt.Sprintf("9.9.%d.0", i), false, true, bomba)
	}
	esperando := func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.cola) == 2 }
	hasta(t, "que uno ocupe el sitio y dos esperen", esperando)
	hecho := make(chan string, 1)
	go func() { s, _ := x.enviar("7.7.7.0", false, false, []byte("una pregunta")); hecho <- s }()
	hasta(t, "que entre la pregunta", func() bool {
		x.e.mu.Lock()
		defer x.e.mu.Unlock()
		o := x.e.de[netip.MustParsePrefix("7.7.7.0/24")]
		return o != nil && o.uso[abriendo] > 0
	})
	if !esperando() {
		t.Fatal("ya no había nadie esperando: la prueba no dice nada")
	}
	seguir()
	if s := <-hecho; s != "12" {
		t.Fatal(s)
	}
}

func TestEnviosALaVez(t *testing.T) {
	c := normal
	c.Envios, c.Plazo = 4, 5*time.Second
	x := nuevoCartero(t, c)
	var cs []net.Conn
	for range 6 {
		cs = append(cs, x.aMedias(t, "9.9.9.0", "", 100, []byte("x")))
	}
	for range 2 {
		if s := <-x.entregas; s != ErrOcupado.Error() {
			t.Fatal("más de cuatro a la vez:", s)
		}
	}
	if s, _ := x.enviar("9.9.8.0", false, false, []byte("hola")); s != "4" {
		t.Fatal("otra red no tiene la culpa:", s)
	}
	if s, _ := x.enviar("9.9.9.0", true, false, []byte("hola")); s != "4" {
		t.Fatal("un servidor de la red no tiene ese tope:", s)
	}
	// En cuanto termina uno, entra el siguiente sin que nadie lo repita.
	time.AfterFunc(100*time.Millisecond, func() {
		for _, c := range cs {
			c.Close()
		}
	})
	if s, _ := x.enviar("9.9.9.0", false, false, []byte("hola")); s != "4" {
		t.Fatal(s)
	}
}

// El trabajo que da un cuerpo depende de lo que ocupa abierto, no de lo que viaja.
func TestRitmoPorRedDeOrigen(t *testing.T) {
	c := normal
	c.Ritmo, c.Seguido = 100<<10, 500<<10
	x := nuevoCartero(t, c)
	b := Comprimir(make([]byte, 100<<10)) // viajan unos 120 bytes
	pasan := 0
	for range 20 {
		switch s, _ := x.enviar("9.9.9.0", false, true, b); s {
		case fmt.Sprint(100 << 10):
			pasan++
		case ErrDespacio.Error():
		default:
			t.Fatal(s)
		}
	}
	if pasan < 5 || pasan > 7 {
		t.Fatal("pasan", pasan)
	}
	if s, _ := x.enviar("9.9.8.0", false, true, b); s != fmt.Sprint(100<<10) {
		t.Fatal("otra red no tiene la culpa:", s)
	}
	if s, _ := x.enviar("9.9.9.0", true, true, b); s != fmt.Sprint(100<<10) {
		t.Fatal("a los servidores de la red no se les mide:", s)
	}
	if !NuevaEntrada(c).aRitmo(netip.MustParsePrefix("9.9.7.0/24"), 5<<20) {
		t.Fatal("una propuesta mayor que lo que se admite de golpe no entraría nunca")
	}
	x.e.mu.Lock() // al cabo de un rato no queda rastro de nadie
	x.e.limpiado = time.Time{}
	for _, l := range x.e.ritmos {
		l.SetBurst(1)
	}
	x.e.c.Seguido = 1
	x.e.mu.Unlock()
	x.e.aRitmo(netip.MustParsePrefix("1.1.1.0/24"), 0)
	if len(x.e.ritmos) != 1 {
		t.Fatal("quedan apuntadas", len(x.e.ritmos))
	}
}

// Miles esperando a la vez no pueden ocupar el procesador ni la cola de los demás.
func TestColaDeEsperaConTope(t *testing.T) {
	c := normal
	c.Envios, c.Espera, c.Plazo = 1, 2*time.Second, 5*time.Second
	x := nuevoCartero(t, c)
	x.aMedias(t, "9.9.9.0", "", 100, []byte("x"))
	hasta(t, "que entre", func() bool { return x.e.Ocupado() > 0 })
	for range esperanPorRed {
		x.aMedias(t, "9.9.9.0", "", 100, []byte("x"))
	}
	hasta(t, "que esperen", func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.cola) == esperanPorRed })
	ini := time.Now()
	if s, _ := x.enviar("9.9.9.0", false, false, []byte("hola")); s != ErrOcupado.Error() || time.Since(ini) > time.Second {
		t.Fatal(s, time.Since(ini))
	}
	if s, _ := x.enviar("9.9.8.0", false, false, []byte("hola")); s != "4" {
		t.Fatal(s)
	}
}

// Muchos a la vez y sin sitio para todos: al acabar no se ha perdido ni un byte de la cuenta.
func TestMuchosALaVezCuadran(t *testing.T) {
	c := ConfigEntrada{Otros: Sitio{300 << 10, 900 << 10}, Origen: Sitio{200 << 10, 600 << 10}, Propios: Sitio{200 << 10, 300 << 10}, Envios: 3, Plazo: 2 * time.Second, Espera: 5 * time.Second}
	x := nuevoCartero(t, c)
	x.entregas = make(chan string, 50000)
	x.mientras = func() {
		if n := x.e.Ocupado(); n > 1700<<10 {
			t.Error("ocupado de más:", n)
		}
	}
	var g sync.WaitGroup
	for i := range 200 {
		g.Go(func() {
			b := bytes.Repeat([]byte{byte(i)}, i*700)
			gz := i%3 == 0
			d := b
			if gz {
				d = Comprimir(b)
			}
			s, err := "", error(nil)
			for range 200 { // como un ordenador que entrega: si no hay sitio, vuelve
				if s, err = x.enviar(fmt.Sprintf("9.9.%d.0", i%7), i%5 == 0, gz, d); s != ErrOcupado.Error() {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if s != fmt.Sprint(len(b)) {
				t.Errorf("%d: %q %v", i, s, err)
			}
		})
	}
	g.Wait()
	if n := x.e.Ocupado(); n != 0 || len(x.e.de) != 0 || len(x.e.cola) != 0 {
		t.Fatal("sin soltar:", n, len(x.e.de), len(x.e.cola))
	}
}

func TestServidoresDeLaRed(t *testing.T) {
	s := NuevosServidores(func() []string { return []string{"https://9.8.7.6/a1", "http://[2001:db8:1:2::9]:8443", "nada"} })
	es := func(d string) bool { return s.Es(&http.Request{RemoteAddr: d}) }
	if !es("9.8.7.6:1234") || !es("[2001:db8:1:2:a::1]:5") || es("9.8.7.5:1234") || es("[2001:db8:1:3::9]:5") || es("") {
		t.Fatal("direcciones mal reconocidas")
	}
	hasta(t, "que termine de buscar", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.mirando })
	if !es("9.8.7.6:1234") {
		t.Fatal("al volver a mirar se ha olvidado")
	}
}

func TestQuienSeVaNoOcupa(t *testing.T) {
	e := NuevaEntrada(normal)
	ctx, fin := context.WithCancel(context.Background())
	fin()
	c := &Cuerpo{e: e, v: Envio{Max: 10, Origen: netip.MustParsePrefix("9.9.9.0/24")}}
	e.uso[0][llegando] = normal.Otros.Llegando // lleno
	if err := c.coger(ctx, llegando, 1); !errors.Is(err, context.Canceled) || len(e.cola) != 0 {
		t.Fatal(err, len(e.cola))
	}
}

func TestRellenar(t *testing.T) {
	for _, n := range []int{0, 1, 63, 64, 65, 500} {
		b := []byte(strings.Repeat("a", n))
		r := Rellenar(b, 64)
		if len(r)%64 != 0 || len(r) >= n+64 || strings.TrimRight(string(r), " ") != string(b) {
			t.Fatalf("%d: %q", n, r)
		}
	}
	if MaxPregunta%RellenoPregunta != 0 {
		t.Fatal("la pregunta más larga no lleva el relleno justo")
	}
}

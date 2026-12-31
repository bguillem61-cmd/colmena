//go:build pruebas

package cliente

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/cifrado"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/vigencias"
)

// lento es el modelo de mentira a la velocidad de un ordenador normal.
type lento struct {
	motor.Motor
	pausa time.Duration
}

func (l lento) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	return l.Motor.Generar(ctx, p, func(f int32, s string) {
		select {
		case <-ctx.Done():
		case <-time.After(l.pausa):
		}
		cada(f, s)
	})
}

type campo struct {
	t      *testing.T
	red    *falsos.Red
	ss     []*httptest.Server
	ps     []*puerta.Puerta
	parar  []func()
	n      *nodo.Nodo
	pararN func()
	datos  string
	pausa  time.Duration
}

func montar(t *testing.T, puertas int, pausa time.Duration) *campo {
	t.Helper()
	return montarCon(t, puertas, pausa, 200)
}

func montarCon(t *testing.T, puertas int, pausa time.Duration, rondasTurno uint64, cambiar ...func(*puerta.Config)) *campo {
	t.Helper()
	c := &campo{t: t, red: falsos.NuevaRed(1, rondasTurno, 2, 20), datos: t.TempDir(), pausa: pausa}
	dir := t.TempDir()
	for i, b := range c.red.Ficheros {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.json", i)), b, 0o600)
	}
	for range puertas {
		s := httptest.NewUnstartedServer(nil)
		c.red.Red.Puertas = append(c.red.Red.Puertas, "http://"+s.Listener.Addr().String())
		c.ss = append(c.ss, s)
	}
	for _, s := range c.ss {
		cp := puerta.Config{Red: c.red.Red, Clave: falsos.Clave(), Ficheros: []string{dir}, Puestos: c.red.Propios()}
		for _, f := range cambiar {
			f(&cp)
		}
		p, err := puerta.Nuevo(cp)
		if err != nil {
			t.Fatal(err)
		}
		s.Config = puerta.Servidor(p.Rutas(), nil)
		s.Start()
		ctx, fin := context.WithCancel(context.Background())
		go p.Correr(ctx)
		c.ps = append(c.ps, p)
		var una sync.Once
		parar := func() { una.Do(func() { s.Listener.Close(); s.CloseClientConnections(); fin() }) }
		c.parar = append(c.parar, parar)
		t.Cleanup(parar)
	}
	c.encender()
	t.Cleanup(func() { c.pararN() })
	return c
}

func (c *campo) encender() {
	c.t.Helper()
	m, err := motor.NuevoFalso(0)
	if err != nil {
		c.t.Fatal(err)
	}
	c.n, err = nodo.Nuevo(nodo.Config{Red: c.red.Red, Datos: c.datos, Clave: c.red.Contestador, SoloContesta: true, ClaveX: c.red.X, Motor: lento{m, c.pausa}, Azar: c.red.Azar})
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, fin := context.WithCancel(context.Background())
	hecho := make(chan error, 1)
	n := c.n
	go func() { hecho <- n.Correr(ctx) }()
	var una sync.Once
	c.pararN = func() {
		una.Do(func() {
			fin()
			select {
			case <-hecho:
			case <-time.After(10 * time.Second):
				c.t.Error("el equipo que contesta no se para")
			}
		})
	}
}

// listo espera a que el equipo esté en línea en todas las puertas.
func (c *campo) listo() {
	c.t.Helper()
	for _, s := range c.ss {
		for i := 0; ; i++ {
			var e struct {
				C []struct {
					En bool `json:"en_linea"`
				} `json:"contestadores"`
			}
			enlace.Pedir(context.Background(), http.DefaultClient, "GET", s.URL+"/v1/estado", nil, &e, 1<<20)
			if len(e.C) == 1 && e.C[0].En {
				break
			}
			if i > 200 {
				c.t.Fatal("el equipo no aparece en línea")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func (c *campo) cliente() *Cliente {
	c.t.Helper()
	x, err := Nuevo(c.red.Red)
	if err != nil {
		c.t.Fatal(err)
	}
	return x
}

var hola = []motor.Mensaje{{Rol: "sistema", Texto: "Sé breve."}, {Rol: "usuario", Texto: "¿Por qué el cielo es azul?"}}

func (c *campo) preguntar(x *Cliente, o Opciones) (string, Resultado, error) {
	var b strings.Builder
	ctx, fin := context.WithTimeout(context.Background(), 60*time.Second)
	defer fin()
	r, err := x.Preguntar(ctx, hola, o, func(s string) { b.WriteString(s) })
	return b.String(), r, err
}

func TestPreguntaNormal(t *testing.T) {
	c := montar(t, 3, 2*time.Millisecond)
	c.listo()
	s, r, err := c.preguntar(c.cliente(), Opciones{MaxFichas: 60})
	if err != nil || r.Fichas == 0 || len(strings.Fields(s)) != r.Fichas || r.Responsable != "Pruebas, S.L." || r.Modelo != c.red.Red.Manifiesto || !r.Salio || r.Equipos != 1 {
		t.Fatalf("%q %+v %v", s, r, err)
	}
	if h := c.n.Estado().Hoy; h.Preguntas != 1 {
		t.Fatalf("%+v", h)
	}
	// Una conversación que no cabe da un error claro y reconocible.
	largo := []motor.Mensaje{{Rol: "usuario", Texto: strings.Repeat("palabra ", 4200)}}
	_, err = c.cliente().Preguntar(context.Background(), largo, Opciones{}, nil)
	if !errors.Is(err, motor.ErrLarga) {
		t.Fatal(err)
	}
	// Cancelar corta enseguida. Alguna respuesta de mentira ya ha terminado con el segundo trozo: se hace otra.
	for i := 0; ; i++ {
		ctx, fin := context.WithCancel(context.Background())
		n := 0
		_, err = c.cliente().Preguntar(ctx, hola, Opciones{}, func(string) {
			if n++; n == 2 {
				fin()
			}
		})
		fin()
		if errors.Is(err, context.Canceled) {
			break
		}
		if err != nil || i == 5 {
			t.Fatal(err)
		}
	}
}

// La puerta no puede saber cuánto se ha escrito: la pregunta viaja con relleno.
func TestPreguntaConRelleno(t *testing.T) {
	c := montar(t, 1, time.Millisecond)
	c.listo()
	var largos []int
	x := c.cliente().ConHTTP(&http.Client{Transport: espia(func(r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/preguntas" {
			return
		}
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		if r.Header.Get("Content-Encoding") == "gzip" {
			b, _ = enlace.Descomprimir(bytes.NewReader(b), 1<<20)
		}
		var q enlace.Pregunta
		json.Unmarshal(b, &q)
		ct, _ := sobre.B64.DecodeString(q.Ct)
		largos = append(largos, len(ct)-16) // etiqueta del cifrado
	})})
	for _, s := range []string{"hola", strings.Repeat("hola ", 60), strings.Repeat("hola ", 110)} {
		if _, err := x.Preguntar(context.Background(), []motor.Mensaje{{Rol: "usuario", Texto: s}}, Opciones{MaxFichas: 5}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(largos) != "[512 512 1024]" {
		t.Fatal(largos)
	}
	// Ni un byte de menos: lo más largo que cabe lo admite la puerta, y uno más ya no sale de aquí.
	for _, l := range []struct {
		n  int
		es error
	}{{enlace.MaxPregunta, nil}, {enlace.MaxPregunta + 1, motor.ErrLarga}} {
		largos = nil
		vacio, _ := json.Marshal(enlace.Conversacion{Mensajes: []enlace.MensajeClaro{{Rol: "usuario"}}, MaxFichas: 5})
		_, err := x.Preguntar(context.Background(), []motor.Mensaje{{Rol: "usuario", Texto: strings.Repeat("a", l.n-len(vacio))}}, Opciones{MaxFichas: 5}, nil)
		if l.es == nil && fmt.Sprint(largos) != fmt.Sprint([]int{enlace.MaxPregunta}) || l.es != nil && (!errors.Is(err, l.es) || len(largos) != 0) {
			t.Fatalf("%d bytes: %v %v", l.n, largos, err)
		}
	}
}

type espia func(*http.Request)

func (f espia) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return http.DefaultTransport.RoundTrip(r)
}

func TestMuereLaPuertaAMitad(t *testing.T) {
	c := montar(t, 3, 15*time.Millisecond)
	c.listo()
	x := c.cliente()
	var b strings.Builder
	var una sync.Once
	muerta := -1
	r, err := x.Preguntar(context.Background(), hola, Opciones{MaxFichas: 200, Avisar: func(e Estado) {}}, func(s string) {
		b.WriteString(s)
		if b.Len() > 10 { // el modelo de mentira nunca termina antes de unas 60 letras
			una.Do(func() { // se apaga la puerta que está sirviendo la respuesta
				for i, p := range c.ps {
					if p.Diagnostico()["flujos"].(int64) > 0 {
						muerta = i
						c.parar[i]()
					}
				}
			})
		}
	})
	if err != nil || muerta < 0 {
		t.Fatal(err, muerta)
	}
	if r.Puertas < 2 {
		t.Fatal("no ha cambiado de puerta")
	}
	// El texto es idéntico al que da el modelo con la misma semilla: nada perdido ni repetido.
	if s := c.esperado(r.ID, 200); s != b.String() {
		t.Fatalf("texto distinto:\n%q\n%q", b.String(), s)
	}
}

// Una puerta se cae y vuelve vacía; entonces se cae la otra a mitad de una respuesta. El equipo tiene que
// reencontrarse con la que volvió y la respuesta terminar entera.
func TestVuelveUnaYMuereLaOtra(t *testing.T) {
	c := montar(t, 2, 25*time.Millisecond)
	c.listo()
	dir := c.ss[0].Listener.Addr().String()
	c.parar[0]()
	time.Sleep(1500 * time.Millisecond) // el equipo se da cuenta de que falta
	var l net.Listener
	var err error
	for i := 0; ; i++ {
		if l, err = net.Listen("tcp", dir); err == nil {
			break
		}
		if i > 50 {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	p, err := puerta.Nuevo(puerta.Config{Red: c.red.Red, Clave: falsos.Clave(), Puestos: c.red.Propios()})
	if err != nil {
		t.Fatal(err)
	}
	s := puerta.Servidor(p.Rutas(), nil)
	go s.Serve(l)
	defer s.Close()
	x := c.cliente()
	var b strings.Builder
	var una sync.Once
	r, err := x.Preguntar(context.Background(), hola, Opciones{MaxFichas: 200}, func(t string) {
		b.WriteString(t)
		una.Do(func() { c.parar[1]() })
	})
	if err != nil || b.String() != c.esperado(r.ID, 200) {
		t.Fatalf("%v\n%q\n%q", err, b.String(), c.esperado(r.ID, 200))
	}
}

// esperado repite la cuenta: mismo modelo, misma entrada y misma semilla pública.
func (c *campo) esperado(id string, max int) string {
	c.t.Helper()
	m, _ := motor.NuevoFalso(0)
	e, err := motor.Entrada(context.Background(), m, c.red.Manifiesto, hola)
	if err != nil {
		c.t.Fatal(err)
	}
	var b strings.Builder
	m.Generar(context.Background(), motor.Peticion{Entrada: e, MaxFichas: max, Muestreo: c.n.MuestreoDeChat(id)}, func(_ int32, s string) { b.WriteString(s) })
	return b.String()
}

// tramposa es una puerta que cambia lo que quiere de lo que pasa por ella.
func tramposa(t *testing.T, destino string, cambiar func(w http.ResponseWriter, r *http.Request, sigue http.Handler)) string {
	u, _ := url.Parse(destino)
	rp := httputil.NewSingleHostReverseProxy(u)
	rp.FlushInterval = -1
	rp.ErrorLog = nil
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cambiar(w, r, rp) }))
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s.URL
}

// flujoCambiado deja pasar el flujo línea a línea por una función.
func flujoCambiado(w http.ResponseWriter, r *http.Request, destino string, linea func(n int, s string) (string, bool)) {
	q, _ := http.NewRequestWithContext(r.Context(), "GET", destino+r.URL.RequestURI(), nil)
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	b := bufio.NewScanner(resp.Body)
	n := 0
	for b.Scan() {
		if strings.HasPrefix(b.Text(), "data:") {
			n++
		}
		s, ok := linea(n, b.Text())
		if !ok {
			return
		}
		if s != "\x00" {
			io.WriteString(w, s+"\n")
		}
		w.(http.Flusher).Flush()
	}
}

func TestPuertasTramposas(t *testing.T) {
	c := montar(t, 2, 4*time.Millisecond)
	c.listo()
	buena := c.ss[0].URL
	esFlujo := func(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/flujo") }
	otra, _ := cifrado.NuevaClave()
	casos := map[string]func(w http.ResponseWriter, r *http.Request, sigue http.Handler){
		"altera un trozo": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) {
				if n == 5 && strings.HasPrefix(s, "data:") {
					s = strings.Replace(s, `"ct":"`, `"ct":"AAAA`, 1)
				}
				return s, true
			})
		},
		"se come un trozo": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) {
				if n == 6 && strings.HasPrefix(s, "data:") {
					return "data: {}", true
				}
				return s, true
			})
		},
		"dice que ya ha terminado": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) {
				if n >= 4 {
					s = strings.Replace(s, `"fin":false`, `"fin":true`, 1)
				}
				return s, true
			})
		},
		"cambia la sal": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) {
				if strings.Contains(s, `"sal"`) {
					return `data: {"sal":"` + strings.Repeat("ab", 16) + `"}`, true
				}
				return s, true
			})
		},
		"cambia la sal a mitad": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) {
				if n == 7 && strings.HasPrefix(s, "data:") {
					return "data: {}\n\nevent: sal\ndata: {\"sal\":\"" + strings.Repeat("cd", 16) + "\"}", true
				}
				return s, true
			})
		},
		"corta a mitad": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			flujoCambiado(w, r, buena, func(n int, s string) (string, bool) { return s, n < 5 })
		},
		"no da trozos pero dice que sigue viva": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			if !esFlujo(r) {
				sigue.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for r.Context().Err() == nil {
				io.WriteString(w, ": sigo\n\n")
				w.(http.Flusher).Flush()
				time.Sleep(100 * time.Millisecond)
			}
		},
		"no contesta nunca": func(w http.ResponseWriter, r *http.Request, _ http.Handler) {
			io.Copy(io.Discard, r.Body) // sin leer el cuerpo, el servidor de pruebas no se entera de que el cliente se va
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Second):
			}
		},
		"dice que no hay nadie": func(w http.ResponseWriter, r *http.Request, _ http.Handler) {
			w.WriteHeader(503)
			io.WriteString(w, `{"error":"sin_equipos","detalle":"no hay nadie"}`)
		},
		"dice que está llena": func(w http.ResponseWriter, r *http.Request, _ http.Handler) {
			w.Header().Set("Retry-After", "3000")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":"espera","detalle":"mucha cola"}`)
		},
		"contesta basura": func(w http.ResponseWriter, r *http.Request, _ http.Handler) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			for r.Context().Err() == nil {
				if _, err := w.Write(bytes.Repeat([]byte("event: trozo data: {{{"), 1000)); err != nil {
					return
				}
			}
		},
		"da otra clave y otra red": func(w http.ResponseWriter, r *http.Request, sigue http.Handler) {
			// El cliente no lee claves de las puertas: aunque /v1/red mienta, no cambia nada.
			if r.URL.Path == "/v1/red" || r.URL.Path == "/v1/estado" {
				fmt.Fprintf(w, `{"red":{"contestadores":[{"nodo":"%s","clave_x":"%s"}]},"contestadores":[]}`, falsos.Dir(falsos.Clave()), sobre.B64.EncodeToString(otra.PublicKey().Bytes()))
				return
			}
			sigue.ServeHTTP(w, r)
		},
	}
	for nombre, f := range casos {
		t.Run(nombre, func(t *testing.T) {
			mala := tramposa(t, buena, f)
			red := c.red.Red
			// Se prueba con la tramposa en primer lugar: se repite hasta que el orden la ponga delante.
			red.Puertas = []string{mala, c.ss[1].URL}
			x, err := Nuevo(red)
			if err != nil {
				t.Fatal(err)
			}
			x.Tiempos.Entregar, x.Tiempos.SinTrozo, x.Tiempos.Silencio = time.Second, 1500*time.Millisecond, 2*time.Second
			pasos := 0
			for range 4 {
				ini := time.Now()
				s, r, err := c.preguntar(x, Opciones{MaxFichas: 40})
				if err != nil {
					t.Fatal(err)
				}
				if s != c.esperado(r.ID, 40) {
					t.Fatalf("texto cambiado: %q", s)
				}
				if enlace.Orden(r.ID, red.Puertas)[0] == mala {
					pasos++
				}
				if d := time.Since(ini); d > 12*time.Second {
					t.Fatal("ha tardado demasiado:", d)
				}
			}
			t.Logf("%d de 4 preguntas empezaron por la puerta tramposa", pasos)
		})
	}
	// Si solo existe la tramposa, hay un error claro y nunca un texto cambiado.
	mala := tramposa(t, buena, casos["altera un trozo"])
	red := c.red.Red
	red.Puertas = []string{mala}
	x, _ := Nuevo(red)
	s, r, err := c.preguntar(x, Opciones{MaxFichas: 40})
	if err != nil && !errors.Is(err, ErrRota) && !errors.Is(err, ErrCortada) {
		t.Fatal(err)
	}
	if !strings.HasPrefix(c.esperado(r.ID, 40), s) {
		t.Fatalf("texto cambiado: %q", s)
	}
}

func TestSinEquipos(t *testing.T) {
	c := montar(t, 2, time.Millisecond)
	c.listo()
	c.pararN()
	x := c.cliente()
	red := c.red.Red
	red.Contestadores = append(red.Contestadores[:0:0], red.Contestadores...)
	red.Contestadores[0].Nodo = falsos.Dir(falsos.Clave()) // un equipo que ninguna puerta conoce
	y, _ := Nuevo(red)
	ini := time.Now()
	_, _, err := c.preguntar(y, Opciones{})
	if !errors.Is(err, ErrSinEquipos) || time.Since(ini) > 5*time.Second {
		t.Fatal(err, time.Since(ini))
	}
	for _, p := range c.parar {
		p()
	}
	if _, _, err = c.preguntar(x, Opciones{}); !errors.Is(err, ErrSinConexion) {
		t.Fatal(err)
	}
	var f *Fallo
	if !errors.As(err, &f) || f.Detalle == "" {
		t.Fatal("falta un texto para la persona")
	}
}

func TestReinicioDelEquipo(t *testing.T) {
	c := montar(t, 2, 20*time.Millisecond)
	c.listo()
	x := c.cliente()
	x.Tiempos.SinTrozo = 2 * time.Second
	var b strings.Builder
	var una sync.Once
	// Al cambiar el turno cambia la semilla, y con ella la respuesta: aquí se prueba el reinicio dentro de un mismo turno.
	t0 := sorteo.TurnoDe(azar.Ronda(time.Now().Unix()), c.red.Red.Perfil.RondasTurno)
	if queda := time.Until(time.Unix(sorteo.InicioTurno(t0+1, c.red.Red.Perfil.RondasTurno), 0)); queda < 25*time.Second {
		time.Sleep(queda + time.Second)
	}
	ini := time.Now()
	r, err := x.Preguntar(context.Background(), hola, Opciones{MaxFichas: 120}, func(s string) {
		b.WriteString(s)
		if b.Len() > 15 {
			una.Do(func() {
				c.pararN()
				c.encender()
			})
		}
	})
	t.Logf("%d fichas en %s", r.Fichas, time.Since(ini))
	// Dentro del mismo turno la semilla es la misma: el texto repetido coincide y no se nota el corte.
	if err != nil || b.String() != c.esperado(r.ID, 120) {
		t.Fatalf("%v\n%q\n%q", err, b.String(), c.esperado(r.ID, 120))
	}
}

func TestClienteLento(t *testing.T) {
	c := montar(t, 2, time.Millisecond)
	c.listo()
	n := 0
	var b strings.Builder
	x := c.cliente()
	r, err := x.Preguntar(context.Background(), hola, Opciones{MaxFichas: 300}, func(s string) {
		if n++; n%20 == 1 && n < 60 {
			time.Sleep(1500 * time.Millisecond)
		}
		b.WriteString(s)
	})
	if err != nil || b.String() != c.esperado(r.ID, 300) {
		t.Fatal(err, b.Len())
	}
}

// Tres personas a la vez y un solo equipo: las que esperan ven su sitio en la cola y todas acaban con su
// respuesta entera, aunque esperar dure más que el plazo de «no contesta».
func TestCola(t *testing.T) {
	c := montar(t, 2, 60*time.Millisecond)
	c.listo()
	x := c.cliente()
	x.Tiempos.SinTrozo, x.Tiempos.SinAvance = 5*time.Second, 5*time.Second // la cola dura más que esto
	var g sync.WaitGroup
	var mu sync.Mutex
	esperaron := 0
	for i := range 3 {
		g.Go(func() {
			var b strings.Builder
			enCola := false
			r, err := x.Preguntar(context.Background(), hola, Opciones{MaxFichas: 130, Avisar: func(e Estado) { enCola = enCola || e.Paso == "cola" && e.Puesto > 0 }}, func(s string) { b.WriteString(s) })
			if err != nil || b.String() != c.esperado(r.ID, 130) {
				t.Errorf("%d: %v (%d letras)", i, err, b.Len())
			}
			if enCola {
				mu.Lock()
				esperaron++
				mu.Unlock()
			}
		})
	}
	g.Wait()
	if esperaron < 1 {
		t.Error("nadie ha visto la cola")
	}
}

// unaVigencia es un contrato Registro con una sola vigencia aprobada, y los ficheros que hacen falta.
type unaVigencia struct {
	a cadena.Aprobacion
	f map[string][]byte
}

func (u *unaVigencia) Ahora(context.Context) (int64, error) { return time.Now().Unix(), nil }
func (u *unaVigencia) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	if que == vigencias.Clave(1) {
		return u.a, nil
	}
	return cadena.Aprobacion{}, nil
}
func (u *unaVigencia) traer(_ context.Context, sha, _ string) ([]byte, error) { return u.f[sha], nil }

// La red cambia de modelo mientras se escribe una respuesta. Esa llega entera, con el modelo con el que empezó, y la siguiente la da el nuevo.
func TestCambiaElModeloAMediaRespuesta(t *testing.T) {
	c := montarCon(t, 2, 30*time.Millisecond, 2)
	c.pararN()
	u := &unaVigencia{f: map[string][]byte{}}
	poner := func(v any) string {
		b, es := v.([]byte)
		if !es {
			b, _ = json.Marshal(v)
		}
		u.f[sobre.ID(b)] = b
		for _, p := range c.ps {
			p.Ofrecer(b)
		}
		return sobre.ID(b)
	}
	const otro = "00f1000000000000000000000000000000000000000000000000000000000000"
	man, camp := c.red.Manifiesto, c.red.Campana
	man.Modelo.Sha256 = otro
	poner(c.red.Ficheros[2])
	camp.Manifiesto = poner(man)
	red := c.red.Red
	red.Contratos.Registro = red.Contratos.Fondo
	desde := sorteo.TurnoDe(azar.Ronda(time.Now().Unix()), 2) + 4
	v := vigencias.Vigencia{V: 1, Red: strings.ToLower(red.Contratos.Liquidador), N: 1, Desde: desde,
		Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Campana: poner(camp), Manifiesto: camp.Manifiesto, FactorMil: 1000}}}
	h, _ := hex.DecodeString(poner(v.Fichero()))
	u.a = cadena.Aprobacion{SHA256: [32]byte(h), Cuando: time.Now().Unix()}
	seg := vigencias.NuevoSeguidor(red, u, u.traer, "", nil)
	if err := seg.Refrescar(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, fin := context.WithCancel(t.Context())
	hecho := make(chan error, 1)
	go func() {
		for sha := strings.Repeat("0", 64); ; sha = otro {
			m, _ := motor.FalsoDe(sha, "")
			n, err := nodo.Nuevo(nodo.Config{Red: red, Datos: c.datos, Clave: c.red.Contestador, SoloContesta: true, ClaveX: c.red.X, Motor: lento{m, c.pausa}, Azar: c.red.Azar, Vigencias: seg})
			if err == nil {
				err = n.Correr(ctx)
			}
			if !errors.Is(err, nodo.ErrOtroModelo) || sha == otro {
				hecho <- err
				return
			}
		}
	}()
	c.listo()
	cambia := time.Unix(sorteo.InicioTurno(desde, 2), 0)
	if time.Until(cambia) < 2*time.Second {
		t.Fatal("la máquina va demasiado lenta para esta prueba")
	}
	time.Sleep(time.Until(cambia.Add(-time.Second)))
	x := c.cliente()
	s, r, err := c.preguntar(x, Opciones{MaxFichas: 100})
	if err == nil && r.Fin == "eog" && time.Now().Before(cambia) { // el largo de lo que escribe la IA de mentira es al azar
		fin()
		<-hecho
		t.Skip("la respuesta ha sido demasiado corta para pillar el cambio a medias")
	}
	if err != nil || len(strings.Fields(s)) != r.Fichas || r.Modelo != c.red.Red.Manifiesto || time.Now().Before(cambia) {
		t.Fatalf("la que estaba a medias: %d de %d, %+v %v", len(strings.Fields(s)), r.Fichas, r, err)
	}
	for r.Modelo == c.red.Red.Manifiesto && err == nil && time.Since(cambia) < 30*time.Second {
		s, r, err = c.preguntar(x, Opciones{MaxFichas: 20})
	}
	if err != nil || r.Modelo != camp.Manifiesto || len(strings.Fields(s)) != r.Fichas {
		t.Fatalf("la siguiente: %q %+v %v", s, r, err)
	}
	fin()
	if err := <-hecho; err != nil {
		t.Fatal(err)
	}
}

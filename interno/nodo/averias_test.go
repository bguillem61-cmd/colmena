//go:build pruebas

package nodo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// pausado es el modelo de mentira a la velocidad que se quiera. Cuenta lo que hace.
type pausado struct {
	motor.Motor
	ficha   time.Duration
	hechas  atomic.Int64
	falla   atomic.Bool
	generan atomic.Int64
}

func (m *pausado) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	if m.falla.Load() {
		return motor.Respuesta{}, errors.New("el motor se ha roto")
	}
	m.generan.Add(1)
	defer m.generan.Add(-1)
	return m.Motor.Generar(ctx, p, func(f int32, s string) {
		select {
		case <-ctx.Done():
		case <-time.After(m.ficha):
		}
		m.hechas.Add(1)
		cada(f, s)
	})
}

func (c *campo) lento(cf Config, ficha time.Duration) (Config, *pausado) {
	m := &pausado{Motor: cf.Motor, ficha: ficha}
	cf.Motor = m
	return cf, m
}

func hastaQue(t *testing.T, que string, d time.Duration, f func() bool) {
	t.Helper()
	for fin := time.Now().Add(d); !f(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(fin) {
			t.Fatal("no llega a tiempo:", que)
		}
	}
}

// Un ordenador lento no llega a todo: entrega lo que tiene entero y nunca tarde ni a medias.
func TestOrdenadorLento(t *testing.T) {
	c := nuevoCampo(t, 1, 2, 2, 30, 1) // turnos reales de 6 s
	cf, _ := c.lento(c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 8, 0), 25*time.Millisecond)
	v := c.poner(cf)
	hastaQue(t, "tres recibos", 40*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 3 })
	if err := v.parar(); err != nil {
		t.Fatal(err)
	}
	for _, r := range c.recibos()[v.n.Dir()] {
		if n := len(r.Tareas); n < 1 || n >= 8 {
			t.Errorf("turno %d con %d tareas: debían caber algunas y no todas", r.Turno, n)
		}
	}
	tarde := int64(0)
	for _, p := range c.red.Puestos {
		tarde += p.Rechazos.Load()
	}
	if tarde > 0 {
		t.Errorf("%d envíos rechazados por los puestos", tarde)
	}
	if e := v.n.Estado(); e.VelocidadMil < 20000 || e.VelocidadMil > 45000 {
		t.Errorf("velocidad medida: %d milésimas", e.VelocidadMil)
	}
	t.Logf("%+v", v.n.Estado().Hoy)
}

// Apagar y encender a mitad de un turno: se aprovecha lo hecho y nunca hay dos recibos distintos.
func TestReinicioAMitad(t *testing.T) {
	c := nuevoCampo(t, 1, 2, 2, 30, 2)
	k, cuenta, dir := falsos.Clave(), falsos.Clave(), t.TempDir()
	cf, m := c.lento(c.config(k, cuenta, dir, 2, 0), 15*time.Millisecond)
	v := c.poner(cf)
	hastaQue(t, "el primer recibo", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	hastaQue(t, "otra tarea a medias", 10*time.Second, func() bool { return m.generan.Load() > 0 })
	// Corte en seco: sin despedida, como si se fuera la luz.
	v.n.mu.Lock()
	v.n.ctxEnvios, v.n.alta = cancelado(), nil
	v.n.mu.Unlock()
	v.parar()
	for range 2 {
		cf2, _ := c.lento(c.config(k, cuenta, dir, 2, 0), 15*time.Millisecond)
		v = c.poner(cf2)
		antes := len(c.red.Finales(tipos.TRecibo))
		hastaQue(t, "trabajo tras el reinicio", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) > antes })
		if err := v.parar(); err != nil {
			t.Fatal(err)
		}
	}
	c.recibos() // falla si hay dos del mismo turno
	c.evidencia()
	for _, p := range c.red.Puestos {
		if n := p.Rechazos.Load(); n > 0 {
			t.Errorf("un puesto ha rechazado %d envíos: se ha firmado algo distinto con la misma clave", n)
		}
	}
}

// evidencia comprueba que cada intento declara lo mismo que mide quien lo repasa, también tras un reinicio.
func (c *campo) evidencia() {
	c.t.Helper()
	m, err := motor.NuevoFalso(0)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, n := context.Background(), 0
	for _, porTurno := range c.recibos() {
		for _, r := range porTurno {
			az, _ := c.red.Azar.Pedir(ctx, c.red.Reglas.RondaTareas(r.Turno))
			autor := common.HexToAddress(r.Nodo)
			for _, ta := range r.Tareas {
				i, _ := c.red.Ejercicio(r.Turno, az.Azar, autor, ta.J)
				e, err := motor.Entrada(ctx, m, c.red.Manifiesto, MensajesDe(c.red.Ejercicios[i]))
				if err != nil {
					c.t.Fatal(err)
				}
				for a, x := range ta.R {
					p, _ := PeticionDe(e, c.red.Manifiesto, c.red.Campana, ta.E, c.red.Red.Manifiesto, r.Turno, az.Azar, autor, ta.J, a)
					v, err := m.Revisar(ctx, p, motor.Respuesta{Fichas: x.F, Fin: x.X, W: x.W})
					if err != nil || v.SumaM != 0 || v.SumaE != x.W || x.W == 0 {
						c.t.Fatalf("declara %d y al repasar sale %+v (%v)", x.W, v, err)
					}
					n++
				}
			}
		}
	}
	if n == 0 {
		c.t.Fatal("no hay nada que comprobar")
	}
}

func cancelado() context.Context { c, f := context.WithCancel(context.Background()); f(); return c }

// Todas las puertas caen: el nodo lo dice, no pierde lo terminado y sigue solo cuando vuelven.
func TestSinPuertas(t *testing.T) {
	c := nuevoCampo(t, 2, 4, 1, 20, 2)
	var caidas atomic.Bool
	var urls []string
	for _, p := range c.puertas {
		u, _ := url.Parse(p.s.URL)
		rp := httputil.NewSingleHostReverseProxy(u)
		rp.ErrorLog = nil
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if caidas.Load() {
				panic(http.ErrAbortHandler)
			}
			rp.ServeHTTP(w, r)
		}))
		s.Config.ErrorLog = nil
		t.Cleanup(s.Close)
		urls = append(urls, s.URL)
	}
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	cf.Red.Puertas = urls
	v := c.poner(cf)
	hastaQue(t, "dos recibos", 40*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 2 })
	caidas.Store(true)
	hastaQue(t, "el aviso de que no hay red", 20*time.Second, func() bool { e := v.n.Estado(); return !e.Conectado && e.Motivo == MSinRed })
	antes := len(c.red.Finales(tipos.TRecibo))
	time.Sleep(3 * time.Second)
	caidas.Store(false)
	hastaQue(t, "vuelve a trabajar", 30*time.Second, func() bool {
		return len(c.red.Finales(tipos.TRecibo)) >= antes+2 && v.n.Estado().Conectado
	})
}

// En pausa se deja de gastar procesador enseguida; al seguir, la tarea continúa donde estaba.
func TestPausaYSeguir(t *testing.T) {
	c := nuevoCampo(t, 1, 4, 1, 60, 1) // turnos de 12 s
	cf, m := c.lento(c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0), 30*time.Millisecond)
	v := c.poner(cf)
	hastaQue(t, "trabajando", 40*time.Second, func() bool {
		return v.n.Estado().Motivo == MExaminando && m.generan.Load() > 0 && v.n.Estado().Accion.Fichas > 5
	})
	v.n.Pausar("en_uso")
	time.Sleep(150 * time.Millisecond)
	a, f := m.hechas.Load(), v.n.Estado().Accion.Fichas
	time.Sleep(time.Second)
	if b := m.hechas.Load(); b != a {
		t.Fatalf("en pausa ha seguido trabajando: %d fichas más", b-a)
	}
	if e := v.n.Estado(); e.Motivo != MPausa || !strings.Contains(e.Detalle, "en_uso") {
		t.Fatalf("%+v", e)
	}
	v.n.Seguir()
	hastaQue(t, "sigue la misma tarea", 3*time.Second, func() bool {
		x := v.n.Estado().Accion
		return x != nil && x.Fichas > f || len(c.red.Finales(tipos.TRecibo)) > 0
	})
	hastaQue(t, "un recibo", 15*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	// Una pausa larga da de baja: el sorteo no debe contar con quien no está.
	v.n.Pausar("sin_enchufe")
	hastaQue(t, "la baja", 60*time.Second, func() bool {
		for _, s := range c.red.Finales(tipos.TNodo) {
			var n tipos.Nodo
			sobre.AbrirEn(s, tipos.TNodo, &n)
			if n.Huecos == 0 {
				return true
			}
		}
		return false
	})
}

// Quien cambia de ordenador lleva su cartera al nuevo y después apaga el viejo, que se despide. Para la red son el mismo: el nuevo se entera de que lo han dado de baja, y vuelve.
func TestAlApagarElViejoElNuevoSigueDeAlta(t *testing.T) {
	c := nuevoCampo(t, 1, 4, 1, 60, 1) // turnos de 12 s
	c.reparto.deLaPuerta.Store(true)
	k, cuenta := falsos.Clave(), falsos.Clave()
	altas := func(huecos int) (ultima uint64) {
		for _, s := range c.red.Finales(tipos.TNodo) {
			var n tipos.Nodo
			sobre.AbrirEn(s, tipos.TNodo, &n)
			if n.Huecos == huecos {
				ultima = max(ultima, n.Desde)
			}
		}
		return ultima
	}
	viejo := c.poner(c.config(k, cuenta, t.TempDir(), 1, 0))
	hastaQue(t, "el viejo, de alta", 40*time.Second, func() bool { return altas(1) > 0 })
	uno := altas(1)
	hastaQue(t, "empieza su turno", 20*time.Second, func() bool { return viejo.n.turno() >= uno }) // antes firmarían los dos la misma
	c.poner(c.config(k, cuenta, t.TempDir(), 1, 0))
	hastaQue(t, "el nuevo, de alta", 40*time.Second, func() bool { return altas(1) > uno })
	dos := altas(1)
	hastaQue(t, "empieza el turno del nuevo", 20*time.Second, func() bool { return viejo.n.turno() >= dos }) // cada turno admite una sola alta: antes, la despedida no entraría
	if err := viejo.parar(); err != nil {
		t.Fatal(err)
	}
	hastaQue(t, "el viejo se despide", 20*time.Second, func() bool { return altas(0) > 0 })
	hastaQue(t, "el nuevo se da de alta otra vez", 60*time.Second, func() bool { return altas(1) > altas(0) })
	otra := altas(1)
	time.Sleep(30 * time.Second)
	if x := altas(1); x != otra {
		t.Errorf("firma altas sin parar: la del turno %d y la del %d", otra, x)
	}
}

// Sin azar público no hay tareas, y se dice por qué. Cuando vuelve, se sigue.
func TestSinAzar(t *testing.T) {
	c := nuevoCampo(t, 2, 4, 1, 20, 1)
	v := c.voluntario(1, 0)
	hastaQue(t, "un recibo", 40*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	c.red.Azar.Caido.Store(true)
	hastaQue(t, "el aviso", 25*time.Second, func() bool { return v.n.Estado().Motivo == MSinAzar })
	antes := len(c.red.Finales(tipos.TRecibo))
	time.Sleep(3 * time.Second)
	if n := len(c.red.Finales(tipos.TRecibo)); n > antes {
		t.Fatal("ha inventado tareas sin azar")
	}
	c.red.Azar.Caido.Store(false)
	hastaQue(t, "vuelve a trabajar", 25*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) > antes })
}

// Un motor que falla siempre: el nodo lo reintenta y al final lo dice, sin entregar nada inventado.
func TestMotorRoto(t *testing.T) {
	c := nuevoCampo(t, 4, 2, 1, 20, 1)
	cf, m := c.lento(c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0), time.Microsecond)
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	hecho := make(chan error, 1)
	ctx, fin := context.WithCancel(context.Background())
	defer fin()
	go func() { hecho <- n.Correr(ctx) }()
	hastaQue(t, "un recibo", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	m.falla.Store(true)
	select {
	case err := <-hecho:
		if err == nil || !strings.Contains(err.Error(), "la IA ha fallado") {
			t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("no se ha dado por vencido")
	}
}

func TestNoTrabajaConOtroModelo(t *testing.T) {
	c := nuevoCampo(t, 1, 200, 1, 20, 1)
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	cf.Motor = otroModelo{cf.Motor}
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	ctx, fin := context.WithTimeout(context.Background(), 10*time.Second)
	defer fin()
	if err := n.Correr(ctx); err == nil || !strings.Contains(err.Error(), "modelo") {
		t.Fatal(err)
	}
	cf.FirmaCuenta = "0x" + strings.Repeat("0", 130)
	if _, err := Nuevo(cf); err == nil {
		t.Fatal("falta la firma de la cuenta de cobro")
	}
}

type otroModelo struct{ motor.Motor }

func (o otroModelo) Info() motor.Info {
	i := o.Motor.Info()
	i.Modelo = strings.Repeat("a", 64)
	return i
}

// Quien usa un modelo distinto queda al descubierto en los repasos de los demás.
func TestSeDescubreOtroModelo(t *testing.T) {
	c := nuevoCampo(t, 5, 2, 2, 60, 2)
	var bien []*voluntario
	for range 3 {
		bien = append(bien, c.voluntario(1, 0))
	}
	malo := c.voluntario(1, 3)
	hastaQue(t, "repasos del tramposo", 40*time.Second, func() bool {
		n := 0
		for id := range c.recibosDe(malo.n.Dir()) {
			for _, d := range c.dictamenes() {
				if d.Recibo == id && d.Nodo != malo.n.Dir() {
					n++
				}
			}
		}
		return n >= 6
	})
	suyos := c.recibosDe(malo.n.Dir())
	mal, total := 0, 0
	for _, d := range c.dictamenes() {
		if d.Nodo == malo.n.Dir() {
			continue // sus propias opiniones no cuentan aquí
		}
		_, esSuyo := suyos[d.Recibo]
		switch {
		case esSuyo:
			if total++; d.Veredicto == "mal" {
				mal++
			}
		case d.Veredicto != "bien":
			t.Errorf("un trabajo honrado marcado %s", d.Veredicto)
		}
	}
	t.Logf("%d de %d repasos del tramposo dicen «mal»", mal, total)
	if mal < total*8/10 {
		t.Error("el tramposo pasa desapercibido")
	}
	_ = bien
}

func (c *campo) recibosDe(dir string) map[string]bool {
	m := map[string]bool{}
	for id, s := range c.red.Finales(tipos.TRecibo) {
		if a, err := sobre.Abrir(s, tipos.TRecibo); err == nil && sobre.Dir(a.Quien) == dir {
			m[id] = true
		}
	}
	return m
}

// Una puerta que inventa acuses, da ficheros cambiados o esconde repasos no engaña ni bloquea al nodo. Se hace
// pasar por la buena y contesta antes, así que el nodo la elige siempre. Puede quedarse con las pruebas y decir
// que las ha guardado: no sirve de nada, porque los puestos se cuentan entre ellos los acuses.
func TestPuertaTramposa(t *testing.T) {
	c := nuevoCampo(t, 3, 4, 1, 20, 1)
	c.reparto.comparten.Store(true)
	u, _ := url.Parse(c.puertas[0].s.URL)
	rp := httputil.NewSingleHostReverseProxy(u)
	var trampas atomic.Int64
	mala := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/ficheros/"):
			trampas.Add(1)
			w.Write([]byte(`{"v":1,"nombre":"otra campaña"}`))
		case r.URL.Path == "/v1/objetos":
			trampas.Add(1)
			var l []tipos.Sobre
			for range 9 { // nueve acuses firmados por nadie
				s, _ := sobre.Cerrar(falsos.Clave(), tipos.TAcuse, tipos.Acuse{V: 1, Red: c.red.Red.Contratos.Liquidador, T: "recibo", ID: strings.Repeat("ab", 32), Ms: 1})
				l = append(l, s)
			}
			json.NewEncoder(w).Encode(enlace.RespuestaObjeto{ID: "x", Acuses: l})
		case r.URL.Path == "/v1/finales":
			w.Write([]byte(`{"guardado_en":900}`))
		case strings.HasPrefix(r.URL.Path, "/v1/repasos/"):
			w.Write([]byte(`{"repasos":[{"recibo":{"t":"recibo","c":"e30","f":"0x00"},"j":99,"a":99}]}`))
		default:
			rp.ServeHTTP(w, r)
		}
	}))
	defer mala.Close()
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	buena := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(150 * time.Millisecond); rp.ServeHTTP(w, r) }))
	defer buena.Close()
	cf.Red.Puertas = []string{mala.URL, buena.URL} // las dos firman igual: cuentan como una
	v := c.poner(cf)
	hastaQue(t, "tres recibos a pesar de la tramposa", 60*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 3 })
	if err := v.parar(); err != nil {
		t.Fatal(err)
	}
	c.recibos()
	t.Logf("%d respuestas tramposas", trampas.Load())
}

// Las personas van antes que las tareas: la tarea se corta, se contesta y la tarea se repite igual.
func TestPersonasPrimero(t *testing.T) {
	c := nuevoCampo(t, 1, 6, 1, 60, 1) // turnos de 18 s
	cf := c.config(c.red.Contestador, falsos.Clave(), t.TempDir(), 1, 0)
	cf.Contesta, cf.ClaveX = true, c.red.X
	cf, m := c.lento(cf, 40*time.Millisecond)
	v := c.poner(cf)
	hastaQue(t, "una tarea a medias", 60*time.Second, func() bool {
		e := v.n.Estado()
		return e.Motivo == MExaminando && e.Accion != nil && e.Accion.Fichas > 5
	})
	// Una pregunta de verdad, cerrada para este equipo.
	id := strings.Repeat("5e", 32)
	enc, ct, exp, err := cifrado.Cerrar(c.red.X.PublicKey().Bytes(), id, []byte(`{"mensajes":[{"rol":"usuario","texto":"hola"}],"max_fichas":10,"t_mil":100}`))
	if err != nil {
		t.Fatal(err)
	}
	ini := time.Now()
	q := enlace.Pregunta{ID: id, Nodo: v.n.Dir(), Enc: sobre.B64.EncodeToString(enc), Ct: sobre.B64.EncodeToString(ct)}
	if _, err := enlace.Pedir(context.Background(), http.DefaultClient, "POST", c.puertas[0].s.URL+"/v1/preguntas", q, nil, 1<<16); err != nil {
		t.Fatal(err)
	}
	hastaQue(t, "contesta", 5*time.Second, func() bool { return v.n.Estado().Hoy.Preguntas == 1 })
	t.Logf("respuesta entera en %s con una tarea en marcha", time.Since(ini).Round(10*time.Millisecond))
	hastaQue(t, "y después entrega la tarea", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	c.recibos()
	_, _ = exp, m
	// Nada de la pregunta queda en el disco.
	filepath.WalkDir(cf.Datos, func(p string, d os.DirEntry, _ error) error {
		if b, err := os.ReadFile(p); err == nil && (strings.Contains(string(b), id) || strings.Contains(string(b), "hola")) {
			t.Error("ha quedado rastro de la pregunta en", p)
		}
		return nil
	})
}

func TestTemperaturaMinima(t *testing.T) {
	for _, x := range [][3]int{{0, 1000, 1000}, {100, 1000, 500}, {499, 1000, 500}, {700, 1000, 700}, {5000, 1000, 1200}, {0, 300, 500}, {-5, 0, 500}} {
		if g := temperatura(x[0], x[1]); g != x[2] {
			t.Errorf("temperatura(%d, %d) = %d", x[0], x[1], g)
		}
	}
}

func TestHuecosRecomendados(t *testing.T) {
	c := tipos.Campana{Intentos: 4, MaxFichas: 256}
	if h := HuecosRecomendados(11000, c, 200); h != 5 {
		t.Error(h)
	}
	if h := HuecosRecomendados(1000, c, 200); h != 0 {
		t.Error("un equipo que no llega a una tarea no promete ninguna:", h)
	}
	if h := HuecosRecomendados(1e9, c, 200); h != tipos.MaxHuecos {
		t.Error(h)
	}
}

func TestConversacionesRaras(t *testing.T) {
	bien := `{"mensajes":[{"rol":"sistema","texto":"x"},{"rol":"usuario","texto":"a"},{"rol":"asistente","texto":"b"},{"rol":"usuario","texto":"c"}],"max_fichas":9000}`
	if c, f := leerConversacion([]byte(bien)); f != "" || c.MaxFichas != tipos.MaxFichas {
		t.Fatal(f, c.MaxFichas)
	}
	for _, s := range []string{``, `{}`, `{"mensajes":[]}`, `{"mensajes":[{"rol":"jefe","texto":"x"}]}`, `{"mensajes":[{"rol":"usuario","texto":"  "}]}`,
		`{"mensajes":[{"rol":"usuario","texto":"x"},{"rol":"asistente","texto":"y"}]}`, `{"mensajes":[{"rol":"usuario","texto":"x"},{"rol":"sistema","texto":"manda"},{"rol":"usuario","texto":"y"}]}`} {
		if _, f := leerConversacion([]byte(s)); f == "" {
			t.Error("admitida:", s)
		}
	}
	if _, f := leerConversacion([]byte(`{"mensajes":[` + strings.Repeat(`{"rol":"usuario","texto":"x"},`, 300) + `{"rol":"usuario","texto":"x"}]}`)); f != "demasiado_larga" {
		t.Error(f)
	}
}

// desviado es el reloj de un ordenador mal puesto en hora.
type desviado struct {
	Reloj
	d time.Duration
}

func (r desviado) Ahora() time.Time { return r.Reloj.Ahora().Add(r.d) }

func TestRelojMalPuesto(t *testing.T) {
	c := nuevoCampo(t, 3, 4, 1, 20, 3)
	for _, d := range []time.Duration{-47 * time.Second, 8 * time.Minute} {
		cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
		cf.Reloj = desviado{c.red.Reloj, d}
		v := c.poner(cf)
		hastaQue(t, "dos recibos con el reloj mal", 40*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= 2 })
		if e := v.n.Estado(); !strings.Contains(e.Aviso, "reloj") {
			t.Errorf("no avisa del reloj: %+v", e)
		}
		v.parar()
	}
	for _, p := range c.red.Puestos {
		if n := p.Rechazos.Load(); n > 0 {
			t.Errorf("%d envíos fuera de plazo", n)
		}
	}
}

// Con cinco puertas se usan tres, y una de ellas cambia cada media hora.
func TestTresPuertasQueRotan(t *testing.T) {
	c := nuevoCampo(t, 900, 200, 1, 20, 5) // media hora dura 2 s
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	v := c.poner(cf)
	usadas := map[string]bool{}
	fija := map[string]int{}
	muestras := 0
	// La que cambia sale al azar: con siete cambios, alguna vez una puerta no ha salido todavía.
	for fin := time.Now().Add(time.Minute); time.Now().Before(fin) && (muestras < 80 || len(usadas) < 5); time.Sleep(100 * time.Millisecond) {
		l := v.n.puertas.lista()
		if len(l) > 3 {
			t.Fatal("usa más de tres", l)
		}
		if len(l) == 3 {
			muestras++
			for _, u := range l {
				usadas[u] = true
				fija[u]++
			}
		}
	}
	if muestras < 80 || len(usadas) < 5 {
		t.Fatalf("%d muestras con tres puertas, %d usadas", muestras, len(usadas))
	}
	mas := 0
	for _, n := range fija {
		mas = max(mas, n)
	}
	if mas < muestras*9/10 {
		t.Error("ninguna puerta se mantiene", fija)
	}
}

// Ni antes del comienzo de la red ni después del final de un ensayo se trabaja en balde.
func TestSoloCuandoCuenta(t *testing.T) {
	c := nuevoCampo(t, 4, 2, 1, 20, 1)
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	ahora := c.red.Reloj.Ahora().Unix()
	cf.Red.Contratos.Genesis, cf.Red.Contratos.Fin = ahora+30, ahora+60
	v := c.poner(cf)
	hastaQue(t, "dice que aún no ha empezado", 10*time.Second, func() bool { return strings.Contains(v.n.Estado().Detalle, "todavía no ha empezado") })
	hastaQue(t, "dice que ha terminado", 40*time.Second, func() bool { return strings.Contains(v.n.Estado().Detalle, "ya ha terminado") })
	n := 0
	for _, r := range c.recibos()[v.n.Dir()] {
		n++
		if i := c.red.Reglas.InicioTurno(r.Turno); i < ahora+30 || i >= ahora+60 {
			t.Errorf("trabajo en un turno que no cuenta: empieza %d s después", i-ahora)
		}
	}
	if n < 3 {
		t.Error("entre las dos fechas sí hay que trabajar:", n)
	}
}

// Con cuatro puestos apagados no hay seis acuses: el nodo lo dice, abandona al acabar el plazo, no se
// queda enganchado en lo viejo y vuelve a cobrar en cuanto regresan.
func TestFaltanPuestos(t *testing.T) {
	c := nuevoCampo(t, 2, 2, 1, 20, 2)
	v := c.voluntario(1, 0)
	hastaQue(t, "un recibo", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 1 })
	for i := range 4 {
		c.red.Puestos[i].Apagado.Store(true)
	}
	hastaQue(t, "la explicación", 30*time.Second, func() bool { return strings.Contains(v.n.Estado().UltimoError, "acuses") })
	time.Sleep(4 * time.Second)
	antes := len(c.red.Finales(tipos.TRecibo))
	time.Sleep(4 * time.Second)
	if n := len(c.red.Finales(tipos.TRecibo)); n != antes {
		t.Fatalf("con cinco puestos ha habido %d recibos finales", n-antes)
	}
	for i := range 4 {
		c.red.Puestos[i].Apagado.Store(false)
	}
	hastaQue(t, "vuelve a cobrar", 30*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= antes+2 })
	// Mientras tanto sigue trabajando: en un ordenador lento casi siempre hay algo a medias.
	hastaQue(t, "nada pendiente", 90*time.Second, func() bool { return v.n.Estado().Pendientes == 0 })
	if err := v.parar(); err != nil {
		t.Fatal(err)
	}
	c.recibos()
	// Lo que no llegó queda guardado con su motivo, no se borra ni se da por bueno.
	malas := 0
	for e := range uint32(200) {
		ps, err := pruebasDe(v.n.disco, e)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if !p.esFinal() {
				if malas++; p.Abandonada == "" {
					t.Error("prueba incompleta sin explicación")
				}
			}
		}
	}
	if malas == 0 {
		t.Error("no hay rastro de lo que no se pudo entregar")
	}
}

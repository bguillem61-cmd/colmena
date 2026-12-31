package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/perfil"
)

// ensenanteDePrueba hace como que enseña: pide la tarjeta, se pone a trabajar y, al pararlo, tarda un poco en entregar.
type ensenanteDePrueba struct {
	antes  func(context.Context) error
	falla  error
	cuenta string

	mu     sync.Mutex
	e      ensenar.Estado
	oyen   []func(ensenar.Estado)
	pausa  bool
	cambio chan struct{}
}

func (x *ensenanteDePrueba) pon(f string, enCarrera bool) {
	x.mu.Lock()
	x.e = ensenar.Estado{Fase: f}
	if enCarrera {
		x.e.Carrera = &ensenar.Carrera{ID: "c", Paso: 3, Aportes: 2, Dentro: 1, Repasos: 4}
	}
	e, l := x.e, x.oyen
	x.mu.Unlock()
	for _, f := range l {
		f(e)
	}
}

func (x *ensenanteDePrueba) Correr(ctx context.Context) error {
	for ctx.Err() == nil {
		x.mu.Lock()
		p, cambio := x.pausa, x.cambio
		x.mu.Unlock()
		if p {
			x.pon(ensenar.Pausado, false)
			select {
			case <-cambio:
			case <-ctx.Done():
			}
			continue
		}
		x.pon(ensenar.Bajando, false)
		if x.falla != nil {
			return x.falla
		}
		if err := x.antes(ctx); err != nil {
			return err
		}
		x.pon(ensenar.Escribiendo, true)
		select {
		case <-cambio:
		case <-ctx.Done():
		}
		x.pon(ensenar.Parando, true)
		time.Sleep(50 * time.Millisecond)
	}
	x.pon(ensenar.Parado, false)
	return ctx.Err()
}

func (x *ensenanteDePrueba) Estado() ensenar.Estado { x.mu.Lock(); defer x.mu.Unlock(); return x.e }
func (x *ensenanteDePrueba) Oir(f func(ensenar.Estado)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.oyen = append(x.oyen, f)
}
func (x *ensenanteDePrueba) pausar(si bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.pausa != si {
		x.pausa = si
		close(x.cambio)
		x.cambio = make(chan struct{})
	}
}
func (x *ensenanteDePrueba) Pausar() { x.pausar(true) }
func (x *ensenanteDePrueba) Seguir() { x.pausar(false) }

type conEnsenar struct {
	*montaje
	puede   atomic.Bool
	falla   error
	hechos  []*ensenanteDePrueba
	borrado atomic.Int64
}

func montarEnsenar(t *testing.T, dir string, cambiar func(*Config, *conEnsenar)) *conEnsenar {
	m := &conEnsenar{}
	m.puede.Store(true)
	m.montaje = montar(t, dir, func(c *Config, mo *montaje) {
		c.Ensenar = &Ensenanza{
			Puede: func() ensenar.Respuesta {
				if m.puede.Load() {
					return ensenar.Respuesta{Puede: true, Motivo: "Puede."}
				}
				return ensenar.Respuesta{Motivo: "Le falta una tarjeta.", Otra: "Puede contestar."}
			},
			Bajado: func() int64 { return 31e9 - m.borrado.Load() },
			Nuevo: func(antes func(context.Context) error) (Ensenante, error) {
				x := &ensenanteDePrueba{antes: antes, falla: m.falla, cambio: make(chan struct{})}
				m.hechos = append(m.hechos, x)
				return x, nil
			},
			Borrar: func() (int64, error) { m.borrado.Store(9e9); return 9e9, nil },
		}
		if cambiar != nil {
			cambiar(c, m)
		}
	})
	return m
}

func (m *conEnsenar) manda(ruta, cuerpo string) string {
	m.t.Helper()
	if err := m.pag.json(context.Background(), "POST", ruta, cuerpo, nil); err != nil {
		return err.Error()
	}
	return ""
}

func (m *conEnsenar) hasta(que string, f func(EstadoEnsenar) bool) EstadoEnsenar {
	m.t.Helper()
	for i := 0; ; i++ {
		if e := m.estado().Ensenar; e != nil && f(*e) {
			return *e
		}
		if i > 200 {
			m.t.Fatalf("no llega: %s; %s", que, jsonDe(m.estado().Ensenar))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func fase(f string) func(EstadoEnsenar) bool {
	return func(e EstadoEnsenar) bool { return e.Fase == f }
}

func TestEnsenarEntero(t *testing.T) {
	m := montarEnsenar(t, t.TempDir(), nil)
	e := m.hasta("sabe si puede", func(e EstadoEnsenar) bool { return e.Puede })
	if e.Encendido || e.Fase != ensenar.Parado || e.AvisoAceptado != nil || e.Bajado != 31e9 {
		t.Fatalf("%s", jsonDe(e))
	}
	// Antes de ponerlo a trabajar hay que haber leído el aviso, que no es el de ayudar.
	if s := m.manda("/local/ensenar/empezar", "{}"); !strings.Contains(s, "409") {
		t.Fatalf("sin aviso: %s", s)
	}
	// Ayudando y con la IA abierta: enseñar lo para todo y la cierra.
	if s := m.manda("/local/empezar", `{"acepta":"x"}`); s != "" {
		t.Fatal(s)
	}
	m.montaje.hasta("ayudando", func(e Estado) bool { return e.Fase == "trabajando" || e.Fase == "espera" })
	if s := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); s != "" {
		t.Fatal(s)
	}
	e = m.hasta("enseñando", fase(ensenar.Escribiendo))
	if x := m.estado(); x.Encendido || x.Fase != "parado" || !e.Encendido || e.Carrera.Dentro != 1 || *e.AvisoAceptado != "2026-12-30" {
		t.Fatalf("%s", jsonDe(x))
	}
	if m.a.abierta() {
		t.Error("la IA de contestar sigue con la tarjeta")
	}
	// Mientras tanto, aquí no se ayuda ni se charla: se dice por qué.
	for ruta, cuerpo := range map[string]string{"/local/empezar": "{}", "/local/chat": `{"mensajes":[{"rol":"usuario","texto":"hola"}]}`} {
		if s := m.manda(ruta, cuerpo); !strings.Contains(s, "409") || !strings.Contains(s, "enseñando") {
			t.Errorf("%s mientras enseña: %q", ruta, s)
		}
	}
	if s := m.manda("/local/ensenar/borrar", "{}"); !strings.Contains(s, "409") {
		t.Errorf("borrar mientras enseña: %s", s)
	}
	// En pausa, la tarjeta vuelve a estar libre para la charla. Al seguir, se cierra otra vez.
	if s := m.manda("/local/ensenar/pausar", "{}"); s != "" {
		t.Fatal(s)
	}
	m.hasta("en pausa", func(e EstadoEnsenar) bool { return e.Fase == ensenar.Pausado && e.Pausado && e.Encendido })
	if r, err := m.pag.preguntar(context.Background(), "hola"); err != nil || r.Respuesta == "" {
		t.Fatalf("en pausa no se puede charlar: %v", err)
	}
	if s := m.manda("/local/ensenar/seguir", "{}"); s != "" {
		t.Fatal(s)
	}
	m.hasta("sigue", fase(ensenar.Escribiendo))
	if m.a.abierta() {
		t.Error("al seguir, la IA de contestar se ha quedado abierta")
	}
	// Parar entrega y suelta la tarjeta.
	if s := m.manda("/local/ensenar/parar", "{}"); s != "" {
		t.Fatal(s)
	}
	m.hasta("parado", func(e EstadoEnsenar) bool { return e.Fase == ensenar.Parado && !e.Encendido })
	if s := m.manda("/local/ensenar/borrar", "{}"); s != "" || m.hasta("borrado", func(e EstadoEnsenar) bool { return e.Bajado == 22e9 }).Bajado != 22e9 {
		t.Error(s)
	}
	if s := m.manda("/local/ensenar/empezar", "{}"); s != "" { // el aviso ya está aceptado
		t.Error(s)
	}
}

func TestEnsenarSigueAlVolverAAbrir(t *testing.T) {
	dir := t.TempDir()
	m := montarEnsenar(t, dir, nil)
	if s := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); s != "" {
		t.Fatal(s)
	}
	m.hasta("enseñando", fase(ensenar.Escribiendo))
	m.cerrar() // se cierra el programa, no se para de enseñar
	m = montarEnsenar(t, dir, nil)
	m.hasta("enseñando otra vez", fase(ensenar.Escribiendo))
	_ = m.manda("/local/ensenar/pausar", "{}")
	m.hasta("en pausa", fase(ensenar.Pausado))
	m.cerrar()
	m = montarEnsenar(t, dir, nil)
	m.hasta("sigue en pausa", fase(ensenar.Pausado))
	_ = m.manda("/local/ensenar/parar", "{}")
	m.hasta("parado", fase(ensenar.Parado))
	m.cerrar()
	m = montarEnsenar(t, dir, nil)
	m.hasta("sabe si puede", func(e EstadoEnsenar) bool { return e.Puede })
	if len(m.hechos) != 0 {
		t.Error("se paró, y al abrir ha vuelto a empezar solo")
	}
}

func TestEnsenarNoPuede(t *testing.T) {
	m := montarEnsenar(t, t.TempDir(), func(_ *Config, m *conEnsenar) { m.puede.Store(false) })
	e := m.hasta("sabe que no puede", func(e EstadoEnsenar) bool { return e.Motivo != "" })
	if e.Puede || e.Otra == "" {
		t.Fatalf("%s", jsonDe(e))
	}
	if s := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); !strings.Contains(s, "409") || !strings.Contains(s, "Le falta una tarjeta") {
		t.Error(s)
	}
	// Un fallo que no se arregla insistiendo se dice, y no se vuelve a empezar solo.
	m = montarEnsenar(t, t.TempDir(), func(_ *Config, m *conEnsenar) {
		m.falla = &ensenar.Averia{Texto: "El motor no ve tu tarjeta.", Causa: errors.New("detalle"), Fija: true}
	})
	if s := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); s != "" {
		t.Fatal(s)
	}
	e = m.hasta("dice el fallo", fase(ensenar.ConFallo))
	if e.Encendido || e.Error != "El motor no ve tu tarjeta." {
		t.Fatalf("%s", jsonDe(e))
	}
}

func TestSinEnsenarNoSeAnuncia(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	if e := m.estado(); e.Ensenar != nil || strings.Contains(strings.Join(e.Funciones, " "), "ensenar") {
		t.Errorf("%s", jsonDe(e))
	}
	if err := m.pag.json(context.Background(), "POST", "/local/ensenar/empezar", `{"acepta":"x"}`, nil); err == nil || !strings.Contains(err.Error(), "501") {
		t.Error(err)
	}
}

// abierta dice si la IA de contestar está en marcha.
func (a *App) abierta() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reparto != nil
}

// Lo que baja quien enseña es el mismo modelo con el que se contesta: la ficha de la IA lo dice en cuanto está, sin volver a abrir el programa.
func TestSeVeLoQueSeHaBajadoParaEnsenar(t *testing.T) {
	dir, man := t.TempDir(), manifiestoDePrueba()
	man.Motor, man.Modelo.Bytes = "", 1000
	ruta := filepath.Join(dir, "modelos", man.Modelo.Archivo)
	m := montarEnsenar(t, dir, func(c *Config, _ *conEnsenar) {
		c.IA = &IALocal{Datos: dir, Dentro: [][]byte{jsonDe(man)}, Carpeta: t.TempDir()}
		nuevo := c.Ensenar.Nuevo
		c.Ensenar.Nuevo = func(antes func(context.Context) error) (Ensenante, error) {
			return nuevo(func(ctx context.Context) error { // baja el modelo, y no el motor de contestar
				if err := errors.Join(os.MkdirAll(filepath.Dir(ruta), 0o755), os.WriteFile(ruta, make([]byte, 1000), 0o644)); err != nil {
					return err
				}
				return antes(ctx)
			})
		}
	})
	if e := m.estado(); e.Modelo == nil || e.Modelo.EnDisco != 0 || e.Modelo.Listo {
		t.Fatalf("aún no hay nada: %s", jsonDe(e.Modelo))
	}
	if f := m.manda("/local/ensenar/empezar", `{"acepta":"2026-12-30"}`); f != "" {
		t.Fatal(f)
	}
	if e := m.montaje.hasta("lo bajado", func(e Estado) bool { return e.Modelo.EnDisco == 1000 }); e.Modelo.Listo {
		t.Error("para contestar le falta el motor")
	}
}

// La página solo puede preguntar por https, menos a las puertas de una red de prueba que no lo usen: sin eso, dice que la red no contesta.
func TestAQuienPuedePreguntarLaPagina(t *testing.T) {
	con := func(l ...string) string { return politicaPara(&perfil.Red{Puertas: l}) }
	if con("https://uno.ejemplo", "https://dos.ejemplo") != politica || politicaPara(nil) != politica {
		t.Error("con https no cambia nada")
	}
	p := con("https://uno.ejemplo", "http://1.2.3.4:8080/", "http://x.ejemplo; script-src *", "http://a b", "http://*")
	if strings.Replace(politica, "'self' https:", "'self' http://1.2.3.4:8080 https:", 1) != p {
		t.Error(p)
	}
}

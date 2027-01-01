package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/tipos"
)

// motorDePrueba escribe números sin modelo. Vigila que nunca lo usen dos a la vez, igual que el de verdad.
type motorDePrueba struct {
	base    motor.Base
	pausa   time.Duration
	largo   int
	dentro  atomic.Int32
	choques atomic.Int32
	fichas  atomic.Int64
	cerrado atomic.Bool
}

func nuevoMotorDePrueba(pausa time.Duration, largo int) *motorDePrueba {
	m := &motorDePrueba{pausa: pausa, largo: largo}
	m.base = motor.NuevaBase(m, []int32{1}, nil)
	return m
}

func (m *motorDePrueba) Siguientes(ctx context.Context, f []int32) ([]motor.Paso, error) {
	select {
	case <-time.After(m.pausa):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	m.fichas.Add(1)
	if m.largo > 0 && len(f) >= m.largo {
		return []motor.Paso{{ID: 1, L: 5}}, nil
	}
	u := int(f[len(f)-1])
	var o []motor.Paso
	for i := range 20 {
		o = append(o, motor.Paso{ID: int32((i*37+u*11)%500 + 2), L: float64((i*7919+u*104729+len(f)*31)%1009) / 300})
	}
	return o, nil
}

func (m *motorDePrueba) usar() func() {
	if m.dentro.Add(1) > 1 {
		m.choques.Add(1)
	}
	return func() { m.dentro.Add(-1) }
}

func (m *motorDePrueba) Info() motor.Info {
	return motor.Info{Motor: "prueba", Clase: "cpu-x64", Modelo: strings.Repeat("a", 64), MaxCtx: 4096}
}

func (m *motorDePrueba) Fichas(_ context.Context, s string) ([]int32, error) {
	var r []int32
	for i := range strings.Fields(s) {
		r = append(r, int32(i%400+2))
	}
	return r, nil
}

func (m *motorDePrueba) Texto(_ context.Context, f []int32) (string, error) {
	return strings.Repeat("a ", len(f)), nil
}

func (m *motorDePrueba) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	defer m.usar()()
	return m.base.Generar(ctx, p, func(f int32) {
		if cada != nil {
			cada(f, fmt.Sprintf("p%d ", f))
		}
	})
}

func (m *motorDePrueba) Revisar(ctx context.Context, p motor.Peticion, r motor.Respuesta) (tipos.Revision, error) {
	defer m.usar()()
	return m.base.Revisar(ctx, p, r)
}

func (m *motorDePrueba) Cerrar() error { m.cerrado.Store(true); return nil }

// iaDePrueba imita bajar y abrir.
type iaDePrueba struct {
	m         *motorDePrueba
	mu        sync.Mutex
	listo     bool
	bajar     func(ctx context.Context, avance func(string, int64, int64)) error
	abiertos  int
	errAbrir  error
	manifiest tipos.Manifiesto
	cambia    func(sha string) // con mu tomado: pone el motor y el manifiesto del otro modelo
	otra      Preparacion      // la siguiente, para bajarla sin tocar esta
}

func manifiestoDePrueba() tipos.Manifiesto {
	var m tipos.Manifiesto
	m.V, m.Motor = 1, "prueba"
	m.Modelo.Nombre, m.Modelo.Origen, m.Modelo.Licencia = "Modelo de prueba", "nadie", "Apache-2.0"
	m.Modelo.Archivo, m.Modelo.Bytes, m.Modelo.Sha256 = "m.gguf", 1000, strings.Repeat("a", 64)
	m.Plantilla = tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{3}, CierraTurno: []int32{4}, Sistema: "s ", Usuario: "u ", Asistente: "a ", Entre: " "}
	m.Fin = []int32{1}
	m.Muestreo = tipos.Muestreo{TMil: 1000, MinPMil: 100, K: 64}
	m.Umbrales = tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	return m
}

func (i *iaDePrueba) Manifiesto(context.Context) (tipos.Manifiesto, []byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.manifiest, jsonDe(i.manifiest), nil
}
func (i *iaDePrueba) Otra(string) Preparacion { return i.otra }
func (i *iaDePrueba) Listo() bool             { i.mu.Lock(); defer i.mu.Unlock(); return i.listo }
func (i *iaDePrueba) Cambiar(sha string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.listo = false
	i.cambia(sha)
}
func (i *iaDePrueba) Bajar(ctx context.Context, avance func(string, int64, int64)) error {
	if i.bajar != nil {
		if err := i.bajar(ctx, avance); err != nil {
			return err
		}
	}
	i.mu.Lock()
	i.listo = true
	i.mu.Unlock()
	return nil
}
func (i *iaDePrueba) Abrir(context.Context) (motor.Motor, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.abiertos++
	if i.errAbrir != nil {
		return nil, i.errAbrir
	}
	return i.m, nil
}

type carteraDePrueba struct{}

func (carteraDePrueba) Cuenta() string { return "0x00000000000000000000000000000000000000c1" }
func (carteraDePrueba) Nodo() string   { return "0x00000000000000000000000000000000000000d1" }
func (carteraDePrueba) Palabras() ([]string, error) {
	return strings.Fields(strings.Repeat("uno ", 12)), nil
}
func (carteraDePrueba) CodigoCopia() string { return "ABCD-EFGH" }

// nodoDePrueba gasta el motor sin parar, como un nodo de verdad.
type nodoDePrueba struct {
	m      motor.Motor
	hechas atomic.Int64
	mu     sync.Mutex
	pausa  string
	falla  error
}

func (n *nodoDePrueba) Correr(ctx context.Context) error {
	if n.falla != nil {
		return n.falla
	}
	for ctx.Err() == nil {
		_, err := n.m.Generar(ctx, motor.Peticion{Entrada: []int32{5, 6, 7}, MaxFichas: 30, Muestreo: motor.Muestreo{TMil: 1000, MinPMil: 100, K: 64}}, nil)
		if err == nil {
			n.hechas.Add(1)
		}
	}
	return ctx.Err()
}
func (n *nodoDePrueba) Estado() EstadoNodo {
	return EstadoNodo{Motivo: "examinando", Conectado: true, Puerta: "https://p", Hoy: EstadoHoy{Tareas: n.hechas.Load()}}
}
func (n *nodoDePrueba) Pausar(m string) { n.mu.Lock(); n.pausa = m; n.mu.Unlock() }
func (n *nodoDePrueba) Seguir()         { n.mu.Lock(); n.pausa = ""; n.mu.Unlock() }

var webDePrueba = fstest.MapFS{
	"index.html":           {Data: []byte("<!doctype html><title>x</title>" + huecoToken + "<script src=/assets/a.js></script>")},
	"assets/a.js":          {Data: []byte("1")},
	"manifest.webmanifest": {Data: []byte("{}")},
	"icono.svg":            {Data: []byte("<svg/>")},
	"letras/geist.woff2":   {Data: []byte("1")},
}

type montaje struct {
	t    *testing.T
	a    *App
	ia   *iaDePrueba
	nodo *nodoDePrueba
	sen  *atomic.Pointer[Senales]
	fin  chan error
	stop context.CancelFunc
	pag  *pagina
	dir  string
}

func quieto() Senales { return Senales{Uso: UsoConocido, Inactivo: time.Hour, Energia: Enchufado} }

// preparar deja el programa entero, con piezas de mentira, a falta de abrirlo.
func preparar(t *testing.T, dir string, cambiar func(*Config, *montaje)) *montaje {
	t.Helper()
	m := &montaje{t: t, dir: dir, sen: &atomic.Pointer[Senales]{}, fin: make(chan error, 1)}
	s := quieto()
	m.sen.Store(&s)
	m.ia = &iaDePrueba{m: nuevoMotorDePrueba(time.Millisecond, 0), manifiest: manifiestoDePrueba()}
	red := perfil.Red{V: 1, Perfil: perfil.Perfiles["ensayo-publico"]}
	c := Config{Dir: dir, Version: "0.1.0", Puerto: puertoLibre(t), Web: webDePrueba, Mudo: true, Red: &red, RedCruda: []byte(`{"v":1,"nombre":"cruda"}`),
		Simbolo: "ENSAYO", IA: m.ia, Cartera: func() (Cartera, error) { return carteraDePrueba{}, nil },
		NuevoNodo: func(_ context.Context, mo motor.Motor, _ int) (Nodo, error) {
			if m.nodo == nil {
				m.nodo = &nodoDePrueba{}
			}
			m.nodo.m = mo
			return m.nodo, nil
		},
		Huecos:   func(context.Context, int64) (int, error) { return 4, nil },
		Senales:  func(context.Context) Senales { return *m.sen.Load() },
		Registro: log.New(io.Discard, "", 0), DuraPrueba: 50 * time.Millisecond, SinLimites: true}
	if cambiar != nil {
		cambiar(&c, m)
	}
	a, err := Nueva(c)
	if err != nil {
		t.Fatal(err)
	}
	m.a = a
	return m
}

// montar abre ese programa y entra en su página como un navegador.
func montar(t *testing.T, dir string, cambiar func(*Config, *montaje)) *montaje {
	t.Helper()
	m := preparar(t, dir, cambiar)
	ctx, stop := context.WithCancel(context.Background())
	m.stop = stop
	go func() { m.fin <- m.a.Correr(ctx) }()
	t.Cleanup(m.cerrar)
	cx, soltar := context.WithTimeout(context.Background(), 10*time.Second)
	defer soltar()
	u, err := avisarAlAbierto(cx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.pag, err = entrarComoNavegador(cx, u); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m *montaje) cerrar() {
	m.stop()
	select {
	case err := <-m.fin:
		if err != nil && !errors.Is(err, context.Canceled) {
			m.t.Errorf("al cerrar: %v", err)
		}
		m.fin <- nil
	case <-time.After(10 * time.Second):
		m.t.Error("el programa no se cierra")
	}
	if n := m.ia.m.choques.Load(); n > 0 {
		m.t.Errorf("el motor se usó dos veces a la vez: %d", n)
	}
}

func puertoLibre(t *testing.T) int {
	t.Helper()
	l, err := escucharLibre()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (m *montaje) estado() Estado {
	m.t.Helper()
	var e Estado
	if err := m.pag.json(context.Background(), http.MethodGet, "/local/estado", "", &e); err != nil {
		m.t.Fatal(err)
	}
	return e
}

func (m *montaje) manda(ruta, cuerpo string) {
	m.t.Helper()
	if err := m.pag.json(context.Background(), http.MethodPost, ruta, cuerpo, nil); err != nil {
		m.t.Fatal(err)
	}
}

// hasta espera a que el estado cumpla algo.
func (m *montaje) hasta(que string, si func(Estado) bool) Estado {
	m.t.Helper()
	var e Estado
	for limite := time.Now().Add(15 * time.Second); time.Now().Before(limite); time.Sleep(20 * time.Millisecond) {
		if e = m.estado(); si(e) {
			return e
		}
	}
	m.t.Fatalf("no llega a «%s»: %s", que, jsonDe(e))
	return e
}

func faseEs(f, motivo string) func(Estado) bool {
	return func(e Estado) bool {
		return e.Fase == f && (motivo == "" && e.Motivo == nil || e.Motivo != nil && *e.Motivo == motivo)
	}
}

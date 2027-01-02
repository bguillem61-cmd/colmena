//go:build pruebas

package nodo

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/puerta"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// banco de pruebas: una red entera en este proceso.
type campo struct {
	t       *testing.T
	red     *falsos.Red
	puertas []*puertaViva
	reg     *slog.Logger
	reparto reparto
}

type puertaViva struct {
	p     *puerta.Puerta
	s     *httptest.Server
	parar func()
}

func nuevoCampo(t *testing.T, veces float64, rondas uint64, intentos, maxFichas, puertas int) *campo {
	return campoCon(t, falsos.NuevaRed(veces, rondas, intentos, maxFichas), puertas)
}

func campoCon(t *testing.T, red *falsos.Red, puertas int, cambiar ...func(*puerta.Config)) *campo {
	t.Helper()
	nivel := slog.LevelError
	if testing.Verbose() {
		nivel = slog.LevelDebug
	}
	c := &campo{t: t, red: red, reg: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: nivel}))}
	dir := t.TempDir()
	for i, b := range c.red.Ficheros {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.json", i)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var ss []*httptest.Server
	for range puertas {
		s := httptest.NewUnstartedServer(nil)
		c.red.Red.Puertas = append(c.red.Red.Puertas, "http://"+s.Listener.Addr().String())
		ss = append(ss, s)
	}
	for _, s := range ss {
		cp := puerta.Config{Red: c.red.Red, Clave: falsos.Clave(), Version: "prueba", Ficheros: []string{dir}, Puestos: c.red.Propios(), Ahora: c.red.Reloj.Ahora, Registro: c.reg}
		for _, f := range cambiar {
			f(&cp)
		}
		p, err := puerta.Nuevo(cp)
		if err != nil {
			t.Fatal(err)
		}
		s.Config = puerta.Servidor(c.conRepasos(p.Rutas()), nil)
		s.Start()
		ctx, fin := context.WithCancel(context.Background())
		go p.Correr(ctx)
		v := &puertaViva{p: p, s: s}
		v.parar = func() { fin(); s.CloseClientConnections(); s.Listener.Close() }
		c.puertas = append(c.puertas, v)
		t.Cleanup(v.parar)
	}
	return c
}

type voluntario struct {
	n      *Nodo
	k      *ecdsa.PrivateKey
	cuenta *ecdsa.PrivateKey
	dir    string
	parar  func() error
}

func (c *campo) config(k, cuenta *ecdsa.PrivateKey, dir string, huecos, variante int) Config {
	m, err := motor.NuevoFalso(variante)
	if err != nil {
		c.t.Fatal(err)
	}
	f, _ := sobre.FirmarTexto(cuenta, sobre.TextoCuenta(crypto.PubkeyToAddress(k.PublicKey)))
	return Config{Red: c.red.Red, Datos: dir, Clave: k, Cuenta: falsos.Dir(cuenta), FirmaCuenta: f, Huecos: huecos, Motor: m,
		Azar: c.red.Azar, Reloj: c.red.Reloj, Registro: c.reg.With("nodo", falsos.Dir(k)[:8])}
}

func (c *campo) poner(cf Config) *voluntario {
	c.t.Helper()
	n, err := Nuevo(cf)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, fin := context.WithCancel(context.Background())
	hecho := make(chan error, 1)
	go func() { hecho <- n.Correr(ctx) }()
	parado := false
	v := &voluntario{n: n, k: cf.Clave, dir: cf.Datos}
	v.parar = func() error {
		if parado {
			return nil
		}
		parado = true
		fin()
		select {
		case err := <-hecho:
			return err
		case <-time.After(15 * time.Second):
			return fmt.Errorf("el nodo no se para")
		}
	}
	c.t.Cleanup(func() { v.parar() })
	return v
}

func (c *campo) voluntario(huecos, variante int) *voluntario {
	return c.poner(c.config(falsos.Clave(), falsos.Clave(), c.t.TempDir(), huecos, variante))
}

// recibos finales de cada nodo, ya comprobados con las reglas públicas.
func (c *campo) recibos() map[string]map[uint64]tipos.Recibo {
	c.t.Helper()
	m := map[string]map[uint64]tipos.Recibo{}
	for id, s := range c.red.Finales(tipos.TRecibo) {
		var r tipos.Recibo
		a, err := sobre.AbrirEn(s, tipos.TRecibo, &r)
		if err != nil {
			c.t.Fatal(err)
		}
		d := sobre.Dir(a.Quien)
		if m[d] == nil {
			m[d] = map[uint64]tipos.Recibo{}
		}
		if _, ya := m[d][r.Turno]; ya {
			c.t.Fatalf("dos recibos del mismo turno: %s", id)
		}
		m[d][r.Turno] = r
		az, err := c.red.Azar.Pedir(context.Background(), c.red.Reglas.RondaTareas(r.Turno))
		if err != nil {
			c.t.Fatal(err)
		}
		for i, x := range r.Tareas {
			if _, e := c.red.Ejercicio(r.Turno, az.Azar, common.Address(a.Quien), i); x.J != i || e != x.E || len(x.R) != c.red.Campana.Intentos {
				c.t.Fatalf("la tarea %d no es la que tocaba: %+v", i, x)
			}
			for _, y := range x.R {
				if y.F == nil || !entregable(motor.Respuesta{Fichas: y.F, Fin: y.X, W: y.W}, c.red.Campana.MaxFichas) {
					c.t.Fatalf("intento que no vale: %+v", y)
				}
			}
		}
	}
	return m
}

func (c *campo) dictamenes() []tipos.Dictamen {
	var v []tipos.Dictamen
	for _, s := range c.red.Finales(tipos.TDictamen) {
		var d tipos.Dictamen
		if _, err := sobre.AbrirEn(s, tipos.TDictamen, &d); err != nil {
			c.t.Fatal(err)
		}
		v = append(v, d)
	}
	return v
}

func (c *campo) leerCuerpo(s tipos.Sobre, v any) {
	c.t.Helper()
	if _, err := sobre.AbrirEn(s, s.T, v); err != nil {
		c.t.Fatal(err)
	}
}

func (c *campo) turnosEn(d time.Duration) int {
	return int(float64(d) * c.red.Reloj.Veces / float64(time.Duration(c.red.Red.Perfil.RondasTurno)*3*time.Second))
}

func TestVariosNodosMuchosTurnos(t *testing.T) {
	veces := 5.0
	if conDetector { // cada operación es unas diez veces más lenta: los turnos no pueden ir tan deprisa
		veces = 1
	} else if runtime.GOOS == "windows" { // en los de GitHub no daba tiempo a las dos tareas de cada turno
		veces = 2
	}
	c := nuevoCampo(t, veces, 2, 2, 60, 3) // con menos de 48 fichas no hay nada que repasar
	var vs []*voluntario
	for range 4 {
		vs = append(vs, c.voluntario(2, 0))
	}
	dura := time.Duration(70 / veces * float64(time.Second))
	time.Sleep(dura)
	for _, v := range vs {
		if e := v.n.Estado(); !e.Conectado || !e.Alta || e.Hoy.Tareas == 0 || e.Puertas != 3 {
			t.Errorf("estado: %+v", e)
		}
		if err := v.parar(); err != nil {
			t.Error(err)
		}
	}
	rs := c.recibos()
	quiero := c.turnosEn(dura) - 4
	total, cortos := 0, 0
	for _, v := range vs {
		n := len(rs[v.n.Dir()])
		total += n
		if n < quiero {
			t.Errorf("%s: %d recibos en %d turnos", v.n.Dir(), n, quiero+4)
		}
		for _, r := range rs[v.n.Dir()] {
			if len(r.Tareas) != 2 {
				cortos++
			}
		}
	}
	// En un ordenador lento o muy cargado puede no dar tiempo a la segunda tarea. No debe ser lo normal.
	if cortos > total/3 {
		t.Errorf("%d recibos de %d sin todas sus tareas", cortos, total)
	}
	ds := c.dictamenes()
	bien := 0
	for _, d := range ds {
		if d.Veredicto == "bien" {
			bien++
		}
	}
	t.Logf("%d recibos finales, %d dictámenes finales, %d bien", total, len(ds), bien)
	if len(ds) < total || bien != len(ds) {
		t.Errorf("dictámenes: %d de %d recibos, %d bien", len(ds), total, bien)
	}
	// Las bajas dejan a todos fuera.
	n := 0
	for _, s := range c.red.Finales(tipos.TNodo) {
		var a tipos.Nodo
		sobre.AbrirEn(s, tipos.TNodo, &a)
		if a.Huecos == 0 {
			n++
		}
	}
	if n != len(vs) {
		t.Errorf("%d bajas de %d", n, len(vs))
	}
	// Las pruebas quedan en el disco, completas.
	for _, v := range vs {
		fs, _ := filepath.Glob(filepath.Join(v.dir, "nodo", "pruebas", "*", "*recibo*.gz"))
		if len(fs) < len(rs[v.n.Dir()])-1 {
			t.Errorf("faltan pruebas en el disco: %d de %d", len(fs), len(rs[v.n.Dir()]))
		}
	}
}

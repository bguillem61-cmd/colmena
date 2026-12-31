//go:build pruebas

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/cliente"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/vigencias"
)

// unaAprobada es un contrato Registro con una sola vigencia, la 1, y los ficheros que dan las puertas.
type unaAprobada struct {
	a cadena.Aprobacion
	f map[string][]byte
}

func (r unaAprobada) Ahora(context.Context) (int64, error) { return time.Now().Unix(), nil }
func (r unaAprobada) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	if que == vigencias.Clave(1) {
		return r.a, nil
	}
	return cadena.Aprobacion{}, nil
}
func (r unaAprobada) traer(_ context.Context, sha, _ string) ([]byte, error) {
	if b := r.f[sha]; b != nil {
		return b, nil
	}
	return nil, errors.New("no está")
}

// dadas cuenta las veces que las puertas dan cada pregunta al equipo.
type dadas struct {
	mu    sync.Mutex
	veces map[string]int
}

type copiado struct {
	http.ResponseWriter
	b bytes.Buffer
}

func (c *copiado) Write(b []byte) (int, error) { c.b.Write(b); return c.ResponseWriter.Write(b) }
func (c *copiado) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (d *dadas) apunta(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sondeo" {
			h.ServeHTTP(w, r)
			return
		}
		c := &copiado{ResponseWriter: w}
		h.ServeHTTP(c, r)
		var x enlace.RespuestaSondeo
		if json.Unmarshal(c.b.Bytes(), &x) == nil && x.Pregunta != nil {
			d.mu.Lock()
			d.veces[x.Pregunta.ID]++
			d.mu.Unlock()
		}
	})
}

// La red pasa a otra IA y la gente pregunta justo entonces: antes, en ese mismo instante y mientras se abre la nueva, que tarda más de lo que una puerta espera a un equipo
// que calla. Todas las preguntas se contestan: esperan en las puertas. Antes, el equipo desaparecía mientras la abría, y las que esperaban fallaban.
func TestPreguntarMientrasCambiaLaIA(t *testing.T) { preguntarMientrasCambia(t, "la abre") }

// Lo mismo a quien no ha podido bajar la nueva, y a quien la tiene pero no le arranca: siguen con la de antes, y tampoco pierden ninguna.
func TestPreguntarAQuienNoLaTiene(t *testing.T)   { preguntarMientrasCambia(t, "no la tiene") }
func TestPreguntarAQuienNoLeArranca(t *testing.T) { preguntarMientrasCambia(t, "no le arranca") }

func preguntarMientrasCambia(t *testing.T, que string) {
	const rondas, tarda, ausente = 1, 6 * time.Second, 2500 * time.Millisecond // turnos de tres segundos
	red := falsos.NuevaRed(1, rondas, 2, 20)
	red.Red.Contratos.Registro = "0x" + strings.Repeat("ee", 20)
	man, camp := red.Manifiesto, red.Campana
	man.Modelo.Nombre, man.Modelo.Sha256 = "Otro", "00f1"+strings.Repeat("0", 60)
	bm, _ := json.Marshal(man)
	camp.Manifiesto = sobre.ID(bm)
	bc, _ := json.Marshal(camp)
	desde := sorteo.TurnoDe(azar.Ronda(time.Now().Unix()), rondas) + 3
	cambia := time.Unix(sorteo.InicioTurno(desde, rondas), 0)
	v := vigencias.Vigencia{V: 1, Red: strings.ToLower(red.Red.Contratos.Liquidador), N: 1, Desde: desde,
		Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Campana: sobre.ID(bc), Manifiesto: sobre.ID(bm), FactorMil: 1000}}}.Fichero()
	h, _ := hex.DecodeString(sobre.ID(v))
	r := unaAprobada{cadena.Aprobacion{SHA256: [32]byte(h), Cuando: time.Now().Unix()}, map[string][]byte{}}
	for _, b := range append(red.Ficheros, bm, bc, v) {
		r.f[sobre.ID(b)] = b
	}
	ctx, fin := context.WithCancel(t.Context())
	defer fin()
	d := &dadas{veces: map[string]int{}}
	var ss []*httptest.Server
	for range 2 {
		s := httptest.NewUnstartedServer(nil)
		red.Red.Puertas = append(red.Red.Puertas, "http://"+s.Listener.Addr().String())
		ss = append(ss, s)
	}
	for _, s := range ss {
		l := puerta.LimitesNormales(red.Red.Perfil)
		l.EnLinea, l.Arranque = ausente, time.Millisecond
		p, err := puerta.Nuevo(puerta.Config{Red: red.Red, Clave: falsos.Clave(), Puestos: red.Propios(), Limites: &l})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range r.f {
			if que == "la abre" || !bytes.Equal(b, bm) { // sin su ficha, la nueva no se puede bajar, ni volver a bajar la que no arranca
				p.Ofrecer(b)
			}
		}
		s.Config = puerta.Servidor(d.apunta(p.Rutas()), nil)
		s.Start()
		defer s.CloseClientConnections()
		go p.Correr(ctx)
	}
	reg := slog.New(slog.DiscardHandler)
	seg := vigencias.NuevoSeguidor(red.Red, r, r.traer, "", reg)
	if err := seg.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	ia := nuevaIADeTodos(red.Red, t.TempDir(), "", func(string) [][]byte { return nil }, reg)
	ia.listas[red.Red.Manifiesto] = func(context.Context) (motor.Motor, error) { return motor.FalsoDe("", "") }
	luego := red.Red.Manifiesto // con cuál tiene que contestar después del cambio
	switch que {
	case "la abre":
		luego = sobre.ID(bm)
		ia.listas[luego] = func(ctx context.Context) (motor.Motor, error) {
			dormir(ctx, tarda)
			return motor.FalsoDe(man.Modelo.Sha256, "")
		}
	case "no le arranca":
		ia.listas[sobre.ID(bm)] = func(context.Context) (motor.Motor, error) { return nil, errors.New("no arranca") }
	}
	acabado := make(chan struct{})
	go func() {
		defer close(acabado)
		contestarSiempre(ctx, nodo.Config{Red: red.Red, Datos: t.TempDir(), Clave: red.Contestador, ClaveX: red.X, SoloContesta: true, Azar: red.Azar, Registro: reg, Vigencias: seg}, ia, reg)
	}()
	defer func() { fin(); <-acabado }()
	x, err := cliente.Nuevo(red.Red)
	if err != nil {
		t.Fatal(err)
	}
	var g sync.WaitGroup
	for i := -6; i < 14; i++ { // de medio segundo antes a mitad de lo que tarda en abrirse
		g.Go(func() {
			des := time.Duration(i) * 150 * time.Millisecond
			time.Sleep(time.Until(cambia.Add(des)))
			ini := time.Now()
			q, err := x.Preguntar(ctx, []motor.Mensaje{{Rol: "usuario", Texto: "hola"}}, cliente.Opciones{MaxFichas: 5}, nil)
			if err != nil || q.Fichas == 0 {
				t.Errorf("preguntando %v después del cambio, a los %v: %v", des, time.Since(ini).Round(time.Millisecond), err)
			} else if i > 0 && q.Modelo != luego {
				t.Errorf("preguntando %v después del cambio contesta con %.12s…", des, q.Modelo)
			}
		})
	}
	g.Wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, n := range d.veces {
		if n > 1 {
			t.Errorf("la pregunta %.12s… se ha dado %d veces: se ha perdido por el camino, y quien la hizo ha esperado de más", id, n)
		}
	}
	if len(d.veces) != 20 {
		t.Errorf("se han dado %d de 20", len(d.veces))
	}
}

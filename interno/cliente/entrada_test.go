//go:build pruebas

package cliente

import (
	"context"
	"errors"
	"fmt"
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
	"colmena/interno/contestadores"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/puerta"
	"colmena/interno/puerta/falsos"
)

// barrio son varias puertas de gente distinta y un equipo que contesta, que lleva la primera y lo dice. Espera en ella y en unas cuantas más; por las otras se llega con un relevo. Delante de cada una se cuentan
// las preguntas que llegan sin pasar antes por otra.
type barrio struct {
	red      perfil.Red
	urls     []string
	directas []atomic.Int64
	servir   []*httptest.Server
}

func nuevoBarrio(t *testing.T, puertas int) *barrio {
	t.Helper()
	x := falsos.NuevaRed(1, 200, 2, 20)
	b := &barrio{red: x.Red, directas: make([]atomic.Int64, puertas)}
	b.red.Contestadores, b.red.Puertas = nil, nil
	ctx, fin := context.WithCancel(context.Background())
	t.Cleanup(fin)
	dir := t.TempDir()
	for i, f := range x.Ficheros {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.json", i)), f, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var detras []*httptest.Server
	for i := range puertas {
		d := httptest.NewUnstartedServer(nil)
		u, _ := url.Parse("http://" + d.Listener.Addr().String())
		h := httputil.NewSingleHostReverseProxy(u)
		h.FlushInterval = -1
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/v1/preguntas" && r.URL.Query().Get("relevo") == "" {
				b.directas[i].Add(1)
			}
			h.ServeHTTP(w, r) // con el nombre por el que se ha llegado: el equipo firma para él
		}))
		b.servir, b.urls, detras = append(b.servir, s), append(b.urls, s.URL), append(detras, d)
		t.Cleanup(func() { s.CloseClientConnections(); s.Close(); d.CloseClientConnections(); d.Close() })
	}
	b.red.Puertas = b.urls
	for i, d := range detras {
		p, err := puerta.Nuevo(puerta.Config{Red: b.red, Clave: falsos.Clave(), Ficheros: []string{dir}, Puestos: x.Propios()})
		if err != nil {
			t.Fatal(err)
		}
		p.Soy(b.urls[i])
		d.Config = puerta.Servidor(p.Rutas(), nil)
		d.Start()
		go p.Correr(ctx)
	}
	m, err := motor.NuevoFalso(0)
	if err != nil {
		t.Fatal(err)
	}
	kx, _ := cifrado.NuevaClave()
	suya := b.red
	suya.Puertas = b.urls[:1]
	n, err := nodo.Nuevo(nodo.Config{Red: suya, Datos: t.TempDir(), Clave: falsos.Clave(), ClaveX: kx, SoloContesta: true, Motor: lento{m, time.Millisecond}, Azar: x.Azar,
		Responde: nodo.Responde{Responsable: "Ana", Contacto: "ana@example.org", Pais: "ES"}, Suyas: b.urls[:1]})
	if err != nil {
		t.Fatal(err)
	}
	hecho := make(chan struct{})
	go func() { n.Correr(ctx); close(hecho) }()
	t.Cleanup(func() { fin(); <-hecho })
	return b
}

// quien prepara a alguien que pregunta por primera vez y elige a Ana.
func (b *barrio) quien(t *testing.T) *Cliente {
	t.Helper()
	g := contestadores.NuevaGuia(contestadores.ConfigGuia{Red: b.red})
	c, err := Con(b.red, g)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		g.Mirar(context.Background())
		l := g.Responsables()
		if len(l) == 1 && l[0].EnLinea {
			if _, err := g.Elegir(l[0].ID); err != nil {
				t.Fatal(err)
			}
			return c
		}
		if i > 60 {
			t.Fatalf("no aparece quien contesta: %+v", l)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// A quien pregunta le toca siempre una puerta que no es de quien contesta, espere él en ella o no: la suya no ve nunca de dónde viene una pregunta.
func TestSeEntraPorUnaPuertaAjena(t *testing.T) {
	b := nuevoBarrio(t, 10)
	usadas := map[int]bool{}
	for range 5 { // cinco personas distintas
		c := b.quien(t)
		for range 2 {
			var antes [10]int64
			for i := range antes {
				antes[i] = b.directas[i].Load()
			}
			avisos := 0
			r, err := c.Preguntar(context.Background(), hola, Opciones{MaxFichas: 20, Avisar: func(e Estado) {
				if e.Paso == "puerta_suya" {
					avisos++
				}
			}}, nil)
			if err != nil || r.Responsable != "Ana" || r.Fin == "" || avisos != 0 {
				t.Fatalf("%+v %v, avisos %d", r, err, avisos)
			}
			for i := range antes {
				if b.directas[i].Load() > antes[i] {
					usadas[i] = true
				}
			}
		}
	}
	if n := b.directas[0].Load(); n != 0 {
		t.Fatalf("%d preguntas han entrado por la puerta de quien contesta", n)
	}
	if len(usadas) < 2 {
		t.Errorf("cinco personas entran todas por la misma: %v", usadas)
	}
}

// La primera vez sale al azar; después se sigue por la misma mientras conteste.
func TestSeSigueEntrandoPorLaMisma(t *testing.T) {
	b := nuevoBarrio(t, 5)
	c := b.quien(t)
	for range 6 {
		if _, err := c.Preguntar(context.Background(), hola, Opciones{MaxFichas: 20}, nil); err != nil {
			t.Fatal(err)
		}
	}
	con := 0
	for i := range b.directas {
		if b.directas[i].Load() > 0 {
			con++
		}
	}
	if con != 1 {
		t.Fatalf("una persona ha entrado por %d puertas distintas en seis preguntas", con)
	}
}

// Si solo queda la de quien contesta, se avisa antes de mandarla. Y quien no quiere entrar nunca por ella se queda sin respuesta, no sin saberlo.
func TestSeAvisaAntesDeEntrarPorLaSuya(t *testing.T) {
	b := nuevoBarrio(t, 3)
	c := b.quien(t)
	for _, s := range b.servir[1:] { // desaparecen las de otra gente
		s.CloseClientConnections()
		s.Close()
	}
	c.Tiempos.SinAvance, c.Tiempos.Entregar = 3*time.Second, 2*time.Second
	_, err := c.Preguntar(context.Background(), hola, Opciones{MaxFichas: 20, SoloAjenas: true}, nil)
	var f *Fallo
	if !errors.As(err, &f) || b.directas[0].Load() != 0 {
		t.Fatalf("%v; han entrado por la suya %d", err, b.directas[0].Load())
	}
	aviso, entonces := "", int64(-1)
	r, err := c.Preguntar(context.Background(), hola, Opciones{MaxFichas: 20, Avisar: func(e Estado) {
		if e.Paso == "puerta_suya" {
			aviso, entonces = e.Detalle, b.directas[0].Load()
		}
	}}, nil)
	if err != nil || r.Fin == "" || !strings.Contains(aviso, "Ana") || entonces != 0 || b.directas[0].Load() != 1 {
		t.Fatalf("%+v %v; aviso «%s» cuando habían entrado %d", r, err, aviso, entonces)
	}
	// Y si desde el principio no hay más puerta que la suya, quien ha pedido no entrar por ella no entra.
	b = nuevoBarrio(t, 1)
	if _, err := b.quien(t).Preguntar(context.Background(), hola, Opciones{MaxFichas: 20, SoloAjenas: true}, nil); !errors.Is(err, ErrSinConexion) || b.directas[0].Load() != 0 {
		t.Fatalf("%v; han entrado por la suya %d", err, b.directas[0].Load())
	}
}

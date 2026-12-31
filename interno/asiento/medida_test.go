package asiento

import (
	"context"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
)

// Cuánto disco y cuánta memoria pide un servidor con el reloj de verdad. No se ejecuta sola:
//
//	MEDIR="ordenadores puestos fichas repasos" GOMEMLIMIT=600MiB go test ./interno/asiento -run TestMedida -v -timeout 60m
//
// Llena esos puestos con una semana entera (1.008 turnos) de recibos firmados por ordenadores inventados, cada uno con esas
// fichas y esos repasos, y hace en todos a la vez lo que más memoria pide: las cuentas provisionales y firmar una propuesta.
func TestMedida(t *testing.T) {
	var nodos, puestos, fichas, repasos int
	if n, _ := fmt.Sscan(os.Getenv("MEDIR"), &nodos, &puestos, &fichas, &repasos); n < 4 {
		t.Skip("solo se mide a mano: MEDIR=\"ordenadores puestos fichas repasos\"")
	}
	const intentos = 2
	largo := min(270, fichas/intentos) // la media de las respuestas medidas del banco
	huecos := max(1, fichas/intentos/largo)
	b := nuevoBanco(t, func(o *redfalsa.Opciones, _ *banco) {
		p := perfil.Perfiles["definitivo"]
		p.MinNodosPago, p.Ensenar = 3, perfil.Ensenar{} // aquí no hay carreras
		o.Perfil, o.Fin, o.Intentos, o.MaxFichas = &p, 0, intentos, 400
	})
	g := b.r.Reglas
	desde, hasta := g.Turnos(0)
	todosNodos := b.nodos(nodos)
	// Con esta forma, los números de ficha se comprimen como los de las respuestas de verdad: 1,6 bytes cada una.
	inventar := func(z *rand.Zipf) []int32 {
		f := make([]int32, largo)
		for i := range f {
			f[i] = int32(z.Uint64()*7919%248000) + 2
		}
		return f
	}
	acuses := func(z *rand.Rand, ms int64) (l []acuseG) {
		for p := range tipos.NumPuestos {
			f := make([]byte, 65)
			for i := range f {
				f[i] = byte(z.Uint32())
			}
			l = append(l, acuseG{P: p, Ms: ms, F: f})
		}
		return l
	}
	var bytesRecibos, objetos atomic.Int64
	guardar := func(s tipos.Sobre, z *rand.Rand, ms int64) *libro.Objeto {
		o := b.r.Leer(s)
		l := acuses(z, ms)
		var w sync.WaitGroup
		for _, a := range b.as[:puestos] {
			w.Go(func() {
				if _, _, err := a.alm.juntar(o.ID, o, s, l, ms); err != nil {
					t.Error(err)
				}
			})
		}
		w.Wait()
		objetos.Add(1)
		return o
	}
	ini := time.Now()
	if err := enParalelo(context.Background(), 64, int(hasta-desde), func(i int) error {
		x, z := desde+uint64(i), rand.New(rand.NewPCG(1, uint64(i)))
		zipf := rand.NewZipf(z, 2, 9, 20000)
		ms := g.InicioTurno(x+1)*1000 - 500
		for k, n := range todosNodos {
			s := redfalsa.Cerrar(n.K, tipos.TRecibo, n.Trabajo(x, huecos, func(tipos.Ejercicio, int, int) tipos.Intento {
				return tipos.Intento{F: inventar(zipf), X: "eog", W: 125 * int64(largo+1) * 6 / 10}
			}))
			o := guardar(s, z, ms)
			if p, err := empaquetar(s); err == nil {
				bytesRecibos.Add(int64(len(p)))
			}
			for q := range repasos {
				lp := make([]byte, largo)
				for i := range lp {
					lp[i] = byte(z.Uint32())
				}
				v := tipos.Revision{N: largo, SumaM: 100, SumaW: 20000, SumaE: 20000, MaxD: 50, Lp: base64.RawURLEncoding.EncodeToString(lp)}
				guardar(b.r.Repasar(todosNodos[(k+q+1)%nodos].K, tipos.TDictamen, o, 0, 0, libro.Bien, v), z, ms+400_000)
			}
			if (i+k)%10 == 0 { // el árbitro mira uno de cada diez: sin eso no cobraría nadie
				guardar(b.r.Arbitrar(o, libro.Bien), z, ms+400_000)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	recibos := int64(nodos) * int64(hasta-desde)
	a := b.as[0]
	cajones := func(desde int) {
		a.alm.db.View(func(tx *bolt.Tx) error {
			return tx.ForEach(func(n []byte, c *bolt.Bucket) error {
				if s := c.Stats(); s.LeafAlloc+s.BranchAlloc > desde {
					t.Logf("  cajón %-10s %8d claves, %8.3f MB", n, s.KeyN, float64(s.LeafAlloc+s.BranchAlloc)/1e6)
				}
				return nil
			})
		})
	}
	cajones(1e6)
	i, _ := os.Stat(a.alm.ruta)
	t.Logf("%d recibos de %d fichas y %d repasos de cada uno, en %s. Recibo comprimido: %d bytes (%.2f por ficha)", recibos, huecos*intentos*largo, repasos,
		time.Since(ini).Round(time.Second), bytesRecibos.Load()/recibos, float64(bytesRecibos.Load())/float64(recibos)/float64(huecos*intentos*largo))
	t.Logf("DISCO de un puesto: %.0f MB en una semana; %.1f KB por recibo con sus repasos; por ordenador, %.1f MB a la semana", float64(i.Size())/1e6,
		float64(i.Size())/float64(recibos)/1e3, float64(i.Size())/float64(nodos)/1e6)

	pico := vigilarMemoria()
	b.reloj.en(g.InicioTurno(hasta+2), 0)
	ini = time.Now()
	for _, a := range b.as[:puestos] {
		if err := a.rehacerVivas(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("cuentas provisionales de %d puestos: %s; %s", puestos, time.Since(ini).Round(time.Millisecond), pico())
	b.madurar(0)
	ctx := context.Background()
	quien := proponente(0, 0) // el puesto 1, que está lleno
	k, err := b.as[quien].calcularMias(ctx, 0)
	if err != nil {
		t.Fatal(err)
	} else if !k.HayInforme() {
		t.Fatal(k.Motivo)
	}
	s := redfalsa.Cerrar(b.r.Puestos[quien], tipos.TPropuesta, tipos.Propuesta{V: 1, Red: g.TextoRed(), Finales: k.ids, Cargados: k.cargados,
		U: k.Unidades.String(), Uso: k.Uso.String(), Raiz: fmt.Sprintf("%x", k.Raiz), Datos: fmt.Sprintf("%x", k.Datos)})
	k = mias{}
	pico = vigilarMemoria()
	ini = time.Now()
	if err := enParalelo(ctx, puestos, puestos, func(i int) error { _, err := b.as[i].FirmarPropuesta(ctx, s, false); return err }); err != nil {
		t.Fatal(err)
	}
	t.Logf("revisar y firmar una propuesta en %d puestos a la vez: %s; %s", puestos, time.Since(ini).Round(time.Millisecond), pico())
	if _, err := a.alm.podarParte(0, 1<<30); err != nil {
		t.Fatal(err)
	}
	t.Log("LO QUE QUEDA de esa semana para siempre, borrados los trabajos:")
	cajones(5000)
}

// vigilarMemoria mira la memoria de verdad de este proceso cada poco. Lo que devuelve dice lo más que ha llegado a ocupar.
func vigilarMemoria() func() string {
	para, hecho := make(chan struct{}), make(chan struct{})
	var anon, total int64
	go func() {
		defer close(hecho)
		for {
			b, _ := os.ReadFile("/proc/self/status")
			for _, l := range strings.Split(string(b), "\n") {
				if c := strings.Fields(l); len(c) == 3 {
					n, _ := strconv.ParseInt(c[1], 10, 64)
					switch c[0] {
					case "RssAnon:":
						anon = max(anon, n)
					case "VmRSS:":
						total = max(total, n)
					}
				}
			}
			select {
			case <-para:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	return func() string {
		close(para)
		<-hecho
		return fmt.Sprintf("MEMORIA propia, %d MB como mucho (%d MB contando el fichero del disco)", anon>>10, total>>10)
	}
}

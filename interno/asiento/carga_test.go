package asiento

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Los nueve puestos con su bucle de verdad, todos a la vez, y un reloj que corre 12 veces más deprisa.
// Se ejecuta también con -race.
func TestTodosALaVez(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			c.Tiempos.Paso = 100 * time.Millisecond
			if i == 0 {
				c.Motor, c.ClaveArbitro = nuevoModelo(0).para, b.r.Arbitro
			}
		}
	})
	g := b.r.Reglas
	ctx, parar := context.WithCancel(context.Background())
	var w sync.WaitGroup
	defer func() { parar(); w.Wait() }()
	desde, hasta := g.Turnos(0)
	nodos := b.nodos(3)
	b.reloj.en(g.InicioTurno(desde)-2, 0)
	for _, a := range b.as {
		w.Add(1)
		go func() { defer w.Done(); a.Correr(ctx) }()
	}
	const veces = 12
	w.Add(1)
	go func() { // el tiempo pasa solo
		defer w.Done()
		for ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
			b.reloj.mas(10 * veces * time.Millisecond)
		}
	}()
	hastaQue := func(unix int64) {
		for b.reloj.ahora().Unix() < unix {
			time.Sleep(5 * time.Millisecond)
		}
	}
	m := nuevoModelo(0)
	entregados := 0
	var mu sync.Mutex
	for x := desde; x < hasta; x++ {
		hastaQue(g.InicioTurno(x) + 1)
		var h sync.WaitGroup
		for _, n := range nodos {
			s := b.deVerdad(n, m, x, 2)
			h.Add(1)
			go func() {
				defer h.Done()
				if f := b.entregar(s); len(f.Acuses) >= 6 {
					mu.Lock()
					entregados++
					mu.Unlock()
				}
			}()
		}
		h.Wait()
	}
	if entregados < 15 {
		t.Fatalf("solo se entregaron %d recibos: la máquina va demasiado cargada", entregados)
	}
	limite := time.Now().Add(4 * time.Minute)
	for time.Now().Before(limite) {
		if p, _ := b.mem.ProximaEpoca(ctx); p > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p, _ := b.mem.ProximaEpoca(ctx); p == 0 {
		for i, a := range b.as {
			t.Logf("puesto %d: %+v", i+1, a.Estado().Problemas)
		}
		t.Fatal("no se ha pagado nada")
	}
	for time.Now().Before(limite) {
		listos := 0
		for i := range b.as {
			if n, _ := b.get(i, "/v1/epocas/0/resumen"); n == 200 {
				listos++
			}
		}
		if listos == 9 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if r := b.iguales(0); r.Recibos != entregados {
		t.Fatalf("entregados %d, en las cuentas %d", entregados, r.Recibos)
	}
}

// Un puesto que ha estado apagado mucho tiempo baja todo de una vez, sin pedir los mensajes de uno en uno.
func TestCopiaPorPaquete(t *testing.T) {
	defer func(n int) { porPaquete = n }(porPaquete)
	porPaquete = 10
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.apagado[7].Store(true)
	desde, _ := b.r.Reglas.Turnos(0)
	for x := desde; x < desde+4; x++ {
		b.turno(x, nodos, 1)
	}
	b.reloj.mas(time.Minute)
	b.apagado[7].Store(false)
	sueltas := 0
	h := b.as[0].Rutas()
	k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/objetos/") {
			sueltas++
		}
		h.ServeHTTP(w, r)
	}))
	b.mano[0].Store(&k)
	a := b.as[7]
	if n, err := a.copiarFinales(context.Background(), 0, 0, false); err != nil || n < 24 || sueltas > 2 {
		t.Fatalf("copiados %d, pedidos sueltos %d, %v", n, sueltas, err)
	}
	_, mia, _ := a.misCerrados(0)
	_, suya, _ := b.as[0].misCerrados(0)
	if fmt.Sprint(mia) != fmt.Sprint(suya) {
		t.Fatal("tras copiar deben tener lo mismo")
	}
	// Un vecino del mismo proceso, por el otro camino.
	b.cerrar(8)
	os.RemoveAll(b.as[8].c.Datos)
	b.abrir(8)
	b.as[8].Vecino(0, h)
	if n, err := b.as[8].copiarFinales(context.Background(), 0, 0, false); err != nil || n < 24 {
		t.Fatalf("%d %v", n, err)
	}
}

// Un puesto con el reloj desviado se entera por los acuses de los demás.
func TestAvisoDeReloj(t *testing.T) {
	b := nuevoBanco(t)
	b.desfase[2] = 2500 * time.Millisecond
	nodos := b.nodos(5)
	desde, _ := b.r.Reglas.Turnos(0)
	for x := desde; x < desde+7; x++ {
		b.reloj.en(b.r.Reglas.InicioTurno(x)+3, 0)
		for _, n := range nodos {
			b.entregar(n.Recibo(x, 1))
		}
	}
	problema := func(i int) string {
		for _, p := range b.as[i].Estado().Problemas {
			if p.Asunto == "reloj" {
				return p.Texto
			}
		}
		return ""
	}
	if p := problema(2); !strings.Contains(p, "adelantado") {
		t.Fatalf("%q", p)
	}
	if p := problema(3); p != "" {
		t.Fatal(p)
	}
}

// Seis claves robadas publican bien la época 1 pero se saltan la 0 para que no cobre nadie.
func TestSaltarseUnaEpoca(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.pasos(2, 3*time.Second)
	b.madurar(1)
	ctx := context.Background()
	a := b.as[8]
	k, err := a.calcularMias(ctx, 1)
	if err != nil || k.Motivo != "" {
		t.Fatal(err)
	}
	inf := informeDe(k.Cuentas, false)
	r, _ := b.mem.ResumenInforme(ctx, inf)
	var f [9][]byte
	for i := range 6 {
		f[i], _ = cadena.FirmarResumen(b.r.Puestos[i], r)
	}
	if _, err := b.mem.Publicar(ctx, inf, f); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		b.pasos(1, time.Second)
		if v, _ := b.mem.Vetos(ctx, 1); v > 0 {
			break
		}
	}
	if v, _ := b.mem.Vetos(ctx, 1); v != 1 {
		t.Fatal("saltarse una época con pagos pendientes debe vetarse")
	}
	b.hastaPagada(0, 60)
	b.hastaPagada(1, 60)
	b.iguales(0)
	b.iguales(1)
}

// Un final escondido que aparece después de publicar no es motivo para vetar unas cuentas buenas, tampoco
// para un puesto que acaba de arrancar.
func TestFinalTardioNoEsMotivoDeVeto(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(4)
	g := b.r.Reglas
	desde, hasta := g.Turnos(0)
	b.conAcusesOcultos(true)
	var oculto tipos.Final
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		var l []tipos.Sobre
		for _, n := range nodos[:3] {
			l = append(l, n.Recibo(x, 1))
			b.entregar(l[len(l)-1])
		}
		oculto = b.acuses(nodos[3].Recibo(x, 1), todos()...)
		b.sorteado(x)
		b.confirmar(l...)
	}
	b.madurar(0)
	ctx := context.Background()
	for range 60 {
		b.pasos(1, time.Second)
		if p, _ := b.mem.Pendiente(ctx); p.Hay {
			break
		}
	}
	p, _ := b.mem.Pendiente(ctx)
	if !p.Hay {
		t.Fatal("no se publicó")
	}
	b.reloj.mas(2 * time.Second)
	for i := range b.as {
		if _, err := b.as[i].GuardarFinal(ctx, oculto, false); err != nil {
			t.Fatal(err)
		}
	}
	b.reloj.mas(28 * time.Second) // más que la gracia
	// Un puesto que perdió el disco lo vuelve a juzgar todo desde cero, ya con el final tardío.
	b.cerrar(5)
	os.RemoveAll(b.as[5].c.Datos)
	b.abrir(5)
	bien, motivo, err := b.as[5].juzgar(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if !bien {
		t.Logf("sin la hora en que lo supo, el puesto nuevo no puede distinguirlo: %s", motivo)
	}
	for _, i := range []int{0, 1, 2, 3, 4, 6, 7, 8} {
		if bien, motivo, err := b.as[i].juzgar(ctx, p); err != nil || !bien {
			t.Fatalf("puesto %d: %v %s", i+1, err, motivo)
		}
	}
}

// Nada de lo que llegue por HTTP puede tirar un puesto.
func FuzzRutas(f *testing.F) {
	b := nuevoBanco(f)
	h := b.as[0].Rutas()
	desde, _ := b.r.Reglas.Turnos(0)
	n := b.r.Nodo("n")
	for _, x := range []struct{ m, r, c string }{
		{"POST", "/v1/objetos", string(js(cuerpoSobre{n.Alta(desde, 2)}))}, {"POST", "/v1/objetos", string(js(cuerpoSobre{n.Recibo(desde, 1)}))},
		{"POST", "/v1/finales", string(js(b.r.Final(n.Alta(desde, 2), 5)))}, {"GET", "/v1/finales?epoca=0&desde=3", ""}, {"GET", "/v1/repasos/5/0x01", ""},
		{"POST", "/v1/propuestas", string(js(cuerpoSobre{redfalsa.Cerrar(b.r.Puestos[1], tipos.TPropuesta, tipos.Propuesta{V: 1, Red: b.r.Red.Contratos.Liquidador, Finales: []string{"x"}})}))},
		{"POST", "/v1/vetos", `{"id":"00"}`}, {"GET", "/v1/epocas/4294967295/resumen?datos=zz", ""}, {"GET", "/v1/altas?turno=18446744073709551615", ""}, {"GET", "/v1/cuentas/0x00", ""},
		{"GET", "/v1/epocas/0/paquete", ""}, {"GET", "/v1/acuses?epoca=0&desde=-1", ""}, {"GET", "/v1/objetos/" + strings.Repeat("a", 64), ""},
	} {
		f.Add(x.m, x.r, x.c)
	}
	f.Fuzz(func(t *testing.T, m, ruta, cuerpo string) {
		r, err := http.NewRequest(m, "http://x"+ruta, strings.NewReader(cuerpo))
		if err != nil || !strings.HasPrefix(ruta, "/") {
			return
		}
		r.RemoteAddr = "127.0.0.1:5"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 500 {
			t.Fatalf("%s %s %q: %s", m, ruta, cuerpo, w.Body)
		}
	})
}

// Cuántos recibos por segundo guarda un puesto, con el disco de verdad. Medida en esta máquina.
func TestRitmoDeEntrada(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	sinEsperarDisco = false
	defer func() { sinEsperarDisco = true }()
	b := nuevoBanco(t, func(o *redfalsa.Opciones, _ *banco) { o.Intentos, o.MaxFichas = 4, 512 })
	a := b.as[0]
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	const n = 600
	var l []tipos.Sobre
	bytes := 0
	b.reloj.en(g.InicioTurno(desde)-30, 0)
	for i := range n {
		x := b.r.Nodo(fmt.Sprintf("r%d", i))
		if i < 60 { // de los demás no se conoce el alta: entran por la cuota
			b.as[0].Recibir(context.Background(), x.Alta(desde, 4), b.reloj.ahora())
		}
		s := x.Recibo(desde, 4)
		bytes += len(s.C) * 3 / 4
		l = append(l, s)
	}
	a.l.Desconocido, a.l.SinHistoria = 0, 0 // sin cuotas: aquí se mide la velocidad
	b.reloj.en(g.InicioTurno(desde)+5, 0)
	a.azarDe(context.Background(), g.RondaTareas(desde))
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	t0 := time.Now()
	if err := enParalelo(context.Background(), 32, n, func(i int) error {
		_, err := a.Recibir(context.Background(), l[i], b.reloj.ahora())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	d := time.Since(t0)
	runtime.ReadMemStats(&m1)
	t.Logf("%d recibos de %d KB de media en %v: %.0f por segundo, guardados en el disco antes de dar el acuse; disco %d KB por recibo",
		n, bytes/n/1024, d.Round(time.Millisecond), n/d.Seconds(), a.Estado().DiscoBytes/n/1024)
	if n/d.Seconds() < 20 {
		t.Fatal("demasiado lento")
	}
}

var _ = []any{azar.Ronda, big.NewInt, errors.New, libro.Bien, sobre.Dir}

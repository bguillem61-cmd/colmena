//go:build pruebas

package nodo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// --- Un turno entero de diez minutos en un instante ---

// aMano es un reloj que solo avanza cuando el motor de la prueba trabaja.
type aMano struct {
	mu   sync.Mutex
	t    time.Time
	pend map[chan time.Time]time.Time
}

func (r *aMano) Ahora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }

func (r *aMano) Espera(d time.Duration) <-chan time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := make(chan time.Time, 1)
	if d <= 0 {
		c <- r.t
	} else {
		r.pend[c] = r.t.Add(d)
	}
	return c
}

func (r *aMano) cuantos() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.pend) }

func (r *aMano) pasa(d time.Duration) {
	time.Sleep(300 * time.Microsecond) // que empiece a esperar quien iba a hacerlo
	r.mu.Lock()
	r.t = r.t.Add(d)
	antes := len(r.pend)
	for c, t := range r.pend {
		if !t.After(r.t) {
			c <- r.t
			delete(r.pend, c)
		}
	}
	r.mu.Unlock()
	// Quien esperaba tiene que enterarse antes de que pase más tiempo: vuelve a esperar o hace lo suyo.
	for i := 0; i < 200 && r.cuantos() < antes; i++ {
		time.Sleep(100 * time.Microsecond)
	}
}

// contador es el modelo de mentira con una velocidad fija al escribir y otra al repasar.
type contador struct {
	motor.Motor
	reloj              *aMano
	escribe, repasa    time.Duration
	escrito, repasando time.Duration
	repasos            int
}

func (m *contador) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	return m.Motor.Generar(ctx, p, func(f int32, s string) {
		m.reloj.pasa(m.escribe)
		m.escrito += m.escribe
		cada(f, s)
	})
}

func (m *contador) Revisar(ctx context.Context, p motor.Peticion, r motor.Respuesta) (tipos.Revision, error) {
	for range len(r.Fichas) + 1 {
		m.reloj.pasa(m.repasa)
		m.repasando += m.repasa
		if ctx.Err() != nil {
			return tipos.Revision{}, ctx.Err()
		}
	}
	m.repasos++
	return m.Motor.Revisar(ctx, p, r)
}

type ensayo struct {
	*campo
	n     *Nodo
	m     *contador
	reloj *aMano
	turno uint64
	azar  [32]byte
}

// nuevoEnsayo prepara un nodo sin ponerlo en marcha, al empezar un turno de 600 s con tareas de dos intentos de
// 40 fichas. Lo que entregue no sale a la red.
func nuevoEnsayo(t *testing.T, huecos int, escribe, repasa time.Duration) *ensayo {
	return ensayoDe(t, 40, huecos, escribe, repasa)
}

func ensayoDe(t *testing.T, fichas, huecos int, escribe, repasa time.Duration) *ensayo {
	c := nuevoCampo(t, 1, 200, 2, fichas, 1)
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), huecos, 0)
	e := &ensayo{campo: c, turno: c.turnoReal() + 1} // el anterior es el de los puestos de la prueba
	e.reloj = &aMano{t: time.Unix(c.red.Reglas.InicioTurno(e.turno), 0), pend: map[chan time.Time]time.Time{}}
	e.m = &contador{Motor: cf.Motor, reloj: e.reloj, escribe: escribe, repasa: repasa}
	cf.Motor, cf.Reloj = e.m, e.reloj
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	n.reglas, n.man, n.ctxEnvios = c.red.Reglas, c.red.Manifiesto, cancelado()
	n.medida = medida{Modelo: "x", Entrada: escribe, Ficha: escribe, Largo: 40}
	for _, turno := range []uint64{e.turno - 1, e.turno} {
		n.azares[n.reglas.RondaTareas(turno)] = [32]byte{byte(turno), 1}
		n.azares[n.reglas.RondaRepaso(turno)] = [32]byte{byte(turno), 2}
	}
	e.n, e.azar = n, n.azares[n.reglas.RondaTareas(e.turno)]
	return e
}

// mandan pone en la cola repasos del turno anterior.
func (e *ensayo) mandan(cuantos, fichas int) {
	for i := range cuantos {
		r := &repaso{turno: e.turno - 1, id: fmt.Sprintf("%064x", i), autor: common.Address{byte(i)}, w: e.n.trabajoDe(e.turno), ej: e.red.Ejercicios[0], probado: true,
			intento: tipos.Intento{F: make([]int32, fichas), X: "largo"}, entrega: e.n.inicioTurno(e.turno + 1), limite: e.n.inicioTurno(e.turno + 1).Add(-15 * time.Second)}
		e.n.repasos = append(e.n.repasos, r)
	}
}

// siguiente pasa al turno que viene.
func (e *ensayo) siguiente() {
	e.turno++
	e.n.azares[e.n.reglas.RondaTareas(e.turno)] = [32]byte{byte(e.turno), 1}
	if d := e.n.inicioTurno(e.turno).Sub(e.reloj.Ahora()); d > 0 {
		e.reloj.pasa(d)
	}
}

// corre hace el turno y dice cuántas tareas propias han salido enteras.
func (e *ensayo) corre(t *testing.T, huecos int) int {
	ctx := context.Background()
	e.n.empezarTurno(ctx, e.turno, huecos)
	x := e.n.tanda
	for fin := e.n.inicioTurno(e.turno + 1); e.reloj.Ahora().Before(fin); {
		switch err := e.n.unTrabajo(ctx); err {
		case nil, context.DeadlineExceeded:
		case errNada:
			e.reloj.pasa(time.Second)
		default:
			t.Fatal(err)
		}
	}
	for i, h := range x.hechas {
		if h.J != i {
			t.Fatalf("la tarea %d va en el sitio %d", h.J, i)
		}
	}
	return len(x.hechas)
}

// Por muchos repasos que manden, no pasan de la cuarta parte del turno y lo propio sigue adelante.
func TestLosRepasosTienenSuParte(t *testing.T) {
	e := nuevoEnsayo(t, 10, time.Second, time.Second) // cada tarea, unos 80 s; cada repaso, 41 s
	e.mandan(60, 40)
	hechas := e.corre(t, 10)
	t.Logf("%d tareas propias, %d repasos en %v", hechas, e.m.repasos, e.m.repasando)
	if e.m.repasando > 150*time.Second || e.m.repasos < 2 || hechas < 5 {
		t.Fatalf("%d tareas propias y %v repasando", hechas, e.m.repasando)
	}
	// Uno que tarda mucho más de lo previsto se corta al gastar su parte, y no se repite el error.
	e = nuevoEnsayo(t, 10, time.Second, 12*time.Second)
	e.mandan(60, 40)
	hechas = e.corre(t, 10)
	t.Logf("repasos muy lentos: %d tareas propias, %v repasando", hechas, e.m.repasando)
	if e.m.repasando > 170*time.Second || hechas < 4 {
		t.Fatalf("%d tareas propias y %v repasando", hechas, e.m.repasando)
	}
	if p := e.n.medida.Repaso; p < 3*time.Second {
		t.Fatal("no ha aprendido que repasar le cuesta más:", p)
	}
}

// Un ordenador lento, al que un repaso no le cabe en la cuarta parte del turno, hace uno cuando ya ha entregado lo suyo. Solo uno, y también en el turno siguiente.
func TestUnOrdenadorLentoTambienRepasa(t *testing.T) {
	e := nuevoEnsayo(t, 1, 4*time.Second, 4*time.Second) // la tarea, 328 s de los 585; cada repaso, 164, y la cuarta parte son 150
	for vez := 1; vez <= 2; vez++ {
		e.mandan(5, 40)
		if hechas := e.corre(t, 1); hechas != 1 || e.m.repasos != vez {
			t.Fatalf("en el turno %d lleva %d tareas propias y %d repasos en %v", vez, hechas, e.m.repasos, e.m.repasando)
		}
		e.siguiente()
	}
	// Si ni así cabe, no se empieza.
	e = nuevoEnsayo(t, 1, 5500*time.Millisecond, 5500*time.Millisecond)
	e.mandan(5, 40)
	if hechas := e.corre(t, 1); hechas != 1 || e.m.repasando > 0 {
		t.Fatalf("%d tareas propias, y ha gastado %v en uno que no cabía", hechas, e.m.repasando)
	}
}

// En un ordenador que va justo, la primera tarea propia no espera a los repasos.
func TestLaPrimeraTareaNoEspera(t *testing.T) {
	e := nuevoEnsayo(t, 2, 6500*time.Millisecond, 6500*time.Millisecond) // la tarea necesita 520 s de los 585, y cada repaso, 72
	e.n.medida.Repaso = 6500 * time.Millisecond
	e.mandan(60, 10)
	if hechas := e.corre(t, 2); hechas != 1 {
		t.Fatalf("%d tareas propias: los repasos (%v) la han dejado sin tiempo", hechas, e.m.repasando)
	}
}

// Una primera medida mala (otro programa ocupaba el ordenador) no lo deja sin trabajo: se intenta siempre la
// primera tarea y la medida se corrige sola.
func TestUnaMedidaLentaNoPara(t *testing.T) {
	e := nuevoEnsayo(t, 6, time.Second, time.Second)
	e.n.medida.Ficha, e.n.medida.Entrada = 300*time.Second, 300*time.Second
	hechas := e.corre(t, 6)
	if hechas < 1 {
		t.Fatal("no ha hecho ninguna tarea por fiarse de la medida")
	}
	if f := e.n.medida.Ficha; f > 150*time.Second {
		t.Fatal("la medida no se corrige:", f)
	}
	// Con uno que de verdad no llega, se corta a la hora, no se entrega nada a medias y se le dice.
	e = nuevoEnsayo(t, 1, 20*time.Second, time.Second)
	for i := range 3 {
		if s := e.n.Estado().Aviso; s != "" {
			t.Fatal("avisa demasiado pronto:", s)
		}
		if hechas := e.corre(t, 1); hechas != 0 || e.m.escrito > time.Duration(i+1)*620*time.Second {
			t.Fatal(hechas, e.m.escrito)
		}
		e.siguiente()
	}
	if s := e.n.Estado().Aviso; !strings.Contains(s, "demasiado justo") {
		t.Fatal("trabaja para nada y no lo dice:", s)
	}
	e.m.escribe = time.Second // la persona ha cerrado lo que lo frenaba
	if hechas := e.corre(t, 1); hechas != 1 || e.n.Estado().Aviso != "" {
		t.Fatal(hechas, e.n.Estado().Aviso)
	}
	// Y una medida lenta de repasar se va olvidando.
	e = nuevoEnsayo(t, 1, time.Second, time.Second)
	e.n.medida.Repaso = time.Minute
	c, fin := context.WithCancel(context.Background())
	fin()
	for range 60 {
		e.n.repasosDe(c, e.turno-1)
	}
	if p := e.n.medida.Repaso; p > 4*time.Second {
		t.Fatal("una mala medida deja sin repasos para siempre:", p)
	}
	e.n.medida.Repaso = 1 // ni se queda en un imposible
	if d := e.n.medida.repaso(40); d < 40*time.Second {
		t.Fatal("espera repasar 40 fichas en", d)
	}
}

// Tras un reinicio solo sirve lo que va seguido y completo desde la primera tarea, con su evidencia.
func TestReinicioSinSaltos(t *testing.T) {
	e := nuevoEnsayo(t, 5, time.Second, time.Second)
	id := func(j int) string { _, x := e.red.Ejercicio(e.turno, e.azar, e.n.dir, j); return x }
	dos := func(w int64) []tipos.Intento {
		return []tipos.Intento{{F: []int32{7, 8}, X: "eog", W: w}, {F: []int32{}, X: "eog", W: w + 1}}
	}
	for _, c := range []struct {
		que    string
		hechas []tipos.Tarea
		quedan int
	}{
		{"todo bien", []tipos.Tarea{{J: 0, E: id(0), R: dos(100)}, {J: 1, E: id(1), R: dos(200)}}, 2},
		{"falta la segunda", []tipos.Tarea{{J: 0, E: id(0), R: dos(100)}, {J: 2, E: id(2), R: dos(200)}}, 1},
		{"falta la primera", []tipos.Tarea{{J: 1, E: id(1), R: dos(100)}}, 0},
		{"sin todos sus intentos", []tipos.Tarea{{J: 0, E: id(0), R: dos(100)}, {J: 1, E: id(1), R: dos(200)[:1]}}, 1},
		{"de otro ejercicio", []tipos.Tarea{{J: 0, E: "otro", R: dos(100)}}, 0},
	} {
		e.n.tanda = nil
		if err := e.n.disco.escribirJSON(e.n.disco.ruta("turno.json"), guardadoTurno{Turno: e.turno, Campana: e.red.Red.Campana, Hechas: c.hechas}); err != nil {
			t.Fatal(err)
		}
		e.n.empezarTurno(context.Background(), e.turno, 5)
		x := e.n.tanda
		if len(x.hechas) != c.quedan || len(x.hechas)+len(x.huecos) != 5 || x.huecos[0].j != c.quedan {
			t.Errorf("%s: aprovecha %d tareas y sigue por la %d", c.que, len(x.hechas), x.huecos[0].j)
		}
		if a, b := js(t, x.hechas), js(t, c.hechas[:c.quedan]); c.quedan > 0 && a != b {
			t.Errorf("%s: cambia lo que estaba hecho\n%s\n%s", c.que, a, b)
		}
		// Si corrigen la hora, el mismo turno no empieza dos veces: serían dos recibos distintos.
		if e.n.empezarTurno(context.Background(), e.turno, 5); e.n.tanda != x {
			t.Errorf("%s: el mismo turno ha empezado dos veces", c.que)
		}
	}
}

func js(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// --- Qué repasos se aceptan ---

// recibo firmado del turno anterior con dos tareas; toca deja cambiarlo antes de firmar.
func (e *ensayo) recibo(t *testing.T, toca func(*tipos.Recibo)) (tipos.Sobre, string, tipos.Recibo) {
	t.Helper()
	k := falsos.Clave()
	yo, turno := crypto.PubkeyToAddress(k.PublicKey), e.turno-1
	r := tipos.Recibo{V: 1, Red: e.n.red, Nodo: sobre.Dir(yo), Turno: turno, Manifiesto: e.red.Red.Manifiesto, Campana: e.red.Red.Campana, Motor: "falso", Clase: "falso"}
	for j := range 2 {
		_, id := e.red.Ejercicio(turno, e.n.azares[e.n.reglas.RondaTareas(turno)], yo, j)
		r.Tareas = append(r.Tareas, tipos.Tarea{J: j, E: id, R: []tipos.Intento{{F: make([]int32, 80), X: "largo", W: 10000}, {F: []int32{}, X: "eog", W: 100}}})
	}
	if toca != nil {
		toca(&r)
	}
	s, err := sobre.Cerrar(k, tipos.TRecibo, r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := sobre.B64.DecodeString(s.C)
	return s, sobre.ID(b), r
}

// acuses de algunos puestos para un recibo.
func (e *ensayo) acuses(t *testing.T, s tipos.Sobre, puestos ...int) []tipos.Sobre {
	t.Helper()
	var l []tipos.Sobre
	for _, i := range puestos {
		w := httptest.NewRecorder()
		e.red.Puestos[i].Rutas().ServeHTTP(w, httptest.NewRequest("POST", "/v1/objetos", strings.NewReader(js(t, enlace.ConSobre{Sobre: s}))))
		var r struct {
			Acuse tipos.Sobre `json:"acuse"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.Acuse.C == "" {
			t.Fatal(err, w.Body)
		}
		l = append(l, r.Acuse)
	}
	return l
}

func TestQueRepasosSeAceptan(t *testing.T) {
	e := ensayoDe(t, 80, 1, time.Second, time.Second) // con 40 fichas no hay puntos ni nada que repasar
	turno := e.turno - 1
	azT, azR := e.n.azares[e.n.reglas.RondaTareas(turno)], e.n.azares[e.n.reglas.RondaRepaso(turno)]
	nada := func(*tipos.Recibo) {}
	for _, c := range []struct {
		que     string
		cambia  func(*tipos.Recibo)
		acuses  func(s tipos.Sobre) []tipos.Sobre // nil = la puerta no los manda
		otro    bool                              // la puerta pide otro intento
		motivo  string                            // vacío = se acepta
		probado bool
	}{
		{que: "con acuses de tres puestos", acuses: func(s tipos.Sobre) []tipos.Sobre { return e.acuses(t, s, 0, 4, 8) }, probado: true},
		{que: "puerta que aún no manda acuses"},
		{que: "acuses de dos puestos", acuses: func(s tipos.Sobre) []tipos.Sobre { return e.acuses(t, s, 0, 4) }, motivo: "acuses"},
		{que: "el mismo puesto tres veces", acuses: func(s tipos.Sobre) []tipos.Sobre { return e.acuses(t, s, 2, 2, 2) }, motivo: "acuses"},
		{que: "acuses de otro recibo", acuses: func(tipos.Sobre) []tipos.Sobre { o, _, _ := e.recibo(t, nil); return e.acuses(t, o, 0, 4, 8) }, motivo: "acuses"},
		{que: "lista vacía", acuses: func(tipos.Sobre) []tipos.Sobre { return []tipos.Sobre{} }, motivo: "acuses"},
		{que: "otro intento", otro: true, motivo: "sorteo no ha elegido"},
		{que: "se salta la primera", cambia: func(r *tipos.Recibo) { r.Tareas = r.Tareas[1:] }, motivo: "en orden y sin saltos"},
		{que: "cambia el orden", cambia: func(r *tipos.Recibo) { r.Tareas[0], r.Tareas[1] = r.Tareas[1], r.Tareas[0] }, motivo: "en orden y sin saltos"},
		{que: "falta un intento", cambia: func(r *tipos.Recibo) { r.Tareas[1].R = r.Tareas[1].R[:1] }, motivo: "faltan intentos"},
		{que: "la mayor evidencia posible", cambia: func(r *tipos.Recibo) { r.Tareas[0].R[0].W, r.Tareas[1].R[1].W = 125*81, 125 }},
		{que: "evidencia imposible", cambia: func(r *tipos.Recibo) { r.Tareas[0].R[0].W = 125*81 + 1 }, motivo: "imposible"},
		{que: "evidencia imposible en una vacía", cambia: func(r *tipos.Recibo) { r.Tareas[1].R[1].W = 126 }, motivo: "imposible"},
		{que: "evidencia negativa", cambia: func(r *tipos.Recibo) { r.Tareas[1].R[1].W = -1 }, motivo: "imposible"},
		{que: "vacía que no termina", cambia: func(r *tipos.Recibo) { r.Tareas[1].R[1].X = "bucle" }, motivo: "imposible"},
		{que: "largo que no llega", cambia: func(r *tipos.Recibo) { r.Tareas[0].R[0].F = make([]int32, 79) }, motivo: "imposible"},
		{que: "sin puntos", cambia: func(r *tipos.Recibo) { r.Tareas[0].R[0].W, r.Tareas[1].R[0].W = 6000, 0 }, motivo: "sin puntos"},
		{que: "campaña en mayúsculas", cambia: func(r *tipos.Recibo) { r.Campana = strings.ToUpper(r.Campana) }, motivo: "otro modelo"},
	} {
		if c.cambia == nil {
			c.cambia = nada
		}
		s, id, r := e.recibo(t, c.cambia)
		q, k := max(queToca(azR, id, r), 0), e.red.Campana.Intentos
		if c.otro {
			q = (q + 1) % 4
		}
		x := ofrecido{Repaso: enlace.Repaso{Recibo: s, J: q / k, A: q % k, Puestos: 9}}
		if c.acuses != nil {
			x.Acuses = c.acuses(s)
		}
		p, err := e.n.prepararRepaso(turno, azT, azR, x)
		switch {
		case c.motivo == "" && (err != nil || p == nil || p.probado != c.probado || p.id != id || js(t, p.intento) != js(t, r.Tareas[p.j].R[p.a])):
			t.Errorf("%s: debía aceptarse: %+v %v", c.que, p, err)
		case c.motivo != "" && (p != nil || err == nil || !strings.Contains(err.Error(), c.motivo)):
			t.Errorf("%s: %+v %v", c.que, p, err)
		}
	}
}

// Si una puerta no manda los acuses y otra sí, el repaso pasa delante de los que nadie demuestra.
func TestPrimeroLosQueExisten(t *testing.T) {
	e := ensayoDe(t, 80, 1, time.Second, time.Second)
	turno := e.turno - 1
	azT, azR := e.n.azares[e.n.reglas.RondaTareas(turno)], e.n.azares[e.n.reglas.RondaRepaso(turno)]
	var ofertas []ofrecido
	var ids []string
	for range 3 {
		s, id, r := e.recibo(t, nil)
		q := queToca(azR, id, r)
		x := ofrecido{Repaso: enlace.Repaso{Recibo: s, J: q / 2, A: q % 2, Puestos: 9}}
		p, err := e.n.prepararRepaso(turno, azT, azR, x)
		if err != nil {
			t.Fatal(err)
		}
		p.limite = e.n.inicioTurno(e.turno + 1)
		e.n.repasos = append(e.n.repasos, p)
		ofertas, ids = append(ofertas, x), append(ids, id)
	}
	ofertas[2].Acuses, ofertas[2].Puestos = e.acuses(t, ofertas[2].Recibo, 1, 2, 3), 1
	if p, err := e.n.prepararRepaso(turno, azT, azR, ofertas[2]); p != nil || err != nil {
		t.Fatal("el mismo recibo dos veces", p, err)
	}
	if r := e.n.siguienteRepaso(); r == nil || r.id != ids[2] || !r.probado {
		t.Fatalf("%+v", r)
	}
}

// Una respuesta vacía también se repasa, y si era lo que tocaba está bien.
func TestRepasarUnaVacia(t *testing.T) {
	e := nuevoEnsayo(t, 1, time.Second, time.Second)
	p := nuevoParco(t)
	e.m.Motor = p
	azT := e.n.azares[e.n.reglas.RondaTareas(e.turno-1)]
	vacias := 0
	for j := range 12 {
		autor := common.Address{byte(j)}
		k, ej := e.red.Ejercicio(e.turno-1, azT, autor, 0)
		en, err := motor.Entrada(context.Background(), p, e.n.man, MensajesDe(e.red.Ejercicios[k]))
		if err != nil {
			t.Fatal(err)
		}
		q, _ := PeticionDe(en, e.n.man, e.red.Campana, ej, e.red.Red.Manifiesto, e.turno-1, azT, autor, 0, 1)
		r, err := p.Generar(context.Background(), q, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Fichas) > 0 {
			continue
		}
		vacias++
		id := fmt.Sprintf("%064x", j)
		if err := e.n.hacerRepaso(context.Background(), &repaso{turno: e.turno - 1, id: id, autor: autor, a: 1, w: e.n.trabajoDe(e.turno), ej: e.red.Ejercicios[k],
			intento: tipos.Intento{F: r.Fichas, X: r.Fin, W: r.W}, limite: e.n.inicioTurno(e.turno + 1), entrega: e.n.inicioTurno(e.turno + 1)}); err != nil {
			t.Fatal(err)
		}
		e.n.envios.Wait()
		for _, x := range e.n.disco.leerPendientes() {
			var d tipos.Dictamen
			if e.leerCuerpo(x.Sobre, &d); d.Recibo == id && (d.Veredicto != "bien" || d.Revision.N != 0 || d.Revision.Lp != "" || d.Revision.SumaE != r.W) {
				t.Errorf("%+v", d)
			}
		}
	}
	if vacias == 0 {
		t.Fatal("el modelo de la prueba no contesta nunca vacío")
	}
}

// parco es el modelo de mentira, pero a algunas preguntas contesta vacío: termina en la primera ficha.
type parco struct {
	*motor.Falso
	base motor.Base
}

func nuevoParco(t *testing.T) *parco {
	f, err := motor.NuevoFalso(0)
	if err != nil {
		t.Fatal(err)
	}
	p := &parco{Falso: f}
	p.base = motor.NuevaBase(opcionesParco{f}, []int32{1}, []int32{0})
	return p
}

type opcionesParco struct{ f *motor.Falso }

func (o opcionesParco) Siguientes(ctx context.Context, x []int32) ([]motor.Paso, error) {
	l, err := o.f.Siguientes(ctx, x)
	if n := len(x); err == nil && n > 2 && x[n-2] == 105 { // abre su turno: es la primera ficha de la respuesta
		s := 0
		for _, f := range x {
			s += int(f)
		}
		if s%2 == 0 {
			l = append(l, motor.Paso{ID: 1, L: 6})
		}
	}
	return l, err
}

func (p *parco) Generar(ctx context.Context, q motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	return p.base.Generar(ctx, q, func(f int32) {
		if cada != nil {
			cada(f, "x ")
		}
	})
}

func (p *parco) Revisar(ctx context.Context, q motor.Peticion, r motor.Respuesta) (tipos.Revision, error) {
	return p.base.Revisar(ctx, q, r)
}

// El modelo a veces no contesta nada. Esa tarea se entrega como las demás: ni se descarta ni deja un salto.
func TestRespuestasVacias(t *testing.T) {
	c := nuevoCampo(t, 3, 2, 2, 20, 2)
	var vs []*voluntario
	for range 3 {
		cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 3, 0)
		cf.Motor = nuevoParco(t)
		vs = append(vs, c.poner(cf))
	}
	hastaQue(t, "doce recibos", 60*time.Second, func() bool { return len(c.red.Finales(tipos.TRecibo)) >= 12 })
	for _, v := range vs {
		if err := v.parar(); err != nil {
			t.Fatal(err)
		}
	}
	vacias, enteros, total := 0, 0, 0
	for _, m := range c.recibos() { // comprueba el orden, que no haya saltos y cada intento
		for _, r := range m {
			if total++; len(r.Tareas) == 3 {
				enteros++
			}
			for _, x := range r.Tareas {
				for _, y := range x.R {
					if len(y.F) == 0 {
						vacias++
					}
				}
			}
		}
	}
	t.Logf("%d recibos, %d con las tres tareas, %d intentos vacíos", total, enteros, vacias)
	if vacias < 5 || enteros < total*3/4 {
		t.Error("las respuestas vacías estropean los recibos")
	}
	for _, d := range c.dictamenes() {
		if d.Veredicto != "bien" {
			t.Errorf("un trabajo honrado marcado «%s»: %+v", d.Veredicto, d.Revision)
		}
	}
}

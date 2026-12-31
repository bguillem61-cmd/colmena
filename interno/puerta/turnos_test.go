//go:build pruebas

package puerta

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
)

// Una persona manda 10 preguntas por minuto y el equipo tarda 60 s en cada una. Antes: de 81 preguntas de los
// demás entraban 26 y se contestaban 5; al que insistía se le contestaban 25.
func TestUnoSoloNoLlenaLaCola(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	var mu sync.Mutex
	reloj := time.Now()
	ahora := func() time.Time { mu.Lock(); defer mu.Unlock(); return reloj }
	x := montar(t, red, publico(func(c *Config) { c.Limites.Arranque, c.Ahora = time.Millisecond, ahora }))
	c := x.p.correo
	c.mu.Lock()
	b := c.buzon(falsos.Dir(red.Contestador))
	c.mu.Unlock()
	vecinas, entran, insiste, contestadas := 0, 0, 0, map[bool]int{}
	insistente := netip.MustParsePrefix("203.0.113.0/24")
	var enCurso *pregunta
	acaba := time.Time{}
	for s := range 30 * 60 {
		mu.Lock()
		reloj = reloj.Add(time.Second)
		mu.Unlock()
		c.mu.Lock()
		b.visto = ahora()
		if enCurso != nil && ahora().After(acaba) {
			enCurso.situacion, enCurso.borrar = terminada, ahora().Add(enlace.GuardaTrozos)
			enCurso = nil
		}
		if enCurso != nil {
			enCurso.ultima = ahora()
		} else if len(b.cola) > 0 {
			enCurso = b.sacarSiguiente()
			enCurso.situacion, enCurso.recogida, enCurso.ultima = contestando, ahora(), ahora()
			acaba = ahora().Add(60 * time.Second)
			contestadas[enCurso.origen != insistente]++
		}
		if n := b.suyas(insistente, false); n > 2 {
			t.Fatal("tiene esperando", n)
		}
		c.mu.Unlock()
		c.limpiar()
		pon := func(dir string) bool {
			q, _ := x.pregunta("hola")
			j, _ := json.Marshal(q)
			n, _ := x.desde(dir, "/v1/preguntas", j, false)
			return n == 202
		}
		if s%6 == 0 && pon("203.0.113.7:4000") {
			insiste++
		}
		if s > 180 && s%20 == 10 { // tres personas por minuto, cada una desde otra red
			vecinas++
			if pon(fmt.Sprintf("81.44.%d.9:4000", vecinas%200)) {
				entran++
			}
		}
	}
	t.Logf("quien insiste: 300 enviadas, %d admitidas, %d contestadas; los demás: %d enviadas, %d admitidas, %d contestadas", insiste, contestadas[false], vecinas, entran, contestadas[true])
	if entran < vecinas*9/10 || contestadas[true] < 20 || contestadas[false] > 8 {
		t.Error("una sola red se queda con el chat")
	}
}

// La red de verdad: tres puertas y un solo equipo, que pide a las tres a la vez y contesta de una en una. Una
// persona insiste en las tres y pide respuestas largas. Antes, aunque cada puerta repartía sus turnos, le tocaban
// tres seguidas: de 60 preguntas de los demás, cada una desde otra red, caducaban 30.
func TestUnoSoloEnTresPuertas(t *testing.T) {
	const dura = 100 * time.Second // cada respuesta
	red := falsos.NuevaRed(1, 200, 2, 20)
	var mu sync.Mutex
	reloj := time.Now()
	ahora := func() time.Time { mu.Lock(); defer mu.Unlock(); return reloj }
	var xs []*prueba
	for range 3 {
		xs = append(xs, montar(t, red, publico(func(c *Config) { c.Limites.Arranque, c.Ahora = time.Millisecond, ahora })))
	}
	con := func(x *prueba, f func(*correo, *buzon)) {
		c := x.p.correo
		c.mu.Lock()
		defer c.mu.Unlock()
		f(c, c.buzon(falsos.Dir(red.Contestador)))
	}
	insistente := netip.MustParsePrefix("203.0.113.0/24")
	var tiene []*pregunta // lo que le han dado al equipo, por orden
	var acaba time.Time
	var espera, peor time.Duration
	pedir := func(libres int) {
		for _, x := range xs {
			con(x, func(c *correo, b *buzon) {
				b.en, b.visto = x.p.nuevaEspera(libres, 0, ahora()), ahora()
				c.reparte(b, ahora())
			})
		}
	}
	recoger := func() { // con la primera que le llega, avisa a todas de que ya no está libre
		libre := len(tiene) == 0
		for _, x := range xs {
			con(x, func(c *correo, _ *buzon) {
				for _, q := range c.preguntas {
					if q.situacion == entregada {
						q.situacion, tiene = contestando, append(tiene, q)
						if d := ahora().Sub(q.creada); q.origen != insistente {
							espera, peor = espera+d, max(peor, d)
						}
					}
				}
			})
		}
		if libre && len(tiene) > 0 {
			acaba = ahora().Add(dura)
			pedir(0)
		}
	}
	poner := func(x *prueba, dir string) bool {
		q, _ := x.pregunta("hola")
		j, _ := json.Marshal(q)
		n, _ := x.desde(dir, "/v1/preguntas", j, false)
		recoger()
		return n == 202
	}
	pedir(1)
	vecinas, contestadas := 0, map[bool]int{}
	for s := range 2 * 60 * 60 {
		mu.Lock()
		reloj = reloj.Add(time.Second)
		mu.Unlock()
		if len(tiene) > 0 && !ahora().Before(acaba) {
			contestadas[tiene[0].origen != insistente]++
			for _, x := range xs {
				con(x, func(c *correo, _ *buzon) {
					if q := tiene[0]; c.preguntas[q.cual()] == q {
						q.situacion, q.borrar = terminada, ahora().Add(enlace.GuardaTrozos)
					}
				})
			}
			tiene, acaba = tiene[1:], ahora().Add(dura)
			if len(tiene) == 0 {
				pedir(1)
				recoger()
			}
		}
		for _, x := range xs {
			con(x, func(_ *correo, b *buzon) {
				b.visto = ahora()
				for _, q := range tiene {
					q.ultima = ahora()
				}
			})
			x.p.correo.limpiar()
			recoger()
			if s%6 == 0 {
				poner(x, "203.0.113.7:4000")
			}
		}
		if s > 300 && s%170 == 10 && s < 2*60*60-300 { // los demás, por la puerta que sea
			vecinas++
			if !poner(xs[vecinas%3], fmt.Sprintf("81.44.%d.9:4000", vecinas)) {
				t.Error("no se admite a quien pregunta por primera vez")
			}
		}
	}
	t.Logf("los demás: %d preguntas, %d contestadas, espera media %s y la peor %s; a quien insiste se le contestan %d", vecinas, contestadas[true], espera/time.Duration(vecinas), peor, contestadas[false])
	if contestadas[true] != vecinas || peor > dura+10*time.Second {
		t.Error("una sola red se queda con el equipo a través de varias puertas")
	}
	if contestadas[false] < 10 {
		t.Error("cuando no espera nadie más, quien insiste también tiene respuesta")
	}
}

func TestTurnosEntreRedes(t *testing.T) {
	b, salio := &buzon{}, map[netip.Prefix]bool{}
	pon := func(nombre, red, paga string) {
		q := &pregunta{id: nombre, paga: paga, origen: netip.MustParsePrefix(red + "/24")}
		b.apuntar(q, paga == "" && salio[q.origen])
	}
	orden := func(n int) (s string) {
		for range n {
			quiero := (*pregunta)(nil)
			for _, q := range b.cola {
				if b.turnoDe(q) == 1 {
					quiero = q
				}
			}
			q := b.sacarSiguiente()
			if q != quiero {
				t.Fatalf("sale %s y se había anunciado %v", q.id, quiero)
			}
			s += q.id + " "
			salio[q.origen] = salio[q.origen] || q.paga == ""
		}
		return s
	}
	pon("a1", "9.9.9.0", "")
	pon("a2", "9.9.9.0", "")
	pon("b1", "8.8.8.0", "")
	pon("b2", "8.8.8.0", "")
	pon("c1", "7.7.7.0", "")
	if s := orden(3); s != "a1 b1 c1 " {
		t.Fatal(s)
	}
	pon("a3", "9.9.9.0", "") // vuelve a preguntar: detrás de quien ya esperaba, y de quien llega ahora
	pon("d1", "6.6.6.0", "") // y a quien aún no le ha tocado, delante de los que repiten en esa vuelta
	if s := orden(1); s != "d1 " {
		t.Fatal(s)
	}
	pon("e1", "5.5.5.0", "") // pero solo en esa: por muchos que lleguen, los que esperaban salen
	if s := orden(4); s != "a2 b2 e1 a3 " {
		t.Fatal(s)
	}
	pon("p1", "9.9.9.0", "0x1")
	pon("p2", "9.9.9.0", "0x1")
	pon("g1", "9.9.9.0", "")
	pon("p3", "8.8.8.0", "0x2")
	if s := orden(4); s != "p1 p3 p2 g1 " {
		t.Fatal(s)
	}
	if b.suyas(netip.MustParsePrefix("9.9.9.0/24"), false) != 0 {
		t.Fatal("la cola está vacía")
	}
}

// En los móviles, miles de personas comparten dirección: quien vuelve a probar mientras esperan las preguntas de
// otros no gasta las que se admiten por minuto.
func TestEsperarNoGastaElLimite(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, publico(func(c *Config) { c.Limites.Arranque = time.Millisecond }))
	c := x.p.correo
	c.mu.Lock()
	b := c.buzon(falsos.Dir(red.Contestador))
	b.visto = x.p.ahora()
	c.mu.Unlock()
	pon := func() (int, string) {
		q, _ := x.pregunta("hola")
		j, _ := json.Marshal(q)
		return x.desde("203.0.113.7:4000", "/v1/preguntas", j, false)
	}
	for i := range 30 {
		n, s := pon()
		if i < 2 && n != 202 || i >= 2 && (n != 429 || !strings.Contains(s, "ya hay preguntas esperando")) {
			t.Fatal(i, n, s)
		}
	}
	for i := range 3 { // se admiten cinco seguidas y solo se han gastado dos
		c.mu.Lock()
		b.sacarSiguiente()
		c.mu.Unlock()
		if n, s := pon(); n != 202 {
			t.Fatal(i, n, s)
		}
	}
}

// Dos preguntas llegan a la vez por dos puertas y el equipo corta una de las esperas justo cuando le estaban
// entregando la suya. Antes, esa persona pasaba diez segundos sin saber nada.
func TestEntregaPerdida(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 200, 2, 20), cortos)
	e := x.conEquipo()
	q, _ := x.pregunta("hola")
	if c := x.enviar(q); c != "" {
		t.Fatal(c)
	}
	if id := e.recoge(); id != q.ID { // esta respuesta es la que se pierde
		t.Fatalf("%q", id)
	}
	ini, id := time.Now(), ""
	for id == "" && time.Since(ini) < 8*time.Second {
		id = e.recoge()
	}
	if d := time.Since(ini); id != q.ID || d > 6*time.Second {
		t.Fatalf("%q a los %s", id, d)
	}
}

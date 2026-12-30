package asiento

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// modelo de mentira, instantáneo y determinista. variante distinta de 0 imita a quien usa otro modelo.
type modelo struct {
	motor.Base
	variante int
	usos     atomic.Int64
	fallo    func(n int64) error // simula averías del motor
	cambia   func(n int64) int   // simula un cálculo que un día sale mal
}

func nuevoModelo(v int) *modelo {
	m := &modelo{variante: v}
	m.Base = motor.NuevaBase(m, []int32{1}, []int32{0})
	return m
}

func (m *modelo) opciones(x []int32, v int) []motor.Paso {
	u := int(x[len(x)-1]) + v*31
	o := make([]motor.Paso, 0, 64)
	for i := range 64 {
		id := (i*17 + u*7) % 900
		o = append(o, motor.Paso{ID: int32(id + 2), L: float64((id*7919+u*104729)%10007) / 2500})
	}
	return o
}

func (m *modelo) Siguientes(_ context.Context, x []int32) ([]motor.Paso, error) {
	return m.opciones(x, m.variante), nil
}
func (m *modelo) Info() motor.Info {
	return motor.Info{Motor: "falso", Clase: "falso", Falso: true, MaxCtx: 4096}
}
func (m *modelo) Fichas(_ context.Context, s string) ([]int32, error) {
	r := []int32{2}
	for _, p := range strings.Fields(s) {
		h := 0
		for _, c := range p {
			h = (h*31 + int(c)) % 900
		}
		r = append(r, int32(h+2))
	}
	return r, nil
}
func (m *modelo) Texto(context.Context, []int32) (string, error) { return "", nil }
func (m *modelo) Generar(ctx context.Context, p motor.Peticion, _ func(int32, string)) (motor.Respuesta, error) {
	return m.Base.Generar(ctx, p, nil)
}
func (m *modelo) Revisar(ctx context.Context, p motor.Peticion, r motor.Respuesta) (tipos.Revision, error) {
	n := m.usos.Add(1)
	if m.fallo != nil {
		if err := m.fallo(n); err != nil {
			return tipos.Revision{}, err
		}
	}
	if m.cambia != nil {
		return nuevoModelo(m.cambia(n)).Base.Revisar(ctx, p, r)
	}
	return m.Base.Revisar(ctx, p, r)
}
func (m *modelo) Cerrar() error { return nil }

func (m *modelo) para(*libro.Trabajo) motor.Motor { return m }

// deVerdad hace un recibo con respuestas calculadas por un modelo, como un ordenador real.
func (b *banco) deVerdad(n *redfalsa.Nodo, m *modelo, t uint64, huecos int) tipos.Sobre {
	b.t.Helper()
	ctx := context.Background()
	az, _ := b.r.Azar(b.r.Reglas.RondaTareas(t))
	w := n.Hace(t)
	c := n.Trabajo(t, huecos, func(ej tipos.Ejercicio, j, a int) tipos.Intento {
		e, err := motor.Entrada(ctx, m, w.Manifiesto, nodo.MensajesDe(ej))
		if err != nil {
			b.t.Fatal(err)
		}
		p, err := nodo.PeticionDe(e, w.Manifiesto, w.Campana, ej.ID, w.SHAManifiesto, t, az, n.Dir(), j, a)
		if err != nil {
			b.t.Fatal(err)
		}
		r, err := m.Generar(ctx, p, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		return tipos.Intento{F: r.Fichas, X: r.Fin, W: r.W}
	})
	return redfalsa.Cerrar(n.K, tipos.TRecibo, c)
}

// repasoDeVerdad repite la cuenta con un modelo, como hace el programa de un voluntario.
func (b *banco) repasoDeVerdad(m *modelo, o *libro.Objeto, tarea, a int) (string, tipos.Revision) {
	b.t.Helper()
	ctx := context.Background()
	s, err := b.as[0].alm.sobre(o.ID)
	if err != nil {
		b.t.Fatal(err)
	}
	var r tipos.Recibo
	if _, err := sobre.AbrirEn(s, tipos.TRecibo, &r); err != nil {
		b.t.Fatal(err)
	}
	az, _ := b.r.Azar(b.r.Reglas.RondaTareas(o.Turno))
	ta := r.Tareas[tarea]
	i, _ := b.r.Ejercicio(o.Turno, az, o.Quien, tarea)
	ej := b.r.Ejercicios[i]
	e, err := motor.Entrada(ctx, m, b.r.Manifiesto, nodo.MensajesDe(ej))
	if err != nil {
		b.t.Fatal(err)
	}
	p, err := nodo.PeticionDe(e, b.r.Manifiesto, b.r.Campana, ej.ID, b.r.Red.Manifiesto, o.Turno, az, o.Quien, tarea, a)
	if err != nil {
		b.t.Fatal(err)
	}
	v, err := m.Revisar(ctx, p, motor.Respuesta{Fichas: ta.R[a].F, Fin: ta.R[a].X})
	if err != nil {
		b.t.Fatal(err)
	}
	v.Dicha = ta.R[a].W
	return motor.Veredicto(v, b.r.Reglas.Vigencias()[0].Trabajos[0].TMil(), b.r.Manifiesto.Umbrales), v
}

func (b *banco) arbitrar() (n int) {
	b.t.Helper()
	for _, a := range b.as {
		for a.arb != nil {
			hubo, err := a.arb.uno(context.Background())
			if err != nil {
				b.t.Log("árbitro:", err)
			}
			if !hubo {
				break
			}
			n++
		}
	}
	return n
}

func conArbitro(m *modelo) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i == 0 {
				c.Motor, c.ClaveArbitro = m.para, b.r.Arbitro
			}
		}
	}
}

// conHistoria deja pagada la época 0 y el reloj justo antes de la primera en la que esos ordenadores ya repasan.
func (b *banco) conHistoria(n int) ([]*redfalsa.Nodo, uint32) {
	b.t.Helper()
	nodos := b.conMonedas(n)
	e := max(b.proxima(), libro.EpocasHistoria)
	b.reloj.en(b.r.Reglas.InicioEpoca(e)-30, 0)
	b.pasos(2, 2*time.Second)
	return nodos, e
}

// Voluntarios que acusan a todo el mundo no quitan nada a los honrados ni cobran por ello. Quien usa otro
// modelo se queda sin puntos, y quien lo descubre cobra.
func TestAcusanATodos(t *testing.T) {
	bueno, otro := nuevoModelo(0), nuevoModelo(1)
	b := nuevoBanco(t, conArbitro(nuevoModelo(0)))
	nodos, e := b.conHistoria(6) // 0-2 honrados, 3 tramposo, 4-5 acusan a todos
	g := b.r.Reglas
	desde, hasta := g.Turnos(e)
	recibos := map[string]string{}
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		for i, n := range nodos {
			m := bueno
			if i == 3 {
				m = otro
			}
			recibos[b.entregar(b.deVerdad(n, m, x, 1)).ID] = n.Nombre
		}
		b.sorteado(x)
		for i, n := range nodos {
			b.repasar(x, []*redfalsa.Nodo{n}, func(o *libro.Objeto, j, a int) (string, tipos.Revision) {
				if i >= 4 { // sin mirar nada: números inventados
					return libro.Mal, redfalsa.Medida(int(o.Recibo.Tareas[j].N[a]), o.Recibo.Tareas[j].W[a], libro.Mal)
				}
				return b.repasoDeVerdad(bueno, o, j, a)
			})
		}
		b.reloj.en(g.LimiteDictamen(x)+15, 0)
		b.pasos(1, 0)
		b.arbitrar()
	}
	b.pasos(3, 3*time.Second)
	b.arbitrar()
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if c := b.as[0].arb.estado(); c.Mal != 7 || c.Bien != 35 || c.Cola != 0 || r.Ref != 0 {
		t.Fatalf("%+v, historia de la época %d", c, r.Ref)
	}
	pagados, descubren := 0, 0
	for k, l := range b.filas(e) {
		c := strings.Split(l, " ")
		if k[0] == 'r' {
			if cero := c[5] == "0"; cero != (recibos[c[1]] == "n3") {
				t.Fatalf("recibo de %s: %s", recibos[c[1]], l)
			}
		}
		if k[0] == 'd' {
			pagados++
			g, err := b.as[0].alm.registro(c[1])
			if err != nil {
				t.Fatal(err)
			}
			if c[2] == sobre.Dir(nodos[4].Dir()) || c[2] == sobre.Dir(nodos[5].Dir()) {
				t.Fatalf("ha cobrado quien acusa sin mirar: %s", l)
			}
			if recibos[g.O.Dictamen.Recibo] == "n3" {
				descubren++
				if g.O.Dictamen.Veredicto != libro.Mal {
					t.Fatalf("%+v", g.O.Dictamen)
				}
			}
		}
	}
	if descubren == 0 || pagados < 40 {
		t.Fatalf("quien descubre al tramposo debe cobrar su repaso: %d de %d", descubren, pagados)
	}
}

// Un motor averiado no puede acusar a nadie: ni si falla, ni si una vez calcula mal. Un «mal» se repite antes de firmarlo.
func TestArbitroAveriado(t *testing.T) {
	for _, c := range []struct {
		nombre    string
		fallo     func(n int64) error
		cambia    func(n int64) int
		bien, mal int
		usos      int64
	}{
		{"no arranca", func(int64) error { return errors.New("el motor se ha caído (simulado)") }, nil, 0, 0, 9},
		{"un cálculo sale mal", nil, func(n int64) int { return int(n % 2) }, 3, 0, 6},
		{"todo está mal", nil, func(int64) int { return 1 }, 0, 3, 6},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			m, bueno := nuevoModelo(0), nuevoModelo(0)
			m.fallo, m.cambia = c.fallo, c.cambia
			b := nuevoBanco(t, conArbitro(m))
			nodos := b.nodos(3)
			g := b.r.Reglas
			desde, _ := g.Turnos(0)
			b.reloj.en(g.InicioTurno(desde+1)-1, 0)
			for _, n := range nodos {
				b.entregar(b.deVerdad(n, bueno, desde, 1))
			}
			b.reloj.en(g.LimiteDictamen(desde)+15, 0)
			b.pasos(1, 0)
			for range 12 {
				b.arbitrar()
			}
			if e := b.as[0].arb.estado(); e.Bien != c.bien || e.Mal != c.mal || e.Duda != 0 || e.Cola != 0 || m.usos.Load() != c.usos {
				t.Fatalf("%+v tras %d cálculos", e, m.usos.Load())
			}
			b.madurar(0)
			b.pasos(3, time.Second)
			k, _, _, err := b.as[3].calcularMias(context.Background(), 0)
			if err != nil || (k.Motivo == "") != (c.bien > 0) {
				t.Fatalf("%v %s", err, k.Motivo)
			}
			for _, f := range k.Filas {
				if anulado := strings.Contains(f.PorQueCero, "el árbitro repitió"); anulado != (c.mal > 0) {
					t.Fatalf("%+v", f)
				}
			}
		})
	}
}

// El árbitro alterna lo que alguien pone en duda con todo lo demás, cada lista por el orden público. No adelanta a
// nadie, tampoco a quien todavía no tiene nada comprobado.
func TestOrdenDelArbitro(t *testing.T) {
	b := nuevoBanco(t, conArbitro(nuevoModelo(0)))
	nodos, e := b.conHistoria(5)
	g := b.r.Reglas
	desde, _ := g.Turnos(e)
	gratis := b.r.Nodo("de la empresa")
	gratis.Cuenta = b.r.Empresa
	b.entregar(gratis.Alta(desde, 4))
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	puntos := map[string]int64{}
	for i, n := range nodos {
		s := n.Recibo(desde, 1+i%3)
		b.entregar(s)
		puntos[b.r.Leer(s).ID] = b.posibles(b.r.Leer(s))
	}
	b.entregar(gratis.Recibo(desde, 4)) // no cobra nada: no se comprueba
	b.sorteado(desde)
	b.confirmar(nodos[4].Recibo(desde, 1+4%3)) // este ya lo ha mirado un árbitro
	delete(puntos, b.r.Leer(nodos[4].Recibo(desde, 1+4%3)).ID)
	duda := map[string]bool{}
	b.repasar(desde, nodos, func(o *libro.Objeto, j, a int) (string, tipos.Revision) {
		if puntos[o.ID] > 0 && (len(duda) < 2 || duda[o.ID]) {
			duda[o.ID] = true
			return libro.Duda, redfalsa.Medida(int(o.Recibo.Tareas[j].N[a]), o.Recibo.Tareas[j].W[a], libro.Duda)
		}
		return deAcuerdo(o, j, a)
	})
	if len(duda) != 2 {
		t.Fatalf("hay %d en duda", len(duda))
	}
	b.reloj.en(g.LimiteDictamen(desde)+15, 0)
	b.pasos(1, 0)
	x := b.as[0].arb
	x.hasta = desde
	if err := x.mirar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := x.estado(); n.Cola != 4 || n.Marcados != 2 {
		t.Fatalf("%+v", n)
	}
	az, _ := b.r.Azar(g.RondaRepaso(desde))
	var ultimo [2]float64
	for i := range 4 {
		w := x.sacar()
		o := sorteo.OrdenArbitro(az, w.id, puntos[w.id])
		if duda[w.id] != (i%2 == 0) || o < ultimo[i%2] {
			t.Fatalf("en el lugar %d sale %s: en duda %v, orden %g después de %g", i, w.id, duda[w.id], o, ultimo[i%2])
		}
		ultimo[i%2] = o
	}
	if x.sacar() != nil {
		t.Fatal("sobra trabajo")
	}
}

// Quien ya está pillado en la época espera al final: con un trabajo anulado, o por mentir al repasar. Lo que ese haya
// puesto en duda deja de ir por delante. En otra época empieza de cero, y al reiniciar se sabe lo mismo.
func TestLosPilladosAlFinal(t *testing.T) {
	b := nuevoBanco(t, conArbitro(nuevoModelo(0)))
	nodos, e := b.conHistoria(6)
	g := b.r.Reglas
	desde, hasta := g.Turnos(e)
	const mentiroso, tramposo = 1, 2
	arbitraje := func(o *libro.Objeto, v string) {
		if f := b.entregar(b.r.Arbitrar(o, v)); len(f.Acuses) != 9 {
			t.Fatalf("%d acuses", len(f.Acuses))
		}
	}
	// El mentiroso dice «mal» de todo lo que le toca; los demás, nada.
	acusados := map[uint64]map[string]*libro.Objeto{}
	turno := func(x uint64) (l []*libro.Objeto) {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		for _, n := range nodos {
			s := n.Recibo(x, 2)
			b.entregar(s)
			l = append(l, b.r.Leer(s))
		}
		b.sorteado(x)
		acusados[x] = map[string]*libro.Objeto{}
		b.repasar(x, nodos[mentiroso:mentiroso+1], func(o *libro.Objeto, j, a int) (string, tipos.Revision) {
			acusados[x][o.ID] = o
			return libro.Mal, redfalsa.Medida(int(o.Recibo.Tareas[j].N[a]), o.Recibo.Tareas[j].W[a], libro.Mal)
		})
		b.reloj.en(g.LimiteDictamen(x)+15, 0)
		b.pasos(1, 0)
		return l
	}
	primero, otros := turno(desde), turno(desde+1)
	x := b.as[0].arb
	x.hasta = desde
	mira := func(x *arbitro) (e EstadoArbitro, alFinal map[common.Address]bool) {
		t.Helper()
		if err := x.mirar(context.Background()); err != nil {
			t.Fatal(err)
		}
		alFinal = map[common.Address]bool{}
		for _, w := range x.colas[2] {
			alFinal[w.nodo] = true
		}
		return x.estado(), alFinal
	}
	enDuda := len(acusados[desde]) + len(acusados[desde+1])
	if n, l := mira(x); n.Cola != 12 || n.Marcados != enDuda || enDuda < 4 || len(l) != 0 {
		t.Fatalf("%+v con %d acusaciones; al final %v", n, enDuda, l)
	}
	// Otro árbitro mira dos trabajos del primer turno: uno está mal, y otro que el mentiroso acusaba está bien.
	arbitraje(primero[tramposo], libro.Mal)
	for _, o := range acusados[desde] {
		if o.Quien != nodos[tramposo].Dir() {
			arbitraje(o, libro.Bien)
			break
		}
	}
	comprueba := func(x *arbitro) {
		t.Helper()
		n, l := mira(x)
		if len(l) != 2 || !l[nodos[mentiroso].Dir()] || !l[nodos[tramposo].Dir()] || n.Marcados != 0 {
			t.Fatalf("%+v; al final %v", n, l)
		}
	}
	comprueba(x)
	nuevo, err := nuevoArbitro(b.as[0]) // como al volver a arrancar
	if err != nil {
		t.Fatal(err)
	}
	comprueba(nuevo)
	// Salen los últimos, aunque haya de los demás en el mismo turno.
	visto := false
	for w := x.sacar(); w != nil; w = x.sacar() {
		if p := w.nodo == nodos[mentiroso].Dir() || w.nodo == nodos[tramposo].Dir(); visto && !p {
			t.Fatal("sale antes un trabajo de quien ya está pillado")
		} else {
			visto = p
		}
	}
	if !visto || len(otros) != len(nodos) {
		t.Fatal("los pillados también esperan su turno")
	}
	// En la época siguiente vuelven a ir con los demás.
	x.hasta = hasta
	turno(hasta)
	if n, l := mira(x); len(l) != 0 || n.Cola != 6 || n.Marcados != len(acusados[hasta]) {
		t.Fatalf("%+v; al final %v", n, l)
	}
}

// La clave de un árbitro debe estar en red.json; si no, el puesto no arranca en vez de callárselo.
func TestArbitroSinPermiso(t *testing.T) {
	b := nuevoBanco(t)
	b.cerrar(3)
	_, err := Nuevo(Config{Clave: b.r.Puestos[3], Reglas: b.r.Reglas, Datos: t.TempDir(), Azar: b.azar, Cadena: b.mem, Motor: nuevoModelo(0).para, ClaveArbitro: b.r.Puestos[3], Registro: b.reg, Ahora: b.reloj.ahora})
	if err == nil || !strings.Contains(err.Error(), "árbitro") {
		t.Fatal(err)
	}
	_, err = Nuevo(Config{Clave: redfalsa.Clave("cualquiera"), Reglas: b.r.Reglas, Datos: t.TempDir(), Azar: b.azar, Registro: b.reg})
	if err == nil {
		t.Fatal("una clave que no es de un puesto no puede abrirlo")
	}
	// Los datos de un puesto no sirven para otro.
	_, err = Nuevo(Config{Clave: b.r.Puestos[3], Reglas: b.r.Reglas, Datos: b.as[4].c.Datos, Azar: b.azar, Registro: b.reg})
	if err == nil {
		t.Fatal("dos puestos con los mismos datos")
	}
}

// conPuestosQueArbitran da motor a los primeros n puestos, sin clave de árbitro de red.json: hablan por el suyo.
func conPuestosQueArbitran(l ...*modelo) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i < len(l) {
				c.Motor = l[i].para
			}
		}
	}
}

func modelos(n int) (l []*modelo) {
	for range n {
		l = append(l, nuevoModelo(0))
	}
	return l
}

// Si no queda ningún árbitro de red.json, arbitran los puestos: con seis que digan lo mismo se cobra y se descubre a quien
// inventa. Con cinco, nada: ni aunque otro diga lo contrario.
func TestArbitranLosPuestos(t *testing.T) {
	averiado := nuevoModelo(0)
	averiado.cambia = func(int64) int { return 1 } // todo le sale mal
	for _, c := range []struct {
		nombre string
		l      []*modelo
		paga   bool
	}{
		{"cinco", modelos(5), false},
		{"cinco y uno averiado", append(modelos(5), averiado), false},
		{"seis y uno averiado", append(modelos(6), averiado), true},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			b := nuevoBanco(t, conPuestosQueArbitran(c.l...))
			bueno, otro := nuevoModelo(0), nuevoModelo(1)
			nodos := b.nodos(5)
			g := b.r.Reglas
			desde, _ := g.Turnos(0)
			b.reloj.en(g.InicioTurno(desde+1)-1, 0)
			recibos := map[string]int{}
			for i, n := range nodos {
				m := bueno
				if i == 4 {
					m = otro
				}
				recibos[b.entregar(b.deVerdad(n, m, desde, 1)).ID] = i
			}
			b.reloj.en(g.LimiteDictamen(desde)+15, 0)
			b.pasos(2, 0)
			for range 3 {
				b.arbitrar()
			}
			b.madurar(0)
			b.pasos(3, time.Second)
			k, _, _, err := b.as[8].calcularMias(context.Background(), 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range k.Filas {
				i := recibos[f.ID]
				if cobra := f.Puntos > 0; cobra != (c.paga && i < 4) {
					t.Errorf("el ordenador %d: %d puntos, %q", i, f.Puntos, f.PorQueCero)
				}
				if c.paga && i == 4 && !strings.Contains(f.PorQueCero, "el árbitro repitió") {
					t.Errorf("quien usa otro modelo: %q", f.PorQueCero)
				}
			}
			if e := b.as[0].arb.estado(); e.Puestos != 1 || e.Espera || e.Cola != 0 || e.Bien != 4 || e.Mal != 1 {
				t.Errorf("%+v", e)
			}
		})
	}
}

// Mientras hable algún árbitro de red.json, los puestos no gastan cálculo. Si se calla un DIA, empiezan.
func TestLosPuestosEsperanAlArbitro(t *testing.T) {
	l := modelos(7)
	b := nuevoBanco(t, conPuestosQueArbitran(l...))
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	var s []tipos.Sobre
	for _, n := range nodos {
		s = append(s, b.deVerdad(n, nuevoModelo(0), desde, 1))
		b.entregar(s[len(s)-1])
	}
	b.reloj.en(g.LimiteDictamen(desde)+15, 0)
	b.confirmar(s[0])
	b.pasos(1, 0)
	if n := b.arbitrar(); n != 0 || !b.as[3].arb.estado().Espera || b.as[3].arb.estado().Cola != 2 {
		t.Fatalf("han mirado %d trabajos: %+v", n, b.as[3].arb.estado())
	}
	b.reloj.mas(time.Duration(b.r.Red.Perfil.Dia+1) * time.Second)
	b.pasos(1, 0)
	if n := b.arbitrar(); n < 2*6 || b.as[3].arb.estado().Espera {
		t.Fatalf("han mirado %d trabajos: %+v", n, b.as[3].arb.estado())
	}
}

// Un programa que lleva varios puestos calcula una vez y firma por todos. Si más tarde lleva otro, firma también por él.
func TestUnaCuentaParaVariosPuestos(t *testing.T) {
	m := nuevoModelo(0)
	var claves []*ecdsa.PrivateKey
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i == 2 {
				c.Motor, c.Puestos = m.para, func() []*ecdsa.PrivateKey { return claves }
			}
		}
	})
	claves = b.r.Puestos[:5]
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	for _, n := range nodos {
		b.entregar(b.deVerdad(n, nuevoModelo(0), desde, 1))
	}
	b.reloj.en(g.LimiteDictamen(desde)+15, 0)
	confirmados := func() (n int) {
		b.pasos(2, 0)
		b.arbitrar()
		b.pasos(1, 0)
		k, _, _, err := b.as[7].calcularMias(context.Background(), 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range k.Filas {
			if f.Puntos > 0 {
				n++
			}
		}
		return n
	}
	if n := confirmados(); n != 0 || m.usos.Load() != 3 {
		t.Fatalf("con cinco puestos: %d confirmados tras %d cálculos", n, m.usos.Load())
	}
	claves = b.r.Puestos[:6]
	b.as[2].arb.hasta = desde // como cuando llega algo nuevo de ese turno
	if n := confirmados(); n != 3 || m.usos.Load() != 3 {
		t.Fatalf("con seis: %d confirmados tras %d cálculos", n, m.usos.Load())
	}
}

// aRatos deja de contestar cada cierto número de fichas, como cuando una persona pregunta o se apaga el servidor.
type aRatos struct {
	*modelo
	cada, quedan int
	pasos        int
}

func (m *aRatos) Siguientes(ctx context.Context, f []int32) ([]motor.Paso, error) {
	if m.quedan == 0 {
		m.quedan = m.cada
		return nil, errors.New("corte (simulado)")
	}
	m.quedan--
	m.pasos++
	return m.modelo.Siguientes(ctx, f)
}

func (m *aRatos) para(*libro.Trabajo) motor.Motor { return m }

func (m *aRatos) Revisar(ctx context.Context, p motor.Peticion, r motor.Respuesta) (tipos.Revision, error) {
	return motor.NuevaBase(m, []int32{1}, []int32{0}).Revisar(ctx, p, r)
}

// Un repaso cortado muchas veces, también apagando el programa, sigue por donde iba y dice lo mismo que hecho de una vez. Lo
// que no se ha terminado no avala nada.
func TestRepasoCortado(t *testing.T) {
	for _, variante := range []int{0, 1} { // uno bueno y otro hecho con otro modelo, que se repite entero antes de firmarlo
		m := &aRatos{modelo: nuevoModelo(0), cada: 7, quedan: 7}
		b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
			b.conf = func(i int, c *Config) {
				if i == 0 {
					c.Motor, c.ClaveArbitro = m.para, b.r.Arbitro
				}
			}
		})
		n := b.nodos(1)[0]
		g := b.r.Reglas
		desde, _ := g.Turnos(0)
		b.reloj.en(g.InicioTurno(desde+1)-1, 0)
		s := b.deVerdad(n, nuevoModelo(variante), desde, 1)
		o := b.r.Leer(s)
		b.entregar(s)
		b.reloj.en(g.LimiteDictamen(desde)+15, 0)
		b.pasos(1, 0)
		q := b.r.Sorteado(o)
		fichas := int(o.Recibo.Tareas[q.J].N[q.A])
		veces := 0
		for {
			if veces++; veces > 60 {
				t.Fatal("no termina nunca")
			}
			hubo, err := b.as[0].arb.uno(context.Background())
			finales := b.as[3].alm.delTurno(desde, tipos.TArbitraje, true)
			if err == nil && hubo {
				if len(finales) != 1 {
					t.Fatalf("%d arbitrajes", len(finales))
				}
				break
			}
			if len(finales) != 0 {
				t.Fatal("ha firmado algo sin terminar")
			}
			if veces%3 == 0 { // y a veces se apaga y se vuelve a encender
				b.cerrar(0)
				b.abrir(0)
				b.pasos(1, 0)
			}
		}
		x, _ := b.as[3].alm.registro(b.as[3].alm.delTurno(desde, tipos.TArbitraje, true)[0])
		dice, v := b.repasoDeVerdad(nuevoModelo(0), o, q.J, q.A)
		if d := x.O.Dictamen; d.Veredicto != dice || d.SumaM != v.SumaM || d.SumaW != v.SumaW || d.SumaE != v.SumaE || d.MaxD != v.MaxD || sobre.B64.EncodeToString(d.Lp) != v.Lp || (dice == libro.Mal) != (variante == 1) {
			t.Fatalf("%+v\n%s %+v", d, dice, v)
		}
		if vueltas := 1 + variante; m.pasos > vueltas*(fichas+1) || m.pasos < vueltas*fichas || veces < fichas/7 {
			t.Fatalf("%d pasos para %d fichas, en %d ratos", m.pasos, fichas, veces)
		}
	}
}

// Los árbitros de red.json se reparten los recibos por su resumen. Nadie mira dos veces lo mismo y, si uno se cae, pasado
// un DIA los demás hacen lo suyo.
func TestLosArbitrosSeReparten(t *testing.T) {
	l := modelos(3)
	b := nuevoBanco(t, func(o *redfalsa.Opciones, b *banco) {
		o.Arbitros = 3
		b.conf = func(i int, c *Config) {
			if i < 3 {
				c.Motor, c.ClaveArbitro = l[i].para, b.r.Arbitros[i]
			}
		}
	})
	nodos := b.nodos(12)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	toca := map[int]int64{}
	for _, n := range nodos {
		toca[sorteo.Reparto(b.entregar(b.deVerdad(n, nuevoModelo(0), desde, 1)).ID, 3)]++
	}
	if len(toca) != 3 {
		t.Fatal("la prueba no sirve:", toca)
	}
	b.apagado[1].Store(true) // el segundo se cae
	apagado := b.as[1].arb
	b.as[1].arb = nil
	b.reloj.en(g.LimiteDictamen(desde)+int64(b.as[0].t.Copiar.Seconds()*2)+2, 0)
	b.pasos(1, 0)
	b.arbitrar()
	if l[0].usos.Load() != toca[0] || l[2].usos.Load() != toca[2] {
		t.Fatalf("miran %d y %d, y les tocan %v", l[0].usos.Load(), l[2].usos.Load(), toca)
	}
	b.reloj.mas(time.Duration(b.r.Red.Perfil.Dia) * time.Second)
	b.pasos(1, 0)
	b.arbitrar()
	if n := l[0].usos.Load() + l[2].usos.Load(); n != 12 || l[2].usos.Load() != toca[2]+toca[1] {
		t.Fatalf("en total miran %d de 12; el tercero, %d: %v", n, l[2].usos.Load(), toca)
	}
	// Al volver, el segundo no repite lo que ya está mirado.
	b.apagado[1].Store(false)
	b.as[1].arb = apagado
	b.pasos(3, 2*time.Second)
	b.arbitrar()
	if l[1].usos.Load() != 0 {
		t.Fatalf("el segundo repite %d", l[1].usos.Load())
	}
}

// solo abre un programa que no lleva ningún puesto y solo arbitra.
func (b *banco) solo(m *modelo, k, arbitro *ecdsa.PrivateKey) *Asiento {
	b.t.Helper()
	ti := TiemposNormales(b.r.Red.Perfil)
	ti.Copiar = 0
	a, err := Nuevo(Config{SoloArbitro: true, Clave: k, ClaveArbitro: arbitro, Reglas: b.reglasNuevas(), Datos: b.t.TempDir(), Azar: b.azar, Cadena: b.mem,
		Motor: m.para, Tiempos: &ti, Registro: b.reg, Ahora: b.reloj.ahora})
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { a.Cerrar() })
	return a
}

// Un ordenador que no lleva ningún puesto copia los trabajos, arbitra con su clave y no firma nada más.
func TestSoloArbitro(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	g := b.r.Reglas
	ctx := context.Background()
	desde, _ := g.Turnos(0)
	m, otro := nuevoModelo(0), nuevoModelo(0)
	a, silla := b.solo(m, b.r.Arbitro, b.r.Arbitro), b.solo(otro, b.r.Puestos[4], nil)
	turno := func(t uint64) {
		b.reloj.en(g.InicioTurno(t+1)-1, 0)
		for _, n := range nodos {
			b.entregar(b.deVerdad(n, nuevoModelo(0), t, 1))
		}
		b.reloj.en(g.LimiteDictamen(t)+15, 0)
	}
	arbitrar := func(a *Asiento) (n int) {
		a.Paso(ctx)
		for {
			hubo, err := a.arb.uno(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !hubo {
				return n
			}
			n++
		}
	}
	turno(desde)
	if n := arbitrar(a); n != 3 || m.usos.Load() != 3 {
		t.Fatalf("ha mirado %d trabajos: %+v", n, a.arb.estado())
	}
	if l := b.as[6].alm.delTurno(desde, tipos.TArbitraje, true); len(l) != 3 {
		t.Fatalf("los puestos tienen %d arbitrajes", len(l))
	}
	// El de un puesto espera mientras hable el de red.json, y después dice lo de su puesto y nada más.
	if n := arbitrar(silla); n != 0 || !silla.arb.estado().Espera || silla.arb.estado().Puestos != 1 {
		t.Fatalf("no ha esperado: %d %+v", n, silla.arb.estado())
	}
	b.reloj.mas(time.Duration(b.r.Red.Perfil.Dia+1) * time.Second)
	turno(desde + 3)
	if n := arbitrar(silla); n != 3 || otro.usos.Load() != 3 {
		t.Fatalf("ha mirado %d trabajos: %+v", n, silla.arb.estado())
	}
	for _, id := range b.as[6].alm.delTurno(desde+3, tipos.TArbitraje, true) {
		if x, _ := b.as[6].alm.registro(id); x.O.Dictamen.Puesto != 5 || x.O.Quien != redfalsa.Dir(b.r.Puestos[4]) {
			t.Fatalf("%+v", x.O.Dictamen)
		}
	}
	// Pasado el plazo suelta lo que copió, y ni una vuelta entera de la red le hace firmar cuentas.
	b.madurar(0)
	b.hastaPagada(0, 200)
	b.pasos(3, time.Duration(b.r.Red.Perfil.Dia)*time.Second)
	a.Paso(ctx)
	a.podado = 0
	a.Paso(ctx)
	if s, _, err := a.alm.epoca(0); err != nil || s.Estado != ePagada || !s.Borrada {
		t.Fatalf("%v %+v; %+v", err, s, a.Estado().Problemas)
	}
}

// Un puesto lo puede llegar a ocupar cualquiera: lo que diga como árbitro solo entra si lo ocupa, si habla de un trabajo que
// existe y sin llenar el disco.
func TestArbitrajeDeUnPuesto(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(2)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	s := nodos[0].Recibo(desde, 2)
	b.entregar(s)
	o, nadie := b.r.Leer(s), b.r.Leer(nodos[1].Recibo(desde, 2))
	b.sorteado(desde)
	q := b.r.Sorteado(o)
	de := func(k *ecdsa.PrivateKey, puesto int, o *libro.Objeto, tarea, a int) (int, string) {
		c, z := b.post(6, "/v1/objetos", cuerpoSobre{b.r.ArbitrarDe(k, puesto, o, tarea, a, libro.Bien, redfalsa.Medida(int(o.Recibo.Tareas[tarea].N[a]), o.Recibo.Tareas[tarea].W[a], libro.Bien))}, nil)
		return c, z.Error
	}
	for _, x := range []struct {
		que    string
		k      *ecdsa.PrivateKey
		puesto int
		o      *libro.Objeto
		codigo int
		error  string
	}{
		{"quien no ocupa nada", redfalsa.Clave("cualquiera"), 3, o, 403, "arbitro"},
		{"quien ocupa otro", b.r.Puestos[1], 3, o, 403, "arbitro"},
		{"de un trabajo que no existe", b.r.Puestos[2], 3, nadie, 409, "sin_recibo"},
		{"bueno", b.r.Puestos[2], 3, o, 200, ""},
	} {
		if c, e := de(x.k, x.puesto, x.o, q.J, q.A); c != x.codigo || e != x.error {
			t.Errorf("%s: %d %s", x.que, c, e)
		}
	}
	antes := b.ocupar(2, "nueva")
	b.pasos(1, 2*time.Second)
	if c, e := de(antes, 3, o, q.J, 1-q.A); c != 403 || e != "arbitro" {
		t.Errorf("quien ya no lo ocupa: %d %s", c, e)
	}
	quien := redfalsa.Dir(b.r.Puestos[4])
	b.as[6].cuotas.deja(g.TurnoEn(b.reloj.ahora().Unix()), "arbitra"+string(quien[:]), maxRepasoNodo-1, maxRepasoNodo)
	if c, e := de(b.r.Puestos[4], 5, o, q.J, q.A); c != 200 {
		t.Errorf("el último que le cabe: %d %s", c, e)
	}
	if c, e := de(b.r.Puestos[4], 5, o, q.J, 1-q.A); c != 429 || e != "muchos" {
		t.Errorf("uno de más: %d %s", c, e)
	}
}

package libro_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/merkle"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

func perfilPrueba() *perfil.Perfil {
	p := perfil.Perfiles["local"]
	p.Dia, p.RondasTurno, p.MetaFichas, p.MinNodosPago = 12, 4, 1000, 3
	return &p
}

func nueva(t testing.TB) *redfalsa.Red {
	t.Helper()
	return redfalsa.Nueva(redfalsa.Opciones{Semilla: "libro", Perfil: perfilPrueba()})
}

var presupuesto, _ = new(big.Int).SetString("16666666666666666666666", 10)

// escena acumula objetos finales de una época.
type escena struct {
	t   testing.TB
	r   *redfalsa.Red
	fin []libro.Cerrado
	e   uint32
	ref *libro.Referencia
}

// conHistoria es una época en la que ya se puede repasar: estas cuentas tienen trabajo pagado siete antes.
func conHistoria(t testing.TB, r *redfalsa.Red, n int) (*escena, []*redfalsa.Nodo) {
	e := &escena{t: t, r: r, e: 8, ref: &libro.Referencia{Epoca: 1, Puntos: map[common.Address]int64{}}}
	nodos := e.nodos(n)
	for _, x := range nodos {
		e.ref.Puntos[x.DirCuenta()] = 100
	}
	return e, nodos
}

func (e *escena) pon(s tipos.Sobre) *libro.Objeto {
	e.t.Helper()
	o, err := e.r.Reglas.Leer(s)
	if err != nil {
		e.t.Fatalf("mensaje rechazado: %v", err)
	}
	return e.objeto(o)
}

func (e *escena) objeto(o *libro.Objeto) *libro.Objeto {
	ms := e.r.Reglas.InicioEpoca(e.e)*1000 + 5000
	if l, hay := e.r.Reglas.Plazo(o); hay {
		ms = l
	}
	e.fin = append(e.fin, libro.Cerrado{O: o, Ms: ms})
	return o
}

func (e *escena) entrada() libro.Entrada {
	return libro.Entrada{Epoca: e.e, Finales: e.fin, Azar: e.r.Azar, Presupuesto: presupuesto, Referencia: e.ref}
}

// bueno pone un trabajo que el árbitro confirma: cobra seguro.
func (e *escena) bueno(s tipos.Sobre) *libro.Objeto {
	e.t.Helper()
	o := e.pon(s)
	e.pon(e.r.Arbitrar(o, libro.Bien))
	return o
}

// repasan son los ordenadores que pueden repasar un recibo de la escena.
func (e *escena) repasan(o *libro.Objeto, nodos []*redfalsa.Nodo) []*redfalsa.Nodo {
	altas := libro.NuevasAltas()
	for _, x := range e.fin {
		if x.O.Tipo == tipos.TNodo {
			altas.Poner(x.O)
		}
	}
	az, _ := e.r.Azar(e.r.Reglas.RondaRepaso(o.Turno))
	var l []*redfalsa.Nodo
	for _, d := range e.r.Reglas.Repasan(az, o, altas.En(o.Quien, o.Turno).Alta.Cuenta, e.ref.Historia(), altas.PorCuenta(o.Turno+1)) {
		for _, n := range nodos {
			if n.Dir() == d {
				l = append(l, n)
			}
		}
	}
	return l
}

// posibles son los puntos que puede cobrar un recibo.
func (e *escena) posibles(o *libro.Objeto) int64 { _, n := e.r.Reglas.Puntos(o); return n }

func (e *escena) cerrar() *libro.Cuentas {
	e.t.Helper()
	k, err := e.r.Reglas.Cerrar(e.entrada())
	if err != nil {
		e.t.Fatal(err)
	}
	comprobar(e.t, e.r, k)
	return k
}

// comprobar mira lo que siempre debe cumplirse en unas cuentas.
func comprobar(t testing.TB, r *redfalsa.Red, k *libro.Cuentas) {
	t.Helper()
	l, err := libro.LeerResumen(k.Resumen)
	if err != nil {
		t.Fatalf("resumen ilegible: %v\n%s", err, k.Resumen)
	}
	var cobran int64
	for _, p := range k.Pagos {
		cobran += p.Puntos
	}
	if l.Datos != k.Datos || l.Raiz() != k.Raiz || l.Puntos != cobran || k.Motivo == "" && cobran != k.Puntos || l.Unidades.Cmp(k.Unidades) != 0 || l.Divisor != k.Divisor {
		t.Fatalf("el resumen leído no dice lo mismo que las cuentas")
	}
	for _, f := range k.Filas {
		if (f.Puntos == 0) != (f.PorQueCero != "") || f.Tipo == tipos.TDictamen && f.Puntos == 0 {
			t.Fatalf("quien no cobra tiene que saber por qué: %+v", f)
		}
	}
	nuevas, uso := new(big.Int), new(big.Int)
	for i, p := range k.Pagos {
		nuevas.Add(nuevas, p.Nuevas)
		uso.Add(uso, p.Uso)
		if i > 0 && bytes.Compare(k.Pagos[i-1].Cuenta[:], p.Cuenta[:]) >= 0 {
			t.Fatal("pagos sin orden")
		}
		if r.Reglas.EsEmpresa(p.Cuenta) && p.Nuevas.Sign() > 0 {
			t.Fatal("la empresa no gana monedas nuevas")
		}
	}
	if nuevas.Cmp(new(big.Int).Mul(k.Unidades, big.NewInt(17))) != 0 {
		t.Fatalf("se reparten %s y debían ser 17·%s", nuevas, k.Unidades)
	}
	if uso.Cmp(new(big.Int).Sub(k.Uso, k.Quema)) != 0 {
		t.Fatalf("el uso repartido (%s) no es lo usado menos lo destruido", uso)
	}
	if k.HayInforme() != (k.Presupuesto.Sign() > 0) {
		t.Fatal("toda época se cierra con un informe mientras quede algo por crear")
	}
	if minimo := k.HayInforme() && k.Motivo != ""; minimo != (k.HayInforme() && l.Minimo()) || minimo && k.Unidades.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("informe mínimo: %v, %q, u=%s", l.Minimo(), k.Motivo, k.Unidades)
	}
}

func puntosDe(k *libro.Cuentas, c common.Address) int64 {
	for _, p := range k.Pagos {
		if p.Cuenta == c {
			return p.Puntos
		}
	}
	return 0
}

func filaDe(t testing.TB, k *libro.Cuentas, id string) libro.Fila {
	t.Helper()
	for _, f := range k.Filas {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("falta la línea de %s", id)
	return libro.Fila{}
}

func (e *escena) nodos(n int) []*redfalsa.Nodo {
	var l []*redfalsa.Nodo
	desde, _ := e.r.Reglas.Turnos(e.e)
	for i := range n {
		x := e.r.Nodo(fmt.Sprintf("n%d", i))
		e.pon(x.Alta(desde, 4))
		l = append(l, x)
	}
	return l
}

func TestEpocaNormal(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 5)
	r := e.r.Reglas
	desde, hasta := r.Turnos(e.e)
	if hasta-desde != 7 {
		t.Fatalf("la época de prueba tiene %d turnos", hasta-desde)
	}
	var total int64
	for turno := desde; turno < hasta; turno++ {
		for i, n := range nodos {
			o := e.pon(n.Recibo(turno, 1+i%4))
			total += e.posibles(o)
			x, quien := e.r.Sorteado(o), e.repasan(o, nodos)
			if len(quien) != 3 {
				t.Fatalf("repasan %d", len(quien))
			}
			for _, m := range quien { // repasan los tres y los tres cobran
				e.pon(e.r.Repaso(m.K, tipos.TDictamen, o, x.J, x.A, libro.Bien))
				total += x.Puntos
			}
		}
	}
	k := e.cerrar()
	if k.Motivo != "" || k.Nodos != 5 || k.Puntos != total {
		t.Fatalf("%q: nodos=%d puntos=%d, esperados %d", k.Motivo, k.Nodos, k.Puntos, total)
	}
	if n := strings.Count(string(k.Resumen), "\nr "); n != 35 {
		t.Fatalf("%d recibos en el resumen", n)
	}
	if n := strings.Count(string(k.Resumen), "\nd "); n < 90 || n > 105 { // alguno repasa un intento que no cobra nada
		t.Fatalf("%d repasos en el resumen", n)
	}
	cab := fmt.Sprintf("rv1/resumen e=8 red=%s u=%s uso=0 meta=%d ref=1\n", e.r.Red.Contratos.Liquidador, presupuesto, total)
	if !strings.HasPrefix(string(k.Resumen), cab) {
		t.Fatalf("cabecera:\n%s", strings.SplitN(string(k.Resumen), "\n", 2)[0])
	}
	// Cada cuenta puede cobrar con su prueba, y sus puntos son la historia de las épocas siguientes.
	l, _ := libro.LeerResumen(k.Resumen)
	for _, p := range k.Pagos {
		if _, _, ok := l.Prueba(p.Cuenta); !ok {
			t.Fatal("falta una prueba de cobro")
		}
	}
	if h := l.Referencia(); l.Ref != 1 || h.Epoca != 8 || len(h.Puntos) != 5 || h.Puntos[nodos[0].DirCuenta()] != puntosDe(k, nodos[0].DirCuenta()) {
		t.Fatalf("%d %+v", l.Ref, h)
	}
	// La época siguiente usa el máximo entre su trabajo, el de esta y la meta.
	en := e.entrada()
	en.UAnterior = 10 * total
	k2, err := r.Cerrar(en)
	if err != nil || k2.Divisor != 10*total || k2.Unidades.Cmp(new(big.Int).Quo(presupuesto, big.NewInt(10))) != 0 {
		t.Fatalf("divisor %d, unidades %s, %v", k2.Divisor, k2.Unidades, err)
	}
	// Sin época de referencia nadie repasa: esos mismos dictámenes no valen y no se paga nada sin el árbitro.
	en.Referencia = nil
	if k2, err = r.Cerrar(en); err != nil || k2.Motivo == "" || !strings.Contains(string(k2.Resumen), " ref=-\n") {
		t.Fatalf("%v %s", err, k2.Resumen)
	}
	// Y una época no puede decidir quién repasa en otra que empezó antes de que se pagara.
	en.Referencia = &libro.Referencia{Epoca: 2, Puntos: e.ref.Puntos}
	if _, err = r.Cerrar(en); err == nil {
		t.Fatal("la época 2 no estaba pagada cuando empezó la 8")
	}
}

func TestRecibosQueNoValen(t *testing.T) {
	e := &escena{t: t, r: nueva(t)}
	desde, _ := e.r.Reglas.Turnos(0)
	n := e.nodos(4)
	for _, x := range n[1:] {
		e.bueno(x.Recibo(desde, 1))
	}
	casos := []struct {
		nombre, porque string
		cambio         func(c *tipos.Recibo)
	}{
		{"ejercicio equivocado", "ejercicio que tocaba", func(c *tipos.Recibo) { c.Tareas[0].E = otro(c.Tareas[0].E) }},
		{"falta un intento", "respuestas por tarea", func(c *tipos.Recibo) { c.Tareas[1].R = c.Tareas[1].R[:1] }},
		{"sobra un intento", "respuestas por tarea", func(c *tipos.Recibo) { c.Tareas[1].R = append(c.Tareas[1].R, c.Tareas[1].R[0]) }},
		{"demasiado largo", "más de 120 fichas", func(c *tipos.Recibo) { c.Tareas[0].R[0].F = make([]int32, 121) }},
		{"vacío en bucle", "vacía", func(c *tipos.Recibo) { c.Tareas[0].R[0] = tipos.Intento{F: []int32{}, X: "bucle"} }},
		{"vacío y largo", "vacía", func(c *tipos.Recibo) { c.Tareas[0].R[0] = tipos.Intento{F: []int32{}, X: "largo"} }},
		{"hueco repetido", "seguidas", func(c *tipos.Recibo) { c.Tareas[1] = c.Tareas[0] }},
		{"falta la primera", "seguidas", func(c *tipos.Recibo) { c.Tareas = c.Tareas[1:] }},
		{"cambiadas de orden", "seguidas", func(c *tipos.Recibo) { c.Tareas[0], c.Tareas[1] = c.Tareas[1], c.Tareas[0] }},
		{"un salto", "seguidas", func(c *tipos.Recibo) {
			az, _ := e.r.Azar(e.r.Reglas.RondaTareas(desde))
			_, id := e.r.Ejercicio(desde, az, n[0].Dir(), 2)
			c.Tareas[1].J, c.Tareas[1].E = 2, id
		}},
		{"más tareas de las anunciadas", "más tareas", func(c *tipos.Recibo) { *c = n[0].Trabajo(desde, 5, nil) }},
		{"sin tareas", "ninguna tarea", func(c *tipos.Recibo) { c.Tareas = nil }},
		{"otra campaña", "lista de ejercicios", func(c *tipos.Recibo) { c.Campana = strings.Repeat("ab", 32) }},
		{"otro modelo", "otro modelo", func(c *tipos.Recibo) { c.Manifiesto = strings.Repeat("ab", 32) }},
		// En mayúsculas dicen lo mismo, pero ningún voluntario lo reconoce y se quedaría sin repasar.
		{"campaña en mayúsculas", "lista de ejercicios", func(c *tipos.Recibo) { c.Campana = strings.ToUpper(c.Campana) }},
		{"modelo en mayúsculas", "otro modelo", func(c *tipos.Recibo) { c.Manifiesto = strings.ToUpper(c.Manifiesto) }},
		{"evidencia imposible", "más trabajo", func(c *tipos.Recibo) { c.Tareas[0].R[1].W = 125*int64(len(c.Tareas[0].R[1].F)+1) + 1 }},
		{"evidencia negativa", "más trabajo", func(c *tipos.Recibo) { c.Tareas[0].R[1].W = -1 }},
		{"final inventado", "final desconocido", func(c *tipos.Recibo) { c.Tareas[0].R[0].X = "cancelado" }},
		{"largo que no lo es", "por largo", func(c *tipos.Recibo) { c.Tareas[0].R[0] = tipos.Intento{F: []int32{5}, X: "largo"} }},
		{"fichas negativas", "no existen", func(c *tipos.Recibo) { c.Tareas[0].R[0].F[0] = -7 }},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			x := n[0].Trabajo(desde, 2, nil)
			c.cambio(&x)
			f := &escena{t: t, r: e.r, fin: append([]libro.Cerrado(nil), e.fin...)}
			o := f.pon(redfalsa.Cerrar(n[0].K, tipos.TRecibo, x))
			k := f.cerrar()
			l := filaDe(t, k, o.ID)
			if l.Puntos != 0 || !strings.Contains(l.PorQueCero, c.porque) || puntosDe(k, n[0].DirCuenta()) != 0 {
				t.Fatalf("puntos %d, motivo %q", l.Puntos, l.PorQueCero)
			}
			if !strings.Contains(string(k.Resumen), "r "+o.ID+" ") {
				t.Fatal("todo recibo final sale en el resumen, aunque valga cero")
			}
		})
	}
	t.Run("respuestas vacías", func(t *testing.T) { // el modelo puede no contestar nada: el recibo vale igual
		for _, vacia := range [][]int32{{}, nil} {
			x := n[0].Trabajo(desde, 2, nil)
			x.Tareas[0].R[0] = tipos.Intento{F: vacia, X: "eog", W: 125}
			f := &escena{t: t, r: e.r, fin: append([]libro.Cerrado(nil), e.fin...)}
			o := f.bueno(redfalsa.Cerrar(n[0].K, tipos.TRecibo, x))
			if l := filaDe(t, f.cerrar(), o.ID); l.Puntos == 0 || l.Puntos != f.posibles(o) {
				t.Fatalf("%+v", l)
			}
		}
	})
	t.Run("sin alta", func(t *testing.T) {
		x := e.r.Nodo("desconocido")
		f := &escena{t: t, r: e.r, fin: append([]libro.Cerrado(nil), e.fin...)}
		o := f.pon(x.Recibo(desde, 1))
		k := f.cerrar()
		if !strings.Contains(string(k.Resumen), fmt.Sprintf("r %s %s - %d 0\n", o.ID, sobre.Dir(x.Dir()), desde)) {
			t.Fatalf("resumen:\n%s", k.Resumen)
		}
	})
	t.Run("dado de baja", func(t *testing.T) {
		f := &escena{t: t, r: e.r, fin: append([]libro.Cerrado(nil), e.fin...)}
		f.pon(n[0].Alta(desde+1, 0))
		o := f.pon(n[0].Recibo(desde+1, 1))
		if l := filaDe(t, f.cerrar(), o.ID); l.Puntos != 0 || !strings.Contains(l.PorQueCero, "baja") {
			t.Fatalf("%+v", l)
		}
	})
}

func otro(id string) string {
	if id == "ej-001" {
		return "ej-002"
	}
	return "ej-001"
}

// Dos recibos finales del mismo nodo y turno exigen que mientan tres puestos. Aun así solo cuenta uno.
func TestSoloCuentaUnReciboPorTurno(t *testing.T) {
	e := &escena{t: t, r: nueva(t)}
	desde, _ := e.r.Reglas.Turnos(0)
	n := e.nodos(4)
	for _, x := range n[1:] {
		e.bueno(x.Recibo(desde, 1))
	}
	a, b := e.bueno(n[0].Recibo(desde, 1)), e.bueno(n[0].Recibo(desde, 2))
	k := e.cerrar()
	if a.ID > b.ID {
		a, b = b, a
	}
	if filaDe(t, k, a.ID).Puntos != e.posibles(a) || filaDe(t, k, b.ID).Puntos != 0 {
		t.Fatal("debe contar solo el de menor id")
	}
}

// Quien tiene 100 identidades gana lo mismo por ficha que quien tiene una.
func TestCienIdentidades(t *testing.T) {
	e := &escena{t: t, r: nueva(t)}
	desde, _ := e.r.Reglas.Turnos(0)
	n := e.nodos(3)
	for _, x := range n {
		e.bueno(x.Recibo(desde, 4))
	}
	muchas := e.r.Nodo("jefe").Cuenta
	for i := range 100 {
		x := e.r.Nodo(fmt.Sprintf("identidad%d", i))
		x.Cuenta = muchas
		e.pon(x.Alta(desde, 1))
		if o := e.pon(x.Recibo(desde, 1)); e.posibles(o) > 0 {
			e.pon(e.r.Arbitrar(o, libro.Bien))
		}
	}
	k := e.cerrar()
	if k.Nodos != 4 {
		t.Fatalf("%d cuentas: cien identidades con la misma cuenta son una", k.Nodos)
	}
	for _, p := range k.Pagos {
		// nuevas/puntos debe ser igual para todos salvo un wei de redondeo por cuenta.
		esperado := new(big.Int).Mul(k.Unidades, big.NewInt(17*p.Puntos))
		esperado.Quo(esperado, big.NewInt(k.Puntos))
		if d := new(big.Int).Sub(p.Nuevas, esperado); d.Sign() < 0 || d.Cmp(big.NewInt(1)) > 0 {
			t.Fatalf("la cuenta %s cobra distinto por ficha: %s", p.Cuenta, d)
		}
	}
}

func TestEmpresaCero(t *testing.T) {
	e, n := conHistoria(t, nueva(t), 6)
	desde, _ := e.r.Reglas.Turnos(e.e)
	for _, x := range n {
		e.bueno(x.Recibo(desde, 1))
	}
	x := e.r.Nodo("de la empresa")
	x.Cuenta = e.r.Empresa
	e.pon(x.Alta(desde, 4))
	o := e.bueno(x.Recibo(desde, 4))
	for _, m := range e.repasan(o, n) { // ni se paga ni hay nada que repasar
		e.pon(e.r.Repaso(m.K, tipos.TDictamen, o, e.r.Sorteado(o).J, e.r.Sorteado(o).A, libro.Bien))
	}
	// Si ese ordenador pasa a otra cuenta, lo que hizo para la empresa no sirve para confirmar lo demás.
	x.Cuenta = e.r.Nodo("otra cuenta").Cuenta
	e.pon(x.Alta(desde+1, 4))
	otro := e.pon(x.Recibo(desde+1, 1))
	k := e.cerrar()
	if l := filaDe(t, k, o.ID); l.Puntos != 0 || !strings.Contains(l.PorQueCero, "empresa") || k.Nodos != 6 || puntosDe(k, redfalsa.Dir(e.r.Empresa)) != 0 || len(pagados(k)) != 0 {
		t.Fatalf("%+v", l)
	}
	if l := filaDe(t, k, otro.ID); e.posibles(otro) == 0 || !strings.Contains(l.PorQueCero, nadie) {
		t.Fatalf("%+v", l)
	}
}

// Una semana en la que no se puede pagar a nadie se cierra igual, con un informe mínimo: 17 unidades para el Fondo. Da igual
// que falte gente, que no haya nadie o que el trabajo no llegue para crear nada. Lo hecho queda escrito y sus vales no se cobran.
func TestInformeMinimo(t *testing.T) {
	r := nueva(t)
	desde, _ := r.Reglas.Turnos(0)
	fondo := r.Red.Contratos.Fondo
	pocos := &escena{t: t, r: r}
	n := pocos.nodos(3)
	for _, x := range n[:2] {
		pocos.bueno(x.Recibo(desde, 2))
	}
	pocos.pon(redfalsa.Cerrar(n[2].Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: r.Red.Contratos.Liquidador, Turno: desde, Cuenta: sobre.Dir(n[2].DirCuenta()),
		Nodo: sobre.Dir(n[0].Dir()), Pregunta: strings.Repeat("a1", 32), Fichas: 1000}))
	bastantes := &escena{t: t, r: r, fin: slices.Clone(pocos.fin)}
	bastantes.bueno(n[2].Recibo(desde, 1))
	for _, x := range []struct {
		nombre, motivo string
		e              *escena
		presupuesto    int64
		filas          int
	}{
		{"nadie", "solo 0 cuentas", &escena{t: t, r: r}, 1e18, 0},
		{"menos del mínimo", "solo 2 cuentas", pocos, 1e18, 2},
		{"no llega para crear nada", "nada que repartir", bastantes, 1, 3},
	} {
		for _, abierta := range []bool{false, true} {
			en := x.e.entrada()
			en.Presupuesto, en.Abierta, en.UAnterior = big.NewInt(x.presupuesto), abierta, 1_000_000
			en.Credito = func(common.Address) *big.Int { return big.NewInt(1e18) }
			k, err := r.Reglas.Cerrar(en)
			if err != nil {
				t.Fatal(err)
			}
			comprobar(t, r, k)
			s := string(k.Resumen)
			if !strings.Contains(k.Motivo, x.motivo) || !strings.HasPrefix(s, "rv1/resumen e=0 ") || !strings.Contains(s, " u=1 uso=0 meta=1000000 ref=-\n") ||
				!strings.HasSuffix(s, "\np "+fondo+" 0 17 0\n") || strings.Count(s, "\np ") != 1 || strings.Contains(s, "\nc ") || strings.Count(s, "\nr ") != x.filas {
				t.Fatalf("%s: %q\n%s", x.nombre, k.Motivo, s)
			}
			l, _ := libro.LeerResumen(k.Resumen)
			p, prueba, hay := l.Prueba(common.HexToAddress(fondo))
			if !hay || !l.Minimo() || l.Puntos != 0 || len(l.Referencia().Puntos) != 0 || !merkle.Comprobar(k.Raiz, p, prueba) || (k.Puntos > 0) != (x.filas > 0) {
				t.Fatalf("%s: %+v", x.nombre, l)
			}
		}
	}
	// Con todo creado no hay nada que publicar. No es una semana más: es el final de la moneda.
	en := pocos.entrada()
	en.Presupuesto = new(big.Int)
	k, err := r.Reglas.Cerrar(en)
	if err != nil || k.HayInforme() || k.Raiz != ([32]byte{}) || len(k.Pagos) != 0 || !strings.Contains(string(k.Resumen), " u=0 uso=0 ") {
		t.Fatalf("%v %s", err, k.Resumen)
	}
	comprobar(t, r, k)
	// Una red que no dice cuál es su Fondo no podría cerrar esas semanas: no se admite.
	red := r.Red
	red.Contratos.Fondo = ""
	if _, _, err := libro.Cargar(red, r.FCampana, r.FManifiesto, r.FBanco); err == nil || !strings.Contains(err.Error(), "Fondo") {
		t.Fatal(err)
	}
}

// caso es un recibo ajeno con los tres que lo repasan, para decir de él lo que haga falta.
type caso struct {
	*escena
	o     *libro.Objeto
	x     libro.Tocado
	quien []*redfalsa.Nodo
	nodos []*redfalsa.Nodo
}

func unCaso(t *testing.T, ops ...redfalsa.Opciones) *caso {
	op := redfalsa.Opciones{Semilla: "libro", Perfil: perfilPrueba(), Arbitros: 3}
	for _, op = range ops {
	}
	e, nodos := conHistoria(t, redfalsa.Nueva(op), 7)
	desde, _ := e.r.Reglas.Turnos(e.e)
	for _, n := range nodos[1:] {
		e.bueno(n.Recibo(desde, 1))
	}
	c := &caso{escena: e, o: e.pon(nodos[0].Recibo(desde, 3)), nodos: nodos}
	c.x, c.quien = e.r.Sorteado(c.o), e.repasan(c.o, nodos)
	if len(c.quien) != 3 || c.x.Puntos == 0 {
		t.Fatalf("este caso no sirve: repasan %d, %+v", len(c.quien), c.x)
	}
	return c
}

// repasa pone lo que dice el repasador número i. "" = calla.
func (c *caso) repasa(i int, v string) *libro.Objeto {
	if v == "" {
		return nil
	}
	return c.pon(c.r.Repaso(c.quien[i].K, tipos.TDictamen, c.o, c.x.J, c.x.A, v))
}

// arbitra pone lo que dice el árbitro número i, del intento sorteado o de otro.
func (c *caso) arbitra(i int, v string, otroIntento bool) {
	j, a := c.x.J, c.x.A
	if otroIntento {
		j = (j + 1) % 3
	}
	c.pon(c.r.Repaso(c.r.Arbitros[i], tipos.TArbitraje, c.o, j, a, v))
}

// mira dice si cobra el recibo, o por qué no, y cuántos de sus repasos cobran.
func (c *caso) mira() (motivo string, repasos int) {
	c.t.Helper()
	k := c.cerrar()
	f := filaDe(c.t, k, c.o.ID)
	if f.Puntos != 0 && f.Puntos != c.posibles(c.o) {
		c.t.Fatalf("un recibo cobra todo o nada: %+v", f)
	}
	return f.PorQueCero, len(pagados(k))
}

func pagados(k *libro.Cuentas) (s []string) {
	for _, f := range k.Filas {
		if f.Tipo == tipos.TDictamen {
			s = append(s, f.ID)
		}
	}
	return s
}

const (
	anulado = "el árbitro repitió"
	duda    = "no le salió lo mismo"
	nadie   = "nadie llegó a comprobar ningún"
	tope    = "nueve veces"
	porOtro = "otro trabajo de este ordenador"
)

// Lo que dicen los tres voluntarios y el árbitro, y lo que pasa con el recibo.
func TestQuienCobra(t *testing.T) {
	const b, d, m = libro.Bien, libro.Duda, libro.Mal
	for _, x := range []struct {
		tres    [3]string
		arbitro string
		motivo  string // "" = cobra
		repasos int
	}{
		{[3]string{}, "", nadie, 0}, // un ordenador sin nada confirmado no cobra nada
		{[3]string{b}, "", "", 1},
		{[3]string{b, b, b}, "", "", 3},
		{[3]string{b, b, m}, "", "", 2},
		{[3]string{b, d, ""}, "", "", 1},
		{[3]string{b, m, ""}, "", duda, 0},
		{[3]string{d}, "", duda, 0},
		{[3]string{d, d, b}, "", "", 1},
		{[3]string{m, m, m}, "", duda, 0},
		{[3]string{}, b, "", 0},
		{[3]string{}, d, duda, 0}, // el árbitro lo miró y no lo dio por bueno: no es uno que nadie haya comprobado
		{[3]string{}, m, anulado, 0},
		{[3]string{m, m, m}, b, "", 0}, // tres que mienten no quitan nada a nadie
		{[3]string{b, m, d}, b, "", 1},
		{[3]string{d, d, d}, b, "", 0},
		{[3]string{m}, m, anulado, 1}, // quien descubre la trampa cobra
		{[3]string{b, b, b}, m, anulado, 0},
		{[3]string{b, m, d}, m, anulado, 1},
		{[3]string{b}, d, "", 1},
		{[3]string{m}, d, duda, 0},
	} {
		c := unCaso(t)
		for i, v := range x.tres {
			c.repasa(i, v)
		}
		if x.arbitro != "" {
			c.arbitra(0, x.arbitro, false)
		}
		if motivo, n := c.mira(); (motivo == "") != (x.motivo == "") || !strings.Contains(motivo, x.motivo) || n != x.repasos {
			t.Errorf("%q y árbitro %q: %q con %d repasos pagados; debía ser %q con %d", x.tres, x.arbitro, motivo, n, x.motivo, x.repasos)
		}
	}
}

// Con varios árbitros manda la mayoría, y cada uno tiene una sola voz.
func TestVariosArbitros(t *testing.T) {
	const b, d, m = libro.Bien, libro.Duda, libro.Mal
	type dice struct {
		quien int
		v     string
		otro  bool // habla de un intento distinto del sorteado
	}
	for _, x := range []struct {
		nombre string
		l      []dice
		motivo string
		bien   bool // cobra el voluntario que dijo «bien»
		mal    bool // cobra el que dijo «mal»
	}{
		{"uno dice mal de cualquier intento", []dice{{0, m, true}}, anulado, false, true},
		{"bien del sorteado y mal de otro es una sola voz: mal", []dice{{0, b, false}, {0, m, true}}, anulado, false, false},
		{"uno contra uno ni quita ni confirma", []dice{{0, m, false}, {1, b, false}}, duda, false, false},
		{"uno contra uno, hablando de otro", []dice{{0, m, true}, {1, b, true}}, duda, false, false},
		{"dos contra uno", []dice{{0, m, false}, {1, m, false}, {2, b, false}}, anulado, false, true},
		{"uno contra dos", []dice{{0, m, false}, {1, b, false}, {2, b, false}}, "", true, false},
		{"el que duda no desempata", []dice{{0, m, false}, {1, b, false}, {2, d, false}}, duda, false, false},
		{"bien contra uno que duda", []dice{{0, b, false}, {1, d, false}}, "", true, false},
		{"bien del sorteado, aunque otro diga mal de otro intento", []dice{{0, b, false}, {1, b, false}, {2, m, true}}, "", true, false},
		{"bien de otro intento no confirma el sorteado", []dice{{0, b, true}}, duda, false, false},
	} {
		c := unCaso(t)
		si, no := c.repasa(0, b), c.repasa(1, m)
		for _, y := range x.l {
			c.arbitra(y.quien, y.v, y.otro)
		}
		k := c.cerrar()
		f, p := filaDe(t, k, c.o.ID), pagados(k)
		if (f.PorQueCero == "") != (x.motivo == "") || !strings.Contains(f.PorQueCero, x.motivo) || slices.Contains(p, si.ID) != x.bien || slices.Contains(p, no.ID) != x.mal {
			t.Errorf("%s: %q, cobra el del «bien» %v y el del «mal» %v", x.nombre, f.PorQueCero, slices.Contains(p, si.ID), slices.Contains(p, no.ID))
		}
	}
}

func TestRepasosQueNoCuentan(t *testing.T) {
	bien := func(c *caso) (int, int64) { q := c.o.Recibo.Tareas[c.x.J]; return int(q.N[c.x.A]), q.W[c.x.A] }
	for nombre, pone := range map[string]func(c *caso) tipos.Sobre{
		"sin datos": func(c *caso) tipos.Sobre {
			n, w := bien(c)
			return c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.SinDatos, redfalsa.Medida(n, w, libro.Bien))
		},
		"otro intento": func(c *caso) tipos.Sobre {
			return c.r.Repaso(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, 1-c.x.A, libro.Bien)
		},
		"otro número de fichas": func(c *caso) tipos.Sobre {
			n, w := bien(c)
			return c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, redfalsa.Medida(n+1, w, libro.Bien))
		},
		"no le tocaba": func(c *caso) tipos.Sobre {
			for _, n := range c.nodos[1:] {
				if !slices.Contains(c.quien, n) {
					return c.r.Repaso(n.K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien)
				}
			}
			panic("tocaban todos")
		},
		"el propio autor": func(c *caso) tipos.Sobre {
			return c.r.Repaso(c.nodos[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien)
		},
		"turno cambiado para ganar tiempo": func(c *caso) tipos.Sobre {
			x := *c.o
			x.Turno++
			return c.r.Repaso(c.quien[0].K, tipos.TDictamen, &x, c.x.J, c.x.A, libro.Bien)
		},
		"dice bien y sus números dicen mal": func(c *caso) tipos.Sobre {
			n, w := bien(c)
			return c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, redfalsa.Medida(n, w, libro.Mal))
		},
		"mide menos de lo declarado y dice bien": func(c *caso) tipos.Sobre {
			n, w := bien(c)
			return c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, redfalsa.Medida(n, w/2-500, libro.Bien))
		},
	} {
		c := unCaso(t)
		c.pon(pone(c))
		if motivo, n := c.mira(); !strings.Contains(motivo, nadie) || n != 0 {
			t.Errorf("%s: %q, %d repasos pagados", nombre, motivo, n)
		}
		// Lo mismo firmado por un árbitro tampoco confirma nada ni anula.
		if o := c.fin[len(c.fin)-1].O; o.Dictamen.A == c.x.A && o.Quien == c.quien[0].Dir() {
			v := redfalsa.Medida(o.Dictamen.N, o.Dictamen.SumaE, libro.Bien)
			v.SumaM, v.MaxD = o.Dictamen.SumaM, o.Dictamen.MaxD
			y := *c.o
			y.Turno = o.Turno
			c.fin = c.fin[:len(c.fin)-1]
			c.pon(c.r.Repasar(c.r.Arbitro, tipos.TArbitraje, &y, o.Dictamen.J, o.Dictamen.A, o.Dictamen.Veredicto, v))
			if motivo, _ := c.mira(); !strings.Contains(motivo, nadie) {
				t.Errorf("%s, dicho por el árbitro: %q", nombre, motivo)
			}
		}
	}
	// Dos dictámenes finales del mismo ordenador exigen que mientan tres puestos. Aun así es una sola voz.
	c := unCaso(t)
	n, w := bien(c)
	c.repasa(1, libro.Mal)
	for i := range 2 {
		v := redfalsa.Medida(n, w, libro.Bien)
		v.SumaM += int64(i)
		c.pon(c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, v))
	}
	if motivo, n := c.mira(); !strings.Contains(motivo, duda) || n != 0 {
		t.Fatalf("un ordenador no vota dos veces: %q, %d", motivo, n)
	}
}

// Declarar más evidencia de la que hay es mentir, aunque las fichas sean buenas.
func TestDeclararDeMas(t *testing.T) {
	c := unCaso(t)
	q := c.o.Recibo.Tareas[c.x.J]
	n, w := int(q.N[c.x.A]), q.W[c.x.A]
	for _, x := range []struct {
		medido int64
		v      string
	}{{w, libro.Bien}, {(w-300)*20/21 + 1, libro.Bien}, {(w-301)*20/21 - 1, libro.Duda}, {(w-500)*4/5 + 1, libro.Duda}, {(w-501)*4/5 - 1, libro.Mal}, {0, libro.Mal}} {
		v := redfalsa.Medida(n, x.medido, libro.Bien)
		if s := c.r.Reglas.Vigencias()[0].Trabajos[0].Veredicto(&libro.Dictamen{N: n, SumaM: v.SumaM, SumaW: v.SumaW, SumaE: v.SumaE, MaxD: v.MaxD}, w); s != x.v {
			t.Errorf("declara %d y se miden %d: %s, debía ser %s", w, x.medido, s, x.v)
		}
	}
	c.pon(c.r.Repasar(c.r.Arbitro, tipos.TArbitraje, c.o, c.x.J, c.x.A, libro.Mal, redfalsa.Medida(n, 0, libro.Bien)))
	if motivo, _ := c.mira(); !strings.Contains(motivo, anulado) {
		t.Fatalf("%q", motivo)
	}
}

// Quien repasa inventando los números no cobra ningún repaso de la época en cuanto el árbitro mira uno.
func TestRepasarInventando(t *testing.T) {
	for _, x := range []struct {
		cambia  int // cuánto se aparta en total de lo que mide el árbitro, por encima de lo que se perdona
		mentira bool
	}{{0, false}, {1, true}} {
		c := unCaso(t)
		q := c.o.Recibo.Tareas[c.x.J]
		n, w := int(q.N[c.x.A]), q.W[c.x.A]
		v := redfalsa.Medida(n, w, libro.Bien)
		lp, _ := sobre.B64.DecodeString(v.Lp)
		falta := 15*n + 255 + x.cambia
		for i := range lp {
			k := min(falta, int(lp[i]))
			lp[i] -= byte(k)
			falta -= k
		}
		if falta != 0 {
			t.Fatal("este intento es demasiado corto para la prueba")
		}
		v.Lp = sobre.B64.EncodeToString(lp)
		malo := c.quien[0]
		c.pon(c.r.Repasar(malo.K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, v))
		// Otro repaso suyo, en otro turno y bien hecho.
		var otro *libro.Objeto
		for k := uint64(1); otro == nil; k++ {
			o := c.pon(c.nodos[0].Recibo(c.o.Turno+k, 4))
			for _, m := range c.repasan(o, c.nodos) {
				if y := c.r.Sorteado(o); m == malo && y.Puntos > 0 {
					otro = c.pon(c.r.Repaso(m.K, tipos.TDictamen, o, y.J, y.A, libro.Bien))
				}
			}
		}
		if _, n := c.mira(); n != 2 {
			t.Fatalf("sin árbitro nadie lo desmiente: %d repasos pagados", n)
		}
		c.arbitra(0, libro.Bien, false)
		if motivo, n := c.mira(); motivo != "" || (n == 0) != x.mentira || (n == 2) == x.mentira {
			t.Fatalf("%+v: %q, %d repasos pagados", x, motivo, n)
		}
	}
}

// A quien el árbitro desmiente un repaso no le cuenta ninguno de esa época, y de lo suyo solo cobra lo que el árbitro
// confirmó. Sus otros ordenadores siguen igual.
func TestSenalado(t *testing.T) {
	c := unCaso(t, largo())
	desde, _ := c.r.Reglas.Turnos(c.e)
	malo := c.quien[0]
	gemelo := c.r.Nodo("otro ordenador del señalado")
	gemelo.Cuenta = malo.Cuenta
	c.pon(gemelo.Alta(desde, 2))
	c.repasa(0, libro.Mal) // dice «mal» de un trabajo bueno
	c.arbitra(0, libro.Bien, false)

	// Busca recibos de otros que le toque repasar, y pone lo que diga él y nadie más.
	turno := desde + 1
	soloEl := func(v string) (o, d *libro.Objeto) {
		for ; ; turno++ {
			o := c.pon(c.nodos[0].Recibo(turno, 2))
			if x := c.r.Sorteado(o); x.Puntos > 0 && slices.ContainsFunc(c.repasan(o, c.nodos), func(n *redfalsa.Nodo) bool { return n.Dir() == malo.Dir() }) {
				turno++
				return o, c.pon(c.r.Repaso(malo.K, tipos.TDictamen, o, x.J, x.A, v))
			}
			c.fin = c.fin[:len(c.fin)-1]
		}
	}
	confirma, uno := soloEl(libro.Bien)
	acusa, _ := soloEl(libro.Mal)
	suyo, avalado := c.pon(malo.Recibo(desde+1, 2)), c.bueno(malo.Recibo(desde+2, 2))
	delOtro := c.pon(gemelo.Recibo(desde+1, 1))
	c.bueno(gemelo.Recibo(desde+2, 2))

	mira := func(con *libro.Objeto) *libro.Cuentas {
		fin := c.fin
		defer func() { c.fin = fin }()
		if con != nil {
			c.fin = slices.DeleteFunc(slices.Clone(fin), func(x libro.Cerrado) bool { return x.O == con })
		}
		return c.cerrar()
	}
	k := mira(nil)
	for o, motivo := range map[*libro.Objeto]string{
		confirma: "", acusa: "", // ni confirma ni pone en duda: entran entre los que nadie ha comprobado, y caben
		suyo: "repasó mal un trabajo de otra persona", avalado: "", delOtro: "",
	} {
		if f := filaDe(t, k, o.ID); (f.PorQueCero == "") != (motivo == "") || !strings.Contains(f.PorQueCero, motivo) {
			t.Errorf("%+v, debía ser %q", f, motivo)
		}
	}
	if l := pagados(k); len(l) != 0 {
		t.Errorf("a un señalado no se le paga ningún repaso: %v", l)
	}
	// Sin el arbitraje que lo descubre cuentan los tres: uno cobra, y el que acusa deja el recibo en duda.
	k = mira(c.fin[slices.IndexFunc(c.fin, func(x libro.Cerrado) bool { return x.O.Tipo == tipos.TArbitraje && x.O.Dictamen.Recibo == c.o.ID })].O)
	if l := pagados(k); !slices.Equal(l, []string{uno.ID}) || !strings.Contains(filaDe(t, k, acusa.ID).PorQueCero, duda) || filaDe(t, k, suyo.ID).Puntos == 0 {
		t.Errorf("sin señalar: cobran %v, %+v, %+v", l, filaDe(t, k, acusa.ID), filaDe(t, k, suyo.ID))
	}
}

// Quien repasa para la empresa vota como los demás, pero la empresa no gana monedas tampoco así.
func TestLaEmpresaNoCobraRepasos(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 4)
	x := e.r.Nodo("de la empresa")
	x.Cuenta = e.r.Empresa
	desde, _ := e.r.Reglas.Turnos(e.e)
	e.pon(x.Alta(desde, 1))
	e.ref.Puntos[x.DirCuenta()] = 1_000_000 // de cuando esa cuenta no era de la empresa
	for _, n := range nodos[1:] {
		e.bueno(n.Recibo(desde, 1))
	}
	o := e.pon(nodos[0].Recibo(desde, 2))
	y := e.r.Sorteado(o)
	if y.Puntos == 0 || len(e.repasan(o, []*redfalsa.Nodo{x})) != 1 {
		t.Fatal("la prueba no sirve: a la empresa no le toca repasar")
	}
	e.pon(e.r.Repaso(x.K, tipos.TDictamen, o, y.J, y.A, libro.Bien))
	k := e.cerrar()
	if filaDe(t, k, o.ID).Puntos == 0 || len(pagados(k)) != 0 || puntosDe(k, x.DirCuenta()) != 0 {
		t.Fatalf("%+v; repasos pagados %v", filaDe(t, k, o.ID), pagados(k))
	}
}

// Un árbitro que además trabaja como voluntario no repasa: ya tiene su voz. Con los mismos números, su dictamen y su
// arbitraje tendrían el mismo identificador, y uno taparía al otro.
func TestUnArbitroNoRepasaComoVoluntario(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 3)
	x := e.r.Nodo("árbitro")
	x.K = e.r.Arbitro
	desde, _ := e.r.Reglas.Turnos(e.e)
	e.pon(x.Alta(desde, 1))
	e.ref.Puntos[x.DirCuenta()] = 1_000_000
	o := e.pon(nodos[0].Recibo(desde, 2))
	y := e.r.Sorteado(o)
	if y.Puntos == 0 || len(e.repasan(o, []*redfalsa.Nodo{x})) != 1 {
		t.Fatal("la prueba no sirve: al árbitro no le toca repasar")
	}
	if _, err := e.r.Reglas.Leer(e.r.Repaso(x.K, tipos.TDictamen, o, y.J, y.A, libro.Bien)); err == nil || !strings.Contains(err.Error(), "voluntario") {
		t.Fatal("se acepta el dictamen de un árbitro:", err)
	}
	e.pon(e.r.Arbitrar(o, libro.Bien))
	if k := e.cerrar(); filaDe(t, k, o.ID).Puntos == 0 || len(pagados(k)) != 0 {
		t.Fatalf("%+v", filaDe(t, k, o.ID))
	}
}

// Un repaso que no trae la evidencia por tramos, o que dice que hay más que entera, no se guarda.
func TestEvidenciaPorTramosObligatoria(t *testing.T) {
	c := unCaso(t)
	n, w := int(c.o.Recibo.Tareas[c.x.J].N[c.x.A]), c.o.Recibo.Tareas[c.x.J].W[c.x.A]
	leer := func(cambia func(string) string) error {
		s := c.r.Repasar(c.quien[0].K, tipos.TDictamen, c.o, c.x.J, c.x.A, libro.Bien, redfalsa.Medida(n, w, libro.Bien))
		b, _ := sobre.B64.DecodeString(s.C)
		s, err := sobre.CerrarBytes(c.quien[0].K, tipos.TDictamen, []byte(cambia(string(b))))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.r.Reglas.Leer(s)
		return err
	}
	pon := func(v string) func(string) string {
		return func(s string) string { return strings.Replace(s, fmt.Sprintf(`"suma_e":%d,`, w), v, 1) }
	}
	if err := errors.Join(leer(pon(fmt.Sprintf(`"suma_e":%d,`, w))), leer(pon(`"suma_e":0,`)), leer(pon(fmt.Sprintf(`"suma_e":%d,`, 2*w+1)))); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", `"suma_e":null,`, `"suma_e":-1,`, `"suma_e":"5",`, `"suma_e":1.5,`, fmt.Sprintf(`"suma_e":%d,`, 2*w+2)} {
		if leer(pon(v)) == nil {
			t.Errorf("aceptado con %q", v)
		}
	}
}

// largo es un perfil con turnos de sobra para que un ordenador entregue muchos trabajos en una época.
func largo() redfalsa.Opciones {
	p := *perfilPrueba()
	p.Dia = 36
	return redfalsa.Opciones{Semilla: "largo", Perfil: &p, Arbitros: 1}
}

// de hace un recibo que puede cobrar justo 2·p puntos.
func (e *escena) de(n *redfalsa.Nodo, turno uint64, p int) *libro.Objeto {
	return e.pon(redfalsa.Cerrar(n.K, tipos.TRecibo, n.Trabajo(turno, 1, func(_ tipos.Ejercicio, j, a int) tipos.Intento {
		f := make([]int32, redfalsa.FichasPara(p))
		for i := range f {
			f[i] = int32(3 + i + a)
		}
		return tipos.Intento{F: f, X: "eog", W: redfalsa.Evidencia(len(f))}
	})))
}

// Lo que nadie ha comprobado cobra hasta nueve veces lo comprobado del mismo ordenador, ni un punto más.
func TestNueveVeces(t *testing.T) {
	c := unCaso(t, largo())
	n := c.nodos[0]
	desde := c.o.Turno + 1
	c.pon(c.r.Arbitrar(c.de(n, desde, 10), libro.Bien)) // 20 puntos comprobados: caben 180
	c.fin = slices.DeleteFunc(c.fin, func(x libro.Cerrado) bool { return x.O == c.o })
	contar := func() (cobran, no int) {
		for _, f := range c.cerrar().Filas {
			if f.Nodo == n.Dir() && f.Turno > desde {
				if f.Puntos > 0 {
					cobran++
				} else if no++; !strings.Contains(f.PorQueCero, tope) {
					t.Fatalf("%q", f.PorQueCero)
				}
			}
		}
		return cobran, no
	}
	for i := range uint64(9) {
		c.de(n, desde+1+i, 10)
	}
	if si, no := contar(); si != 9 || no != 0 {
		t.Fatalf("justo nueve veces caben: cobran %d y no %d", si, no)
	}
	for i := range uint64(3) {
		c.de(n, desde+10+i, 10)
	}
	if si, no := contar(); si != 9 || no != 3 {
		t.Fatalf("cobran %d y no %d", si, no)
	}
	// Con tamaños distintos se van tomando por orden de id: el que no cabe se salta y se sigue con el siguiente.
	for i := range uint64(6) {
		c.de(n, desde+13+i, 3+7*int(i))
	}
	saltos, suma := 0, int64(0)
	k := c.cerrar()
	for _, f := range k.Filas { // van en orden de id
		if f.Tipo != tipos.TRecibo || f.Nodo != n.Dir() || f.Turno <= desde {
			continue
		}
		var p int64
		for _, x := range c.fin {
			if x.O.ID == f.ID {
				p = c.posibles(x.O)
			}
		}
		if cabe := suma+p <= 180; cabe != (f.Puntos > 0) {
			t.Fatalf("van %d y este son %d: %+v", suma, p, f)
		} else if cabe {
			if suma += p; saltos > 0 {
				saltos = -1000 // después de saltarse uno ha cabido otro
			}
		} else {
			saltos++
		}
	}
	if saltos >= 0 {
		t.Fatal("la prueba no llega a saltarse ninguno")
	}
}

// Un ordenador con un trabajo anulado solo cobra lo que haya confirmado el árbitro en toda la época. Otro ordenador
// de la misma persona no se ve afectado.
func TestConUnoAnulado(t *testing.T) {
	c := unCaso(t, largo())
	n, otro := c.nodos[0], c.r.Nodo("segundo ordenador")
	otro.Cuenta = n.Cuenta
	desde, _ := c.r.Reglas.Turnos(c.e)
	c.pon(otro.Alta(desde, 2))
	c.pon(c.r.Arbitrar(c.o, libro.Mal))
	avalado := c.bueno(n.Recibo(desde+1, 2))
	votado := c.pon(n.Recibo(desde+2, 2))
	x := c.r.Sorteado(votado)
	for _, m := range c.repasan(votado, c.nodos) {
		c.pon(c.r.Repaso(m.K, tipos.TDictamen, votado, x.J, x.A, libro.Bien))
	}
	solo := c.pon(n.Recibo(desde+3, 2))
	bueno, suelto := c.bueno(otro.Recibo(desde, 2)), c.pon(otro.Recibo(desde+1, 1))
	k := c.cerrar()
	for o, motivo := range map[*libro.Objeto]string{c.o: anulado, avalado: "", votado: porOtro, solo: porOtro, bueno: "", suelto: ""} {
		if f := filaDe(t, k, o.ID); (f.PorQueCero == "") != (motivo == "") || !strings.Contains(f.PorQueCero, motivo) {
			t.Errorf("%+v, debía ser %q", f, motivo)
		}
	}
	if len(pagados(k)) != 0 {
		t.Fatal("un «bien» de un recibo que no cobra tampoco cobra")
	}
}

// Una respuesta que cualquiera adivina no cobra: no demuestra que se usara la IA.
func TestRespuestasAdivinables(t *testing.T) {
	e := &escena{t: t, r: nueva(t)}
	n := e.nodos(4)
	desde, _ := e.r.Reglas.Turnos(0)
	for _, x := range n[1:] {
		e.bueno(x.Recibo(desde, 1))
	}
	contar := n[0].Trabajo(desde, 4, func(_ tipos.Ejercicio, j, a int) tipos.Intento {
		f := make([]int32, 120)
		for i := range f {
			f[i] = int32(3 + i)
		}
		return tipos.Intento{F: f, X: "largo", W: 6000}
	})
	o := e.pon(redfalsa.Cerrar(n[0].K, tipos.TRecibo, contar))
	e.pon(e.r.Repaso(e.r.Arbitro, tipos.TArbitraje, o, 0, 0, libro.Bien))
	if f := filaDe(t, e.cerrar(), o.ID); f.Puntos != 0 || !strings.Contains(f.PorQueCero, "adivinar") {
		t.Fatalf("%+v", f)
	}
	// El árbitro puede anular también un recibo que no cobra nada: entonces cuenta contra los demás del mismo ordenador.
	b := e.pon(n[0].Recibo(desde+1, 1))
	c := e.bueno(n[0].Recibo(desde+2, 1))
	if f := filaDe(t, e.cerrar(), b.ID); f.Puntos == 0 {
		t.Fatalf("%+v", f)
	}
	e.pon(e.r.Repaso(e.r.Arbitro, tipos.TArbitraje, o, 1, 1, libro.Mal))
	k := e.cerrar()
	if f := filaDe(t, k, b.ID); !strings.Contains(f.PorQueCero, porOtro) || !strings.Contains(filaDe(t, k, o.ID).PorQueCero, anulado) || filaDe(t, k, c.ID).Puntos == 0 {
		t.Fatalf("%+v", f)
	}
}

// Repasa quien está de alta en el turno siguiente al del trabajo, que es cuando se repasa: ni quien se va ni quien
// todavía no había llegado cuentan por el turno en el que se hizo.
func TestRepasaQuienEstaEnElTurnoSiguiente(t *testing.T) {
	e := &escena{t: t, r: nueva(t), e: 8, ref: &libro.Referencia{Epoca: 1, Puntos: map[common.Address]int64{}}}
	desde, _ := e.r.Reglas.Turnos(e.e)
	var n []*redfalsa.Nodo
	for i := range 4 {
		n = append(n, e.r.Nodo(fmt.Sprintf("n%d", i)))
		e.ref.Puntos[n[i].DirCuenta()] = 100
	}
	for _, i := range []int{0, 1, 3} {
		e.pon(n[i].Alta(desde, 4))
	}
	e.pon(n[1].Alta(desde+1, 0)) // se va
	e.pon(n[2].Alta(desde+1, 1)) // llega
	o := e.pon(n[0].Recibo(desde, 3))
	x := e.r.Sorteado(o)
	quiero := []string{}
	for i := 1; i < 4; i++ {
		d := e.pon(e.r.Repaso(n[i].K, tipos.TDictamen, o, x.J, x.A, libro.Bien))
		if i > 1 {
			quiero = append(quiero, d.ID)
		}
	}
	slices.Sort(quiero)
	if p := pagados(e.cerrar()); !slices.Equal(p, quiero) || x.Puntos == 0 {
		t.Fatalf("cobran %v y debían cobrar %v", p, quiero)
	}
}

// Una avalancha de identidades sin historia no repasa nada: ni sus propios trabajos.
func TestSinHistoriaNoSeRepasa(t *testing.T) {
	c := unCaso(t)
	falsos := []*redfalsa.Nodo{}
	for i := range 40 {
		x := c.r.Nodo(fmt.Sprintf("falso%d", i))
		c.pon(x.Alta(c.o.Turno, 4))
		falsos = append(falsos, x)
	}
	for _, x := range falsos {
		if o := c.pon(x.Recibo(c.o.Turno, 1)); c.posibles(o) > 0 {
			s := c.r.Sorteado(o)
			for _, y := range falsos {
				if y != x {
					c.pon(c.r.Repaso(y.K, tipos.TDictamen, o, s.J, s.A, libro.Bien))
				}
			}
		}
	}
	k := c.cerrar()
	for _, x := range falsos {
		if puntosDe(k, x.DirCuenta()) != 0 {
			t.Fatal("se confirman unos a otros")
		}
	}
	if len(pagados(k)) != 0 {
		t.Fatal(pagados(k))
	}
}

func TestVales(t *testing.T) {
	e := &escena{t: t, r: nueva(t)}
	desde, hasta := e.r.Reglas.Turnos(0)
	n := e.nodos(4)
	for _, x := range n {
		e.bueno(x.Recibo(desde, 1))
	}
	cliente, pobre := e.r.Nodo("cliente"), e.r.Nodo("pobre")
	turnoVale := desde + 2
	vale := func(paga *redfalsa.Nodo, sirve common.Address, p string, fichas int64) tipos.Sobre {
		return redfalsa.Cerrar(paga.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: e.r.Red.Contratos.Liquidador, Turno: turnoVale, Cuenta: sobre.Dir(paga.DirCuenta()), Nodo: sobre.Dir(sirve), Pregunta: strings.Repeat(p, 32), Fichas: fichas})
	}
	e.pon(vale(cliente, n[0].Dir(), "a1", 1000))
	e.pon(vale(cliente, n[1].Dir(), "a2", 500))
	e.pon(vale(cliente, n[1].Dir(), "a3", 1024)) // pasa del crédito
	e.pon(vale(pobre, n[1].Dir(), "a4", 1000))   // sin crédito
	fichas := func(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), libro.WeiPorFicha) }
	tiene := int64(2000)
	credito := func(c common.Address) *big.Int {
		if c == cliente.DirCuenta() {
			return fichas(tiene)
		}
		return nil
	}
	en := e.entrada()
	en.Credito, en.Abierta = credito, true
	k, err := e.r.Reglas.Cerrar(en)
	if err != nil {
		t.Fatal(err)
	}
	comprobar(t, e.r, k)
	una := big.NewInt(1e18) // 2.000 fichas = una moneda
	if k.Uso.Cmp(una) != 0 || k.Quema.Cmp(big.NewInt(3e17)) != 0 || len(k.Usados) != 2 || k.Usados[0].Uso.Sign()+k.Usados[1].Uso.Sign() != 1 {
		t.Fatalf("uso %s, quema %s, %v", k.Uso, k.Quema, k.Usados)
	}
	// Quien contestó sin estar de alta no cobra, y ese vale tampoco.
	ultimas := func(k *libro.Cuentas) string { s := string(k.Resumen); return s[strings.Index(s, "\nc "):] }
	e.pon(vale(cliente, e.r.Nodo("sin alta").Dir(), "00", 1))
	en.Finales = e.fin
	if k2, err := e.r.Reglas.Cerrar(en); err != nil || ultimas(k2) != ultimas(k) {
		t.Fatal("se cobra un vale de quien no está de alta:", err)
	}
	// Con la moneda cerrada al terminar la época, todo lo usado se destruye y no lo cobra nadie: las hojas suman solo lo nuevo. Y
	// como no hay a quién pagar, da igual que quien contestó no esté de alta.
	en.Abierta, tiene = false, 3000
	k, err = e.r.Reglas.Cerrar(en)
	if err != nil {
		t.Fatal(err)
	}
	comprobar(t, e.r, k)
	if k.Uso.Cmp(fichas(1000+500+1024+1)) != 0 || k.Quema.Cmp(k.Uso) != 0 || slices.ContainsFunc(k.Pagos, func(p libro.Pago) bool { return p.Uso.Sign() != 0 }) {
		t.Fatalf("uso %s, quema %s, %+v", k.Uso, k.Quema, k.Pagos)
	}
	// Un vale cuenta en la época de su turno, llegue cuando llegue su último acuse.
	turnoVale = hasta
	e.pon(vale(cliente, n[1].Dir(), "a5", 100))
	en.Finales = e.fin
	k3, err := e.r.Reglas.Cerrar(en)
	if err != nil || !bytes.Equal(k3.Resumen, k.Resumen) {
		t.Fatal("un vale de la época siguiente no cuenta en esta")
	}
	if l := e.r.Reglas.Pagadores(0, e.fin); len(l) != 2 {
		t.Fatalf("pagan %d cuentas", len(l))
	}
}

func TestAcusesFueraDePlazo(t *testing.T) {
	r := nueva(t)
	desde, _ := r.Reglas.Turnos(0)
	n := r.Nodo("n")
	for _, s := range []tipos.Sobre{n.Alta(desde, 1), n.Recibo(desde, 1)} {
		o := r.Leer(s)
		limite, _ := r.Reglas.Plazo(o)
		var l libro.Acuses
		poner := func(p int, ms int64) {
			a, err := r.Reglas.LeerAcuse(r.Acuse(p, o.Tipo, o.ID, ms))
			if err != nil {
				t.Fatal(err)
			}
			if r.Reglas.Juntar(o, &l, a) != (ms <= limite) {
				t.Fatal("un acuse que no cuenta no se junta")
			}
		}
		for p := range 5 {
			poner(p, limite-int64(p))
		}
		poner(5, limite+1)
		poner(6, limite+5000)
		if _, ok := r.Reglas.MsFinal(o, &l); ok {
			t.Fatal("cinco acuses a tiempo no bastan")
		}
		poner(7, limite)
		if ms, ok := r.Reglas.MsFinal(o, &l); !ok || ms != limite {
			t.Fatal("con seis a tiempo es final")
		}
	}
	if _, err := r.Reglas.LeerAcuse(redfalsa.Cerrar(n.K, tipos.TAcuse, tipos.Acuse{V: 1, Red: r.Red.Contratos.Liquidador, T: "recibo", ID: strings.Repeat("a", 64), Ms: 5})); err == nil {
		t.Fatal("solo los puestos dan acuses")
	}
}

func TestMensajesMalFormados(t *testing.T) {
	r := nueva(t)
	desde, _ := r.Reglas.Turnos(0)
	n := r.Nodo("n")
	bueno := n.Trabajo(desde, 1, nil)
	firmar := func(tipo, cuerpo string) tipos.Sobre {
		s, err := sobre.CerrarBytes(n.K, tipo, []byte(cuerpo))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	red, yo := r.Red.Contratos.Liquidador, sobre.Dir(n.Dir())
	if _, err := r.Reglas.Leer(firmar("recibo", fmt.Sprintf(`{"v":1,"red":"%s","nodo":"%s","turno":5,"manifiesto":"","campana":"","motor":"","clase":"","tareas":null}`, red, yo))); err != nil {
		t.Fatalf("el modelo de estos casos debe ser aceptable: %v", err)
	}
	otraRed := bueno
	otraRed.Red = "0x" + strings.Repeat("9", 40)
	alta := n.Alta(desde, 1)
	alta.F = n.Alta(desde+1, 1).F
	for nombre, s := range map[string]tipos.Sobre{
		"otra red":            redfalsa.Cerrar(n.K, tipos.TRecibo, otraRed),
		"turno cero":          firmar("recibo", fmt.Sprintf(`{"v":1,"red":"%s","nodo":"%s","turno":0,"manifiesto":"","campana":"","motor":"","clase":"","tareas":null}`, red, yo)),
		"turno enorme":        firmar("recibo", fmt.Sprintf(`{"v":1,"red":"%s","nodo":"%s","turno":18446744073709551615,"manifiesto":"","campana":"","motor":"","clase":"","tareas":null}`, red, yo)),
		"campo repetido":      firmar("recibo", fmt.Sprintf(`{"v":1,"red":"%s","nodo":"%s","turno":5,"Turno":6,"manifiesto":"","campana":"","motor":"","clase":"","tareas":null}`, red, yo)),
		"con espacios":        firmar("recibo", fmt.Sprintf(`{"v":1, "red":"%s","nodo":"%s","turno":5,"manifiesto":"","campana":"","motor":"","clase":"","tareas":null}`, red, yo)),
		"firma de otro":       alta,
		"tipo desconocido":    firmar("acuse", `{}`),
		"arbitraje ajeno":     r.Repaso(n.K, tipos.TArbitraje, r.Leer(n.Recibo(desde, 1)), 0, 0, libro.Bien),
		"veredicto raro":      r.Repasar(n.K, tipos.TDictamen, r.Leer(n.Recibo(desde, 1)), 0, 0, "regular", redfalsa.Medida(3, 2000, libro.Bien)),
		"vale de otro":        redfalsa.Cerrar(n.K, tipos.TVale, tipos.Vale{V: 1, Red: red, Turno: desde, Cuenta: sobre.Dir(n.DirCuenta()), Nodo: sobre.Dir(n.Dir()), Pregunta: strings.Repeat("a", 64), Fichas: 3}),
		"vale gigante":        redfalsa.Cerrar(n.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: red, Turno: desde, Cuenta: sobre.Dir(n.DirCuenta()), Nodo: sobre.Dir(n.Dir()), Pregunta: strings.Repeat("a", 64), Fichas: 1 << 62}),
		"etiqueta con trampa": func() tipos.Sobre { x := bueno; x.Clase = "<script>"; return redfalsa.Cerrar(n.K, tipos.TRecibo, x) }(),
	} {
		if o, err := r.Reglas.Leer(s); err == nil {
			t.Errorf("%s: aceptado %+v", nombre, o)
		}
	}
	if _, err := r.Reglas.Leer(n.Recibo(desde, 1)); err != nil {
		t.Fatal(err)
	}
}

// azaroso prepara una época con de todo: trampas, repetidos, repasos, árbitro, vales y, a veces, historia.
func azaroso(t testing.TB, r *redfalsa.Red, semilla int64) *escena {
	g := rand.New(rand.NewSource(semilla))
	e := &escena{t: t, r: r, e: uint32(9 * g.Intn(2))}
	if e.e > 0 {
		e.ref = &libro.Referencia{Epoca: uint32(g.Intn(3)), Puntos: map[common.Address]int64{}}
	}
	desde, hasta := r.Reglas.Turnos(e.e)
	var nodos []*redfalsa.Nodo
	for i := range 3 + g.Intn(6) {
		n := r.Nodo(fmt.Sprintf("z%d", i))
		if g.Intn(5) == 0 {
			n.Cuenta = r.Empresa
		} else if g.Intn(3) == 0 {
			n.Cuenta = r.Nodo("z0").Cuenta
		}
		if e.ref != nil && n.Cuenta != r.Empresa && g.Intn(4) > 0 {
			e.ref.Puntos[n.DirCuenta()] = int64(1 + g.Intn(1000))
		}
		e.pon(n.Alta(desde-uint64(g.Intn(3)), 1+g.Intn(4)))
		if g.Intn(3) == 0 {
			e.pon(n.Alta(desde+uint64(1+g.Intn(5)), g.Intn(5)))
		}
		nodos = append(nodos, n)
	}
	veredicto := func() string { return []string{libro.Bien, libro.Bien, libro.Duda, libro.Mal}[g.Intn(4)] }
	for turno := desde; turno < hasta; turno++ {
		for _, n := range nodos {
			for range 1 + g.Intn(5)/4 {
				if g.Intn(6) == 0 {
					continue
				}
				o := e.pon(n.Recibo(turno, 1+g.Intn(4)))
				if e.posibles(o) == 0 {
					continue
				}
				x := r.Sorteado(o)
				for _, m := range append(e.repasan(o, nodos), nodos[g.Intn(len(nodos))]) {
					if g.Intn(3) > 0 {
						e.pon(r.Repaso(m.K, tipos.TDictamen, o, x.J, x.A, veredicto()))
					}
				}
				if g.Intn(4) == 0 {
					e.pon(r.Arbitrar(o, veredicto()))
				}
			}
		}
	}
	for i := range g.Intn(6) {
		p := nodos[g.Intn(len(nodos))]
		e.pon(redfalsa.Cerrar(p.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: r.Red.Contratos.Liquidador, Turno: desde + uint64(g.Intn(7)), Cuenta: sobre.Dir(p.DirCuenta()),
			Nodo: sobre.Dir(nodos[g.Intn(len(nodos))].Dir()), Pregunta: fmt.Sprintf("%064x", i), Fichas: int64(1 + g.Intn(1024))}))
	}
	return e
}

func desordenado(t testing.TB, r *redfalsa.Red, semilla int64) {
	e := azaroso(t, r, semilla)
	en := e.entrada()
	en.Abierta = semilla%2 == 0
	en.Credito = func(c common.Address) *big.Int {
		return new(big.Int).Mul(big.NewInt(int64(c[3])*20), libro.WeiPorFicha)
	}
	a, err := r.Reglas.Cerrar(en)
	if err != nil {
		t.Fatal(err)
	}
	comprobar(t, r, a)
	lista := r.Reglas.Lista(e.e, en.Finales)
	g := rand.New(rand.NewSource(semilla ^ 0x5555))
	for range 3 {
		en.Finales = append([]libro.Cerrado(nil), en.Finales...)
		en.Finales = append(en.Finales, en.Finales[g.Intn(len(en.Finales))]) // repetido
		g.Shuffle(len(en.Finales), func(i, j int) { en.Finales[i], en.Finales[j] = en.Finales[j], en.Finales[i] })
		b, err := r.Reglas.Cerrar(en)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.Resumen, b.Resumen) || a.Raiz != b.Raiz {
			t.Fatalf("semilla %d: el orden de llegada cambia las cuentas\n%s\n---\n%s", semilla, a.Resumen, b.Resumen)
		}
		if fmt.Sprint(r.Reglas.Lista(e.e, en.Finales)) != fmt.Sprint(lista) {
			t.Fatal("el orden de llegada cambia la lista")
		}
	}
	// Con solo lo que está en la lista salen las mismas cuentas: la propuesta lo dice todo.
	dentro := map[string]bool{}
	for _, id := range lista {
		dentro[id] = true
	}
	var solo []libro.Cerrado
	for _, c := range en.Finales {
		if dentro[c.O.ID] {
			solo = append(solo, c)
		}
	}
	en.Finales = solo
	if b, err := r.Reglas.Cerrar(en); err != nil || !bytes.Equal(a.Resumen, b.Resumen) {
		t.Fatalf("la lista de la propuesta no basta para rehacer las cuentas (%v)", err)
	}
}

func TestOrdenCasual(t *testing.T) {
	r := nueva(t)
	for s := range int64(25) {
		desordenado(t, r, s)
	}
}

func FuzzOrden(f *testing.F) {
	r := nueva(f)
	f.Add(int64(1))
	f.Add(int64(-77))
	f.Fuzz(func(t *testing.T, s int64) { desordenado(t, r, s) })
}

// Ningún mensaje, por raro que sea, puede tirar el programa.
func FuzzLeer(f *testing.F) {
	r := nueva(f)
	n := r.Nodo("n")
	desde, _ := r.Reglas.Turnos(0)
	o := r.Leer(n.Recibo(desde, 1))
	for _, s := range []tipos.Sobre{n.Alta(desde, 1), n.Recibo(desde, 1), r.Repaso(n.K, tipos.TDictamen, o, 0, 0, libro.Bien)} {
		b, _ := sobre.B64.DecodeString(s.C)
		f.Add(s.T, b)
	}
	f.Fuzz(func(t *testing.T, tipo string, cuerpo []byte) {
		s, err := sobre.CerrarBytes(n.K, tipo, cuerpo)
		if err != nil {
			return
		}
		o, err := r.Reglas.Leer(s)
		if err != nil {
			return
		}
		e := &escena{t: t, r: r}
		e.objeto(o)
		e.cerrar()
	})
}

func FuzzLeerResumen(f *testing.F) {
	r := nueva(f)
	k, err := r.Reglas.Cerrar(azaroso(f, r, 3).entrada())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(k.Resumen)
	f.Fuzz(func(t *testing.T, b []byte) { libro.LeerResumen(b) })
}

// 100.000 recibos de 5.000 ordenadores con historia, y los tres repasos de cada uno: tamaño simulado, no una prueba
// con personas reales.
func TestCienMilRecibos(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	const cuantos = 5000
	p := *perfilPrueba()
	p.Dia, p.RondasTurno = 1800, 200
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "cien mil", Perfil: &p, MaxFichas: 512})
	e := &escena{t: t, r: r, e: 8, ref: &libro.Referencia{Epoca: 1, Puntos: map[common.Address]int64{}}}
	desde, hasta := r.Reglas.Turnos(e.e)
	porTurno := 100_000/int(hasta-desde) + 1
	altas := libro.NuevasAltas()
	dir := func(i int) common.Address { return common.BigToAddress(big.NewInt(int64(i%cuantos + 1))) }
	for i := range cuantos {
		o := &libro.Objeto{ID: fmt.Sprintf("%064x", i+1), Tipo: tipos.TNodo, Quien: dir(i), Turno: desde, Alta: &libro.Alta{Cuenta: dir(i), Huecos: 6}}
		altas.Poner(o)
		e.objeto(o)
		e.ref.Puntos[dir(i)] = int64(1000 + i%5000)
	}
	h, activos := e.ref.Historia(), altas.PorCuenta(desde+1)
	n := 0
	for turno := desde; turno < hasta; turno++ {
		az, _ := r.Azar(r.Reglas.RondaTareas(turno))
		azr, _ := r.Azar(r.Reglas.RondaRepaso(turno))
		for i := range porTurno {
			d := dir(int(turno)*porTurno + i)
			o := &libro.Objeto{ID: sobre.ID([]byte(fmt.Sprint(turno, i))), Tipo: tipos.TRecibo, Quien: d, Turno: turno, Recibo: &libro.Recibo{Campana: r.Red.Campana, Manifiesto: r.Red.Manifiesto}}
			for j := range 6 {
				_, id := r.Ejercicio(turno, az, d, j)
				o.Recibo.Tareas = append(o.Recibo.Tareas, libro.Tarea{E: id, N: []int32{200, 300}, W: []int64{25000, 37500}})
			}
			e.objeto(o)
			n++
			x, _ := r.Reglas.Toca(azr, o, d)
			f := o.Recibo.Tareas[x.J].N[x.A]
			for k, q := range r.Reglas.Repasan(azr, o, d, h, activos) {
				e.objeto(&libro.Objeto{ID: sobre.ID([]byte(fmt.Sprint(o.ID, k))), Tipo: tipos.TDictamen, Quien: q, Turno: turno,
					Dictamen: &libro.Dictamen{Recibo: o.ID, J: x.J, A: x.A, Veredicto: libro.Bien, N: int(f), SumaW: 100000, SumaE: o.Recibo.Tareas[x.J].W[x.A], Lp: make([]byte, f)}})
			}
		}
	}
	t0 := time.Now()
	k := e.cerrar()
	tardo := time.Since(t0)
	t.Logf("%d recibos de %d ordenadores y %d repasos: cuentas en %v, resumen de %d MB", n, cuantos, len(pagados(k)), tardo, len(k.Resumen)>>20)
	if n < 100_000 || k.Nodos != cuantos || len(pagados(k)) != 3*n {
		t.Fatalf("recibos %d, cuentas %d, repasos pagados %d", n, k.Nodos, len(pagados(k)))
	}
	if tardo > time.Minute {
		t.Fatal("demasiado lento")
	}
}

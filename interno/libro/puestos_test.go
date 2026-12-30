package libro_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// dice hace que hablen de un recibo los puestos indicados, de 1 a 9.
func (e *escena) dice(o *libro.Objeto, veredicto string, puestos ...int) {
	e.t.Helper()
	x := e.r.Sorteado(o)
	t := o.Recibo.Tareas[x.J]
	for _, p := range puestos {
		e.pon(e.r.ArbitrarDe(e.r.Puestos[p-1], p, o, x.J, x.A, veredicto, redfalsa.Medida(int(t.N[x.A]), t.W[x.A], veredicto)))
	}
}

// Sin árbitros de red.json mandan los puestos, cuando seis dicen lo mismo: los que hacen falta para pagar. Menos de seis no
// cambian nada, ni para bien ni para mal: quien ocupara uno se avalaría trabajos inventados, o dejaría a los demás sin cobrar.
func TestMandanSeisPuestos(t *testing.T) {
	for _, c := range []struct {
		nombre          string
		bien, duda, mal []int
		arbitro         string // el de red.json
		repasan         bool   // hay un voluntario que lo da por bueno
		cobra           bool
		porque          string
	}{
		{nombre: "nadie", porque: "nadie llegó"},
		{nombre: "cinco dicen que bien", bien: []int{1, 2, 3, 4, 5}, porque: "nadie llegó"},
		{nombre: "seis dicen que bien", bien: []int{1, 2, 3, 4, 5, 6}, cobra: true},
		{nombre: "seis que bien y tres que mal", bien: []int{4, 5, 6, 7, 8, 9}, mal: []int{1, 2, 3}, cobra: true},
		{nombre: "cinco dicen que mal", mal: []int{1, 2, 3, 4, 5}, repasan: true, cobra: true},
		{nombre: "seis dicen que mal", mal: []int{1, 2, 3, 4, 5, 6}, repasan: true, porque: "el árbitro repitió"},
		{nombre: "a cinco no les cuadra", duda: []int{1, 2, 3}, mal: []int{4, 5}, porque: "nadie llegó"},
		{nombre: "a seis no les cuadra", duda: []int{1, 2, 3}, mal: []int{4, 5, 6}, porque: "nadie llegó a confirmarlo"},
		{nombre: "a seis no les cuadra, pero lo confirman", duda: []int{1, 2, 3, 4, 5, 6}, repasan: true, cobra: true},
		{nombre: "el árbitro dice que mal y seis que bien", arbitro: libro.Mal, bien: []int{1, 2, 3, 4, 5, 6}, cobra: true},
		{nombre: "el árbitro dice que mal y cinco que bien", arbitro: libro.Mal, bien: []int{1, 2, 3, 4, 5}, porque: "el árbitro repitió"},
		{nombre: "el árbitro dice que bien y seis que mal", arbitro: libro.Bien, mal: []int{1, 2, 3, 4, 5, 6}, porque: "el árbitro repitió"},
		{nombre: "el árbitro dice que bien y cinco que mal", arbitro: libro.Bien, mal: []int{1, 2, 3, 4, 5}, cobra: true},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			e, nodos := conHistoria(t, nueva(t), 4)
			desde, _ := e.r.Reglas.Turnos(e.e)
			for _, n := range nodos[1:] {
				e.bueno(n.Recibo(desde, 1)) // que haya bastante gente para pagar
			}
			o := e.pon(nodos[0].Recibo(desde, 2))
			e.dice(o, libro.Bien, c.bien...)
			e.dice(o, libro.Duda, c.duda...)
			e.dice(o, libro.Mal, c.mal...)
			if c.arbitro != "" {
				e.pon(e.r.Arbitrar(o, c.arbitro))
			}
			if c.repasan {
				x := e.r.Sorteado(o)
				e.pon(e.r.Repaso(e.repasan(o, nodos)[0].K, tipos.TDictamen, o, x.J, x.A, libro.Bien))
			}
			k := e.cerrar()
			f := filaDe(t, k, o.ID)
			if (f.Puntos > 0) != c.cobra || !strings.Contains(f.PorQueCero, c.porque) {
				t.Fatalf("%d puntos: %q", f.Puntos, f.PorQueCero)
			}
			// Lo demás sí está comprobado: solo falta este si nadie que cuente ha dicho nada.
			if todo := c.porque != "nadie llegó"; k.Comprobado == nil || (*k.Comprobado == 100) != todo || *k.Comprobado < 30 {
				t.Fatalf("comprobado: %v", k.Comprobado)
			}
		})
	}
}

// Es una voz por puesto, no por persona, y seis puestos también desmienten a quien repasa mal.
func TestUnaVozPorPuesto(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 4)
	desde, _ := e.r.Reglas.Turnos(e.e)
	for _, n := range nodos {
		e.bueno(n.Recibo(desde, 1))
	}
	o := e.pon(nodos[0].Recibo(desde+1, 2))
	e.dice(o, libro.Bien, 1, 2, 3, 4, 5)
	x := e.r.Sorteado(o)
	tarea := o.Recibo.Tareas[x.J]
	e.pon(e.r.ArbitrarDe(redfalsa.Clave("otro titular"), 5, o, x.J, x.A, libro.Bien, redfalsa.Medida(int(tarea.N[x.A]), tarea.W[x.A], libro.Bien)))
	falso := e.repasan(o, nodos)[0]
	e.pon(e.r.Repaso(falso.K, tipos.TDictamen, o, x.J, x.A, libro.Mal))
	if f := filaDe(t, e.cerrar(), o.ID); f.Puntos != 0 {
		t.Fatal("dos titulares del mismo puesto han contado como dos")
	}
	e.dice(o, libro.Bien, 6)
	k := e.cerrar()
	if f := filaDe(t, k, o.ID); f.Puntos == 0 {
		t.Fatalf("con seis puestos cobra: %q", f.PorQueCero)
	}
	// Quien dijo «mal» de un trabajo bueno queda señalado: de sus trabajos solo cobran los avalados.
	suyo := e.pon(falso.Recibo(desde+2, 1))
	if f := filaDe(t, e.cerrar(), suyo.ID); !strings.Contains(f.PorQueCero, "repasó mal") {
		t.Fatalf("%+v", f)
	}
}

// Qué arbitrajes de un puesto llegan a ser finales: solo cuentan los acuses de cuando quien firma lo ocupaba.
func TestArbitraQuienOcupaElPuesto(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "arbitran"})
	g, dia := r.Reglas, r.Red.Perfil.Dia
	desde, _ := g.Turnos(2)
	o := r.Leer(r.Nodo("n").Recibo(desde, 1))
	t0 := g.InicioTurno(desde+3) + 1
	nuevo := make([]*ecdsa.PrivateKey, 9)
	var mas []libro.CambioSilla
	for i := range nuevo {
		nuevo[i] = redfalsa.Clave(fmt.Sprintf("nuevo%d", i))
	}
	sentar := func(i int, t int64) {
		mas = append(mas, libro.CambioSilla{Silla: i, Desde: t, Quien: redfalsa.Dir(nuevo[i])})
	}
	sentar(3, t0)
	g.PonerSillas(historia(t, r, t0+1000*dia, mas...))
	arb := func(k *ecdsa.PrivateKey, puesto int) *libro.Objeto {
		w := o.Recibo.Tareas[0]
		return r.Leer(r.ArbitrarDe(k, puesto, o, 0, 0, libro.Bien, redfalsa.Medida(int(w.N[0]), w.W[0], libro.Bien)))
	}
	final := func(x *libro.Objeto, unix int64) bool {
		var ac libro.Acuses
		for i := range 9 {
			for _, k := range []*ecdsa.PrivateKey{r.Puestos[i], nuevo[i]} { // firma quien lo ocupe a esa hora
				if a, err := g.LeerAcuse(acuseDe(r, k, x.Tipo, x.ID, unix*1000)); err == nil {
					g.Juntar(x, &ac, a)
				}
			}
		}
		_, ok := g.MsFinal(x, &ac)
		return ok
	}
	for _, c := range []struct {
		nombre string
		o      *libro.Objeto
		unix   int64
		vale   bool
	}{
		{"el titular", arb(r.Puestos[0], 1), t0, true},
		{"el titular, diciendo que ocupa otro", arb(r.Puestos[0], 2), t0, false},
		{"el nuevo", arb(nuevo[3], 4), t0, true},
		{"el nuevo, antes de sentarse", arb(nuevo[3], 4), t0 - 1, false},
		{"el viejo, antes de irse", arb(r.Puestos[3], 4), t0 - 1, true},
		{"el viejo, después de irse", arb(r.Puestos[3], 4), t0, false},
		{"uno que pasaba por allí", arb(redfalsa.Clave("nadie"), 4), t0, false},
		{"fuera de plazo", arb(r.Puestos[0], 1), g.CierreEntrega(2) + 1, false},
	} {
		if final(c.o, c.unix) != c.vale {
			t.Errorf("%s: debía ser %v", c.nombre, c.vale)
		}
	}
	// Si la red cambia de manos, se puede volver a arbitrar lo que quedó sin pagar: 10 DIA desde que se sienta el sexto.
	t6 := g.CierreEntrega(2) + 60*dia
	for i := range 3 {
		sentar(i, t6-dia)
	}
	sentar(4, t6-dia)
	sentar(5, t6)
	g.PonerSillas(historia(t, r, t6+1000*dia, mas[:5]...))
	if final(arb(nuevo[0], 1), t6) {
		t.Error("con cinco puestos nuevos el plazo no se alarga")
	}
	g.PonerSillas(historia(t, r, t6+1000*dia, mas...))
	for _, c := range []struct {
		unix int64
		vale bool
	}{{t6 - 1, false}, {t6, true}, {t6 + 10*dia, true}, {t6 + 10*dia + 1, false}} {
		if final(arb(nuevo[0], 1), c.unix) != c.vale || final(r.Leer(r.Repaso(r.Arbitro, tipos.TArbitraje, o, 0, 0, libro.Bien)), c.unix) != c.vale {
			t.Errorf("a %d s del cambio de manos: debía ser %v", c.unix-t6, c.vale)
		}
	}
	// Lo que pase después con los puestos no cambia lo que ya se decidió.
	for i := 6; i < 9; i++ {
		sentar(i, t6+100*dia)
	}
	g.PonerSillas(historia(t, r, t6+1000*dia, mas...))
	if !final(arb(nuevo[0], 1), t6+10*dia) || final(arb(nuevo[0], 1), t6+10*dia+1) || final(arb(nuevo[0], 1), t6-1) {
		t.Error("un cambio posterior mueve el plazo de antes")
	}
	// Un voluntario no puede decir que habla por un puesto, ni un árbitro de red.json.
	w := o.Recibo.Tareas[0]
	d := tipos.Dictamen{V: 1, Red: r.Red.Contratos.Liquidador, Nodo: strings.ToLower(redfalsa.Dir(r.Puestos[0]).Hex()), Turno: o.Turno, Recibo: o.ID,
		Revision: redfalsa.Medida(int(w.N[0]), w.W[0], libro.Bien), Veredicto: libro.Bien, Puesto: 1}
	if _, err := g.Leer(redfalsa.Cerrar(r.Puestos[0], tipos.TDictamen, d)); err == nil {
		t.Error("se acepta un dictamen que dice ocupar un puesto")
	}
	for _, n := range []int{-1, 0, 10} {
		if d.Puesto = n; true {
			if _, err := g.Leer(redfalsa.Cerrar(r.Puestos[0], tipos.TArbitraje, d)); err == nil {
				t.Errorf("se acepta un arbitraje del puesto %d", n)
			}
		}
	}
}

// Una historia perdida queda escrita en las cuentas y no deja repasar a nadie: solo cuenta lo que digan los árbitros.
func TestHistoriaPerdida(t *testing.T) {
	e, nodos := conHistoria(t, nueva(t), 4)
	desde, _ := e.r.Reglas.Turnos(e.e)
	var suelto *libro.Objeto
	for _, n := range nodos {
		o := e.pon(n.Recibo(desde, 1))
		x := e.r.Sorteado(o)
		for _, q := range e.repasan(o, nodos) {
			e.pon(e.r.Repaso(q.K, tipos.TDictamen, o, x.J, x.A, libro.Bien))
		}
		if suelto == nil {
			suelto = o
			continue
		}
		e.dice(o, libro.Bien, 2, 3, 5, 6, 7, 8)
	}
	con := e.cerrar()
	e.ref = &libro.Referencia{Epoca: e.ref.Epoca, Perdida: true}
	sin := e.cerrar()
	l, err := libro.LeerResumen(sin.Resumen)
	if err != nil || l.Ref != 1 || !l.Perdida || !strings.Contains(string(sin.Resumen), " ref=-1\n") || len(pagados(sin)) != 0 || len(pagados(con)) == 0 {
		t.Fatalf("%v %+v\n%s", err, l, sin.Resumen)
	}
	if a, b := filaDe(t, con, suelto.ID), filaDe(t, sin, suelto.ID); a.Puntos == 0 || b.Puntos != 0 {
		t.Fatalf("%+v %+v", a, b)
	}
	if l, err := libro.LeerResumen(con.Resumen); err != nil || l.Ref != 1 || l.Perdida {
		t.Fatalf("%v %+v", err, l)
	}
}

// La cola de unas cuentas basta para todo lo que hace falta después de pagar, y cambiar o quitar algo de ella da otra raíz.
func TestColaDeLasCuentas(t *testing.T) {
	k := deTodo(t)
	texto := k.Resumen
	cola := libro.Cola(texto)
	a, err := libro.LeerResumen(texto)
	if err != nil {
		t.Fatal(err)
	}
	b, err := libro.LeerResumen(cola)
	if err != nil {
		t.Fatalf("%v\n%s", err, cola)
	}
	if a.Cola || !b.Cola || len(cola) >= len(texto) || b.Raiz() != k.Raiz || b.Datos != k.Datos || b.Puntos != a.Puntos || b.Uso.Cmp(a.Uso) != 0 || b.Unidades.Cmp(a.Unidades) != 0 ||
		b.Epoca != a.Epoca || b.Red != a.Red || !reflect.DeepEqual(a.Usados, b.Usados) || !reflect.DeepEqual(a.Pagos, b.Pagos) || !reflect.DeepEqual(a.Referencia(), b.Referencia()) {
		t.Fatalf("la cola no dice lo mismo:\n%+v\n%+v", a, b)
	}
	if !bytes.Equal(libro.Cola(cola), cola) {
		t.Fatal("la cola de una cola es ella misma")
	}
	cabeza := bytes.IndexByte(cola, '\n') + 1
	for i := cabeza; i < len(cola); i++ { // ni una letra
		x := bytes.Clone(cola)
		if x[i] ^= 1; x[i] == '\n' {
			continue
		}
		if r, err := libro.LeerResumen(x); err == nil && r.Raiz() == k.Raiz {
			t.Fatalf("cambiar la letra %d no se nota", i-cabeza)
		}
	}
	// Quien quite cuentas del principio y arregle el estado para que cuadre no engaña: falta la línea de trabajo de delante.
	corta := func(n int) []byte {
		h := sha256.New()
		h.Write(texto[:n])
		m, _ := h.(encoding.BinaryMarshaler).MarshalBinary()
		return append(fmt.Appendf(nil, "rv1/cola e=%d red=%s antes=%d estado=%x\n", a.Epoca, a.Red, n, m[4:36]), texto[n:]...)
	}
	enteras := 0
	primera := bytes.Index(texto, []byte("\nc ")) + 1
	ultima := bytes.LastIndexByte(texto[:primera-1], '\n') + 1 // la última de trabajo
	for n := 64; n < len(texto); n += 64 {
		r, err := libro.LeerResumen(corta(n))
		if n <= ultima != (err == nil) {
			t.Fatalf("cortado en %d de %d, con la última línea de trabajo en %d: %v", n, len(texto), ultima, err)
		}
		if err == nil {
			if enteras++; r.Raiz() != k.Raiz || !reflect.DeepEqual(a.Usados, r.Usados) {
				t.Fatalf("cortado en %d sale otra cosa", n)
			}
		}
	}
	if enteras == 0 || !bytes.Equal(corta(ultima/64*64), cola) {
		t.Fatal("la prueba no sirve")
	}
	for _, malo := range []string{"rv1/cola ", "rv1/cola e=1 red=0x antes=64 estado=00\n", strings.Replace(string(cola), "antes=", "antes=0", 1), strings.Replace(string(cola), " red=", "  red=", 1)} {
		if _, err := libro.LeerResumen([]byte(malo)); err == nil {
			t.Errorf("se acepta %.60q", malo)
		}
	}
	t.Logf("%d bytes enteras y %d la cola, con %d cuentas que cobran y %d que gastan", len(texto), len(cola), len(a.Pagos), len(a.Usados))
	_ = common.Address{}
}

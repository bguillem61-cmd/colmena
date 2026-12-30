package asiento

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

func (b *banco) filas(e uint32) map[string]string {
	b.t.Helper()
	_, d := b.get(b.vivo(), fmt.Sprintf("/v1/epocas/%d/resumen", e))
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(d)), "\n")[1:] {
		c := strings.Split(l, " ")
		m[c[0]+c[1]] = l
	}
	return m
}

func (b *banco) vivo() int {
	for i := range b.as {
		if !b.apagado[i].Load() {
			return i
		}
	}
	return 0
}

// proxima es la primera época que todavía no ha empezado: el reloj de una prueba nunca va hacia atrás.
func (b *banco) proxima() uint32 {
	e, _ := b.r.Reglas.EpocaEn(b.reloj.ahora().Unix())
	return e + 1
}

func puntosFila(l string) string { return l[strings.LastIndexByte(l, ' ')+1:] }

// Tres puestos caídos durante toda la época y el cierre: los otros seis bastan. Al volver se ponen al día.
func TestTresPuestosCaidos(t *testing.T) {
	b := nuevoBanco(t)
	for _, i := range []int{0, 4, 8} {
		b.apagado[i].Store(true)
	}
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	r := b.iguales(0)
	if r.Recibos != 21 || len(r.Pagos) != 3 {
		t.Fatalf("recibos %d pagos %d", r.Recibos, len(r.Pagos))
	}
	for _, i := range []int{0, 4, 8} {
		b.apagado[i].Store(false)
	}
	b.pasos(8, 5*time.Second)
	b.iguales(0) // ahora los nueve
	// Con un cuarto puesto caído no hay seis firmas: no se paga nada, y al volver se cierra solo.
	e := b.proxima()
	b.epoca(e, nodos)
	b.alDia(e)
	for _, i := range []int{1, 2, 3, 5} {
		b.apagado[i].Store(true)
	}
	b.madurar(e)
	antes := b.creadas()
	b.pasos(30, 5*time.Second)
	if b.creadas().Cmp(antes) != 0 {
		t.Fatal("con cinco puestos no se puede crear nada")
	}
	b.apagado[3].Store(false)
	b.hastaPagada(e, 120)
	b.iguales(e)
}

// propuestaFalsa firma con la clave de un puesto una propuesta cambiada.
func (b *banco) propuestaFalsa(quien int, e, intento uint32, cambiar func(p *tipos.Propuesta)) tipos.Sobre {
	b.t.Helper()
	a := b.as[(quien+3)%9]
	k, err := a.calcularMias(context.Background(), e)
	if err != nil {
		b.t.Fatal(err)
	}
	p := tipos.Propuesta{V: 1, Red: b.r.Red.Contratos.Liquidador, Epoca: e, Intento: intento, Finales: k.ids, Cargados: k.cargados, Ensenado: k.ensenado, U: k.Unidades.String(), Uso: k.Uso.String(),
		Raiz: hex.EncodeToString(k.Raiz[:]), Datos: hex.EncodeToString(k.Datos[:])}
	cambiar(&p)
	return redfalsa.Cerrar(b.r.Puestos[quien], tipos.TPropuesta, p)
}

// Dos puestos mentirosos: totales falsos, recibos omitidos y silencio cuando les toca proponer.
func TestDosPuestosMentirosos(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.pasos(2, time.Second)
	b.madurar(0)
	b.apagado[0].Store(true) // 0 y 1 no hacen su trabajo: solo mandan lo que sigue
	b.apagado[1].Store(true)
	firmas := func(s tipos.Sobre) (n int, codigos map[string]int) {
		codigos = map[string]int{}
		for i := 2; i < 9; i++ {
			c, e := b.post(i, "/v1/propuestas", cuerpoSobre{s}, nil)
			if c == 200 {
				n++
			} else {
				codigos[e.Error]++
			}
		}
		return n, codigos
	}
	casos := []struct {
		nombre, codigo string
		quien          int
		cambiar        func(p *tipos.Propuesta)
	}{
		{"más monedas", "no_coincide", 0, func(p *tipos.Propuesta) { p.U += "0" }},
		{"otra lista de pagos", "no_coincide", 0, func(p *tipos.Propuesta) { p.Raiz = strings.Repeat("ab", 32) }},
		{"otro resumen", "no_coincide", 0, func(p *tipos.Propuesta) { p.Datos = strings.Repeat("ab", 32) }},
		{"olvida un final", "faltan_finales", 0, func(p *tipos.Propuesta) { p.Finales = p.Finales[1:] }},
		{"lista desordenada", "lista", 0, func(p *tipos.Propuesta) { p.Finales[0], p.Finales[1] = p.Finales[1], p.Finales[0] }},
		{"nombra lo que no existe", "sin_objeto", 0, func(p *tipos.Propuesta) { p.Finales = append(p.Finales, strings.Repeat("f", 64)) }},
		{"no le toca", "turno", 1, func(p *tipos.Propuesta) {}},
		{"otra red", "otra_red", 0, func(p *tipos.Propuesta) { p.Red = "0x" + strings.Repeat("1", 40) }},
		{"una época que no ha madurado", "pronto", 1, func(p *tipos.Propuesta) { p.Epoca = 1; p.Intento = 0 }},
	}
	for _, c := range casos {
		n, cod := firmas(b.propuestaFalsa(c.quien, 0, 0, c.cambiar))
		if n != 0 || cod[c.codigo] != 7 {
			t.Fatalf("%s: %d firmas, respuestas %v", c.nombre, n, cod)
		}
	}
	// Quien no es puesto no puede proponer.
	s := b.propuestaFalsa(0, 0, 0, func(*tipos.Propuesta) {})
	c, _ := sobre.B64.DecodeString(s.C)
	ajena, _ := sobre.CerrarBytes(nodos[0].K, tipos.TPropuesta, c)
	if n, cod := firmas(ajena); n != 0 || cod["puesto"] != 7 {
		t.Fatalf("%d %v", n, cod)
	}
	// Callados los dos, el tercero propone y se paga igual, con todos los recibos.
	b.hastaPagada(0, 80)
	if r := b.iguales(0); r.Recibos != 21 || len(r.Pagos) != 3 {
		t.Fatalf("recibos %d, pagos %d", r.Recibos, len(r.Pagos))
	}
}

// Dos puestos que dan acuse a todo, también a dos recibos distintos del mismo ordenador y turno.
func TestDosRecibosParaUnTurno(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(5)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	var buenos []tipos.Sobre
	for _, n := range nodos[2:] {
		buenos = append(buenos, n.Recibo(desde, 1))
		b.entregar(buenos[len(buenos)-1])
	}
	// 5 + 4: ninguno llega a seis.
	x, y := nodos[0].Recibo(desde, 1), nodos[0].Recibo(desde, 2)
	fx, fy := b.acuses(x, 0, 1, 2, 3, 4), b.acuses(y, 5, 6, 7, 8)
	if len(fx.Acuses) != 5 || len(fy.Acuses) != 4 {
		t.Fatalf("%d y %d", len(fx.Acuses), len(fy.Acuses))
	}
	// Los otros puestos ya no dan acuse al segundo.
	if f := b.acuses(y, 0, 1, 2, 3, 4); len(f.Acuses) != 0 {
		t.Fatalf("un puesto honrado ha dado acuse a dos recibos de la misma clave: %d", len(f.Acuses))
	}
	if n, e := b.post(0, "/v1/objetos", cuerpoSobre{y}, nil); n != 409 || e.Error != "repetido" {
		t.Fatalf("%d %v", n, e)
	}
	// Dos puestos tramposos firman también el otro: 7 acuses para x serían 5+2, y para y 4+2 = 6.
	o := b.r.Leer(y)
	for _, i := range []int{0, 1} {
		fy.Acuses = append(fy.Acuses, b.r.Acuse(i, tipos.TRecibo, o.ID, b.reloj.ahora().UnixMilli()))
	}
	for i := range b.as {
		b.post(i, "/v1/finales", fy, nil)
	}
	// 6 + 3 con el segundo nodo: solo vale el que llega a seis.
	p, q := nodos[1].Recibo(desde, 1), nodos[1].Recibo(desde, 3)
	fp := b.acuses(p, 0, 1, 2, 3, 4, 5)
	if fq := b.acuses(q, 6, 7, 8); len(fq.Acuses) != 3 {
		t.Fatal(len(fq.Acuses))
	}
	for i := range b.as {
		b.post(i, "/v1/finales", fp, nil)
	}
	b.sorteado(desde)
	b.confirmar(append(buenos, x, y, p, q)...)
	b.madurar(0)
	b.hastaPagada(0, 60)
	b.iguales(0)
	f := b.filas(0)
	if _, hay := f["r"+b.r.Leer(x).ID]; hay {
		t.Fatal("un recibo con cinco acuses no es final")
	}
	if l := f["r"+o.ID]; puntosFila(l) != fmt.Sprint(b.posibles(o)) {
		t.Fatalf("el que llegó a seis acuses cuenta una vez: %q", l)
	}
	if _, hay := f["r"+b.r.Leer(q).ID]; hay {
		t.Fatal("tres acuses no bastan")
	}
	if _, hay := f["r"+fp.ID]; !hay {
		t.Fatal("falta el recibo con seis acuses")
	}
}

func TestPlazosYRepetidos(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(1)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	n := nodos[0]
	r := n.Recibo(desde, 1)
	// Antes de que empiece el turno.
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{r}, nil); c != 409 || e.Error != "pronto" {
		t.Fatalf("%d %v", c, e)
	}
	// Justo al límite.
	b.reloj.en(g.LimiteRecibo(desde), 0)
	var x, y cuerpoAcuse
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{r}, &x); c != 200 {
		t.Fatalf("%d %v", c, e)
	}
	// Una milésima después.
	b.reloj.en(g.LimiteRecibo(desde), 1)
	if c, e := b.post(1, "/v1/objetos", cuerpoSobre{r}, nil); c != 409 || e.Error != "tarde" {
		t.Fatalf("%d %v", c, e)
	}
	// Repetir el envío da el mismo acuse, letra por letra, aunque ya sea tarde.
	b.reloj.mas(time.Hour)
	if c, _ := b.post(0, "/v1/objetos", cuerpoSobre{r}, &y); c != 200 || x != y {
		t.Fatalf("%d: %v y %v", c, x, y)
	}
	// Un alta para un turno que ya empezó, o que empieza en menos de un segundo.
	d := g.TurnoEn(b.reloj.ahora().Unix()) + 2
	b.reloj.en(g.InicioTurno(d)-1, 0)
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{n.Alta(d, 3)}, nil); c != 409 || e.Error != "tarde" {
		t.Fatalf("%d %v", c, e)
	}
	b.reloj.en(g.InicioTurno(d)-2, 999)
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{n.Alta(d, 3)}, nil); c != 200 {
		t.Fatalf("%d %v", c, e)
	}
	// Los trabajos ajenos no se enseñan hasta que acaba su plazo: nadie puede copiarlos a tiempo.
	t2 := d + 1
	b.reloj.en(g.InicioTurno(t2)+2, 0)
	s := n.Recibo(t2, 1)
	id := b.acuses(s, todos()...).ID
	if c, _ := b.get(0, "/v1/objetos/"+id); c != http.StatusTooEarly {
		t.Fatalf("se enseña un recibo antes de tiempo: %d", c)
	}
	b.reloj.en(g.LimiteRecibo(t2)+1, 0)
	if c, _ := b.get(0, "/v1/objetos/"+id); c != 200 {
		t.Fatal(c)
	}
}

func TestRecibosRechazadosEnLaPuerta(t *testing.T) {
	b := nuevoBanco(t)
	n := b.nodos(1)[0]
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde)+5, 0)
	casos := []struct {
		nombre string
		cambio func(c *tipos.Recibo)
	}{
		{"ejercicio equivocado", func(c *tipos.Recibo) {
			if c.Tareas[0].E = "ej-001"; b.r.Largo(n.Dir(), desde, 0, 0) < 0 {
				c.Tareas[0].E = "ej-002"
			}
		}},
		{"falta un intento", func(c *tipos.Recibo) { c.Tareas[0].R = c.Tareas[0].R[:1] }},
		{"demasiado largo", func(c *tipos.Recibo) { c.Tareas[0].R[0].F = make([]int32, 60) }},
		{"hueco repetido", func(c *tipos.Recibo) { c.Tareas[1] = c.Tareas[0] }},
		{"resumen en mayúsculas", func(c *tipos.Recibo) { c.Campana = strings.ToUpper(c.Campana) }},
	}
	for _, c := range casos {
		x := n.Trabajo(desde, 2, nil)
		c.cambio(&x)
		s := redfalsa.Cerrar(n.K, tipos.TRecibo, x)
		for i := range b.as {
			if k, e := b.post(i, "/v1/objetos", cuerpoSobre{s}, nil); k != 422 || e.Detalle == "" {
				t.Fatalf("%s: %d %v", c.nombre, k, e)
			}
		}
	}
	// Tras los rechazos, el recibo bueno sigue teniendo su sitio.
	if f := b.acuses(n.Recibo(desde, 2), todos()...); len(f.Acuses) != 9 {
		t.Fatal(len(f.Acuses))
	}
}

// Con menos cuentas del mínimo no cobra nadie, aunque su trabajo queda escrito. Esa semana tampoco cuenta para el divisor de la
// siguiente, que sí mira la anterior si se pagó: así, trabajar menos una semana no hace que cada punto valga más.
func TestPocosOrdenadores(t *testing.T) {
	b := nuevoBanco(t, func(o *redfalsa.Opciones, _ *banco) { o.Perfil.MetaFichas = 1 })
	nodos := b.nodos(2)
	tres := append(nodos, b.conAlta("tercero", 1))
	b.epoca(0, nodos)
	for i, turnos := range []uint64{3, 1} {
		desde, _ := b.r.Reglas.Turnos(uint32(i) + 1)
		for x := range turnos {
			b.turno(desde+x, tres, 1)
		}
	}
	b.madurar(0)
	b.hastaPagada(0, 60)
	if r := b.iguales(0); !r.Minimo() || r.Recibos != 14 || b.creadas().Cmp(big.NewInt(20)) != 0 {
		t.Fatalf("con dos ordenadores no cobra nadie, y su trabajo queda escrito: %+v; creadas %s", r, b.creadas())
	}
	b.madurar(2)
	b.hastaPagada(2, 200)
	uno, dos := b.iguales(1), b.iguales(2)
	if len(uno.Pagos) != 3 || len(dos.Pagos) != 3 || uno.Puntos <= dos.Puntos || uno.Divisor != uno.Puntos || dos.Divisor != uno.Puntos {
		t.Fatalf("puntos %d y %d, divisores %d y %d", uno.Puntos, dos.Puntos, uno.Divisor, dos.Divisor)
	}
}

func (b *banco) conAlta(nombre string, e uint32) *redfalsa.Nodo {
	b.t.Helper()
	desde, _ := b.r.Reglas.Turnos(e)
	x := b.r.Nodo(nombre)
	antes := b.reloj.ahora()
	if lim := time.Unix(b.r.Reglas.InicioTurno(desde)-10, 0); antes.After(lim) {
		b.t.Fatal("tarde para el alta")
	}
	if f := b.entregar(x.Alta(desde, 4)); len(f.Acuses) < 6 {
		b.t.Fatal("sin alta")
	}
	return x
}

// Seis claves robadas publican unas cuentas falsas. Los puestos honrados las frenan y luego pagan las buenas.
func TestInformeFalsoVetado(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.pasos(2, time.Second)
	b.madurar(0)
	ctx := context.Background()
	falso := cadena.Informe{Epoca: 0, U: big.NewInt(1e18), Uso: new(big.Int), Raiz: [32]byte{1}, Datos: [32]byte{2}}
	r, err := b.mem.ResumenInforme(ctx, falso)
	if err != nil {
		t.Fatal(err)
	}
	var f [9][]byte
	for i := range 6 {
		f[i], _ = cadena.FirmarResumen(b.r.Puestos[i], r)
	}
	if _, err := b.mem.Publicar(ctx, falso, f); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		b.pasos(1, time.Second)
		if v, _ := b.mem.Vetos(ctx, 0); v > 0 {
			break
		}
	}
	if v, _ := b.mem.Vetos(ctx, 0); v != 1 {
		t.Fatalf("vetos: %d", v)
	}
	if b.creadas().Sign() != 0 {
		t.Fatal("se han creado monedas con un informe falso")
	}
	b.hastaPagada(0, 80)
	if x := b.iguales(0); x.Recibos != 21 {
		t.Fatal(x.Recibos)
	}
	// Vetar unas cuentas buenas: ningún puesto honrado firma.
	e := b.proxima()
	b.epoca(e, nodos)
	b.madurar(e)
	for range 80 {
		b.pasos(1, time.Second)
		if p, _ := b.mem.Pendiente(ctx); p.Hay {
			for i := range b.as {
				if c, x := b.post(i, "/v1/vetos", cuerpoVeto{hex.EncodeToString(p.ID[:])}, nil); c != 409 || x.Error != "coincide" {
					t.Fatalf("puesto %d: %d %v", i+1, c, x)
				}
			}
			return
		}
	}
	t.Fatal("no se publicó la época siguiente")
}

// Tres claves robadas vetan unas cuentas buenas. Con las otras seis se vuelve a publicar.
func TestVetoInjusto(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	ctx := context.Background()
	vetado := false
	for range 100 {
		b.pasos(1, time.Second)
		p, _ := b.mem.Pendiente(ctx)
		if p.Hay && !vetado {
			r, _ := b.mem.ResumenVeto(ctx)
			var f [9][]byte
			for _, i := range []int{6, 7, 8} {
				f[i], _ = cadena.FirmarResumen(b.r.Puestos[i], r)
			}
			if _, err := b.mem.Vetar(ctx, f); err != nil {
				t.Fatal(err)
			}
			vetado = true
			continue
		}
		if p.Hay && vetado {
			if !p.Informe.Firme {
				t.Fatal("con nueve puestos de acuerdo, tras un veto se publica en firme: ya no se puede volver a vetar")
			}
			break
		}
	}
	b.hastaPagada(0, 60)
	b.iguales(0)
}

// Un ordenador y dos puestos esconden finales y los van enseñando de uno en uno para que nada se cierre.
func TestFinalesEscondidos(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(4)
	g := b.r.Reglas
	desde, hasta := g.Turnos(0)
	malo := nodos[3]
	var escondidos []tipos.Final
	b.conAcusesOcultos(true)
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		var l []tipos.Sobre
		for _, n := range nodos[:3] {
			l = append(l, n.Recibo(x, 1))
			b.entregar(l[len(l)-1])
		}
		escondidos = append(escondidos, b.acuses(malo.Recibo(x, 1), todos()...)) // no entrega la prueba
		b.sorteado(x)
		b.confirmar(l...)
	}
	b.madurar(0)
	b.pasos(3, time.Second)
	// Fuera de plazo ya nadie de fuera puede entregarlos.
	if c, e := b.post(0, "/v1/finales", escondidos[0], nil); c != 409 || e.Error != "tarde" {
		t.Fatalf("%d %v", c, e)
	}
	// Los suelta un puesto tramposo a unos cuantos, uno por vuelta.
	for i, f := range escondidos {
		for k := range 3 {
			b.as[(i+k)%9].GuardarFinal(context.Background(), f, false)
		}
		b.pasos(1, 2*time.Second)
	}
	b.hastaPagada(0, 60)
	b.iguales(0)
}

// conAcusesOcultos hace que ningún puesto enseñe sus acuses sueltos, como un programa que no los ofrece.
func (b *banco) conAcusesOcultos(si bool) {
	for i, a := range b.as {
		h := a.Rutas()
		k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if si && r.URL.Path == "/v1/acuses" {
				w.WriteHeader(404)
				return
			}
			h.ServeHTTP(w, r)
		}))
		b.mano[i].Store(&k)
	}
}

// Un ordenador que se apaga antes de entregar sus pruebas no pierde su trabajo.
func TestPruebasSinEntregar(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	var ids []string
	var l []tipos.Sobre
	for _, n := range nodos {
		s := n.Recibo(desde, 1)
		ids, l = append(ids, b.acuses(s, 0, 2, 3, 5, 6, 8).ID), append(l, s) // seis justos y sin avisar a nadie
	}
	b.sorteado(desde)
	b.confirmar(l...)
	b.madurar(0)
	b.hastaPagada(0, 60)
	b.iguales(0)
	f := b.filas(0)
	for _, id := range ids {
		if puntosFila(f["r"+id]) == "0" || f["r"+id] == "" {
			t.Fatalf("falta %s", id)
		}
	}
}

// Relojes hasta 2 segundos adelantados o atrasados: el trabajo entregado con normalidad cuenta igual.
func TestRelojesDistintos(t *testing.T) {
	b := nuevoBanco(t)
	for i, d := range []time.Duration{0, 1500, -1500, 2000, -2000, 700, -700, 1000, -1000} {
		b.desfase[i] = d * time.Millisecond
	}
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	if r := b.iguales(0); r.Recibos != 21 || len(r.Pagos) != 3 {
		t.Fatalf("recibos %d pagos %d", r.Recibos, len(r.Pagos))
	}
}

// Todos los puestos se cierran y se abren en cualquier punto del recorrido. Nada se pierde ni se repite.
func TestReinicioEnCualquierPunto(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	reiniciar := func(l ...int) {
		if len(l) == 0 {
			l = todos()
		}
		for _, i := range l {
			b.cerrar(i)
			b.abrir(i)
		}
	}
	g := b.r.Reglas
	desde, hasta := g.Turnos(0)
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		var s []tipos.Sobre
		for _, n := range nodos {
			s = append(s, n.Recibo(x, 1))
		}
		a := b.acuses(s[0], todos()...)
		reiniciar()
		// Tras el reinicio, el mismo recibo da el mismo acuse y otro distinto se rechaza.
		if a2 := b.acuses(s[0], todos()...); fmt.Sprint(a) != fmt.Sprint(a2) {
			t.Fatal("el acuse ha cambiado tras reiniciar")
		}
		if f := b.acuses(nodos[0].Recibo(x, 2), todos()...); len(f.Acuses) != 0 {
			t.Fatal("tras reiniciar se da acuse a otro recibo de la misma clave")
		}
		for _, y := range s {
			b.entregar(y)
		}
		b.sorteado(x)
		b.confirmar(s...)
	}
	reiniciar()
	b.madurar(0)
	ctx := context.Background()
	fases := map[string]bool{}
	for k := range 120 {
		b.pasos(1, time.Second)
		p, _ := b.mem.Pendiente(ctx)
		e, _ := b.mem.ProximaEpoca(ctx)
		fase := fmt.Sprint(p.Hay, e)
		if !fases[fase] || k%7 == 3 {
			fases[fase] = true
			reiniciar() // recién publicado, recién pagado, a medio cobrar…
		}
		if e == 1 && k > 60 {
			break
		}
	}
	r := b.iguales(0)
	if r.Recibos != 21 {
		t.Fatal(r.Recibos)
	}
	b.cobrado(r)
	m, _ := b.mem.Moneda(ctx)
	if m.Creadas.Cmp(new(big.Int).Mul(r.Unidades, big.NewInt(20))) != 0 {
		t.Fatal("se ha creado de más o de menos")
	}
	if m.Caja.Sign() != 0 {
		t.Fatalf("quedan %s sin entregar", m.Caja)
	}
}

func TestMensajeVenenoso(t *testing.T) {
	b := nuevoBanco(t)
	n := b.nodos(1)[0]
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde)+5, 0)
	veneno, bueno := n.Recibo(desde, 1), b.r.Nodo("otro").Recibo(desde, 1)
	id := b.r.Leer(veneno).ID
	b.as[0].cuar.trampa = func(h string) {
		if h == id {
			var m map[string]int
			m["x"] = 1 // fallo del programa provocado
		}
	}
	for i, esperado := range []struct {
		n int
		c string
	}{{500, "fallo"}, {500, "fallo"}, {422, "apartado"}, {422, "apartado"}} {
		if c, e := b.post(0, "/v1/objetos", cuerpoSobre{veneno}, nil); c != esperado.n || e.Error != esperado.c {
			t.Fatalf("intento %d: %d %v", i, c, e)
		}
	}
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{bueno}, nil); c != 200 {
		t.Fatalf("los demás mensajes deben seguir: %d %v", c, e)
	}
	b.cerrar(0)
	b.abrir(0)
	if c, e := b.post(0, "/v1/objetos", cuerpoSobre{veneno}, nil); c != 422 || e.Error != "apartado" {
		t.Fatalf("sigue apartado tras reiniciar: %d %v", c, e)
	}
	// Muerte súbita: la marca se queda en el disco. A la segunda, se aparta.
	otro := b.r.Leer(b.r.Nodo("tercero").Recibo(desde, 1)).ID
	for i := range 2 {
		marca := filepath.Join(b.as[0].c.Datos, "en-curso", otro)
		if err := os.WriteFile(marca, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		b.cerrar(0)
		b.abrir(0)
		if b.as[0].cuar.apartado(otro) != (i == 1) {
			t.Fatalf("vuelta %d", i)
		}
		if _, err := os.Stat(marca); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("la marca debe borrarse")
		}
	}
	if b.as[0].Estado().Apartados != 2 {
		t.Fatal(b.as[0].Estado().Apartados)
	}
}

func TestLimitesDeEntrada(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i == 0 {
				l := LimitesNormales(perfilNormal())
				l.MinLibre, l.PorIP, l.EnVuelo, l.Espera = 0, 0, 20<<20, 50*time.Millisecond
				c.Limites = &l
			}
		}
	})
	mandar := func(cuerpo []byte, gz bool) (int, string) {
		r, _ := http.NewRequest("POST", b.srv[0].URL+"/v1/objetos", bytes.NewReader(cuerpo))
		if gz {
			r.Header.Set("Content-Encoding", "gzip")
		}
		x, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer x.Body.Close()
		var e cuerpoError
		json.NewDecoder(x.Body).Decode(&e)
		return x.StatusCode, e.Error
	}
	var bomba bytes.Buffer
	z := gzip.NewWriter(&bomba)
	z.Write([]byte(`{"sobre":{"t":"recibo","c":"`))
	z.Write(bytes.Repeat([]byte("A"), 60<<20))
	z.Close()
	if c, e := mandar(bomba.Bytes(), true); c != 413 {
		t.Fatalf("bomba comprimida: %d %s", c, e)
	}
	for nombre, x := range map[string][]byte{"vacío": nil, "no es JSON": []byte("hola"), "a medias": []byte(`{"sobre":{"t":"recibo"`), "otro tipo": []byte(`{"sobre":{"t":"hola","c":"","f":""}}`), "lista": []byte(`[]`)} {
		if c, e := mandar(x, false); c < 400 || c > 499 || e == "" {
			t.Fatalf("%s: %d %s", nombre, c, e)
		}
	}
	if c, e := mandar([]byte("no es gzip"), true); c != 400 || e != "gzip" {
		t.Fatalf("%d %s", c, e)
	}
	if n := b.as[0].entrada.Ocupado(); n != 0 { // sin sitio libre: TestDoceLentosNoCierranElPuesto
		t.Fatalf("se han quedado %d bytes sin soltar", n)
	}
	// Rutas y métodos que no existen contestan en claro.
	if c, d := b.get(0, "/v1/nada"); c != 404 || !bytes.Contains(d, []byte("detalle")) {
		t.Fatalf("%d %s", c, d)
	}
	if c, d := b.get(0, "/v1/propuestas"); c != 405 || !bytes.Contains(d, []byte("detalle")) {
		t.Fatalf("%d %s", c, d)
	}
}

func TestPorIP(t *testing.T) {
	r := &reloj{}
	r.en(1_800_000_000, 0)
	l := nuevoPorIP(1, 5, r.ahora)
	pide := func(ip string) bool { return l.deja(&http.Request{RemoteAddr: ip}) }
	for i := range 6 {
		if pide("8.8.8.8:1") != (i < 5) {
			t.Fatal(i)
		}
	}
	if !pide("8.8.4.4:1") || !pide("127.0.0.1:9") || !pide("[2001:4860::1]:9") {
		t.Fatal("cada uno tiene su límite")
	}
	r.mas(3 * time.Second)
	if !pide("8.8.8.8:1") {
		t.Fatal("con el tiempo se recupera")
	}
}

// Sin azar público o sin cadena no se paga nada, pero se siguen dando acuses. Al volver, todo se cierra solo.
func TestSinAzarNiCadena(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, hasta := g.Turnos(0)
	b.azar.caida.Store(true)
	b.mem.PonerFallo(errors.New("sin conexión (simulado)"))
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		var l []tipos.Sobre
		for _, n := range nodos {
			l = append(l, n.Recibo(x, 1))
			if f := b.entregar(l[len(l)-1]); len(f.Acuses) != 9 {
				t.Fatalf("sin azar en los puestos se guarda igual: %d", len(f.Acuses))
			}
		}
		b.sorteado(x)
		b.confirmar(l...)
	}
	b.madurar(0)
	b.pasos(6, 2*time.Second)
	b.mem.PonerFallo(nil)
	b.pasos(6, 2*time.Second)
	if p, _ := b.mem.Pendiente(context.Background()); p.Hay || b.creadas().Sign() != 0 {
		t.Fatal("sin azar no se puede publicar nada")
	}
	b.azar.caida.Store(false)
	b.hastaPagada(0, 60)
	if r := b.iguales(0); r.Recibos != 21 {
		t.Fatal(r.Recibos)
	}
}

func TestVales(t *testing.T) {
	b := nuevoBanco(t, func(o *redfalsa.Opciones, _ *banco) { o.Fin = 0 }) // moneda normal: 30 % destruido, 70 % para quien contestó
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	ctx := context.Background()
	paga := nodos[0]
	saldo, _ := b.mem.Saldo(ctx, paga.DirCuenta())
	// Recarga una moneda: 2.000 fichas.
	una := big.NewInt(1e18)
	if saldo.Cmp(una) < 0 {
		t.Fatal("no hay saldo para la prueba")
	}
	recargar := func(n byte) {
		var num [32]byte
		num[0] = n
		ahora := b.reloj.ahora().Unix()
		caja := b.mem.Direccion("Caja")
		res, err := cadena.ResumenDeAutorizacion(b.r.Red.CadenaID, b.mem.Direccion("Moneda"), "ENSAYO SIN VALOR", cadena.Autorizacion{De: paga.DirCuenta(), A: caja, Valor: una, Desde: ahora - 10, Hasta: ahora + 1000, Numero: num})
		if err != nil {
			t.Fatal(err)
		}
		fir, _ := cadena.FirmarResumen(paga.Cuenta, res)
		if _, err := b.mem.TransferirConFirma(ctx, paga.DirCuenta(), caja, una, ahora-10, ahora+1000, num, fir); err != nil {
			t.Fatal(err)
		}
	}
	recargar(1)
	e := b.proxima() // en una época entera para que haya también trabajo
	desde, _ := b.r.Reglas.Turnos(e)
	vale := func(k *redfalsa.Nodo, turno uint64, p int, fichas int64) tipos.Sobre {
		return redfalsa.Cerrar(k.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: b.r.Red.Contratos.Liquidador, Turno: turno, Cuenta: sobre.Dir(k.DirCuenta()), Nodo: sobre.Dir(nodos[1].Dir()), Pregunta: fmt.Sprintf("%064x", p), Fichas: fichas})
	}
	for _, n := range nodos {
		b.entregar(n.Alta(desde, 4))
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	for i, f := range []int64{1000, 500} {
		if x := b.entregar(vale(paga, desde, 1+i, f)); len(x.Acuses) != 9 {
			t.Fatalf("%d acuses", len(x.Acuses))
		}
	}
	for _, c := range []struct {
		s      tipos.Sobre
		n      int
		codigo string
	}{
		{vale(paga, desde, 3, 501), 402, "sin_saldo"},   // gastar dos veces lo mismo
		{vale(nodos[2], desde, 4, 1), 402, "sin_saldo"}, // sin recargar no se paga
		{vale(paga, desde, 5, 1025), 422, "fichas"},     // ninguna respuesta es tan larga
		{vale(paga, desde+3, 6, 10), 409, "pronto"},     // una pregunta del futuro
		{vale(paga, desde-9, 7, 10), 409, "tarde"},      // o de hace mucho
		{vale(paga, desde, 1, 999), 409, "repetido"},    // otra cantidad para la misma pregunta
	} {
		if n, x := b.post(0, "/v1/objetos", cuerpoSobre{c.s}, nil); n != c.n || x.Error != c.codigo {
			t.Fatalf("esperaba %d %s: %d %v", c.n, c.codigo, n, x)
		}
	}
	b.epoca(e, nodos)
	b.alDia(e)
	b.madurar(e)
	b.pasos(1, 0)
	// Quien propone no puede inventarse lo recargado, ni olvidarse de una cuenta.
	k := b.as[0].intento(e, b.reloj.ahora().Unix())
	quien := proponente(e, k)
	for nombre, cambiar := range map[string]func(p *tipos.Propuesta){
		"menos de lo que vieron": func(p *tipos.Propuesta) { p.Cargados[0].Cargado = "5" },
		"más de lo que hay":      func(p *tipos.Propuesta) { p.Cargados[0].Cargado += "0" },
		"ninguna cuenta":         func(p *tipos.Propuesta) { p.Cargados = nil },
		"una cuenta de más": func(p *tipos.Propuesta) {
			p.Cargados = append(p.Cargados, tipos.Cargado{Cuenta: "0x" + strings.Repeat("f", 40), Cargado: "0"})
		},
	} {
		s := b.propuestaFalsa(quien, e, k, cambiar)
		if n, x := b.post((quien+1)%9, "/v1/propuestas", cuerpoSobre{s}, nil); n != 409 || x.Error != "cargados" {
			t.Fatalf("%s: %d %v", nombre, n, x)
		}
	}
	recargar(2) // una recarga justo cuando se cierran las cuentas no impide que coincidan
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	gastado := new(big.Int).Mul(big.NewInt(1500), libro.WeiPorFicha)
	if r.Uso.Cmp(gastado) != 0 {
		t.Fatalf("uso %s", r.Uso)
	}
	pagado := new(big.Int)
	for _, p := range r.Pagos {
		if p.Cuenta == nodos[1].DirCuenta() {
			pagado = p.Uso
		}
	}
	if pagado.Cmp(big.NewInt(525e15)) != 0 {
		t.Fatalf("quien contestó recibe el 70 %%: %s", pagado)
	}
	for i := range b.as {
		if u := b.as[i].alm.usadoAntes(paga.DirCuenta(), 1<<31); u.Cmp(gastado) != 0 {
			t.Fatalf("puesto %d: gastado %s", i+1, u)
		}
	}
	// Quedan 500 de la primera recarga y 2.000 de la segunda. «red comprobar» llega a lo mismo.
	t2 := b.r.Reglas.TurnoEn(b.reloj.ahora().Unix())
	for i, f := range []int64{1024, 1024} {
		if c, x := b.post(0, "/v1/objetos", cuerpoSobre{vale(paga, t2, 20+i, f)}, nil); c != 200 {
			t.Fatalf("%d %v", c, x)
		}
	}
	if c, x := b.post(0, "/v1/objetos", cuerpoSobre{vale(paga, t2, 30, 453)}, nil); c != 402 {
		t.Fatalf("%d %v", c, x)
	}
	if c, x := b.post(0, "/v1/objetos", cuerpoSobre{vale(paga, t2, 30, 452)}, nil); c != 200 {
		t.Fatalf("%d %v", c, x)
	}
	if v, err := b.comprobador().Epoca(ctx, e); err != nil || !v.Coincide {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestPresente(t *testing.T) {
	b := nuevoBanco(t)
	dia := b.r.Red.Perfil.Dia
	b.reloj.en(b.r.Reglas.InicioEpoca(0), 0)
	b.pasos(1, time.Second)
	b.reloj.mas(time.Duration((silencioMax+1)*dia) * time.Second)
	b.pasos(3, time.Duration(dia)*time.Second)
	l, _ := b.mem.Asientos(context.Background())
	for i, x := range l {
		if b.reloj.ahora().Unix()-x.Vivo > 5*dia {
			t.Fatalf("la silla %d lleva callada %d DIA", i, (b.reloj.ahora().Unix()-x.Vivo)/dia)
		}
	}
}

// Borrar lo antiguo no estropea las cuentas siguientes ni lo que se enseña.
func TestLimpieza(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Tiempos.Retener = 5 }
	})
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	b.madurar(1)
	b.hastaPagada(1, 60)
	ids, _ := b.as[0].alm.lista(bFinales, 0, 0, 1000)
	if len(ids) == 0 {
		t.Fatal("la época 0 no debería estar borrada aún")
	}
	b.reloj.mas(time.Duration(6*b.r.Red.Perfil.Dia) * time.Second) // el plazo cuenta desde que se pagó
	b.pasos(3, 10*time.Second)
	a := b.as[0]
	for e := range uint32(2) {
		if s, _, _ := a.alm.epoca(e); !s.Borrada || s.Puntos == 0 {
			t.Fatalf("%+v", s)
		}
	}
	quedan, _ := a.alm.lista(bFinales, 0, 0, 1000)
	for _, id := range quedan {
		if g, err := a.alm.registro(id); err != nil || g.O.Tipo != tipos.TNodo {
			t.Fatal("solo deben quedar las altas")
		}
	}
	if len(quedan) != 3 {
		t.Fatalf("quedan %d altas", len(quedan))
	}
	if c, _ := b.get(0, "/v1/epocas/0/resumen"); c != 200 {
		t.Fatal("el resumen se conserva siempre")
	}
	if c, _ := b.get(0, "/v1/epocas/0/paquete"); c != http.StatusGone {
		t.Fatal(c)
	}
	// La siguiente época se cierra con normalidad.
	e := b.proxima()
	b.epoca(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 300)
	b.iguales(e)
}

// Un puesto con el disco vacío recupera de los demás todo lo que necesita para seguir firmando.
func TestPuestoNuevoDesdeCero(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.cerrar(4)
	if err := os.RemoveAll(b.as[4].c.Datos); err != nil {
		t.Fatal(err)
	}
	b.abrir(4)
	b.epoca(1, nodos)
	for _, i := range []int{0, 1, 2} {
		b.apagado[i].Store(true) // hacen falta los seis que quedan, también el nuevo
	}
	b.madurar(0)
	b.hastaPagada(0, 90)
	b.madurar(1)
	b.hastaPagada(1, 90)
	b.iguales(0)
	b.iguales(1)
}

func ordenadas(m map[string]string) []string {
	var l []string
	for k := range m {
		l = append(l, k)
	}
	slices.Sort(l)
	return l
}

var _ = []any{azar.Ronda, common.Address{}, libro.Bien, ordenadas}

//go:build pruebas

package puerta

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

var media = new(big.Int).Set(reserva) // 0,512 monedas: lo que hace falta para una pregunta pagada

func veces(n int64) *big.Int { return new(big.Int).Mul(media, big.NewInt(n)) }

func paga(k *ecdsa.PrivateKey, red string, q enlace.Pregunta) enlace.Pregunta {
	f, err := sobre.FirmarTexto(k, enlace.TextoPaga(red, q.ID, q.Nodo))
	if err != nil {
		panic(err)
	}
	q.Paga = &enlace.Paga{Cuenta: falsos.Dir(k), Firma: f}
	return q
}

// cortos acorta los plazos de los vales para no esperar minutos.
func cortos(c *Config) {
	l := LimitesNormales(c.Red.Perfil)
	l.Arranque, l.EsperaVale, l.Castigo, l.CreditoFresco = 200*time.Millisecond, 1500*time.Millisecond, 20*time.Second, 1500*time.Millisecond
	c.Limites = &l
}

// equipo es quien contesta: recoge preguntas de una en una y las termina cuando se le dice.
type equipo struct {
	x  *prueba
	ms int64
}

// recoge espera la siguiente pregunta. "" si no hay ninguna en un rato corto.
func (e *equipo) recoge() string { e.x.t.Helper(); return e.pide(1, 0) }

func (e *equipo) pide(libres, pagadas int) string {
	e.x.t.Helper()
	ctx, fin := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer fin()
	e.ms++ // dos sondeos en la misma milésima serían el mismo mensaje
	s, _ := sobre.Cerrar(e.x.red.Contestador, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: e.x.red.Red.Contratos.Liquidador, Puerta: e.x.nombre(), Ms: e.x.red.Reloj.Ahora().UnixMilli() + e.ms, Libres: libres, Pagadas: pagadas})
	var r enlace.RespuestaSondeo
	if _, err := enlace.Pedir(ctx, e.x.c, "POST", e.x.s.URL+"/v1/sondeo", enlace.ConSobre{Sobre: s}, &r, 1<<20); err != nil || r.Pregunta == nil {
		for e.x.p.sondeos.Load() > 0 { // que la puerta se entere de que ya no hay nadie esperando
			time.Sleep(5 * time.Millisecond)
		}
		return ""
	}
	e.x.p.correo.mu.Lock()
	defer e.x.p.correo.mu.Unlock()
	if q := e.x.p.correo.preguntas[cual{r.Pregunta.ID, falsos.Dir(e.x.red.Contestador)}]; q == nil || r.Pagada != (q.paga != "") {
		e.x.t.Errorf("la puerta dice que está pagada: %v, y no es así", r.Pagada)
	}
	return r.Pregunta.ID
}

func (e *equipo) acaba(id string, vacia bool) {
	e.x.t.Helper()
	sal := strings.Repeat("ab", 16)
	ts := []enlace.TrozoCifrado{{Ct: "AAAA"}, {Ct: "BBBB", Fin: true, Vacia: vacia}}
	if err := e.x.pedir("POST", "/v1/preguntas/"+id+"/trozos", enlace.ConSobre{Sobre: e.x.trozos(id, sal, 0, ts...)}, nil); err != nil {
		e.x.t.Fatal(err)
	}
}

// leer hace de persona que recibe la respuesta entera.
func (x *prueba) leer(id string) {
	x.t.Helper()
	ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	ev, err := x.flujo(ctx, id, 0)
	if err != nil {
		x.t.Fatal(err)
	}
	for range ev {
	}
}

func (x *prueba) enviar(q enlace.Pregunta) string {
	return codigo(x.pedir("POST", "/v1/preguntas", q, nil))
}

func (x *prueba) vale(k *ecdsa.PrivateKey, id string, fichas int64) tipos.Sobre {
	s, err := sobre.Cerrar(k, tipos.TVale, tipos.Vale{V: 1, Red: x.red.Red.Contratos.Liquidador, Turno: x.p.turno(), Cuenta: falsos.Dir(k), Nodo: falsos.Dir(x.red.Contestador), Pregunta: id, Fichas: fichas})
	if err != nil {
		x.t.Fatal(err)
	}
	return s
}

func (x *prueba) conEquipo() *equipo {
	e := &equipo{x: x}
	if id := e.recoge(); id != "" { // se presenta: la puerta ya sabe que está en línea
		x.t.Fatal("había una pregunta")
	}
	return e
}

func TestPagadaPasaAntes(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	e := x.conEquipo()
	var gratis, pagadas []string
	pon := func(k *ecdsa.PrivateKey) {
		q, _ := x.pregunta("hola")
		if k == nil {
			gratis = append(gratis, q.ID)
		} else {
			q = paga(k, red.Red.Contratos.Liquidador, q)
			pagadas = append(pagadas, q.ID)
		}
		if c := x.enviar(q); c != "" {
			t.Fatal(c)
		}
	}
	for range 3 {
		pon(nil) // esperaban desde antes
	}
	for range 3 {
		k := falsos.Clave()
		red.Recargar(falsos.Dir(k), veces(2))
		pon(k)
		pon(k)
	}
	// El lugar que se anuncia es el de verdad.
	var r struct{ Puesto int }
	q, _ := x.pregunta("otra gratis")
	if err := x.pedir("POST", "/v1/preguntas", q, &r); err != nil || r.Puesto != 10 {
		t.Fatal(err, r)
	}
	gratis = append(gratis, q.ID)
	var salen []string
	for id := e.recoge(); id != ""; id = e.recoge() {
		e.acaba(id, true)
		salen = append(salen, id)
	}
	// Tres pagadas seguidas y una sin pagar; al acabarse las pagadas, las demás por orden.
	quiero := []string{pagadas[0], pagadas[1], pagadas[2], gratis[0], pagadas[3], pagadas[4], pagadas[5], gratis[1], gratis[2], gratis[3]}
	if !slices.Equal(salen, quiero) {
		t.Fatalf("orden:\n%v\nse esperaba\n%v", salen, quiero)
	}
	// Tres pagadas cuando no espera nadie no se adelantan a nadie: la cuarta va antes que una sin pagar.
	for range 3 {
		k := falsos.Clave()
		red.Recargar(falsos.Dir(k), veces(2))
		pon(k)
		if id := e.recoge(); id != pagadas[len(pagadas)-1] {
			t.Fatal(id)
		}
		e.acaba(pagadas[len(pagadas)-1], true)
	}
	k := falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(2))
	pon(nil)
	pon(k)
	if id := e.recoge(); id != pagadas[len(pagadas)-1] {
		t.Error("las pagadas de antes, sin nadie esperando, hacen esperar a la de ahora")
	}
}

// Al equipo que está contestando y le cabe una pagada se le da en cuanto llega, y ninguna otra. Una que no llegó a recibir sale la primera de las suyas, pero no antes
// que una pagada.
func TestPagadaAunqueEsteContestando(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	e := x.conEquipo()
	k := falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(9))
	pon := func(k *ecdsa.PrivateKey) string {
		t.Helper()
		q, _ := x.pregunta("hola")
		if k != nil {
			q = paga(k, red.Red.Contratos.Liquidador, q)
		}
		if c := x.enviar(q); c != "" {
			t.Fatal(c)
		}
		return q.ID
	}
	uno, dos := pon(nil), pon(nil)
	if id := e.pide(0, 1); id != "" {
		t.Fatal("solo le cabe una pagada, y le da otra")
	}
	hecho := make(chan string, 1)
	go func() { hecho <- e.pide(0, 1) }() // ya está esperando cuando llega
	time.Sleep(100 * time.Millisecond)
	p1 := pon(k)
	if id := <-hecho; id != p1 {
		t.Fatalf("le da %q", id)
	}
	e.acaba(p1, true)
	p2 := pon(k)
	if id := e.pide(0, 0); id != "" {
		t.Fatal("no le cabe nada, y le da una")
	}
	// Una sin pagar que se perdió por el camino.
	c := x.p.correo
	c.mu.Lock()
	b := c.buzon(falsos.Dir(red.Contestador))
	for _, q := range b.cola {
		if q.id == dos {
			c.sacar(q)
			q.situacion = entregada
			c.devuelve(q)
			break
		}
	}
	c.mu.Unlock()
	for i, quiero := range []string{p2, dos, uno, ""} {
		if id := e.recoge(); id != quiero {
			t.Fatalf("la %d es %q", i, id)
		} else if id != "" {
			e.acaba(id, true)
		}
	}
}

func TestPagarSinTrampas(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	x.conEquipo()
	liq := red.Red.Contratos.Liquidador
	k, otra := falsos.Clave(), falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(9))
	nueva := func() enlace.Pregunta { q, _ := x.pregunta("hola"); return q }

	q := paga(k, liq, nueva())
	q.Paga.Cuenta = falsos.Dir(otra)
	if c := x.enviar(q); c != enlace.FirmaPaga {
		t.Fatal("la firma es de otra cuenta:", c)
	}
	// La misma pregunta, sin pagar, entra enseguida: nadie se queda sin respuesta por no poder pagar.
	q.Paga = nil
	if c := x.enviar(q); c != "" {
		t.Fatal(c)
	}
	buena := paga(k, liq, nueva())
	for nombre, cambiar := range map[string]func(q *enlace.Pregunta){
		"firma de otra pregunta": func(q *enlace.Pregunta) { q.ID = nueva().ID },
		"firma vacía":            func(q *enlace.Pregunta) { q.Paga = &enlace.Paga{Cuenta: falsos.Dir(k)} },
		"firma de otra red":      func(q *enlace.Pregunta) { *q = paga(k, falsos.Dir(otra), nueva()) },
		"para otro equipo": func(q *enlace.Pregunta) {
			f, _ := sobre.FirmarTexto(k, enlace.TextoPaga(liq, q.ID, falsos.Dir(otra)))
			q.Paga = &enlace.Paga{Cuenta: falsos.Dir(k), Firma: f}
		},
	} {
		q := buena
		cambiar(&q)
		if c := x.enviar(q); c != enlace.FirmaPaga {
			t.Errorf("%s: %q", nombre, c)
		}
	}
	// Sin crédito, o con una milésima menos de lo que puede costar una respuesta entera.
	pobre := falsos.Clave()
	red.Recargar(falsos.Dir(pobre), new(big.Int).Sub(media, big.NewInt(1)))
	for _, y := range []*ecdsa.PrivateKey{otra, pobre} {
		if c := x.enviar(paga(y, liq, nueva())); c != enlace.SinCredito {
			t.Fatal(c)
		}
	}
	// Con lo justo cabe una; la segunda a la vez ya no, aunque la primera no haya terminado.
	justa := falsos.Clave()
	red.Recargar(falsos.Dir(justa), media)
	if c := x.enviar(paga(justa, liq, nueva())); c != "" {
		t.Fatal(c)
	}
	if c := x.enviar(paga(justa, liq, nueva())); c != enlace.SinCredito {
		t.Fatal(c)
	}
	// Como mucho dos sin terminar, también si llegan todas a la vez.
	var g sync.WaitGroup
	var mu sync.Mutex
	r := map[string]int{}
	for range 8 {
		q := paga(k, liq, nueva())
		g.Go(func() {
			c := x.enviar(q)
			mu.Lock()
			r[c]++
			mu.Unlock()
		})
	}
	g.Wait()
	if r[""] != 2 || r[enlace.Debe] != 6 {
		t.Fatalf("a la vez: %v", r)
	}
}

// Ni tres puestos que digan cero ni tres que digan una fortuna cambian el crédito; con menos de seis no se sabe.
func TestCreditoConPuestosMentirosos(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	x.conEquipo()
	k := falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(3))
	credito := func(cuenta string) string {
		var v struct {
			Credito   *string `json:"credito"`
			Pendiente int     `json:"pendiente_fichas"`
		}
		if err := x.pedir("GET", "/v1/cuentas/"+cuenta, nil, &v); err != nil || v.Pendiente != 7 {
			t.Fatal(err, v)
		}
		if v.Credito == nil {
			return "no se sabe"
		}
		return *v.Credito
	}
	if c := credito(falsos.Dir(k)); c != veces(3).String() {
		t.Fatal(c)
	}
	cero, mucho := "0", "999999999999999999999999"
	for i := range 3 {
		red.Puestos[i].DiceCredito.Store(&cero)
	}
	time.Sleep(200 * time.Millisecond) // lo leído hace un momento ya no sirve
	if c := credito(falsos.Dir(k)); c != veces(3).String() {
		t.Fatal("tres puestos que dicen cero:", c)
	}
	for i := range 3 {
		red.Puestos[i].DiceCredito.Store(&mucho)
	}
	pobre := falsos.Clave()
	if c := credito(falsos.Dir(pobre)); c != "0" {
		t.Fatal("tres puestos que dicen una fortuna:", c)
	}
	q, _ := x.pregunta("hola")
	if c := x.enviar(paga(pobre, red.Red.Contratos.Liquidador, q)); c != enlace.SinCredito {
		t.Fatal(c)
	}
	for i := range 4 {
		red.Puestos[i].Apagado.Store(true)
	}
	if c := credito(falsos.Dir(falsos.Clave())); c != "no se sabe" {
		t.Fatal("con cinco puestos no se puede saber:", c)
	}
}

// Quien no firma el vale no puede volver a pagar; preguntar sin pagar sigue igual. Al llegar el vale, aunque
// sea por otra puerta, se arregla solo.
func TestQuienNoFirmaElVale(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	y := montar(t, red, cortos) // otra puerta de la misma red
	e := x.conEquipo()
	liq := red.Red.Contratos.Liquidador
	k := falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(9))
	una := func(leer, vacia bool) string {
		t.Helper()
		q, _ := x.pregunta("hola")
		if c := x.enviar(paga(k, liq, q)); c != "" {
			t.Fatal(c)
		}
		if id := e.recoge(); id != q.ID {
			t.Fatalf("recoge %q", id)
		}
		e.acaba(q.ID, vacia)
		if leer {
			x.leer(q.ID)
		}
		return q.ID
	}
	probar := func() string { q, _ := x.pregunta("otra"); return x.enviar(paga(k, liq, q)) }
	plazo := x.p.l.EsperaVale + 1500*time.Millisecond

	debe := una(true, false)
	time.Sleep(plazo)
	if c := probar(); c != enlace.Debe {
		t.Fatal("sin vale no se vuelve a pagar:", c)
	}
	q, _ := x.pregunta("sin pagar")
	if c := x.enviar(q); c != "" {
		t.Fatal("sin pagar se pregunta igual:", c)
	}
	if id := e.recoge(); id != q.ID {
		t.Fatal(id)
	}
	e.acaba(q.ID, false)
	// El vale entra por la otra puerta.
	var r enlace.RespuestaObjeto
	if err := y.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: y.vale(k, debe, 10)}, &r); err != nil || len(r.Acuses) < 6 {
		t.Fatal(err, len(r.Acuses), r.Rechazos)
	}
	time.Sleep(5100 * time.Millisecond) // a los puestos se les vuelve a preguntar cada 5 s como mucho
	if id := una(true, true); id == "" {
		t.Fatal("con el vale en los puestos ya se puede pagar")
	}
	// Una respuesta vacía no se debe: el equipo falló antes de escribir nada.
	time.Sleep(plazo)
	// Dos respuestas que no se llegaron a leer se perdonan; la tercera ya no.
	for range sinLeerPorHora {
		una(false, false)
		time.Sleep(plazo)
	}
	una(false, false)
	time.Sleep(plazo)
	if c := probar(); c != enlace.Debe {
		t.Fatal("pedir sin leer una y otra vez no sale gratis:", c)
	}
}

// El vale que pasa por esta puerta salda la deuda al momento y el crédito baja.
func TestValePorEstaPuerta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, cortos)
	e := x.conEquipo()
	k := falsos.Clave()
	cuenta := falsos.Dir(k)
	red.Recargar(cuenta, veces(2))
	q, _ := x.pregunta("hola")
	if c := x.enviar(paga(k, red.Red.Contratos.Liquidador, q)); c != "" {
		t.Fatal(c)
	}
	e.acaba(e.recoge(), false)
	x.leer(q.ID)
	entregar := func(s tipos.Sobre) enlace.RespuestaObjeto {
		var r enlace.RespuestaObjeto
		if err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: s}, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Un vale por más fichas de las que puede tener una respuesta no lo acepta nadie.
	if r := entregar(x.vale(k, q.ID, tipos.MaxFichas+1)); len(r.Acuses) != 0 {
		t.Fatalf("%d acuses", len(r.Acuses))
	}
	v := x.vale(k, q.ID, 1000)
	if r := entregar(v); len(r.Acuses) < 6 {
		t.Fatal(r.Rechazos)
	}
	if r := entregar(v); len(r.Acuses) < 6 {
		t.Fatal("repetir un vale no hace daño:", r.Rechazos)
	}
	if r := entregar(x.vale(k, q.ID, 1)); len(r.Acuses) != 0 {
		t.Fatal("la misma pregunta no admite otro vale distinto")
	}
	x.p.pagos.mu.Lock()
	abiertas := 0
	if c := x.p.pagos.cuentas[cuenta]; c != nil {
		abiertas = len(c.abiertas)
	}
	x.p.pagos.mu.Unlock()
	if abiertas != 0 {
		t.Fatal("sigue abierta")
	}
	var c struct {
		Credito string `json:"credito"`
	}
	x.pedir("GET", "/v1/cuentas/"+cuenta, nil, &c)
	if quiero := new(big.Int).Sub(veces(2), big.NewInt(5e17)); c.Credito != quiero.String() {
		t.Fatalf("crédito %s, se esperaba %s", c.Credito, quiero)
	}
	// Queda menos de una respuesta entera más: 1.048 fichas dan para una sola.
	for i, quiero := range []string{"", enlace.SinCredito} {
		q, _ := x.pregunta("hola")
		if c := x.enviar(paga(k, red.Red.Contratos.Liquidador, q)); c != quiero {
			t.Fatal(i, c)
		}
	}
}

// Una pregunta que nadie contesta no se debe, y una cola llena de preguntas sin pagar no cierra el paso.
func TestPagadaQueFalla(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		cortos(c)
		c.Limites.PlazoAcepta, c.Limites.ColaPorEquipo = 300*time.Millisecond, 4
	})
	e := x.conEquipo()
	k := falsos.Clave()
	red.Recargar(falsos.Dir(k), veces(9))
	for i := range 5 {
		q, _ := x.pregunta("hola")
		if c := x.enviar(q); (i < 4) != (c == "") {
			t.Fatal(i, c)
		}
	}
	q, _ := x.pregunta("hola")
	if c := x.enviar(paga(k, red.Red.Contratos.Liquidador, q)); c != "" {
		t.Fatal("la cola de quien no paga está llena, la otra no:", c)
	}
	// El equipo la recoge tres veces y nunca dice nada: vuelve a ser la primera y al final falla.
	for i := range 3 {
		if id := e.recoge(); id != q.ID {
			t.Fatalf("vez %d: %s", i, id)
		}
		time.Sleep(1300 * time.Millisecond)
	}
	x.p.pagos.mu.Lock()
	defer x.p.pagos.mu.Unlock()
	if c := x.p.pagos.cuentas[falsos.Dir(k)]; c != nil && len(c.abiertas) != 0 {
		b, _ := json.Marshal(fmt.Sprintf("%+v", c.abiertas))
		t.Fatalf("sin respuesta no se debe nada: %s", b)
	}
}

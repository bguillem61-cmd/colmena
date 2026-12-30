package cadena

// La misma lista de operaciones al azar en los contratos de verdad y en Memoria: cada resultado, cada
// error y cada número deben ser iguales. Para repetir un fallo: SEMILLA=<n> go test -run Diferencial.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	mrand "math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/merkle"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// como devuelve la misma conexión con otra cartera.
func (m *mundo) como(k *ecdsa.PrivateKey) *Cliente {
	c := &Cliente{g: m.c.g, id: m.c.id, dirs: m.c.dirs, empresa: m.c.empresa, genesis: m.c.genesis, dia: m.c.dia, fin: m.c.fin,
		nombre: m.c.nombre, simbolo: m.c.simbolo, tope: m.c.tope}
	c.ordenesComunes.b = c
	c.em = nuevoEmisor(m.c.g, k)
	return c
}

type actor struct {
	k    *ecdsa.PrivateKey
	dir  common.Address
	real *Cliente
	mem  *Memoria
}

type duelo struct {
	t       *testing.T
	m       *mundo
	mem     *Memoria
	r       *mrand.Rand
	gente   []actor // los nueve primeros son los puestos
	cobros  map[[32]byte][]Cobro
	abierta map[uint32][32]byte
	usadas  [][32]byte
	empresa actor
	vistas  map[int64]bool // respuestas de AbiertaEn que ya no pueden cambiar
	final   bool           // ya se puede llegar a la fecha final del ensayo
	aciertos,
	rechazos map[string]int
	diario []string
}

func (d *duelo) apuntar(f string, a ...any) { d.diario = append(d.diario, fmt.Sprintf(f, a...)) }

func (d *duelo) fallo(f string, a ...any) {
	d.t.Helper()
	n := max(0, len(d.diario)-12)
	for _, l := range d.diario[n:] {
		d.t.Log(l)
	}
	d.t.Fatalf(f, a...)
}

func describir(err error) string {
	if err == nil {
		return "bien"
	}
	if r, si := EsRechazo(err); si {
		return fmt.Sprintf("rechazo %s %x", r.Nombre, r.Datos)
	}
	return "error " + err.Error()
}

// dos hace lo mismo en los dos sitios y exige el mismo resultado.
func (d *duelo) dos(nombre string, real, mem func() (string, error)) bool {
	d.t.Helper()
	tr, er := real()
	tm, em := mem()
	d.apuntar("%s -> real %s, memoria %s", nombre, describir(er), describir(em))
	if describir(er) != describir(em) || (tr == "") != (tm == "") {
		d.fallo("%s: el contrato dice %q (%s) y Memoria %q (%s)", nombre, tr, describir(er), tm, describir(em))
	}
	clave := nombre
	if er != nil {
		if r, si := EsRechazo(er); si {
			clave += "/" + r.Nombre
		} else {
			clave += "/" + er.Error()
		}
		d.rechazos[clave]++
	} else if tr == "" {
		d.rechazos[clave+"/ya estaba"]++
	} else {
		d.aciertos[clave]++
	}
	return er == nil && tr != ""
}

func (d *duelo) orden(a actor, contrato, metodo string, args ...any) bool {
	d.t.Helper()
	return d.dos(metodo,
		func() (string, error) { return a.real.mandar(context.Background(), contrato, metodo, args...) },
		func() (string, error) { return a.mem.mandar(context.Background(), contrato, metodo, args...) })
}

func (d *duelo) hora() int64 {
	h, err := d.mem.Ahora(context.Background())
	debe(d.t, err)
	return h
}

func (d *duelo) irA(t int64) {
	if t <= d.hora() {
		return
	}
	d.m.ir(t)
	debe(d.t, d.mem.PonerHora(t))
	d.apuntar("hora %d", t)
}

func (d *duelo) comparar() {
	d.t.Helper()
	ctx := context.Background()
	a, b := todasLasLecturas(d.t, d.m.c, d.gente[9].dir), todasLasLecturas(d.t, d.mem, d.gente[9].dir)
	for k := range a {
		if !reflect.DeepEqual(a[k], b[k]) {
			d.fallo("%s: contrato %v, Memoria %v", k, a[k], b[k])
		}
	}
	h1, err := d.m.c.Cambios(ctx)
	debe(d.t, err)
	h2, err := d.mem.Cambios(ctx)
	debe(d.t, err)
	if !reflect.DeepEqual(h1, h2) {
		d.fallo("historia de las sillas: contrato %v, Memoria %v", h1, h2)
	}
	d.compararApertura()
	bl, err := d.m.c.g.ultimo(ctx)
	debe(d.t, err)
	n := d.mem.n
	n.mu.Lock()
	defer n.mu.Unlock()
	cuentas := []common.Address{n.empresa, n.dir[cCaja], n.dir[cBoveda], n.dir[cFondo]}
	for _, x := range d.gente {
		cuentas = append(cuentas, x.dir)
	}
	for _, c := range cuentas {
		for _, x := range []struct {
			contrato, campo string
			debe            *big.Int
		}{{cMoneda, "balanceOf", copia(n.saldos[c])}, {cMoneda, "cargado", copia(n.cargado[c])}, {cCaja, "ganado", copia(n.ganado[c])}, {cLiquidador, "meritoDe", n.merito(c)}} {
			v, err := leer[*big.Int](ctx, d.m.c, bl, x.contrato, x.campo, c)
			debe(d.t, err)
			if v.Cmp(x.debe) != 0 {
				d.fallo("%s de %s: contrato %s, Memoria %s", x.campo, c.Hex(), v, x.debe)
			}
		}
	}
	for i := range 9 {
		l, err := d.m.c.verTodo(ctx, bl, cLiquidador, "aspirante", big.NewInt(int64(i)))
		debe(d.t, err)
		q, desde := common.Address{}, int64(0)
		if n.viva(i) {
			q, desde = n.aspirantes[i].quien, n.aspirantes[i].desde
		}
		if l[0].(common.Address) != q || l[1].(*big.Int).Int64() != desde {
			d.fallo("aspirante %d: contrato %v, Memoria %v %d", i, l, q, desde)
		}
	}
	for e, x := range n.epocas {
		antes, err := leer[*big.Int](ctx, d.m.c, bl, cMoneda, "acunadoAntes", e)
		debe(d.t, err)
		if antes.Cmp(n.acunadoAntes[e]) != 0 {
			d.fallo("creado antes de la época %d: contrato %s, Memoria %s", e, antes, n.acunadoAntes[e])
		}
		l, err := d.m.c.verTodo(ctx, bl, cCaja, "epocas", e)
		debe(d.t, err)
		if l[0].([32]byte) != x.raiz || l[1].(*big.Int).Cmp(x.resto) != 0 {
			d.fallo("época %d: contrato %v, Memoria %v", e, l, x)
		}
	}
	lib, err := leer[*big.Int](ctx, d.m.c, bl, cBoveda, "liberado")
	debe(d.t, err)
	com, err := leer[*big.Int](ctx, d.m.c, bl, cCaja, "comprometido")
	debe(d.t, err)
	if lib.Cmp(n.liberado) != 0 || com.Cmp(n.comprometido) != 0 {
		d.fallo("liberado %s/%s, comprometido %s/%s", lib, n.liberado, com, n.comprometido)
	}
}

// compararApertura pregunta por los bordes y por un momento cualquiera, y repite las preguntas viejas: lo que ya se sabía no
// puede haber cambiado.
func (d *duelo) compararApertura() {
	d.t.Helper()
	ctx, h, dia := context.Background(), d.hora(), d.m.c.dia
	k, err := d.mem.Moneda(ctx)
	debe(d.t, err)
	los := func(c Cadena, t int64) bool {
		si, err := c.AbiertaEn(ctx, t)
		debe(d.t, err)
		return si
	}
	if los(d.mem, h) != k.Abierta {
		d.fallo("Moneda().Abierta es %t", k.Abierta)
	}
	for _, t := range []int64{0, h, max(k.Apertura, 1) - 1, k.Apertura, h + 7*dia - 1, h + 7*dia, d.r.Int64N(h + 400*dia)} {
		a, b := los(d.m.c, t), los(d.mem, t)
		if a != b {
			d.fallo("AbiertaEn(%d): contrato %t, Memoria %t", t, a, b)
		}
		if t < h+7*dia {
			d.vistas[t] = a
		}
	}
	for t, antes := range d.vistas {
		if los(d.mem, t) != antes {
			d.fallo("AbiertaEn(%d) era %t y ha cambiado", t, antes)
		}
	}
	e := uint32(max(0, k.Apertura-d.m.c.genesis) / (7 * dia)) // la época en la que se abre
	for _, e := range []uint32{max(e, 1) - 1, e, e + 1} {
		uso := new(big.Int).Mul(big.NewInt(d.r.Int64()), big.NewInt(d.r.Int64N(1e9)))
		a, err := d.m.c.QuemaDe(ctx, e, uso)
		debe(d.t, err)
		b, err := d.mem.QuemaDe(ctx, e, uso)
		debe(d.t, err)
		// Lo que calculan las cuentas, que solo preguntan si estaba abierta al terminar la época.
		c := libro.QuemaDe(uso, los(d.m.c, d.m.c.genesis+int64(e+1)*7*dia))
		if a.Cmp(b) != 0 || a.Cmp(c) != 0 {
			d.fallo("de %s, en la época %d se destruyen: contrato %s, Memoria %s, cuentas %s", uso, e, a, b, c)
		}
	}
}

func (d *duelo) uno(n int) actor { return d.gente[d.r.IntN(n)] }

func (d *duelo) voluntario() actor { return d.gente[9+d.r.IntN(len(d.gente)-9)] }

// parte elige una cantidad interesante alrededor de un límite.
func (d *duelo) parte(limite *big.Int) *big.Int {
	switch d.r.IntN(8) {
	case 0:
		return new(big.Int)
	case 1:
		return new(big.Int).Add(limite, big.NewInt(1))
	case 2, 3:
		return copia(limite)
	}
	n := new(big.Int).Mul(limite, big.NewInt(int64(d.r.IntN(1000))))
	return n.Quo(n, big.NewInt(1000))
}

// firman devuelve firmas de n puestos actuales; a veces con alguna mala.
func (d *duelo) firman(resumen [32]byte, n int) (f [9][]byte) {
	s, err := d.mem.Asientos(context.Background())
	debe(d.t, err)
	orden := d.r.Perm(9)
	if d.r.IntN(12) > 0 && n <= 7 { // las sillas 7 y 8 casi nunca firman: así acaban calladas
		orden = d.r.Perm(7)
	}
	for _, i := range orden[:n] {
		for _, a := range d.gente {
			if a.dir == s[i].Quien {
				f[i], err = FirmarResumen(a.k, resumen)
				debe(d.t, err)
			}
		}
	}
	if d.r.IntN(12) == 0 {
		i := d.r.IntN(9)
		switch d.r.IntN(3) {
		case 0:
			f[i], _ = FirmarResumen(d.gente[9].k, resumen)
		case 1:
			f[i] = []byte{1, 2, 3}
		case 2:
			if len(f[i]) == 65 {
				f[i][64] -= 27 // v = 0 o 1: el contrato no lo admite
			}
		}
	}
	return f
}

func (d *duelo) paso() {
	ctx, dia := context.Background(), d.m.c.dia
	if d.r.IntN(40) == 0 {
		quien := d.empresa
		if d.r.IntN(3) > 0 {
			quien = d.uno(len(d.gente))
		}
		d.orden(quien, cMoneda, "abrir")
		return
	}
	switch x := d.r.IntN(100); {
	case x < 22: // el tiempo pasa, a menudo hasta un límite exacto
		h := d.hora()
		p, err := d.mem.Pendiente(ctx)
		debe(d.t, err)
		_, err = d.m.c.Pendiente(ctx) // Finalizar recuerda el último que se vio: tienen que haber visto los dos lo mismo
		debe(d.t, err)
		prox, err := d.mem.ProximaEpoca(ctx)
		debe(d.t, err)
		s, err := d.mem.Asientos(ctx)
		debe(d.t, err)
		ocho := s[d.r.IntN(9)]
		l := []int64{h + d.r.Int64N(2*dia), h + 7*dia, h + d.r.Int64N(60*dia), d.m.c.genesis + (int64(prox)+1)*7*dia + 30*dia,
			d.m.c.genesis + (int64(prox)+1)*7*dia + 30*dia, p.FinVentana, p.FinVentana, p.FinVentana + 30*dia, ocho.Vivo + 60*dia, h + 7*dia}
		if d.r.IntN(25) == 0 {
			l = []int64{ocho.Hasta, h + 200*dia}
		}
		if d.r.IntN(6) == 0 { // una silla queda callada y alguien la puede pedir
			l = []int64{s[7+d.r.IntN(2)].Vivo + 60*dia + 2}
		}
		if d.final && d.m.c.fin != 0 && d.r.IntN(4) == 0 {
			l = []int64{d.m.c.fin}
		}
		if d.r.IntN(6) == 0 && d.mem.n.apertura > h { // el momento de abrirse, o el último en que se puede anunciar
			l = []int64{d.mem.n.apertura, d.mem.n.apertura - 7*dia}
		}
		if n := d.mem.n; n.fin == 0 && n.apertura > h && d.r.IntN(5) > 0 { // que la moneda pase bastante tiempo cerrada
			l = []int64{min(l[d.r.IntN(len(l))], h+8*dia)}
		}
		d.irA(l[d.r.IntN(len(l))] + int64(d.r.IntN(3)-1))
	case x < 42:
		d.publicar()
	case x < 47:
		n := 3 + d.r.IntN(3) - d.r.IntN(2)
		r, err := d.mem.ResumenVeto(ctx)
		r2, err2 := d.m.c.ResumenVeto(ctx)
		if r != r2 || (err == nil) != (err2 == nil) {
			d.fallo("ResumenVeto: %x %v y %x %v", r2, err2, r, err)
		}
		if err == nil && d.r.IntN(3) > 0 || d.r.IntN(5) == 0 {
			f := d.firman(r, n)
			d.dos("vetar", func() (string, error) { return d.m.c.Vetar(ctx, f) }, func() (string, error) { return d.mem.Vetar(ctx, f) })
		}
	case x < 60:
		d.dos("finalizar", func() (string, error) { return d.m.c.Finalizar(ctx) }, func() (string, error) { return d.mem.Finalizar(ctx) })
	case x < 72:
		d.cobrar()
	case x < 84:
		d.conFirma()
	case x < 87:
		a := d.voluntario()
		s, _ := d.mem.Saldo(ctx, a.dir)
		a2 := []common.Address{d.voluntario().dir, d.m.c.dirs[cCaja], {}, a.dir}[d.r.IntN(4)]
		d.orden(a, cMoneda, "transfer", a2, d.parte(s))
	case x < 89:
		a := d.voluntario()
		s, _ := d.mem.Saldo(ctx, a.dir)
		d.orden(a, cMoneda, "burn", d.parte(s))
	case x < 90:
		d.orden(d.uno(11), cLiquidador, "presente")
	case x < 94:
		d.orden(d.uno(len(d.gente)), cLiquidador, "aspirar", big.NewInt(int64(d.silla())))
	case x < 97:
		i := d.silla()
		for j, a := range d.mem.n.aspirantes { // si alguien ha pedido una, se intenta esa
			if a.desde != 0 {
				i = j
				d.irA(a.desde + 7*dia - int64(d.r.IntN(2)))
			}
		}
		d.orden(d.voluntario(), cLiquidador, "ocupar", big.NewInt(int64(i)))
	case x < 98:
		d.orden(d.voluntario(), cBoveda, "anotar")
	default:
		d.orden(d.voluntario(), cBoveda, "liberar")
	}
}

// silla elige casi siempre una de las dos que se quedan calladas; a veces, una que no existe.
func (d *duelo) silla() int {
	if d.r.IntN(3) > 0 {
		return 7 + d.r.IntN(2)
	}
	return d.r.IntN(10)
}

func (d *duelo) publicar() {
	ctx := context.Background()
	prox, err := d.mem.ProximaEpoca(ctx)
	debe(d.t, err)
	e := prox + uint32(d.r.IntN(2))
	if d.r.IntN(15) == 0 && prox > 0 {
		e = prox - 1
	}
	pres, err := d.mem.Presupuesto(ctx, e)
	debe(d.t, err)
	disp, err := d.mem.Disponible(ctx)
	debe(d.t, err)
	u, uso := d.parte(pres), d.parte(disp)
	if d.r.IntN(10) > 0 { // casi siempre algo aceptable
		if u.Cmp(pres) > 0 || u.Sign() == 0 {
			u = copia(pres)
		}
		if uso.Cmp(disp) > 0 {
			uso = copia(disp)
		}
	}
	quema, err := d.mem.QuemaDe(ctx, e, uso)
	debe(d.t, err)
	var cuentas []common.Address
	for _, i := range d.r.Perm(len(d.gente) - 9)[:1+d.r.IntN(6)] {
		cuentas = append(cuentas, d.gente[9+i].dir)
	}
	reparto := new(big.Int).Sub(uso, quema)
	if d.r.IntN(20) == 0 {
		reparto = uso // un informe mal hecho: el árbol suma más que el bote
	}
	arbol, cobros := pagos(d.t, e, u, reparto, cuentas...)
	v, err := d.mem.Vetos(ctx, e)
	debe(d.t, err)
	i := Informe{Epoca: e, U: u, Uso: uso, Raiz: arbol.Raiz(), Datos: [32]byte{byte(d.r.IntN(256))}, Firme: v > 0 && d.r.IntN(2) == 0 || d.r.IntN(25) == 0}
	if d.r.IntN(40) == 0 {
		i.Raiz = [32]byte{}
	}
	r1, err1 := d.m.c.ResumenInforme(ctx, i)
	r2, err2 := d.mem.ResumenInforme(ctx, i)
	if r1 != r2 || err1 != nil || err2 != nil {
		d.fallo("ResumenInforme: %x %v y %x %v", r1, err1, r2, err2)
	}
	n := 6 + d.r.IntN(4)
	if i.Firme {
		n = 7 + d.r.IntN(3)
	}
	if d.r.IntN(12) == 0 {
		n = 5
	}
	f := d.firman(r1, n)
	if d.dos("publicar", func() (string, error) { return d.m.c.Publicar(ctx, i, f) }, func() (string, error) { return d.mem.Publicar(ctx, i, f) }) {
		d.cobros[i.Raiz] = cobros
	}
}

func (d *duelo) cobrar() {
	ctx := context.Background()
	prox, _ := d.mem.ProximaEpoca(ctx)
	if prox == 0 {
		return
	}
	var l []Cobro
	for range 1 + d.r.IntN(3) {
		raiz, _ := d.mem.Raiz(ctx, uint32(d.r.IntN(int(prox))))
		for _, c := range d.cobros[raiz] {
			if d.r.IntN(3) > 0 {
				l = append(l, c)
			}
		}
	}
	if len(l) == 0 {
		return
	}
	if d.r.IntN(5) > 0 {
		d.dos("cobrar", func() (string, error) { return d.m.c.Cobrar(ctx, l) }, func() (string, error) { return d.mem.Cobrar(ctx, l) })
		return
	}
	// Directo al contrato, sin las comprobaciones previas, con alguna prueba estropeada.
	var x []cobroABI
	for _, c := range l {
		x = append(x, cobroABI{c.Pago.Epoca, c.Pago.Cuenta, copia(c.Pago.Nuevas), copia(c.Pago.Uso), append([][32]byte{}, c.Prueba...)})
	}
	k := d.r.IntN(len(x))
	switch d.r.IntN(4) {
	case 0:
		x[k].Nuevas.Add(x[k].Nuevas, big.NewInt(1))
	case 1:
		x[k].Prueba = append(x[k].Prueba, [32]byte{7})
	case 2:
		x[k].Epoca += 1000
	}
	d.orden(d.voluntario(), cCaja, "cobrar", x)
}

func (d *duelo) conFirma() {
	ctx := context.Background()
	de, h := d.voluntario(), d.hora()
	s, _ := d.mem.Saldo(ctx, de.dir)
	a := Autorizacion{De: de.dir, A: d.m.c.dirs[cCaja], Valor: d.parte(s), Desde: h - 10, Hasta: h + 800, Numero: numeroAlAzar()}
	if a.Valor.Sign() > 0 && a.Valor.Cmp(s) <= 0 && d.r.IntN(2) == 0 {
		a.Valor.Quo(a.Valor, big.NewInt(4)).Add(a.Valor, big.NewInt(1))
	}
	switch d.r.IntN(14) {
	case 0:
		a.A = d.voluntario().dir
	case 1:
		a.A = common.Address{}
	case 2:
		a.Desde = h
	case 3:
		a.Hasta = h
	case 4:
		a.Desde, a.Hasta = h-1, h+1
	case 5:
		if len(d.usadas) > 0 {
			a.Numero = d.usadas[d.r.IntN(len(d.usadas))]
		}
	case 6:
		a.A = d.m.c.dirs[cBoveda]
	}
	r, err := ResumenDeAutorizacion(d.m.c.id, d.m.c.dirs[cMoneda], d.m.c.nombre, a)
	debe(d.t, err)
	f, err := FirmarResumen(de.k, r)
	debe(d.t, err)
	if d.r.IntN(15) == 0 {
		a.Valor = new(big.Int).Add(a.Valor, big.NewInt(1))
	}
	if d.dos("transferWithAuthorization", func() (string, error) { return entregar(d.m.c, a, f) }, func() (string, error) { return entregar(d.mem, a, f) }) {
		d.usadas = append(d.usadas, a.Numero)
	}
}

// nuevoDuelo despliega los contratos de verdad y crea una Memoria idéntica: mismas direcciones y fechas.
func nuevoDuelo(t *testing.T, p perfil.Perfil, semilla uint64) *duelo {
	m := nuevoMundo(t, p)
	_, err := pedir(m.url, "anvil_setBlockTimestampInterval", 0)
	debe(t, err)
	s, err := m.c.Asientos(context.Background())
	debe(t, err)
	cfg := ConfigMemoria{Nombre: m.c.nombre, Simbolo: m.c.simbolo, Empresa: m.empresa, Genesis: m.c.genesis, Dia: m.c.dia, Fin: m.c.fin,
		AperturaMaxima: m.red.Contratos.AperturaMaxima, Ahora: s[0].Vivo, Contratos: m.red.Contratos}
	for i := range s {
		cfg.Asientos[i] = s[i].Quien
	}
	mem, err := NuevaMemoria(cfg)
	debe(t, err)
	d := &duelo{t: t, m: m, mem: mem, r: mrand.New(mrand.NewPCG(semilla, 1)), cobros: map[[32]byte][]Cobro{}, vistas: map[int64]bool{},
		aciertos: map[string]int{}, rechazos: map[string]int{}}
	for i := range 9 + 10 {
		k := m.sillas[min(i, 8)]
		if i >= 9 {
			k, _ = clave(t)
		}
		a := actor{k: k, dir: crypto.PubkeyToAddress(k.PublicKey)}
		dinero(t, m.url, a.dir)
		a.real, a.mem = m.como(k), mem.Como(a.dir)
		d.gente = append(d.gente, a)
	}
	dinero(t, m.url, m.empresa)
	d.empresa = actor{k: m.duena, dir: m.empresa, real: m.como(m.duena), mem: mem.Como(m.empresa)}
	d.irA(m.c.genesis + 5)
	return d
}

func TestDiferencial(t *testing.T) {
	semilla := uint64(time.Now().UnixNano())
	if s, err := strconv.ParseUint(os.Getenv("SEMILLA"), 10, 64); err == nil {
		semilla = s
	}
	pasos := 260
	if s, err := strconv.Atoi(os.Getenv("PASOS")); err == nil {
		pasos = s
	}
	if testing.Short() {
		pasos = 80
	}
	for _, nombre := range []string{"normal", "ensayo", "cerrada"} {
		p := perfilPrueba
		p.Dia = 1000
		switch nombre {
		case "ensayo":
			p.DuracionDias = 3650
		case "cerrada":
			p.CerradaDia = 365
		}
		t.Run(nombre, func(t *testing.T) {
			t.Logf("SEMILLA=%d", semilla)
			d := nuevoDuelo(t, p, semilla)
			for i := range pasos {
				d.final = i > pasos*9/10
				d.paso()
				if i%10 == 0 || i == pasos-1 {
					d.comparar()
				}
			}
			t.Logf("aceptadas: %v", d.aciertos)
			t.Logf("rechazadas: %v", d.rechazos)
		})
	}
}

// Las reglas de las sillas, paso a paso, en los contratos y en Memoria a la vez.
func TestSillasPasoAPaso(t *testing.T) {
	p := perfilPrueba
	p.Dia = 1000
	d := nuevoDuelo(t, p, 1)
	ctx, dia, gen := context.Background(), p.Dia, d.m.c.genesis
	mucho, poco, nadie, una := d.gente[9], d.gente[10], d.gente[11], d.gente[12]
	debia := func(si bool, a actor, metodo string, silla int64, motivo string) {
		t.Helper()
		antes := d.rechazos[metodo+"/"+motivo]
		if ok := d.orden(a, cLiquidador, metodo, big.NewInt(silla)); ok != si || !si && d.rechazos[metodo+"/"+motivo] != antes+1 {
			d.fallo("%s(%d): se esperaba %t %s; %v", metodo, silla, si, motivo, d.rechazos)
		}
		d.comparar()
	}
	presente := func(i int) {
		t.Helper()
		if !d.orden(d.gente[i], cLiquidador, "presente") {
			t.Fatal("presente")
		}
	}
	hacer := func(n string, g func(Cadena) (string, error)) {
		t.Helper()
		if !d.dos(n, func() (string, error) { return g(d.m.c) }, func() (string, error) { return g(d.mem) }) {
			d.fallo("%s no ha salido bien", n)
		}
	}
	// pagar paga una época entera en cuanto se puede. La primera persona gana el doble que las demás.
	pagar := func(e uint32, personas ...actor) {
		t.Helper()
		d.irA(gen + (int64(e)*7+37)*dia)
		u := big.NewInt(1_000_000)
		bote := new(big.Int).Mul(u, big.NewInt(17))
		parte := new(big.Int).Quo(bote, big.NewInt(int64(len(personas)+1)))
		var l []merkle.Pago
		for _, a := range personas[1:] {
			l = append(l, merkle.Pago{Epoca: e, Cuenta: a.dir, Nuevas: parte, Uso: cero})
			bote.Sub(bote, parte)
		}
		l = append(l, merkle.Pago{Epoca: e, Cuenta: personas[0].dir, Nuevas: bote, Uso: cero})
		arbol, err := merkle.Nuevo(l)
		debe(t, err)
		var c []Cobro
		for _, x := range l {
			y, err := arbol.Prueba(x.Cuenta)
			debe(t, err)
			c = append(c, Cobro{x, y})
		}
		i := Informe{Epoca: e, U: u, Uso: cero, Raiz: arbol.Raiz()}
		r, err := d.mem.ResumenInforme(ctx, i)
		debe(t, err)
		f := firmas(t, d.m.sillas, r, seis...)
		hacer("publicar", func(x Cadena) (string, error) { return x.Publicar(ctx, i, f) })
		d.irA(gen + (int64(e)*7+40)*dia)
		hacer("finalizar", func(x Cadena) (string, error) { return x.Finalizar(ctx) })
		hacer("cobrar", func(x Cadena) (string, error) { return x.Cobrar(ctx, c) })
	}
	// Una época cobrada por dos personas: una gana más que la otra.
	pagar(0, mucho, poco)

	// Silla callada: la pide quien tiene una semana; quien no ha trabajado, no. Si el dueño vuelve, la
	// petición deja de valer.
	debia(false, poco, "aspirar", 8, "SillaOcupada")
	d.irA(gen + 100*dia)
	for j := range 8 {
		presente(j)
	}
	debia(false, nadie, "aspirar", 8, "MeritoInsuficiente")
	debia(true, poco, "aspirar", 8, "")
	debia(false, poco, "aspirar", 8, "YaAspira")
	presente(8)
	d.irA(gen + 108*dia)
	debia(false, nadie, "ocupar", 8, "SinAspirante")

	// Silla caducada (la 0, a los 365 DIA) con dueño activo. Solo se han pagado 4 épocas: hacen falta 2, que
	// son 3 de cada 5, y más mérito que el dueño. Entre dos candidaturas gana la de más mérito.
	pagar(44, poco)
	pagar(45, mucho)
	pagar(46, mucho, una)
	d.irA(gen + 366*dia)
	for j := range 9 {
		presente(j)
	}
	debia(false, nadie, "aspirar", 0, "MeritoInsuficiente")
	debia(false, una, "aspirar", 0, "MeritoInsuficiente")
	debia(true, poco, "aspirar", 0, "")
	debia(true, mucho, "aspirar", 0, "")
	debia(false, poco, "aspirar", 0, "MeritoInsuficiente")
	presente(0) // dar señales no salva una silla caducada
	d.irA(gen + 373*dia - 1)
	debia(false, nadie, "ocupar", 0, "DemasiadoPronto")
	d.irA(gen + 373*dia)
	debia(true, nadie, "ocupar", 0, "")
	debia(false, mucho, "aspirar", 1, "YaSentado")
	// La siguiente época sin pagar es la 47. Cuando hace más de 240 DIA que empezó, basta una semana.
	d.irA(gen + (47*7+240)*dia)
	for j := range 9 {
		presente(j)
	}
	debia(false, una, "aspirar", 1, "MeritoInsuficiente")
	d.irA(gen + (47*7+240)*dia + 1)
	debia(true, una, "aspirar", 1, "")
	// Nadie la ocupa en 14 DIA: hay que volver a pedirla y esperar otra vez.
	d.irA(gen + (47*7+254)*dia + 1)
	debia(false, una, "aspirar", 2, "YaAspira")
	d.irA(gen + (47*7+254)*dia + 2)
	debia(false, nadie, "ocupar", 1, "SinAspirante")
	debia(true, una, "aspirar", 1, "")
	debia(false, nadie, "ocupar", 1, "DemasiadoPronto")
	s, err := d.mem.Asientos(ctx)
	debe(t, err)
	if s[0].Quien != mucho.dir || !s[0].Merito {
		t.Fatalf("%+v", s[0])
	}
	// La historia: los nueve del principio y el cambio. Da igual el tamaño de las páginas.
	h, err := d.m.c.Cambios(ctx)
	debe(t, err)
	if len(h) != 10 || h[0].Quien != d.gente[0].dir || h[9] != (CambioSilla{0, gen + 373*dia, mucho.dir}) {
		t.Fatalf("historia: %+v", h)
	}
	defer func(n int) { cambiosPorPagina = n }(cambiosPorPagina)
	for _, cambiosPorPagina = range []int{1, 3, 5, 9, 10, 11} {
		if x, err := d.m.como(d.gente[9].k).Cambios(ctx); err != nil || !reflect.DeepEqual(x, h) {
			t.Fatalf("de %d en %d: %v %v", cambiosPorPagina, cambiosPorPagina, x, err)
		}
	}
}

// Después de la primera vez solo se pide lo nuevo; quien recibe la lista no puede estropear la guardada
// y, si lo guardado ya no coincide con la cadena, se vuelve a pedir entero.
func TestCambiosGuardados(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	e := nuevoEspejo(t, m.url, nil)
	m.red.RPC = []string{e.url()}
	c := m.abrir(nil)
	ctx := context.Background()
	a, err := c.Cambios(ctx)
	debe(t, err)
	antes := e.veces.Load()
	a[8].Quien = common.Address{1}
	b, err := c.Cambios(ctx)
	debe(t, err)
	if n := e.veces.Load() - antes; n > 2 { // el último bloque y si hay algo detrás de lo que ya tenía
		t.Fatalf("ha hecho %d preguntas para nada nuevo", n)
	}
	s, err := c.Asientos(ctx)
	debe(t, err)
	for i := range s {
		if b[i].Quien != s[i].Quien || b[i].Silla != i || b[i].Desde != s[i].Vivo {
			t.Fatalf("silla %d: %+v y %+v", i, b[i], s[i])
		}
	}
	c.historia.mu.Lock()
	c.historia.l[8].Quien = common.Address{2}
	c.historia.mu.Unlock()
	if x, err := c.Cambios(ctx); err != nil || !reflect.DeepEqual(x, b) {
		t.Fatalf("no se ha recuperado: %v %v", x, err)
	}
}

// Un árbol mal hecho por los puestos no puede sacar más que su propio bote.
func TestArbolQueSumaDeMas(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx := context.Background()
	_, a := clave(t)
	u := PresupuestoDe(cero, 0)
	m.ir(m.red.Contratos.Genesis + 37*m.red.Perfil.Dia)
	de := merkle.Pago{Epoca: 0, Cuenta: a, Nuevas: new(big.Int).Mul(u, big.NewInt(18)), Uso: cero}
	arbol, err := merkle.Nuevo([]merkle.Pago{de})
	debe(t, err)
	i := Informe{Epoca: 0, U: u, Uso: cero, Raiz: arbol.Raiz()}
	r, err := m.c.ResumenInforme(ctx, i)
	debe(t, err)
	tx, err := m.c.Publicar(ctx, i, firmas(t, m.sillas, r, seis...))
	bien(t, tx, err)
	m.pasar(3 * m.red.Perfil.Dia)
	tx, err = m.c.Finalizar(ctx)
	bien(t, tx, err)
	_, err = m.c.Cobrar(ctx, []Cobro{{Pago: de}})
	if _, si := EsRechazo(err); !si {
		t.Fatalf("se ha pagado más que el bote: %v", err)
	}
	t.Log(err)
}

// El candado paso a paso, al segundo, en los contratos y en Memoria a la vez.
func TestCandado(t *testing.T) {
	p := perfilPrueba
	p.Dia, p.CerradaDia = 1000, 365
	ctx, dia := context.Background(), p.Dia
	nuevo := func(t *testing.T) (d *duelo, abrir func(a actor, motivo string), enviar func(de actor, a common.Address, motivo string), quema func(e uint32, debia int64)) {
		d = nuevoDuelo(t, p, 1)
		rechazo := func(metodo, motivo string, si bool) {
			t.Helper()
			if si != (motivo == "") || !si && d.rechazos[metodo+"/"+motivo] == 0 {
				d.fallo("%s: se esperaba «%s»; %v", metodo, motivo, d.rechazos)
			}
			clear(d.rechazos)
			d.comparar()
		}
		abrir = func(a actor, motivo string) {
			t.Helper()
			rechazo("abrir", motivo, d.orden(a, cMoneda, "abrir"))
		}
		enviar = func(de actor, a common.Address, motivo string) {
			t.Helper()
			rechazo("transfer", motivo, d.orden(de, cMoneda, "transfer", a, big.NewInt(1)))
		}
		quema = func(e uint32, debia int64) {
			t.Helper()
			for _, c := range []Cadena{d.m.c, d.mem} {
				if q, err := c.QuemaDe(ctx, e, big.NewInt(1000)); err != nil || q.Int64() != debia {
					d.fallo("QuemaDe(%d) = %s, debía ser %d (%v)", e, q, debia, err)
				}
				si, err := c.AbiertaEn(ctx, d.m.c.genesis+int64(e+1)*7*dia)
				debe(t, err)
				for _, uso := range []int64{0, 1, 3, 4, 10, 33, 1000, 999_999_999_999_999_999} {
					if q, err := c.QuemaDe(ctx, e, big.NewInt(uso)); err != nil || q.Cmp(libro.QuemaDe(big.NewInt(uso), si)) != 0 {
						d.fallo("época %d, gastado %d: la Caja destruye %s y las cuentas %s (%v)", e, uso, q, libro.QuemaDe(big.NewInt(uso), si), err)
					}
				}
			}
		}
		return d, abrir, enviar, quema
	}
	// pagar da monedas a una persona de la única forma que hay.
	pagar := func(d *duelo, a actor) {
		t.Helper()
		u := big.NewInt(1000)
		arbol, cobros := pagos(t, 0, u, cero, a.dir)
		d.irA(d.m.c.genesis + 37*dia)
		i := Informe{Epoca: 0, U: u, Uso: cero, Raiz: arbol.Raiz()}
		r, err := d.mem.ResumenInforme(ctx, i)
		debe(t, err)
		f := firmas(t, d.m.sillas, r, seis...)
		for _, c := range []Cadena{d.m.c, d.mem} {
			tx, err := c.Publicar(ctx, i, f)
			bien(t, tx, err)
		}
		d.irA(d.m.c.genesis + 40*dia)
		for _, c := range []Cadena{d.m.c, d.mem} {
			tx, err := c.Finalizar(ctx)
			bien(t, tx, err)
			tx, err = c.Cobrar(ctx, cobros)
			bien(t, tx, err)
		}
	}
	const cerrada = "TodaviaCerrada"

	t.Run("la adelanta la empresa", func(t *testing.T) {
		d, abrir, enviar, quema := nuevo(t)
		ana, berto, gen := d.gente[9], d.gente[10], d.m.c.genesis
		pagar(d, ana)
		for _, a := range []common.Address{berto.dir, ana.dir, d.m.empresa, d.m.c.dirs[cMoneda], d.m.c.dirs[cBoveda], d.m.c.dirs[cFondo]} {
			enviar(ana, a, cerrada)
		}
		enviar(ana, d.m.c.dirs[cCaja], "") // usarla sí
		enviar(ana, common.Address{}, "ERC20InvalidReceiver")
		abrir(ana, "NoAutorizado")
		abrir(d.gente[0], "NoAutorizado")

		// Anunciada en el primer segundo de la época 10: se abre en el último de esa época, que ya cuenta como abierta.
		d.irA(gen + 70*dia)
		quema(10, 1000)
		abrir(d.empresa, "")
		quema(9, 1000)
		quema(10, 300)
		abrir(d.empresa, "NoSePuedeAbrir")
		if m, err := d.m.c.Moneda(ctx); err != nil || m.Apertura != gen+77*dia || m.Abierta {
			t.Fatalf("%+v %v", m, err)
		}
		d.irA(gen + 77*dia - 1)
		enviar(ana, berto.dir, cerrada)
		d.irA(gen + 77*dia)
		enviar(ana, berto.dir, "")
		if m, err := d.m.c.Moneda(ctx); err != nil || !m.Abierta {
			t.Fatalf("%+v %v", m, err)
		}
		abrir(d.empresa, "NoSePuedeAbrir")
		// Quien se conecta después acepta el mismo red.json, aunque la fecha del contrato ya sea otra.
		if _, err := Abrir(ctx, d.m.red, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("se abre sola", func(t *testing.T) {
		d, abrir, enviar, quema := nuevo(t)
		ana, berto, maxima := d.gente[9], d.gente[10], d.m.c.genesis+365*dia
		pagar(d, ana)
		d.irA(maxima - 7*dia)
		abrir(d.empresa, "NoSePuedeAbrir") // ya no adelantaría nada
		d.irA(maxima - 1)
		enviar(ana, berto.dir, cerrada)
		d.irA(maxima)
		enviar(ana, berto.dir, "")
		quema(51, 1000) // termina a los 364 DIA
		quema(52, 300)
	})
	t.Run("en el ultimo segundo", func(t *testing.T) {
		d, abrir, _, _ := nuevo(t)
		maxima := d.m.c.genesis + 365*dia
		d.irA(maxima - 7*dia - 1)
		abrir(d.empresa, "")
		if m, err := d.mem.Moneda(ctx); err != nil || m.Apertura != maxima-1 {
			t.Fatalf("%+v %v", m, err)
		}
	})
}

// Memoria nace con las mismas exigencias que el contrato: 0, o una fecha de los 365 DIA que siguen al comienzo; en un ensayo, 0.
func TestFechasDeApertura(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx, dia := context.Background(), int64(3)
	s, err := m.c.Asientos(ctx)
	debe(t, err)
	var sillas [9]common.Address
	for i := range s {
		sillas[i] = s[i].Quien
	}
	g := m.hora() + 100
	for _, x := range []struct{ fin, apertura int64 }{
		{0, 0}, {0, 1}, {0, 365 * dia}, {0, g - 1}, {0, g}, {0, g + 1}, {0, g + 365*dia}, {0, g + 365*dia + 1}, {g + 50, 0}, {g + 50, 1}, {g + 50, g + 20}, {g, 0},
	} {
		d, err := creacion(cLiquidador, "X", "X", m.empresa, sillas, big.NewInt(g), big.NewInt(dia), big.NewInt(x.fin), big.NewInt(x.apertura))
		debe(t, err)
		_, real := m.c.em.estimar(ctx, mensaje{datos: d})
		_, mem := NuevaMemoria(ConfigMemoria{Nombre: "X", Simbolo: "X", Empresa: m.empresa, Asientos: sillas, Genesis: g, Dia: dia, Fin: x.fin, AperturaMaxima: x.apertura, Ahora: g - 100})
		if describir(real) != describir(mem) {
			t.Errorf("fin %d, apertura %d: contrato «%s», Memoria «%s»", x.fin, x.apertura, describir(real), describir(mem))
		}
		t.Logf("fin %d, apertura %d: %s", x.fin, x.apertura, describir(real))
	}
}

// Lo aprobado en el Registro: cada nombre una sola vez, con la hora del bloque, y la versión que manda es la última sin saltos.
func TestAprobado(t *testing.T) {
	d := nuevoDuelo(t, perfilPrueba, 1)
	ctx, fondo, reg := context.Background(), d.m.c.dirs[cFondo], d.m.c.dirs[cRegistro]
	mirar := func(q [32]byte, debe_ Aprobacion) {
		t.Helper()
		for _, c := range []Cadena{d.m.c, d.mem} {
			if a, err := c.Aprobado(ctx, q); err != nil || a != debe_ {
				t.Fatalf("%+v (%v), debía ser %+v", a, err, debe_)
			}
		}
	}
	vigente := func(n int, debe_ Aprobacion) {
		t.Helper()
		for _, c := range []Cadena{d.m.c, d.mem} {
			if x, a, err := Vigente(ctx, c, "modelo"); err != nil || x != n || a != debe_ {
				t.Fatalf("versión %d %+v (%v), debía ser la %d %+v", x, a, err, n, debe_)
			}
		}
	}
	dinero(t, d.m.url, fondo)
	_, err := pedir(d.m.url, "anvil_impersonateAccount", fondo)
	debe(t, err)
	aprobar := func(q, h [32]byte, uri string) Aprobacion {
		t.Helper()
		b, err := empaquetar(cRegistro, "aprobar", q, h, uri)
		debe(t, err)
		tx, err := pedir(d.m.url, "eth_sendTransaction", map[string]any{"from": fondo, "to": reg, "data": fmt.Sprintf("0x%x", b)})
		debe(t, err)
		for i := 0; ; i++ { // anvil contesta antes de haber hecho el bloque
			r, err := pedir(d.m.url, "eth_getTransactionReceipt", tx)
			debe(t, err)
			if bytes.Contains(r, []byte(`"status":"0x1"`)) {
				break
			}
			if i > 200 || bytes.Contains(r, []byte(`"status":"0x0"`)) {
				t.Fatalf("no se ha aprobado: %s", r)
			}
			time.Sleep(20 * time.Millisecond)
		}
		debe(t, d.mem.Aprobar(ctx, q, h, uri))
		return Aprobacion{h, d.hora(), uri}
	}
	v1, v2, v4 := Version("modelo", 1), Version("modelo", 2), Version("modelo", 4)
	if v1 != crypto.Keccak256Hash([]byte("modelo/1")) || v1 == v2 {
		t.Fatal("los nombres de las versiones no son los de la especificación")
	}
	mirar(v1, Aprobacion{})
	vigente(0, Aprobacion{})
	a := aprobar(v1, [32]byte{7}, "https://ejemplo.org/un-nombre-que-no-cabe-en-treinta-y-dos-letras")
	mirar(v1, a)
	mirar(v2, Aprobacion{})
	vigente(1, a)
	d.irA(d.hora() + 1000)

	// Lo aprobado no se puede cambiar, ni en la cadena ni en Memoria.
	b, err := empaquetar(cRegistro, "aprobar", v1, [32]byte{8}, "")
	debe(t, err)
	bl, err := d.m.c.g.ultimo(ctx)
	debe(t, err)
	_, err = d.m.c.g.ver(ctx, bl.numero, fondo, reg, b)
	esperaRechazo(t, err, "YaAprobado")
	esperaRechazo(t, d.mem.Aprobar(ctx, v1, [32]byte{8}, ""), "YaAprobado")
	mirar(v1, a)

	c := aprobar(v2, [32]byte{8}, "")
	if c.Cuando != a.Cuando+1000 {
		t.Fatalf("la hora es %d", c.Cuando)
	}
	mirar(v1, a)
	mirar(v2, c)
	vigente(2, c)
	aprobar(v4, [32]byte{9}, "falta la 3")
	vigente(2, c)

	// Sin Registro no es lo mismo que «nunca aprobado».
	d.m.red.Contratos.Registro = ""
	sin := d.m.abrir(nil)
	if _, err := sin.Aprobado(ctx, v1); err == nil {
		t.Fatal("sin Registro ha contestado")
	}
	if _, _, err := Vigente(ctx, sin, "modelo"); err == nil {
		t.Fatal("sin Registro ha contestado")
	}
}

// Lo anunciado para el Fondo se lee entero del contrato, a trozos o de una vez, y con el estado de cada cosa.
func TestAcciones(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx := context.Background()
	mem, err := MemoriaDe(m.red, m.empresa)
	debe(t, err)
	for _, c := range []Cadena{m.c, mem} {
		if l, err := c.Acciones(ctx, 0); err != nil || len(l) != 0 {
			t.Fatalf("recién nacida: %+v %v", l, err)
		}
		if _, err := c.Acciones(ctx, -1); err == nil {
			t.Fatal("ha admitido una posición negativa")
		}
	}
	type accionABI struct {
		Destino common.Address
		Valor   *big.Int
		Datos   []byte
		Sal     [32]byte
		Firme   bool
		Caduca  *big.Int
	}
	fondo := m.c.dirs[cFondo]
	programar := func(a Accion, quienes ...int) error {
		t.Helper()
		r, err := ResumenDeAccion(m.red.CadenaID, m.c.dirs[cLiquidador], a)
		debe(t, err)
		f := firmas(t, m.sillas, r, quienes...)
		_, err = m.c.mandar(ctx, cLiquidador, "programar", accionABI{a.Destino, a.Valor, a.Datos, a.Sal, a.Firme, big.NewInt(a.Caduca)}, f[:])
		return err
	}
	nada, err := empaquetar(cMoneda, "burn", new(big.Int))
	debe(t, err)
	var debia []Anuncio
	for i, datos := range [][]byte{nada, {}, bytes.Repeat([]byte{1, 2, 3}, 500), nada, nada} {
		a := Accion{m.c.dirs[cMoneda], big.NewInt(int64(i % 2)), datos, [32]byte{byte(i + 1)}, false, m.hora() + int64(100+i)}
		debe(t, programar(a, seis...))
		id, err := IDDeAccion(a)
		debe(t, err)
		debia = append(debia, Anuncio{a, id, m.hora() + 7*m.c.dia})
		if mio, err := m.c.leerID(ctx, fondo, a); err != nil || mio != id {
			t.Fatalf("identificador %x, el Fondo dice %x (%v)", id, mio, err)
		}
	}
	// Una caducada no se anuncia, y las de Memoria tampoco.
	tarde := Accion{m.c.dirs[cMoneda], new(big.Int), nada, [32]byte{99}, false, m.hora() - 1}
	esperaRechazo(t, programar(tarde, seis...), "FirmasCaducadas")
	tarde.Caduca = mem.n.ahora - 1
	esperaRechazo(t, mem.Anunciar(ctx, tarde), "FirmasCaducadas")

	// La segunda se veta y la primera se hace.
	f := firmas(t, m.sillas, ResumenDeVeto(m.red.CadenaID, m.c.dirs[cLiquidador], debia[1].ID), 0, 1, 2)
	tx, err := m.c.mandar(ctx, cLiquidador, "vetarAccion", debia[1].ID, f[:])
	bien(t, tx, err)
	debia[1].Cuando = 0
	m.pasar(7 * m.c.dia)
	a := debia[0].Accion
	tx, err = m.c.mandar(ctx, cFondo, "execute", a.Destino, a.Valor, a.Datos, [32]byte{}, a.Sal)
	bien(t, tx, err)
	debia[0].Cuando = 1

	defer func(n int) { accionesPorPagina = n }(accionesPorPagina)
	for _, accionesPorPagina = range []int{1, 2, 4, 5, 6} {
		for desde := range 8 {
			l, err := m.c.Acciones(ctx, desde)
			debe(t, err)
			// Se comparan escritas: un cero leído y uno hecho aquí no son iguales por dentro.
			quedan := debia[min(desde, len(debia)):]
			if len(l) != len(quedan) || fmt.Sprintf("%+v", l) != fmt.Sprintf("%+v", quedan) {
				t.Fatalf("desde %d de %d en %d: %d acciones que no son las %d que debían ser", desde, accionesPorPagina, accionesPorPagina, len(l), len(quedan))
			}
		}
	}

	// Memoria las da igual, sin saber si se hicieron o se vetaron.
	for i, x := range debia {
		debe(t, mem.Anunciar(ctx, x.Accion))
		l, err := mem.Acciones(ctx, i)
		if err != nil || len(l) != 1 || l[0].ID != x.ID || !reflect.DeepEqual(l[0].Accion, x.Accion) || l[0].Cuando != mem.n.ahora+7*mem.n.dia {
			t.Fatalf("%+v %v", l, err)
		}
	}
	if l, err := mem.Acciones(ctx, 9); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}

// leerID pregunta al Fondo cómo llama él a una acción.
func (c *Cliente) leerID(ctx context.Context, fondo common.Address, a Accion) ([32]byte, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	return leer[[32]byte](ctx, c, b, cFondo, "hashOperation", a.Destino, a.Valor, a.Datos, [32]byte{}, a.Sal)
}

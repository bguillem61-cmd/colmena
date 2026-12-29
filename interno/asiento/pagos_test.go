package asiento

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/merkle"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// cargarA pasa fichas de crédito a la cuenta de un nodo, que ya debe tener monedas.
func (b *banco) cargarA(n *redfalsa.Nodo, fichas int64) {
	b.t.Helper()
	v := new(big.Int).Mul(big.NewInt(fichas), libro.WeiPorFicha)
	a := cadena.Autorizacion{De: n.DirCuenta(), A: b.mem.Direccion("Caja"), Valor: v, Desde: b.reloj.ahora().Unix() - 10, Hasta: b.reloj.ahora().Unix() + 1000}
	rand.Read(a.Numero[:])
	r, err := cadena.ResumenDeAutorizacion(b.r.Red.CadenaID, b.mem.Direccion("Moneda"), "ENSAYO SIN VALOR", a)
	if err != nil {
		b.t.Fatal(err)
	}
	f, _ := cadena.FirmarResumen(n.Cuenta, r)
	if _, err := b.mem.TransferirConFirma(context.Background(), a.De, a.A, a.Valor, a.Desde, a.Hasta, a.Numero, f); err != nil {
		b.t.Fatal(err)
	}
}

func (b *banco) valeDe(n *redfalsa.Nodo, sirve *redfalsa.Nodo, turno uint64, pregunta int, fichas int64) tipos.Sobre {
	return redfalsa.Cerrar(n.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: b.r.Red.Contratos.Liquidador, Turno: turno, Cuenta: sobre.Dir(n.DirCuenta()),
		Nodo: sobre.Dir(sirve.Dir()), Pregunta: fmt.Sprintf("%064x", pregunta), Fichas: fichas})
}

// conMonedas deja pagada la época 0: los nodos tienen con qué recargar.
func (b *banco) conMonedas(n int) []*redfalsa.Nodo {
	b.t.Helper()
	nodos := b.nodos(n)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 80)
	return nodos
}

func (b *banco) credito(i int, n *redfalsa.Nodo) string {
	b.t.Helper()
	time.Sleep(frescoCargado + 50*time.Millisecond) // lo recargado se relee cada segundo de verdad
	c, d := b.get(i, "/v1/creditos/"+sobre.Dir(n.DirCuenta()))
	var v struct{ Credito *string }
	if json.Unmarshal(d, &v) != nil || c != 200 || v.Credito == nil {
		b.t.Fatalf("%d %s", c, d)
	}
	x, _ := new(big.Int).SetString(*v.Credito, 10)
	return new(big.Int).Quo(x, libro.WeiPorFicha).String()
}

// Lo que preguntan las puertas: crédito y si hay vale. También cuenta lo aceptado por otros puestos.
func TestCreditoYVale(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	e := b.proxima()
	desde, _ := b.r.Reglas.Turnos(e)
	b.cargarA(nodos[0], 1000)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	b.apagado[8].Store(true) // este no lo recibe: lo copiará
	f := b.entregar(b.valeDe(nodos[0], nodos[1], desde, 1, 400))
	b.apagado[8].Store(false)
	b.pasos(3, 2*time.Second)
	for i := range b.as {
		if c := b.credito(i, nodos[0]); c != "600" {
			t.Fatalf("puesto %d: %s fichas", i+1, c)
		}
		n, d := b.get(i, fmt.Sprintf("/v1/vales/%s/%064x", sobre.Dir(nodos[0].DirCuenta()), 1))
		var v struct {
			ID     string
			Final  bool
			Fichas int64
			Turno  uint64
		}
		if json.Unmarshal(d, &v) != nil || n != 200 || v.ID != f.ID || !v.Final || v.Fichas != 400 || v.Turno != desde {
			t.Fatalf("puesto %d: %d %s", i+1, n, d)
		}
	}
	for ruta, quiero := range map[string]int{
		"/v1/vales/" + sobre.Dir(nodos[0].DirCuenta()) + "/" + strings.Repeat("0", 64): 404,
		"/v1/vales/" + sobre.Dir(nodos[1].DirCuenta()) + fmt.Sprintf("/%064x", 1):      404,
		"/v1/vales/0x12/" + strings.Repeat("0", 64):                                    400,
		"/v1/creditos/nada": 400,
	} {
		if n, d := b.get(0, ruta); n != quiero {
			t.Errorf("%s: %d %s", ruta, n, d)
		}
	}
	if c := b.credito(0, nodos[2]); c != "0" {
		t.Fatal(c)
	}
	// Preguntar por miles de cuentas al azar no gasta las lecturas de la cadena que necesita el puesto.
	sin := 0
	for i := range 600 {
		_, d := b.get(1, fmt.Sprintf("/v1/creditos/0x%040x", i+1))
		if strings.Contains(string(d), "null") {
			sin++
		}
	}
	if sin == 0 {
		t.Fatal("no hay límite de lecturas")
	}
}

var fichas = func(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), libro.WeiPorFicha) }

// Una cuenta con crédito para dos respuestas manda veinte vales a la vez, a los nueve puestos y en distinto
// orden. Ningún puesto acepta más de lo que hay.
func TestGastarALaVezMasDeLoQueHay(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	e := b.proxima()
	b.reloj.en(b.r.Reglas.InicioEpoca(e)+3, 0)
	turno := b.r.Reglas.TurnoEn(b.reloj.ahora().Unix())
	b.cargarA(nodos[0], 2000)
	var g sync.WaitGroup
	for i := range 9 {
		for k := range 20 {
			g.Go(func() {
				b.post(i, "/v1/objetos", cuerpoSobre{b.valeDe(nodos[0], nodos[1], turno, (k*7+i*3)%20, 1000)}, nil)
			})
		}
	}
	g.Wait()
	for i, a := range b.as {
		if n := a.alm.valesPendientes(nodos[0].DirCuenta()); n.Cmp(fichas(2000)) != 0 {
			t.Fatalf("puesto %d: vales por %s con crédito para %s", i+1, n, fichas(2000))
		}
	}
	// Repartiendo con cuidado, tres vales llegan a finales con crédito para dos y sin que ningún puesto se
	// salte su regla: cada uno solo ve dos. Las cuentas cobran lo recargado y nada más.
	lista := nodos[2]
	b.cargarA(lista, 2000)
	var finales []tipos.Final
	for k, ps := range [][]int{{0, 1, 2, 3, 4, 5}, {3, 4, 5, 6, 7, 8}, {0, 1, 2, 6, 7, 8}} {
		f := b.acuses(b.valeDe(lista, nodos[1], turno, 50+k, 1000), ps...)
		if len(f.Acuses) != 6 {
			t.Fatalf("vale %d: %d acuses", k, len(f.Acuses))
		}
		finales = append(finales, f)
	}
	for _, f := range finales {
		for i := range 9 {
			if c, x := b.post(i, "/v1/finales", f, nil); c != 200 {
				t.Fatalf("puesto %d: %d %v", i+1, c, x)
			}
		}
	}
	b.epoca(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if len(r.Usados) != 1 || r.Usados[0].Cuenta != lista.DirCuenta() || r.Usados[0].Uso.Cmp(fichas(2000)) != 0 || r.Uso.Cmp(fichas(2000)) != 0 {
		t.Fatalf("uso %s, cuentas %+v", r.Uso, r.Usados)
	}
}

// Seis puestos mentirosos dan acuse a cinco vales con crédito para dos. Son finales, así que todos los
// guardan, pero las cuentas no gastan más de lo recargado: ni se destruye ni se paga de más.
func TestSeisPuestosAceptanDeMas(t *testing.T) {
	b := nuevoBanco(t, func(o *redfalsa.Opciones, _ *banco) { o.Fin = 0 })
	nodos := b.conMonedas(3)
	paga, sirve := nodos[0], nodos[1]
	e := b.proxima()
	desde, _ := b.r.Reglas.Turnos(e)
	b.cargarA(paga, 2000)
	for _, n := range nodos {
		b.entregar(n.Alta(desde, 4))
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	for k := range 5 {
		s := b.valeDe(paga, sirve, desde, 1+k, 1000)
		c, _ := sobre.B64.DecodeString(s.C)
		f := enlace.FinalCompleto{Final: tipos.Final{ID: sobre.ID(c), T: s.T}, Sobre: &s}
		for i := range 6 {
			f.Acuses = append(f.Acuses, redfalsa.Cerrar(b.r.Puestos[i], tipos.TAcuse, tipos.Acuse{V: 1, Red: b.r.Red.Contratos.Liquidador, T: s.T, ID: f.ID, Ms: b.reloj.ahora().UnixMilli()}))
		}
		for i := range 9 {
			if c, x := b.post(i, f.Ruta(), f, nil); c != 200 {
				t.Fatalf("puesto %d: %d %v", i+1, c, x)
			}
		}
	}
	for i, a := range b.as {
		if n := a.alm.valesPendientes(paga.DirCuenta()); n.Cmp(fichas(5000)) != 0 {
			t.Fatalf("puesto %d: cuenta %s pendientes", i+1, n)
		}
		if c, x := b.post(i, "/v1/objetos", cuerpoSobre{b.valeDe(paga, sirve, desde, 99, 1)}, nil); c != 402 || x.Error != "sin_saldo" {
			t.Fatalf("puesto %d: lo copiado de otros también gasta crédito: %d %v", i+1, c, x)
		}
	}
	b.epoca(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if r.Uso.Cmp(fichas(2000)) != 0 || len(r.Usados) != 1 || r.Usados[0].Uso.Cmp(r.Usados[0].Cargado) != 0 {
		t.Fatalf("uso %s, cuentas %+v", r.Uso, r.Usados)
	}
	for _, p := range r.Pagos {
		quiero := new(big.Int)
		if p.Cuenta == sirve.DirCuenta() {
			quiero = fichas(1400) // el 70 % de lo cobrado de verdad
		}
		if p.Uso.Cmp(quiero) != 0 {
			t.Fatalf("a %s le tocan %s por contestar, se esperaba %s", p.Cuenta, p.Uso, quiero)
		}
	}
	if v, err := b.comprobador().Epoca(context.Background(), e); err != nil || !v.Coincide {
		t.Fatalf("%v %+v", err, v)
	}
	// Lo que no se cobró entonces no se cobra después de otra recarga.
	b.cargarA(paga, 1000)
	for i := range b.as {
		if c := b.credito(i, paga); c != "1000" {
			t.Fatalf("puesto %d: crédito %s", i+1, c)
		}
	}
}

// Un servidor lleva tres puestos: justo los que hacen falta para vetar. Está apagado mientras se propone y se
// publica una época, y cuando vuelve quien paga ya ha recargado otra vez. Una lectura posterior no prueba que
// el informe sea falso: no se veta, tampoco si los demás servidores han caído y nadie enseña la propuesta.
func TestRecargarDuranteLaVentana(t *testing.T) {
	for nombre, solo := range map[string]bool{"vuelve un servidor": false, "solo queda ese servidor": true} {
		t.Run(nombre, func(t *testing.T) {
			b := nuevoBanco(t)
			ctx := context.Background()
			nodos := b.conMonedas(3)
			e := b.proxima()
			desde, _ := b.r.Reglas.Turnos(e)
			b.cargarA(nodos[0], 3000)
			b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
			if f := b.entregar(b.valeDe(nodos[0], nodos[1], desde, 1, 700)); len(f.Acuses) != 9 {
				t.Fatal(len(f.Acuses))
			}
			b.epoca(e, nodos)
			b.pasos(2, time.Second)
			b.madurar(e)
			uno, otros := []int{0, 3, 6}, []int{1, 2, 4, 5, 7, 8}
			poner := func(l []int, apagado bool) {
				for _, i := range l {
					b.apagado[i].Store(apagado)
				}
			}
			poner(uno, true)
			for i := 0; ; i++ {
				if p, _ := b.mem.Pendiente(ctx); p.Hay && p.Informe.Epoca == e {
					break
				}
				if i > 120 {
					t.Fatal("no se publica")
				}
				b.pasos(1, time.Second)
			}
			b.cargarA(nodos[0], 100)
			poner(uno, false)
			if solo {
				poner(otros, true)
			} else if f := b.entregar(b.valeDe(nodos[0], nodos[1], b.r.Reglas.TurnoEn(b.reloj.ahora().Unix()), 2, 50)); len(f.Acuses) != 9 {
				t.Fatal(len(f.Acuses))
			}
			b.hastaPagada(e, 200)
			if v, _ := b.mem.Vetos(ctx, e); v != 0 {
				t.Fatalf("un informe honrado se ha vetado %d veces", v)
			}
			poner(otros, false)
			b.pasos(4, 2*time.Second)
			b.iguales(e)
			for i, a := range b.as {
				if u := a.alm.usadoAntes(nodos[0].DirCuenta(), e+1); u.Cmp(fichas(700)) != 0 {
					t.Fatalf("puesto %d: gastado %s", i+1, u)
				}
			}
		})
	}
}

// A un puesto le piden firmar una época cuando todavía no ha apuntado lo gastado en la anterior.
func TestFirmarSinHaberApuntadoLoGastado(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	ctx := context.Background()
	var es []uint32
	b.cargarA(nodos[0], 1000)
	for k := range 2 { // dos épocas seguidas; en la segunda ya solo quedan 300 fichas
		e := b.proxima()
		es = append(es, e)
		desde, _ := b.r.Reglas.Turnos(e)
		b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
		f := b.acuses(b.valeDe(nodos[0], nodos[1], desde, 10+k, 700-400*int64(k)), todos()...)
		if len(f.Acuses) != 9 {
			t.Fatal(k, len(f.Acuses))
		}
		enParalelo(ctx, 9, 9, func(i int) error { b.post(i, "/v1/finales", f, nil); return nil })
		b.epoca(e, nodos)
	}
	b.pasos(3, time.Second)
	b.madurar(es[1])
	// El puesto 5 contesta, pero no da ninguna vuelta por su cuenta: nunca llega a mirar qué se ha pagado.
	for i := 0; ; i++ {
		if n, _ := b.mem.ProximaEpoca(ctx); n > es[1] {
			break
		}
		if i > 250 {
			t.Fatal("no se paga")
		}
		for j, a := range b.as {
			if j != 4 {
				a.Paso(ctx)
			}
		}
		b.reloj.mas(time.Second)
	}
	if hay, _ := b.as[4].alm.contador("pagadas"); hay > uint64(es[0]) {
		t.Log("el puesto 5 ya había apuntado la primera")
	}
	s, hay := b.as[4].alm.propuesta(es[1], b.publicado(es[1]))
	if !hay {
		t.Fatalf("el puesto 5 no firmó la segunda época: %+v", b.as[4].Estado().Problemas)
	}
	var p tipos.Propuesta
	if _, err := sobre.AbrirEn(s, tipos.TPropuesta, &p); err != nil || p.Uso != new(big.Int).Mul(big.NewInt(300), libro.WeiPorFicha).String() {
		t.Fatal(err, p.Uso)
	}
}

// publicado da el resumen (datos) con el que se pagó una época.
func (b *banco) publicado(e uint32) []byte {
	b.t.Helper()
	s, _, err := b.as[0].alm.epoca(e)
	if err != nil {
		b.t.Fatal(err)
	}
	d, err := hex.DecodeString(s.Datos)
	if err != nil {
		b.t.Fatal(err)
	}
	return d
}

// Quien propone miente a un puesto que solo copió el vale y no leyó la recarga: declara una muy pequeña. Ese
// puesto la firma, pero la raíz lleva el sello del texto entero: cuando se paga el informe honrado sabe que el
// suyo no es el pagado. Todos acaban con el mismo texto y el mismo gasto, también en un ensayo.
func TestProponenteMiente(t *testing.T) {
	b := nuevoBanco(t)
	ctx := context.Background()
	nodos := b.conMonedas(3)
	e := b.proxima()
	desde, _ := b.r.Reglas.Turnos(e)
	b.cargarA(nodos[0], 3000)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	victima := (proponente(e, 0) + 4) % 9
	b.apagado[victima].Store(true)
	if f := b.entregar(b.valeDe(nodos[0], nodos[1], desde, 1, 700)); len(f.Acuses) != 8 {
		t.Fatal(len(f.Acuses))
	}
	b.apagado[victima].Store(false)
	b.epoca(e, nodos)
	b.pasos(3, 2*time.Second)
	b.madurar(e)
	b.pasos(1, 0)
	k := b.as[victima].intento(e, b.reloj.ahora().Unix())
	quien := proponente(e, k)
	if quien == victima {
		t.Fatal("la prueba necesita que proponga otro")
	}
	a := b.as[(victima+1)%9]
	l, ids, err := a.misCerrados(e)
	if err != nil {
		t.Fatal(err)
	}
	buenas, _, _, err := a.calcularMias(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	var s tipos.Sobre
	for n := 1; ; n++ { // la mentira que quede delante de la verdad al ordenar los textos guardados
		if n > 2000 {
			t.Fatal("ninguna queda delante")
		}
		g := []tipos.Cargado{{Cuenta: sobre.Dir(nodos[0].DirCuenta()), Cargado: fmt.Sprint(n)}}
		x, err := a.calcular(ctx, e, l, g)
		if err != nil {
			t.Fatal(err)
		}
		if x.Raiz == buenas.Raiz {
			t.Fatal("la raíz no dice nada de lo gastado")
		}
		if bytes.Compare(x.Datos[:], buenas.Datos[:]) < 0 {
			s = redfalsa.Cerrar(b.r.Puestos[quien], tipos.TPropuesta, tipos.Propuesta{V: 1, Red: b.r.Red.Contratos.Liquidador, Epoca: e, Intento: k, Finales: ids, Cargados: g,
				U: x.Unidades.String(), Uso: x.Uso.String(), Raiz: hex.EncodeToString(x.Raiz[:]), Datos: hex.EncodeToString(x.Datos[:])})
			break
		}
	}
	for i := range 9 {
		c, x := b.post(i, "/v1/propuestas", cuerpoSobre{s}, nil)
		if i == victima && c != 200 || i != victima && (c != 409 || x.Error != "cargados") {
			t.Fatalf("puesto %d (engañado: %v): %d %v", i+1, i == victima, c, x)
		}
	}
	b.hastaPagada(e, 200)
	b.pasos(4, 2*time.Second)
	r := b.iguales(e)
	for i, a := range b.as {
		if u := a.alm.usadoAntes(nodos[0].DirCuenta(), e+1); u.Cmp(fichas(700)) != 0 {
			t.Fatalf("puesto %d (engañado: %v): apunta un gasto de %s y se pagó %s", i+1, i == victima, u, fichas(700))
		}
	}
	// Cualquiera puede presentar el sello para cobrarlo: no da monedas ni mérito, y con otra cantidad no vale.
	h := sha256.Sum256(append([]byte("rv1/sello"), r.Datos[:]...))
	d := common.BytesToAddress(h[12:])
	prueba, err := r.Arbol.Prueba(d)
	if err != nil {
		t.Fatal(err)
	}
	cobrar := func(n int64) error {
		_, err := b.mem.Cobrar(ctx, []cadena.Cobro{{Pago: merkle.Pago{Epoca: e, Cuenta: d, Nuevas: big.NewInt(n), Uso: new(big.Int)}, Prueba: prueba}})
		return err
	}
	if cobrar(1) == nil {
		t.Fatal("el sello ha cobrado una moneda")
	}
	if err := cobrar(0); err != nil {
		t.Fatal(err)
	}
	n, _ := b.mem.Semanas(ctx, d)
	v, _ := b.mem.Saldo(ctx, d)
	if n != 0 || v.Sign() != 0 {
		t.Fatalf("el sello tiene %d épocas cobradas y %s monedas", n, v)
	}
}

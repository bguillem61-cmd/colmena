//go:build pruebas

package puerta

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"math/big"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/merkle"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// caja de pruebas: la cadena de memoria, que cumple las reglas de los contratos, y cuentas con monedas.
type cajaPruebas struct {
	t        *testing.T
	red      *falsos.Red
	m        *cadena.Memoria
	moneda   cartera.Moneda
	entregas atomic.Int64 // veces que alguna puerta ha llegado a enviar
	lecturas atomic.Int64
	comision atomic.Int64 // lo que queda para comisiones, en gwei
	tarda    time.Duration
}

const nombreMoneda = "ENSAYO SIN VALOR"

func dirDe(k *ecdsa.PrivateKey) common.Address { return crypto.PubkeyToAddress(k.PublicKey) }

// nuevaCaja crea la moneda (de ensayo) y paga una época a esas cuentas a partes iguales.
func nuevaCaja(t *testing.T, red *falsos.Red, cuentas ...*ecdsa.PrivateKey) *cajaPruebas {
	t.Helper()
	ctx := context.Background()
	ahora := time.Now().Unix()
	var sillas [9]*ecdsa.PrivateKey
	c := cadena.ConfigMemoria{CadenaID: red.Red.CadenaID, Nombre: nombreMoneda, Simbolo: "ENSAYO", Empresa: common.HexToAddress("0xe0"),
		Ahora: ahora - 100, Genesis: ahora - 99, Dia: 1, Fin: ahora + 30*86400}
	c.Contratos.Liquidador = red.Red.Contratos.Liquidador
	for i := range sillas {
		sillas[i] = falsos.Clave()
		c.Asientos[i] = dirDe(sillas[i])
	}
	m, err := cadena.NuevaMemoria(c)
	no := func(err error) {
		if err != nil {
			t.Helper()
			t.Fatal(err)
		}
	}
	no(err)
	no(m.PonerHora(ahora - 50))
	u, err := m.Presupuesto(ctx, 0)
	no(err)
	parte := new(big.Int).Quo(new(big.Int).Mul(u, big.NewInt(17)), big.NewInt(int64(len(cuentas))))
	var pagos []merkle.Pago
	for _, k := range cuentas {
		pagos = append(pagos, merkle.Pago{Epoca: 0, Cuenta: dirDe(k), Nuevas: parte, Uso: new(big.Int)})
	}
	a, err := merkle.Nuevo(pagos)
	no(err)
	inf := cadena.Informe{Epoca: 0, U: u, Uso: new(big.Int), Raiz: a.Raiz()}
	res, err := m.ResumenInforme(ctx, inf)
	no(err)
	var f [9][]byte
	for i := range 6 {
		f[i], err = cadena.FirmarResumen(sillas[i], res)
		no(err)
	}
	_, err = m.Publicar(ctx, inf, f)
	no(err)
	no(m.PonerHora(ahora - 40))
	_, err = m.Finalizar(ctx)
	no(err)
	var cobros []cadena.Cobro
	for _, p := range pagos {
		h, err := a.Prueba(p.Cuenta)
		no(err)
		cobros = append(cobros, cadena.Cobro{Pago: p, Prueba: h})
	}
	_, err = m.Cobrar(ctx, cobros)
	no(err)
	no(m.PonerHora(ahora))
	x := &cajaPruebas{t: t, red: red, m: m, moneda: cartera.Moneda{CadenaID: red.Red.CadenaID, Liquidador: common.HexToAddress(red.Red.Contratos.Liquidador), Contrato: m.Direccion("Moneda"), Nombre: nombreMoneda}}
	x.comision.Store(1e9) // 1 ETH
	return x
}

func (c *cajaPruebas) Ahora(ctx context.Context) (int64, error) {
	c.lecturas.Add(1)
	return c.m.Ahora(ctx)
}
func (c *cajaPruebas) Saldo(ctx context.Context, d common.Address) (*big.Int, error) {
	c.lecturas.Add(1)
	return c.m.Saldo(ctx, d)
}
func (c *cajaPruebas) TransferirConFirma(ctx context.Context, de, a common.Address, v *big.Int, desde, hasta int64, n [32]byte, f []byte) (string, error) {
	time.Sleep(c.tarda)
	tx, err := c.m.TransferirConFirma(ctx, de, a, v, desde, hasta, n, f)
	if err == nil {
		c.entregas.Add(1)
	}
	return tx, err
}

func (c *cajaPruebas) en(cf *Config) {
	cf.Recargas = &ConfigRecargas{Cadena: c, Moneda: func(context.Context) (cartera.Moneda, common.Address, error) {
		return c.moneda, c.m.Direccion("Caja"), nil
	},
		Comision: func(context.Context) (*big.Int, error) {
			return new(big.Int).Mul(big.NewInt(c.comision.Load()), big.NewInt(1e9)), nil
		}}
}

func (c *cajaPruebas) cargado(k *ecdsa.PrivateKey) *big.Int {
	n, err := c.m.Cargado(context.Background(), dirDe(k))
	if err != nil {
		c.t.Fatal(err)
	}
	return n
}

func monedas(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), moneda18) }

// firmar hace lo que hace el programa de una persona.
func (c *cajaPruebas) firmar(k *ecdsa.PrivateKey, v *big.Int, a common.Address, dura time.Duration) enlace.Recarga {
	c.t.Helper()
	ahora, _ := c.m.Ahora(context.Background())
	e, err := cartera.Autorizar(k, c.moneda, a, v, ahora, dura)
	if err != nil {
		c.t.Fatal(err)
	}
	b, _ := json.Marshal(e)
	var q enlace.Recarga
	if err := json.Unmarshal(b, &q); err != nil {
		c.t.Fatal(err)
	}
	return q
}

func (c *cajaPruebas) recarga(k *ecdsa.PrivateKey, n int64) enlace.Recarga {
	return c.firmar(k, monedas(n), c.m.Direccion("Caja"), cartera.MaxValidez)
}

func (x *prueba) recargar(q enlace.Recarga) (enlace.RespuestaRecarga, string) {
	var r enlace.RespuestaRecarga
	return r, codigo(x.pedir("POST", "/v1/recargas", q, &r))
}

func TestRecargarPorUnaPuerta(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	k, otra := falsos.Clave(), falsos.Clave()
	c := nuevaCaja(t, red, k, otra)
	x := montar(t, red, c.en)
	y := montar(t, red, c.en) // otra puerta

	// Repetir la misma petición, diez a la vez por dos puertas, recarga una sola vez y a todos les va bien.
	c.tarda = 100 * time.Millisecond
	q := c.recarga(k, 5)
	var g sync.WaitGroup
	for i := range 10 {
		p := x
		if i%2 == 1 {
			p = y
		}
		g.Go(func() {
			if _, mal := p.recargar(q); mal != "" {
				t.Error("repetida a la vez:", mal)
			}
		})
	}
	g.Wait()
	if c.cargado(k).Cmp(monedas(5)) != 0 || c.entregas.Load() != 1 {
		t.Fatalf("recargado %s en %d entregas", c.cargado(k), c.entregas.Load())
	}
	c.tarda = 0
	r1, _ := x.recargar(q)
	r2, _ := y.recargar(q)
	if r1.Tx == "" && r2.Tx == "" {
		t.Fatal("la puerta que la entregó recuerda la transacción")
	}
	// Una puerta recién arrancada no recuerda nada, y tampoco hace daño.
	z := montar(t, red, c.en)
	if r, mal := z.recargar(q); mal != "" || r.Tx != "" || c.cargado(k).Cmp(monedas(5)) != 0 {
		t.Fatal(r, mal)
	}

	// Lo falso se rechaza antes de gastar ni una lectura de la cadena.
	buena := c.recarga(k, 7)
	for nombre, cambiar := range map[string]func(q *enlace.Recarga){
		"otra cantidad":   func(q *enlace.Recarga) { q.Valor = monedas(8).String() },
		"otra cuenta":     func(q *enlace.Recarga) { q.De = falsos.Dir(otra) },
		"otro número":     func(q *enlace.Recarga) { q.Numero = "0x" + strings.Repeat("ab", 32) },
		"más plazo":       func(q *enlace.Recarga) { q.Hasta++ },
		"firma inventada": func(q *enlace.Recarga) { q.Firma = "0x" + strings.Repeat("11", 64) + "1b" },
		"otro destino":    func(q *enlace.Recarga) { *q = c.firmar(k, monedas(7), dirDe(otra), cartera.MaxValidez) },
		"de otra red": func(q *enlace.Recarga) {
			m := c.moneda
			c.moneda.Contrato = dirDe(otra)
			*q = c.recarga(k, 7)
			c.moneda = m
		},
	} {
		q := buena
		cambiar(&q)
		l := c.lecturas.Load()
		if _, mal := x.recargar(q); mal != "firma" {
			t.Errorf("%s: %q", nombre, mal)
		}
		if nombre != "otro destino" && nombre != "de otra red" && c.lecturas.Load() != l {
			t.Errorf("%s: ha leído la cadena", nombre)
		}
	}
	for nombre, q := range map[string]enlace.Recarga{
		"sin firma": {De: buena.De, Valor: buena.Valor, Desde: 1, Hasta: 2, Numero: buena.Numero},
		"negativa":  {De: buena.De, Valor: "-1", Desde: 1, Hasta: 2, Numero: buena.Numero, Firma: buena.Firma},
		"vacía":     {},
	} {
		if _, mal := x.recargar(q); mal != "recarga" {
			t.Errorf("%s: %q", nombre, mal)
		}
	}
	for _, v := range []*big.Int{big.NewInt(1), new(big.Int).Sub(monedas(1), big.NewInt(1)), new(big.Int).Add(monedas(1000), big.NewInt(1))} {
		if _, mal := x.recargar(c.firmar(k, v, c.m.Direccion("Caja"), cartera.MaxValidez)); mal != "cantidad" {
			t.Errorf("%s: %q", v, mal)
		}
	}
	pobre := falsos.Clave()
	if _, mal := x.recargar(c.recarga(pobre, 1)); mal != "sin_saldo" {
		t.Fatal(mal)
	}
	if _, mal := x.recargar(c.firmar(k, monedas(1), c.m.Direccion("Caja"), 10*time.Second)); mal != "caducada" {
		t.Fatal(mal)
	}
	if c.cargado(k).Cmp(monedas(5)) != 0 {
		t.Fatal("algo de lo anterior ha movido monedas")
	}
	// Sin configurar, la puerta lo dice.
	n := montar(t, red, nil)
	if _, mal := n.recargar(buena); mal != "sin_recargas" {
		t.Fatal(mal)
	}
}

// Los accesos a la cadena no van a la vez: el de esta puerta puede ir unos segundos por detrás del que usó quien firma.
func TestRecargaConLaCadenaPorDetras(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	k := falsos.Clave()
	c := nuevaCaja(t, red, k)
	x := montar(t, red, c.en)
	ahora, _ := c.m.Ahora(context.Background())
	firmar := func(adelanto int64) enlace.Recarga {
		e, err := cartera.Autorizar(k, c.moneda, c.m.Direccion("Caja"), monedas(1), ahora+adelanto, cartera.MaxValidez)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(e)
		var q enlace.Recarga
		if err := json.Unmarshal(b, &q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	if _, mal := x.recargar(firmar(20)); mal != "" {
		t.Fatal("con veinte segundos de retraso:", mal)
	}
	// Con mucho retraso no se puede, pero tampoco se dice que haya caducado, y no le gasta sus tres de la hora.
	q := firmar(300)
	for range 5 {
		if _, mal := x.recargar(q); mal != "cadena" {
			t.Fatal(mal)
		}
	}
	if err := c.m.PonerHora(ahora + 301); err != nil {
		t.Fatal(err)
	}
	if _, mal := x.recargar(q); mal != "" {
		t.Fatal("la misma, un rato después:", mal)
	}
}

// La cartera de servicio nunca baja de lo que se guarda para publicar las cuentas, y nadie puede vaciarla.
func TestNadieVaciaLaCarteraDeServicio(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	k, otra := falsos.Clave(), falsos.Clave()
	c := nuevaCaja(t, red, k, otra)
	var adelanto atomic.Int64
	x := montar(t, red, func(cf *Config) {
		c.en(cf)
		cf.Ahora = func() time.Time { return red.Reloj.Ahora().Add(time.Duration(adelanto.Load())) }
	})
	c.comision.Store(3e4 - 1) // un gwei menos de 0,00003 ETH
	q := c.recarga(k, 1)
	for range 5 { // no es culpa de quien recarga: no le gasta sus tres de la hora
		if _, mal := x.recargar(q); mal != "sin_comision" {
			t.Fatal(mal)
		}
	}
	if c.entregas.Load() != 0 {
		t.Fatal("ha gastado comisión estando bajo mínimos")
	}
	c.comision.Store(3e4)
	if _, mal := x.recargar(q); mal != "" {
		t.Fatal("la misma, cuando ya se puede:", mal)
	}
	for range 2 {
		if _, mal := x.recargar(c.recarga(k, 1)); mal != "" {
			t.Fatal(mal)
		}
	}
	if _, mal := x.recargar(c.recarga(k, 1)); mal != "espera" {
		t.Fatal("cuarta en una hora:", mal)
	}
	if _, mal := x.recargar(c.recarga(otra, 1)); mal != "" {
		t.Fatal("otra cuenta no tiene la culpa:", mal)
	}
	adelanto.Store(int64(time.Hour + time.Second))
	if _, mal := x.recargar(c.recarga(k, 1)); mal != "" {
		t.Fatal("pasada la hora:", mal)
	}
	if n := c.entregas.Load(); n != 5 {
		t.Fatal(n, "entregas")
	}
}

// inagotable es una cadena donde todo el mundo tiene monedas: sirve para contar cuánto se llega a gastar.
type inagotable struct {
	n    atomic.Int64
	mal  error
	mu   sync.Mutex
	hubo map[common.Address]int // a la vez
	max  int
}

func (*inagotable) Ahora(context.Context) (int64, error)                    { return 1000, nil }
func (*inagotable) Saldo(context.Context, common.Address) (*big.Int, error) { return monedas(1e6), nil }
func (i *inagotable) TransferirConFirma(_ context.Context, de, _ common.Address, _ *big.Int, _, _ int64, _ [32]byte, _ []byte) (string, error) {
	i.mu.Lock()
	i.hubo[de]++
	i.max = max(i.max, i.hubo[de])
	i.mu.Unlock()
	time.Sleep(time.Millisecond)
	i.mu.Lock()
	i.hubo[de]--
	i.mu.Unlock()
	if i.mal != nil {
		return "", i.mal
	}
	i.n.Add(1)
	return "0x1", nil
}

// Una avalancha de recargas buenas, de muchas cuentas y muchas redes, choca con los tres topes.
func TestAvalanchaDeRecargas(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) { c.Red.Perfil.Nombre = "ensayo-publico" }) // en local no se cuenta por red de origen
	cad := &inagotable{hubo: map[common.Address]int{}}
	g := nuevasRecargas(x.p, ConfigRecargas{Cadena: cad, Comision: func(context.Context) (*big.Int, error) { return big.NewInt(1e18), nil }})
	lanzar := func(cuenta, numero int, red netip.Prefix) *enlace.Fallo {
		e := cartera.Envio{Autorizacion: cadena.Autorizacion{De: common.BigToAddress(big.NewInt(int64(cuenta + 1))), Valor: monedas(1), Desde: 1, Hasta: 1500}}
		big.NewInt(int64(numero + 1)).FillBytes(e.Numero[:])
		h, nueva, mal := g.apuntar(e, red)
		if mal != nil {
			return mal
		}
		if nueva {
			g.entregar(context.Background(), e, h, red)
		}
		<-h.lista
		return h.mal
	}
	origen := func(i int) netip.Prefix {
		return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
	}
	n := 0
	for i := range 60 { // una sola red, sesenta cuentas
		if lanzar(i, i, origen(1)) == nil {
			n++
		}
	}
	if n != recargasPorRed {
		t.Fatal("de una red:", n)
	}
	var w sync.WaitGroup
	for i := range 2000 { // quinientas cuentas desde quinientas redes, cuatro cada una, a la vez
		w.Go(func() { lanzar(1000+i%500, 1000+i, origen(100+i%500)) })
	}
	w.Wait()
	if got := cad.n.Load(); got != recargasPorDia {
		t.Fatalf("entregadas %d, el tope del día son %d", got, recargasPorDia)
	}
	if cad.max != 1 {
		t.Fatal("dos recargas de la misma cuenta a la vez")
	}
}

// Si la cadena no contesta o la transacción no llega a constar, repetir la petición lo arregla.
func TestRecargaSinConfirmar(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	cad := &inagotable{hubo: map[common.Address]int{}, mal: &cadena.ErrSinConfirmar{Tx: []string{"0xa", "0xb"}}}
	g := nuevasRecargas(x.p, ConfigRecargas{Cadena: cad, Comision: func(context.Context) (*big.Int, error) { return big.NewInt(1e18), nil }})
	e := cartera.Envio{Autorizacion: cadena.Autorizacion{De: common.HexToAddress("0x1"), Valor: monedas(1), Desde: 1, Hasta: 1500}}
	hacer := func() *recargaHecha {
		h, nueva, mal := g.apuntar(e, netip.Prefix{})
		if mal != nil {
			t.Fatal(mal)
		}
		if nueva {
			g.entregar(context.Background(), e, h, netip.Prefix{})
		}
		return h
	}
	if h := hacer(); h.mal != nil || h.r.Tx != "0xb" || !h.r.SinConfirmar {
		t.Fatalf("%+v", h)
	}
	cad.mal = errors.Join(cadena.ErrAutorizacionUsada) // ya había entrado
	if h := hacer(); h.mal != nil || h.r.Tx != "0xb" || h.r.SinConfirmar {
		t.Fatalf("%+v", h)
	}
	if h := hacer(); h.r.Tx != "0xb" || g.total != 1 {
		t.Fatalf("%+v, cuentan %d", h, g.total)
	}
	cad.mal = errors.New("sin internet")
	e.Numero[0] = 1
	for range 5 {
		if h := hacer(); h.mal != errSinCadena {
			t.Fatalf("%+v", h)
		}
	}
	if g.total != 1 || len(g.cuenta[e.De]) != 1 {
		t.Fatal("un fallo de la cadena no gasta las recargas de nadie")
	}
}

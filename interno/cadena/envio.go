package cadena

// Envío de transacciones: se firman aquí, se mandan a todos los puntos y se espera a que la mayoría
// diga que ya están dentro. Si tardan, se repiten ofreciendo un poco más de comisión.

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	esperaMinado = 20 * time.Second // antes de repetir con más comisión
	maxIntentos  = 6
	maxGas       = 32_000_000 // tope de gas de una transacción
)

// tarifaMaxima: si la red pide más que esto por unidad de gas, se espera a otro momento.
var tarifaMaxima = big.NewInt(50_000_000_000) // 50 gwei; lo normal son 0,02

// ErrComisionAlta: la red está saturada y no merece la pena enviar ahora.
var ErrComisionAlta = errors.New("ahora mismo la comisión de la red es demasiado alta; se volverá a probar más tarde")

// Recibo es lo que queda en la cadena de una transacción.
type Recibo struct {
	Tx       string         `json:"tx"`
	Bloque   uint64         `json:"bloque"`
	Bien     bool           `json:"bien"`
	Gas      uint64         `json:"gas"`
	Precio   *big.Int       `json:"precio"`   // wei por unidad de gas
	Contrato common.Address `json:"contrato"` // si la transacción crea uno
}

// Coste en wei de la transacción.
func (r Recibo) Coste() *big.Int {
	return new(big.Int).Mul(new(big.Int).SetUint64(r.Gas), r.Precio)
}

type emisor struct {
	g     *grupo
	clave *ecdsa.PrivateKey
	quien common.Address

	turno  chan struct{} // una transacción cada vez: así el número de orden siempre es el que toca
	sigue  uint64        // primer número de orden que sabemos libre
	espera time.Duration
}

func nuevoEmisor(g *grupo, clave *ecdsa.PrivateKey) *emisor {
	return &emisor{g: g, clave: clave, quien: crypto.PubkeyToAddress(clave.PublicKey), espera: esperaMinado, turno: make(chan struct{}, 1)}
}

func (c *Cliente) mandar(ctx context.Context, contrato, metodo string, args ...any) (string, error) {
	if c.em == nil {
		return "", ErrSoloLectura
	}
	d, err := empaquetar(contrato, metodo, args...)
	if err != nil {
		return "", err
	}
	a := c.dirs[contrato]
	r, err := c.em.enviar(ctx, mensaje{a: &a, datos: d})
	return r.Tx, err
}

// insistir dice cuántas veces mirar si otro ya había hecho lo mismo. Con lecturas guardadas un momento
// puede hacer falta esperar al siguiente bloque para verlo.
func (c *Cliente) insistir() int {
	if c.g.frescor == 0 {
		return 1
	}
	return 4
}

// mensaje es una transacción sin número de orden ni tarifas.
type mensaje struct {
	a     *common.Address // nil = crear un contrato
	datos []byte
	valor *big.Int // ETH que se manda, en wei; nil = nada
}

func (e *emisor) argumentos(m mensaje) map[string]any {
	r := map[string]any{"from": e.quien, "input": hexutil.Bytes(m.datos)}
	if m.a != nil {
		r["to"] = *m.a
	}
	if m.valor != nil {
		r["value"] = (*hexutil.Big)(m.valor)
	}
	return r
}

// estimar calcula el gas. Si el contrato no acepta la operación, aquí se sabe sin gastar nada.
func (e *emisor) estimar(ctx context.Context, m mensaje) (uint64, error) {
	if m.a != nil && len(m.datos) > 0 {
		b, err := e.g.ultimo(ctx)
		if err != nil {
			return 0, err
		}
		if _, err := e.g.ver(ctx, b.numero, e.quien, *m.a, m.datos); err != nil {
			return 0, err
		}
	}
	var ultimo error
	for i := range rondasLectura {
		if i > 0 {
			if err := dormir(ctx, 300*time.Millisecond<<(i-1)); err != nil {
				return 0, err
			}
		}
		type r struct {
			gas uint64
			no  *Rechazo
		}
		l, err := ordenados(ctx, e.g, func(ctx context.Context, p *punto) (r, error) {
			b, err := p.llamar(ctx, 2*e.g.plazo, e.g.cadenaID, "eth_estimateGas", e.argumentos(m), "latest")
			if no, si := EsRechazo(err); si {
				return r{no: no}, nil
			}
			if err != nil {
				return r{}, err
			}
			n, err := numeroHex(b)
			if err != nil || !n.IsUint64() {
				return r{}, errors.New("gas mal escrito")
			}
			return r{gas: n.Uint64()}, nil
		}, func([]r) bool { return false })
		if err != nil {
			ultimo = err
			continue
		}
		var noes []*Rechazo
		var gas []uint64
		for _, x := range l {
			if x.no != nil {
				noes = append(noes, x.no)
			} else {
				gas = append(gas, x.gas)
			}
		}
		if len(noes) >= e.g.q {
			return 0, noes[0]
		}
		if len(gas) >= e.g.q {
			return elegir(gas, e.g.q), nil
		}
		ultimo = ErrSinMayoria
	}
	return 0, ultimo
}

// elegir devuelve el q-ésimo más alto.
func elegir(l []uint64, q int) uint64 {
	c := append([]uint64(nil), l...)
	for i := range c {
		for j := i + 1; j < len(c); j++ {
			if c[j] > c[i] {
				c[i], c[j] = c[j], c[i]
			}
		}
	}
	return c[q-1]
}

type tarifas struct{ propina, tope *big.Int }

func (e *emisor) tarifas(ctx context.Context, antes *tarifas) (tarifas, error) {
	b, err := e.g.ultimo(ctx)
	if err != nil {
		return tarifas{}, err
	}
	if b.base.Cmp(tarifaMaxima) > 0 {
		return tarifas{}, ErrComisionAlta
	}
	propina, err := e.g.numeroQ(ctx, "eth_maxPriorityFeePerGas")
	if err != nil {
		if ctx.Err() != nil {
			return tarifas{}, ctx.Err()
		}
		propina = new(big.Int) // en esta red la propina es opcional
	}
	if techo := new(big.Int).Add(b.base, big.NewInt(2_000_000_000)); propina.Cmp(techo) > 0 {
		propina = techo
	}
	t := tarifas{propina: propina}
	if antes != nil {
		// Para sustituir a la anterior hay que ofrecer al menos un 10 % más en las dos cosas.
		sube := func(n *big.Int) *big.Int {
			x := new(big.Int).Mul(n, big.NewInt(130))
			return x.Div(x, big.NewInt(100)).Add(x, big.NewInt(1_000_000))
		}
		if m := sube(antes.propina); m.Cmp(t.propina) > 0 {
			t.propina = m
		}
		t.tope = sube(antes.tope)
	}
	n := new(big.Int).Add(new(big.Int).Lsh(b.base, 1), t.propina)
	if t.tope == nil || n.Cmp(t.tope) > 0 {
		t.tope = n
	}
	if t.tope.Cmp(new(big.Int).Lsh(tarifaMaxima, 2)) > 0 {
		return tarifas{}, ErrComisionAlta
	}
	return t, nil
}

// SaldoComision es lo que tiene una cartera para pagar comisiones, en wei.
func (g *grupo) saldoComision(ctx context.Context, a common.Address) (*big.Int, error) {
	b, err := g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	return mayoria(ctx, g, func(ctx context.Context, p *punto) (*big.Int, string, error) {
		b, err := p.llamar(ctx, g.plazo, g.cadenaID, "eth_getBalance", a, hexutil.Uint64(b.numero))
		if err != nil {
			return nil, "", err
		}
		n, err := numeroHex(b)
		if err != nil {
			return nil, "", err
		}
		return n, n.String(), nil
	})
}

// ErrSinComision: la cartera que paga no tiene bastante.
type ErrSinComision struct {
	Cuenta common.Address
	Tiene  *big.Int
	Falta  *big.Int
}

func (e *ErrSinComision) Error() string {
	return fmt.Sprintf("la cartera %s no tiene bastante ETH en Arbitrum para pagar la comisión: tiene %s y hacen falta unos %s",
		e.Cuenta.Hex(), Ether(e.Tiene), Ether(e.Falta))
}

// Ether escribe una cantidad de wei en ETH, con los decimales que hagan falta (como mucho 9).
func Ether(w *big.Int) string { return Unidades(w, 9) + " ETH" }

// Unidades escribe una cantidad con 18 decimales de forma legible, cortada a max decimales.
func Unidades(w *big.Int, max int) string {
	if w == nil {
		return "?"
	}
	signo := ""
	n := new(big.Int).Set(w)
	if n.Sign() < 0 {
		signo, n = "-", n.Neg(n)
	}
	ent, dec := new(big.Int).QuoRem(n, big.NewInt(1_000_000_000_000_000_000), new(big.Int))
	d := fmt.Sprintf("%018d", dec)
	corta := strings.TrimRight(d[:min(max, 18)], "0")
	if corta == "" {
		if ent.Sign() == 0 && dec.Sign() > 0 {
			return signo + "menos de 0," + strings.Repeat("0", max-1) + "1"
		}
		return signo + ent.String()
	}
	return signo + ent.String() + "," + corta
}

// enviar firma y manda una transacción y espera a que esté dentro. Devuelve su recibo.
func (e *emisor) enviar(ctx context.Context, m mensaje) (Recibo, error) {
	select {
	case e.turno <- struct{}{}:
		defer func() { <-e.turno }()
	case <-ctx.Done():
		return Recibo{}, ctx.Err()
	}
	gas, err := e.estimar(ctx, m)
	if err != nil {
		return Recibo{}, err
	}
	gas += gas * 30 / 100
	if gas > maxGas {
		return Recibo{}, fmt.Errorf("la operación es demasiado grande para una sola transacción (%d de gas)", gas)
	}
	for range 3 {
		r, repetir, err := e.conNumero(ctx, m, gas)
		if !repetir {
			return r, err
		}
	}
	return Recibo{}, errors.New("otra orden está usando la misma cartera a la vez; espera a que termine y vuelve a probar")
}

func (e *emisor) numero(ctx context.Context) (uint64, error) {
	n, err := e.g.numeroQ(ctx, "eth_getTransactionCount", e.quien, "pending")
	if err != nil {
		return 0, err
	}
	if !n.IsUint64() {
		return 0, errors.New("número de orden imposible")
	}
	return max(n.Uint64(), e.sigue), nil
}

// conNumero intenta una transacción con un número de orden fijo. repetir = otro ha usado ese número.
func (e *emisor) conNumero(ctx context.Context, m mensaje, gas uint64) (rec Recibo, repetir bool, err error) {
	num, err := e.numero(ctx)
	if err != nil {
		return Recibo{}, false, err
	}
	t, err := e.tarifas(ctx, nil)
	if err != nil {
		return Recibo{}, false, err
	}
	saldo, err := e.g.saldoComision(ctx, e.quien)
	if err != nil {
		return Recibo{}, false, err
	}
	hace := new(big.Int).Mul(new(big.Int).SetUint64(gas), t.tope)
	if m.valor != nil {
		hace.Add(hace, m.valor)
	}
	if saldo.Cmp(hace) < 0 {
		return Recibo{}, false, &ErrSinComision{e.quien, saldo, hace}
	}
	inicio := time.Now()
	var enviadas []common.Hash
	var ultimo error
	sinConfirmar := func(causa error) error {
		l := make([]string, len(enviadas))
		for i, h := range enviadas {
			l[i] = h.Hex()
		}
		return &ErrSinConfirmar{Tx: l, Espera: time.Since(inicio), Causa: causa}
	}
	for i := range maxIntentos {
		if i > 0 {
			t2, err := e.tarifas(ctx, &t)
			if err != nil {
				if ctx.Err() != nil {
					return Recibo{}, false, sinConfirmar(ctx.Err())
				}
				ultimo = err // seguimos esperando a las que ya están enviadas
			} else {
				t = t2
			}
		}
		tx, err := types.SignNewTx(e.clave, types.LatestSignerForChainID(new(big.Int).SetUint64(e.g.cadenaID)), &types.DynamicFeeTx{
			ChainID: new(big.Int).SetUint64(e.g.cadenaID), Nonce: num, GasTipCap: t.propina, GasFeeCap: t.tope, Gas: gas, To: m.a, Data: m.datos, Value: m.valor,
		})
		if err != nil {
			return Recibo{}, false, fmt.Errorf("no puedo firmar la transacción: %w", err)
		}
		if len(enviadas) == 0 || enviadas[len(enviadas)-1] != tx.Hash() {
			enviadas = append(enviadas, tx.Hash())
		}
		switch res, err := e.repartir(ctx, tx); res {
		case numeroUsado:
			// Puede ser nuestra propia transacción, que ya ha entrado, o la de otra orden.
			r, ok := e.buscar(ctx, enviadas, 3*time.Second)
			if ok {
				return e.terminar(ctx, m, num, r)
			}
			if i == 0 {
				e.sigue = max(e.sigue, num+1)
				e.g.olvidar()
				return Recibo{}, true, nil
			}
		case rechazada:
			if i == 0 {
				return Recibo{}, false, fmt.Errorf("ningún punto de acceso ha aceptado la transacción: %w", err)
			}
			ultimo = err
		case perdida:
			ultimo = err // no sabemos si ha llegado: hay que esperar igual
		}
		if r, ok := e.buscar(ctx, enviadas, e.espera); ok {
			return e.terminar(ctx, m, num, r)
		}
		if ctx.Err() != nil {
			return Recibo{}, false, sinConfirmar(ctx.Err())
		}
		// Si el número ya está gastado y ninguna de las nuestras tiene recibo, la ha gastado otra orden.
		if n, err := e.g.numeroQ(ctx, "eth_getTransactionCount", e.quien, "latest"); err == nil && n.IsUint64() && n.Uint64() > num {
			if r, ok := e.buscar(ctx, enviadas, 5*time.Second); ok {
				return e.terminar(ctx, m, num, r)
			}
			e.sigue = max(e.sigue, num+1)
			return Recibo{}, true, nil
		}
	}
	return Recibo{}, false, sinConfirmar(ultimo)
}

// terminar apunta el resultado. Si falló dentro de la cadena, averigua por qué.
func (e *emisor) terminar(ctx context.Context, m mensaje, num uint64, r Recibo) (Recibo, bool, error) {
	e.sigue = max(e.sigue, num+1)
	e.g.alMenos(r.Bloque)
	if r.Bien {
		return r, false, nil
	}
	if m.a != nil && len(m.datos) > 0 {
		_, err := e.g.ver(ctx, r.Bloque, e.quien, *m.a, m.datos)
		if no, si := EsRechazo(err); si {
			no.Tx = r.Tx
			return r, false, no
		}
	}
	return r, false, fmt.Errorf("la transacción %s entró en la cadena pero falló; la comisión se ha gastado", r.Tx)
}

type reparto int

const (
	aceptada reparto = iota
	numeroUsado
	rechazada
	perdida
)

// repartir manda la transacción a todos los puntos: basta con que uno honrado la pase.
func (e *emisor) repartir(ctx context.Context, tx *types.Transaction) (reparto, error) {
	b, err := tx.MarshalBinary()
	if err != nil {
		return rechazada, err
	}
	type r struct {
		que reparto
		err error
	}
	c := make(chan r, len(e.g.puntos))
	for _, p := range e.g.puntos {
		go func() {
			_, err := p.llamar(ctx, e.g.plazo, e.g.cadenaID, "eth_sendRawTransaction", hexutil.Bytes(b))
			c <- r{queHaPasado(err), err}
		}()
	}
	cuenta := map[reparto]int{}
	motivo := map[reparto]error{}
	for range e.g.puntos {
		select {
		case <-ctx.Done():
			return perdida, ctx.Err()
		case x := <-c:
			if x.que == aceptada {
				return aceptada, nil
			}
			cuenta[x.que]++
			motivo[x.que] = x.err
		}
	}
	// Que uno solo diga «ese número ya está usado» no basta: podría mentir y haríamos dos envíos.
	switch {
	case cuenta[numeroUsado] >= e.g.q:
		return numeroUsado, motivo[numeroUsado]
	case cuenta[rechazada] >= e.g.q:
		return rechazada, motivo[rechazada]
	}
	for _, q := range []reparto{perdida, rechazada, numeroUsado} {
		if motivo[q] != nil {
			return perdida, motivo[q]
		}
	}
	return perdida, nil
}

func queHaPasado(err error) reparto {
	if err == nil {
		return aceptada
	}
	if _, si := EsRechazo(err); si {
		return rechazada
	}
	m := strings.ToLower(err.Error())
	tiene := func(l ...string) bool {
		for _, s := range l {
			if strings.Contains(m, s) {
				return true
			}
		}
		return false
	}
	switch {
	case tiene("already known", "already_exists", "alreadyknown", "known transaction", "already imported", "already in mempool"):
		return aceptada
	case tiene("nonce too low", "nonce is too low", "replacement transaction underpriced", "nonce has already been used", "oldnonce"):
		return numeroUsado
	case tiene("insufficient funds", "max fee per gas less than block base fee", "fee cap less than block base fee", "intrinsic gas too low",
		"exceeds block gas limit", "gas limit reached", "invalid sender", "underpriced", "nonce too high", "oversized", "max initcode", "revert"):
		return rechazada
	}
	return perdida
}

// buscar espera a que alguna de las transacciones enviadas tenga recibo de la mayoría.
func (e *emisor) buscar(ctx context.Context, h []common.Hash, espera time.Duration) (Recibo, bool) {
	limite := time.Now().Add(espera)
	for i := 0; ; i++ {
		for _, x := range h {
			if r, err := e.g.recibo(ctx, x); err == nil {
				return r, true
			}
		}
		if ctx.Err() != nil || time.Now().After(limite) {
			return Recibo{}, false
		}
		if dormir(ctx, min(150*time.Millisecond<<min(i, 3), time.Second)) != nil {
			return Recibo{}, false
		}
	}
}

// recibo pregunta una sola ronda. errBlando = todavía no está.
func (g *grupo) recibo(ctx context.Context, h common.Hash) (Recibo, error) {
	return unaRonda(ctx, g, func(ctx context.Context, p *punto) (Recibo, string, error) {
		b, err := p.llamar(ctx, g.plazo, g.cadenaID, "eth_getTransactionReceipt", h)
		if err != nil {
			return Recibo{}, "", err
		}
		return leerRecibo(b, h)
	})
}

func leerRecibo(b json.RawMessage, h common.Hash) (Recibo, string, error) {
	var x *struct {
		Tx       common.Hash     `json:"transactionHash"`
		HBloque  common.Hash     `json:"blockHash"`
		Bloque   *hexutil.Big    `json:"blockNumber"`
		Estado   *hexutil.Uint64 `json:"status"`
		Gas      hexutil.Uint64  `json:"gasUsed"`
		Precio   *hexutil.Big    `json:"effectiveGasPrice"`
		Contrato *common.Address `json:"contractAddress"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return Recibo{}, "", errors.New("recibo mal escrito")
	}
	if x == nil || x.Bloque == nil || x.HBloque == (common.Hash{}) {
		return Recibo{}, "", errBlando{"la transacción todavía no está dentro"}
	}
	if x.Tx != h || x.Estado == nil || !x.Bloque.ToInt().IsUint64() {
		return Recibo{}, "", errors.New("recibo de otra transacción")
	}
	r := Recibo{Tx: h.Hex(), Bloque: x.Bloque.ToInt().Uint64(), Bien: *x.Estado == 1, Gas: uint64(x.Gas), Precio: new(big.Int)}
	if x.Precio != nil {
		r.Precio = x.Precio.ToInt()
	}
	if x.Contrato != nil {
		r.Contrato = *x.Contrato
	}
	return r, fmt.Sprintf("%s|%s|%d|%t|%d|%s", h, x.HBloque, r.Bloque, r.Bien, r.Gas, r.Contrato), nil
}

// Paga devuelve la cartera que paga las comisiones, o false si la conexión es solo de lectura.
func (c *Cliente) Paga() (common.Address, bool) {
	if c.em == nil {
		return common.Address{}, false
	}
	return c.em.quien, true
}

// SaldoComision es el ETH (en wei) que tiene una cuenta para pagar comisiones.
func (c *Cliente) SaldoComision(ctx context.Context, a common.Address) (*big.Int, error) {
	return c.g.saldoComision(ctx, a)
}

package cadena

// Reparto de ETH para comisiones: rellena las carteras de servicio de los servidores hasta una
// cantidad fija. Esas carteras solo pagan comisiones y no tienen ningún permiso.

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"

	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// RellenoComision es lo que tiene una cartera y lo que se le mandaría.
type RellenoComision struct {
	Cuenta common.Address
	Tiene  *big.Int
	Manda  *big.Int // cero si ya tiene bastante
}

// PlanComision es lo que haría RepartirComision, sin enviar nada. Todo en wei.
type PlanComision struct {
	Paga      common.Address
	Saldo     *big.Int
	Rellenos  []RellenoComision
	Total     *big.Int // suma de lo que se manda
	Comision  *big.Int // como mucho, por todos los envíos
	Necesario *big.Int // Total + Comision
}

// PlanearComision mira los saldos y calcula cuánto hace falta mandar para que cada cuenta llegue a
// hasta. A quien ya tiene el 80 % no se le manda nada. Las cuentas repetidas cuentan una vez.
func PlanearComision(ctx context.Context, rpc []string, cadenaID int64, paga common.Address, a []common.Address, hasta *big.Int) (PlanComision, error) {
	g, err := nuevoGrupo(rpc, cadenaID)
	if err != nil {
		return PlanComision{}, err
	}
	return planear(ctx, g, paga, a, hasta)
}

// SaldosComision es lo que tiene cada cuenta para pagar comisiones, en wei.
func SaldosComision(ctx context.Context, rpc []string, cadenaID int64, l []common.Address) ([]*big.Int, error) {
	g, err := nuevoGrupo(rpc, cadenaID)
	if err != nil {
		return nil, err
	}
	r := make([]*big.Int, len(l))
	for i, a := range l {
		if r[i], err = g.saldoComision(ctx, a); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func planear(ctx context.Context, g *grupo, paga common.Address, a []common.Address, hasta *big.Int) (PlanComision, error) {
	p := PlanComision{Paga: paga, Total: new(big.Int), Comision: new(big.Int)}
	if err := valido256(hasta); err != nil || hasta.Sign() == 0 {
		return p, errors.New("la cantidad debe ser mayor que cero")
	}
	vistas := map[common.Address]bool{}
	var l []common.Address
	for _, x := range a {
		switch {
		case x == common.Address{}:
			return p, errors.New("una de las cuentas está vacía")
		case x == paga:
			return p, errors.New("la cartera que paga no puede estar en la lista")
		case !vistas[x]:
			vistas[x] = true
			l = append(l, x)
		}
	}
	if len(l) == 0 {
		return p, errors.New("falta decir a qué cuentas")
	}
	var err error
	if p.Saldo, err = g.saldoComision(ctx, paga); err != nil {
		return p, err
	}
	envios := int64(0)
	basta := new(big.Int).Mul(hasta, big.NewInt(80))
	for _, x := range l {
		r := RellenoComision{Cuenta: x, Manda: new(big.Int)}
		if r.Tiene, err = g.saldoComision(ctx, x); err != nil {
			return p, err
		}
		if new(big.Int).Mul(r.Tiene, big.NewInt(100)).Cmp(basta) < 0 {
			r.Manda.Sub(hasta, r.Tiene)
			p.Total.Add(p.Total, r.Manda)
			envios++
		}
		p.Rellenos = append(p.Rellenos, r)
	}
	if envios > 0 {
		t, err := (&emisor{g: g, quien: paga}).tarifas(ctx, nil)
		if err != nil {
			return p, err
		}
		// Un envío sencillo gasta 21 000 de gas; en Arbitrum se suma la parte de guardarlo en Ethereum.
		p.Comision.Mul(big.NewInt(envios*gasEnvioHolgado), t.tope)
	}
	p.Necesario = new(big.Int).Add(p.Total, p.Comision)
	return p, nil
}

const gasEnvioHolgado = 200_000

// RellenarComision deja a una cuenta con hasta wei de ETH, pagados por la cartera de servicio, para que
// pueda enviar sus propias órdenes (por ejemplo, un puesto que llama a Presente). Con el 80 % o más no
// manda nada y devuelve "".
func (c *Cliente) RellenarComision(ctx context.Context, a common.Address, hasta *big.Int) (string, error) {
	if c.em == nil {
		return "", ErrSoloLectura
	}
	p, err := planear(ctx, c.g, c.em.quien, []common.Address{a}, hasta)
	if err != nil {
		return "", err
	}
	x := p.Rellenos[0]
	if x.Manda.Sign() == 0 {
		return "", nil
	}
	if p.Saldo.Cmp(p.Necesario) < 0 {
		return "", &ErrSinComision{p.Paga, p.Saldo, p.Necesario}
	}
	r, err := c.em.enviar(ctx, mensaje{a: &x.Cuenta, valor: x.Manda})
	return r.Tx, err
}

// RepartirComision deja cada cuenta con hasta wei de ETH: manda solo la diferencia, una transacción por
// cuenta, y nada a quien ya tiene al menos el 80 %. Si a quien paga no le llega para todo, no manda nada.
// Si algo falla a medias devuelve los recibos de lo que sí se ha enviado.
func RepartirComision(ctx context.Context, rpc []string, cadenaID int64, clave *ecdsa.PrivateKey, a []common.Address, hasta *big.Int) ([]Recibo, error) {
	if clave == nil {
		return nil, errors.New("falta la clave de la cartera que paga")
	}
	g, err := nuevoGrupo(rpc, cadenaID)
	if err != nil {
		return nil, err
	}
	p, err := planear(ctx, g, crypto.PubkeyToAddress(clave.PublicKey), a, hasta)
	if err != nil {
		return nil, err
	}
	if p.Saldo.Cmp(p.Necesario) < 0 {
		return nil, &ErrSinComision{p.Paga, p.Saldo, p.Necesario}
	}
	em := nuevoEmisor(g, clave)
	var l []Recibo
	for _, x := range p.Rellenos {
		if x.Manda.Sign() == 0 {
			continue
		}
		r, err := em.enviar(ctx, mensaje{a: &x.Cuenta, valor: x.Manda})
		if r.Tx != "" {
			l = append(l, r)
		}
		if err != nil {
			return l, fmt.Errorf("no se ha podido enviar a %s (hechos antes: %d): %w", x.Cuenta.Hex(), len(l), err)
		}
	}
	return l, nil
}

// Falta es lo que le falta a quien paga para poder hacerlo todo; cero si le llega.
func (p PlanComision) Falta() *big.Int {
	f := new(big.Int).Sub(p.Necesario, p.Saldo)
	if f.Sign() < 0 {
		return new(big.Int)
	}
	return f
}

// --- Cuánto dinero hace falta hasta el final ---

// Gas de cada orden, con algo de holgura sobre lo medido en contratos/LEEME.md.
const (
	gasPublicar  = 340_000
	gasFinalizar = 280_000
	gasCobro     = 62_000 // por cada cuenta, en tandas
)

// epocasSinFin: con una moneda que no termina se guarda lo de un año de sus épocas.
const epocasSinFin = 52

// precioNormal de una unidad de gas en Arbitrum One: 0,02 gwei. Las cuentas se hacen con la mitad más.
var precioNormal = big.NewInt(20_000_000)

// Fondos es lo que tiene la cartera que paga las comisiones y a cuánto está ahora la unidad de gas, en wei.
type Fondos struct {
	Cuenta common.Address
	Saldo  *big.Int
	Precio *big.Int
}

// Fondos lee la cartera con la que se abrió esta conexión.
func (c *Cliente) Fondos(ctx context.Context) (Fondos, error) {
	if c.em == nil {
		return Fondos{}, ErrSoloLectura
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return Fondos{}, err
	}
	s, err := c.g.saldoComision(ctx, c.em.quien)
	return Fondos{c.em.quien, s, b.base}, err
}

// Prevision es lo que necesita una cartera de servicio para llegar al final. Todo en wei.
type Prevision struct {
	Epocas int64 // las que quedan
	Parte  int64 // de esas, las que le toca publicar y pagar a esta cartera
	// Reserva es lo que cuesta publicar y finalizar su parte: no se gasta en nada más. Las señales de vida salen
	// también de aquí: solo hacen falta cuando no se publica nada, y cuestan menos que publicar.
	Reserva *big.Int
	Cobro   *big.Int // entregar lo suyo a una cuenta en una época
}

// Prever hace la cuenta para una cartera que paga lo de n de los nueve puestos. fin es la fecha en la que la moneda
// deja de funcionar, o 0 si no termina. precio es lo que cuesta ahora la unidad de gas; nil = lo normal.
func Prever(p perfil.Perfil, fin, ahora int64, n int, precio *big.Int) Prevision {
	r := Prevision{Epocas: epocasSinFin}
	if fin != 0 {
		r.Epocas = max(0, (fin-ahora+p.Epoca()-1)/p.Epoca())
	}
	r.Parte = (r.Epocas*int64(n) + 8) / 9
	if precio == nil || precio.Cmp(precioNormal) < 0 {
		precio = precioNormal
	}
	precio = new(big.Int).Div(new(big.Int).Mul(precio, big.NewInt(3)), big.NewInt(2))
	r.Reserva = new(big.Int).Mul(precio, big.NewInt(r.Parte*(gasPublicar+gasFinalizar)))
	r.Cobro = new(big.Int).Mul(precio, big.NewInt(gasCobro))
	return r
}

const (
	// parteCobros: en una época se gasta en cobros de otros como mucho una de cada veinte partes de lo que sobra tras
	// la reserva. Por muchas cuentas que aparezcan, el dinero baja despacio y da tiempo a verlo.
	parteCobros = 20
	// maxCobrosEpoca es el tope fijo de cuentas a las que se entrega lo suyo en una época.
	maxCobrosEpoca = 600
)

// Cobros dice a cuántas cuentas se puede entregar lo suyo en una época sin tocar la reserva.
func (p Prevision) Cobros(saldo *big.Int) int {
	n := new(big.Int).Sub(saldo, p.Reserva)
	if n.Sign() <= 0 {
		return 0
	}
	n.Div(n, new(big.Int).Mul(p.Cobro, big.NewInt(min(max(p.Parte, 1), parteCobros))))
	if !n.IsInt64() || n.Int64() > maxCobrosEpoca {
		return maxCobrosEpoca
	}
	return int(n.Int64())
}

// Con es lo que debe tener la cartera para llegar al final entregando además lo suyo a tantas cuentas por época.
func (p Prevision) Con(cuentas int64) *big.Int {
	r := new(big.Int).Mul(p.Cobro, big.NewInt(max(p.Parte, 1)*cuentas))
	return r.Add(r, p.Reserva)
}

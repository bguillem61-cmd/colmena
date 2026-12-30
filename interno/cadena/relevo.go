package cadena

// Relevo por mayoría: desde el DIA 548, si firman cuentas que suman más de la mitad de todo lo ganado trabajando, cambian de manos
// las sillas que digan. Es la salida cuando unas pocas sillas lo bloquean todo o se quedan con la red. Solo suma quien ha cobrado las
// semanas que se piden para una silla caducada.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Plazos del relevo, en DIA desde el comienzo y desde que se entregan las firmas.
const (
	DiasSinRelevo   = 548
	DiasFirmaRelevo = 60
)

// FirmasPorEntrega son las que van en cada transacción: unas 490 llenan los 95.000 bytes que admite Arbitrum. Es variable para que
// las pruebas usen entregas cortas.
var FirmasPorEntrega = 400

const tipoRelevo = "Relevo(address[9] nuevos,uint40 caduca,uint32 numero)"

// Relevo dice quién ocupa cada silla. Las que llevan la dirección vacía no cambian.
type Relevo struct {
	Nuevos [9]common.Address
	Caduca int64  // último segundo en que se cuentan firmas
	Numero uint32 // relevos que había habido al proponerlo: en cuanto hay otro, estas firmas no valen
}

// Apoyo es la firma de una cuenta para un relevo.
type Apoyo struct {
	Cuenta common.Address
	Firma  []byte
}

// ResumenDeRelevo es lo que firma cada cuenta para apoyar un relevo.
func ResumenDeRelevo(cadenaID int64, liquidador common.Address, r Relevo) ([32]byte, error) {
	if r.Caduca < 0 || r.Caduca >= 1<<40 {
		return [32]byte{}, errors.New("fecha no válida")
	}
	var nuevos []byte
	for _, a := range r.Nuevos {
		nuevos = append(nuevos, direccion(a)...)
	}
	return resumen712(dominio(cLiquidador, big.NewInt(cadenaID), liquidador), crypto.Keccak256([]byte(tipoRelevo)),
		crypto.Keccak256(nuevos), entero(uint64(r.Caduca)), entero(uint64(r.Numero))), nil
}

// relevoABI es la forma exacta que espera el contrato. El número lo pone él.
type relevoABI struct {
	Nuevos [9]common.Address
	Caduca *big.Int
}

func (r Relevo) abi() relevoABI { return relevoABI{r.Nuevos, big.NewInt(r.Caduca)} }

// ResumenRelevo es lo que se firma para apoyar r, si el contrato calcula lo mismo que este ordenador. Falla si ya hubo otro relevo.
func (c *Cliente) ResumenRelevo(ctx context.Context, r Relevo) ([32]byte, error) {
	mio, err := ResumenDeRelevo(c.id, c.dirs[cLiquidador], r)
	if err != nil {
		return [32]byte{}, err
	}
	n, err := c.Relevos(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	if n != r.Numero {
		return [32]byte{}, ErrRelevoViejo
	}
	suyo, err := leerYa[[32]byte](ctx, c, cLiquidador, "resumenRelevo", r.abi())
	if err != nil {
		return [32]byte{}, err
	}
	if mio != suyo {
		return [32]byte{}, ErrResumen
	}
	return mio, nil
}

// ErrRelevoViejo: desde que se propuso ha habido otro relevo.
var ErrRelevoViejo = errors.New("esta propuesta ya no vale: desde que se hizo ha habido otro relevo. Hay que hacer una nueva y volver a firmar")

// Relevos dice cuántos relevos por mayoría ha habido.
func (c *Cliente) Relevos(ctx context.Context) (uint32, error) {
	return leerYa[uint32](ctx, c, cLiquidador, "relevos")
}

// Peso es lo que cuenta la firma de alguien en un relevo.
type Peso struct {
	Ganado  *big.Int // lo que ha cobrado por trabajar en toda su vida
	Semanas uint32   // en cuántas ha cobrado algo
}

// Pesos dice cuánto pesa cada cuenta y cuántas semanas tiene que haber cobrado para sumar. A la que no llega el contrato no le cuenta
// nada. Todo es del mismo bloque.
func (c *Cliente) Pesos(ctx context.Context, cuentas ...common.Address) (l []Peso, piden uint32, err error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, 0, err
	}
	n, err := leer[*big.Int](ctx, c, b, cLiquidador, "semanasPedidas")
	if err != nil {
		return nil, 0, err
	}
	l, fallos := make([]Peso, len(cuentas)), make([]error, len(cuentas))
	var g sync.WaitGroup
	turnos := make(chan struct{}, 8) // unas pocas preguntas a la vez: los puntos públicos no dejan muchas más
	for i, a := range cuentas {
		turnos <- struct{}{}
		g.Go(func() {
			var otro error
			l[i].Ganado, fallos[i] = leer[*big.Int](ctx, c, b, cCaja, "ganado", a)
			l[i].Semanas, otro = leer[uint32](ctx, c, b, cCaja, "semanas", a)
			fallos[i] = errors.Join(fallos[i], otro)
			<-turnos
		})
	}
	g.Wait()
	return l, uint32(n.Uint64()), errors.Join(fallos...)
}

// Suma dice si a esa cuenta se le cuenta lo ganado, cuando se piden tantas semanas cobradas.
func (p Peso) Suma(piden uint32) bool { return p.Semanas >= piden && p.Ganado.Sign() > 0 }

// MitadGanada es la mitad de lo creado para quien trabaja (17 de cada 20 monedas), esté cobrado o no. Las firmas tienen que sumar más.
func MitadGanada(creadas *big.Int) *big.Int {
	n := new(big.Int).Mul(creadas, big.NewInt(17))
	return n.Quo(n, big.NewInt(40))
}

// Entregado es lo que lleva sumado una cuenta que entrega firmas de un relevo, y la última que se le ha contado. Las siguientes
// tienen que ser de direcciones mayores.
func (c *Cliente) Entregado(ctx context.Context, resumen [32]byte, quien common.Address) (*big.Int, common.Address, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, common.Address{}, err
	}
	l, err := c.verTodo(ctx, b, cLiquidador, "apoyos", resumen, quien)
	if err != nil {
		return nil, common.Address{}, err
	}
	suma, ok1 := l[0].(*big.Int)
	ultima, ok2 := l[1].(common.Address)
	if !ok1 || !ok2 {
		return nil, common.Address{}, errors.New("respuesta que no entiendo de Liquidador.apoyos")
	}
	return suma, ultima, nil
}

// HaAceptado pregunta al contrato si una persona ha dicho que acepta un puesto («red silla aceptar»). Solo se puede saber
// mientras quede alguna silla que no se haya ganado trabajando: si no, sabe es falso.
func (c *Cliente) HaAceptado(ctx context.Context, quien common.Address) (si, sabe bool, err error) {
	l, err := c.Asientos(ctx)
	if err != nil {
		return false, false, err
	}
	for i, a := range l {
		if a.Quien == quien {
			return true, true, nil // ya tiene una
		}
		if a.Merito {
			continue
		}
		err := c.ProbarAccion(ctx, Accion{Destino: c.dirs[cLiquidador], Datos: DatosDeNombrar(i, a.Quien, quien)})
		r, rechaza := EsRechazo(err)
		if err != nil && !rechaza {
			return false, false, err
		}
		return !rechaza || r.Nombre != "SinConsentimiento", true, nil
	}
	return false, false, nil
}

// FirmaDeContrato pregunta a una cuenta que es un contrato si da por buena una firma, como lo hace el Liquidador (EIP-1271). Si no lo
// es, o si contesta otra cosa, no vale.
func (c *Cliente) FirmaDeContrato(ctx context.Context, cuenta common.Address, resumen [32]byte, firma []byte) (bool, error) {
	if x, err := c.CodigoDe(ctx, cuenta); err != nil || len(x) == 0 {
		return false, err
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return false, err
	}
	d := crypto.Keccak256([]byte("isValidSignature(bytes32,bytes)"))[:4]
	bueno := common.RightPadBytes(d, 32)
	d = append(append(append(bytes.Clone(d), resumen[:]...), entero(64)...), entero(uint64(len(firma)))...)
	d = append(d, common.RightPadBytes(firma, (len(firma)+31)/32*32)...)
	r, err := c.g.ver(ctx, b.numero, c.dirs[cLiquidador], cuenta, d)
	if _, rechaza := EsRechazo(err); rechaza {
		return false, nil
	}
	return err == nil && len(r) >= 32 && bytes.Equal(r[:32], bueno), err
}

// ProbarRelevo pregunta qué diría el contrato si alguien entregara ahora esas firmas de una vez, sin entregarlas. nil = iría bien.
func (c *Cliente) ProbarRelevo(ctx context.Context, r Relevo, l []Apoyo) error {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return err
	}
	cuentas, firmas := separar(l)
	d, err := empaquetar(cLiquidador, "relevar", r.abi(), cuentas, firmas)
	if err != nil {
		return err
	}
	// Desde una cuenta que no ha entregado nada, para que no estorbe lo que ya se haya contado.
	_, err = c.g.ver(ctx, b.numero, common.Address{0x0b, 0x5e}, c.dirs[cLiquidador], d)
	return err
}

// Relevar entrega firmas de un relevo, como mucho FirmasPorEntrega de una vez y por orden de dirección. En cuanto suman la mayoría se
// cumple. Lo puede enviar cualquiera; las de varias entregas se suman si las envía la misma cuenta.
func (c *Cliente) Relevar(ctx context.Context, r Relevo, l []Apoyo) (string, error) {
	if len(l) > FirmasPorEntrega {
		return "", fmt.Errorf("como mucho %d firmas de una vez", FirmasPorEntrega)
	}
	cuentas, firmas := separar(l)
	return c.mandar(ctx, cLiquidador, "relevar", r.abi(), cuentas, firmas)
}

func separar(l []Apoyo) (cuentas []common.Address, firmas [][]byte) {
	cuentas, firmas = make([]common.Address, len(l)), make([][]byte, len(l))
	for i, x := range l {
		cuentas[i], firmas[i] = x.Cuenta, append([]byte{}, x.Firma...)
	}
	return cuentas, firmas
}

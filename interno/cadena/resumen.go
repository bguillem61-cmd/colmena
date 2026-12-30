package cadena

// Resúmenes EIP-712: lo que firman de verdad los puestos y los dueños de las monedas. Se calculan
// aquí y se comparan con los del contrato: así nadie firma a ciegas lo que diga un punto de acceso.

import (
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	tipoDominio      = "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"
	tipoInforme      = "Informe(uint32 epoca,uint256 u,uint256 uso,bytes32 raiz,bytes32 datos,bool firme,uint32 intento)"
	tipoVeto         = "Veto(bytes32 id)"
	tipoAccion       = "Accion(address destino,uint256 valor,bytes datos,bytes32 sal,bool firme,uint40 caduca)"
	tipoAutorizacion = "TransferWithAuthorization(address from,address to,uint256 value,uint256 validAfter,uint256 validBefore,bytes32 nonce)"
)

// ErrResumen: lo que dice el contrato no es lo que calculamos aquí. No se firma nada.
var ErrResumen = errors.New("el resumen que da el contrato no coincide con el calculado en este ordenador; no firmes nada")

func palabra(n *big.Int) []byte { return common.LeftPadBytes(n.Bytes(), 32) }

func entero(n uint64) []byte { return palabra(new(big.Int).SetUint64(n)) }

func direccion(a common.Address) []byte { return common.LeftPadBytes(a[:], 32) }

func siNo(b bool) []byte {
	if b {
		return entero(1)
	}
	return entero(0)
}

func dominio(nombre string, cadenaID *big.Int, contrato common.Address) []byte {
	return crypto.Keccak256(
		crypto.Keccak256([]byte(tipoDominio)), crypto.Keccak256([]byte(nombre)), crypto.Keccak256([]byte("1")),
		palabra(cadenaID), direccion(contrato))
}

func resumen712(dom []byte, partes ...[]byte) [32]byte {
	return crypto.Keccak256Hash([]byte("\x19\x01"), dom, crypto.Keccak256(partes...))
}

func valido256(l ...*big.Int) error {
	for _, n := range l {
		if n == nil || n.Sign() < 0 || n.BitLen() > 256 {
			return errors.New("cantidad fuera de rango")
		}
	}
	return nil
}

// ResumenDeInforme es lo que firma cada puesto. intento = vetos que ya ha tenido esa época: una firma
// de un intento vetado no sirve para el siguiente.
func ResumenDeInforme(cadenaID int64, liquidador common.Address, i Informe, intento uint32) ([32]byte, error) {
	if err := valido256(i.U, i.Uso); err != nil {
		return [32]byte{}, err
	}
	return resumen712(dominio(cLiquidador, big.NewInt(cadenaID), liquidador),
		crypto.Keccak256([]byte(tipoInforme)), entero(uint64(i.Epoca)), palabra(i.U), palabra(i.Uso),
		i.Raiz[:], i.Datos[:], siNo(i.Firme), entero(uint64(intento))), nil
}

// Accion es algo que hará el Fondo si nadie lo veta. La firman los puestos.
type Accion struct {
	Destino common.Address
	Valor   *big.Int
	Datos   []byte
	Sal     [32]byte
	Firme   bool
	// Caduca es el último segundo en que se puede anunciar. El contrato acepta cualquier fecha: quien prepare una acción debe
	// poner una cercana, para que nadie guarde las firmas y la anuncie cuando ya no se quiera.
	Caduca int64
}

// ResumenDeAccion es lo que firma cada puesto para programar una acción del Fondo.
func ResumenDeAccion(cadenaID int64, liquidador common.Address, a Accion) ([32]byte, error) {
	if err := valido256(a.Valor); err != nil {
		return [32]byte{}, err
	}
	if a.Caduca < 0 || a.Caduca >= 1<<40 {
		return [32]byte{}, errors.New("fecha no válida")
	}
	return resumen712(dominio(cLiquidador, big.NewInt(cadenaID), liquidador), crypto.Keccak256([]byte(tipoAccion)),
		direccion(a.Destino), palabra(a.Valor), crypto.Keccak256(a.Datos), a.Sal[:], siNo(a.Firme), entero(uint64(a.Caduca))), nil
}

// IDDeAccion es el nombre con el que el Fondo conoce una acción, y lo que se firma para vetarla. No depende de si iba en firme
// ni de cuándo caducaban las firmas.
func IDDeAccion(a Accion) ([32]byte, error) {
	if err := valido256(a.Valor); err != nil {
		return [32]byte{}, err
	}
	relleno := make([]byte, (32-len(a.Datos)%32)%32)
	return crypto.Keccak256Hash(direccion(a.Destino), palabra(a.Valor), entero(5*32), entero(0), a.Sal[:],
		entero(uint64(len(a.Datos))), a.Datos, relleno), nil
}

// ResumenDeVeto es lo que firma un puesto para anular el informe pendiente con ese identificador (o
// una acción del Fondo con el suyo).
func ResumenDeVeto(cadenaID int64, liquidador common.Address, id [32]byte) [32]byte {
	return resumen712(dominio(cLiquidador, big.NewInt(cadenaID), liquidador), crypto.Keccak256([]byte(tipoVeto)), id[:])
}

// Autorizacion permite a cualquiera entregar unas monedas de una cuenta concreta a otra, una sola
// vez y dentro de un plazo. Es lo que firma la dueña de las monedas.
type Autorizacion struct {
	De     common.Address
	A      common.Address
	Valor  *big.Int
	Desde  int64
	Hasta  int64
	Numero [32]byte
}

// ResumenDeAutorizacion es el texto exacto (tipo ERC-3009) que firma la cuenta. nombre es el de la moneda.
func ResumenDeAutorizacion(cadenaID int64, moneda common.Address, nombre string, a Autorizacion) ([32]byte, error) {
	if err := valido256(a.Valor); err != nil {
		return [32]byte{}, err
	}
	if a.Desde < 0 || a.Hasta < 0 {
		return [32]byte{}, errors.New("plazo no válido")
	}
	return resumen712(dominio(nombre, big.NewInt(cadenaID), moneda),
		crypto.Keccak256([]byte(tipoAutorizacion)), direccion(a.De), direccion(a.A), palabra(a.Valor),
		entero(uint64(a.Desde)), entero(uint64(a.Hasta)), a.Numero[:]), nil
}

// FirmarResumen firma un resumen de 32 bytes con el formato que esperan los contratos (v = 27 o 28).
func FirmarResumen(k *ecdsa.PrivateKey, r [32]byte) ([]byte, error) {
	if k == nil {
		return nil, errors.New("falta la clave con la que firmar")
	}
	f, err := crypto.Sign(r[:], k)
	if err != nil {
		return nil, err
	}
	f[64] += 27
	return f, nil
}

// QuienFirmo recupera la dirección que hizo una firma sobre un resumen, con las mismas reglas que el
// contrato: 65 bytes, v 27 o 28 y sin la forma repetida (maleable).
func QuienFirmo(r [32]byte, firma []byte) (common.Address, error) {
	if len(firma) != 65 {
		return common.Address{}, fmt.Errorf("una firma tiene 65 bytes y esta tiene %d", len(firma))
	}
	v := firma[64]
	if v != 27 && v != 28 {
		return common.Address{}, errors.New("firma con v incorrecto")
	}
	if !crypto.ValidateSignatureValues(v-27, new(big.Int).SetBytes(firma[:32]), new(big.Int).SetBytes(firma[32:64]), true) {
		return common.Address{}, errors.New("firma maleable")
	}
	b := append([]byte(nil), firma...)
	b[64] -= 27
	p, err := crypto.SigToPub(r[:], b)
	if err != nil {
		return common.Address{}, errors.New("firma no válida")
	}
	return crypto.PubkeyToAddress(*p), nil
}

// Paquete merkle: mismo árbol que @openzeppelin/merkle-tree (StandardMerkleTree) con hojas
// (uint32 epoca, address cuenta, uint256 nuevas, uint256 uso). Hoja = keccak(keccak(abi.encode)).
package merkle

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/big"
	"sort"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type Pago struct {
	Epoca  uint32
	Cuenta common.Address
	Nuevas *big.Int
	Uso    *big.Int
}

func Hoja(p Pago) [32]byte {
	var b [128]byte
	binary.BigEndian.PutUint32(b[28:32], p.Epoca)
	copy(b[44:64], p.Cuenta[:])
	p.Nuevas.FillBytes(b[64:96])
	p.Uso.FillBytes(b[96:128])
	return crypto.Keccak256Hash(crypto.Keccak256(b[:]))
}

func par(a, b [32]byte) [32]byte {
	if bytes.Compare(a[:], b[:]) > 0 {
		a, b = b, a
	}
	return crypto.Keccak256Hash(a[:], b[:])
}

// Arbol completo en memoria. Un millón de cuentas ocupa unos 64 MB.
type Arbol struct {
	nodos  [][32]byte
	lugar  map[common.Address]int
	epoca  uint32
	numero int
}

// Nuevo ordena las hojas por su resumen, como la biblioteca de OpenZeppelin. Una hoja por cuenta.
func Nuevo(pagos []Pago) (*Arbol, error) {
	n := len(pagos)
	if n == 0 {
		return nil, errors.New("un árbol necesita al menos una hoja")
	}
	type hc struct {
		h [32]byte
		c common.Address
	}
	hs := make([]hc, n)
	vistas := make(map[common.Address]bool, n)
	for i, p := range pagos {
		if p.Epoca != pagos[0].Epoca {
			return nil, errors.New("épocas mezcladas")
		}
		if vistas[p.Cuenta] {
			return nil, errors.New("cuenta repetida")
		}
		if p.Nuevas.Sign() < 0 || p.Uso.Sign() < 0 || p.Nuevas.BitLen() > 256 || p.Uso.BitLen() > 256 {
			return nil, errors.New("cantidad fuera de rango")
		}
		vistas[p.Cuenta] = true
		hs[i] = hc{Hoja(p), p.Cuenta}
	}
	sort.Slice(hs, func(i, j int) bool { return bytes.Compare(hs[i].h[:], hs[j].h[:]) < 0 })
	a := &Arbol{nodos: make([][32]byte, 2*n-1), lugar: make(map[common.Address]int, n), epoca: pagos[0].Epoca, numero: n}
	for i, x := range hs {
		k := len(a.nodos) - 1 - i
		a.nodos[k] = x.h
		a.lugar[x.c] = k
	}
	for i := n - 2; i >= 0; i-- {
		a.nodos[i] = par(a.nodos[2*i+1], a.nodos[2*i+2])
	}
	return a, nil
}

func (a *Arbol) Raiz() [32]byte { return a.nodos[0] }
func (a *Arbol) Hojas() int     { return a.numero }

// Prueba de que una cuenta está en el árbol.
func (a *Arbol) Prueba(c common.Address) ([][32]byte, error) {
	k, ok := a.lugar[c]
	if !ok {
		return nil, errors.New("esa cuenta no está en la lista")
	}
	var p [][32]byte
	for k > 0 {
		h := k + 1
		if k%2 == 0 {
			h = k - 1
		}
		p = append(p, a.nodos[h])
		k = (k - 1) / 2
	}
	return p, nil
}

func Comprobar(raiz [32]byte, p Pago, prueba [][32]byte) bool {
	h := Hoja(p)
	for _, x := range prueba {
		h = par(h, x)
	}
	return h == raiz
}

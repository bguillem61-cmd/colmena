package libro

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"colmena/interno/merkle"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Resumen es un texto canónico ya leído. No demuestra nada por sí solo: es el auténtico si y solo si su Raiz,
// que lleva el sello del texto entero, es la que está en la cadena.
type Resumen struct {
	Epoca    uint32
	Red      string
	Unidades *big.Int
	Uso      *big.Int
	Divisor  int64
	Ref      int64 // época de la que salió quién repasaba; -1 = ninguna
	Recibos  int
	Repasos  int
	Puntos   int64 // suma de los puntos de recibos y repasos
	Datos    [32]byte
	Usados   []Usado // cuentas con vales: lo recargado y lo gastado según estas cuentas
	Pagos    []Pago
	Arbol    *merkle.Arbol // nil si no hay pagos
}

func entero(s string) (*big.Int, bool) {
	if s == "" || len(s) > 78 || len(s) > 1 && s[0] == '0' {
		return nil, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return nil, false
		}
	}
	return new(big.Int).SetString(s, 10)
}

// LeerResumen interpreta el texto canónico y rechaza cualquier desviación del formato.
func LeerResumen(b []byte) (*Resumen, error) {
	malo := func(n int) error { return fmt.Errorf("resumen de cuentas: la línea %d no tiene la forma acordada", n) }
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return nil, errors.New("resumen de cuentas incompleto")
	}
	r := &Resumen{Datos: sha256.Sum256(b)}
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 0, 4096), 4096)
	var hojas []merkle.Pago
	gastado := new(big.Int)
	ultimo, fase := "", 0
	for n := 1; s.Scan(); n++ {
		c := strings.Split(s.Text(), " ")
		if n == 1 {
			if len(c) != 7 || c[0] != tipos.VersionProtocolo+"resumen" {
				return nil, malo(n)
			}
			v := make([]string, 6)
			for i, k := range []string{"e=", "red=", "u=", "uso=", "meta=", "ref="} {
				if !strings.HasPrefix(c[i+1], k) {
					return nil, malo(n)
				}
				v[i] = c[i+1][len(k):]
			}
			e, err := strconv.ParseUint(v[0], 10, 32)
			m, err2 := strconv.ParseInt(v[4], 10, 64)
			_, esdir := esDir(v[1])
			u, ok := entero(v[2])
			x, ok2 := entero(v[3])
			if err != nil || err2 != nil || !esdir || !ok || !ok2 || m < 0 {
				return nil, malo(n)
			}
			r.Epoca, r.Red, r.Unidades, r.Uso, r.Divisor, r.Ref = uint32(e), v[1], u, x, m, -1
			if v[5] != "-" {
				k, err := strconv.ParseUint(v[5], 10, 32)
				if err != nil || k+EpocasHistoria > e {
					return nil, malo(n)
				}
				r.Ref = int64(k)
			}
			continue
		}
		f := strings.Index("rdcp", c[0])
		if len(c[0]) != 1 || f < fase {
			return nil, malo(n)
		}
		if f > fase {
			fase, ultimo = f, ""
		}
		if len(c) < 2 || c[1] <= ultimo {
			return nil, malo(n) // cada bloque va en orden y sin repetir
		}
		ultimo = c[1]
		if f < 2 {
			if len(c) != 6 || !EsID(c[1]) {
				return nil, malo(n)
			}
			_, a := esDir(c[2])
			_, d := esDir(c[3])
			_, err := strconv.ParseUint(c[4], 10, 64)
			p, err2 := strconv.ParseInt(c[5], 10, 64)
			if !a || !d && c[3] != "-" || err != nil || err2 != nil || p < 0 {
				return nil, malo(n)
			}
			r.Puntos += p
			if f == 0 {
				r.Recibos++
			} else {
				r.Repasos++
			}
			continue
		}
		if f == 2 {
			if len(c) != 4 {
				return nil, malo(n)
			}
			d, a := esDir(c[1])
			x, ok := entero(c[2])
			y, ok2 := entero(c[3])
			if !a || !ok || !ok2 || y.Cmp(x) > 0 {
				return nil, malo(n)
			}
			r.Usados = append(r.Usados, Usado{Cuenta: d, Uso: y, Cargado: x})
			gastado.Add(gastado, y)
			continue
		}
		if len(c) != 5 {
			return nil, malo(n)
		}
		d, a := esDir(c[1])
		p, err := strconv.ParseInt(c[2], 10, 64)
		x, ok := entero(c[3])
		y, ok2 := entero(c[4])
		if !a || err != nil || p < 0 || !ok || !ok2 {
			return nil, malo(n)
		}
		r.Pagos = append(r.Pagos, Pago{Cuenta: d, Puntos: p, Nuevas: x, Uso: y})
		hojas = append(hojas, merkle.Pago{Epoca: r.Epoca, Cuenta: d, Nuevas: x, Uso: y})
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if gastado.Cmp(r.Uso) != 0 {
		return nil, errors.New("resumen de cuentas: lo gastado por cada cuenta no suma el uso total")
	}
	if len(hojas) > 0 {
		var err error
		if r.Arbol, err = merkle.Nuevo(append(hojas, sello(r.Epoca, r.Datos))); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// sello es una hoja más del árbol: ata la raíz, que es lo que queda en la cadena, al texto entero de las cuentas
// (puntos, recargas y gastos, no solo pagos). No paga nada y su dirección no es de nadie.
func sello(e uint32, datos [32]byte) merkle.Pago {
	h := sha256.Sum256(append([]byte(tipos.VersionProtocolo+"sello"), datos[:]...))
	return merkle.Pago{Epoca: e, Cuenta: common.BytesToAddress(h[12:]), Nuevas: new(big.Int), Uso: new(big.Int)}
}

// Raiz del árbol de pagos con su sello, o cero si no hay pagos.
func (r *Resumen) Raiz() [32]byte {
	if r.Arbol == nil {
		return [32]byte{}
	}
	return r.Arbol.Raiz()
}

// Prueba para cobrar lo de una cuenta.
func (r *Resumen) Prueba(c common.Address) (merkle.Pago, [][32]byte, bool) {
	for _, p := range r.Pagos {
		if p.Cuenta == c {
			h, err := r.Arbol.Prueba(c)
			return merkle.Pago{Epoca: r.Epoca, Cuenta: c, Nuevas: p.Nuevas, Uso: p.Uso}, h, err == nil
		}
	}
	return merkle.Pago{}, nil, false
}

// Referencia convierte unas cuentas pagadas en la historia que usan las épocas siguientes: los puntos de sus
// líneas «p».
func (r *Resumen) Referencia() *Referencia {
	h := &Referencia{Epoca: r.Epoca, Puntos: make(map[common.Address]int64, len(r.Pagos))}
	for _, p := range r.Pagos {
		if p.Puntos > 0 {
			h.Puntos[p.Cuenta] = p.Puntos
		}
	}
	return h
}

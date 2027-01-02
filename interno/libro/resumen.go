package libro

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"colmena/interno/merkle"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Resumen es un texto canónico ya leído. No demuestra nada por sí solo: es el auténtico si y solo si su Raiz,
// que lleva el sello del texto entero, es la que está en la cadena.
type Resumen struct {
	Epoca     uint32
	Red       string
	Unidades  *big.Int
	Uso       *big.Int
	Divisor   int64
	Ref       int64 // época de la que salió quién repasaba; -1 = ninguna
	Inicial   bool  // salió de la historia con la que nació la red
	Perdida   bool  // las cuentas de esa época no aparecían en ningún sitio
	Recibos   int
	Repasos   int
	Puntos    int64 // suma de los puntos con los que se cobró: de ahí sale el divisor de la época siguiente
	Cola      bool  // solo se ha leído el final (ver Cola): no se saben Divisor, Ref, Recibos ni Repasos
	Datos     [32]byte
	Usados    []Usado        // cuentas con vales: lo recargado y lo gastado según estas cuentas
	Ensenado  *Ensenado      // la parte de enseñar; nil si no la había
	Aspirante *PagoAspirante // y la de enseñar a una aspirante; nil si no cobró ninguna
	Pagos     []Pago
	Arbol     *merkle.Arbol // nil si no hay pagos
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

const cabezaCola = tipos.VersionProtocolo + "cola"

// fases es el orden de las líneas de unas cuentas: recibos, repasos, lo gastado, lo enseñado, quién enseñó, la aspirante que cobra, quién la enseñó y los pagos.
const fases = "rdcneaxp"

// EsCola dice si de unas cuentas solo está el final.
func EsCola(texto []byte) bool { return bytes.HasPrefix(texto, []byte(cabezaCola+" ")) }

// Cola es el final de unas cuentas: desde su última línea de trabajo, que es lo único que hace falta después de pagar (quién
// cobró, con qué puntos y lo que gastó cada cuenta). Delante dice cómo iba el sha256 tras lo que se ha quitado: así
// cualquiera termina de calcular el del texto entero, y de él la raíz que está en la cadena. Ocupa unos 80 bytes por
// cuenta, en vez de unos 170 por trabajo: cada voluntario puede guardar las de todas las semanas.
func Cola(texto []byte) []byte {
	i := len(texto)
	for i > 0 {
		j := bytes.LastIndexByte(texto[:i-1], '\n') + 1
		if i = j; !bytes.ContainsRune([]byte("cneaxp"), rune(texto[j])) {
			break
		}
	}
	i -= i % sha256.BlockSize
	if i == 0 || EsCola(texto) {
		return texto
	}
	h := sha256.New()
	h.Write(texto[:i])
	m, err := h.(encoding.BinaryMarshaler).MarshalBinary()
	c := strings.SplitN(string(texto[:min(len(texto), 200)]), " ", 4)
	if err != nil || len(c) < 4 {
		return texto
	}
	return append(fmt.Appendf(nil, "%s %s %s antes=%d estado=%x\n", cabezaCola, c[1], c[2], i, m[4:4+sha256.Size]), texto[i:]...)
}

// abrirCola da el sha256 del texto entero, su época, su red y las líneas que trae la cola. La primera puede ser un trozo de
// otra. Después tiene que venir una de trabajo entera: si no, podrían faltar cuentas y no se notaría.
func abrirCola(b []byte) (datos [32]byte, e uint32, red string, lineas []byte, err error) {
	mal := errors.New("ese final de unas cuentas no tiene la forma acordada")
	cabeza, resto, _ := bytes.Cut(b, []byte{'\n'})
	var antes uint64
	var estado []byte
	if n, x := fmt.Sscanf(string(cabeza), cabezaCola+" e=%d red=%s antes=%d estado=%x", &e, &red, &antes, &estado); x != nil || n != 4 || len(estado) != sha256.Size ||
		antes == 0 || antes%sha256.BlockSize != 0 || string(cabeza) != fmt.Sprintf("%s e=%d red=%s antes=%d estado=%x", cabezaCola, e, red, antes, estado) {
		return datos, 0, "", nil, mal
	}
	h := sha256.New()
	m := append(append([]byte("sha\x03"), estado...), make([]byte, sha256.BlockSize)...)
	if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(binary.BigEndian.AppendUint64(m, antes)); err != nil {
		return datos, 0, "", nil, err
	}
	h.Write(resto)
	h.Sum(datos[:0])
	entera := func(l []byte) bool {
		c := bytes.Split(l, []byte{' '})
		return len(c) == 6 && (string(c[0]) == "r" || string(c[0]) == "d") && EsID(string(c[1]))
	}
	if l, sigue, _ := bytes.Cut(resto, []byte{'\n'}); !entera(l) {
		if l, _, _ := bytes.Cut(sigue, []byte{'\n'}); !entera(l) {
			return datos, 0, "", nil, mal
		}
		resto = sigue
	}
	return datos, e, red, resto, nil
}

// LeerResumen interpreta el texto canónico, o su cola, y rechaza cualquier desviación del formato.
func LeerResumen(b []byte) (*Resumen, error) {
	malo := func(n int) error { return fmt.Errorf("resumen de cuentas: la línea %d no tiene la forma acordada", n) }
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return nil, errors.New("resumen de cuentas incompleto")
	}
	r := &Resumen{Ref: -1, Unidades: new(big.Int), Uso: new(big.Int)}
	n := 1
	if r.Cola = EsCola(b); r.Cola {
		var err error
		if r.Datos, r.Epoca, r.Red, b, err = abrirCola(b); err != nil {
			return nil, err
		}
		n = 2 // la primera, la que lo resume todo, no está
	} else {
		r.Datos = sha256.Sum256(b)
	}
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 0, 4096), 4096)
	var hojas []merkle.Pago
	gastado, nuevas := new(big.Int), new(big.Int)
	ultimo, fase, ensenan, aElla := "", 0, int64(0), int64(0)
	for ; s.Scan(); n++ {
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
			r.Epoca, r.Red, r.Unidades, r.Uso, r.Divisor = uint32(e), v[1], u, x, m
			if r.Inicial = v[5] == "h"; !r.Inicial && v[5] != "-" {
				ref, perdida := strings.CutPrefix(v[5], "-")
				k, err := strconv.ParseUint(ref, 10, 32)
				if err != nil || k+EpocasHistoria > e {
					return nil, malo(n)
				}
				r.Ref, r.Perdida = int64(k), perdida
			}
			continue
		}
		f := strings.Index(fases, c[0])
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
		if f == 3 {
			if r.Ensenado != nil {
				return nil, malo(n)
			}
			if r.Ensenado = leerEnsenado(c); r.Ensenado == nil {
				return nil, malo(n)
			}
			continue
		}
		if f == 4 {
			if r.Ensenado == nil || len(c) != 3 {
				return nil, malo(n)
			}
			d, a := esDir(c[1])
			x, ok := entero(c[2])
			if !a || !ok || !x.IsInt64() || x.Sign() == 0 {
				return nil, malo(n)
			}
			ensenan += x.Int64()
			r.Ensenado.Cuentas = append(r.Ensenado.Cuentas, Ensena{d, x.Int64()})
			continue
		}
		if f == 5 {
			if r.Ensenado == nil || r.Aspirante != nil {
				return nil, malo(n)
			}
			if r.Aspirante = leerAspirante(c, r.Epoca); r.Aspirante == nil {
				return nil, malo(n)
			}
			continue
		}
		if f == 6 {
			if r.Aspirante == nil || len(c) != 3 {
				return nil, malo(n)
			}
			d, a := esDir(c[1])
			x, ok := entero(c[2])
			if !a || !ok || !x.IsInt64() || x.Sign() == 0 {
				return nil, malo(n)
			}
			aElla += x.Int64()
			r.Aspirante.Cuentas = append(r.Aspirante.Cuentas, Ensena{d, x.Int64()})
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
		r.Puntos += p
		nuevas.Add(nuevas, x)
		r.Pagos = append(r.Pagos, Pago{Cuenta: d, Puntos: p, Nuevas: x, Uso: y})
		hojas = append(hojas, merkle.Pago{Epoca: r.Epoca, Cuenta: d, Nuevas: x, Uso: y})
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if r.Cola {
		r.Recibos, r.Repasos, r.Uso = 0, 0, gastado
		r.Unidades.Quo(nuevas, big.NewInt(17))
	}
	if gastado.Cmp(r.Uso) != 0 {
		return nil, errors.New("resumen de cuentas: lo gastado por cada cuenta no suma el uso total")
	}
	if r.Ensenado != nil && r.Ensenado.T != ensenan {
		return nil, errors.New("resumen de cuentas: lo enseñado por cada cuenta no suma el total")
	}
	if r.Aspirante != nil && r.Aspirante.R != aElla {
		return nil, errors.New("resumen de cuentas: lo que se paga a cada cuenta por la aspirante no suma su respaldo")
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

// Minimo dice si la época se cerró sin pagar a nadie: todo pago por trabajo lleva puntos o sale de lo enseñado, y el del Fondo no.
func (r *Resumen) Minimo() bool {
	return r.SinPuntos() && (r.Ensenado == nil || r.Ensenado.U.Sign() == 0) && r.Aspirante == nil
}

// SinPuntos dice si en esa época no cobró nadie por contestar, resolver o repasar. De ella no puede salir quién repasa después, aunque pagara
// a quien enseña.
func (r *Resumen) SinPuntos() bool {
	return !slices.ContainsFunc(r.Pagos, func(p Pago) bool { return p.Puntos > 0 })
}

// leerEnsenado interpreta una línea «n», ya partida. nil si no tiene la forma acordada.
func leerEnsenado(c []string) *Ensenado {
	if len(c) != 8 {
		return nil
	}
	m, ok := entero(c[4])
	t, ok2 := entero(c[5])
	u, ok3 := entero(c[6])
	if !ok || !ok2 || !ok3 || m.Cmp(big.NewInt(MaxMejora)) > 0 || !t.IsInt64() {
		return nil
	}
	x := &Ensenado{Mejora: m.Int64(), T: t.Int64(), U: u}
	for i, a := range []*string{&x.Carrera, &x.Ultimo, &x.Nota} {
		if s := c[i+1]; EsID(s) {
			*a = s
		} else if s != "-" {
			return nil
		}
	}
	if p := c[7]; len(p) == 1 && '1' <= p[0] && p[0] < '1'+tipos.NumPuestos {
		x.Puesto = int(p[0] - '0')
	} else if p != "-" {
		return nil
	}
	// Sin carrera no hay nada más, y sin nota no hay mejora.
	if (x.Carrera == "") != (x.Ultimo == "") || x.Carrera == "" && (x.Nota != "" || x.T != 0) || x.Nota == "" && x.Mejora != 0 || x.T == 0 && u.Sign() != 0 || !puestoVale(x.Carrera, x.Puesto) {
		return nil
	}
	return x
}

// puestoVale mira que una semana pueda ser de ese puesto: sin carrera, de ninguno; con ella también puede no serlo de ninguno, tenga nota o no (Comienzos.deQuienEs, en interno/asiento).
func puestoVale(carrera string, puesto int) bool {
	if carrera == "" {
		return puesto == 0
	}
	return 0 <= puesto && puesto <= tipos.NumPuestos
}

// PorEnsenar dice cuántas de las monedas nuevas de una cuenta son por enseñar, a la IA de la red o a una aspirante. Sale del propio texto, con el mismo reparto.
func (r *Resumen) PorEnsenar(d common.Address) *big.Int {
	n := new(big.Int)
	suma := func(u *big.Int, l []Ensena) {
		if i := slices.IndexFunc(l, func(e Ensena) bool { return e.Cuenta == d }); i >= 0 && u.Sign() > 0 {
			n.Add(n, repartir(new(big.Int).Mul(big.NewInt(17), u), len(l), func(i int) *big.Int { return big.NewInt(l[i].Unidades) })[i])
		}
	}
	if x := r.Ensenado; x != nil {
		suma(x.U, x.Cuentas)
	}
	if x := r.Aspirante; x != nil {
		suma(x.U, x.Cuentas)
	}
	return n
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

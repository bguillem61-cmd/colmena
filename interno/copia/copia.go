// Paquete copia: la copia cerrada de las llaves de los nueve puestos, por si se pierden servidores antes de que la red pueda
// cambiar de manos. Cada servidor cierra las suyas para el código público de una cartera y solo las abren sus 12 palabras.
// Con lo mismo se mandan las recuperadas a un servidor nuevo: cerradas para él.
//
// Un código son los 32 bytes de una clave pública X25519 y 3 de comprobación (los primeros de SHA-256 de "rv1/copia|" y la
// clave), en base32 sin I, L, O ni U y en 14 grupos de 4. Un paquete se cierra con HPKE (RFC 9180: X25519, HKDF-SHA256 y
// AES-256-GCM) con id = "rv1/copia|" + {"servidor":…,"puestos":…}, info = "rv1/pregunta|" + id y datos añadidos = id. Dentro va
// {"número":"llave en hexadecimal"}. Enc y ct, en base64url sin relleno.
package copia

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"colmena/interno/cifrado"
	"colmena/interno/claves"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	etiqueta    = "rv1/copia|"
	letras      = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	largoCodigo = 56
	maxFichero  = 64 << 10
)

var base = base32.NewEncoding(letras).WithPadding(base32.NoPadding)

// ErrOtroCodigo: está cerrada para otra persona u otro servidor.
var ErrOtroCodigo = errors.New("la copia es para otro código")

func suma(clave []byte) []byte {
	h := sha256.Sum256(slices.Concat([]byte(etiqueta), clave))
	return h[:3]
}

// Codigo escribe una clave pública para copiarla a mano.
func Codigo(p *ecdh.PublicKey) string {
	s := base.EncodeToString(slices.Concat(p.Bytes(), suma(p.Bytes())))
	var g []string
	for i := 0; i < len(s); i += 4 {
		g = append(g, s[i:i+4])
	}
	return strings.Join(g, "-")
}

// LeerCodigo entiende un código copiado a mano. Dan igual las mayúsculas, los guiones y los espacios, y confundir el cero con
// la O o el uno con la I o la L. Cualquier otra letra cambiada se descubre por la suma del final.
func LeerCodigo(s string) (*ecdh.PublicKey, error) {
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		switch {
		case unicode.IsSpace(c) || unicode.Is(unicode.Pd, c):
			continue
		case c == 'O':
			c = '0'
		case c == 'I' || c == 'L':
			c = '1'
		case !strings.ContainsRune(letras, c):
			return nil, fmt.Errorf("el código de copia no lleva «%c»", c)
		}
		b.WriteRune(c)
	}
	if b.Len() != largoCodigo {
		return nil, fmt.Errorf("el código de copia tiene %d letras y números, y ahí hay %d", largoCodigo, b.Len())
	}
	x, err := base.DecodeString(b.String())
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(x[32:], suma(x[:32])) {
		return nil, errors.New("el código de copia está mal copiado: compáralo letra a letra con el que enseña el programa")
	}
	return ecdh.X25519().NewPublicKey(x[:32])
}

// Paquete son las llaves de los puestos de un servidor, cerradas. Lo que se ve sin abrirlo no es secreto.
type Paquete struct {
	V        int            `json:"v"`
	Servidor string         `json:"servidor"`
	Codigo   string         `json:"codigo"`  // para quién está cerrado
	Puestos  map[int]string `json:"puestos"` // número (0 a 8) → dirección
	Enc      string         `json:"enc"`
	Ct       string         `json:"ct"`
}

// id ata lo cerrado a su servidor y a la dirección de cada puesto: si algo de eso cambia por el camino, no se abre.
func (p Paquete) id() string {
	b, _ := json.Marshal(struct {
		Servidor string         `json:"servidor"`
		Puestos  map[int]string `json:"puestos"`
	}{p.Servidor, p.Puestos})
	return etiqueta + string(b)
}

func direccion(k *ecdsa.PrivateKey) string { return sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) }

// Cerrar guarda las llaves para quien tenga la clave privada de ese código.
func Cerrar(codigo, servidor string, llaves map[int]*ecdsa.PrivateKey) (Paquete, error) {
	pub, err := LeerCodigo(codigo)
	if err != nil {
		return Paquete{}, err
	}
	p := Paquete{V: 1, Servidor: servidor, Codigo: Codigo(pub), Puestos: map[int]string{}}
	dentro := map[int]string{}
	for n, k := range llaves {
		p.Puestos[n], dentro[n] = direccion(k), hex.EncodeToString(crypto.FromECDSA(k))
	}
	b, err := json.Marshal(dentro)
	if err != nil {
		return Paquete{}, err
	}
	enc, ct, _, err := cifrado.Cerrar(pub.Bytes(), p.id(), b)
	if err != nil {
		return Paquete{}, err
	}
	p.Enc, p.Ct = sobre.B64.EncodeToString(enc), sobre.B64.EncodeToString(ct)
	return p, p.Comprobar()
}

// Comprobar mira todo lo que se puede mirar sin abrirlo.
func (p Paquete) Comprobar() error {
	if p.V != 1 {
		return fmt.Errorf("esta copia es de otra versión del programa (versión %d)", p.V)
	}
	if _, err := LeerCodigo(p.Codigo); err != nil {
		return err
	}
	if len(p.Puestos) == 0 || p.Enc == "" || p.Ct == "" {
		return errors.New("la copia está vacía")
	}
	vistas := map[string]bool{}
	for n, d := range p.Puestos {
		if n < 0 || n >= tipos.NumPuestos || !common.IsHexAddress(d) || d != sobre.Dir(common.HexToAddress(d)) || vistas[d] {
			return errors.New("la copia está estropeada: hay un puesto o una dirección que no puede ser")
		}
		vistas[d] = true
	}
	return nil
}

// Abrir da las llaves, después de comprobar que la de cada puesto es la de su dirección.
func (p Paquete) Abrir(k *ecdh.PrivateKey) (map[int]*ecdsa.PrivateKey, error) {
	if err := p.Comprobar(); err != nil {
		return nil, err
	}
	if pub, _ := LeerCodigo(p.Codigo); !pub.Equal(k.PublicKey()) {
		return nil, ErrOtroCodigo
	}
	enc, err1 := sobre.B64.DecodeString(p.Enc)
	ct, err2 := sobre.B64.DecodeString(p.Ct)
	b, _, err3 := cifrado.Abrir(k, p.id(), enc, ct)
	var dentro map[int]string
	if errors.Join(err1, err2, err3) != nil || json.Unmarshal(b, &dentro) != nil || len(dentro) != len(p.Puestos) {
		return nil, fmt.Errorf("lo guardado del servidor «%s» no se abre: está estropeado o alguien lo ha cambiado", p.Servidor)
	}
	r := map[int]*ecdsa.PrivateKey{}
	for n, d := range p.Puestos {
		x, err := crypto.HexToECDSA(dentro[n])
		if err != nil || direccion(x) != d {
			return nil, fmt.Errorf("la llave guardada del puesto %d no es la de su dirección", n+1)
		}
		r[n] = x
	}
	return r, nil
}

// Fichero es lo que guarda la dueña: los paquetes de todos los servidores, juntos.
type Fichero struct {
	LeeEsto  []string  `json:"lee_esto"`
	V        int       `json:"v"`
	Creada   string    `json:"creada"`
	Codigo   string    `json:"codigo"`
	Paquetes []Paquete `json:"paquetes"`

	Huella string `json:"-"` // para saber si dos ficheros son el mismo
}

// Leer lee una copia y comprueba todo lo que se puede comprobar sin abrirla.
func Leer(ruta string) (Fichero, error) {
	var f Fichero
	b, err := leerPoco(ruta)
	if err != nil {
		return f, fmt.Errorf("no puedo leer la copia: %w", err)
	}
	return Interpretar(b)
}

// Interpretar es Leer con el contenido ya en la mano.
func Interpretar(b []byte) (Fichero, error) {
	var f Fichero
	if json.Unmarshal(b, &f) != nil || len(f.Paquetes) == 0 {
		return f, errors.New("ese fichero no es una copia de las llaves, o está estropeado")
	}
	if f.V != 1 {
		return f, fmt.Errorf("esta copia es de otra versión del programa (versión %d)", f.V)
	}
	h := sha256.Sum256(b)
	f.Huella = hex.EncodeToString(h[:8]) // con menos se podría fabricar otro fichero con la misma
	dirs := map[string]bool{}
	for _, p := range f.Paquetes {
		if err := p.Comprobar(); err != nil {
			return f, err
		}
		if p.Codigo != f.Codigo {
			return f, errors.New("la copia mezcla llaves cerradas para códigos distintos")
		}
		for n, d := range p.Puestos {
			if dirs[d] {
				return f, fmt.Errorf("la copia tiene repetida la llave del puesto %d", n+1)
			}
			dirs[d] = true
		}
	}
	return f, nil
}

func leerPoco(ruta string) ([]byte, error) {
	a, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	b, err := io.ReadAll(io.LimitReader(a, maxFichero+1))
	if err == nil && len(b) > maxFichero {
		err = errors.New("es demasiado grande")
	}
	return b, err
}

// Puestos que guarda, con las direcciones de sus llaves. Lo normal es una; mientras un puesto pasa de un servidor a otro son dos, y
// vale la de quien lo ocupe en cada momento.
func (f Fichero) Puestos() map[int][]string {
	r := map[int][]string{}
	for _, p := range f.Paquetes {
		for n, d := range p.Puestos {
			r[n] = append(r[n], d)
		}
	}
	return r
}

// Probar abre todas las llaves, comprueba que cada una es la de su dirección y no enseña ni guarda ninguna.
func (f Fichero) Probar(k *ecdh.PrivateKey) error {
	for _, p := range f.Paquetes {
		if _, err := p.Abrir(k); err != nil {
			return err
		}
	}
	return nil
}

// Abrir da la llave de cada puesto pedido, por su dirección, y no abre lo que no hace falta.
func (f Fichero) Abrir(k *ecdh.PrivateKey, quienes map[int]string) (map[int]*ecdsa.PrivateKey, error) {
	r := map[int]*ecdsa.PrivateKey{}
	for _, p := range f.Paquetes {
		for n, d := range quienes {
			if p.Puestos[n] != d {
				continue
			}
			l, err := p.Abrir(k)
			if err != nil {
				return nil, err
			}
			r[n] = l[n]
		}
	}
	for n := range quienes {
		if r[n] == nil {
			return nil, fmt.Errorf("la copia no guarda la llave del puesto %d", n+1)
		}
	}
	return r, nil
}

// Recibir guarda con las claves de este servidor las llaves recuperadas que le hayan mandado: los ficheros llaves-*.json de su
// carpeta de datos cerrados para él. Los de otro servidor no los puede abrir y no los toca. Devuelve las claves como quedan.
func Recibir(dir string, c *claves.Claves) (*claves.Claves, error) {
	l, err := fs.Glob(os.DirFS(dir), "llaves-*.json")
	if err != nil || len(l) == 0 {
		return c, err
	}
	yo := Codigo(c.X.PublicKey())
	var fallos []error
	for _, n := range l {
		var p Paquete
		b, err := leerPoco(filepath.Join(dir, n))
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err == nil && p.Codigo != yo {
			continue
		}
		var ll map[int]*ecdsa.PrivateKey
		if err == nil {
			ll, err = p.Abrir(c.X)
		}
		if err == nil {
			err = claves.Anadir(dir, ll)
		}
		if err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", n, err))
		}
	}
	if d, err := claves.Leer(dir); err == nil {
		c = d
	} else {
		fallos = append(fallos, err)
	}
	return c, errors.Join(fallos...)
}

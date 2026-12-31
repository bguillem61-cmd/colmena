// Paquete sobre: firma y comprobación de los mensajes del protocolo.
//
// Firma = personal_sign de Ethereum sobre "rv1/" + tipo + "\n" + sha256hex(cuerpo).
// Identificador del objeto = sha256(cuerpo). Nunca se vuelve a codificar un cuerpo firmado.
package sobre

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

var B64 = base64.RawURLEncoding.Strict()

// ID devuelve el identificador de unos bytes de cuerpo.
func ID(cuerpo []byte) string {
	h := sha256.Sum256(cuerpo)
	return hex.EncodeToString(h[:])
}

func resumenPersonal(msg []byte) []byte {
	return crypto.Keccak256([]byte(fmt.Sprintf("\x19Ethereum Signed Message:\n%d", len(msg))), msg)
}

// FirmarTexto firma un texto con el formato personal_sign (v = 27 o 28).
func FirmarTexto(k *ecdsa.PrivateKey, texto string) (string, error) {
	f, err := crypto.Sign(resumenPersonal([]byte(texto)), k)
	if err != nil {
		return "", err
	}
	f[64] += 27
	return "0x" + hex.EncodeToString(f), nil
}

// QuienFirmoTexto recupera la dirección que firmó un texto. Rechaza firmas maleables.
func QuienFirmoTexto(texto, firma string) (common.Address, error) {
	if len(firma) != 132 || !strings.HasPrefix(firma, "0x") {
		return common.Address{}, errors.New("firma con longitud incorrecta")
	}
	b, err := hex.DecodeString(firma[2:])
	if err != nil {
		return common.Address{}, errors.New("firma no hexadecimal")
	}
	if b[64] != 27 && b[64] != 28 {
		return common.Address{}, errors.New("firma con v incorrecto")
	}
	b[64] -= 27
	r, s := new(bigInt).SetBytes(b[:32]), new(bigInt).SetBytes(b[32:64])
	if !crypto.ValidateSignatureValues(b[64], r, s, true) {
		return common.Address{}, errors.New("firma maleable")
	}
	pub, err := crypto.SigToPub(resumenPersonal([]byte(texto)), b)
	if err != nil {
		return common.Address{}, err
	}
	return crypto.PubkeyToAddress(*pub), nil
}

func textoDe(tipo string, cuerpo []byte) string {
	return tipos.VersionProtocolo + tipo + "\n" + ID(cuerpo)
}

// Cerrar codifica un cuerpo una única vez y lo firma.
func Cerrar(k *ecdsa.PrivateKey, tipo string, cuerpo any) (tipos.Sobre, error) {
	b, err := json.Marshal(cuerpo)
	if err != nil {
		return tipos.Sobre{}, err
	}
	return CerrarBytes(k, tipo, b)
}

// CerrarBytes firma unos bytes exactos.
func CerrarBytes(k *ecdsa.PrivateKey, tipo string, b []byte) (tipos.Sobre, error) {
	f, err := FirmarTexto(k, textoDe(tipo, b))
	if err != nil {
		return tipos.Sobre{}, err
	}
	return tipos.Sobre{T: tipo, C: B64.EncodeToString(b), F: f}, nil
}

// Abierto es un sobre ya comprobado.
type Abierto struct {
	ID     string
	Quien  common.Address
	Cuerpo []byte
}

// Abrir comprueba tipo y firma y devuelve los bytes exactos del cuerpo.
func Abrir(s tipos.Sobre, tipo string) (Abierto, error) {
	if s.T != tipo {
		return Abierto{}, fmt.Errorf("tipo %q, se esperaba %q", s.T, tipo)
	}
	b, err := B64.DecodeString(s.C)
	if err != nil {
		return Abierto{}, errors.New("cuerpo mal codificado")
	}
	q, err := QuienFirmoTexto(textoDe(tipo, b), s.F)
	if err != nil {
		return Abierto{}, err
	}
	return Abierto{ID: ID(b), Quien: q, Cuerpo: b}, nil
}

const maxPartes = 70_000 // en un trabajo caben 64 tareas de 1.024 respuestas

// DeMas dice si un JSON trae muchos más elementos que uno bueno de su tamaño. Cada «0,» de una lista de tareas o de acuses ocupa 48 bytes al leerlo, y otro tanto mientras la lista crece: tres megas de ellos, que comprimidos
// son tres KB, pedían 240 MB.
func DeMas(b []byte) bool {
	coma := []byte{','}
	n := bytes.Count(b, coma)
	mal := func() bool { return n > maxPartes && n > len(b)/16 } // las listas largas de verdad son de identificadores
	for r := b; mal(); {
		i := bytes.Index(r, []byte(`"f":[`)) // las fichas de una respuesta son números: hay muchas y ocupan poco
		if i < 0 {
			return true
		}
		r = r[i+5:]
		j := bytes.IndexByte(r, ']')
		if j < 0 {
			j = len(r)
		}
		n -= bytes.Count(r[:j], coma)
		r = r[j:]
	}
	return false
}

// AbrirEn comprueba el sobre y lee el cuerpo en destino rechazando campos desconocidos.
func AbrirEn(s tipos.Sobre, tipo string, destino any) (Abierto, error) {
	a, err := Abrir(s, tipo)
	if err != nil {
		return a, err
	}
	if DeMas(a.Cuerpo) {
		return a, errors.New("trae más cosas de las que caben en un mensaje")
	}
	d := json.NewDecoder(strings.NewReader(string(a.Cuerpo)))
	d.DisallowUnknownFields()
	if err := d.Decode(destino); err != nil {
		return a, fmt.Errorf("cuerpo no válido: %w", err)
	}
	if d.More() {
		return a, errors.New("sobran datos tras el cuerpo")
	}
	return a, nil
}

// Dir devuelve la forma canónica (minúsculas) de una dirección.
func Dir(a common.Address) string { return strings.ToLower(a.Hex()) }

// TextoCuenta es lo que firma la cuenta de cobro para aceptar a un nodo.
func TextoCuenta(nodo common.Address) string {
	return tipos.VersionProtocolo + "cuenta\n" + Dir(nodo)
}

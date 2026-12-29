// Paquete cifrado: la pregunta viaja cerrada desde quien pregunta hasta el equipo que contesta.
// Las puertas intermedias no pueden leerla. HPKE (RFC 9180): X25519, HKDF-SHA256, AES-256-GCM.
package cifrado

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

const infoPregunta = "rv1/pregunta|"

func NuevaClave() (*ecdh.PrivateKey, error) { return ecdh.X25519().GenerateKey(rand.Reader) }

// Cerrar cifra la pregunta para la clave de un equipo. Devuelve también con qué abrir la respuesta.
func Cerrar(pub []byte, id string, texto []byte) (enc, ct []byte, exp func(string) ([]byte, error), err error) {
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, nil, nil, err
	}
	pk, err := hpke.NewDHKEMPublicKey(p)
	if err != nil {
		return nil, nil, nil, err
	}
	enc, s, err := hpke.NewSender(pk, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(infoPregunta+id))
	if err != nil {
		return nil, nil, nil, err
	}
	ct, err = s.Seal([]byte(id), texto)
	if err != nil {
		return nil, nil, nil, err
	}
	return enc, ct, func(c string) ([]byte, error) { return s.Export(c, 44) }, nil
}

// Abrir descifra una pregunta dirigida a esta clave.
func Abrir(priv *ecdh.PrivateKey, id string, enc, ct []byte) (texto []byte, exp func(string) ([]byte, error), err error) {
	k, err := hpke.NewDHKEMPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	r, err := hpke.NewRecipient(enc, k, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(infoPregunta+id))
	if err != nil {
		return nil, nil, err
	}
	texto, err = r.Open([]byte(id), ct)
	if err != nil {
		return nil, nil, err
	}
	return texto, func(c string) ([]byte, error) { return r.Export(c, 44) }, nil
}

// Flujo cifra o descifra los trozos de una respuesta. La sal nueva por ejecución evita repetir
// números de un solo uso si el equipo se reinicia y contesta otra vez.
type Flujo struct {
	aead cipher.AEAD
	base [12]byte
	id   string
	num  uint64
	fin  bool
}

func NuevaSal() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func NuevoFlujo(exp func(string) ([]byte, error), id, sal string) (*Flujo, error) {
	if len(sal) != 32 {
		return nil, errors.New("sal con longitud incorrecta")
	}
	m, err := exp("rv1/respuesta|" + sal)
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(m[:32])
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	f := &Flujo{aead: g, id: id}
	copy(f.base[:], m[32:])
	return f, nil
}

func (f *Flujo) nonce() []byte {
	n := f.base
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], f.num)
	for i := range c {
		n[4+i] ^= c[i]
	}
	return n[:]
}

func (f *Flujo) aad(ultimo bool) []byte { return fmt.Appendf(nil, "%s|%d|%t", f.id, f.num, ultimo) }

func (f *Flujo) Cerrar(trozo []byte, ultimo bool) ([]byte, error) {
	if f.fin {
		return nil, errors.New("la respuesta ya había terminado")
	}
	ct := f.aead.Seal(nil, f.nonce(), trozo, f.aad(ultimo))
	f.num++
	f.fin = ultimo
	return ct, nil
}

func (f *Flujo) Abrir(ct []byte, ultimo bool) ([]byte, error) {
	if f.fin {
		return nil, errors.New("la respuesta ya había terminado")
	}
	t, err := f.aead.Open(nil, f.nonce(), ct, f.aad(ultimo))
	if err != nil {
		return nil, errors.New("trozo alterado o fuera de orden")
	}
	f.num++
	f.fin = ultimo
	return t, nil
}

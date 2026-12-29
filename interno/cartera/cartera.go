// Paquete cartera: la cartera de una persona normal. Son 12 palabras (BIP-39) de las que salen dos
// claves: la cuenta donde se cobra (m/44'/60'/0'/0/0) y la del ordenador que ayuda (…/1).
//
// El fichero solo lo puede leer su dueño, puede llevar contraseña y nunca se escribe encima de otra
// cartera. Las palabras solo salen si alguien las pide con Palabras.
package cartera

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"colmena/interno/sobre"

	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/scrypt"
	"golang.org/x/text/unicode/norm"
)

// Fichero es el nombre normal de la cartera dentro de la carpeta de datos.
const Fichero = "cartera.json"

// MinContrasena es lo más corto que se admite: una contraseña más corta no protege nada.
const MinContrasena = 8

const (
	numeroPalabras = 12
	aviso          = "Este fichero abre tu cartera. No lo compartas ni lo subas a ningún sitio."
	maxFichero     = 64 << 10
	// scrypt: unos 128 MB y menos de un segundo en un ordenador normal.
	scryptN, scryptR, scryptP = 1 << 17, 8, 1
)

var (
	ErrYaExiste        = errors.New("en ese sitio ya hay una cartera; no la toco. Si quieres otra, usa otra carpeta")
	ErrNoHay           = errors.New("no hay ninguna cartera en ese sitio; créala primero")
	ErrContrasena      = errors.New("la contraseña no es correcta")
	ErrFaltaContrasena = errors.New("esta cartera tiene contraseña: hace falta escribirla")
	ErrPalabras        = errors.New("esas palabras no forman una cartera: deben ser 12, en inglés, bien escritas y en el mismo orden")
	ErrEstropeada      = errors.New("el fichero de la cartera está estropeado; puedes recuperarla con tus 12 palabras")
)

// Cartera abierta: tiene las claves en memoria.
type Cartera struct {
	ruta     string
	entropia []byte
	cuenta   *ecdsa.PrivateKey
	nodo     *ecdsa.PrivateKey
}

type fichero struct {
	V       int      `json:"v"`
	Aviso   string   `json:"aviso"`
	Cuenta  string   `json:"cuenta"`
	Nodo    string   `json:"nodo"`
	Abierta string   `json:"entropia,omitempty"` // sin contraseña: 16 bytes en hexadecimal
	Cerrada *cerrada `json:"cerrada,omitempty"`
}

type cerrada struct {
	KDF   string `json:"kdf"`
	N     int    `json:"n"`
	R     int    `json:"r"`
	P     int    `json:"p"`
	Sal   string `json:"sal"`
	Nonce string `json:"nonce"`
	Ct    string `json:"ct"`
}

// Ficha es lo que se puede saber de una cartera sin abrirla.
type Ficha struct {
	Cuenta        common.Address
	Nodo          common.Address
	ConContrasena bool
}

// Crear hace una cartera nueva con 12 palabras al azar. contrasena puede estar vacía.
func Crear(ruta, contrasena string) (*Cartera, error) {
	e, err := bip39.NewEntropy(128)
	if err != nil {
		return nil, fmt.Errorf("este ordenador no da números al azar: %w", err)
	}
	return nueva(ruta, e, contrasena)
}

// Recuperar vuelve a hacer una cartera a partir de sus 12 palabras. Vale también donde ya hay otra, o una estropeada:
// la que había no se borra, se queda al lado con otro nombre, que se devuelve ("" si no había ninguna).
func Recuperar(ruta, palabras, contrasena string) (c *Cartera, apartada string, err error) {
	e, err := entropiaDe(palabras)
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Lstat(ruta); err == nil {
		for i := 1; ; i++ {
			apartada = fmt.Sprintf("%s-apartada-%d.json", strings.TrimSuffix(ruta, ".json"), i)
			if _, err := os.Lstat(apartada); errors.Is(err, os.ErrNotExist) {
				break
			} else if err != nil {
				return nil, "", err
			}
		}
		if err := os.Rename(ruta, apartada); err != nil {
			return nil, "", fmt.Errorf("no puedo apartar la cartera que hay: %w", err)
		}
	}
	if c, err = nueva(ruta, e, contrasena); err != nil && apartada != "" {
		if e := os.Rename(apartada, ruta); e != nil {
			return nil, "", fmt.Errorf("%w; la que había está en %s", err, apartada)
		}
		apartada = ""
	}
	return c, apartada, err
}

// DePalabras abre en memoria la cartera de unas 12 palabras. No escribe nada: sirve para enseñar su dirección antes de
// recuperarla.
func DePalabras(palabras string) (*Cartera, error) {
	e, err := entropiaDe(palabras)
	if err != nil {
		return nil, err
	}
	return derivar(e)
}

// NoExisten dice cuáles de esas palabras no están en la lista de las carteras, contando desde 1. Las vacías no cuentan.
func NoExisten(palabras []string) []int {
	var r []int
	for i, p := range palabras {
		if p = strings.TrimSpace(normal(p)); p == "" {
			continue
		}
		if _, hay := bip39.GetWordIndex(p); !hay {
			r = append(r, i+1)
		}
	}
	return r
}

// normal: da igual cómo se escriban las mayúsculas y los acentos.
func normal(s string) string { return strings.ToLower(norm.NFKD.String(s)) }

func entropiaDe(palabras string) ([]byte, error) {
	l := strings.Fields(normal(palabras))
	if len(l) != numeroPalabras {
		return nil, ErrPalabras
	}
	e, err := bip39.EntropyFromMnemonic(strings.Join(l, " "))
	if err != nil {
		return nil, ErrPalabras
	}
	return e, nil
}

func nueva(ruta string, entropia []byte, contrasena string) (*Cartera, error) {
	if _, err := os.Lstat(ruta); err == nil {
		return nil, ErrYaExiste // se mira antes para no pedir trabajo inútil; escribirNuevo lo garantiza
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no puedo mirar si ya hay una cartera en %s: %w", ruta, err)
	}
	c, err := derivar(entropia)
	if err != nil {
		return nil, err
	}
	b, err := c.codificar(contrasena)
	if err != nil {
		return nil, err
	}
	if err := escribirNuevo(ruta, b); err != nil {
		return nil, err
	}
	// Se vuelve a leer del disco: nadie debe cobrar en una cartera que luego no se pueda abrir.
	d, err := Abrir(ruta, contrasena)
	if err != nil {
		return nil, fmt.Errorf("la cartera se ha guardado mal: %w", err)
	}
	if d.Cuenta() != c.Cuenta() || d.Nodo() != c.Nodo() {
		return nil, ErrEstropeada
	}
	return d, nil
}

// derivar saca las dos claves de las 12 palabras, como cualquier otra cartera de Ethereum.
func derivar(entropia []byte) (*Cartera, error) {
	p, err := bip39.NewMnemonic(entropia)
	if err != nil || len(strings.Fields(p)) != numeroPalabras {
		return nil, ErrEstropeada
	}
	raiz, err := hdkeychain.NewMaster(bip39.NewSeed(p, ""), &chaincfg.MainNetParams)
	if err != nil {
		return nil, fmt.Errorf("no puedo sacar las claves de las palabras: %w", err)
	}
	k := raiz
	const duro = hdkeychain.HardenedKeyStart
	for _, i := range []uint32{duro + 44, duro + 60, duro + 0, 0} {
		if k, err = k.Derive(i); err != nil {
			return nil, fmt.Errorf("no puedo sacar las claves de las palabras: %w", err)
		}
	}
	hija := func(i uint32) (*ecdsa.PrivateKey, error) {
		h, err := k.Derive(i)
		if err != nil {
			return nil, err
		}
		e, err := h.ECPrivKey()
		if err != nil {
			return nil, err
		}
		return crypto.ToECDSA(e.Serialize())
	}
	c := &Cartera{entropia: append([]byte(nil), entropia...)}
	if c.cuenta, err = hija(0); err != nil {
		return nil, err
	}
	if c.nodo, err = hija(1); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Cartera) codificar(contrasena string) ([]byte, error) {
	f := fichero{V: 1, Aviso: aviso, Cuenta: sobre.Dir(c.Cuenta()), Nodo: sobre.Dir(c.Nodo())}
	if contrasena == "" {
		f.Abierta = hex.EncodeToString(c.entropia)
	} else {
		if utf8.RuneCountInString(contrasena) < MinContrasena {
			return nil, fmt.Errorf("la contraseña debe tener al menos %d letras o números", MinContrasena)
		}
		x := cerrada{KDF: "scrypt", N: scryptN, R: scryptR, P: scryptP}
		sal, nonce := make([]byte, 32), make([]byte, 12)
		for _, b := range [][]byte{sal, nonce} {
			if _, err := rand.Read(b); err != nil {
				return nil, err
			}
		}
		x.Sal, x.Nonce = hex.EncodeToString(sal), hex.EncodeToString(nonce)
		a, err := x.cifra(contrasena)
		if err != nil {
			return nil, err
		}
		x.Ct = hex.EncodeToString(a.Seal(nil, nonce, c.entropia, f.atado()))
		f.Cerrada = &x
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// atado une las direcciones visibles al contenido cifrado: si alguien las cambia, no se abre.
func (f fichero) atado() []byte {
	return []byte("rv1/cartera|" + f.Cuenta + "|" + f.Nodo)
}

func (x cerrada) cifra(contrasena string) (cipher.AEAD, error) {
	// Límites: un fichero manipulado no puede dejar el ordenador sin memoria.
	if x.KDF != "scrypt" || x.N < 1<<14 || x.N > 1<<20 || x.N&(x.N-1) != 0 || x.R < 1 || x.R > 16 || x.P < 1 || x.P > 4 {
		return nil, ErrEstropeada
	}
	sal, err := hex.DecodeString(x.Sal)
	if err != nil || len(sal) < 16 {
		return nil, ErrEstropeada
	}
	// La misma contraseña se escribe con bytes distintos en cada sistema si lleva acentos.
	k, err := scrypt.Key([]byte(norm.NFKC.String(contrasena)), sal, x.N, x.R, x.P, 32)
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func leerFichero(ruta string) (fichero, error) {
	var f fichero
	a, err := os.Open(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return f, ErrNoHay
	}
	if err != nil {
		return f, fmt.Errorf("no puedo leer la cartera: %w", err)
	}
	defer a.Close()
	// Si alguien ha abierto los permisos del fichero, se vuelven a cerrar.
	if s, err := a.Stat(); err != nil {
		return f, err
	} else if s.IsDir() {
		return f, fmt.Errorf("%s es una carpeta, no una cartera", ruta)
	} else if runtime.GOOS != "windows" && s.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(ruta, 0o600); err != nil {
			return f, fmt.Errorf("otras personas de este ordenador pueden leer tu cartera y no puedo evitarlo: %w", err)
		}
	}
	b, err := io.ReadAll(io.LimitReader(a, maxFichero+1))
	if err != nil {
		return f, fmt.Errorf("no puedo leer la cartera: %w", err)
	}
	if len(b) > maxFichero || json.Unmarshal(b, &f) != nil {
		return f, ErrEstropeada
	}
	if f.V != 1 {
		return f, fmt.Errorf("esta cartera es de otra versión del programa (versión %d)", f.V)
	}
	if !common.IsHexAddress(f.Cuenta) || !common.IsHexAddress(f.Nodo) || (f.Abierta == "") == (f.Cerrada == nil) {
		return f, ErrEstropeada
	}
	return f, nil
}

// Ver lee las direcciones de una cartera sin abrirla.
func Ver(ruta string) (Ficha, error) {
	f, err := leerFichero(ruta)
	if err != nil {
		return Ficha{}, err
	}
	return Ficha{Cuenta: common.HexToAddress(f.Cuenta), Nodo: common.HexToAddress(f.Nodo), ConContrasena: f.Cerrada != nil}, nil
}

// Abrir lee la cartera. Si tiene contraseña y no se da, devuelve ErrFaltaContrasena.
func Abrir(ruta, contrasena string) (*Cartera, error) {
	f, err := leerFichero(ruta)
	if err != nil {
		return nil, err
	}
	var e []byte
	if f.Cerrada == nil {
		if e, err = hex.DecodeString(f.Abierta); err != nil {
			return nil, ErrEstropeada
		}
	} else {
		if contrasena == "" {
			return nil, ErrFaltaContrasena
		}
		nonce, err1 := hex.DecodeString(f.Cerrada.Nonce)
		ct, err2 := hex.DecodeString(f.Cerrada.Ct)
		if err1 != nil || err2 != nil || len(nonce) != 12 {
			return nil, ErrEstropeada
		}
		a, err := f.Cerrada.cifra(contrasena)
		if err != nil {
			return nil, err
		}
		if e, err = a.Open(nil, nonce, ct, f.atado()); err != nil {
			return nil, ErrContrasena
		}
	}
	if len(e) != 16 {
		return nil, ErrEstropeada
	}
	c, err := derivar(e)
	if err != nil {
		return nil, err
	}
	if sobre.Dir(c.Cuenta()) != strings.ToLower(f.Cuenta) || sobre.Dir(c.Nodo()) != strings.ToLower(f.Nodo) {
		return nil, ErrEstropeada
	}
	c.ruta = ruta
	return c, nil
}

// CambiarContrasena guarda la misma cartera con otra contraseña ("" para quitarla).
func (c *Cartera) CambiarContrasena(nueva string) error {
	if c.ruta == "" {
		return errors.New("esta cartera no está en ningún fichero")
	}
	b, err := c.codificar(nueva)
	if err != nil {
		return err
	}
	tmp, err := temporal(filepath.Dir(c.ruta), b)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, c.ruta); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("no puedo guardar la cartera: %w", err)
	}
	return sincronizarCarpeta(filepath.Dir(c.ruta))
}

// Cuenta es la dirección donde se cobra.
func (c *Cartera) Cuenta() common.Address { return crypto.PubkeyToAddress(c.cuenta.PublicKey) }

// Nodo es la dirección de este ordenador dentro de la red.
func (c *Cartera) Nodo() common.Address { return crypto.PubkeyToAddress(c.nodo.PublicKey) }

// ClaveCuenta firma pagos y vales. No debe salir del ordenador de su dueño.
func (c *Cartera) ClaveCuenta() *ecdsa.PrivateKey { return c.cuenta }

// ClaveNodo firma el trabajo de este ordenador. No puede mover monedas.
func (c *Cartera) ClaveNodo() *ecdsa.PrivateKey { return c.nodo }

// Palabras devuelve las 12 palabras. Solo hay que llamarla si la persona las pide.
func (c *Cartera) Palabras() (string, error) { return bip39.NewMnemonic(c.entropia) }

// ClaveX es la clave con la que se cierran las preguntas para este ordenador. Siempre es la misma.
func (c *Cartera) ClaveX() (*ecdh.PrivateKey, error) { return ClaveXDe(c.nodo) }

// ClaveXDe saca la clave X25519 de la clave de un nodo, para servidores que solo tienen esa.
func ClaveXDe(nodo *ecdsa.PrivateKey) (*ecdh.PrivateKey, error) {
	if nodo == nil {
		return nil, errors.New("falta la clave del nodo")
	}
	return claveX(crypto.FromECDSA(nodo), "rv1/clave_x")
}

// ClaveCopia abre la copia de las llaves de los puestos (interno/copia). Sale de las 12 palabras y no de otra clave: quien
// solo tenga la de la cuenta o la del ordenador no puede abrirla.
func (c *Cartera) ClaveCopia() (*ecdh.PrivateKey, error) { return claveX(c.entropia, "rv1/copia") }

func claveX(secreto []byte, etiqueta string) (*ecdh.PrivateKey, error) {
	k, err := hkdf.Key(sha256.New, secreto, nil, etiqueta, 32)
	if err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(k)
}

// --- Escritura ---

func temporal(dir string, b []byte) (string, error) {
	t, err := os.CreateTemp(dir, ".cartera-*") // CreateTemp ya la crea solo para su dueño
	if err != nil {
		return "", fmt.Errorf("no puedo escribir en %s: %w", dir, err)
	}
	_, err = t.Write(b)
	err = errors.Join(err, t.Sync(), t.Close())
	if err != nil {
		os.Remove(t.Name())
		return "", fmt.Errorf("no puedo guardar la cartera: %w", err)
	}
	return t.Name(), nil
}

// escribirNuevo guarda el fichero entero o nada, y nunca encima de otro.
func escribirNuevo(ruta string, b []byte) error {
	dir := filepath.Dir(ruta)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("no puedo crear la carpeta %s: %w", dir, err)
	}
	tmp, err := temporal(dir, b)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	err = os.Link(tmp, ruta) // a diferencia de mover, falla si ya hay algo con ese nombre
	if errors.Is(err, os.ErrExist) {
		return ErrYaExiste
	}
	if err != nil {
		// Algunos discos (memorias USB) no saben enlazar: se crea el fichero solo si no existe.
		f, err := os.OpenFile(ruta, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			return ErrYaExiste
		}
		if err != nil {
			return fmt.Errorf("no puedo guardar la cartera: %w", err)
		}
		_, err = f.Write(b)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			os.Remove(ruta)
			return fmt.Errorf("no puedo guardar la cartera: %w", err)
		}
	}
	return sincronizarCarpeta(dir)
}

func sincronizarCarpeta(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // Windows no permite hacerlo con una carpeta y no lo necesita
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) && !os.IsPermission(err) {
		return fmt.Errorf("no puedo asegurar que la cartera quede guardada: %w", err)
	}
	return nil
}

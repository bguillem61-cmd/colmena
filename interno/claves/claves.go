// Paquete claves: las claves de un servidor nacen en el propio servidor y no salen de él. De las de sus puestos hay además
// una copia cerrada, por si se pierde la máquina (interno/copia).
package claves

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Fichero claves.json, solo legible por el usuario del servicio.
type fichero struct {
	V        int               `json:"v"`
	Servicio string            `json:"servicio"` // paga comisiones; no tiene ningún permiso
	Puerta   string            `json:"puerta"`
	Nodo     string            `json:"nodo"` // equipo identificado que contesta
	Arbitro  string            `json:"arbitro"`
	ClaveX   string            `json:"clave_x"`
	Puestos  map[string]string `json:"puestos"`
}

type Claves struct {
	Servicio, Puerta, Nodo, Arbitro *ecdsa.PrivateKey
	X                               *ecdh.PrivateKey
	Puestos                         map[int]*ecdsa.PrivateKey
}

// Publicas es lo único que se enseña fuera.
type Publicas struct {
	ID       string         `json:"id"`
	Servicio string         `json:"servicio"`
	Puerta   string         `json:"puerta"`
	Nodo     string         `json:"nodo"`
	Arbitro  string         `json:"arbitro"`
	ClaveX   string         `json:"clave_x"`
	Puestos  map[int]string `json:"puestos"`
}

func nueva() (string, error) {
	k, err := crypto.GenerateKey()
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(crypto.FromECDSA(k)), nil
}

// AbrirOCrear lee las claves o las crea la primera vez. Nunca sobrescribe un fichero existente, salvo uno vacío de verdad.
func AbrirOCrear(dir string, puestos []int) (*Claves, error) {
	ruta := filepath.Join(dir, "claves.json")
	if err := quitarVacio(ruta); err != nil {
		return nil, err
	}
	if _, err := os.Stat(ruta); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		f := fichero{V: 1, Puestos: map[string]string{}}
		for _, d := range []*string{&f.Servicio, &f.Puerta, &f.Nodo, &f.Arbitro} {
			s, err := nueva()
			if err != nil {
				return nil, err
			}
			*d = s
		}
		for _, n := range puestos {
			s, err := nueva()
			if err != nil {
				return nil, err
			}
			f.Puestos[fmt.Sprint(n)] = s
		}
		x, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		f.ClaveX = base64.RawURLEncoding.EncodeToString(x.Bytes())
		b, _ := json.Marshal(f)
		if err := estrenar(ruta, b); err != nil {
			return nil, err
		}
	}
	return Leer(dir)
}

// quitarVacio aparta un claves.json sin nada dentro: lo dejaba la versión anterior si el disco se llenaba justo al crearlo, y el servidor ya no arrancaba. No hay ninguna llave que perder, pero se dice, por si las hubo. Primero se mueve y luego
// se mira otra vez: si entretanto otro proceso ha puesto el suyo, se le devuelve.
func quitarVacio(ruta string) error {
	vacio := func(r string) bool { i, err := os.Stat(r); return err == nil && i.Size() == 0 }
	if !vacio(ruta) {
		return nil
	}
	apartado := ruta + ".vacio"
	if err := os.Rename(ruta, apartado); err != nil {
		return err
	}
	if !vacio(apartado) {
		return os.Link(apartado, ruta) // y lo apartado se queda, que son llaves
	}
	slog.Warn("el fichero de las llaves estaba vacío: hago otras nuevas. Si este servidor ya llevaba algún puesto, recupera las suyas de la copia con «red silla recuperar»", "fichero", ruta)
	return os.Remove(apartado)
}

// estrenar deja el fichero entero o no lo deja. A medias, por falta de sitio o porque se vaya la luz, no lo entendería nadie, y el servidor no volvería a arrancar hasta que alguien lo borrara. Si otro proceso lo acaba de crear, vale el suyo.
func estrenar(ruta string, b []byte) error {
	t, err := os.CreateTemp(filepath.Dir(ruta), ".claves-*") // CreateTemp ya lo crea solo para su dueño
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err = errors.Join(err, t.Sync(), t.Close()); err != nil {
		return fmt.Errorf("no puedo guardar las llaves: %w", err)
	}
	if err = os.Link(t.Name(), ruta); err == nil || errors.Is(err, os.ErrExist) { // a diferencia de mover, no pisa nada
		return nil
	}
	h, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // hay discos que no saben enlazar
	if errors.Is(err, os.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = h.Write(b)
	if err = errors.Join(err, h.Sync(), h.Close()); err != nil {
		os.Remove(ruta)
		return fmt.Errorf("no puedo guardar las llaves: %w", err)
	}
	return nil
}

// Anadir guarda las llaves recuperadas de unos puestos con las demás claves de esa carpeta, que crea si no las hay. Nunca pisa
// la llave de un puesto con otra distinta.
func Anadir(dir string, puestos map[int]*ecdsa.PrivateKey) error {
	if _, err := AbrirOCrear(dir, nil); err != nil {
		return err
	}
	ruta := filepath.Join(dir, "claves.json")
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	var f fichero
	if err := json.Unmarshal(b, &f); err != nil {
		return errors.New("claves.json está dañado")
	}
	if f.Puestos == nil {
		f.Puestos = map[string]string{}
	}
	for n, k := range puestos {
		h := hex.EncodeToString(crypto.FromECDSA(k))
		if ya := f.Puestos[fmt.Sprint(n)]; ya != "" && !strings.EqualFold(ya, h) {
			return fmt.Errorf("en %s ya hay otra llave para el puesto %d: no la toco", dir, n+1)
		}
		f.Puestos[fmt.Sprint(n)] = h
	}
	if b, err = json.Marshal(f); err != nil {
		return err
	}
	// Entero o nada: si se va la luz a mitad, queda el de antes. CreateTemp ya lo crea solo para su dueño.
	t, err := os.CreateTemp(dir, ".claves-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err = errors.Join(err, mismoDueno(t, dir), t.Sync(), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

func Leer(dir string) (*Claves, error) {
	b, err := os.ReadFile(filepath.Join(dir, "claves.json"))
	if err != nil {
		return nil, err
	}
	var f fichero
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, errors.New("claves.json está dañado")
	}
	c := &Claves{Puestos: map[int]*ecdsa.PrivateKey{}}
	for _, p := range []struct {
		h string
		d **ecdsa.PrivateKey
	}{{f.Servicio, &c.Servicio}, {f.Puerta, &c.Puerta}, {f.Nodo, &c.Nodo}, {f.Arbitro, &c.Arbitro}} {
		k, err := crypto.HexToECDSA(p.h)
		if err != nil {
			return nil, errors.New("claves.json contiene una clave no válida")
		}
		*p.d = k
	}
	for n, h := range f.Puestos {
		var i int
		if _, err := fmt.Sscan(n, &i); err != nil || i < 0 || i > 8 {
			return nil, errors.New("claves.json contiene un puesto imposible")
		}
		k, err := crypto.HexToECDSA(h)
		if err != nil {
			return nil, errors.New("claves.json contiene una clave no válida")
		}
		c.Puestos[i] = k
	}
	x, err := base64.RawURLEncoding.DecodeString(f.ClaveX)
	if err != nil {
		return nil, err
	}
	if c.X, err = ecdh.X25519().NewPrivateKey(x); err != nil {
		return nil, err
	}
	return c, nil
}

// dir en minúsculas, como manda el protocolo.
func dir(k *ecdsa.PrivateKey) string {
	return strings.ToLower(crypto.PubkeyToAddress(k.PublicKey).Hex())
}

func (c *Claves) Publicas(id string) Publicas {
	p := Publicas{ID: id, Servicio: dir(c.Servicio), Puerta: dir(c.Puerta), Nodo: dir(c.Nodo), Arbitro: dir(c.Arbitro),
		ClaveX: base64.RawURLEncoding.EncodeToString(c.X.PublicKey().Bytes()), Puestos: map[int]string{}}
	for n, k := range c.Puestos {
		p.Puestos[n] = dir(k)
	}
	return p
}

func (c *Claves) NumerosDePuesto() []int {
	var r []int
	for n := range c.Puestos {
		r = append(r, n)
	}
	sort.Ints(r)
	return r
}

// DireccionPuesto facilita comprobar que un servidor tiene la silla que dice red.json.
func (c *Claves) DireccionPuesto(n int) (common.Address, bool) {
	k, ok := c.Puestos[n]
	if !ok {
		return common.Address{}, false
	}
	return crypto.PubkeyToAddress(k.PublicKey), true
}

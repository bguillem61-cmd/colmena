package enlace

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Saludo es lo que una puerta demuestra: que tiene una clave, que es de esta red y qué hora cree que es.
type Saludo struct {
	URL      string
	Dir      string        // dirección con la que firma
	Desfase  time.Duration // hora de la puerta menos la de este ordenador
	Latencia time.Duration
	Version  string
	SuNombre bool   // firma el nombre por el que se la ha llamado: el saludo no es el de otra puerta, repetido
	Servidor string // en cuál está (Servidor)
}

// Hola pide a una puerta que firme un número al azar. Una grabación de otro día no vale.
func Hola(ctx context.Context, c *http.Client, base, red string, ahora func() time.Time) (Saludo, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Saludo{}, err
	}
	reto := hex.EncodeToString(b[:])
	var r ConSobre
	base = strings.TrimRight(base, "/")
	ini := ahora()
	ctx, dir := VerDireccion(ctx, base)
	if _, err := Pedir(ctx, c, http.MethodGet, base+"/v1/hola?nombre=1&reto="+reto, nil, &r, MaxCuerpo); err != nil {
		return Saludo{}, err
	}
	fin := ahora()
	var h tipos.Hola
	a, err := sobre.AbrirEn(r.Sobre, tipos.THola, &h)
	if err != nil {
		return Saludo{}, errors.New("el saludo de la puerta no tiene una firma buena")
	}
	switch {
	case h.Reto != reto:
		return Saludo{}, errors.New("la puerta contestó a otro saludo")
	case !strings.EqualFold(h.Red, red):
		return Saludo{}, errors.New("esa puerta es de otra red")
	}
	medio := ini.Add(fin.Sub(ini) / 2)
	return Saludo{URL: base, Dir: sobre.Dir(a.Quien), Desfase: time.UnixMilli(h.Ms).Sub(medio), Latencia: fin.Sub(ini), Version: h.Version,
		SuNombre: MismoNombre(NombreDe(base), h.Puerta), Servidor: Servidor(base, dir())}, nil
}

// FirmarHola crea la respuesta de una puerta. nombre es con el que se ha llegado a ella; vacío, no se dice.
func FirmarHola(k *ecdsa.PrivateKey, red, nombre, reto, version string, ahora time.Time) (tipos.Sobre, error) {
	return sobre.Cerrar(k, tipos.THola, tipos.Hola{V: 1, Red: red, Reto: reto, Ms: ahora.UnixMilli(), Version: version, Puerta: nombre})
}

// NombreDe es cómo se llama una puerta en su dirección, con puerto si lo lleva.
func NombreDe(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Host
}

// MismoNombre dice si el nombre que lleva la dirección de una puerta es el que ella sabe que tiene. Por una
// conexión cifrada solo conoce su nombre o su dirección numérica, sin puerto.
func MismoNombre(enSuDireccion, suyo string) bool {
	if suyo == "" || strings.EqualFold(enSuDireccion, suyo) {
		return suyo != ""
	}
	h := enSuDireccion
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	h = strings.Trim(h, "[]")
	if a, err := netip.ParseAddr(h); err == nil {
		b, err := netip.ParseAddr(suyo)
		return err == nil && a.Unmap() == b.Unmap()
	}
	return strings.EqualFold(h, suyo)
}

// Titulares dice qué puesto (0..8) ocupaba una cuenta en un instante (segundos unix). Lo cumplen
// *libro.Sillas y *sillas.Seguidor.
type Titulares interface {
	De(quien common.Address, unix int64) (int, bool)
}

// RevisarAcuse comprueba que un acuse es de quien ocupaba un puesto de la red a la hora que dice y que habla
// de ese objeto. Devuelve el puesto y la hora.
func RevisarAcuse(s tipos.Sobre, red, tipo, id string, puestos Titulares) (int, int64, error) {
	var a tipos.Acuse
	x, err := sobre.AbrirEn(s, tipos.TAcuse, &a)
	if err != nil {
		return 0, 0, err
	}
	if a.T != tipo || a.ID != id || !strings.EqualFold(a.Red, red) {
		return 0, 0, errors.New("acuse de otro objeto")
	}
	if puestos == nil {
		return 0, 0, errors.New("no sé quién ocupa cada puesto")
	}
	n, es := puestos.De(x.Quien, a.Ms/1000)
	if !es || n < 0 || n >= tipos.NumPuestos {
		return 0, 0, errors.New("acuse de alguien que no ocupaba un puesto a esa hora")
	}
	return n, a.Ms, nil
}

// Acuses reúne los acuses buenos de puestos distintos sobre un objeto.
type Acuses struct {
	Red, T, ID   string
	Puestos      Titulares
	Desde, Hasta int64 // ms entre los que un acuse de este objeto es posible; Hasta = 0: no se mira
	por          map[int]tipos.Sobre
}

// Suma añade los que valgan y dice cuántos puestos distintos hay ya.
func (a *Acuses) Suma(ss []tipos.Sobre) int {
	if a.por == nil {
		a.por = map[int]tipos.Sobre{}
	}
	for i, s := range ss {
		if i >= 4*tipos.NumPuestos {
			break // nadie manda tantos si no es para hacer perder el tiempo
		}
		if n, ms, err := RevisarAcuse(s, a.Red, a.T, a.ID, a.Puestos); err == nil && ms >= a.Desde && (a.Hasta == 0 || ms <= a.Hasta) {
			if _, ya := a.por[n]; !ya {
				a.por[n] = s
			}
		}
	}
	return len(a.por)
}

func (a *Acuses) Numero() int { return len(a.por) }

// Final junta los acuses en orden de puesto.
func (a *Acuses) Final() tipos.Final {
	f := tipos.Final{ID: a.ID, T: a.T}
	for i := 0; i < tipos.NumPuestos; i++ {
		if s, ok := a.por[i]; ok {
			f.Acuses = append(f.Acuses, s)
		}
	}
	return f
}

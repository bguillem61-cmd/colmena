package asiento

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"colmena/interno/sobre"
	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/time/rate"
)

// Rechazo es un «no» razonado: código HTTP, código para programas y frase para personas.
type Rechazo struct {
	Estado  int
	Codigo  string
	Detalle string
	Espera  time.Duration
	IDs     []string // qué falta, si falta algo concreto
}

func (r *Rechazo) Error() string { return r.Detalle }

func no(estado int, codigo, formato string, a ...any) *Rechazo {
	return &Rechazo{Estado: estado, Codigo: codigo, Detalle: fmt.Sprintf(formato, a...)}
}

func (r *Rechazo) en(d time.Duration) *Rechazo { r.Espera = d; return r }

// --- Cuarentena: un mensaje que tira el programa dos veces se aparta para siempre. ---

const caidasMaximas = 2

type fichaCuarentena struct {
	Veces  int    `json:"veces"`
	Motivo string `json:"motivo"`
	Ms     int64  `json:"ms"`
}

// cuarentena apunta en el disco qué mensaje se está leyendo. Si el programa muere de golpe, al volver
// a arrancar se sabe cuál era.
type cuarentena struct {
	dir   string
	ahora func() time.Time
	alm   *almacen

	mu    sync.Mutex
	veces map[string]int

	trampa func(huella string) // solo en pruebas: provoca un fallo del programa
}

func abrirCuarentena(dir string, ahora func() time.Time) (*cuarentena, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("no puedo crear la carpeta del puesto: %w", err)
	}
	return &cuarentena{dir: dir, ahora: ahora, veces: map[string]int{}}, nil
}

// recuperar lee lo apuntado y suma una caída a lo que se quedó a medias.
func (c *cuarentena) recuperar() error {
	err := c.alm.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bCuarentena).ForEach(func(k, _ []byte) error {
			var f fichaCuarentena
			if _, err := leerJSON(tx, bCuarentena, k, &f); err != nil {
				return err
			}
			c.veces[hex.EncodeToString(k)] = f.Veces
			return nil
		})
	})
	if err != nil {
		return err
	}
	l, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	for _, x := range l {
		if len(x.Name()) == 64 {
			if err := c.sumar(x.Name(), "el programa se cerró de golpe mientras lo leía"); err != nil {
				return err
			}
		}
		os.Remove(filepath.Join(c.dir, x.Name()))
	}
	return nil
}

func (c *cuarentena) sumar(huella, motivo string) error {
	c.mu.Lock()
	c.veces[huella]++
	n := c.veces[huella]
	c.mu.Unlock()
	return c.alm.db.Update(func(tx *bolt.Tx) error {
		return ponerJSON(tx, bCuarentena, idBytes(huella), fichaCuarentena{Veces: n, Motivo: motivo, Ms: c.ahora().UnixMilli()})
	})
}

func (c *cuarentena) apartado(huella string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.veces[huella] >= caidasMaximas
}

func (c *cuarentena) cuantos() (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.veces {
		if v >= caidasMaximas {
			n++
		}
	}
	return n
}

// con ejecuta f sobre un mensaje. Un fallo del programa se queda en ese mensaje.
func (c *cuarentena) con(huella string, reg *slog.Logger, f func() error) (err error) {
	if c.apartado(huella) {
		return no(http.StatusUnprocessableEntity, "apartado", "Ese mensaje hizo fallar a este puesto y está apartado.")
	}
	marca := filepath.Join(c.dir, huella)
	if e := os.WriteFile(marca, nil, 0o600); e != nil {
		return no(http.StatusServiceUnavailable, "disco", "Este puesto no puede escribir en su disco.")
	}
	defer func() {
		if x := recover(); x != nil {
			reg.Error("un mensaje ha hecho fallar al puesto", "mensaje", huella, "fallo", fmt.Sprint(x), "donde", string(debug.Stack()))
			if e := c.sumar(huella, fmt.Sprint(x)); e != nil {
				reg.Error("no puedo apuntar el mensaje apartado", "error", e)
			}
			err = no(http.StatusInternalServerError, "fallo", "Ese mensaje ha hecho fallar a este puesto.")
		}
		os.Remove(marca)
	}()
	if c.trampa != nil {
		c.trampa(huella)
	}
	return f()
}

// huellaDe identifica un mensaje antes de entenderlo: el id de su cuerpo si se puede leer.
func huellaDe(s tipos.Sobre) string {
	if b, err := sobre.B64.DecodeString(s.C); err == nil {
		return sobre.ID(b)
	}
	h := sha256.Sum256([]byte(s.T + "|" + s.C))
	return hex.EncodeToString(h[:])
}

// --- Peticiones por dirección de origen ---

type cubo struct {
	l   *rate.Limiter
	ult time.Time
}

type porIP struct {
	r     rate.Limit
	n     int
	ahora func() time.Time
	mu    sync.Mutex
	m     map[string]*cubo
}

func nuevoPorIP(porSegundo float64, rafaga int, ahora func() time.Time) *porIP {
	return &porIP{r: rate.Limit(porSegundo), n: rafaga, ahora: ahora, m: map[string]*cubo{}}
}

func (p *porIP) deja(r *http.Request) bool {
	if p.r <= 0 {
		return true
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		if ip = ip.Unmap(); ip.IsLoopback() {
			return true // la puerta de este mismo servidor ya limita a los suyos
		}
		if ip.Is6() {
			f, _ := ip.Prefix(64)
			h = f.String()
		}
	}
	ahora := p.ahora()
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.m[h]
	if c == nil {
		if len(p.m) >= 20000 {
			for k, v := range p.m {
				if ahora.Sub(v.ult) > time.Minute {
					delete(p.m, k)
				}
			}
			if len(p.m) >= 20000 {
				return false
			}
		}
		c = &cubo{l: rate.NewLimiter(p.r, p.n)}
		p.m[h] = c
	}
	c.ult = ahora
	return c.l.AllowN(ahora, 1)
}

// --- Avisos: un mismo problema se escribe una vez, no en cada vuelta. ---

type aviso struct {
	Ms    int64  `json:"ms"`
	Texto string `json:"texto"`
	Veces int    `json:"veces"`
	ult   time.Time
}

type avisos struct {
	mu sync.Mutex
	m  map[string]*aviso
}

// problema apunta que algo va mal. clave distingue unos problemas de otros.
func (a *Asiento) problema(clave, texto string, err error) {
	if err != nil {
		texto = strings.TrimSuffix(texto, ".") + ": " + err.Error()
	}
	ahora := a.ahora()
	a.avisos.mu.Lock()
	if a.avisos.m == nil {
		a.avisos.m = map[string]*aviso{}
	}
	v := a.avisos.m[clave]
	nuevo := v == nil || v.Texto != texto && ahora.Sub(v.ult) > time.Minute || ahora.Sub(v.ult) > 10*time.Minute
	if v == nil {
		v = &aviso{Ms: ahora.UnixMilli()}
		a.avisos.m[clave] = v
	}
	v.Texto, v.Veces = texto, v.Veces+1
	if nuevo {
		v.ult = ahora
	}
	n := v.Veces
	a.avisos.mu.Unlock()
	if nuevo {
		a.reg.Warn(texto, "asunto", clave, "veces", n)
	}
}

// resuelto borra un problema cuando deja de pasar.
func (a *Asiento) resuelto(clave string) {
	a.avisos.mu.Lock()
	_, habia := a.avisos.m[clave]
	delete(a.avisos.m, clave)
	a.avisos.mu.Unlock()
	if habia {
		a.reg.Info("resuelto", "asunto", clave)
	}
}

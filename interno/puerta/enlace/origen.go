package enlace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"sync"
	"time"
)

// direccion de quien hace una petición. No sale nunca de la memoria.
func direccion(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().WithZone("").Unmap()
}

// Origen reduce la dirección de quien pide a su red. Nunca se usa ni se escribe entera.
func Origen(r *http.Request) netip.Prefix { return RedDe(direccion(r)) }

// RedDe es la red de una dirección: /24 en IPv4 y /48 en IPv6. Con menos, una sola persona tendría muchas.
func RedDe(a netip.Addr) netip.Prefix {
	a = a.WithZone("").Unmap()
	n := 24
	if a.Is6() {
		n = 48
	}
	p, _ := a.Prefix(n)
	return p
}

// Marca es lo que le dice una puerta a un puesto de la red de quien entrega algo: siempre lo mismo para la misma red mientras no cambie la sal, y nada más. Vacía si es esta misma máquina.
func Marca(sal []byte, red netip.Prefix) string {
	if !red.IsValid() || red.Addr().IsLoopback() {
		return ""
	}
	h := sha256.Sum256(append(slices.Clone(sal), red.String()...))
	return hex.EncodeToString(h[:8])
}

var reMarca = regexp.MustCompile(`^[0-9a-f]{16}$`)

// EsMarca dice si un texto puede ser una.
func EsMarca(s string) bool { return reMarca.MatchString(s) }

// EsDeCasa dice si la petición viene de esta misma máquina.
func EsDeCasa(r *http.Request) bool { return direccion(r).IsLoopback() }

// Equipo es una dirección de IPv4 o, en IPv6, las de una misma casa o servidor.
func Equipo(a netip.Addr) netip.Prefix {
	a = a.WithZone("").Unmap()
	n := 32
	if a.Is6() {
		n = 64
	}
	p, _ := a.Prefix(n)
	return p
}

const (
	cadaServidores = 5 * time.Minute
	maxPorNombre   = 4 // direcciones que cuentan de un mismo nombre
)

// Servidores sabe en qué direcciones están los servidores que nombra la red, para no hacerles esperar detrás
// de desconocidos. No demuestra nada: lo que envían se comprueba igual.
type Servidores struct {
	urls func() []string

	mu      sync.Mutex
	son     map[string][]netip.Prefix // por nombre
	mirados time.Time
	mirando bool
}

// NuevosServidores busca las direcciones por detrás, ahora y cada pocos minutos. urls da las que hay en cada
// momento: los puestos cambian de manos.
func NuevosServidores(urls func() []string) *Servidores {
	s := &Servidores{urls: urls, son: map[string][]netip.Prefix{}}
	for _, n := range s.nombres() {
		if a, err := netip.ParseAddr(n); err == nil {
			s.son[n] = []netip.Prefix{Equipo(a)}
		}
	}
	s.mirar()
	return s
}

func (s *Servidores) nombres() []string {
	var l []string
	for _, u := range s.urls() {
		if x, err := url.Parse(u); err == nil && x.Hostname() != "" {
			l = append(l, x.Hostname())
		}
	}
	return l
}

// Es dice si una petición viene de uno de ellos.
func (s *Servidores) Es(r *http.Request) bool {
	s.mirar()
	d := Equipo(direccion(r))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.son {
		for _, p := range l {
			if p == d {
				return true
			}
		}
	}
	return false
}

func (s *Servidores) mirar() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mirando || time.Since(s.mirados) < cadaServidores {
		return
	}
	s.mirando = true
	go func() {
		son := map[string][]netip.Prefix{}
		for _, n := range s.nombres() {
			if _, ya := son[n]; !ya {
				son[n] = resolverEquipos(n)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for n, l := range son {
			if len(l) == 0 { // no contesta nadie: vale lo último que se supo
				son[n] = s.son[n]
			}
		}
		s.son, s.mirados, s.mirando = son, time.Now(), false
	}()
}

func resolverEquipos(nombre string) (l []netip.Prefix) {
	ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", nombre) // una dirección numérica se contesta sola
	for _, a := range ips[:min(len(ips), maxPorNombre)] {
		l = append(l, Equipo(a))
	}
	return l
}

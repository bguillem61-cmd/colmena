package puerta

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
)

// Conexiones abiertas que admite un servidor. En los móviles miles de personas comparten una dirección, así que
// en el tope solo pesan las que están haciendo algo: las paradas se cierran para dejar sitio.
const (
	conexionesPorDireccion = 256
	conexionesTotal        = 8000
)

// conexiones lleva la cuenta de las abiertas por dirección, solo en memoria.
type conexiones struct {
	porDireccion, total int
	mu                  sync.Mutex
	de                  map[netip.Prefix]*suyas
	n                   int
}

type suyas struct {
	desde   map[net.Conn]time.Time // cuándo dejó de hacer algo cada una; cero = trabaja
	paradas int
}

func nuevasConexiones(porDireccion, total int) *conexiones {
	return &conexiones{porDireccion: porDireccion, total: total, de: map[netip.Prefix]*suyas{}}
}

// cambia es el aviso de http.Server de que una conexión empieza, trabaja, descansa o termina.
func (x *conexiones) cambia(c net.Conn, s http.ConnState) {
	ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil || ap.Addr().Unmap().IsLoopback() { // la propia máquina, o un intermediario en ella
		return
	}
	x.apunta(enlace.Equipo(ap.Addr()), c, s)
}

func (x *conexiones) apunta(d netip.Prefix, c net.Conn, s http.ConnState) {
	x.mu.Lock()
	defer x.mu.Unlock()
	l := x.de[d]
	if s == http.StateNew {
		if !x.haceSitio(d) {
			go c.Close() // cerrar puede tardar, y aquí espera quien acepta las demás
			return
		}
		if l = x.de[d]; l == nil {
			l = &suyas{desde: map[net.Conn]time.Time{}}
			x.de[d] = l
		}
		l.desde[c] = time.Time{}
		x.n++
		return
	}
	if l == nil {
		return
	}
	antes, esta := l.desde[c]
	if !esta {
		return // ya se había cerrado
	}
	if !antes.IsZero() {
		l.paradas--
	}
	switch s {
	case http.StateActive:
		l.desde[c] = time.Time{}
	case http.StateIdle:
		l.desde[c] = time.Now()
		l.paradas++
	default:
		x.quita(d, c)
	}
}

func (x *conexiones) quita(d netip.Prefix, c net.Conn) {
	delete(x.de[d].desde, c)
	if len(x.de[d].desde) == 0 {
		delete(x.de, d)
	}
	x.n--
}

// haceSitio cierra, si hace falta, la conexión parada más antigua: de la misma dirección si ya tiene todas las
// suyas o, con el servidor lleno, de la que más tenga. false = no hay ninguna parada y no cabe otra.
func (x *conexiones) haceSitio(d netip.Prefix) bool {
	l := x.de[d]
	if l == nil || len(l.desde) < x.porDireccion {
		if x.n < x.total {
			return true
		}
		l = nil
		for k, y := range x.de {
			if y.paradas > 0 && (l == nil || len(y.desde) > len(l.desde)) {
				d, l = k, y
			}
		}
	}
	if l == nil || l.paradas == 0 {
		return false
	}
	var vieja net.Conn
	for c, t := range l.desde {
		if !t.IsZero() && (vieja == nil || t.Before(l.desde[vieja])) {
			vieja = c
		}
	}
	l.paradas--
	x.quita(d, vieja)
	go vieja.Close()
	return true
}

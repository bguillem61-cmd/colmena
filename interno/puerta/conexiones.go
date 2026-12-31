package puerta

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"

	"golang.org/x/time/rate"
)

// Conexiones abiertas que admite un servidor. En los móviles miles de personas comparten una dirección, así que
// en el tope solo pesan las que están haciendo algo: las paradas se cierran para dejar sitio.
const (
	conexionesPorDireccion = 256
	conexionesTotal        = 8000

	// Cada conexión nueva cuesta un saludo cifrado. Abrir y colgar 2.400 por segundo desde una sola dirección gastaba tres cuartas partes de un procesador. A la que pasa de aquí se le cuelga antes de saludar.
	llamadasSeguidas = 600
	llamadasPorSeg   = 30
)

// conexiones lleva la cuenta de las abiertas por dirección, solo en memoria.
type conexiones struct {
	porDireccion, total int
	mu                  sync.Mutex
	de                  map[netip.Prefix]*suyas
	n                   int
	ritmos              map[netip.Prefix]*rate.Limiter // de cuántas nuevas abre cada una
	ahora               func() time.Time
}

type suyas struct {
	desde   map[net.Conn]time.Time // cuándo dejó de hacer algo cada una; cero = trabaja
	paradas int
}

func nuevasConexiones(porDireccion, total int) *conexiones {
	return &conexiones{porDireccion: porDireccion, total: total, de: map[netip.Prefix]*suyas{}, ritmos: map[netip.Prefix]*rate.Limiter{}, ahora: time.Now}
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
		if !x.llama(d) || !x.haceSitio(d) {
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

// llama dice si esa dirección puede abrir otra ahora. Con x.mu cogido.
func (x *conexiones) llama(d netip.Prefix) bool {
	ahora := x.ahora()
	l := x.ritmos[d]
	if l == nil {
		if len(x.ritmos) >= 20_000 {
			for k, y := range x.ritmos {
				if y.TokensAt(ahora) >= llamadasSeguidas {
					delete(x.ritmos, k)
				}
			}
			if len(x.ritmos) >= 20_000 { // desde muchas a la vez: comparten una sola cuenta
				d = netip.Prefix{}
			}
		}
		if l = x.ritmos[d]; l == nil {
			l = rate.NewLimiter(llamadasPorSeg, llamadasSeguidas)
			x.ritmos[d] = l
		}
	}
	return l.AllowN(ahora, 1)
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

// Por una sola conexión de HTTP/2 caben muchas peticiones a la vez, y quien no deja sitio para la respuesta (ventana de cero bytes) tiene a cada una esperando, con sus 12 KB: 32.000 desde una sola dirección eran 400 MB,
// y mandarlas no cuesta nada. A la que pasa del tope no se le contesta, que también habría que esperar a que lo lea: se corta.
const (
	enVueloPorRed = 2048
	enVueloTotal  = 16000 // más que las esperas largas de una puerta (MaxSondeos) y las respuestas en directo juntas
)

type enVuelo struct {
	porRed, total int
	origen        func(*http.Request) netip.Prefix // solo lo cambian las pruebas

	mu sync.Mutex
	de map[netip.Prefix]int
	n  int
}

func nuevasEnVuelo(porRed, total int) *enVuelo {
	return &enVuelo{porRed: porRed, total: total, origen: enlace.Origen, de: map[netip.Prefix]int{}}
}

func (x *enVuelo) entra(o netip.Prefix) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.n >= x.total || x.de[o] >= x.porRed {
		return false
	}
	x.n++
	x.de[o]++
	return true
}

func (x *enVuelo) sale(o netip.Prefix) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.n--
	if x.de[o]--; x.de[o] == 0 {
		delete(x.de, o)
	}
}

func (x *enVuelo) poner(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := x.origen(r)
		if o.Addr().IsLoopback() { // la propia máquina, o un intermediario en ella
			h.ServeHTTP(w, r)
			return
		}
		if !x.entra(o) {
			panic(http.ErrAbortHandler)
		}
		defer x.sale(o)
		h.ServeHTTP(w, r)
		if r.ProtoMajor == 2 { // lo poco que quede por mandar se espera aquí, y no cuando ya no cuenta
			http.NewResponseController(w).Flush()
		}
	})
}

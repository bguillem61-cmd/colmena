package enlace

import (
	"context"
	"net/http"
	"net/netip"
	"sync"
)

// Las respuestas que esperan a que las lea quien las pidió. Cada una se tiene entera en la memoria hasta el final: sin tope, con unos cientos de peticiones de una sola persona, que no lee ninguna, un servidor de 1 GB se
// quedaba sin sitio.
const (
	respuestaChica = 64 << 10 // hasta aquí no cuentan
	sinLeerTotal   = 96 << 20
	sinLeerPorRed  = 32 << 20 // de una misma red de origen
	// De ese total, lo que solo coge quien no tiene ninguna esperando, y para una corriente. Sin esto bastaban tres redes, que son las de una casa y un teléfono: con cincuenta conexiones por minuto que no leyeran lo que piden,
	// nadie más recibía nada de más de 64 KB, y los trabajos que tiene que repasar un ordenador con una buena tarjeta ocupan más.
	sinLeerPrimera = 32 << 20
	primeraMax     = 2 << 20
)

// Salida lleva la cuenta de lo que ocupan.
type Salida struct {
	mu    sync.Mutex
	total int64
	de    map[netip.Prefix]int64
}

// SinLeer es la de todo este programa: los puestos de un mismo servidor comparten la memoria.
var SinLeer Salida

// Coger guarda sitio para una respuesta de n bytes. false = no cabe ahora. Una sola cabe siempre, por grande que sea.
func (s *Salida) Coger(o netip.Prefix, n int64) (soltar func(), cabe bool) {
	if n <= respuestaChica {
		return func() {}, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tope := int64(sinLeerTotal)
	if s.de[o] > 0 || n > primeraMax {
		tope -= sinLeerPrimera
	}
	if s.total > 0 && s.total+n > tope || s.de[o] > 0 && s.de[o]+n > sinLeerPorRed {
		return nil, false
	}
	if s.de == nil {
		s.de = map[netip.Prefix]int64{}
	}
	s.total += n
	s.de[o] += n
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.total -= n
		if s.de[o] -= n; s.de[o] == 0 {
			delete(s.de, o)
		}
	}, true
}

type deLaRed struct{}

// ComoDeLaRed marca lo que pide otro servidor de la red. Los puestos se copian unos a otros los registros de las carreras y las cuentas, que son megas: no esperan sitio detrás de desconocidos que no leen lo suyo.
func ComoDeLaRed(ctx context.Context) context.Context { return context.WithValue(ctx, deLaRed{}, true) }

// EsDeLaRed dice si una petición lleva esa marca, o si viene de esta misma máquina.
func EsDeLaRed(r *http.Request) bool { return r.Context().Value(deLaRed{}) != nil || EsDeCasa(r) }

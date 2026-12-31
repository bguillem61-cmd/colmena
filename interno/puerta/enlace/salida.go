package enlace

import (
	"net/netip"
	"sync"
)

// Las respuestas que esperan a que las lea quien las pidió. Cada una se tiene entera en la memoria hasta el final: sin tope, con unos cientos de peticiones de una sola persona, que no lee ninguna, un servidor de 1 GB se
// quedaba sin sitio.
const (
	respuestaChica = 64 << 10 // hasta aquí no cuentan
	sinLeerTotal   = 96 << 20
	sinLeerPorRed  = 32 << 20 // de una misma red de origen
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
	if s.total > 0 && s.total+n > sinLeerTotal || s.de[o] > 0 && s.de[o]+n > sinLeerPorRed {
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

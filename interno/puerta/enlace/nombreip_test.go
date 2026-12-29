package enlace

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Si el servicio de nombres falla, a los servidores del proyecto se llega con la dirección que lleva su nombre dentro.
func TestLosNombresConDireccionNoSePreguntan(t *testing.T) {
	for dir, espera := range map[string]string{
		"1-2-3-4.sslip.io:443":     "1.2.3.4:443",
		"1-2-3-4.NIP.io:443":       "1.2.3.4:443",
		"red.ejemplo.org:443":      "red.ejemplo.org:443",
		"a.1-2-3-4.sslip.io:443":   "a.1-2-3-4.sslip.io:443",
		"1-2-3.sslip.io:443":       "1-2-3.sslip.io:443",
		"1-2-3-400.sslip.io:443":   "1-2-3-400.sslip.io:443",
		"1-2-3-4.sslip.io.mal:443": "1-2-3-4.sslip.io.mal:443",
		"sin puerto":               "sin puerto",
	} {
		if x := sinPreguntar(dir); x != espera {
			t.Errorf("%s → %s, y debía ser %s", dir, x, espera)
		}
	}
	// Al conectar se usa de verdad, y sigue prohibido llegar así a una red interna.
	ctx, fin := context.WithTimeout(t.Context(), 5*time.Second)
	defer fin()
	_, err := NuevoHTTP(false).Transport.(*vigilado).base.DialContext(ctx, "tcp", "127-0-0-1.sslip.io:443")
	if !errors.Is(err, ErrInterna) {
		t.Fatalf("debía mirar la dirección del nombre y negarse por ser interna: %v", err)
	}
}

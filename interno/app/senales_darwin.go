//go:build darwin

package app

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

func salida(ctx context.Context, orden string, args ...string) string {
	b, err := exec.CommandContext(ctx, orden, args...).Output()
	if err != nil {
		return ""
	}
	return string(b)
}

// La corriente y el calor cambian despacio: no hace falta abrir dos programas cada dos segundos.
const cadaCorriente = 15 * time.Second

var lenta struct {
	mu      sync.Mutex
	cuando  time.Time
	energia Energia
	calor   bool
}

func leerSenales(ctx context.Context) Senales {
	var s Senales
	if d, ok := interpretarIoreg(salida(ctx, "/usr/sbin/ioreg", "-r", "-d", "1", "-c", "IOHIDSystem")); ok {
		s.Uso, s.Inactivo = UsoConocido, d
	}
	lenta.mu.Lock()
	defer lenta.mu.Unlock()
	if time.Since(lenta.cuando) > cadaCorriente {
		lenta.energia = interpretarPmset(salida(ctx, "/usr/bin/pmset", "-g", "batt"))
		lenta.calor = interpretarTermico(salida(ctx, "/usr/bin/pmset", "-g", "therm"))
		lenta.cuando = time.Now()
	}
	s.Energia, s.MuyCalor = lenta.energia, lenta.calor
	return s
}

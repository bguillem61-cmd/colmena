package sillas

import (
	"context"
	"fmt"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
)

// Perezosa lee la cadena con los puntos de acceso de red.json. Abre la conexión la primera vez que hace
// falta y, si falla, lo vuelve a intentar más tarde: un programa arranca y trabaja aunque la cadena no conteste.
type Perezosa struct {
	red   perfil.Red
	mu    sync.Mutex
	c     cadena.Cadena
	otra  time.Time
	fallo error
}

// AbrirPerezosa devuelve nil (sin cadena) si red.json no trae ningún punto de acceso.
func AbrirPerezosa(red perfil.Red) Lector {
	if len(red.RPC) == 0 {
		return nil
	}
	return &Perezosa{red: red}
}

func (p *Perezosa) abrir(ctx context.Context) (cadena.Cadena, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.c != nil {
		return p.c, nil
	}
	if time.Now().Before(p.otra) {
		return nil, p.fallo
	}
	c, err := cadena.Abrir(ctx, p.red, nil)
	if err != nil {
		p.fallo, p.otra = fmt.Errorf("no hay conexión con los contratos: %w", err), time.Now().Add(2*time.Second)
		return nil, p.fallo
	}
	p.c = c
	return c, nil
}

func (p *Perezosa) Ahora(ctx context.Context) (int64, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return 0, err
	}
	return c.Ahora(ctx)
}

func (p *Perezosa) Cambios(ctx context.Context) ([]cadena.CambioSilla, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return nil, err
	}
	return c.Cambios(ctx)
}

// Puertas anunciadas en el contrato Registro. Que una esté ahí no la hace de fiar.
func (p *Perezosa) Puertas(ctx context.Context, max int) ([]cadena.AnuncioPuerta, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return nil, err
	}
	return puertasDe(ctx, c, max)
}

// Aprobado en el contrato Registro: de ahí salen el modelo y los ejercicios de cada turno.
func (p *Perezosa) Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return cadena.Aprobacion{}, err
	}
	return c.Aprobado(ctx, que)
}

// ProximaEpoca y Raiz: con ellas cualquiera comprueba las cuentas de una época pagada.
func (p *Perezosa) ProximaEpoca(ctx context.Context) (uint32, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return 0, err
	}
	return c.ProximaEpoca(ctx)
}

func (p *Perezosa) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	return c.Raiz(ctx, e)
}

// Cadena de la que se lee; nil si red.json no trae ningún punto de acceso.
func (s *Seguidor) Cadena() Lector { return s.c.Cadena }

// conPuertas lo cumple la cadena de verdad; la de memoria no tiene Registro.
type conPuertas interface {
	Puertas(ctx context.Context, max int) ([]cadena.AnuncioPuerta, error)
}

func puertasDe(ctx context.Context, c any, max int) ([]cadena.AnuncioPuerta, error) {
	if x, ok := c.(conPuertas); ok {
		return x.Puertas(ctx, max)
	}
	return nil, nil
}

// PuertasAnunciadas da las direcciones https de las puertas del Registro, si hay cadena.
func (s *Seguidor) PuertasAnunciadas(ctx context.Context) ([]string, error) {
	if s.c.Cadena == nil {
		return nil, nil
	}
	l, err := puertasDe(ctx, s.c.Cadena, maxPuertas)
	if err != nil {
		return nil, err
	}
	var r []string
	for _, x := range l {
		if x.Dominio != "" {
			r = append(r, "https://"+x.Dominio)
		}
	}
	return r, nil
}

const maxPuertas = 500

// Reciente lee la cadena si lo que se sabe tiene más de esa edad. Si no se puede, se sigue con lo que hay:
// Aviso lo explica. Es para programas que no llaman a Correr.
func (s *Seguidor) Reciente(ctx context.Context, edad time.Duration) {
	s.mu.RLock()
	vieja := s.ahora().Sub(s.leida) > edad
	s.mu.RUnlock()
	if s.c.Cadena == nil || !vieja {
		return
	}
	c, fin := context.WithTimeout(ctx, 10*time.Second)
	defer fin()
	if err := s.Refrescar(c); err != nil {
		s.reg.Warn(s.Aviso(), "error", err)
	}
}

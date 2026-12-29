package asiento

import (
	"context"
	"errors"
	"fmt"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
)

// pedido es una ronda que ya se está pidiendo: los demás esperan al mismo resultado.
type pedido struct {
	hecho chan struct{}
	v     [32]byte
	err   error
}

// azarSabido devuelve una ronda solo si ya está en este ordenador.
func (a *Asiento) azarSabido(ronda uint64) ([32]byte, bool) {
	a.azarMu.Lock()
	v, hay := a.azares[ronda]
	a.azarMu.Unlock()
	if hay {
		return v, true
	}
	if v, hay = a.alm.azar(ronda); hay {
		a.recordar(ronda, v)
	}
	return v, hay
}

func (a *Asiento) recordar(ronda uint64, v [32]byte) {
	a.azarMu.Lock()
	defer a.azarMu.Unlock()
	if len(a.azares) > 5000 {
		clear(a.azares)
	}
	a.azares[ronda] = v
}

// azarDe devuelve el azar de una ronda ya publicada: de la memoria, del disco o de la fuente. Si no se
// puede saber, da un error: nunca se sustituye por otro.
func (a *Asiento) azarDe(ctx context.Context, ronda uint64) ([32]byte, error) {
	if v, hay := a.azarSabido(ronda); hay {
		return v, nil
	}
	if falta := time.Unix(azar.Instante(ronda), 0).Sub(a.ahora()); falta > 0 {
		return [32]byte{}, fmt.Errorf("la ronda %d de azar todavía no ha salido", ronda)
	}
	a.azarMu.Lock()
	p := a.azarEn[ronda]
	if p == nil {
		p = &pedido{hecho: make(chan struct{})}
		a.azarEn[ronda] = p
		go func() { // sigue aunque se vaya quien preguntó: otros esperan lo mismo
			c, fin := context.WithTimeout(context.Background(), 40*time.Second)
			defer fin()
			defer func() {
				if x := recover(); x != nil {
					p.err = fmt.Errorf("fallo al pedir azar: %v", x)
				}
				a.azarMu.Lock()
				delete(a.azarEn, ronda)
				a.azarMu.Unlock()
				close(p.hecho)
			}()
			v, err := a.c.Azar.Pedir(c, ronda)
			if err == nil && v.Ronda != ronda {
				err = errors.New("la fuente de azar contestó con otra ronda")
			}
			if err != nil {
				p.err = err
				return
			}
			p.v = v.Azar
			a.recordar(ronda, v.Azar)
			if e := a.alm.ponerAzar(ronda, v.Azar, v.Firma); e != nil {
				a.problema("disco", "no puedo guardar el azar público", e)
			}
		}()
	}
	a.azarMu.Unlock()
	select {
	case <-p.hecho:
		return p.v, p.err
	case <-ctx.Done():
		return [32]byte{}, ctx.Err()
	}
}

// adelantarAzar pide en cuanto salen las rondas que harán falta: así nadie espera por ellas.
func (a *Asiento) adelantarAzar(ctx context.Context) error {
	t := a.r.TurnoEn(a.ahora().Unix())
	var l []uint64
	for _, x := range []uint64{t - 2, t - 1, t} {
		for _, ronda := range []uint64{a.r.RondaTareas(x), a.r.RondaRepaso(x)} {
			if _, hay := a.azarSabido(ronda); !hay && azar.Instante(ronda) <= a.ahora().Unix() {
				l = append(l, ronda)
			}
		}
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	if err := enParalelo(c, 6, len(l), func(i int) error { _, err := a.azarDe(c, l[i]); return err }); err != nil {
		return fmt.Errorf("no consigo el azar público: %w", err)
	}
	return nil
}

// reunirAzar da a las cuentas todas las rondas que pidan. Repite hasta que no falte ninguna.
func (a *Asiento) reunirAzar(ctx context.Context, f func(azar func(uint64) ([32]byte, bool)) error) error {
	for {
		err := f(a.azarSabido)
		var falta libro.ErrSinAzar
		if !errors.As(err, &falta) {
			return err
		}
		if _, err := a.azarDe(ctx, falta.Ronda); err != nil {
			return fmt.Errorf("sin azar público no se pueden hacer las cuentas: %w", err)
		}
	}
}

// azarDeEpoca trae de una vez las rondas de todos los turnos de una época.
func (a *Asiento) azarDeEpoca(ctx context.Context, e uint32) error {
	desde, hasta := a.r.Turnos(e)
	var rondas []uint64
	for t := desde; t < hasta; t++ {
		for _, r := range []uint64{a.r.RondaTareas(t), a.r.RondaRepaso(t)} {
			if _, hay := a.azarSabido(r); !hay && azar.Instante(r) <= a.ahora().Unix() {
				rondas = append(rondas, r)
			}
		}
	}
	return enParalelo(ctx, 6, len(rondas), func(i int) error {
		_, err := a.azarDe(ctx, rondas[i])
		return err
	})
}

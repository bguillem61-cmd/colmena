package puente

import (
	"context"
	"crypto/rand"
	"encoding/binary"

	"colmena/interno/motor"
	"colmena/interno/tipos"
)

// Local contesta con la IA de este ordenador: nada sale de él.
type Local struct {
	M          motor.Motor
	Man        tipos.Manifiesto
	ID         string // nombre corto
	Manifiesto string // sha256
}

func (l *Local) Ruta() string { return "local" }

func (l *Local) Modelo(context.Context) (Modelo, error) {
	return Modelo{ID: l.ID, Nombre: l.Man.Modelo.Nombre, Origen: l.Man.Modelo.Origen, Manifiesto: l.Manifiesto, Motor: l.M.Info().Motor}, nil
}

func (l *Local) Responder(ctx context.Context, p Peticion, cada func(string)) (Resultado, error) {
	e, err := motor.Entrada(ctx, l.M, l.Man, p.Mensajes)
	if err != nil {
		return Resultado{}, err
	}
	libre := l.M.Info().MaxCtx - len(e)
	if libre < 16 {
		return Resultado{}, motor.ErrLarga
	}
	t := p.TMil
	if t == 0 {
		t = min(max(l.Man.Muestreo.TMil, TMinima), TMaxima)
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Resultado{}, err
	}
	n := 0
	r, err := l.M.Generar(ctx, motor.Peticion{Entrada: e, MaxFichas: min(p.MaxFichas, libre), Muestreo: motor.Muestreo{
		TMil: t, MinPMil: l.Man.Muestreo.MinPMil, K: l.Man.Muestreo.K, Semilla: int64(binary.LittleEndian.Uint64(b[:])), Marca: true,
	}}, func(_ int32, s string) {
		n++
		cada(s)
	})
	return Resultado{Fin: r.Fin, FichasEntrada: len(e), Fichas: n}, err
}

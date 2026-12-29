//go:build pruebas

package nodo

import (
	"context"

	"colmena/interno/motor"
)

// MuestreoDeChat da el muestreo con el que este equipo contestaría una pregunta en el turno actual.
func (n *Nodo) MuestreoDeChat(pregunta string) motor.Muestreo {
	return n.muestreoDeChat(context.Background(), pregunta, 0)
}

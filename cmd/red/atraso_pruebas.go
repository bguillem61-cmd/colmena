//go:build pruebas

package main

import (
	"os"
	"time"
)

// Entre el cierre de las candidaturas y el azar tiene que pasar un día de verdad, y una prueba no lo puede esperar: quien se presenta en ella lleva el reloj atrasado. El programa que instala la gente no lleva esto.
func init() {
	if d, err := time.ParseDuration(os.Getenv("RED_ATRASO")); err == nil {
		horaDeQuienSePresenta = func() time.Time { return time.Now().Add(-d) }
	}
}

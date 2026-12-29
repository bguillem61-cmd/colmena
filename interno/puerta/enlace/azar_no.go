//go:build !pruebas

package enlace

import (
	"errors"

	"colmena/interno/azar"
)

// azarFalso no existe en los programas publicados.
func azarFalso(string) (azar.Fuente, error) {
	return nil, errors.New("el azar falso solo existe en los programas de prueba")
}

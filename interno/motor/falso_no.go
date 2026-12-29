//go:build !pruebas

package motor

import "errors"

// NuevoFalso no existe en los programas publicados.
func NuevoFalso(int) (Motor, error) {
	return nil, errors.New("el modelo de mentira solo existe en las pruebas")
}

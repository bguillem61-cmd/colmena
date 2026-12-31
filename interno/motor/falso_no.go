//go:build !pruebas

package motor

import "errors"

// FalsoDe no existe en los programas publicados.
func FalsoDe(sha, parche string) (Motor, error) {
	return nil, errors.New("el modelo de mentira solo existe en las pruebas")
}

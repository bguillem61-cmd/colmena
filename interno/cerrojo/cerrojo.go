// Paquete cerrojo: que dos programas abiertos con la misma carpeta de datos no se pisen.
package cerrojo

import (
	"errors"
	"time"
)

// ErrOcupado: otro programa no lo ha soltado a tiempo.
var ErrOcupado = errors.New("otro programa está usando ese fichero")

// Esperar es como Tomar, pero si lo tiene otro espera a que lo suelte.
func Esperar(ruta string, max time.Duration) (soltar func(), err error) {
	for ini := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		soltar, ocupado, err := Tomar(ruta)
		if err == nil || !ocupado {
			return soltar, err
		}
		if time.Since(ini) > max {
			return nil, ErrOcupado
		}
	}
}

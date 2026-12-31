//go:build darwin

package app

import (
	"context"
	"errors"
)

func puedeInstalar(clase string) bool { return clase == "app" }

// instalar cambia la .app entera y abre la nueva, que espera a que esta se cierre.
func instalar(ctx context.Context, ruta, clase string, reabrir []string) error {
	if clase != "app" {
		return errors.New("esta copia del programa no se puede actualizar sola: baja la versión nueva en la página de cualquier entrada a la red")
	}
	c, err := cambiarPrograma(ctx, ruta)
	if err != nil {
		return err
	}
	return lanzar("/usr/bin/open", append([]string{"-n", c, "--args"}, reabrir...)...)
}

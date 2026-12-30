//go:build windows

package app

import (
	"context"
	"errors"
)

func puedeInstalar(clase string) bool { return clase == "instalador" }

// instalar abre el instalador nuevo, que cierra este programa, cambia los ficheros y lo vuelve a abrir
// con las opciones normales (las de una instalación hecha con el instalador).
func instalar(_ context.Context, ruta, clase string, _ []string) error {
	if clase != "instalador" {
		return errors.New("esta copia del programa no se puede actualizar sola: baja la versión nueva en la página de cualquier entrada a la red")
	}
	return lanzar(ruta, "/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/ACTUALIZAR=1")
}

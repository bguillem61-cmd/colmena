//go:build linux

package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
)

func puedeInstalar(clase string) bool {
	switch clase {
	case "tgz":
		return true
	case "deb":
		_, err := exec.LookPath("pkexec")
		return err == nil
	}
	return false
}

// instalar pone la versión nueva y la abre. La copia nueva espera a que esta se cierre.
func instalar(ctx context.Context, ruta, clase string, reabrir []string) error {
	switch clase {
	case "tgz":
		c, err := cambiarPrograma(ctx, ruta)
		if err != nil {
			return err
		}
		exe, err := miPrograma()
		if err != nil {
			// El programa en marcha ya está en la carpeta apartada: se usa el nombre normal.
			exe = filepath.Join(c, "red")
		}
		return lanzar(filepath.Join(c, filepath.Base(exe)), reabrir...)
	case "deb":
		// pkexec enseña la ventana de contraseña del sistema: la persona decide.
		b, err := exec.CommandContext(ctx, "pkexec", "/usr/bin/dpkg", "-i", ruta).CombinedOutput()
		if err != nil {
			return fmt.Errorf("el sistema no ha instalado el paquete %s: %w (%s)", ruta, err, recortarLetras(string(b), 300))
		}
		return lanzar("/usr/bin/"+OrdenLinux, reabrir...)
	}
	return errors.New("esta copia del programa no se puede actualizar sola: baja la versión nueva en la página de cualquier entrada a la red")
}

// OrdenLinux es el nombre de la orden que instala el .deb. No puede ser «red»: en Debian y Ubuntu
// /usr/bin/red ya es otra cosa (el editor ed en modo restringido).
const OrdenLinux = "colmena"

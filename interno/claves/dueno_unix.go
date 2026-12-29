//go:build unix

package claves

import (
	"os"
	"syscall"
)

// mismoDueno deja el fichero a nombre del dueño de la carpeta: el administrador puede recuperar las llaves de un servicio que
// corre con otro usuario, y ese servicio tiene que poder leerlas.
func mismoDueno(f *os.File, dir string) error {
	i, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if s, es := i.Sys().(*syscall.Stat_t); es && os.Geteuid() == 0 {
		return f.Chown(int(s.Uid), int(s.Gid))
	}
	return nil
}

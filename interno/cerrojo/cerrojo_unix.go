//go:build !windows

package cerrojo

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Tomar pone un cerrojo sobre un fichero. ocupado = ya lo tiene otro programa. Si el programa se cierra de golpe, se suelta solo.
func Tomar(ruta string) (soltar func(), ocupado bool, err error) {
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.Is(err, unix.EWOULDBLOCK), err
	}
	return func() { f.Close() }, false, nil
}

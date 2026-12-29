//go:build !windows

package app

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// cerrar pone un cerrojo sobre un fichero. ocupado = ya lo tiene otro programa.
func cerrojo(ruta string) (soltar func(), ocupado bool, err error) {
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

// SitioLibre en el disco donde está la carpeta, en bytes.
func SitioLibre(dir string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

func ahoraMenos(t time.Time) time.Duration { return max(0, time.Since(t)) }

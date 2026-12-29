//go:build linux || darwin

package cartera

import "golang.org/x/sys/unix"

func esPantalla(fd uintptr) bool {
	_, err := unix.IoctlGetTermios(int(fd), leerTermios)
	return err == nil
}

func ocultar(fd uintptr) (func() error, error) {
	antes, err := unix.IoctlGetTermios(int(fd), leerTermios)
	if err != nil {
		return nil, err
	}
	t := *antes
	t.Lflag &^= unix.ECHO
	t.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(int(fd), ponerTermios, &t); err != nil {
		return nil, err
	}
	return func() error { return unix.IoctlSetTermios(int(fd), ponerTermios, antes) }, nil
}

package cartera

import "golang.org/x/sys/unix"

const leerTermios, ponerTermios = unix.TIOCGETA, unix.TIOCSETA

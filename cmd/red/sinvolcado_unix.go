//go:build linux || darwin

package main

import (
	"os"
	"syscall"
)

// Si un programa falla, el sistema puede guardar en el disco una copia de su memoria, con la conversación dentro.
// Aquí se pide que no lo haga. El motor de la IA lo hereda, porque lo arranca este programa.
func init() {
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	// Algunos Linux guardan la copia por medio de otro programa y no miran ese límite. Con el filtro a cero la copia
	// sale sin la memoria: solo quedan los registros del procesador. En macOS este fichero no existe.
	_ = os.WriteFile("/proc/self/coredump_filter", []byte("0"), 0)
}

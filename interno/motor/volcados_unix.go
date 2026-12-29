//go:build unix

package motor

import "syscall"

// SinVolcados evita que un fallo deje en el disco una copia de la memoria, que podría llevar dentro lo que ha
// escrito una persona. Se llama al empezar el programa y lo hereda el motor.
func SinVolcados() { _ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{}) }

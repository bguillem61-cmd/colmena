//go:build !linux

package main

import (
	"os"
	"time"
)

// Los servicios son solo de Linux, y en los demás sistemas no hace falta sudo para nada.
func estrenar(string)                            {}
func devolverAlDueno(string, time.Time)          {}
func libre(string, int, time.Time) error         { return nil }
func quedarse(string, int, int, time.Time) error { return nil }

func abrirAjeno(ruta string) (*os.File, string, error) {
	f, err := os.Open(ruta)
	return f, ruta, err
}

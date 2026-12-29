//go:build !windows && !darwin

package main

import "colmena/interno/app"

// abiertoConDobleClic: en Linux el icono ya llama a «red app».
func abiertoConDobleClic() bool { return false }

func abrirAparte() (bool, int) { return false, 0 }

// avisarFallo: quien lo abre desde el menú de programas no ve lo que se escribe en la terminal.
func avisarFallo(err error) { _ = app.AvisarSistema("No he podido abrir el programa", err.Error()) }

package main

import "syscall"

// rutaCorta es la misma ruta con los nombres cortos de Windows, sin espacios: C:\Users\ANAPRE~1\red.exe. Entre comillas no hay ninguna forma de escribirla que entiendan a la vez cmd y PowerShell. Si ese disco no
// guarda nombres cortos, se queda como está.
func rutaCorta(ruta string) string {
	p, err := syscall.UTF16PtrFromString(ruta)
	if err != nil {
		return ruta
	}
	b := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(p, &b[0], uint32(len(b)))
	if err != nil || n == 0 || int(n) >= len(b) {
		return ruta
	}
	return syscall.UTF16ToString(b[:n])
}

//go:build windows

package main

import (
	"unsafe"

	"colmena/interno/app"

	"golang.org/x/sys/windows"
)

// abiertoConDobleClic: con doble clic, este programa es el único dueño de la ventana de texto, o no
// tiene ninguna.
func abiertoConDobleClic() bool {
	var v [2]uint32
	n, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList").
		Call(uintptr(unsafe.Pointer(&v[0])), 2)
	return n <= 1
}

func abrirAparte() (bool, int) { return false, 0 }

// avisarFallo enseña una ventana: el programa de ventana no tiene terminal donde escribir.
func avisarFallo(err error) {
	if !abiertoConDobleClic() {
		return
	}
	t, e1 := windows.UTF16PtrFromString("No he podido abrir el programa: " + err.Error())
	n, e2 := windows.UTF16PtrFromString(app.Nombre)
	if e1 == nil && e2 == nil {
		_, _ = windows.MessageBox(0, t, n, windows.MB_OK|windows.MB_ICONWARNING)
	}
}

//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"colmena/interno/app"
)

// abiertoConDobleClic: el programa está dentro de una .app y no hay una terminal delante.
func abiertoConDobleClic() bool {
	exe, err := os.Executable()
	if err != nil || !strings.Contains(exe, ".app/Contents/MacOS/") {
		return false
	}
	i, err := os.Stdin.Stat()
	return err != nil || i.Mode()&os.ModeCharDevice == 0 || os.Getenv("TERM") == ""
}

// abrirAparte: si el programa se quedara abierto como .app, macOS no volvería a lanzarlo con otro doble
// clic y la página no se podría reabrir. Por eso esta copia abre la de verdad y termina.
func abrirAparte() (bool, int) {
	exe, err := os.Executable()
	if err != nil {
		return false, 0
	}
	c := exec.Command(exe, "app")
	c.Dir = filepath.Dir(exe)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "red:", err)
		return true, salidaFallo
	}
	return true, salidaBien
}

// avisarFallo enseña una ventana: abierto con doble clic no hay terminal donde escribir.
func avisarFallo(err error) {
	c := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	_ = exec.Command("/usr/bin/osascript", "-e", `display alert "`+c.Replace(app.Nombre)+
		`" message "`+c.Replace("No he podido abrir el programa: "+err.Error())+`"`).Run()
}

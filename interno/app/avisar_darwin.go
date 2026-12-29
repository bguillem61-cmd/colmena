//go:build darwin

package app

import (
	"os/exec"
	"strings"
)

// AvisarSistema enseña un aviso del escritorio. macOS no dice de qué programa es: el nombre va en el título.
func AvisarSistema(titulo, texto string) error {
	c := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return exec.Command("/usr/bin/osascript", "-e",
		`display notification "`+c.Replace(texto)+`" with title "`+c.Replace(Nombre)+`" subtitle "`+c.Replace(titulo)+`"`).Run()
}

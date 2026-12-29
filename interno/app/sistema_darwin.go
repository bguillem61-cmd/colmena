//go:build darwin

package app

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// mantenerDespierto usa caffeinate, que viene con macOS. Se acaba solo si este programa muere (-w).
func mantenerDespierto(string) (soltar func(), err error) {
	c := exec.Command("/usr/bin/caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if err := c.Start(); err != nil {
		return nil, err
	}
	return func() {
		_ = c.Process.Kill()
		_ = c.Wait()
	}, nil
}

func rutaArranque() (string, error) {
	casa, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(casa, "Library", "LaunchAgents", IDPrograma+".plist"), nil
}

// ponerArranque escribe o borra el agente que abre el programa al iniciar la sesión. datos vacío = la carpeta de siempre.
func ponerArranque(si bool, programa, datos string) error {
	ruta, err := rutaArranque()
	if err != nil {
		return err
	}
	if !si {
		if err := os.Remove(ruta); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		return err
	}
	orden := []string{programa, "app", "--oculto"}
	if datos != "" {
		orden = append(orden, "--datos", datos)
	}
	var p bytes.Buffer
	for _, x := range orden {
		p.WriteString("<string>")
		if err := xml.EscapeText(&p, []byte(x)); err != nil {
			return err
		}
		p.WriteString("</string>")
	}
	return escribirEntero(ruta, fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array>%s</array>
<key>RunAtLoad</key><true/>
</dict></plist>
`, IDPrograma, p.String()), 0o644)
}

func hayArranque() bool {
	ruta, err := rutaArranque()
	if err != nil {
		return false
	}
	_, err = os.Stat(ruta)
	return err == nil
}

// deOtraCuenta: en un Mac no se puede saber sin código de C.
func deOtraCuenta(string, string) bool { return false }

// abrirNavegador da la dirección por la entrada y no como opción: las demás cuentas del Mac pueden ver con qué
// opciones se abre cada programa, y esa dirección deja entrar en la cartera.
func abrirNavegador(url string) error {
	ctx, fin := context.WithTimeout(context.Background(), 10*time.Second)
	defer fin()
	c := exec.CommandContext(ctx, "/usr/bin/osascript")
	c.Stdin = strings.NewReader(`open location "` + url + `"`)
	if c.Run() == nil {
		return nil
	}
	return lanzar("/usr/bin/open", url)
}

func lanzar(orden string, args ...string) error {
	c := exec.Command(orden, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}

// MemoriaTotal en bytes; 0 si no se sabe.
func MemoriaTotal() int64 {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return int64(n)
}

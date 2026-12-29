//go:build linux

package app

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

func horaDeAcceso(ruta string) (time.Time, bool) {
	var s syscall.Stat_t
	if syscall.Stat(ruta, &s) != nil {
		return time.Time{}, false
	}
	return time.Unix(s.Atim.Unix()), true
}

// mantenerDespierto pide a logind que no se duerma mientras se trabaja. La pantalla sí se apaga.
func mantenerDespierto(motivo string) (soltar func(), err error) {
	ctx, fin := context.WithTimeout(context.Background(), 4*time.Second)
	defer fin()
	c, err := dbus.ConnectSystemBus(dbus.WithContext(context.Background()))
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var fd dbus.UnixFD
	err = c.Object("org.freedesktop.login1", "/org/freedesktop/login1").
		CallWithContext(ctx, "org.freedesktop.login1.Manager.Inhibit", dbus.FlagNoAutoStart,
			"sleep:idle", Nombre, motivo, "block").Store(&fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "despierto")
	return func() { f.Close() }, nil
}

func rutaArranque() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(dir) {
		casa, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(casa, ".config")
	}
	return filepath.Join(dir, "autostart", "red.desktop"), nil
}

// citarDesktop protege una ruta dentro de la línea Exec de un fichero .desktop.
func citarDesktop(s string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}

// ponerArranque escribe o borra el fichero que abre el programa al iniciar la sesión. datos vacío = la carpeta de siempre.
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
	prueba := "" // TryExec: si se desinstala, el escritorio se salta esta línea sin quejarse
	if !strings.ContainsAny(programa, `\%"`) {
		prueba = "TryExec=" + programa + "\n"
	}
	if datos != "" {
		datos = " --datos " + citarDesktop(datos)
	}
	return escribirEntero(ruta, fmt.Appendf(nil,
		"[Desktop Entry]\nType=Application\nName=%s\nIcon=%s\nExec=%s app --oculto%s\n%sX-GNOME-Autostart-enabled=true\n",
		Nombre, OrdenLinux, citarDesktop(programa), datos, prueba), 0o644)
}

func hayArranque() bool {
	ruta, err := rutaArranque()
	if err != nil {
		return false
	}
	_, err = os.Stat(ruta)
	return err == nil
}

// deOtraCuenta dice si una conexión la ha abierto otra cuenta de este ordenador: a 127.0.0.1 llegan todas. El
// administrador puede todo igualmente. Si no se encuentra la conexión, no se acusa a nadie.
func deOtraCuenta(desde, hasta string) bool {
	mia := strconv.Itoa(os.Getuid())
	if mia == "0" {
		if mia = os.Getenv("SUDO_UID"); mia == "" { // con sudo, el navegador es el de la persona
			return false // un servidor o un contenedor: a propósito se entra desde otra cuenta
		}
	}
	for range 3 { // la tabla cambia mientras se lee y puede saltarse una línea
		for _, t := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
			b, _ := os.ReadFile(t)
			if uid, hay := duenoDeConexion(string(b), desde, hasta); hay {
				return uid != 0 && strconv.Itoa(uid) != mia
			}
		}
	}
	return false
}

// duenoDeConexion busca en una tabla del núcleo la cuenta que ha abierto una conexión.
func duenoDeConexion(tabla, desde, hasta string) (uid int, hay bool) {
	enTabla := func(s string) string {
		a, err := netip.ParseAddrPort(s)
		if err != nil || !a.Addr().Is4() {
			return "?"
		}
		b := a.Addr().As4()
		return fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32(b[:]), a.Port())
	}
	d, h := enTabla(desde), enTabla(hasta)
	const cuatroEnSeis = "0000000000000000FFFF0000" // una dirección IPv4 usada desde un programa con IPv6
	for l := range strings.Lines(tabla) {
		c := strings.Fields(l)
		if len(c) > 7 && strings.TrimPrefix(c[1], cuatroEnSeis) == d && strings.TrimPrefix(c[2], cuatroEnSeis) == h {
			uid, err := strconv.Atoi(c[7])
			return uid, err == nil
		}
	}
	return 0, false
}

// abrirNavegador abre una dirección en el navegador de siempre.
func abrirNavegador(url string) error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("este ordenador no tiene pantalla")
	}
	return lanzar("xdg-open", url)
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
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if r, ok := strings.CutPrefix(l, "MemTotal:"); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r), "kB")), 10, 64)
			if err == nil {
				return n * 1024
			}
		}
	}
	return 0
}

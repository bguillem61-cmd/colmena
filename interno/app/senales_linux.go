//go:build linux

package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

func leerSenales(ctx context.Context) Senales {
	s := Senales{Energia: energiaLinux("/sys/class/power_supply"), MuyCalor: calorLinux("/sys/class/thermal")}
	s.Uso, s.Inactivo = usoLinux(ctx)
	return s
}

// usoLinux prueba, por orden, lo que ofrece cada escritorio.
func usoLinux(ctx context.Context) (Conocimiento, time.Duration) {
	wayland := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
	pantalla := os.Getenv("DISPLAY")
	if wayland || pantalla != "" {
		if d, ok := inactivoMutter(ctx); ok {
			return UsoConocido, d
		}
		// Con Wayland el servidor X solo ve parte del uso: no es de fiar.
		if !wayland {
			if d, err := inactivoX11(ctx, pantalla); err == nil {
				return UsoConocido, d
			}
		}
		if d, ok := inactivoLogind(ctx); ok {
			return UsoConocido, d
		}
		return UsoDesconocido, 0
	}
	// Sin pantalla: un servidor. Cuenta quien esté escribiendo en una terminal.
	if d, ok := inactivoTerminales("/dev/pts"); ok {
		return UsoConocido, d
	}
	return SinPersona, 0
}

// inactivoMutter: GNOME, tanto con X como con Wayland.
func inactivoMutter(ctx context.Context) (time.Duration, bool) {
	c, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return 0, false
	}
	defer c.Close()
	var ms uint64
	err = c.Object("org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core").
		CallWithContext(ctx, "org.gnome.Mutter.IdleMonitor.GetIdletime", dbus.FlagNoAutoStart).Store(&ms)
	return time.Duration(ms) * time.Millisecond, err == nil
}

// inactivoLogind: la sesión dice si está bloqueada o quieta. Solo se cree cuando dice que sí:
// muchos escritorios no avisan nunca y «no» significaría «no lo sé».
func inactivoLogind(ctx context.Context) (time.Duration, bool) {
	c, err := dbus.ConnectSystemBus(dbus.WithContext(ctx))
	if err != nil {
		return 0, false
	}
	defer c.Close()
	o := c.Object("org.freedesktop.login1", "/org/freedesktop/login1/session/auto")
	leer := func(n string) any {
		var v dbus.Variant
		if o.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart,
			"org.freedesktop.login1.Session", n).Store(&v) != nil {
			return nil
		}
		return v.Value()
	}
	quieta, _ := leer("IdleHint").(bool)
	bloqueada, _ := leer("LockedHint").(bool)
	if !quieta && !bloqueada {
		return 0, false
	}
	if us, ok := leer("IdleSinceHint").(uint64); ok && us > 0 {
		if d := time.Since(time.UnixMicro(int64(us))); d > 0 {
			return d, true
		}
	}
	// Sin hora exacta: bloqueada o quieta ya cuenta como «no la está usando».
	return 24 * time.Hour, true
}

// inactivoTerminales mira cuándo se tecleó por última vez en una terminal abierta.
func inactivoTerminales(dir string) (time.Duration, bool) {
	fs, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	var ultima time.Time
	for _, f := range fs {
		if _, err := strconv.Atoi(f.Name()); err != nil {
			continue
		}
		if t, ok := horaDeAcceso(filepath.Join(dir, f.Name())); ok && t.After(ultima) {
			ultima = t
		}
	}
	if ultima.IsZero() {
		return 0, false
	}
	return max(0, time.Since(ultima)), true
}

func leerLinea(p ...string) string {
	b, err := os.ReadFile(filepath.Join(p...))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// energiaLinux mira las fuentes de corriente. Sin batería del ordenador, está enchufado.
func energiaLinux(raiz string) Energia {
	fs, err := os.ReadDir(raiz)
	if err != nil {
		return Enchufado // ni siquiera hay carpeta: ordenador de sobremesa o servidor
	}
	bateria, gastando, enchufe := false, false, false
	for _, f := range fs {
		switch leerLinea(raiz, f.Name(), "type") {
		case "Mains", "USB", "Wireless":
			enchufe = enchufe || leerLinea(raiz, f.Name(), "online") == "1"
		case "Battery":
			if leerLinea(raiz, f.Name(), "scope") == "Device" {
				continue // la pila de un ratón o de un teclado
			}
			bateria = true
			gastando = gastando || leerLinea(raiz, f.Name(), "status") == "Discharging"
		}
	}
	switch {
	case !bateria, enchufe:
		return Enchufado
	case gastando:
		return ConBateria
	}
	switch {
	case enchufe:
		return Enchufado
	}
	return EnergiaDesconocida
}

// calorLinux: solo sensores del procesador, y solo muy por encima de lo normal.
func calorLinux(raiz string) bool {
	fs, _ := filepath.Glob(filepath.Join(raiz, "thermal_zone*"))
	for _, z := range fs {
		switch leerLinea(z, "type") {
		case "x86_pkg_temp", "cpu-thermal", "cpu_thermal", "soc_thermal":
			if n, err := strconv.Atoi(leerLinea(z, "temp")); err == nil && n >= 95_000 {
				return true
			}
		}
	}
	return false
}

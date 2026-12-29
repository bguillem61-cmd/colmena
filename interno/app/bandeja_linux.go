//go:build linux

package app

import (
	"context"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
)

// hayBandeja pregunta al escritorio si alguien enseña iconos junto al reloj.
func hayBandeja() bool {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	ctx, fin := context.WithTimeout(context.Background(), 3*time.Second)
	defer fin()
	c, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return false
	}
	defer c.Close()
	var si bool
	err = c.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&si)
	return err == nil && si
}

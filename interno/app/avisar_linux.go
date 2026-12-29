//go:build linux

package app

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

// AvisarSistema enseña un aviso del escritorio, con el icono dentro: así sale igual con cualquiera de los paquetes.
func AvisarSistema(titulo, texto string) error {
	ctx, fin := context.WithTimeout(context.Background(), 3*time.Second)
	defer fin()
	c, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return err
	}
	defer c.Close()
	im := celdaPlana(mayorPlano)
	pistas := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant(OrdenLinux),
		"image-data": dbus.MakeVariant(struct {
			Ancho, Alto, Fila int32
			Transparente      bool
			Bits, Canales     int32
			Puntos            []byte
		}{mayorPlano, mayorPlano, int32(im.Stride), true, 8, 4, im.Pix}),
	}
	return c.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").
		CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0,
			Nombre, uint32(0), "", titulo, texto, []string{}, pistas, int32(8000)).Err
}

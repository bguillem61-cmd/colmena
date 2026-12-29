//go:build linux

package app

import (
	"bufio"
	"bytes"
	"errors"
	"image/png"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// escritorioDePrueba hace de barra con iconos y de quien enseña los avisos.
type escritorioDePrueba struct {
	iconos chan string // de qué programa es cada icono nuevo
	avisos chan []any
}

func (e *escritorioDePrueba) RegisterStatusNotifierItem(_ string, de dbus.Sender) *dbus.Error {
	e.iconos <- string(de)
	return nil
}

func (e *escritorioDePrueba) Notify(programa string, _ uint32, _, titulo, texto string, _ []string, pistas map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	e.avisos <- []any{programa, titulo, texto, pistas}
	return 1, nil
}

// Con un D-Bus de verdad: el icono junto al reloj cambia de forma con lo que pasa, el menú no ofrece lo que no hay y
// el aviso lleva el nombre y el icono.
func TestBandejaDeVerdad(t *testing.T) {
	bus := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	sale, err := bus.StdoutPipe()
	if err != nil || bus.Start() != nil {
		t.Skip("no hay dbus-daemon")
	}
	defer func() { _ = bus.Process.Kill(); _ = bus.Wait() }()
	dir, err := bufio.NewReader(sale).ReadString('\n')
	if err != nil {
		t.Skip("dbus-daemon no arranca:", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(dir))
	t.Setenv("DISPLAY", ":0") // sin pantalla no se busca la barra
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	e := &escritorioDePrueba{iconos: make(chan string, 4), avisos: make(chan []any, 4)}
	for _, x := range [][2]string{{"/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher"}, {"/org/freedesktop/Notifications", "org.freedesktop.Notifications"}} {
		if err := c.Export(e, dbus.ObjectPath(x[0]), x[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RequestName(x[1], dbus.NameFlagDoNotQueue); err != nil {
			t.Fatal(err)
		}
	}

	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.Mudo, c.Oculto = false, true })
	var icono dbus.BusObject
	select {
	case de := <-e.iconos:
		icono = c.Object(de, "/StatusNotifierItem")
	case <-time.After(15 * time.Second):
		t.Fatal("el icono no sale")
	}
	dato := func(cual string, donde any) {
		t.Helper()
		if err := icono.StoreProperty("org.kde.StatusNotifierItem."+cual, donde); err != nil {
			t.Fatal(cual, err)
		}
	}
	var nombre string
	if dato("Title", &nombre); nombre != Nombre {
		t.Errorf("el escritorio lo llama %q", nombre)
	}
	espera := func(que marca) {
		t.Helper()
		im, err := png.Decode(bytes.NewReader(iconoBandeja(que)))
		if err != nil {
			t.Fatal(err)
		}
		var quiero []byte
		for i := range 96 * 96 {
			r, g, b, a := im.At(i%96, i/96).RGBA()
			quiero = append(quiero, byte(a>>8), byte(r>>8), byte(g>>8), byte(b>>8))
		}
		for limite := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			var p []struct {
				Ancho, Alto int32
				Puntos      []byte
			}
			if dato("IconPixmap", &p); len(p) == 1 && p[0].Ancho == 96 && bytes.Equal(p[0].Puntos, quiero) {
				return
			}
			if time.Now().After(limite) {
				t.Fatalf("no sale el dibujo %d; el programa dice %q", que, Frase(m.a.Estado()))
			}
		}
	}
	menu := func() (l []string) {
		t.Helper()
		var v uint32
		var raiz struct {
			ID     int32
			Datos  map[string]dbus.Variant
			Partes []dbus.Variant
		}
		if err := c.Object(icono.Destination(), "/StatusNotifierItem/menu").Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&v, &raiz); err != nil {
			t.Fatal(err)
		}
		for _, p := range raiz.Partes {
			d := p.Value().([]any)[1].(map[string]dbus.Variant)
			if s, hay := d["label"]; hay && d["visible"].Value() != false {
				l = append(l, s.Value().(string))
			}
		}
		return l
	}

	espera(marcaParado)
	if l := menu(); !slices.Equal(l[1:], []string{"Abrir la página", "Empezar", "Cerrar el programa"}) {
		t.Errorf("menú: %q", l)
	}
	m.manda("/local/empezar", `{"acepta":"1"}`)
	espera(marcaTrabajando)
	if l := menu(); !slices.Equal(l, []string{"Examino a la IA con ejercicios públicos.", "Abrir la página", "Parar", "Cerrar el programa"}) {
		t.Errorf("menú: %q", l)
	}
	m.a.ponerAveria(&Averia{Motivo: "descarga", Detalle: "No puedo bajar la IA. Lo vuelvo a intentar solo.", Causa: errors.New("de prueba")})
	espera(marcaProblema)
	if l := menu(); l[0] != "No puedo bajar la IA. Lo vuelvo a intentar solo." {
		t.Errorf("la misma frase dos veces: %q", l[0])
	}

	if err := AvisarSistema("Sigo abierto", "Estoy junto al reloj."); err != nil {
		t.Fatal(err)
	}
	a := <-e.avisos
	im, _ := a[3].(map[string]dbus.Variant)["image-data"].Value().([]any)
	if a[0] != Nombre || a[1] != "Sigo abierto" || len(im) != 7 || im[0] != int32(48) || len(im[6].([]byte)) != 48*48*4 {
		t.Errorf("aviso: %.80v", a)
	}
}

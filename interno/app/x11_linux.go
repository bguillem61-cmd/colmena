//go:build linux

package app

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// inactivoX11 pregunta al servidor X cuánto hace que nadie toca nada (extensión MIT-SCREEN-SAVER).
// Se habla el protocolo a mano para no depender de bibliotecas de C.
func inactivoX11(ctx context.Context, pantalla string) (time.Duration, error) {
	host, num, ok := strings.Cut(pantalla, ":")
	if !ok || host != "" && host != "unix" {
		return 0, errors.New("pantalla remota")
	}
	num, _, _ = strings.Cut(num, ".")
	ruta := "/tmp/.X11-unix/X" + num
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", ruta)
	if err != nil {
		if c, err = d.DialContext(ctx, "unix", "@"+ruta); err != nil {
			return 0, err
		}
	}
	defer c.Close()
	if t, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(t)
	} else {
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	}

	raiz, err := saludoX11(c, num)
	if err != nil {
		return 0, err
	}
	le := binary.LittleEndian
	const nombre = "MIT-SCREEN-SAVER"
	p := []byte{98, 0}
	p = le.AppendUint16(p, uint16(2+(len(nombre)+3)/4))
	p = le.AppendUint16(p, uint16(len(nombre)))
	p = append(p, 0, 0)
	p = append(p, relleno([]byte(nombre))...)
	r, err := pedirX11(c, p)
	if err != nil {
		return 0, err
	}
	if r[8] == 0 {
		return 0, errors.New("el servidor X no tiene MIT-SCREEN-SAVER")
	}
	p = []byte{r[9], 1, 2, 0}
	p = le.AppendUint32(p, raiz)
	if r, err = pedirX11(c, p); err != nil {
		return 0, err
	}
	return time.Duration(le.Uint32(r[16:])) * time.Millisecond, nil
}

func relleno(b []byte) []byte { return append(b, make([]byte, (4-len(b)%4)%4)...) }

// saludoX11 abre la sesión y devuelve la ventana raíz de la primera pantalla.
func saludoX11(c net.Conn, num string) (uint32, error) {
	le := binary.LittleEndian
	nombre, clave := llaveX11(num)
	p := []byte{'l', 0}
	p = le.AppendUint16(p, 11)
	p = le.AppendUint16(p, 0)
	p = le.AppendUint16(p, uint16(len(nombre)))
	p = le.AppendUint16(p, uint16(len(clave)))
	p = append(p, 0, 0)
	p = append(p, relleno(nombre)...)
	p = append(p, relleno(clave)...)
	if _, err := c.Write(p); err != nil {
		return 0, err
	}
	var cab [8]byte
	if _, err := io.ReadFull(c, cab[:]); err != nil {
		return 0, err
	}
	b := make([]byte, int(le.Uint16(cab[6:]))*4)
	if _, err := io.ReadFull(c, b); err != nil {
		return 0, err
	}
	if cab[0] != 1 {
		return 0, errors.New("el servidor X no deja entrar")
	}
	if len(b) < 32 {
		return 0, errors.New("saludo de X demasiado corto")
	}
	i := 32 + (int(le.Uint16(b[16:]))+3)/4*4 + int(b[21])*8
	if len(b) < i+4 {
		return 0, errors.New("saludo de X sin pantallas")
	}
	return le.Uint32(b[i:]), nil
}

func pedirX11(c net.Conn, p []byte) ([]byte, error) {
	if _, err := c.Write(p); err != nil {
		return nil, err
	}
	r := make([]byte, 32)
	if _, err := io.ReadFull(c, r); err != nil {
		return nil, err
	}
	if r[0] != 1 {
		return nil, errors.New("el servidor X ha rechazado la pregunta")
	}
	return r, nil
}

// llaveX11 busca la llave de la pantalla en ~/.Xauthority.
func llaveX11(num string) (nombre, clave []byte) {
	ruta := os.Getenv("XAUTHORITY")
	if ruta == "" {
		casa, err := os.UserHomeDir()
		if err != nil {
			return nil, nil
		}
		ruta = filepath.Join(casa, ".Xauthority")
	}
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, nil
	}
	campo := func() ([]byte, bool) {
		if len(b) < 2 {
			return nil, false
		}
		n := int(binary.BigEndian.Uint16(b))
		if len(b) < 2+n {
			return nil, false
		}
		v := b[2 : 2+n]
		b = b[2+n:]
		return v, true
	}
	for len(b) >= 2 {
		b = b[2:] // familia
		_, ok1 := campo()
		pant, ok2 := campo()
		nom, ok3 := campo()
		dat, ok4 := campo()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return nil, nil
		}
		if string(nom) == "MIT-MAGIC-COOKIE-1" && (len(pant) == 0 || string(pant) == num) {
			return nom, dat
		}
	}
	return nil, nil
}

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Con un puente en marcha, pedir otra clave no puede cambiarla a medias: el que está abierto aceptaría la vieja.
func TestClaveNuevaConOtroPuenteAbierto(t *testing.T) {
	datos := t.TempDir()
	vieja, err := clavePuente(datos, false)
	ok(t, err)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	ok(t, err)
	defer l.Close()
	n, _, mal := ordenar(t, "puente", "--local", "--clave-nueva", "--datos", datos, "--puerto", fmt.Sprint(l.Addr().(*net.TCPAddr).Port))
	if n != 1 || !strings.Contains(mal, "la clave no se ha cambiado") {
		t.Fatalf("%d %s", n, mal)
	}
	b, err := os.ReadFile(filepath.Join(datos, "puente.clave"))
	ok(t, err)
	if strings.TrimSpace(string(b)) != vieja {
		t.Fatal("dice que ha fallado y ha cambiado la clave guardada")
	}
	if c, err := clavePuente(datos, true); err != nil || c == vieja {
		t.Fatal(c, err)
	}
}

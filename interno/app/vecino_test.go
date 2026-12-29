//go:build linux

package app

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

const tablaDePrueba = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1E6C 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 11 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1E6C 0100007F:D431 01 00000000:00000000 00:00000000 00000000  1000        0 12 1 0000000000000000 20 4 30 10 -1
   2: 0100007F:D431 0100007F:1E6C 01 00000000:00000000 00:00000000 00000000  1001        0 13 1 0000000000000000 20 4 30 10 -1
   3: 0100007F:D432 0100007F:1E6D 01 00000000:00000000 00:00000000 00000000  1002        0 14 1 0000000000000000 20 4 30 10 -1
   4: roto
`

func TestDuenoDeConexion(t *testing.T) {
	for _, c := range []struct {
		desde, hasta string
		uid          int
		hay          bool
	}{
		{"127.0.0.1:54321", "127.0.0.1:7788", 1001, true}, // quien llama, no quien escucha
		{"127.0.0.1:7788", "127.0.0.1:54321", 1000, true},
		{"127.0.0.1:54322", "127.0.0.1:7788", 0, false},
		{"127.0.0.2:54321", "127.0.0.1:7788", 0, false},
		{"", "127.0.0.1:7788", 0, false},
	} {
		if uid, hay := duenoDeConexion(tablaDePrueba, c.desde, c.hasta); uid != c.uid || hay != c.hay {
			t.Errorf("%s -> %s: %d %v", c.desde, c.hasta, uid, hay)
		}
	}
	// Un programa que usa IPv6 también puede llamar a 127.0.0.1: sale en la otra tabla.
	seis := "0: 0000000000000000FFFF00000100007F:D431 0000000000000000FFFF00000100007F:1E6C 01 00000000:00000000 00:00000000 00000000  1001 0 13\n"
	if uid, hay := duenoDeConexion(seis, "127.0.0.1:54321", "127.0.0.1:7788"); uid != 1001 || !hay {
		t.Errorf("con IPv6: %d %v", uid, hay)
	}
}

// Otra cuenta del ordenador ve en la lista de procesos la dirección con la que se abre el navegador. Aunque
// llegue antes que él, no entra ni la gasta. Hace falta ser administrador para probarlo con otra cuenta de verdad.
func TestOtraCuentaDelOrdenador(t *testing.T) {
	if u := os.Getenv("RED_PRUEBA_VECINO"); u != "" {
		r, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		fmt.Printf("uid=%d estado=%d llave=%d %s\n", os.Getuid(), r.StatusCode, len(r.Cookies()), b)
		return
	}
	if os.Getuid() != 0 {
		t.Skip("solo un administrador puede hacerse pasar por otra cuenta")
	}
	t.Setenv("SUDO_UID", "65533") // la cuenta de la persona, que ha abierto el programa con sudo
	m := montar(t, t.TempDir(), nil)
	como := func(uid uint32, u string) string {
		t.Helper()
		c := exec.Command("/proc/self/exe", "-test.run", "^TestOtraCuentaDelOrdenador$")
		c.Dir, c.Env = "/", append(os.Environ(), "RED_PRUEBA_VECINO="+u)
		c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}}
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, b)
		}
		return string(b)
	}
	u := m.a.srv.entrada()
	if s := como(65534, u); !strings.Contains(s, "uid=65534 estado=401 llave=0") {
		t.Fatalf("otra cuenta ha entrado: %s", s)
	}
	if s := como(65534, m.pag.base+"/letrero.css"); !strings.Contains(s, "estado=200") {
		t.Fatalf("el letrero que ve otra cuenta sale sin su estilo: %s", s)
	}
	if s := como(65533, u); !strings.Contains(s, "uid=65533 estado=200 llave=1") {
		t.Fatalf("la dirección ya no le vale a su dueño: %s", s)
	}
	if s := como(0, m.a.srv.entrada()); !strings.Contains(s, "uid=0 estado=200 llave=1") {
		t.Fatalf("el administrador no puede entrar: %s", s)
	}
}

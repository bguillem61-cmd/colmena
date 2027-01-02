//go:build unix

package claves

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
)

// Sin sitio no queda un fichero a medias. Quedaba vacío, y cuando volvía a haber sitio el servidor decía que estaba dañado y ya no arrancaba.
func TestSinSitioNoQuedaNadaAMedias(t *testing.T) {
	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	var antes syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &antes); err != nil {
		t.Skip(err)
	}
	d := filepath.Join(t.TempDir(), "x")
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 100, Max: antes.Max}); err != nil { // como si el disco se llenara a los cien bytes
		t.Skip(err)
	}
	_, err := AbrirOCrear(d, []int{0})
	if e := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &antes); e != nil {
		t.Fatal(e)
	}
	if err == nil {
		t.Fatal("dice que las ha guardado")
	}
	if l, _ := os.ReadDir(d); len(l) != 0 {
		t.Errorf("deja %v", l)
	}
	if k, err := AbrirOCrear(d, []int{0}); err != nil || len(k.Puestos) != 1 {
		t.Errorf("con sitio otra vez: %v", err)
	}
}

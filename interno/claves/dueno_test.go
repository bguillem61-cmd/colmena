//go:build unix

package claves

import (
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

// El administrador recupera las llaves de un servicio que corre con otro usuario: ese servicio tiene que poder leerlas.
func TestElFicheroEsDelDuenoDeLaCarpeta(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("solo el administrador puede dar un fichero a otro usuario")
	}
	d := t.TempDir()
	if err := os.Chown(d, 1234, 1235); err != nil {
		t.Skip("aquí no se puede cambiar de dueño una carpeta: ", err)
	}
	k, _ := crypto.GenerateKey()
	if err := Anadir(d, map[int]*ecdsa.PrivateKey{1: k}); err != nil {
		t.Fatal(err)
	}
	i, err := os.Stat(filepath.Join(d, "claves.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s := i.Sys().(*syscall.Stat_t); s.Uid != 1234 || s.Gid != 1235 || i.Mode().Perm() != 0o600 {
		t.Fatal(s.Uid, s.Gid, i.Mode())
	}
}

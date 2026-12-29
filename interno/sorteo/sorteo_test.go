package sorteo

import (
	"crypto/sha256"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestSemillas(t *testing.T) {
	az := sha256.Sum256([]byte("x"))
	r := common.HexToAddress("0x11")
	a, b := SemillaTarea(r, 5, az, common.HexToAddress("0x1"), 0), SemillaTarea(r, 5, az, common.HexToAddress("0x2"), 0)
	if a == b || a == SemillaTarea(r, 6, az, common.HexToAddress("0x1"), 0) || a == SemillaTarea(r, 5, az, common.HexToAddress("0x1"), 1) {
		t.Fatal("semillas repetidas")
	}
	m := "00000000000000000000000000000000000000000000000000000000000000ff"
	n := common.HexToAddress("0x2222222222222222222222222222222222222222")
	x, err := SemillaIntento("e1", m, 5, az, n, 3, 0)
	y, _ := SemillaIntento("e1", m, 5, az, n, 3, 1)
	z, _ := SemillaIntento("e1", m, 5, [32]byte{}, n, 3, 0)
	if v, _ := SemillaIntento("e1", m, 5, az, common.Address{}, 3, 0); v == x {
		t.Fatal("dos ordenadores no pueden compartir ruido")
	}
	if v, _ := SemillaIntento("e1", m, 5, az, n, 4, 0); v == x {
		t.Fatal("dos huecos no pueden compartir ruido")
	}
	if x != 641490770329102165 { // el mismo valor que da Python en mejora/comun/sorteo.py
		t.Fatalf("la semilla de referencia ha cambiado: %d", x)
	}
	if err != nil || x == y || x == z {
		t.Fatal("intentos con el mismo ruido")
	}
	if _, err := SemillaIntento("e1", "zz", 5, az, n, 3, 0); err == nil {
		t.Fatal("manifiesto imposible")
	}
	if e, ok := EpocaDe(10, 200, InicioTurno(10, 200)-1, 1200); !ok || e != 0 {
		t.Fatal("época")
	}
	if _, ok := EpocaDe(10, 200, InicioTurno(10, 200)+1, 1200); ok {
		t.Fatal("antes del inicio no hay época")
	}
}

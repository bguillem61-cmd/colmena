package carreras

import (
	"runtime"
	"strings"
	"testing"
)

// Quien dice que tiene una mesa puede contestar lo que quiera: 32 MB de ceros, que comprimidos son 32 KB, no pueden pedir medio giga.
func TestUnaListaDeCerosNoLlenaLaMemoria(t *testing.T) {
	b := []byte(`{"otro":[1],"apuntes":[{"t":"x"},` + strings.Repeat("0,", 4<<20) + `0]}`)
	var antes, luego runtime.MemStats
	runtime.ReadMemStats(&antes)
	l, err := primeros(b, porVez)
	runtime.ReadMemStats(&luego)
	if err != nil || len(l) != porVez || string(l[0]) != `{"t":"x"}` {
		t.Fatal(len(l), err)
	}
	if pide := luego.TotalAlloc - antes.TotalAlloc; pide > 1<<20 {
		t.Errorf("para %d apuntes pide %d KB", len(l), pide>>10)
	}
	for _, x := range []string{"", "[]", `{"apuntes":3}`, `{"apuntes":[{]}`} {
		if _, err := primeros([]byte(x), 2); err == nil {
			t.Errorf("entiende %q", x)
		}
	}
	if l, err := primeros([]byte(`{"apuntes":[]}`), 2); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
}

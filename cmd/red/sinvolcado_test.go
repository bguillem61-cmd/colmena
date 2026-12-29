//go:build linux || darwin

package main

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Lo que arranca este programa (el motor de la IA) hereda que no se guarde su memoria en el disco si falla.
func TestNoSeGuardaLaMemoriaSiAlgoFalla(t *testing.T) {
	b, err := exec.Command("sh", "-c", "ulimit -S -c; ulimit -H -c").Output()
	if err != nil {
		t.Fatal(err)
	}
	if x := strings.Fields(string(b)); len(x) != 2 || x[0] != "0" || x[1] != "0" {
		t.Fatalf("un programa hijo podría dejar su memoria en el disco: límites %v", x)
	}
	if runtime.GOOS != "linux" {
		return
	}
	if b, err = exec.Command("cat", "/proc/self/coredump_filter").Output(); err != nil || strings.Trim(strings.TrimSpace(string(b)), "0") != "" {
		t.Fatalf("la copia de un programa hijo llevaría parte de su memoria: filtro %q (%v)", b, err)
	}
}

package carreras

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Los programas que repiten cuentas van de uno en uno, y una nota no espera detrás de una semana entera.
func TestLasCuentasVanDeUnaEnUna(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa sh")
	}
	d := t.TempDir()
	e, a := Entorno{Python: "/bin/sh", Codigo: d}, []string{"-c", `mkdir "$0" 2>/dev/null || echo "dos a la vez" >>mal; sleep 0.05; rmdir "$0"; echo '{}'`}
	corre := func(ctx context.Context, fila chan struct{}, a ...string) error {
		var x struct{}
		return e.correr(ctx, fila, &x, "NO: ", ErrNota, a...)
	}
	ctx, fin := context.WithCancel(t.Context())
	var semana sync.WaitGroup
	semana.Go(func() { _ = corre(ctx, largos, "-c", "touch larga; exec sleep 60") })
	for {
		if _, err := os.Stat(filepath.Join(d, "larga")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var g sync.WaitGroup
	t0 := time.Now()
	for range 8 {
		g.Go(func() {
			if err := corre(ctx, cortos, append(a, "corta")...); err != nil {
				t.Error(err)
			}
		})
	}
	g.Wait()
	if b, _ := os.ReadFile(filepath.Join(d, "mal")); strings.Contains(string(b), "dos") {
		t.Errorf("han ido varios a la vez: %d", strings.Count(string(b), "dos"))
	}
	if tarda := time.Since(t0); tarda > 30*time.Second {
		t.Errorf("han esperado a la semana: %s", tarda)
	}
	otra, basta := context.WithTimeout(ctx, 200*time.Millisecond) // y quien se cansa de esperar su turno no se queda colgado
	defer basta()
	if err := corre(otra, largos, append(a, "larga2")...); err != context.DeadlineExceeded {
		t.Errorf("una segunda semana a la vez: %v", err)
	}
	fin()
	semana.Wait()
}

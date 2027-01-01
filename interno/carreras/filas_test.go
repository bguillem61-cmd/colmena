package carreras

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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

// Hacer un cuaderno no estorba a los pagos: en cuanto hay que comprobar una semana se corta, y no queda nada suyo en marcha.
func TestElCuadernoDejaPasar(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa sh")
	}
	d := t.TempDir()
	python := filepath.Join(d, "python")
	if err := os.WriteFile(python, []byte("#!/bin/sh\necho $$ >pid\n[ -f deprisa ] || exec sleep 60\necho '{\"sha256\":\"x\",\"soluciones\":7}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := Entorno{Python: python, Codigo: d}
	hecho := make(chan error, 1)
	go func() { _, err := e.Cuaderno(t.Context(), d, "", "sale", 1000); hecho <- err }()
	pid := func() []byte { b, _ := os.ReadFile(filepath.Join(d, "pid")); return b }
	for len(pid()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-hecho:
		t.Fatal("se corta sin que haya nada que comprobar", err)
	case <-time.After(500 * time.Millisecond):
	}
	largos <- struct{}{} // empieza a comprobarse una semana
	select {
	case err := <-hecho:
		if err != ErrDespues {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sigue en marcha mientras se comprueba una semana")
	}
	if n, err := strconv.Atoi(strings.TrimSpace(string(pid()))); err != nil || exec.Command("kill", "-0", strconv.Itoa(n)).Run() == nil {
		t.Error("queda en marcha", n, err)
	}
	<-largos
	if err := os.WriteFile(filepath.Join(d, "deprisa"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if h, err := e.Cuaderno(t.Context(), d, "", "sale", 1000); err != nil || h.Soluciones != 7 {
		t.Error("después no lo hace", h, err)
	}
}

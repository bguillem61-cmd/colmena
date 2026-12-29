package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// Un fallo del programa o del motor no puede dejar en el disco lo que ha escrito una persona. Se mira en un
// programa de verdad y en otro que arranca él, que es lo que pasa con el motor.
func TestSinCopiasDeLaMemoria(t *testing.T) {
	if os.Getenv("RED_PRUEBA_VOLCADO") != "" {
		ordenes["limites"] = orden{"solo para esta prueba", func(ctx context.Context, _ []string) error {
			yo, err := os.ReadFile("/proc/self/limits")
			if err != nil {
				return err
			}
			hijo, err := exec.CommandContext(ctx, "cat", "/proc/self/limits").Output()
			os.Stdout.Write(append(yo, hijo...))
			return err
		}}
		os.Args = []string{"red", "limites"}
		main() // no vuelve
	}
	var antes syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &antes); err != nil {
		t.Fatal(err)
	}
	if antes.Max == 0 {
		t.Skip("aquí ya no se permiten: no se puede ver la diferencia")
	}
	// Como en un ordenador que sí las guarda.
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: antes.Max, Max: antes.Max}); err != nil {
		t.Fatal(err)
	}
	defer syscall.Setrlimit(syscall.RLIMIT_CORE, &antes)
	c := exec.Command(os.Args[0], "-test.run=^TestSinCopiasDeLaMemoria$")
	c.Env = append(os.Environ(), "RED_PRUEBA_VOLCADO=1")
	b, err := c.Output()
	if err != nil {
		t.Fatal(err, string(b))
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if x, ok := strings.CutPrefix(l, "Max core file size"); ok {
			if n++; strings.Join(strings.Fields(x), " ") != "0 0 bytes" {
				t.Errorf("todavía se guardan copias de la memoria: %s", l)
			}
		}
	}
	if n != 2 {
		t.Fatalf("no he podido mirar los dos programas:\n%s", b)
	}
}

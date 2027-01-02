package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// Con un espacio en la ruta, que es lo normal si la cuenta lleva nombre y apellido: lo que se enseña se pega en las dos ventanas de Windows, y arranca.
func TestLaOrdenConEspaciosSePegaEnLasDosVentanas(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Ana Perez")
	ok(t, os.MkdirAll(d, 0o700))
	yo, err := os.Executable()
	ok(t, err)
	b, err := os.ReadFile(yo)
	ok(t, err)
	ok(t, os.WriteFile(filepath.Join(d, "red.exe"), b, 0o700))
	for _, prompt := range []string{"$P$G", ""} { // en cmd, y en PowerShell
		t.Setenv("PROMPT", prompt)
		o := ordenDe(filepath.Join(d, "red.exe"), "windows")
		t.Logf("sale %s", o)
		orden := o + ` "-test.list" NingunaSeLlamaAsi` // entre comillas: PowerShell parte por el punto lo que empieza por guion
		c := exec.Command("powershell", "-NoProfile", "-Command", orden)
		if prompt != "" {
			c = exec.Command("cmd")
			c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /s /c "` + orden + `"`}
		}
		if x, err := c.CombinedOutput(); err != nil {
			t.Errorf("no se puede pegar %s: %v %s", o, err, x)
		}
	}
}

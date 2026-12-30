//go:build unix

package carreras

import (
	"os/exec"
	"syscall"
)

// bajarPrioridad: que comprobar no le quite el ordenador a lo demás, y que si se corta no quede nada suyo en marcha.
func bajarPrioridad(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	if p, err := exec.LookPath("nice"); err == nil {
		c.Args = append([]string{"nice", "-n", "10", c.Path}, c.Args[1:]...)
		c.Path = p
	}
}

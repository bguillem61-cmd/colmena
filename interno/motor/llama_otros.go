//go:build !linux && !windows

package motor

import "syscall"

type atadura struct{}

// En macOS no hay forma de atar un hijo al padre desde el sistema: lo garantiza el modo "hijo" del
// motor, que termina cuando se cierra su entrada estándar.
func (p *proceso) preparar()     { p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func (p *proceso) lanzar() error { return p.cmd.Start() }
func (p *proceso) matar()        { _ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) }
func (p *proceso) soltar()       {}

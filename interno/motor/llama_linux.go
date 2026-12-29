package motor

import (
	"runtime"
	"syscall"
)

type atadura struct{}

func (p *proceso) preparar() {
	// Grupo propio: Ctrl+C en la terminal llega a nuestro programa, que cierra el motor en orden.
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// lanzar arranca desde un hilo del sistema que dura tanto como el motor: Pdeathsig se fija en el
// hilo que lo creó, no en el programa entero, y Go podría terminar ese hilo antes de tiempo.
func (p *proceso) lanzar() error {
	r := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := p.cmd.Start()
		r <- err
		if err == nil {
			<-p.fin
		}
	}()
	return <-r
}

func (p *proceso) matar()  { _ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) }
func (p *proceso) soltar() {}

package motor

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// atadura es un grupo de procesos (Job Object) que Windows cierra al cerrarse nuestro programa.
type atadura struct {
	mu    sync.Mutex
	grupo windows.Handle
}

func (p *proceso) preparar() {
	p.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP | windows.BELOW_NORMAL_PRIORITY_CLASS}
}

func (p *proceso) lanzar() error {
	g, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	l := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	l.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(g, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l))); err != nil {
		windows.CloseHandle(g)
		return err
	}
	if err := p.cmd.Start(); err != nil {
		windows.CloseHandle(g)
		return err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(g, h)
		windows.CloseHandle(h)
	}
	if err != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
		windows.CloseHandle(g)
		return err
	}
	p.atadura.grupo = g
	return nil
}

func (p *proceso) matar() {
	p.atadura.mu.Lock()
	defer p.atadura.mu.Unlock()
	if p.atadura.grupo != 0 {
		_ = windows.TerminateJobObject(p.atadura.grupo, 1)
	}
}

func (p *proceso) soltar() {
	p.atadura.mu.Lock()
	defer p.atadura.mu.Unlock()
	if p.atadura.grupo != 0 {
		windows.CloseHandle(p.atadura.grupo)
		p.atadura.grupo = 0
	}
}

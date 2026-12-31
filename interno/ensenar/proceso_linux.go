package ensenar

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// lanzar arranca el proceso con sus dos canales: por uno pide firmas y por el otro cuenta cómo va. Si este programa muere de golpe, el núcleo
// lo mata; y él, a su vez, hace lo mismo con el motor que abre.
func lanzar(o orden) (*proceso, error) {
	nuestro, suyo, err := pareja("firma")
	if err != nil {
		return nil, err
	}
	lee, escribe, err := pareja("estado")
	if err != nil {
		nuestro.Close()
		suyo.Close()
		return nil, err
	}
	p := &proceso{cmd: exec.Command(o.Python, append([]string{"-u", "-s"}, o.Args...)...), marca: o.Marca, fin: make(chan struct{})}
	p.cmd.Dir, p.cmd.Env, p.cmd.Stdout, p.cmd.Stderr = o.Carpeta, append(o.Entorno[:len(o.Entorno):len(o.Entorno)], o.Marca), o.Salida, o.Salida
	p.cmd.ExtraFiles = []*os.File{suyo, escribe}
	// Grupo propio: Ctrl+C en la terminal llega a nuestro programa, que lo para en orden.
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	arrancado := make(chan error, 1)
	var canales sync.WaitGroup
	go func() {
		// Pdeathsig mira al hilo que lo creó, no al programa entero, y Go podría terminar ese hilo antes de tiempo: se queda con él hasta el final.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := p.cmd.Start()
		suyo.Close()
		escribe.Close()
		arrancado <- err
		if err != nil {
			return
		}
		p.err = p.cmd.Wait()
		p.codigo = codigoDe(p.cmd, p.err)
		// Si ha muerto él solo, puede haber dejado hijos: también se van. Con ellos se cierran los canales.
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		matarMarcados(o.Marca)
		nuestro.Close()
		canales.Wait()
		close(p.fin)
	}()
	if err := <-arrancado; err != nil {
		nuestro.Close()
		lee.Close()
		return nil, err
	}
	go func() {
		// Si deja de entenderse lo que pide, se cierra el canal: él termina con saleSinFirma.
		if atenderFirmas(nuestro, o.Firmante) != nil {
			nuestro.Close()
		}
	}()
	canales.Go(func() {
		defer lee.Close()
		_ = leerSucesos(lee, o.Suceso)
	})
	return p, nil
}

// apartar hace que el proceso ceda el paso a los demás del ordenador y que, si falta memoria, sea el primero que cierre el sistema.
func (p *proceso) apartar() {
	pid := p.cmd.Process.Pid
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10)
	_ = os.WriteFile(filepath.Join("/proc", strconv.Itoa(pid), "oom_score_adj"), []byte("800"), 0)
}

// pareja de sockets unidos: uno se queda aquí y el otro lo hereda el proceso.
func pareja(nombre string) (nuestro, suyo *os.File, err error) {
	par, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(par[0]), nombre), os.NewFile(uintptr(par[1]), nombre+"-hijo"), nil
}

func pedirFin(cmd *exec.Cmd) { _ = cmd.Process.Signal(syscall.SIGTERM) }

// matarTodo mata al proceso, a su grupo y a todo lo que haya abierto, aunque haya puesto grupo propio, como hace el motor.
func matarTodo(cmd *exec.Cmd, marca string) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
	matarMarcados(marca)
}

// matarMarcados mata a todos los que tengan esa variable en su entorno, dos veces por si alguno estaba abriendo otro. También se usa al empezar:
// si la vez anterior este programa murió de golpe, puede haber quedado algo.
func matarMarcados(marca string) {
	if marca == "" {
		return
	}
	for range 2 {
		l, _ := filepath.Glob("/proc/[0-9]*/environ")
		for _, f := range l {
			b, err := os.ReadFile(f) // los de otras personas no se pueden leer: no son nuestros
			if err != nil || !slices.Contains(strings.Split(string(b), "\x00"), marca) {
				continue
			}
			if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(f))); err == nil && pid != os.Getpid() {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}
}

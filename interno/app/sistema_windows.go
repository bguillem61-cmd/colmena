//go:build windows

package app

import (
	"errors"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// cerrojo pone un cerrojo sobre un fichero. ocupado = ya lo tiene otro programa.
func cerrojo(ruta string) (soltar func(), ocupado bool, err error) {
	p, err := windows.UTF16PtrFromString(ruta)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, false, err
	}
	err = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, errors.Is(err, windows.ERROR_LOCK_VIOLATION), err
	}
	return func() { _ = windows.CloseHandle(h) }, false, nil
}

const (
	esContinuo = 0x80000000
	esSistema  = 0x00000001
)

// mantenerDespierto: Windows ata la petición a un hilo, así que hace falta uno propio mientras dure.
func mantenerDespierto(string) (soltar func(), err error) {
	listo, fin := make(chan error, 1), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if r, _, e := procExecState.Call(esContinuo | esSistema); r == 0 {
			listo <- e
			return
		}
		listo <- nil
		<-fin
		procExecState.Call(esContinuo)
	}()
	if err := <-listo; err != nil {
		return nil, err
	}
	return func() { close(fin) }, nil
}

const claveArranque = `Software\Microsoft\Windows\CurrentVersion\Run`

// ponerArranque apunta o borra el programa en la lista de inicio de esta persona (no de todas). datos vacío = la
// carpeta de siempre.
func ponerArranque(si bool, programa, datos string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, claveArranque, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !si {
		if err := k.DeleteValue(IDPrograma); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	if datos != "" {
		datos = " --datos " + syscall.EscapeArg(datos)
	}
	return k.SetStringValue(IDPrograma, `"`+programa+`" app --oculto`+datos)
}

func hayArranque() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, claveArranque, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(IDPrograma)
	return err == nil
}

// deOtraCuenta: Windows no dice de forma sencilla qué cuenta ha abierto una conexión. Las demás cuentas tampoco
// ven con qué dirección se abre el navegador.
func deOtraCuenta(string, string) bool { return false }

func abrirNavegador(url string) error {
	v, _ := windows.UTF16PtrFromString("open")
	u, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, u, nil, nil, windows.SW_SHOWNORMAL)
}

func lanzar(orden string, args ...string) error {
	c := exec.Command(orden, args...)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// SitioLibre en el disco donde está la carpeta, en bytes.
func SitioLibre(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var libre uint64
	if err := windows.GetDiskFreeSpaceEx(p, &libre, nil, nil); err != nil {
		return 0, err
	}
	return int64(libre), nil
}

type memoria struct {
	tamano, carga                       uint32
	total, libre, pag, pagLibre         uint64
	virtual, virtualLibre, virtualExtra uint64
}

// MemoriaTotal en bytes; 0 si no se sabe.
func MemoriaTotal() int64 {
	var m memoria
	m.tamano = uint32(unsafe.Sizeof(m))
	if r, _, _ := procMemoria.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0
	}
	return int64(m.total)
}

package cerrojo

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Tomar pone un cerrojo sobre un fichero. ocupado = ya lo tiene otro programa. Si el programa se cierra de golpe, se suelta solo.
func Tomar(ruta string) (soltar func(), ocupado bool, err error) {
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

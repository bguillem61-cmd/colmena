package descarga

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func espacioLibre(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var libre uint64
	err = windows.GetDiskFreeSpaceEx(p, &libre, nil, nil)
	return libre, err
}

func tamanoDisco(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var todo uint64
	err = windows.GetDiskFreeSpaceEx(p, nil, &todo, nil)
	return todo, err
}

// bloquear reserva el fichero para este programa. Falso si lo tiene otro. Se bloquea un byte muy
// lejano para no estorbar a la lectura y la escritura.
func bloquear(f *os.File) (bool, error) {
	o := windows.Overlapped{OffsetHigh: 1 << 30}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &o)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return false, nil
	}
	return err == nil, err
}

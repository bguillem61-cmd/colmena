package asiento

import "golang.org/x/sys/windows"

func bytesLibres(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var libres uint64
	err = windows.GetDiskFreeSpaceEx(p, &libres, nil, nil)
	return libres, err
}

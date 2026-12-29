package cartera

import "golang.org/x/sys/windows"

func esPantalla(fd uintptr) bool {
	var m uint32
	return windows.GetConsoleMode(windows.Handle(fd), &m) == nil
}

func ocultar(fd uintptr) (func() error, error) {
	var antes uint32
	h := windows.Handle(fd)
	if err := windows.GetConsoleMode(h, &antes); err != nil {
		return nil, err
	}
	m := antes&^windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT
	if err := windows.SetConsoleMode(h, m); err != nil {
		return nil, err
	}
	return func() error { return windows.SetConsoleMode(h, antes) }, nil
}

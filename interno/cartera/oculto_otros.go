//go:build !linux && !darwin && !windows

package cartera

func esPantalla(uintptr) bool { return false }

func ocultar(uintptr) (func() error, error) { return nil, ErrSinPantalla }

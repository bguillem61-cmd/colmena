package motor

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32    = windows.NewLazySystemDLL("kernel32.dll")
	procInfoCPU = kernel32.NewProc("GetLogicalProcessorInformationEx")
	procMemoria = kernel32.NewProc("GlobalMemoryStatusEx")
)

func nucleosFisicos() int {
	const relacionNucleo = 0 // RelationProcessorCore
	var n uint32
	procInfoCPU.Call(relacionNucleo, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 || n > 1<<20 {
		return 0
	}
	b := make([]byte, n)
	if r, _, _ := procInfoCPU.Call(relacionNucleo, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return 0
	}
	// Cada registro empieza por: tipo (4 bytes) y tamaño (4 bytes). Hay uno por núcleo.
	c := 0
	for i := uint32(0); i+8 <= n; {
		t := *(*uint32)(unsafe.Pointer(&b[i+4]))
		if t < 8 {
			break
		}
		c++
		i += t
	}
	return c
}

type estadoMemoria struct {
	longitud, carga                                           uint32
	total, libre, totalPag, librePag, totalVirt, libreVirt, x uint64
}

func memoria() (total, libre uint64) {
	e := estadoMemoria{}
	e.longitud = uint32(unsafe.Sizeof(e))
	if r, _, _ := procMemoria.Call(uintptr(unsafe.Pointer(&e))); r == 0 {
		return 0, 0
	}
	return e.total, e.libre
}

package motor

import "golang.org/x/sys/unix"

func nucleosFisicos() int {
	// En los Mac con chip de Apple cuentan los núcleos rápidos: los lentos frenan a los demás.
	if n, err := unix.SysctlUint32("hw.perflevel0.physicalcpu"); err == nil && n > 0 {
		return int(n)
	}
	n, _ := unix.SysctlUint32("hw.physicalcpu")
	return int(n)
}

func memoria() (total, libre uint64) {
	total, _ = unix.SysctlUint64("hw.memsize")
	return total, 0
}

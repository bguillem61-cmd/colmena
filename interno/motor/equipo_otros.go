//go:build !linux && !darwin && !windows

package motor

func nucleosFisicos() int            { return 0 }
func memoria() (total, libre uint64) { return 0, 0 }

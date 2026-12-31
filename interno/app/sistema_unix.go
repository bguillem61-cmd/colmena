//go:build !windows

package app

import (
	"time"

	"golang.org/x/sys/unix"
)

// SitioLibre en el disco donde está la carpeta, en bytes.
func SitioLibre(dir string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

func ahoraMenos(t time.Time) time.Duration { return max(0, time.Since(t)) }

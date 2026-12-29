package motor

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func leeLinea(ruta string) string {
	b, _ := os.ReadFile(ruta)
	return strings.TrimSpace(string(b))
}

func nucleosFisicos() int {
	vistos := map[string]bool{}
	l, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/topology/core_id")
	for _, r := range l {
		d := filepath.Dir(r)
		vistos[leeLinea(filepath.Join(d, "physical_package_id"))+"/"+leeLinea(filepath.Join(d, "die_id"))+"/"+leeLinea(r)] = true
	}
	n := len(vistos)
	// Límite de un contenedor: "200000 100000" son dos procesadores.
	if p := strings.Fields(leeLinea("/sys/fs/cgroup/cpu.max")); len(p) == 2 {
		q, e1 := strconv.ParseFloat(p[0], 64)
		t, e2 := strconv.ParseFloat(p[1], 64)
		if e1 == nil && e2 == nil && t > 0 && q/t >= 1 {
			n = min(n, int(q/t))
		}
	}
	return n
}

func memoria() (total, libre uint64) {
	for _, l := range strings.Split(leeLinea("/proc/meminfo"), "\n") {
		c := strings.Fields(l)
		if len(c) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(c[1], 10, 64)
		switch c[0] {
		case "MemTotal:":
			total = v << 10
		case "MemAvailable:":
			libre = v << 10
		}
	}
	if v, err := strconv.ParseUint(leeLinea("/sys/fs/cgroup/memory.max"), 10, 64); err == nil && v < total {
		total = v
		libre = min(libre, v)
	}
	return total, libre
}

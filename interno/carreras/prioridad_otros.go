//go:build !unix

package carreras

import "os/exec"

func bajarPrioridad(*exec.Cmd) {}

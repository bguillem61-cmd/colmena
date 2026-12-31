//go:build !linux

package ensenar

import (
	"errors"
	"os/exec"
)

// En Windows y en Mac todavía no se enseña: Puede lo dice antes de llegar aquí.
func lanzar(orden) (*proceso, error) {
	return nil, errors.New("en este sistema todavía no se puede enseñar")
}

func (p *proceso) apartar() {}

func pedirFin(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func matarTodo(cmd *exec.Cmd, _ string) { _ = cmd.Process.Kill() }

func matarMarcados(string) {}

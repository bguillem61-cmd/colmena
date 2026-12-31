//go:build !linux

package ensenar

import "os/exec"

// En Windows y en Mac todavía no se enseña: Puede lo dice antes de llegar aquí. Insistir no lo arregla, así que quien lo intente no se queda esperando.
func lanzar(orden) (*proceso, error) {
	return nil, &Averia{Texto: "Enseñar y poner una mesa todavía es solo para ordenadores con Linux.", Fija: true}
}

func (p *proceso) apartar() {}

func pedirFin(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func matarTodo(cmd *exec.Cmd, _ string) { _ = cmd.Process.Kill() }

func matarMarcados(string) {}

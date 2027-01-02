package libro

import "github.com/ethereum/go-ethereum/common"

// LoQueEnseno es lo que enseñó cada cuenta en esa semana, en milésimas de ficha, si se pagó por enseñar y tuvo nota: lo mismo que cuenta para la historia de enseñar. De ahí salen los nueve puestos de otra red (cmd/red, sorteo.go).
func (r *Resumen) LoQueEnseno() map[common.Address]int64 {
	if _, si := r.daHistoria(); !si {
		return nil
	}
	return loMayor(r.enseno())
}

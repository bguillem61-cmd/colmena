package libro

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"colmena/interno/azar"
	"colmena/interno/tipos"
)

// El orden de los nueve puestos en una semana: con varias carreras vale la del que va antes (asiento.elegirA), y por él saben los servidores a quién le toca abrirla. Sale de una ronda pública de cuando empieza a valer abrir
// para esa semana, así que nadie lo conoce antes ni lo elige. Va por puesto y no por cuenta: una cuenta nueva no da otro número.

// CortesiaCarreras son los segundos de antes de una semana en los que lo que se abre ya es de ella (ensenar.Semana).
func (r *Reglas) CortesiaCarreras() int64 { return min((r.FinEpoca(0)-r.InicioEpoca(0))/20, 3*3600) }

// RondaDelOrden es la de azar público de la que sale el orden de una semana.
func (r *Reglas) RondaDelOrden(e uint32) uint64 {
	return azar.Ronda(r.InicioEpoca(e) - r.CortesiaCarreras())
}

// OrdenDeLaSemana da en qué sitio va cada puesto, contando los dos desde 0.
func OrdenDeLaSemana(azar [32]byte) (sitio [tipos.NumPuestos]int) {
	var l [tipos.NumPuestos]int
	var suerte [tipos.NumPuestos][32]byte
	for i := range l {
		l[i], suerte[i] = i, sha256.Sum256(fmt.Appendf(nil, "rv1/carreras/semana\n%x\n%d", azar, i))
	}
	slices.SortFunc(l[:], func(a, b int) int { return slices.Compare(suerte[a][:], suerte[b][:]) })
	for n, i := range l {
		sitio[i] = n
	}
	return sitio
}

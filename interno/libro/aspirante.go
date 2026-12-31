package libro

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"

	"github.com/ethereum/go-ethereum/common"
)

// DeAspirante es lo que se enseñó a la aspirante que cobra una semana, ya comprobado (interno/asiento). Se paga solo lo que ha mejorado con lo que se le enseñó, y solo si supera a la IA de la red. nil: esa
// semana no cobra ninguna.
type DeAspirante struct {
	Aspirante, Carrera, Ultimo, Nota string
	Mejora                           int64                    // lo que se paga de su nota, en milésimas de punto
	Unidades                         map[common.Address]int64 // por cuenta
	// Semana es la última, siete o más antes, en la que alguien cobró por enseñar a la IA de la red, y Antes, lo que enseñó en ella cada cuenta. Cuentas nuevas se hacen las que se quieran, y trabajo se
	// puede inventar: quien no ha enseñado antes a la IA de la red no añade nada a lo que se crea, aunque cobre su parte.
	Semana uint32
	Antes  map[common.Address]int64
}

// PagoAspirante es lo que sale: va en el resumen, en la línea «a», y solo si se crea algo.
type PagoAspirante struct {
	Aspirante, Carrera, Ultimo, Nota string
	Mejora                           int64
	T                                int64 // unidades de todos
	Semana                           uint32
	R                                int64    // lo que enseñaron en esa semana las cuentas de su carrera
	U                                *big.Int // monedas que se crean, en unidades de 20 wei
	Cuentas                          []Ensena // por orden de dirección: las líneas «x»
}

// MejoraQueCobra es lo que se paga de la nota de una aspirante, en milésimas de punto: lo que ha mejorado con lo que se le ha enseñado aquí, sin lo que ya dijeron sus notas anteriores, y solo por lo que
// supera a la siguiente. Así copiar lo de otra no da nada a ninguna.
func MejoraQueCobra(mejora, supera, siguiente int64) int64 {
	return min(max(min(mejora, supera-siguiente), 0), MaxMejora)
}

// PorAspirante es cuánto se crea por enseñar a una aspirante: sin mejora, nada, y con diez puntos, tres cuartas partes de lo que toca, porque la otra es por enseñar a la IA de la red. Cuentan las unidades que
// caben en r, y entre las dos no se pasa del presupuesto: ue es lo que ya se crea por la de la red.
func PorAspirante(presupuesto, ue *big.Int, t, r, meta, mejora int64) *big.Int {
	u := new(big.Int).Mul(presupuesto, big.NewInt(min(t, r)))
	u.Mul(u, big.NewInt(3*min(max(mejora, 0), MaxMejora)))
	u.Quo(u, new(big.Int).Mul(big.NewInt(40_000), big.NewInt(meta)))
	if queda := new(big.Int).Sub(presupuesto, ue); u.Cmp(queda) > 0 {
		return queda
	}
	return u
}

// aspirante hace las cuentas de la que cobra. nil si no se crea nada.
func (r *Reglas) aspirante(presupuesto *big.Int, red *Ensenado, en *Ensenanza) *PagoAspirante {
	if en == nil || en.Aspirante == nil || red == nil {
		return nil
	}
	x := en.Aspirante
	k := &PagoAspirante{Aspirante: x.Aspirante, Carrera: x.Carrera, Ultimo: x.Ultimo, Nota: x.Nota, Mejora: min(max(x.Mejora, 0), MaxMejora), Semana: x.Semana}
	k.Cuentas, k.T = porCuentas(x.Unidades)
	for _, y := range k.Cuentas {
		k.R += max(x.Antes[y.Cuenta], 0)
	}
	if len(k.Cuentas) < r.MinCuentas() {
		return nil
	}
	if k.U = PorAspirante(presupuesto, red.U, k.T, k.R, r.Red.Perfil.Ensenar.Meta, k.Mejora); k.U.Sign() <= 0 {
		return nil
	}
	return k
}

// Cobra dice si, con lo que se puede crear esa semana, se crearía algo por la aspirante.
func (r *Reglas) Cobra(presupuesto *big.Int, en *Ensenanza) bool {
	ensenar, _ := r.partir(presupuesto)
	return r.aspirante(ensenar, r.ensenado(ensenar, en), en) != nil
}

// porCuentas ordena por dirección las cuentas que han enseñado algo, y suma lo de todas.
func porCuentas(unidades map[common.Address]int64) (l []Ensena, t int64) {
	var ds []common.Address
	for d, n := range unidades {
		if n > 0 {
			ds, t = append(ds, d), t+n
		}
	}
	ordenarDirs(ds)
	for _, d := range ds {
		l = append(l, Ensena{d, unidades[d]})
	}
	return l, t
}

// vale mira que lo que se dice de una aspirante se pueda escribir en unas cuentas.
func (x *DeAspirante) vale(e uint32) error {
	for _, s := range []string{x.Aspirante, x.Carrera, x.Ultimo, x.Nota} {
		if !EsID(s) {
			return errors.New("lo que se enseñó a una aspirante no dice bien a cuál, en qué carrera o con qué nota")
		}
	}
	if uint64(x.Semana)+EpocasHistoria > uint64(e) {
		return fmt.Errorf("la época %d no puede decidir quién enseñaba antes de la %d", x.Semana, e)
	}
	return nil
}

// leerAspirante interpreta una línea «a», ya partida. nil si no tiene la forma acordada.
func leerAspirante(c []string, e uint32) *PagoAspirante {
	if len(c) != 10 {
		return nil
	}
	x := &PagoAspirante{Aspirante: c[1], Carrera: c[2], Ultimo: c[3], Nota: c[4]}
	for _, s := range c[1:5] {
		if !EsID(s) {
			return nil
		}
	}
	var ok bool
	for i, a := range []*int64{&x.Mejora, &x.T, nil, &x.R} {
		if n, bien := entero(c[5+i]); !bien || !n.IsInt64() {
			return nil
		} else if a != nil {
			if *a = n.Int64(); *a == 0 { // con cualquiera de los tres a cero no se crea nada, y entonces no hay línea
				return nil
			}
		}
	}
	w, err := strconv.ParseUint(c[7], 10, 32)
	if x.U, ok = entero(c[9]); !ok || x.U.Sign() == 0 || x.Mejora > MaxMejora || err != nil || w+EpocasHistoria > uint64(e) {
		return nil
	}
	x.Semana = uint32(w)
	return x
}

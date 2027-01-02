package libro

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// Ensenanza es lo que se enseñó al modelo en una semana, ya comprobado (interno/premios): qué carrera se paga, hasta qué apunte de su cadena, con
// qué nota y cuántas fichas que enseñan tiene cada cuenta. nil: no hubo ninguna que pagar, o faltan sus registros.
type Ensenanza struct {
	Carrera  string                   // sha256 de sus ajustes; vacío si no hay ninguna que pagar de la IA de la red
	Ultimo   string                   // sha256 del último apunte que entra
	Nota     string                   // sha256 de la nota aprobada; vacío si no la hay
	Puesto   int                      // de cuál de los nueve es la semana, de 1 a 9: el que ocupaba entonces quien cerró su primer paso. 0 = de ninguno: no lo ocupaba, o después la tomó otra mesa con los votos de casi nadie
	Mejora   int64                    // lo que mejoró según esa nota, en milésimas de punto; sin nota, 0
	Unidades map[common.Address]int64 // por cuenta

	Aspirantes []DeAspirante // las que superan a la IA de la red, según su nota de esa semana: cobra una como mucho
	Antes      *Ensenaban    // quién enseñaba ya; nil = nadie, y entonces no cobra ninguna aspirante
}

// Ensenado es lo que sale: va en el resumen, en la línea «n».
type Ensenado struct {
	Carrera, Ultimo, Nota string // vacíos si no hay
	Puesto                int    // de cuál de los nueve puestos es la semana, de 1 a 9; 0 = de ninguno. De cada uno cuenta para la historia la última suya; las de ninguno, no (HistoriaDeEnsenar)
	Mejora                int64
	T                     int64    // unidades de todos
	U                     *big.Int // monedas que se crean por enseñar, en unidades de 20 wei
	Cuentas               []Ensena // por orden de dirección
}

// Ensena es una línea «e», o una «x», que es lo mismo para una aspirante.
type Ensena struct {
	Cuenta   common.Address
	Unidades int64
}

// MaxMejora es la mejora, en milésimas de punto, con la que se crea todo: diez puntos.
const MaxMejora = 10_000

// PorEnsenar es cuánto se crea por t unidades: la cuarta parte de lo que toca si el modelo no mejora, y todo con diez puntos o más.
func PorEnsenar(presupuesto *big.Int, t, meta, mejora int64) *big.Int {
	u := new(big.Int).Mul(presupuesto, big.NewInt(min(t, meta)))
	u.Mul(u, big.NewInt(10_000+3*min(max(mejora, 0), MaxMejora)))
	return u.Quo(u, new(big.Int).Mul(big.NewInt(40_000), big.NewInt(meta)))
}

// partir divide lo que se puede crear en una semana: lo de enseñar y lo demás.
func (r *Reglas) partir(l *big.Int) (ensenar, resto *big.Int) {
	ensenar = new(big.Int).Mul(l, big.NewInt(r.Red.Perfil.Ensenar.Parte))
	ensenar.Quo(ensenar, big.NewInt(1000))
	return ensenar, new(big.Int).Sub(l, ensenar)
}

// PuntosAntes saca de lo que se creó en una época con cuántos puntos se contó para la anterior. Es para cuando esas cuentas ya no las tiene nadie: es lo único que falta para rehacer estas, y k son estas con 0 puntos en la
// anterior. creado va en unidades de 20 wei. Da 0 si no cambiaría nada, o si no se puede saber porque por contestar no cobró nadie.
func (r *Reglas) PuntosAntes(k *Cuentas, creado *big.Int) int64 {
	if creado == nil || k.Nodos < r.MinCuentas() {
		return 0
	}
	u := new(big.Int).Set(creado)
	if k.Ensenado != nil {
		u.Sub(u, k.Ensenado.U)
	}
	if k.Aspirante != nil {
		u.Sub(u, k.Aspirante.U)
	}
	if u.Sign() <= 0 {
		return 0
	}
	_, resto := r.partir(k.Presupuesto)
	d := new(big.Int).Mul(resto, big.NewInt(k.Puntos))
	if d.Quo(d, u); !d.IsInt64() || d.Int64() <= k.Divisor {
		return 0
	}
	return d.Int64()
}

// ensenado hace las cuentas de la parte de enseñar. nil si en esta red no la hay.
func (r *Reglas) ensenado(presupuesto *big.Int, x *Ensenanza) *Ensenado {
	p := r.Red.Perfil.Ensenar
	if p.Parte == 0 {
		return nil
	}
	k := &Ensenado{U: new(big.Int)}
	if x == nil || x.Carrera == "" {
		return k
	}
	if k.Carrera, k.Ultimo, k.Nota, k.Puesto = x.Carrera, x.Ultimo, x.Nota, x.Puesto; x.Nota != "" {
		k.Mejora = min(max(x.Mejora, 0), MaxMejora)
	}
	k.Cuentas, k.T = porCuentas(x.Unidades)
	if len(k.Cuentas) >= r.MinCuentas() { // como en lo demás: con menos cuentas no cobra nadie
		k.U = PorEnsenar(presupuesto, k.T, p.Meta, k.Mejora)
	}
	return k
}

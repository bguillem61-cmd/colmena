package libro

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"

	"github.com/ethereum/go-ethereum/common"
)

// DeAspirante es lo que se enseñó esa semana a una aspirante que supera a la IA de la red. Cuenta lo que hay hasta el apunte que se examinó: hasta ahí lo tienen todos los puestos, y a todos les sale lo
// mismo.
type DeAspirante struct {
	Aspirante, Carrera, Ultimo, Nota string
	Mejora, Supera                   int64 // las de su nota, en milésimas de punto. La mejora, sin lo que ya dijeron sus notas anteriores
	Respaldo                         int64 // el que dice su nota; se usa solo si no se saben sus unidades
	// Unidades por cuenta, ya comprobadas (interno/asiento). nil: no se han mirado. Solo hacen falta las de la que cobra: para saber cuál es basta con las notas, que las firmaron seis puestos. Así, quien
	// esconda los registros de la suya no deja sin cobrar a otra.
	Unidades map[common.Address]int64
}

// SemanasDeHistoria son las semanas pagadas de las que sale la historia de enseñar.
const SemanasDeHistoria = 8

// Ensenaban es cuánto enseñaba ya cada cuenta. Cuentas nuevas se hacen las que se quieran, y trabajo se puede inventar: por enseñar a una aspirante solo cobra quien ya enseñaba, y como mucho por lo que enseñaba. Es la media de varias
// semanas: con una sola, quien faltara justo esa se quedaría sin nada; y con la mejor de ellas, juntar en una el trabajo de ocho daría ocho veces más peso que repartirlo.
type Ensenaban struct {
	Semana  uint32 // la más nueva de las que cuentan
	Semanas int    // cuántas cuentan
	De      map[common.Address]int64
	// Ya son los puntos por encima de la IA de la red que ya se han pagado, en milésimas (YaPagado), antes de contar lo que ha mejorado ella esta semana.
	Ya int64
}

// HistoriaDeEnsenar es la media de cada cuenta, hacia abajo, en las últimas ocho semanas con nota, siete o más antes que e, en las que alguien cobró por enseñar; si hay menos, en las que haya. pagadas da las cuentas de una semana, o nil si no se pagó
// nada. Si de una pagada no las tiene nadie, no se sabe: ni se inventa ni vale cero. nil: nadie enseñaba.
func HistoriaDeEnsenar(e uint32, pagadas func(w uint32) (*Resumen, error)) (*Ensenaban, error) {
	h := &Ensenaban{De: map[common.Address]int64{}}
	for w := int64(e) - EpocasHistoria; w >= 0 && h.Semanas < SemanasDeHistoria; w-- {
		r, err := pagadas(uint32(w))
		if err != nil {
			return nil, fmt.Errorf("no consigo las cuentas de la época %d, para saber quién enseñaba: %w", w, err)
		}
		l := r.enseno()
		if l == nil {
			continue
		}
		if h.Semanas++; h.Semanas == 1 {
			h.Semana = uint32(w)
		}
		for d, n := range l {
			h.De[d] += n
		}
	}
	if h.Semanas == 0 {
		return nil, nil
	}
	for d, n := range h.De {
		if h.De[d] = n / int64(h.Semanas); h.De[d] == 0 {
			delete(h.De, d)
		}
	}
	return h, nil
}

// enseno es lo que cuenta de una semana ya pagada para la historia de enseñar: de cada cuenta, lo que enseñó a la IA de la red o lo que puso por la aspirante que cobró, lo mayor de las dos cosas. No se suman: lo segundo lo escribe quien
// lleva esa carrera, que puede ponerle a una cuenta suya toda la historia que tenga, y sumándolo crecería cada vez. Así, enseñar a una aspirante conserva la historia, y solo la aumenta enseñar a la IA de la red. nil: esa semana no cuenta.
// Si se pagó por enseñar a la IA de la red y la semana no tuvo nota, no cuenta nada de ella. Sin nota se paga la cuarta parte a la que más trabajo dice, y nadie ha mirado si enseñó algo: un puesto se la puede inventar entera. Que se lleve esas monedas no le da peso después
// para examinar, para decir a qué carrera va cada uno, ni en el sorteo de los puestos de otra red.
func (r *Resumen) enseno() (l map[common.Address]int64) {
	if r == nil {
		return nil
	}
	poner := func(cuentas []Ensena) {
		if l == nil {
			l = map[common.Address]int64{}
		}
		for _, y := range cuentas {
			l[y.Cuenta] = max(l[y.Cuenta], y.Unidades)
		}
	}
	if r.Ensenado != nil && r.Ensenado.U.Sign() > 0 {
		if r.Ensenado.Nota == "" { // ni lo de una aspirante que cobrara: si contara solo eso, quien enseña a la de la red perdería su peso sin haberlo dejado
			return nil
		}
		poner(r.Ensenado.Cuentas)
	}
	if r.Aspirante != nil {
		poner(r.Aspirante.Cuentas)
	}
	return l
}

// YaPagado dice cuántos puntos por encima de la IA de la red se han pagado ya después de cerrar otra semana, si antes eran ya. Empiezan en cero con cada IA de la red. Lo que mejora ella acerca a todas, y se
// descuenta. Con esto no se pagan más puntos de los que hay, se llame como se llame la aspirante: lo que aprende una se puede presentar con otro nombre, y sus notas empiezan de cero. r es nil si no se pagó nada.
func YaPagado(ya int64, r *Resumen) int64 {
	if r != nil && r.Ensenado != nil {
		ya = max(ya-r.Ensenado.Mejora, 0)
	}
	if r != nil && r.Aspirante != nil {
		ya += r.Aspirante.Mejora
	}
	return ya
}

// Respaldo es lo que ha hecho cada cuenta en la carrera de una aspirante, y como mucho lo que le enseñó entonces a la IA de la red. Es lo único que se paga: quien abre la carrera puede inflar lo de cuentas
// suyas, y si no, se llevaría lo que ganan los demás.
func (h *Ensenaban) Respaldo(unidades map[common.Address]int64) map[common.Address]int64 {
	l := map[common.Address]int64{}
	if h != nil {
		for d, u := range unidades {
			if n := min(u, h.De[d]); n > 0 {
				l[d] = n
			}
		}
	}
	return l
}

// Suma del respaldo de todas.
func (h *Ensenaban) Suma(unidades map[common.Address]int64) (n int64) {
	for _, x := range h.Respaldo(unidades) {
		n += x
	}
	return n
}

// PagoAspirante es lo que sale: va en el resumen, en la línea «a», y solo si se crea algo.
type PagoAspirante struct {
	Aspirante, Carrera, Ultimo, Nota string
	Mejora                           int64
	T                                int64    // unidades de todos, también de quien no cobra
	Semana                           uint32   // con Semanas, de cuáles sale quién enseñaba ya: la más nueva
	Semanas                          int      // y cuántas
	R                                int64    // su respaldo: lo que se paga
	U                                *big.Int // monedas que se crean, en unidades de 20 wei
	Cuentas                          []Ensena // quiénes cobran, con su respaldo, por orden de dirección: las líneas «x»
}

// PorAspirante es cuánto se crea por enseñar a una aspirante: sin mejora, nada, y con diez puntos, tres cuartas partes de lo que toca, porque la otra es por enseñar a la IA de la red. De lo que se le ha
// enseñado cuenta su respaldo, y entre las dos no se pasa del presupuesto: ue es lo que ya se crea por la de la red.
func PorAspirante(presupuesto, ue *big.Int, respaldo, meta, mejora int64) *big.Int {
	u := new(big.Int).Mul(presupuesto, big.NewInt(respaldo))
	u.Mul(u, big.NewInt(3*min(max(mejora, 0), MaxMejora)))
	u.Quo(u, new(big.Int).Mul(big.NewInt(40_000), big.NewInt(meta)))
	if queda := new(big.Int).Sub(presupuesto, ue); u.Cmp(queda) > 0 {
		return queda
	}
	return u
}

// cobra dice qué aspirante cobra, que es la que más saca, y qué. nil: ninguna. mirar es el sitio de una de la que hacen falta las unidades para saberlo, o -1.
//
// De cada una se paga lo que ha mejorado con lo que se le ha enseñado aquí, y solo por lo que supera a las que tienen al menos su respaldo y a lo que ya se ha pagado (YaPagado). Lo que aprende una es público: así, quien lo copia en otra no
// cobra por ello, y tampoco se lo quita a la primera, aunque a la copia le salga una nota algo mejor.
func (r *Reglas) cobra(presupuesto *big.Int, red *Ensenado, en *Ensenanza) (k *PagoAspirante, mirar int) {
	if en == nil || en.Antes == nil || red == nil {
		return nil, -1
	}
	respaldo := func(x DeAspirante) int64 {
		if x.Unidades == nil {
			return x.Respaldo
		}
		return en.Antes.Suma(x.Unidades)
	}
	mirar = -1
	for i, x := range en.Aspirantes {
		y := &PagoAspirante{Aspirante: x.Aspirante, Carrera: x.Carrera, Ultimo: x.Ultimo, Nota: x.Nota, Semana: en.Antes.Semana, Semanas: en.Antes.Semanas, R: respaldo(x)}
		todas, t := porCuentas(x.Unidades)
		if y.T = t; x.Unidades != nil && len(todas) < r.MinCuentas() {
			continue
		}
		y.Cuentas, _ = porCuentas(en.Antes.Respaldo(x.Unidades))
		otra := max(en.Antes.Ya-red.Mejora, 0)
		for _, z := range en.Aspirantes {
			if z.Aspirante != x.Aspirante && respaldo(z) >= y.R {
				otra = max(otra, z.Supera)
			}
		}
		y.Mejora = min(max(min(x.Mejora, x.Supera-otra), 0), MaxMejora)
		y.U = PorAspirante(presupuesto, red.U, y.R, r.Red.Perfil.Ensenar.Meta, y.Mejora)
		if y.U.Sign() > 0 && (k == nil || y.U.Cmp(k.U) > 0 || y.U.Cmp(k.U) == 0 && y.Aspirante < k.Aspirante) {
			if k, mirar = y, -1; x.Unidades == nil {
				mirar = i
			}
		}
	}
	return k, mirar
}

// Cobra dice qué aspirante cobraría con lo que se puede crear esa semana. mirar: ver cobra.
func (r *Reglas) Cobra(presupuesto *big.Int, en *Ensenanza) (k *PagoAspirante, mirar int) {
	ensenar, _ := r.partir(presupuesto)
	return r.cobra(ensenar, r.ensenado(ensenar, en), en)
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

// valen mira que lo que se dice de las aspirantes se pueda escribir en unas cuentas.
func (en *Ensenanza) valen(e uint32) error {
	vistas := map[string]bool{}
	for _, x := range en.Aspirantes {
		for _, s := range []string{x.Aspirante, x.Carrera, x.Ultimo, x.Nota} {
			if !EsID(s) {
				return errors.New("lo que se enseñó a una aspirante no dice bien a cuál, en qué carrera o con qué nota")
			}
		}
		if vistas[x.Aspirante] {
			return fmt.Errorf("la aspirante %.12s… está dos veces", x.Aspirante)
		}
		vistas[x.Aspirante] = true
	}
	if h := en.Antes; h != nil && !historiaVale(h.Semana, h.Semanas, e) {
		return fmt.Errorf("la época %d, con %d en total, no puede decidir quién enseñaba antes de la %d", h.Semana, h.Semanas, e)
	}
	return nil
}

// historiaVale mira que la historia de enseñar de una época pueda salir de esas semanas: la más nueva y cuántas son.
func historiaVale(nueva uint32, cuantas int, e uint32) bool {
	return uint64(nueva)+EpocasHistoria <= uint64(e) && 1 <= cuantas && cuantas <= SemanasDeHistoria && uint64(cuantas) <= uint64(nueva)+1
}

// leerAspirante interpreta una línea «a», ya partida. nil si no tiene la forma acordada.
func leerAspirante(c []string, e uint32) *PagoAspirante {
	if len(c) != 11 {
		return nil
	}
	x := &PagoAspirante{Aspirante: c[1], Carrera: c[2], Ultimo: c[3], Nota: c[4]}
	for _, s := range c[1:5] {
		if !EsID(s) {
			return nil
		}
	}
	var ok bool
	var cuantas int64
	for i, a := range []*int64{&x.Mejora, &x.T, nil, &cuantas, &x.R} {
		if n, bien := entero(c[5+i]); !bien || !n.IsInt64() {
			return nil
		} else if a != nil {
			if *a = n.Int64(); *a == 0 { // con cualquiera de ellos a cero no se crea nada, y entonces no hay línea
				return nil
			}
		}
	}
	w, err := strconv.ParseUint(c[7], 10, 32)
	x.Semana, x.Semanas = uint32(w), int(min(cuantas, SemanasDeHistoria+1))
	if x.U, ok = entero(c[10]); !ok || x.U.Sign() == 0 || x.Mejora > MaxMejora || x.R > x.T || err != nil || !historiaVale(x.Semana, x.Semanas, e) {
		return nil
	}
	return x
}

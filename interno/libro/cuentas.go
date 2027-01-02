package libro

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"

	"colmena/interno/merkle"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Cerrado es un objeto final y la hora a la que se hizo final (MsFinal).
type Cerrado struct {
	O  *Objeto
	Ms int64
}

// ErrSinAzar: sin el azar público de esa ronda no se pueden hacer las cuentas. Nunca se sustituye por otro.
type ErrSinAzar struct{ Ronda uint64 }

func (e ErrSinAzar) Error() string {
	return fmt.Sprintf("falta el azar público de la ronda %d", e.Ronda)
}

// Entrada es todo lo que decide las cuentas de una época.
type Entrada struct {
	Epoca       uint32
	Finales     []Cerrado                            // en cualquier orden; lo que no es de la época no cuenta
	Azar        func(ronda uint64) ([32]byte, bool)  // azar público ya comprobado
	Referencia  *Referencia                          // de dónde sale quién repasa; nil = aún no hay ninguna época pagada 7 antes
	UAnterior   int64                                // puntos con los que se pagó la época anterior (Resumen.Puntos); 0 si no pagó a nadie
	Presupuesto *big.Int                             // Moneda.presupuesto(epoca), leído en la cadena
	Abierta     bool                                 // Moneda.abiertaEn(FinEpoca(epoca)): si no, lo gastado se destruye entero
	Credito     func(cuenta common.Address) *big.Int // lo recargado menos lo usado en épocas anteriores; nil = nadie tiene
	Cargado     func(cuenta common.Address) *big.Int // lo recargado, según la propuesta: sale en la línea «c» del resumen
	Ensenanza   *Ensenanza                           // lo que se enseñó al modelo, según la propuesta; nil = nada que pagar
}

// Fila explica qué pasó con un recibo o un repaso final.
type Fila struct {
	ID         string
	Tipo       string
	Nodo       common.Address
	Cuenta     common.Address
	SinCuenta  bool // no había alta: en el resumen sale "-"
	Turno      uint64
	Puntos     int64 // los que cobra
	Tareas     int
	PorQueCero string // motivo si no cobra
}

// Usado es lo que gastó una cuenta en preguntas durante la época y lo que tenía recargado según las cuentas.
type Usado struct {
	Cuenta  common.Address
	Uso     *big.Int
	Cargado *big.Int
}

// Pago de una cuenta, con los puntos de los que sale.
type Pago struct {
	Cuenta common.Address
	Puntos int64
	Nuevas *big.Int
	Uso    *big.Int
}

// Cuentas de una época. Resumen son los bytes exactos cuyo sha256 firma el informe.
type Cuentas struct {
	Epoca       uint32
	Puntos      int64          // U: puntos de todos
	Divisor     int64          // D
	Presupuesto *big.Int       // L
	Unidades    *big.Int       // u, en unidades de 20 wei; 0 solo si ya no queda nada por crear
	Uso         *big.Int       // gastado en preguntas
	Quema       *big.Int       // parte del uso que se destruye
	Ensenado    *Ensenado      // la parte de enseñar, que ya va dentro de Unidades y de los pagos; nil si en esta red no la hay
	Aspirante   *PagoAspirante // y la de enseñar a una aspirante; nil si no cobra ninguna
	Nodos       int            // cuentas distintas con puntos
	Comprobado  *int           // de cada 100 puntos que se podían cobrar, cuántos son de trabajos que alguien repitió; nil si no había ninguno
	Motivo      string         // por qué no se paga a nadie; vacío si alguien cobra
	Resumen     []byte
	Datos       [32]byte
	Raiz        [32]byte
	Pagos       []Pago  // por orden de dirección
	Filas       []Fila  // recibos y repasos, por orden de id
	Usados      []Usado // todas las cuentas con vales, por orden de dirección
	Arbol       *merkle.Arbol
}

// HayInforme dice si hay algo que publicar. También lo hay si no se paga a nadie: el informe mínimo, que cierra la época.
func (c *Cuentas) HayInforme() bool { return c.Unidades.Sign() > 0 }

// Valido dice por qué un recibo final no vale en su turno, o "" si vale. alta es la que vale para su
// nodo en ese turno (nil si no hay).
func (r *Reglas) Valido(o *Objeto, alta *Objeto, az [32]byte) string {
	if m := r.Defecto(o); m != "" {
		return m
	}
	if alta == nil {
		return "el ordenador no estaba de alta en ese turno"
	}
	if alta.Alta.Huecos == 0 {
		return "el ordenador estaba de baja en ese turno"
	}
	if len(o.Recibo.Tareas) > alta.Alta.Huecos {
		return "trae más tareas de las que anunció el ordenador"
	}
	if !r.TocabaHacer(o, az) {
		return "no hizo el ejercicio que tocaba"
	}
	return ""
}

// TocabaHacer dice si los ejercicios de un recibo sin defectos son los que le salieron en el sorteo. az es el azar de RondaTareas.
func (r *Reglas) TocabaHacer(o *Objeto, az [32]byte) bool {
	w := r.Trabajo(o.Turno, o.Recibo.Campana)
	if w == nil {
		return false
	}
	for j, t := range o.Recibo.Tareas {
		if _, id := w.Ejercicio(r.Liquidador, o.Turno, az, o.Quien, j); id != t.E {
			return false
		}
	}
	return true
}

// separados: los finales de la época, por tipo, en orden de id y sin repetir.
type separados struct {
	recibos, dictamenes, arbitrajes, vales []Cerrado
	altas                                  *Altas
}

func (r *Reglas) separar(e uint32, finales []Cerrado) separados {
	f := append([]Cerrado(nil), finales...)
	sort.Slice(f, func(i, j int) bool { return f[i].O.ID < f[j].O.ID || f[i].O.ID == f[j].O.ID && f[i].Ms < f[j].Ms })
	s := separados{altas: NuevasAltas()}
	ultimo := ""
	for _, c := range f {
		if c.O.ID == ultimo {
			continue
		}
		ultimo = c.O.ID
		if c.O.Tipo == tipos.TNodo {
			s.altas.Poner(c.O)
			continue
		}
		if k, ok := r.EpocaDe(c.O); !ok || k != e {
			continue
		}
		switch c.O.Tipo {
		case tipos.TRecibo:
			s.recibos = append(s.recibos, c)
		case tipos.TDictamen:
			s.dictamenes = append(s.dictamenes, c)
		case tipos.TArbitraje:
			s.arbitrajes = append(s.arbitrajes, c)
		case tipos.TVale:
			s.vales = append(s.vales, c)
		}
	}
	return s
}

// Lista devuelve los ids que debe contener la propuesta de una época, en orden ascendente.
func (r *Reglas) Lista(e uint32, finales []Cerrado) []string {
	s := r.separar(e, finales)
	var ids []string
	for _, g := range [][]Cerrado{s.recibos, s.dictamenes, s.arbitrajes, s.vales} {
		for _, c := range g {
			ids = append(ids, c.O.ID)
		}
	}
	for _, o := range r.DeEpoca(s.altas, e) {
		ids = append(ids, o.ID)
	}
	sort.Strings(ids)
	return ids
}

type cierre struct {
	r       *Reglas
	en      Entrada
	s       separados
	azar    map[uint64][32]byte
	activos map[uint64]map[common.Address][]common.Address // por turno y cuenta
	filas   []Fila
	puntos  map[common.Address]int64

	posibles, mirados int64 // puntos que se podían cobrar, y cuántos de ellos ha repetido alguien
}

func (c *cierre) pedirAzar(ronda uint64) ([32]byte, error) {
	if a, ok := c.azar[ronda]; ok {
		return a, nil
	}
	a, ok := c.en.Azar(ronda)
	if !ok {
		return a, ErrSinAzar{ronda}
	}
	c.azar[ronda] = a
	return a, nil
}

func (c *cierre) activosEn(t uint64) map[common.Address][]common.Address {
	a, ok := c.activos[t]
	if !ok {
		a = c.s.altas.PorCuenta(t)
		c.activos[t] = a
	}
	return a
}

// Cerrar hace las cuentas de una época. Es una función pura: con la misma entrada, en el orden que
// sea, da siempre los mismos bytes.
func (r *Reglas) Cerrar(en Entrada) (*Cuentas, error) {
	if en.Azar == nil || en.Presupuesto == nil || en.Presupuesto.Sign() < 0 || en.UAnterior < 0 {
		return nil, errors.New("faltan datos para hacer las cuentas")
	}
	if err := r.FaltaInicial(); err != nil {
		return nil, err
	}
	if h := en.Referencia; h != nil && !h.Inicial && uint64(h.Epoca)+EpocasHistoria > uint64(en.Epoca) {
		return nil, fmt.Errorf("la época %d no puede decidir quién repasa en la %d", h.Epoca, en.Epoca)
	}
	if en.Ensenanza != nil {
		if err := en.Ensenanza.valen(en.Epoca); err != nil {
			return nil, err
		}
		if _, mirar := r.Cobra(en.Presupuesto, en.Ensenanza); mirar >= 0 {
			return nil, errors.New("no se sabe qué se enseñó a la aspirante que cobra")
		}
	}
	if err := r.sabeJuzgar(en.Epoca); err != nil {
		return nil, err
	}
	c := &cierre{r: r, en: en, s: r.separar(en.Epoca, en.Finales), azar: map[uint64][32]byte{},
		activos: map[uint64]map[common.Address][]common.Address{}, puntos: map[common.Address]int64{}}
	if err := c.trabajo(); err != nil {
		return nil, err
	}
	return c.repartir()
}

type nodoTurno struct {
	n common.Address
	t uint64
}

// trabajo decide los puntos de cada recibo y de cada repaso.
func (c *cierre) trabajo() error {
	r := c.r
	hablan := func(l []Cerrado) map[string][]*Objeto { // de cada recibo, en orden de id
		m := map[string][]*Objeto{}
		for _, d := range l {
			m[d.O.Dictamen.Recibo] = append(m[d.O.Dictamen.Recibo], d.O)
		}
		return m
	}
	repasos, arbitros := hablan(c.s.dictamenes), hablan(c.s.arbitrajes)
	contados := map[nodoTurno]bool{}
	var l []*contado
	c.filas = make([]Fila, 0, len(c.s.recibos)+len(c.s.dictamenes))
	for _, x := range c.s.recibos {
		o := x.O
		f := Fila{ID: o.ID, Tipo: o.Tipo, Nodo: o.Quien, Turno: o.Turno, Tareas: len(o.Recibo.Tareas)}
		az, err := c.pedirAzar(r.RondaTareas(o.Turno))
		if err != nil {
			return err
		}
		alta := c.s.altas.En(o.Quien, o.Turno)
		if alta != nil {
			f.Cuenta = alta.Alta.Cuenta
		} else {
			f.SinCuenta = true
		}
		f.PorQueCero = r.Valido(o, alta, az)
		k := nodoTurno{o.Quien, o.Turno}
		switch {
		case f.PorQueCero != "":
		case contados[k]:
			f.PorQueCero = porRepetido
		default:
			contados[k] = true
			y := &contado{o: o, fila: len(c.filas), dict: repasos[o.ID], arb: arbitros[o.ID]}
			if len(y.dict)+len(y.arb) > 0 {
				if y.az, err = c.pedirAzar(r.RondaRepaso(o.Turno)); err != nil {
					return err
				}
				y.activos = c.activosEn(o.Turno + 1)
			}
			l = append(l, y)
		}
		c.filas = append(c.filas, f)
	}
	// Sortear quién repasa es lo más caro: cada recibo por separado, a la vez. El pago, en orden.
	h := c.en.Referencia.Historia()
	aLaVez(len(l), func(i int) {
		x := l[i]
		x.Juicio = r.Juzgar(x.o, c.filas[x.fila].Cuenta, x.az, h, x.activos, x.dict, x.arb)
	})
	// Primero, a quién desmiente el árbitro en toda la época; con eso se cuentan los votos. No hay más vueltas.
	senalados := map[common.Address]bool{}
	for _, x := range l {
		for _, n := range x.Desmentidos() {
			senalados[n] = true
		}
	}
	for _, x := range l {
		x.Contar(senalados)
	}
	c.cobrar(l, senalados)
	c.cobrarRepasos(l)
	sort.Slice(c.filas, func(i, j int) bool {
		a, b := &c.filas[i], &c.filas[j]
		if (a.Tipo == tipos.TRecibo) != (b.Tipo == tipos.TRecibo) {
			return a.Tipo == tipos.TRecibo
		}
		return a.ID < b.ID
	})
	return nil
}

// repartir convierte los puntos en pagos y escribe el resumen canónico.
func (c *cierre) repartir() (*Cuentas, error) {
	r := c.r
	k := &Cuentas{Epoca: c.en.Epoca, Presupuesto: new(big.Int).Set(c.en.Presupuesto), Unidades: new(big.Int), Uso: new(big.Int), Quema: new(big.Int), Filas: c.filas}
	if c.posibles > 0 {
		k.Comprobado = new(int(100 * c.mirados / c.posibles))
	}
	cuentas := make([]common.Address, 0, len(c.puntos))
	for d, p := range c.puntos {
		if p > 0 {
			cuentas = append(cuentas, d)
			k.Puntos += p
		}
	}
	ordenarDirs(cuentas)
	k.Nodos = len(cuentas)
	k.Divisor = max(k.Puntos, c.en.UAnterior, r.Red.Perfil.MetaFichas, 1)
	ensenar, resto := r.partir(k.Presupuesto) // dos partes, cada una con su meta y sus cuentas: lo que no se crea en una no pasa a la otra
	u := new(big.Int).Mul(resto, big.NewInt(k.Puntos))
	u.Quo(u, big.NewInt(k.Divisor))
	k.Ensenado = r.ensenado(ensenar, c.en.Ensenanza)
	if k.Nodos < r.MinCuentas() {
		u.SetInt64(0)
	}
	hayEnsenado := k.Ensenado != nil && k.Ensenado.U.Sign() > 0
	k.Aspirante, _ = r.cobra(ensenar, k.Ensenado, c.en.Ensenanza)
	switch {
	case u.Sign() > 0 || hayEnsenado || k.Aspirante != nil:
	case k.Nodos < r.MinCuentas():
		k.Motivo = fmt.Sprintf("solo %d cuentas hicieron trabajo comprobado y hacen falta %d", k.Nodos, r.MinCuentas())
	default:
		k.Motivo = "no hay nada que repartir"
	}
	ref := c.en.Referencia.texto()
	por := map[common.Address]*Pago{}
	// pagar reparte 17 de cada 20 unidades entre unas cuentas, según lo que pesa cada una.
	pagar := func(u *big.Int, n int, quien func(int) common.Address, peso func(int) *big.Int) {
		for i, x := range repartir(new(big.Int).Mul(big.NewInt(17), u), n, peso) {
			d := quien(i)
			if por[d] == nil {
				por[d] = &Pago{Cuenta: d, Nuevas: new(big.Int), Uso: new(big.Int)}
			}
			por[d].Nuevas.Add(por[d].Nuevas, x)
		}
	}
	switch {
	case k.Motivo == "":
		if k.Unidades.Set(u); u.Sign() > 0 {
			pagar(u, len(cuentas), func(i int) common.Address { return cuentas[i] }, func(i int) *big.Int { return big.NewInt(c.puntos[cuentas[i]]) })
			for _, d := range cuentas {
				por[d].Puntos = c.puntos[d] // solo aquí: lo de enseñar no da puntos, que deciden quién repasa
			}
		}
		if hayEnsenado {
			l := k.Ensenado.Cuentas
			k.Unidades.Add(k.Unidades, k.Ensenado.U)
			pagar(k.Ensenado.U, len(l), func(i int) common.Address { return l[i].Cuenta }, func(i int) *big.Int { return big.NewInt(l[i].Unidades) })
		}
		if x := k.Aspirante; x != nil {
			k.Unidades.Add(k.Unidades, x.U)
			pagar(x.U, len(x.Cuentas), func(i int) common.Address { return x.Cuentas[i].Cuenta }, func(i int) *big.Int { return big.NewInt(x.Cuentas[i].Unidades) })
		}
		c.usos(k, por)
	case k.Presupuesto.Sign() > 0: // el informe mínimo: cierra la época sin pagar a nadie
		k.Unidades = big.NewInt(1)
		por[r.fondo] = &Pago{Cuenta: r.fondo, Nuevas: big.NewInt(17), Uso: new(big.Int)}
	}
	todas := make([]common.Address, 0, len(por))
	for d := range por {
		todas = append(todas, d)
	}
	ordenarDirs(todas)
	var hojas []merkle.Pago
	for _, d := range todas {
		if p := por[d]; p.Nuevas.Sign() > 0 || p.Uso.Sign() > 0 {
			k.Pagos = append(k.Pagos, *p)
			hojas = append(hojas, merkle.Pago{Epoca: k.Epoca, Cuenta: d, Nuevas: p.Nuevas, Uso: p.Uso})
		}
	}
	k.escribir(r.redTexto, ref) // antes que el árbol, que lleva el sello del texto
	if !k.HayInforme() {
		return k, nil
	}
	var err error
	if k.Arbol, err = merkle.Nuevo(append(hojas, sello(k.Epoca, k.Datos))); err != nil {
		return nil, err
	}
	k.Raiz = k.Arbol.Raiz()
	return k, nil
}

// repartir divide total en partes proporcionales al peso de cada uno, redondeando hacia abajo, y da lo
// que sobra de uno en uno por orden.
func repartir(total *big.Int, n int, peso func(int) *big.Int) []*big.Int {
	suma := new(big.Int)
	for i := 0; i < n; i++ {
		suma.Add(suma, peso(i))
	}
	partes := make([]*big.Int, n)
	resto := new(big.Int).Set(total)
	for i := range partes {
		partes[i] = new(big.Int)
		if suma.Sign() > 0 {
			partes[i].Mul(total, peso(i)).Quo(partes[i], suma)
		}
		resto.Sub(resto, partes[i])
	}
	uno := big.NewInt(1)
	for i := 0; i < n && resto.Sign() > 0; i++ {
		if peso(i).Sign() > 0 {
			partes[i].Add(partes[i], uno)
			resto.Sub(resto, uno)
		}
	}
	return partes
}

// cantidad lee un número que puede faltar. Nunca es negativo.
func cantidad(f func(common.Address) *big.Int, cuenta common.Address) *big.Int {
	n := new(big.Int)
	if f != nil {
		if x := f(cuenta); x != nil && x.Sign() > 0 {
			n.Set(x)
		}
	}
	return n
}

// usos cobra los vales hasta el crédito de cada cuenta y reparte la parte que no se destruye entre
// quienes contestaron.
func (c *cierre) usos(k *Cuentas, por map[common.Address]*Pago) {
	credito := map[common.Address]*big.Int{}
	gastado := map[common.Address]*big.Int{}
	ganado := map[common.Address]*big.Int{}
	vistas := map[string]bool{}
	for _, v := range c.s.vales { // en orden de id
		paga := v.O.Quien
		if credito[paga] == nil { // también si al final no se le cobra nada: su línea «c» sale igual
			credito[paga], gastado[paga] = cantidad(c.en.Credito, paga), new(big.Int)
		}
		if vistas[v.O.Clave] {
			continue
		}
		var cobra *Objeto
		if c.en.Abierta { // hace falta saber a quién se paga
			if cobra = c.s.altas.En(v.O.Vale.Nodo, v.O.Turno); cobra == nil {
				continue
			}
		}
		vistas[v.O.Clave] = true
		x := new(big.Int).Mul(big.NewInt(v.O.Vale.Fichas), WeiPorFicha)
		if x.Cmp(credito[paga]) > 0 {
			x.Set(credito[paga])
		}
		credito[paga].Sub(credito[paga], x)
		gastado[paga].Add(gastado[paga], x)
		k.Uso.Add(k.Uso, x)
		if cobra != nil {
			d := cobra.Alta.Cuenta
			if ganado[d] == nil {
				ganado[d] = new(big.Int)
			}
			ganado[d].Add(ganado[d], x)
		}
	}
	pagan := make([]common.Address, 0, len(gastado))
	for d := range gastado {
		pagan = append(pagan, d)
	}
	ordenarDirs(pagan)
	cargado := c.en.Cargado
	if cargado == nil {
		cargado = c.en.Credito
	}
	for _, d := range pagan {
		k.Usados = append(k.Usados, Usado{Cuenta: d, Uso: gastado[d], Cargado: cantidad(cargado, d)})
	}
	k.Quema = QuemaDe(k.Uso, c.en.Abierta)
	cobran := make([]common.Address, 0, len(ganado))
	for d := range ganado {
		cobran = append(cobran, d)
	}
	ordenarDirs(cobran)
	bote := new(big.Int).Sub(k.Uso, k.Quema)
	if bote.Sign() <= 0 {
		return
	}
	for i, x := range repartir(bote, len(cobran), func(i int) *big.Int { return ganado[cobran[i]] }) {
		d := cobran[i]
		if por[d] == nil {
			por[d] = &Pago{Cuenta: d, Nuevas: new(big.Int)}
		}
		por[d].Uso = x
	}
}

// Pagadores son las cuentas con vales finales en una época, en orden de dirección.
func (r *Reglas) Pagadores(e uint32, finales []Cerrado) []common.Address {
	visto := map[common.Address]bool{}
	var l []common.Address
	for _, c := range finales {
		if c.O.Tipo != tipos.TVale || visto[c.O.Quien] {
			continue
		}
		if k, ok := r.EpocaDe(c.O); ok && k == e {
			visto[c.O.Quien] = true
			l = append(l, c.O.Quien)
		}
	}
	ordenarDirs(l)
	return l
}

// QuemaDe es lo que se destruye de lo gastado en una época, igual que la Caja: todo si la moneda estaba cerrada al terminar
// la época; si no, el 30 %.
func QuemaDe(uso *big.Int, abierta bool) *big.Int {
	if !abierta {
		return new(big.Int).Set(uso)
	}
	q := new(big.Int).Mul(uso, big.NewInt(30))
	return q.Quo(q, big.NewInt(100))
}

func oGuion(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// escribir crea el texto canónico y su sha256.
func (k *Cuentas) escribir(red, ref string) {
	var b bytes.Buffer
	b.Grow(200*len(k.Filas) + 100*len(k.Usados) + 180*len(k.Pagos) + 200)
	fmt.Fprintf(&b, "%sresumen e=%d red=%s u=%s uso=%s meta=%d ref=%s\n", tipos.VersionProtocolo, k.Epoca, red, k.Unidades, k.Uso, k.Divisor, ref)
	for i := range k.Filas {
		f := &k.Filas[i]
		letra, cuenta := "r", "-"
		if f.Tipo != tipos.TRecibo {
			letra = "d"
		}
		if !f.SinCuenta {
			cuenta = textoDir(f.Cuenta)
		}
		fmt.Fprintf(&b, "%s %s %s %s %d %d\n", letra, f.ID, textoDir(f.Nodo), cuenta, f.Turno, f.Puntos)
	}
	for _, u := range k.Usados {
		fmt.Fprintf(&b, "c %s %s %s\n", textoDir(u.Cuenta), u.Cargado, u.Uso)
	}
	if x := k.Ensenado; x != nil {
		puesto := ""
		if x.Puesto > 0 {
			puesto = strconv.Itoa(x.Puesto)
		}
		fmt.Fprintf(&b, "n %s %s %s %d %d %s %s\n", oGuion(x.Carrera), oGuion(x.Ultimo), oGuion(x.Nota), x.Mejora, x.T, x.U, oGuion(puesto))
		for _, y := range x.Cuentas {
			fmt.Fprintf(&b, "e %s %d\n", textoDir(y.Cuenta), y.Unidades)
		}
	}
	if x := k.Aspirante; x != nil {
		fmt.Fprintf(&b, "a %s %s %s %s %d %d %d %d %d %s\n", x.Aspirante, x.Carrera, x.Ultimo, x.Nota, x.Mejora, x.T, x.Semana, x.Semanas, x.R, x.U)
		for _, y := range x.Cuentas {
			fmt.Fprintf(&b, "x %s %d\n", textoDir(y.Cuenta), y.Unidades)
		}
	}
	for _, p := range k.Pagos {
		fmt.Fprintf(&b, "p %s %d %s %s\n", textoDir(p.Cuenta), p.Puntos, p.Nuevas, p.Uso)
	}
	k.Resumen = b.Bytes()
	k.Datos = sha256.Sum256(k.Resumen)
}

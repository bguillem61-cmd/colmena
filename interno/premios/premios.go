// Paquete premios: qué cobra cada cuenta por haber enseñado al modelo en una carrera del enjambre. Es una simulación.
//
// Está escrito a partir de mejora/premios/LEEME.md, sin mirar el de Python (mejora/premios/reparto.py). Los dos tienen que escribir el
// mismo texto, letra por letra. Los números de los comentarios son los de las reglas de ese fichero.
package premios

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
)

// Semana es lo que hace falta saber y no está en los registros de la carrera.
type Semana struct {
	Epoca             uint32
	Liquidador, Fondo common.Address
	Presupuesto       *big.Int // L: lo que el contrato deja crear, en unidades de 20 wei
	Meta              int64    // fichas con las que se crea todo
	Mejora            int64    // extremo bajo del margen, en milésimas de punto
}

// Reparto es lo que sale. Raiz es la que va a la cadena.
type Reparto struct {
	Texto   []byte
	Segundo []byte // el segundo reparto, que solo informa; nil si no hay parecidos
	Raiz    [32]byte
}

const (
	topeEntero = 1<<31 - 1
	vecesSin   = 1  // lo que nadie ha repasado cuenta como mucho tanto como lo repasado y bueno: con más, un solo aporte inventado por cuenta compensa aunque la mitad de las veces lo pillen
	partes     = 17 // de cada 20, las de quien trabaja
	unidad     = 1_000_000
)

// --- Leer lo que ha escrito otro sin fiarse de nada ---

type objeto = map[string]json.RawMessage

// abrir lee un objeto. Los campos tienen que llamarse exactamente igual: un struct aceptaría «F» por «f» y el otro calculador no.
func abrir(b []byte) (o objeto, ok bool) {
	ok = utf8.Valid(b) && json.Unmarshal(b, &o) == nil && o != nil
	return o, ok
}

func lista(b json.RawMessage) (l []json.RawMessage, ok bool) {
	ok = json.Unmarshal(b, &l) == nil && l != nil
	return l, ok
}

func palabra(b json.RawMessage) string {
	var s string
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	return s
}

// entero solo admite cifras: ni 3.0 ni 1e3 ni "3" ni null.
func entero(b json.RawMessage) (int64, bool) {
	var n *int64
	if json.Unmarshal(b, &n) != nil || n == nil {
		return 0, false
	}
	return *n, true
}

// numero lee un peso. Un null se quedaría en 0 sin decir nada.
func numero(b json.RawMessage) (float64, bool) {
	var x *float64
	if json.Unmarshal(b, &x) != nil || x == nil {
		return 0, false
	}
	return *x, true
}

func natural(b json.RawMessage) (int64, bool) {
	n, ok := entero(b)
	return n, ok && 0 <= n && n <= topeEntero
}

// fichas lee una respuesta: una lista de números naturales y nada más.
func fichas(b json.RawMessage) ([]int64, bool) {
	var l []int64
	if bytes.IndexByte(b, 'n') >= 0 || json.Unmarshal(b, &l) != nil || l == nil { // un null dentro se leería como 0
		return nil, false
	}
	for _, n := range l {
		if n < 0 || n > topeEntero {
			return nil, false
		}
	}
	return l, true
}

func lineas(ruta string) ([][]byte, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	var r [][]byte
	for l := range bytes.SplitSeq(b, []byte{'\n'}) {
		if len(bytes.TrimSpace(l)) > 0 {
			r = append(r, l)
		}
	}
	return r, nil
}

var esDireccion = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

func direccion(que, s string) (common.Address, error) {
	a := common.HexToAddress(s)
	if !esDireccion.MatchString(s) || a == (common.Address{}) {
		return a, fmt.Errorf("%s: %q no es una dirección que pueda cobrar", que, s)
	}
	return a, nil
}

// cuentaDe dice en qué cuenta cobra un equipo: la de la lista o, si se llama como una cuenta, en esa (regla 4).
func (c *carrera) cuentaDe(equipo string) (common.Address, bool) {
	if a, hay := c.cuentas[equipo]; hay {
		return a, true
	}
	a, err := direccion("", equipo)
	return a, err == nil
}

// texto de una dirección en minúsculas.
func dir(a common.Address) string { return "0x" + hex.EncodeToString(a[:]) }

// LeerCuentas lee {equipo: dirección}.
func LeerCuentas(ruta string) (map[string]common.Address, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	o, ok := abrir(b)
	if !ok {
		return nil, fmt.Errorf("%s no es una lista de cuentas", ruta)
	}
	r := map[string]common.Address{}
	for equipo, x := range o {
		if r[equipo], err = direccion("la cuenta de "+equipo, palabra(x)); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// LeerSemana lee semana.json.
func LeerSemana(ruta string) (s Semana, err error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return s, err
	}
	o, _ := abrir(b)
	e, ok := entero(o["epoca"])
	meta, ok2 := entero(o["meta"])
	mejora, ok3 := entero(o["mejora_milesimas"])
	l, ok4 := new(big.Int).SetString(palabra(o["presupuesto"]), 10)
	if !ok || !ok2 || !ok3 || !ok4 || e < 0 || e >= 1<<32 || meta < 1 || l.Sign() < 0 || l.BitLen() > 200 {
		return s, fmt.Errorf("%s: falta algo de la semana o está mal escrito", ruta)
	}
	s = Semana{Epoca: uint32(e), Presupuesto: l, Meta: meta, Mejora: mejora}
	if s.Liquidador, err = direccion("liquidador", palabra(o["liquidador"])); err == nil {
		s.Fondo, err = direccion("fondo", palabra(o["fondo"]))
	}
	return s, err
}

var esParecido = regexp.MustCompile(`^-?[0-9](\.[0-9]{1,40})?([eE][-+]?[0-9]{1,2})?$`)

// LeerParecido lee {aporte: parecido} y lo deja en millonésimas, sin pasar por números con decimales de la máquina (regla 8).
func LeerParecido(ruta string) (map[string]*big.Int, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	o, ok := abrir(b)
	if !ok {
		return nil, fmt.Errorf("%s no es una lista de parecidos", ruta)
	}
	r := map[string]*big.Int{}
	for nombre, x := range o {
		n, ok := new(big.Rat).SetString(string(x))
		if !esParecido.Match(x) || !ok || n.Cmp(big.NewRat(1, 1)) > 0 || n.Cmp(big.NewRat(-1, 1)) < 0 {
			return nil, fmt.Errorf("el parecido de %s tiene que ser un número entre -1 y 1, no %s", nombre, x)
		}
		if n.Sign() > 0 {
			n.Mul(n, big.NewRat(unidad, 1))
			r[nombre] = new(big.Int).Quo(n.Num(), n.Denom())
		}
	}
	return r, nil
}

// --- La carrera ---

type aporte struct {
	nombre, equipo string
	cuenta         common.Address
	conCuenta      bool
	entra, llega   int64 // el paso en que entró y su orden de llegada
	sha            [32]byte
	fichas         int64
	bueno          bool // repasado; si no, nadie lo ha repasado
}

type carrera struct {
	carpeta          string
	respuestas, tope int64
	cuentas          map[string]common.Address
	fuera            map[common.Address]bool
	votos            map[string][]voto
	huecos           gastados
	vistas           map[[32]byte]bool
}

type voto struct {
	por     string
	cuadra  bool // dice que sí
	iguales bool // y con todas las notas iguales
}

var esNombre = regexp.MustCompile(`^([0-9]{1,18})-([^-/\\.]+)-([0-9]{1,18})\.sobre$`)

// entraron da los aportes de historia.jsonl con los dos pesos mayores que cero, por orden de llegada (regla 1).
func (c *carrera) entraron() ([]*aporte, error) {
	ls, err := lineas(filepath.Join(c.carpeta, "historia.jsonl"))
	if err != nil {
		return nil, err
	}
	var r []*aporte
	visto := map[string]bool{}
	for i, l := range ls {
		o, ok := abrir(l)
		xs, ok2 := lista(o["aportes"])
		if !ok || !ok2 {
			return nil, fmt.Errorf("historia.jsonl, línea %d: no se entiende", i+1)
		}
		for _, x := range xs {
			t, _ := lista(x)
			if len(t) != 3 {
				return nil, fmt.Errorf("historia.jsonl, línea %d: un aporte es [nombre, peso, peso]", i+1)
			}
			nombre := palabra(t[0])
			m := esNombre.FindStringSubmatch(nombre)
			w, ok := numero(t[1])
			v, ok2 := numero(t[2])
			if !ok || !ok2 || m == nil {
				return nil, fmt.Errorf("historia.jsonl, línea %d: no entiendo el aporte %s", i+1, x)
			}
			if w <= 0 || v <= 0 || visto[nombre] {
				continue
			}
			visto[nombre] = true
			a := &aporte{nombre: nombre, equipo: m[2]}
			a.entra, _ = strconv.ParseInt(m[1], 10, 64)
			a.llega, _ = strconv.ParseInt(m[3], 10, 64)
			a.cuenta, a.conCuenta = c.cuentaDe(a.equipo)
			r = append(r, a)
		}
	}
	sort.Slice(r, func(i, j int) bool {
		if r[i].llega != r[j].llega {
			return r[i].llega < r[j].llega
		}
		return r[i].nombre < r[j].nombre
	})
	return r, nil
}

// repasos lee los votos de cada aporte y a quién se ha echado (reglas 3 y 4).
func (c *carrera) repasos() error {
	echar := func(equipo string) {
		if a, hay := c.cuentaDe(equipo); hay {
			c.fuera[a] = true
		}
	}
	b, err := os.ReadFile(filepath.Join(c.carpeta, "estado.json"))
	if err != nil {
		return err
	}
	o, ok := abrir(b)
	equipos, ok2 := abrir(o["equipos"])
	if !ok || !ok2 {
		return errors.New("estado.json no se entiende")
	}
	for equipo, x := range equipos {
		if q, _ := abrir(x); palabra(q["fuera"]) != "" {
			echar(equipo)
		}
	}
	ls, err := lineas(filepath.Join(c.carpeta, "repasos.jsonl"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // con un equipo solo no hay repasos
		return err
	}
	for _, l := range ls {
		o, ok := abrir(l)
		if !ok {
			continue
		}
		if e := palabra(o["fuera"]); e != "" {
			echar(e)
		}
		n, _ := numero(o["notas_iguales"])
		id := palabra(o["id"])
		c.votos[id] = append(c.votos[id], voto{palabra(o["por"]), string(o["bien"]) == "true", n == 1})
	}
	return nil
}

// repaso dice cómo ha quedado un aporte: si vale, si alguien lo ha dado por bueno y si lo ha repasado alguien que cuente (regla 3).
func (c *carrera) repaso(a *aporte) (vale, bueno, alguien bool) {
	for _, v := range c.votos[a.nombre] {
		quien, hay := c.cuentaDe(v.por)
		if !hay || quien == a.cuenta || c.fuera[quien] {
			continue
		}
		if !v.cuadra {
			return false, false, true
		}
		bueno, alguien = bueno || v.iguales, true
	}
	return true, bueno, alguien
}

type ejercicio struct {
	hueco      uint64
	respuestas [][]int64
	ensena     bool
}

// leer interpreta lo que escribió un equipo. Falso si algo no está bien escrito (regla 2).
func (c *carrera) leer(b []byte, equipo string) ([]ejercicio, bool) {
	o, ok := abrir(b)
	if !ok || palabra(o["equipo"]) != equipo {
		return nil, false
	}
	paso, ok := natural(o["paso"])
	huecos, ok2 := lista(o["huecos"])
	grupos, ok3 := lista(o["respuestas"])
	if !ok || !ok2 || !ok3 || len(huecos) != len(grupos) {
		return nil, false
	}
	r := make([]ejercicio, len(grupos))
	for i, g := range grupos {
		h, ok := abrir(huecos[i])
		j, ok2 := natural(h["j"])
		x, ok3 := abrir(g)
		if !ok || !ok2 || !ok3 {
			return nil, false
		}
		r[i].hueco = uint64(paso)<<31 | uint64(j)
		ys, ok := lista(x["r"])
		ns, ok2 := lista(x["n"])
		if !ok || !ok2 || int64(len(ys)) != c.respuestas || len(ns) != len(ys) {
			return nil, false
		}
		aciertos := 0
		for k, y := range ys {
			nota, ok := natural(ns[k])
			q, ok2 := abrir(y)
			f, ok3 := fichas(q["f"])
			fin := palabra(q["x"])
			if !ok || nota > 1 || !ok2 || !ok3 || int64(len(f)) > c.tope || !slices.Contains([]string{"eog", "largo", "bucle"}, fin) {
				return nil, false
			}
			if nota == 1 && fin == "eog" && len(f) > 0 {
				aciertos++
			}
			r[i].respuestas = append(r[i].respuestas, f)
		}
		r[i].ensena = 0 < aciertos && aciertos < len(ys)
	}
	return r, true
}

// gastados son los huecos que ya ha usado alguien, de 512 en 512: en una semana de veinte equipos son dos millones, y van casi todos seguidos.
type gastados map[uint64]*[8]uint64

// gastar un hueco. Dice si ya lo estaba.
func (g gastados) gastar(h uint64) (ya bool) {
	b := g[h>>9]
	if b == nil {
		b = new([8]uint64)
		g[h>>9] = b
	}
	i, bit := h>>6&7, uint64(1)<<(h&63)
	ya = b[i]&bit != 0
	b[i] |= bit
	return ya
}

// contar suma las fichas de los ejercicios que enseñan y gasta sus huecos y sus respuestas (regla 2).
func (c *carrera) contar(es []ejercicio) (n int64) {
	for _, e := range es {
		if c.huecos.gastar(e.hueco) || !e.ensena {
			continue
		}
		for _, f := range e.respuestas {
			b := make([]byte, 0, 4*len(f))
			for _, x := range f {
				b = binary.LittleEndian.AppendUint32(b, uint32(x))
			}
			if h := sha256.Sum256(b); !c.vistas[h] {
				c.vistas[h] = true
				n += int64(len(f))
			}
		}
	}
	return n
}

// --- Las cuentas ---

// unidades junta lo de cada cuenta: B + mínimo(S, 9·B) (regla 4). peso es por cuánto se multiplica cada aporte antes de sumar.
func unidades(as []*aporte, peso func(*aporte) *big.Int) map[common.Address]*big.Int {
	b, s := map[common.Address]*big.Int{}, map[common.Address]*big.Int{}
	for _, a := range as {
		if a.fichas == 0 {
			continue
		}
		donde, cuenta := s, a.cuenta
		if a.bueno {
			donde = b
		}
		if donde[cuenta] == nil {
			donde[cuenta] = new(big.Int)
		}
		donde[cuenta].Add(donde[cuenta], new(big.Int).Mul(big.NewInt(a.fichas), peso(a)))
	}
	r := map[common.Address]*big.Int{}
	for cuenta, x := range b {
		u := new(big.Int).Mul(x, big.NewInt(vecesSin))
		if y := s[cuenta]; y == nil {
			u.SetInt64(0)
		} else if y.Cmp(u) < 0 {
			u.Set(y)
		}
		if u.Add(u, x); u.Sign() > 0 {
			r[cuenta] = u
		}
	}
	return r
}

func suma(m map[common.Address]*big.Int) *big.Int {
	t := new(big.Int)
	for _, x := range m {
		t.Add(t, x)
	}
	return t
}

func enOrden(m map[common.Address]*big.Int) []common.Address {
	var l []common.Address
	for a := range m {
		l = append(l, a)
	}
	slices.SortFunc(l, common.Address.Cmp)
	return l
}

// U es cuánto se crea esa semana, en unidades de 20 wei (regla 5).
func (s Semana) U(t *big.Int) *big.Int {
	meta, m := big.NewInt(s.Meta), min(max(s.Mejora, 0), 10_000)
	u := new(big.Int).Set(t)
	if u.Cmp(meta) > 0 {
		u.Set(meta)
	}
	u.Mul(u, s.Presupuesto).Mul(u, big.NewInt(10_000+3*m))
	return u.Quo(u, meta.Mul(meta, big.NewInt(40_000)))
}

// repartir da a cada cuenta su parte entera y lo que sobra de uno en uno, por orden de dirección (regla 6).
func repartir(total *big.Int, us map[common.Address]*big.Int) map[common.Address]*big.Int {
	t, r, queda := suma(us), map[common.Address]*big.Int{}, new(big.Int).Set(total)
	for a, u := range us {
		x := new(big.Int).Mul(total, u)
		r[a] = x.Quo(x, t)
		queda.Sub(queda, r[a])
	}
	for _, a := range enOrden(r) {
		if queda.Sign() == 0 {
			break
		}
		r[a].Add(r[a], big.NewInt(1))
		queda.Sub(queda, big.NewInt(1))
	}
	return r
}

// Calcular hace las cuentas de una carrera. parecido puede ser nil: entonces no hay segundo reparto.
func Calcular(carpeta string, cuentas map[string]common.Address, s Semana, parecido map[string]*big.Int) (*Reparto, error) {
	c := &carrera{carpeta: carpeta, cuentas: cuentas, fuera: map[common.Address]bool{}, votos: map[string][]voto{}, huecos: gastados{}, vistas: map[[32]byte]bool{}}
	b, err := os.ReadFile(filepath.Join(carpeta, "mesa.json"))
	if err != nil {
		return nil, err
	}
	mesa, _ := abrir(b)
	ajustes, _ := abrir(mesa["ajustes"])
	var ok, ok2 bool
	c.respuestas, ok = natural(ajustes["respuestas"])
	c.tope, ok2 = natural(ajustes["max_fichas"])
	if !ok || !ok2 {
		return nil, errors.New("mesa.json no dice cuántas respuestas lleva un ejercicio o cuántas fichas caben en una")
	}
	if err := c.repasos(); err != nil {
		return nil, err
	}
	todos, err := c.entraron()
	if err != nil {
		return nil, err
	}
	var as []*aporte
	visto := map[[32]byte]bool{}
	for _, a := range todos {
		b, err := os.ReadFile(filepath.Join(carpeta, "respuestas", strings.TrimSuffix(a.nombre, ".sobre")+".json"))
		if err != nil {
			return nil, fmt.Errorf("faltan las respuestas de un aporte que entró, y sin ellas no se pueden hacer las cuentas: %w", err)
		}
		if a.sha = sha256.Sum256(b); visto[a.sha] {
			continue
		}
		visto[a.sha] = true
		as = append(as, a)
		vale, bueno, _ := c.repaso(a)
		if !a.conCuenta || c.fuera[a.cuenta] || !vale {
			continue
		}
		if es, ok := c.leer(b, a.equipo); ok {
			a.fichas, a.bueno = c.contar(es), bueno
		}
	}

	us := unidades(as, func(*aporte) *big.Int { return big.NewInt(1) })
	u, pagos := s.U(suma(us)), map[common.Address]*big.Int{}
	if s.Presupuesto.Sign() > 0 && u.Sign() == 0 { // no cobra nadie, pero la semana se cierra igual
		u.SetInt64(1)
		us, pagos = map[common.Address]*big.Int{}, map[common.Address]*big.Int{s.Fondo: big.NewInt(partes)}
	} else if u.Sign() > 0 {
		pagos = repartir(new(big.Int).Mul(u, big.NewInt(partes)), us)
	}

	// El texto, como el de la red (regla 7).
	slices.SortFunc(as, func(a, b *aporte) int { return bytes.Compare(a.sha[:], b.sha[:]) })
	t := fmt.Appendf(nil, "rv1/resumen e=%d red=%s u=%s uso=0 meta=%d ref=-\n", s.Epoca, dir(s.Liquidador), u, s.Meta)
	for _, a := range as {
		cuenta, de := common.Address{}, "-"
		if a.conCuenta {
			cuenta, de = a.cuenta, dir(a.cuenta)
		}
		t = fmt.Appendf(t, "r %x %s %s %d %d\n", a.sha, dir(cuenta), de, a.entra, a.fichas)
	}
	for _, a := range enOrden(pagos) {
		if n := us[a]; pagos[a].Sign() > 0 {
			if n == nil {
				n = new(big.Int)
			}
			t = fmt.Appendf(t, "p %s %s %s 0\n", dir(a), n, pagos[a])
		}
	}
	r := &Reparto{Texto: t}
	x, err := libro.LeerResumen(t) // el lector de la red: comprueba la forma y saca la raíz con su sello
	if err != nil {
		return nil, err
	}
	r.Raiz = x.Raiz()
	if parecido == nil {
		return r, nil
	}

	// El segundo reparto (regla 8).
	us = unidades(as, func(a *aporte) *big.Int {
		if x := parecido[a.nombre]; x != nil {
			return x
		}
		return new(big.Int)
	})
	r.Segundo = []byte{}
	if len(us) > 0 {
		pagos = repartir(new(big.Int).Mul(u, big.NewInt(partes)), us)
		for _, a := range enOrden(us) {
			r.Segundo = fmt.Appendf(r.Segundo, "s %s %s %s\n", dir(a), us[a], pagos[a])
		}
	}
	return r, nil
}

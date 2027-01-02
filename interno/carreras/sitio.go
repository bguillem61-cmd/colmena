package carreras

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http/httptrace"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// Quién tiene sitio. Cualquiera puede inventarse carreras y enseñarlas: sus ajustes no cuestan nada, y un paso firmado por él mismo, tampoco. Si todas
// valieran lo mismo, ocho vacías llenarían un puesto y la de verdad no cabría: nadie cobraría por enseñar. Lo que no se puede inventar es que el primer
// paso lo cerrara uno de los nueve puestos. Esas tienen sitio reservado y pueden echar a las otras. También la de una nota aprobada, y la que nombre una
// propuesta de cuentas. Que una siga a otra ya pagada no basta: eso lo puede decir cualquiera, porque la huella de la otra es pública.
//
// De las demás solo se guarda la cadena, por si después se examina lo que enseñaron, y pocas; pasada una hora dejan el sitio a otra que lo quiera. Los
// ejercicios y lo que escribieron los equipos, que es lo que ocupa, solo se bajan de las que tienen su sitio.
//
// Las de las aspirantes las puede abrir cualquiera, así que van aparte y nunca quitan sitio a las de la IA de la red. De cada semana se guarda todo de las diez con más trabajo, contando primero el de quienes ya
// enseñaban a la IA de la red, y de unas cuantas más, la cadena: así una que empieza puede subir. Las cadenas están también en la memoria, y entre las de todas las aspirantes no pasan de un tope.

const (
	echada     = ".echada-" // en el nombre de una carpeta que se está borrando
	maxPedidas = 8
	// semanasAjenas son las semanas que pueden estar por pagar o pagadas hace poco, unas diez, y tres más para las que están de paso: por el tope de cada una, es lo que se guarda como mucho de las aspirantes.
	semanasAjenas = 14
	maxBuenas     = 200
	maxGastos     = 5000
)

// Pide reserva el sitio de una carrera aunque no la abriera un puesto: porque una nota aprobada habla de ella, o porque la nombra una propuesta de cuentas.
func (g *Guarda) Pide(id string) {
	if !reID.MatchString(id) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pedidas = append(slices.DeleteFunc(g.pedidas, func(x string) bool { return x == id }), id)
	g.pedidas = g.pedidas[max(0, len(g.pedidas)-maxPedidas):]
}

func (g *Guarda) pedida(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Contains(g.pedidas, id)
}

// reservada dice si una carrera tiene su sitio, con la cadena que se conoce.
func (g *Guarda) reservada(r *premios.Registros) bool {
	if len(r.Cadena) == 0 {
		return false
	}
	pedida := g.pedida(r.Conf.ID)
	if p, si := g.deAspirante(r); si {
		return pedida || g.entra(r.Conf.ID, p)
	}
	return pedida || g.c.Reservada == nil || g.c.Reservada(r)
}

func (g *Guarda) tieneSitio(id string) bool {
	k := g.carrera(id)
	return g.pedida(id) || k != nil && g.reservada(k.registros())
}

// Peso es cuánto trabajo dice que lleva una carrera de una aspirante, y de qué semana es. Ya es el de cada cuenta que enseñaba antes a la IA de la red.
type Peso struct {
	Semana   uint32
	Ya       map[common.Address]int64
	Todas    int64
	SinSaber bool // todavía no se sabe quién enseñaba antes: puede ser de las primeras, y no se tira nada suyo
}

// pesada es lo último que se supo de una carrera: sumarlo cada vez que se pregunta sería lento.
type pesada struct {
	ultimo string
	cuando time.Time
	p      Peso
	si     bool
}

// deAspirante dice si una carrera no es de la IA de la red, sino de una aspirante, y lo que pesa.
func (g *Guarda) deAspirante(r *premios.Registros) (Peso, bool) {
	if g.c.Aspirante == nil || len(r.Cadena) == 0 {
		return Peso{}, false
	}
	g.pesa.Lock()
	defer g.pesa.Unlock()
	x, hay := g.pesadas[r.Conf.ID]
	if hay && !x.p.SinSaber && x.ultimo == r.Ultimo() && g.c.Ahora().Sub(x.cuando) < g.c.Cada { // en cuanto se sepa, que cuente
		return x.p, x.si
	}
	if len(g.pesadas) > 500 {
		clear(g.pesadas)
	}
	x = pesada{ultimo: r.Ultimo(), cuando: g.c.Ahora()}
	x.p, x.si = g.c.Aspirante(r)
	g.pesadas[r.Conf.ID] = x
	return x.p, x.si
}

// ajena es una carrera de una aspirante al lado de las demás. con es el trabajo de las cuentas que ya enseñaban a la IA de la red y que en ninguna otra de esa semana han hecho más: si el de cada una contara en
// todas, una sola cuenta con historia llenaría con las suyas todos los sitios.
type ajena struct {
	id  string
	p   Peso
	con int64
}

// ajenas son las que se conocen, y esa aunque todavía no esté dentro: primero las que más pesan.
func (g *Guarda) ajenas(id string, p Peso) []ajena {
	l := []ajena{}
	if id != "" {
		l = append(l, ajena{id, p, 0})
	}
	for _, u := range g.Todas() {
		if q, si := g.deAspirante(u.Registros); si && u.Conf.ID != id {
			l = append(l, ajena{u.Conf.ID, q, 0})
		}
	}
	type cuenta struct {
		semana uint32
		quien  common.Address
	}
	donde := map[cuenta]int{} // en cuál ha hecho más cada una
	for i, x := range l {
		for d, n := range x.p.Ya {
			c := cuenta{x.p.Semana, d}
			if j, hay := donde[c]; !hay || n > l[j].p.Ya[d] || n == l[j].p.Ya[d] && x.id < l[j].id {
				donde[c] = i
			}
		}
	}
	for c, i := range donde {
		l[i].con += l[i].p.Ya[c.quien]
	}
	slices.SortFunc(l, func(a, b ajena) int {
		return cmp.Or(cmp.Compare(b.con, a.con), cmp.Compare(b.p.Todas, a.p.Todas), cmp.Compare(a.id, b.id))
	})
	return l
}

// entra dice si una carrera de una aspirante es de las primeras de su semana.
func (g *Guarda) entra(id string, p Peso) bool {
	delante := 0
	for _, x := range g.ajenas(id, p) {
		if x.id == id {
			break
		}
		if x.p.Semana == p.Semana {
			delante++
		}
	}
	return delante < g.l.Ajenas
}

// DeLaSemana son las carreras que cerraron algún paso entre dos momentos y de las que conviene coger enseguida lo aprendido, y comprobarlas: de la IA de la red, tres; de las aspirantes, las que se guardan enteras,
// y no más de las que caben en una semana. Las abre cualquiera: si unas pudieran quitar el turno a otras, con tres vacías nadie examinaría a las demás. Primero, las que más pesan: comprobar una puede tardar horas.
func (g *Guarda) DeLaSemana(desde, hasta int64) (l []Una) {
	suyas := map[string]Una{}
	for _, u := range g.Todas() {
		if !u.Registros.Tiene(desde, hasta) {
			continue
		}
		if p, suya := g.deAspirante(u.Registros); suya && g.entra(u.Conf.ID, p) {
			suyas[u.Conf.ID] = u
		} else if !suya && len(l) < 3 {
			l = append(l, u)
		}
	}
	n := 0
	for _, x := range g.ajenas("", Peso{}) {
		if u, es := suyas[x.id]; es && n < g.l.Ajenas {
			n++
			l = append(l, u)
		}
	}
	return l
}

// sitioAjeno es haySitio para la carrera de una aspirante. Las primeras de cada semana tienen el suyo, y la que sea de ellas entra siempre, aunque esté todo lleno: así, le lleguen por el orden que le lleguen, cada
// puesto acaba con las mismas. Las demás están de paso: al cabo de un rato dejan el sitio a otra. Las que traen trabajo de quien ya enseñaba a la IA de la red no lo dejan por ninguna que no lo traiga.
func (g *Guarda) sitioAjeno(r *premios.Registros, p Peso) (fuera []*carrera, err error) {
	if g.pedida(r.Conf.ID) {
		return nil, nil
	}
	type suelta struct {
		k   *carrera
		con bool
	}
	var l []suelta
	van, entra, con, todas := map[uint32]int{}, false, false, g.ajenas(r.Conf.ID, p)
	for _, x := range todas {
		van[x.p.Semana]++
		dentro := van[x.p.Semana] <= g.l.Ajenas || g.pedida(x.id)
		if x.id == r.Conf.ID {
			entra, con = dentro, x.con > 0 || x.p.SinSaber
		} else if k := g.carrera(x.id); k != nil && !dentro {
			l = append(l, suelta{k, x.con > 0 || x.p.SinSaber})
		}
	}
	if len(todas) > semanasAjenas*g.l.Ajenas { // con la red parada mucho tiempo hay más semanas por pagar: entonces se va la que menos pesa de todas
		for _, x := range slices.Backward(todas) {
			if k := g.carrera(x.id); k != nil && !g.pedida(x.id) && !x.p.SinSaber {
				return []*carrera{k}, nil
			} else if x.id == r.Conf.ID {
				return nil, errMuchas
			}
		}
	}
	if len(l) < 3*g.l.Ajenas {
		return nil, nil
	}
	slices.SortFunc(l, func(a, b suelta) int {
		if a.con != b.con {
			return cmp.Compare(btoi(a.con), btoi(b.con))
		}
		return a.k.visto.Compare(b.k.visto)
	})
	if len(l) > 0 && (entra || con && !l[0].con || con == l[0].con && g.c.Ahora().Sub(l[0].k.visto) >= g.c.Dia/24) {
		return []*carrera{l[0].k}, nil
	}
	return nil, errMuchas
}

// haySitio dice si cabe una carrera nueva y a cuáles hay que echar para que quepa.
func (g *Guarda) haySitio(r *premios.Registros) (fuera []*carrera, err error) {
	if p, si := g.deAspirante(r); si {
		return g.sitioAjeno(r, p)
	}
	g.mu.Lock()
	l := make([]*carrera, 0, len(g.por))
	for _, k := range g.por {
		l = append(l, k)
	}
	g.mu.Unlock()
	l = slices.DeleteFunc(l, func(k *carrera) bool { _, si := g.deAspirante(k.registros()); return si })
	var sueltas []*carrera
	suyas := 0
	quien, _, _ := r.Abrio()
	for _, k := range l {
		x := k.registros()
		if !g.reservada(x) {
			sueltas = append(sueltas, k)
		} else if q, _, ok := x.Abrio(); ok && q == quien {
			suyas++
		}
	}
	slices.SortFunc(sueltas, func(a, b *carrera) int { return a.visto.Compare(b.visto) })
	llena := g.l.Carreras > 0 && len(l) >= g.l.Carreras
	switch {
	case g.reservada(r):
		if g.l.Seguidas > 0 && suyas >= g.l.Seguidas {
			return nil, fmt.Errorf("%w: la misma cuenta ha abierto ya %d", errMuchas, suyas)
		}
		if llena && len(sueltas) == 0 {
			return nil, errMuchas
		}
		if llena {
			return sueltas[:1], nil
		}
	case llena || len(sueltas) >= g.l.Sueltas:
		if len(sueltas) == 0 || g.c.Ahora().Sub(sueltas[0].visto) < g.c.Dia/24 {
			return nil, errMuchas
		}
		return sueltas[:1], nil
	}
	return nil, nil
}

// echar quita una carrera. Con g.mu tomado. Quien estuviera copiándola ve que su carpeta ya no está y lo deja: no se le espera.
func (g *Guarda) echar(k *carrera, por string) {
	if g.por[k.conf.ID] != k {
		return
	}
	delete(g.por, k.conf.ID)
	g.log.Info("quito los registros de una carrera", "carrera", k.conf.ID, "motivo", por)
	fuera := fmt.Sprintf("%s%s%08x", k.dir, echada, rand.Uint32())
	if os.Rename(k.dir, fuera) != nil {
		fuera = k.dir
	}
	os.RemoveAll(fuera)
	for _, x := range k.cadenas()[1:] {
		os.RemoveAll(x.dir)
	}
}

// cabeAjeno es hacerHueco para una carrera de una aspirante: tienen su propio tope, y no quitan nada a nadie.
func (g *Guarda) cabeAjeno(n int64) error {
	g.mu.Lock()
	ocupan, apurada := g.ajeno, g.apurada
	g.mu.Unlock()
	if g.l.Ajeno > 0 && ocupan+n > g.l.Ajeno || apurada {
		return fmt.Errorf("%w: las carreras de aspirantes ya ocupan %d MB, y este servidor no les deja más", errLleno, ocupan>>20)
	}
	return g.cabe(n+g.tope()/10, false) // si llenaran hasta el borde, cada poco habría que quitar lo suyo
}

// conHistoria dice si en una carrera de una aspirante enseña alguien que ya enseñaba a la IA de la red, y que no está enseñando más en otra.
func (g *Guarda) conHistoria(r *premios.Registros) bool {
	p, si := g.deAspirante(r)
	return si && len(p.Ya) > 0 && slices.ContainsFunc(g.ajenas(r.Conf.ID, p), func(x ajena) bool { return x.id == r.Conf.ID && x.con > 0 })
}

// quitarAjenas hace sitio para n bytes con lo que escribieron los equipos de las aspirantes: primero, los de las que tienen menos trabajo. cuales: de cuáles se puede; nil, de todas, porque es para la IA de la red.
func (g *Guarda) quitarAjenas(n int64, cuales func(ajena) bool) (algo bool) {
	for _, x := range slices.Backward(g.ajenas("", Peso{})) {
		if n <= 0 {
			break
		}
		k := g.carrera(x.id)
		if k == nil || cuales != nil && !cuales(x) {
			continue
		}
		quitado := g.vaciar(k)
		if n -= quitado; quitado > 0 {
			algo = true
			g.log.Warn("quito lo que escribieron los equipos de una aspirante: hace falta el sitio para otra carrera", "carrera", x.id, "mb", quitado>>20)
		}
	}
	return algo
}

// vaciar quita de una carrera de una aspirante lo que escribieron los equipos, y los ejercicios, que pueden ocupar tanto como ellos, y dice cuánto era. La cadena se queda.
func (g *Guarda) vaciar(k *carrera) (quitado int64) {
	d := filepath.Join(k.dir, premios.DRespuestas)
	l, _ := os.ReadDir(d)
	rutas := []string{filepath.Join(k.dir, premios.FBanco)}
	for _, x := range l {
		rutas = append(rutas, filepath.Join(d, x.Name()))
	}
	for _, r := range rutas {
		if i, err := os.Stat(r); err == nil && os.Remove(r) == nil {
			quitado += i.Size()
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if quitado > 0 {
		k.tiene = tenido{}
	}
	g.ocupa, g.ajeno = g.ocupa-quitado, g.ajeno-quitado
	return quitado
}

// topeSuelta son los bytes de cadena que se guardan de una carrera: los mismos de todas las que no tienen sitio reservado y de las de las aspirantes, y bastante más de las que abrió un puesto.
func (g *Guarda) topeSuelta(r *premios.Registros) int64 {
	n := g.l.Suelta
	if _, ajena := g.deAspirante(r); !ajena && g.reservada(r) {
		n = g.l.Cadena
	}
	if n <= 0 {
		return math.MaxInt64
	}
	return n
}

// errLarga: de esa carrera ya no se guarda más cadena.
var errLarga = errors.New("la cadena de esa carrera es demasiado larga para guardarla entera")

// conCopia dice con cuántos apuntes se queda una cadena que no cabe entera: hasta el último paso del que su mesa guarda copia de lo aprendido. De los demás no lo puede dar nadie cuando ya va por otro, y sin
// eso no hay examen. Con la misma cadena sale lo mismo en todos los puestos, pregunten cuando pregunten: si cada uno cortara donde le pillase, no habría cinco que pidieran examinar lo mismo.
//
// pasos dice de cada apunte si es un paso.
func (k *carrera) conCopia(pasos []bool) int {
	var x struct {
		Ajustes struct {
			Cada int `json:"copia_cada"`
		} `json:"ajustes"`
	}
	if b, err := os.ReadFile(filepath.Join(k.dir, premios.FAjustes)); err != nil || json.Unmarshal(b, &x) != nil || x.Ajustes.Cada < 1 {
		x.Ajustes.Cada = 15 // lo de siempre (mejora/enjambre/mesa.py)
	}
	n, paso := len(pasos), 0
	for i, es := range pasos {
		if es {
			if paso++; paso%x.Ajustes.Cada == 0 {
				n = i + 1
			}
		}
	}
	return n
}

func sonPasos(r *premios.Registros) []bool {
	l := make([]bool, len(r.Cadena))
	for i, e := range r.Cadena {
		l[i] = e.Paso
	}
	return l
}

func ultimoMs(r *premios.Registros) int64 { return r.Cadena[len(r.Cadena)-1].Ms }

// semanaCerrada dice si ya se han cerrado las cuentas de la semana de una carrera.
func (g *Guarda) semanaCerrada(r *premios.Registros) bool {
	l, _ := g.necesidades()
	return len(l) > 0 && !slices.ContainsFunc(l, func(n Necesidad) bool { return n.Pagada == nil || !n.Pagada(ultimoMs(r)) })
}

// cabeCadenaAjena es cabeCadena para una de una aspirante. Entre todas tienen su propio tope, firme cuentas este servidor o no: si no caben, se van las que menos pesan, y la que no pesa más que ellas no crece.
func (g *Guarda) cabeCadenaAjena(k *carrera, r *premios.Registros, n int64) error {
	if g.l.CadenasAjenas <= 0 {
		return nil
	}
	g.hueco.Lock()
	defer g.hueco.Unlock()
	ocupa := func(k *carrera) int64 {
		if i, err := os.Stat(filepath.Join(k.dir, premios.FApuntes)); err == nil {
			return i.Size()
		}
		return 0
	}
	p, _ := g.deAspirante(r)
	n += ocupa(k)
	var detras, cerradas []*carrera
	pasada, vieja, todas := false, g.semanaCerrada(r), g.ajenas(r.Conf.ID, p)
	conocida := slices.ContainsFunc(todas, func(x ajena) bool { return x.id == r.Conf.ID && x.con > 0 })
	for _, x := range todas {
		y := g.carrera(x.id)
		if x.id == r.Conf.ID {
			pasada = true
			continue
		} else if y == nil {
			continue
		}
		switch cerrada := g.semanaCerrada(y.registros()); {
		case cerrada && !vieja && (conocida || x.con == 0 && !x.p.SinSaber): // una inventada no quita las de quien ya enseñaba: con unas cuantas se borraría en todas partes con qué repetir las cuentas de una aspirante
			cerradas = append(cerradas, y)
		case cerrada == vieja && pasada && !x.p.SinSaber:
			detras = append(detras, y)
		default:
			n += ocupa(y)
		}
	}
	if n > g.l.CadenasAjenas {
		return errLleno
	}
	// Las de semanas ya cerradas solo se guardan por si alguien quiere repetir las cuentas: son las primeras que se van, y antes las más viejas. Si contaran como las demás, con mucha gente enseñando la de la semana
	// que empieza, que todavía pesa poco, no podría crecer.
	slices.SortStableFunc(cerradas, func(a, b *carrera) int { return cmp.Compare(ultimoMs(b.registros()), ultimoMs(a.registros())) })
	detras = append(detras, cerradas...)
	for i, y := range detras { // caben las primeras de las que pesan menos; de ahí en adelante, ninguna
		if n += ocupa(y); n <= g.l.CadenasAjenas {
			continue
		}
		g.mu.Lock()
		for _, z := range detras[i:] {
			g.echar(z, "hace falta su memoria para la de otra aspirante")
			if slices.Contains(cerradas, z) {
				g.sobran[z.conf.ID] = true // que no se vuelva a bajar en la vuelta siguiente
			}
		}
		g.mu.Unlock()
		break
	}
	return nil
}

// --- Con quién se pierde el tiempo ---

// esBuena dice si esa dirección ha traído algo nuevo, en esta vuelta o en la de antes, de alguna carrera de las que tienen su sitio. Que la enseñe no basta: lo de otros lo repite cualquiera.
func (g *Guarda) esBuena(u string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.buenas[u]
	return ok && !t.Before(g.previa)
}

func (g *Guarda) apuntarBuena(u string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.buenas) >= maxBuenas {
		for k, t := range g.buenas {
			if t.Before(g.previa) || len(g.buenas) >= maxBuenas {
				delete(g.buenas, k)
			}
		}
	}
	g.buenas[u] = g.c.Ahora()
}

// bajado es lo que se lleva leído de un sitio en una visita, y cuánto de eso no era lo que tenía que ser.
type bajado struct {
	red           string // desde qué red contesta: se sabe al conectar, y no se le puede mentir con otro nombre
	fija          bool   // no es la red, sino la dirección de un puesto
	aparte        bool   // fuente.aparte
	total, enVano int64
	nuevo         int64 // y lo que se ha guardado, que aquí no estaba
}

// cuenta en la que se apunta lo que se baja en balde.
func (b *bajado) cuenta() string {
	if b.aparte {
		return b.red + " aparte"
	}
	return b.red
}

func (b *bajado) oir(ctx context.Context) context.Context {
	if b == nil {
		return ctx
	}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		s := i.Conn.RemoteAddr().String()
		if ap, err := netip.ParseAddrPort(s); err == nil && !ap.Addr().IsLoopback() { // en las pruebas, cada puerto de esta máquina es un sitio distinto
			a := ap.Addr().Unmap()
			n := 48
			if a.Is4() {
				n = 24
			}
			p, _ := a.Prefix(n)
			s = p.String()
		}
		if !b.fija {
			b.red = s
		}
	}})
}

type contado struct {
	r io.Reader
	n *int64
}

func (c contado) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

func (b *bajado) contar(r io.Reader) io.Reader {
	if b == nil {
		return r
	}
	return contado{r, &b.total}
}

// deBalde hace una petición y, si sale mal o no es lo que tenía que ser, apunta lo bajado como tiempo perdido.
func (f fuente) deBalde(pedir func() ([]byte, error)) ([]byte, error) {
	if f.va == nil {
		return pedir()
	}
	antes := f.va.total
	b, err := pedir()
	if err != nil {
		f.va.enVano += f.va.total - antes
	}
	return b, err
}

type gasto struct {
	desde time.Time
	bytes int64
}

var errBasta = errors.New("de esa red ya se ha bajado hoy demasiado que no servía")

func (g *Guarda) redDe(base string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.redes[base]
}

// aguanta dice si todavía se puede bajar algo de ahí.
func (g *Guarda) aguanta(b *bajado) error {
	if b == nil || g.l.EnBalde <= 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if x := g.gastos[b.cuenta()]; x != nil && g.c.Ahora().Sub(x.desde) < g.c.Dia && x.bytes >= g.l.EnBalde {
		return errBasta
	}
	return nil
}

// cargar apunta a esa red lo que se ha bajado en balde: todo, si la carrera no tiene su sitio; si lo tiene, solo lo que no era lo que decía.
func (g *Guarda) cargar(base string, b *bajado, reservada bool) {
	if b.red != "" && g.l.EnBalde > 0 {
		g.mu.Lock()
		if len(g.redes) >= maxGastos {
			clear(g.redes)
		}
		g.redes[base] = b.red
		g.mu.Unlock()
	}
	n := b.total
	if reservada {
		n = b.enVano
	}
	if n == 0 || b.red == "" || g.l.EnBalde <= 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.gastos[b.cuenta()]
	if x == nil || g.c.Ahora().Sub(x.desde) >= g.c.Dia {
		if len(g.gastos) >= maxGastos {
			clear(g.gastos)
		}
		x = &gasto{desde: g.c.Ahora()}
		g.gastos[b.cuenta()] = x
	}
	x.bytes += n
}

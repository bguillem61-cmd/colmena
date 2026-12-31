package asiento

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"sync"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// Las aspirantes (interno/aspirantes) son otras IA a las que enseña quien quiere. Lo suyo va aparte de lo de la IA de la red: si a una le falta algo, o alguien la rompe a propósito, lo de la red sale igual.

// Conocidas busca una por su nombre: de las que trae el programa, de las que ha nombrado una vigencia y de las que da f, que puede ser nil.
func Conocidas(r *libro.Reglas, f aspirantes.Fuente) func(string) (aspirantes.Aspirante, bool) {
	return func(nombre string) (aspirantes.Aspirante, bool) {
		if a, dentro := aspirantes.Dentro().De(nombre); dentro {
			return a, true
		}
		for _, v := range r.Vigencias() {
			if v.Aspirante == nombre && v.Suyo.Receta != "" {
				return v.Suyo, true
			}
		}
		if f == nil {
			return aspirantes.Aspirante{}, false
		}
		return f.De(nombre)
	}
}

// deCadaUna busca la carrera de cada aspirante en una semana, contando solo lo cerrado hasta una hora, en milésimas: la que vale y tiene más trabajo comprobado. falta dice de cuáles no se puede saber
// todavía, y por qué. La IA que tenía entonces la red no es una aspirante.
func deCadaUna(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, corte int64, semana comprobar) (por map[string]candidata, falta map[string]error, err error) {
	ia, _, err := c.deLaRed(e)
	if err != nil {
		return nil, nil, err
	}
	desde, hasta, _ := tramoDe(reglas, e)
	por, falta = map[string]candidata{}, map[string]error{}
	for _, u := range g.Todas() {
		r, suya := u.Registros.Antes(corte), u.Conf.Aspirante
		if suya == ia || suya == "" || !r.Tiene(desde, hasta) {
			continue
		}
		s, err := semanaDe(ctx, c, r, e, desde, hasta, semana)
		switch {
		case err != nil:
			falta[suya] = errors.Join(falta[suya], fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err))
		case s != nil && (por[suya].s == nil || mejorQue(s, por[suya].s)):
			por[suya] = candidata{r, s}
		}
	}
	return por, falta, nil
}

// comprobar da lo que se enseñó en una carrera entre dos momentos: haciéndolo ahora, que puede tardar horas (carreras.Guarda.Semana), o solo si ya está hecho.
type comprobar func(ctx context.Context, id, ultimo string, desde, hasta int64) (*carreras.Semana, error)

func siHecha(g *carreras.Guarda) comprobar {
	return func(_ context.Context, id, ultimo string, desde, hasta int64) (*carreras.Semana, error) {
		return g.Hecha(id, ultimo, desde, hasta)
	}
}

// semanaDe es lo que se enseñó en una carrera de una aspirante. nil: esa carrera no vale. El error es que no se puede saber.
func semanaDe(ctx context.Context, c Comienzos, r *premios.Registros, e uint32, desde, hasta int64, semana comprobar) (*carreras.Semana, error) {
	if por, err := c.deAspirante(r); err != nil || por != "" {
		return nil, err
	}
	if err := c.Vale(ctx, r, e); errors.Is(err, ErrFaltaLaAnterior) || errors.Is(err, errNoSeSabe) {
		return nil, err
	} else if err != nil {
		return nil, nil
	}
	s, err := semana(ctx, r.Conf.ID, r.Ultimo(), desde, hasta)
	if errors.Is(err, carreras.ErrNoCuadra) {
		return nil, nil
	}
	return s, err
}

// PesoDe dice si una carrera no es de la IA de la red, sino de una aspirante, y cuánto trabajo dice su cadena que lleva: con eso se decide cuáles se guardan (carreras.Config, Aspirante). ensenaban dice si una
// cuenta ya enseñaba a la IA de la red antes de una semana; nil = no se sabe de ninguna.
func PesoDe(r *libro.Reglas, ensenaban func(e uint32) map[common.Address]int64) func(*premios.Registros) (carreras.Peso, bool) {
	return func(x *premios.Registros) (p carreras.Peso, si bool) {
		e, ok := r.EpocaEn(x.Cadena[0].Ms / 1000)
		if ia, err := r.Aspirante(e); !ok || err != nil || x.Conf.Aspirante == ia {
			return p, false
		}
		var antes map[common.Address]int64
		if ensenaban != nil {
			antes = ensenaban(e)
		}
		p.Semana = e
		for d, n := range x.Dichas() {
			if p.Todas += n; antes[d] > 0 {
				p.Con += n
			}
		}
		return p, true
	}
}

// Ensenaban es la historia de enseñar de una semana, si este puesto ya la sabe.
func (a *Asiento) Ensenaban(e uint32) map[common.Address]int64 {
	a.ensenaban.mu.Lock()
	defer a.ensenaban.mu.Unlock()
	return a.ensenaban.m[e].de
}

// DeAspirante es lo que hay que examinar de una aspirante en una semana.
type DeAspirante struct {
	Aspirante string
	Examinable
}

const (
	// maxExaminadas son las aspirantes que se examinan en una semana.
	maxExaminadas = 3
	// minCuentas con trabajo comprobado que hacen falta para examinar a una.
	minCuentas = 2
)

// ParaExaminarAspirantes dice qué aspirantes se examinan de una semana, con lo que hubiera cerrado a esa hora (Unix). A todos los puestos les sale lo mismo. Van primero las que enseñan quienes ya enseñaban
// a la IA de la red, porque cuentas nuevas se hacen las que se quieran; después, las que tienen más trabajo. No espera a que se comprueben sus registros, que puede tardar horas: lo encarga (pasoAspirantes) y,
// mientras, da ErrTodavia.
func (a *Asiento) ParaExaminarAspirantes(ctx context.Context, e uint32, hora int64) ([]DeAspirante, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil
	}
	if err := a.sabeIA(ctx, e); err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	if a.c.Carreras.Mirado() < a.preguntarDesde(hora*1000) {
		return nil, ErrTodavia
	}
	h, err := a.historiaDeEnsenar(ctx, e)
	if err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	a.encargos.pon(e, hora)
	por, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, hora*1000, siHecha(a.c.Carreras))
	if err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	if len(falta) > 0 && a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia {
		return nil, errors.Join(append(slices.Collect(maps.Values(falta)), ErrTodavia)...)
	}
	type una struct {
		DeAspirante
		conHistoria, todas int64
	}
	var l []una
	for ia, k := range por {
		u, _ := a.c.Carreras.La(k.r.Conf.ID)
		x := a.UltimoPaso(u.Registros, e, hora)
		if falta[ia] != nil || x == nil || len(k.s.Unidades) < minCuentas {
			continue
		}
		y := una{DeAspirante{ia, Examinable{Carrera: k.r.Conf.ID, Apunte: x.ID, Huella: x.Huella, Unidades: k.s.Unidades}}, 0, k.s.T}
		for d, n := range k.s.Unidades {
			if h.de[d] > 0 {
				y.conHistoria += n
			}
		}
		l = append(l, y)
	}
	slices.SortFunc(l, func(a, b una) int {
		return cmp.Or(cmp.Compare(b.conHistoria, a.conHistoria), cmp.Compare(b.todas, a.todas), cmp.Compare(a.Aspirante, b.Aspirante))
	})
	var r []DeAspirante
	for _, x := range l[:min(len(l), maxExaminadas)] {
		r = append(r, x.DeAspirante)
	}
	return r, nil
}

// --- La que cobra ---

// codAspirante: un puesto no está de acuerdo con lo que dice una propuesta de la aspirante que cobra, o no lo puede comprobar. Pasados diasRegistros, quien propone lo hace sin ella.
const codAspirante = "aspirante"

// laQueCobra es la aspirante que cobra una semana. Con todo a cero, ninguna.
type laQueCobra struct {
	x     *tipos.EnsenadoAspirante
	d     *libro.DeAspirante
	visto int64 // desde cuándo se tiene todo, en milésimas
	falta error // no se puede saber: falta un fichero, una nota o unos registros
}

// miraAspirantes es lo que hace falta para saber cuál cobra. Lo tiene un puesto, y también quien rehace las cuentas desde fuera.
type miraAspirantes struct {
	dir         string // la carpeta que hay que borrar al acabar, si es de paso
	r           *libro.Reglas
	g           *carreras.Guarda
	c           Comienzos
	semana      comprobar
	ademas      string                                                // una de la que se habla en unas cuentas o en una propuesta: que se mire su nota, la conozca quien mira o no
	conNota     func(ctx context.Context, e uint32) ([]string, error) // las que pueden tener una nota aprobada de esa semana
	historia    func(ctx context.Context, e uint32) (quienEnsenaba, error)
	presupuesto func(ctx context.Context, e uint32) (*big.Int, error)
}

// notasDe son las notas aprobadas a tiempo de las aspirantes que superan a la IA de la red en una semana: primero la que más, y si empatan, la de menor nombre.
func (m miraAspirantes) notasDe(ctx context.Context, e uint32) (l []*notas.Aprobada, err error) {
	ia, err := m.r.Aspirante(e)
	if err != nil {
		return nil, err
	}
	nombres, err := m.conNota(ctx, e)
	if err != nil {
		return nil, err
	}
	nombres = append(nombres, m.ademas)
	slices.Sort(nombres)
	for _, x := range slices.Compact(nombres) {
		if x == "" || x == ia {
			continue
		}
		n, err := m.c.NotaDe(ctx, x, e)
		if err != nil {
			return nil, fmt.Errorf("la nota de la aspirante %.12s…: %w", x, err)
		}
		if n != nil && n.Supera > 0 {
			l = append(l, n)
		}
	}
	slices.SortStableFunc(l, func(a, b *notas.Aprobada) int { return cmp.Compare(b.Supera, a.Supera) })
	return l, nil
}

// cobra dice cuál cobra una semana y con qué. red es lo que se paga por enseñar a la IA de la red. Su carrera cuenta hasta el último apunte de antes de que se cierre la entrega o, si es esa, hasta el que dicen
// unas cuentas o una propuesta.
func (m miraAspirantes) cobra(ctx context.Context, e uint32, red *libro.Ensenanza, dicen *tipos.EnsenadoAspirante) (q laQueCobra) {
	l, err := m.notasDe(ctx, e)
	if err != nil || len(l) == 0 {
		return laQueCobra{falta: err}
	}
	n, otra := l[0], int64(0)
	if len(l) > 1 {
		otra = l[1].Supera
	}
	// Se paga lo que ha aprendido aquí, y solo por encima de la siguiente: así copiar lo de otra no da nada.
	mejora, err := notas.SinLoYaDicho(ctx, n, func(ctx context.Context, w uint32) (*notas.Aprobada, error) { return m.c.NotaDe(ctx, n.Aspirante, w) })
	if err != nil {
		return laQueCobra{falta: err}
	}
	if mejora = min(mejora, n.Supera-otra, libro.MaxMejora); mejora <= 0 {
		return q
	}
	h, err := m.historia(ctx, e)
	if err != nil || !h.hay {
		return laQueCobra{falta: err}
	}
	desde, hasta, corte := tramoDe(m.r, e)
	u, ok := m.g.La(n.Carrera)
	pasa := func(r *premios.Registros, apunte string) bool { _, si := r.Hasta(apunte); return si }
	if !ok || !pasa(u.Registros.Antes(corte), n.Apunte) || dicen != nil && dicen.Carrera == n.Carrera && !pasa(u.Registros.Antes(corte), dicen.Ultimo) {
		return laQueCobra{falta: fmt.Errorf("no están enteros los registros de la carrera %.12s…, que es la de la nota de la aspirante %.12s…", n.Carrera, n.Aspirante)}
	}
	r := u.Registros.Antes(corte)
	if dicen != nil && dicen.Carrera == n.Carrera {
		if r, _ = r.Hasta(dicen.Ultimo); !pasa(r, n.Apunte) {
			return q // ni siquiera llega a lo que se examinó
		}
	}
	if r.Conf.Aspirante != n.Aspirante {
		return q
	}
	s, err := semanaDe(ctx, m.c, r, e, desde, hasta, m.semana)
	if err != nil || s == nil {
		return laQueCobra{falta: err}
	}
	q.x = &tipos.EnsenadoAspirante{ID: n.Aspirante, Carrera: s.Carrera, Ultimo: s.Ultimo, Nota: n.Sha256}
	q.d = &libro.DeAspirante{Aspirante: n.Aspirante, Carrera: s.Carrera, Ultimo: s.Ultimo, Nota: n.Sha256, Mejora: mejora, Unidades: s.Unidades, Semana: h.e, Antes: h.de}
	q.visto = max(s.Visto, u.VistoHasta(len(r.Cadena)))
	p, err := m.presupuesto(ctx, e)
	if err != nil {
		return laQueCobra{falta: err}
	}
	con := libro.Ensenanza{}
	if red != nil {
		con = *red
	}
	if con.Aspirante = q.d; !m.r.Cobra(p, &con) { // no se crearía nada: es como si no la hubiera
		return laQueCobra{}
	}
	return q
}

// miraAspirantes es con qué lo mira este puesto.
func (a *Asiento) miraAspirantes() miraAspirantes {
	return miraAspirantes{r: a.r, g: a.c.Carreras, semana: siHecha(a.c.Carreras), c: a.comienzos(), historia: a.historiaDeEnsenar, conNota: func(ctx context.Context, e uint32) ([]string, error) {
		if a.c.Red.Contratos.Registro == "" || a.c.Cadena == nil || a.c.Traer == nil {
			return nil, nil // en esta red no hay notas
		}
		return conNota(ctx, a.r, a.c.Cadena, a.c.Traer, a.c.Carreras, &a.anunciadas, e)
	}, presupuesto: func(ctx context.Context, e uint32) (*big.Int, error) {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		defer fin()
		return a.c.Cadena.Presupuesto(c, e)
	}}
}

// anunciadas son las aprobaciones que se han anunciado en la cadena, por orden, y lo que se sabe de las que son la nota de una aspirante.
type anunciadas struct {
	mu sync.Mutex
	l  []anunciada
}

type anunciada struct {
	caduca    int64
	clave     [32]byte
	sha, uri  string
	leida     bool
	aspirante string // vacío si es otra cosa
}

// conNota da los nombres de las aspirantes que pueden tener una nota aprobada de una semana: las que tienen aquí alguna carrera de esa semana y las de las aprobaciones que se anunciaron entonces. Con lo segundo
// a todos les sale la misma lista, conozcan o no a esas aspirantes.
func conNota(ctx context.Context, r *libro.Reglas, k cadena.Lector, traer vigencias.Traer, g *carreras.Guarda, v *anunciadas, e uint32) (l []string, err error) {
	desde, hasta, _ := tramoDe(r, e)
	for _, u := range g.Todas() {
		if u.Conf.Aspirante != "" && u.Registros.Tiene(desde, hasta) {
			l = append(l, u.Conf.Aspirante)
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	nuevas, err := k.Acciones(c, len(v.l))
	if err != nil {
		return nil, fmt.Errorf("no puedo leer qué notas se han aprobado: %w", err)
	}
	for _, x := range nuevas {
		y := anunciada{caduca: x.Caduca, leida: true}
		if metodo, args, ok := cadena.LeerDatos("Registro", x.Datos); ok && metodo == "aprobar" {
			sha := args[1].([32]byte)
			y.clave, y.sha, y.uri, y.leida = args[0].([32]byte), hex.EncodeToString(sha[:]), args[2].(string), false
		}
		v.l = append(v.l, y)
	}
	for i := range v.l {
		x := &v.l[i]
		if x.caduca < r.FinEpoca(e) || x.caduca >= r.Madura(e) {
			continue // la nota de una semana se anuncia cuando ha acabado y se aprueba antes de cerrar sus cuentas
		}
		if !x.leida {
			b, err := vigencias.Pedir(c, traer, x.sha, "")
			if err != nil && x.uri != "" {
				b, err = vigencias.Pedir(c, traer, x.sha, x.uri)
			}
			if err != nil {
				continue // de lo que no aparece no se sabe ni lo que era. Si llegó a aprobarse, lo tienen las puertas de quienes lo firmaron
			}
			if n, err := notas.Leer(b); err == nil && x.clave == notas.ClaveDe(n.Aspirante, n.Semana) {
				x.aspirante = n.Aspirante
			}
			x.leida = true
		}
		if x.aspirante != "" {
			l = append(l, x.aspirante)
		}
	}
	return l, nil
}

// miAspirante es la que cobra una semana según este puesto. Si falta algo para saberlo, espera lo mismo que a los registros de la IA de la red, y después se cierra sin ella: lo de la IA de la red no espera a
// una aspirante.
func (a *Asiento) miAspirante(ctx context.Context, e uint32, red eleccion) (laQueCobra, error) {
	q := a.miraAspirantes().cobra(ctx, e, red.ensenanza(), nil)
	if q.falta != nil && a.ahora().Unix() < a.esperoHasta(e) {
		return q, fmt.Errorf("espero a poder comprobar qué aspirante cobra en la época %d: %w", e, q.falta)
	}
	return q, nil
}

// revisarAspirante comprueba lo que dice una propuesta de la aspirante que cobra. Lo demás ya está revisado: red es lo que se paga por la IA de la red.
func (a *Asiento) revisarAspirante(ctx context.Context, e uint32, y *tipos.EnsenadoAspirante, red eleccion, quien int, cuando time.Time) (laQueCobra, error) {
	m := a.miraAspirantes()
	if y == nil {
		if cuando.Unix() >= a.esperoHasta(e) {
			return laQueCobra{}, nil
		}
		q := m.cobra(ctx, e, red.ensenanza(), nil)
		switch {
		case q.falta != nil:
			return q, no(http.StatusServiceUnavailable, codAspirante, "Este puesto todavía no puede comprobar qué aspirante cobra: %v.", q.falta)
		case q.x != nil && q.visto <= cuando.Add(-a.t.Gracia).UnixMilli():
			z := no(http.StatusConflict, codAspirante, "La propuesta no paga a la aspirante %.12s…, y aquí consta que cobra.", q.x.ID)
			z.IDs = []string{q.x.Carrera}
			return q, z
		}
		return laQueCobra{}, nil
	}
	for _, s := range []string{y.ID, y.Carrera, y.Ultimo, y.Nota} {
		if !libro.EsID(s) {
			return laQueCobra{}, no(http.StatusBadRequest, "ensenado", "La propuesta no dice bien qué aspirante cobra.")
		}
	}
	m.ademas = y.ID
	if _, err := a.hasta(ctx, &tipos.Ensenado{Carrera: y.Carrera, Ultimo: y.Ultimo}, quien); err != nil {
		return laQueCobra{}, no(http.StatusServiceUnavailable, codAspirante, "Este puesto no consigue los registros de la aspirante: %v.", err)
	}
	q := m.cobra(ctx, e, red.ensenanza(), y)
	for _, i := range ordenDesde(quien) { // si su carrera sigue a otra que aquí no está, la tendrá quien propone, o los demás
		var f laAnterior
		if !errors.As(q.falta, &f) {
			break
		}
		if i != a.yo && a.pedirCarrera(ctx, i, f.carrera) == nil {
			q = m.cobra(ctx, e, red.ensenanza(), y)
		}
	}
	if errors.Is(q.falta, carreras.ErrSinComprobar) {
		desde, hasta, _ := tramoDe(a.r, e)
		a.encargos.una(encargo{y.Carrera, y.Ultimo, desde, hasta})
	}
	switch {
	case q.falta != nil:
		return q, no(http.StatusServiceUnavailable, codAspirante, "Este puesto no puede comprobar qué aspirante cobra: %v.", q.falta)
	case q.x == nil:
		return q, no(http.StatusConflict, codAspirante, "Para este puesto, esa semana no cobra ninguna aspirante.")
	case *q.x != *y:
		return q, no(http.StatusConflict, codAspirante, "Para este puesto, la aspirante que cobra esa semana es la %.12s…, con la carrera %.12s….", q.x.ID, q.x.Carrera)
	}
	// ¿Es ese el último apunte? Lo que se ha sabido hace un momento no es motivo para negarse.
	_, _, corte := tramoDe(a.r, e)
	u, _ := a.c.Carreras.La(y.Carrera)
	r, _ := u.Registros.Hasta(y.Ultimo)
	if n := len(r.Cadena); len(u.Registros.Antes(corte).Cadena) > n {
		if v := u.VistoHasta(n + 1); v > 0 && v <= cuando.Add(-a.t.Gracia).UnixMilli() {
			z := no(http.StatusConflict, codAspirante, "A la propuesta le faltan los últimos apuntes de la carrera %.12s…, que es la de la aspirante que cobra.", y.Carrera)
			z.IDs = []string{y.Carrera}
			return q, z
		}
	}
	return q, nil
}

// encargos es lo que hay que comprobar: las semanas de las que se ha pedido qué aspirantes se examinan, con la hora hasta la que cuenta lo de cada una, y las carreras de las que habla una propuesta.
type encargos struct {
	mu sync.Mutex
	m  map[uint32]int64
	l  []encargo
}

type encargo struct {
	carrera, ultimo string
	desde, hasta    int64
}

func (x *encargos) una(y encargo) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !slices.Contains(x.l, y) && len(x.l) < tipos.NumPuestos {
		x.l = append(x.l, y)
	}
}

func (x *encargos) pon(e uint32, hora int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[uint32]int64{}
	}
	x.m[e] = hora
}

func (x *encargos) toma() (m map[uint32]int64, l []encargo) {
	x.mu.Lock()
	defer x.mu.Unlock()
	m, l, x.m, x.l = x.m, x.l, nil, nil
	return m, l
}

// pasoAspirantes comprueba los registros de las aspirantes: los que hacen falta para examinarlas y los de la que cobra. Va aparte, porque puede tardar horas y lo de la IA de la red no espera.
func (a *Asiento) pasoAspirantes(ctx context.Context) {
	if !a.ensena() || a.c.Carreras == nil || a.yo == SinPuesto {
		return
	}
	a.seguro("aspirantes", func() error {
		semanas, sueltas := a.encargos.toma()
		for _, x := range sueltas {
			if _, err := a.c.Carreras.Semana(ctx, x.carrera, x.ultimo, x.desde, x.hasta); err != nil {
				a.reg.Debug("no se puede comprobar la carrera de una propuesta", "carrera", x.carrera, "error", err)
			}
		}
		for e, hora := range semanas {
			if _, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, hora*1000, a.c.Carreras.Semana); err != nil {
				return err
			} else if len(falta) > 0 {
				a.reg.Debug("a los registros de alguna aspirante les falta algo", "epoca", e, "falta", errors.Join(slices.Collect(maps.Values(falta))...))
			}
		}
		if a.c.Cadena == nil || !a.lista.Load() {
			return nil
		}
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		proxima, err := a.c.Cadena.ProximaEpoca(c)
		fin()
		if err != nil {
			return err
		}
		m := a.miraAspirantes()
		m.semana = a.c.Carreras.Semana
		for e := proxima; a.ahora().Unix() >= a.r.CierreEntrega(e); e++ {
			if l, err := a.elegir(ctx, e); err != nil {
				return err
			} else if q := m.cobra(ctx, e, l.ensenanza(), nil); q.falta != nil {
				a.reg.Debug("todavía no se sabe qué aspirante cobra", "epoca", e, "falta", q.falta)
			}
		}
		return nil
	})
}

// quienEnsenaba es la historia de enseñar: las unidades de cada cuenta en la última semana en la que se pagó por enseñar a la IA de la red, siete o más antes. Es lo único que no se puede fabricar para
// apoyar a una aspirante.
type quienEnsenaba struct {
	hay bool
	e   uint32
	de  map[common.Address]int64
}

// ensenabanEn recuerda la de cada semana.
type ensenabanEn struct {
	mu sync.Mutex
	m  map[uint32]quienEnsenaba
}

func (a *Asiento) historiaDeEnsenar(ctx context.Context, e uint32) (quienEnsenaba, error) {
	h, err := a.buscarHistoriaDeEnsenar(ctx, e)
	if err == nil {
		a.ensenaban.mu.Lock()
		defer a.ensenaban.mu.Unlock()
		if a.ensenaban.m == nil || len(a.ensenaban.m) > 100 {
			a.ensenaban.m = map[uint32]quienEnsenaba{}
		}
		a.ensenaban.m[e] = h
	}
	return h, err
}

func (a *Asiento) buscarHistoriaDeEnsenar(ctx context.Context, e uint32) (quienEnsenaba, error) {
	return historiaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) {
		r, err := a.cuentasPagadas(ctx, w)
		if errors.Is(err, errSinPagar) {
			return nil, nil
		}
		return r, err
	})
}

// historiaDeEnsenar la busca con lo que da pagadas de cada semana: sus cuentas, o nil si no se pagó nada.
func historiaDeEnsenar(e uint32, pagadas func(w uint32) (*libro.Resumen, error)) (h quienEnsenaba, err error) {
	for w := int64(e) - libro.EpocasHistoria; w >= 0; w-- {
		r, err := pagadas(uint32(w))
		if err != nil {
			return h, fmt.Errorf("no consigo las cuentas de la época %d, para saber quién enseñaba: %w", w, err)
		}
		if r != nil && r.Ensenado != nil && r.Ensenado.U.Sign() > 0 {
			h = quienEnsenaba{true, uint32(w), map[common.Address]int64{}}
			for _, y := range r.Ensenado.Cuentas {
				h.de[y.Cuenta] = y.Unidades
			}
			return h, nil
		}
	}
	return h, nil
}

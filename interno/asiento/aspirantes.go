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

// deCadaUna busca la carrera de cada aspirante en una semana: de las que valen, la de más respaldo. De cada una cuenta lo que hay hasta el último paso cerrado a esa hora (Unix), que es lo que se examina.
// falta dice de cuáles no se puede saber todavía, y por qué. La IA que tenía entonces la red no es una aspirante.
func deCadaUna(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, hora int64, antes *libro.Ensenaban, semana comprobar) (por map[string]candidata, falta map[string]error, err error) {
	ia, _, err := c.deLaRed(e)
	if err != nil {
		return nil, nil, err
	}
	desde, hasta, _ := tramoDe(reglas, e)
	por, falta = map[string]candidata{}, map[string]error{}
	for _, u := range g.Todas() {
		suya, x := u.Conf.Aspirante, ultimoPaso(reglas, u.Registros, e, hora)
		if suya == ia || suya == "" || x == nil {
			continue
		}
		r, _ := u.Registros.Hasta(x.ID)
		if !r.Tiene(desde, hasta) {
			continue
		}
		s, err := semanaDe(ctx, c, r, e, desde, hasta, semana)
		switch ya := por[suya].s; {
		case err != nil:
			falta[suya] = errors.Join(falta[suya], fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err))
		case s != nil && (ya == nil || masApoyada(antes, s, ya)):
			por[suya] = candidata{r, s}
		}
	}
	return por, falta, nil
}

// masApoyada: la de más respaldo; si es el mismo, la de más trabajo. Sin lo primero, cualquiera podría abrir otra carrera de la misma aspirante con cuentas nuevas y trabajo inventado, copiar al final lo que
// ha aprendido la buena, que es público, y cobrar en su lugar.
func masApoyada(antes *libro.Ensenaban, a, b *carreras.Semana) bool {
	x, y := antes.Respaldo(a.Unidades), antes.Respaldo(b.Unidades)
	return x > y || x == y && mejorQue(a, b)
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

// PesoDe dice si una carrera no es de la IA de la red, sino de una aspirante, y cuánto trabajo dice su cadena que lleva: con eso se decide cuáles se guardan (carreras.Config, Aspirante). ensenaban dice quién
// enseñaba ya a la IA de la red antes de una semana; nil = no se sabe de nadie.
func PesoDe(r *libro.Reglas, ensenaban func(e uint32) *libro.Ensenaban) func(*premios.Registros) (carreras.Peso, bool) {
	return func(x *premios.Registros) (p carreras.Peso, si bool) {
		e, ok := r.EpocaEn(x.Cadena[0].Ms / 1000)
		if ia, err := r.Aspirante(e); !ok || err != nil || x.Conf.Aspirante == ia {
			return p, false
		}
		var antes *libro.Ensenaban
		if ensenaban != nil {
			antes = ensenaban(e)
		}
		p.Semana = e
		dichas, con := x.Dichas(), map[common.Address]int64{}
		for d, n := range dichas {
			if p.Todas += n; antes != nil && antes.De[d] > 0 && x.Firmo(d) { // quien abre una carrera puede escribir en ella que han enseñado otros
				con[d] = n
			}
		}
		p.Con = antes.Respaldo(con)
		return p, true
	}
}

// Ensenaban es la historia de enseñar de una semana, si este puesto ya la sabe.
func (a *Asiento) Ensenaban(e uint32) *libro.Ensenaban {
	a.ensenaban.mu.Lock()
	defer a.ensenaban.mu.Unlock()
	return a.ensenaban.m[e]
}

// DeAspirante es lo que hay que examinar de una aspirante en una semana.
type DeAspirante struct {
	Aspirante string
	Examinable
	Respaldo int64 // libro.Ensenaban.Respaldo: va también en su nota
}

const (
	// maxExaminadas son las aspirantes que se examinan en una semana.
	maxExaminadas = 3
	// minCuentas con trabajo comprobado que hacen falta para examinar a una.
	minCuentas = 2
)

// ParaExaminarAspirantes dice qué aspirantes se examinan de una semana, con lo que hubiera cerrado a esa hora (Unix). A todos los puestos les sale lo mismo. Van primero las de más respaldo, porque cuentas
// nuevas se hacen las que se quieran; después, las que tienen más trabajo. No espera a que se comprueben sus registros, que puede tardar horas: lo encarga (pasoAspirantes) y, mientras, da ErrTodavia.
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
	por, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, hora, h, siHecha(a.c.Carreras))
	if err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	if len(falta) > 0 && a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia {
		return nil, errors.Join(append(slices.Collect(maps.Values(falta)), ErrTodavia)...)
	}
	l := slices.Collect(maps.Values(por))
	l = slices.DeleteFunc(l, func(k candidata) bool { return falta[k.r.Conf.Aspirante] != nil || len(k.s.Unidades) < minCuentas })
	slices.SortFunc(l, func(a, b candidata) int {
		x, y := a.s, b.s
		return cmp.Or(cmp.Compare(h.Respaldo(y.Unidades), h.Respaldo(x.Unidades)), cmp.Compare(y.T, x.T), cmp.Compare(a.r.Conf.Aspirante, b.r.Conf.Aspirante))
	})
	var r []DeAspirante
	for _, k := range l[:min(len(l), maxExaminadas)] {
		x := k.r.Cadena[len(k.r.Cadena)-1]
		r = append(r, DeAspirante{k.r.Conf.Aspirante, Examinable{Carrera: k.r.Conf.ID, Apunte: x.ID, Huella: x.Huella, Unidades: k.s.Unidades}, h.Respaldo(k.s.Unidades)})
	}
	return r, nil
}

// --- La que cobra ---

// codAspirante: un puesto no está de acuerdo con lo que dice una propuesta de la aspirante que cobra, o no lo puede comprobar. Pasados diasRegistros, quien propone lo hace sin ella.
const codAspirante = "aspirante"

// laQueCobra es la aspirante que cobra una semana. Con todo a cero, ninguna.
type laQueCobra struct {
	x     *tipos.EnsenadoAspirante
	d     []libro.DeAspirante // todas las que podían cobrar: de unas depende cuánto sacan las otras
	antes *libro.Ensenaban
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
	historia    func(ctx context.Context, e uint32) (*libro.Ensenaban, error)
	presupuesto func(ctx context.Context, e uint32) (*big.Int, error)
}

// notasDe son las notas aprobadas a tiempo de las aspirantes que superan a la IA de la red en una semana, por orden de su nombre.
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
	return l, nil
}

// cobra dice cuál cobra una semana y con qué (libro.Reglas.Cobra). red es lo que se paga por enseñar a la IA de la red.
func (m miraAspirantes) cobra(ctx context.Context, e uint32, red *libro.Ensenanza) (q laQueCobra) {
	l, err := m.notasDe(ctx, e)
	if err != nil || len(l) == 0 {
		return laQueCobra{falta: err}
	}
	con := libro.Ensenanza{}
	if red != nil {
		con = *red
	}
	if con.Antes, err = m.historia(ctx, e); err != nil || con.Antes == nil {
		return laQueCobra{falta: err}
	}
	for _, n := range l {
		x, visto, err := m.loDe(ctx, e, n)
		if err != nil {
			return laQueCobra{falta: err}
		}
		if x != nil {
			con.Aspirantes, q.visto = append(con.Aspirantes, *x), max(q.visto, visto)
		}
	}
	p, err := m.presupuesto(ctx, e)
	if err != nil {
		return laQueCobra{falta: err}
	}
	k := m.r.Cobra(p, &con)
	if k == nil {
		return laQueCobra{}
	}
	q.x = &tipos.EnsenadoAspirante{ID: k.Aspirante, Carrera: k.Carrera, Ultimo: k.Ultimo, Nota: k.Nota}
	q.d, q.antes = con.Aspirantes, con.Antes
	return q
}

// loDe es lo que se enseñó a una aspirante en la carrera de su nota, y desde cuándo se tiene. Solo hasta lo que se examinó: lo que venga detrás lo escribe quien lleva la carrera, y podría enseñar a cada
// puesto un final distinto. nil: esa carrera no vale.
func (m miraAspirantes) loDe(ctx context.Context, e uint32, n *notas.Aprobada) (*libro.DeAspirante, int64, error) {
	mejora, err := notas.SinLoYaDicho(ctx, n, func(ctx context.Context, w uint32) (*notas.Aprobada, error) { return m.c.NotaDe(ctx, n.Aspirante, w) })
	if err != nil {
		return nil, 0, err
	}
	desde, hasta, corte := tramoDe(m.r, e)
	u, ok := m.g.La(n.Carrera)
	if ok {
		u.Registros, ok = u.Registros.Hasta(n.Apunte)
	}
	if !ok {
		return nil, 0, sinRegistros{n.Carrera}
	}
	r := u.Registros
	if r.Conf.Aspirante != n.Aspirante || r.Cadena[len(r.Cadena)-1].Ms >= corte {
		return nil, 0, nil
	}
	s, err := semanaDe(ctx, m.c, r, e, desde, hasta, m.semana)
	if err != nil || s == nil {
		return nil, 0, err
	}
	return &libro.DeAspirante{Aspirante: n.Aspirante, Carrera: s.Carrera, Ultimo: s.Ultimo, Nota: n.Sha256, Mejora: mejora, Supera: n.Supera, Unidades: s.Unidades}, max(s.Visto, u.VistoHasta(len(r.Cadena))), nil
}

// sinRegistros: aquí no están enteros los registros de la carrera de una nota.
type sinRegistros struct{ carrera string }

func (f sinRegistros) Error() string {
	return fmt.Sprintf("no están enteros los registros de la carrera %.12s…, que es la de una nota aprobada", f.carrera)
}

// laQueFalta dice de qué carrera faltan registros, para pedírselos a otro puesto. Vacío si lo que falta es otra cosa.
func laQueFalta(err error) string {
	var a laAnterior
	var b sinRegistros
	if errors.As(err, &a) {
		return a.carrera
	}
	errors.As(err, &b)
	return b.carrera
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
	q := a.miraAspirantes().cobra(ctx, e, red.ensenanza())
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
		q := m.cobra(ctx, e, red.ensenanza())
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
	q := m.cobra(ctx, e, red.ensenanza())
	for _, i := range ordenDesde(quien) { // los registros que falten los tendrá quien propone, o los demás
		for f, antes := laQueFalta(q.falta), ""; f != "" && f != antes && i != a.yo && a.pedirCarrera(ctx, i, f) == nil; f = laQueFalta(q.falta) {
			antes, q = f, m.cobra(ctx, e, red.ensenanza())
		}
	}
	switch {
	case q.falta != nil:
		return q, no(http.StatusServiceUnavailable, codAspirante, "Este puesto no puede comprobar qué aspirante cobra: %v.", q.falta)
	case q.x == nil:
		return q, no(http.StatusConflict, codAspirante, "Para este puesto, esa semana no cobra ninguna aspirante.")
	case *q.x != *y:
		return q, no(http.StatusConflict, codAspirante, "Para este puesto, la aspirante que cobra esa semana es la %.12s…, con la carrera %.12s… hasta el apunte %.12s….", q.x.ID, q.x.Carrera, q.x.Ultimo)
	}
	return q, nil
}

// encargos son las semanas de las que se ha pedido qué aspirantes se examinan, con la hora hasta la que cuenta lo de cada una: hay que comprobar sus registros.
type encargos struct {
	mu sync.Mutex
	m  map[uint32]int64
}

func (x *encargos) pon(e uint32, hora int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[uint32]int64{}
	}
	x.m[e] = hora
}

func (x *encargos) toma() (m map[uint32]int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	m, x.m = x.m, nil
	return m
}

// pasoAspirantes comprueba los registros de las aspirantes: los que hacen falta para examinarlas y los de la que cobra. Va aparte, porque puede tardar horas y lo de la IA de la red no espera.
func (a *Asiento) pasoAspirantes(ctx context.Context) {
	if !a.ensena() || a.c.Carreras == nil || a.yo == SinPuesto {
		return
	}
	a.seguro("aspirantes", func() error {
		for e, hora := range a.encargos.toma() {
			h, err := a.historiaDeEnsenar(ctx, e)
			if err != nil {
				return err
			}
			if _, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, hora, h, a.c.Carreras.Semana); err != nil {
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
			} else if q := m.cobra(ctx, e, l.ensenanza()); q.falta != nil {
				a.reg.Debug("todavía no se sabe qué aspirante cobra", "epoca", e, "falta", q.falta)
			}
		}
		return nil
	})
}

// ensenabanEn recuerda quién enseñaba a la IA de la red antes de cada semana. nil = nadie.
type ensenabanEn struct {
	mu sync.Mutex
	m  map[uint32]*libro.Ensenaban
}

func (a *Asiento) historiaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error) {
	h, err := a.buscarHistoriaDeEnsenar(ctx, e)
	if err == nil {
		a.ensenaban.mu.Lock()
		defer a.ensenaban.mu.Unlock()
		if a.ensenaban.m == nil || len(a.ensenaban.m) > 100 {
			a.ensenaban.m = map[uint32]*libro.Ensenaban{}
		}
		a.ensenaban.m[e] = h
	}
	return h, err
}

func (a *Asiento) buscarHistoriaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error) {
	return historiaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) {
		r, err := a.cuentasPagadas(ctx, w)
		if errors.Is(err, errSinPagar) {
			return nil, nil
		}
		return r, err
	})
}

// historiaDeEnsenar la busca con lo que da pagadas de cada semana: sus cuentas, o nil si no se pagó nada.
func historiaDeEnsenar(e uint32, pagadas func(w uint32) (*libro.Resumen, error)) (*libro.Ensenaban, error) {
	for w := int64(e) - libro.EpocasHistoria; w >= 0; w-- {
		r, err := pagadas(uint32(w))
		if err != nil {
			return nil, fmt.Errorf("no consigo las cuentas de la época %d, para saber quién enseñaba: %w", w, err)
		}
		if r != nil && r.Ensenado != nil && r.Ensenado.U.Sign() > 0 {
			h := &libro.Ensenaban{Semana: uint32(w), De: map[common.Address]int64{}}
			for _, y := range r.Ensenado.Cuentas {
				h.De[y.Cuenta] = y.Unidades
			}
			return h, nil
		}
	}
	return nil, nil
}

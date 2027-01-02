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

// deCadaUna busca la carrera de cada aspirante en una semana: de las que valen, la de más apoyo de la gente conocida. De cada una cuenta lo que hay hasta el último paso cerrado a esa hora (Unix), que es lo que se examina.
// falta dice de cuáles no se puede saber todavía, y por qué. La IA que tenía entonces la red no es una aspirante. sabido: solo lo que ya se conocía aquí a esa hora (loSabido).
func deCadaUna(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, hora, sabido int64, conocida map[common.Address]int64, semana comprobar) (por map[string]candidata, falta map[string]error, err error) {
	ia, _, err := c.deLaRed(e)
	if err != nil {
		return nil, nil, err
	}
	desde, hasta, _ := tramoDe(reglas, e)
	todas, falta := map[string][]candidata{}, map[string]error{}
	for _, u := range g.DeLaSemana(desde, hasta) { // de las demás no se guarda lo que escribieron los equipos: esperarlas sería no acabar nunca
		u.Registros = loSabido(u, sabido)
		suya, x := u.Conf.Aspirante, ultimoPaso(reglas, u.Registros, e, hora)
		if suya == ia || suya == "" || x == nil {
			continue
		}
		r, _ := u.Registros.Hasta(x.ID)
		if !r.Tiene(desde, hasta) {
			continue
		}
		if s, err := semanaDe(ctx, c, r, e, desde, hasta, semana); err != nil {
			falta[suya] = errors.Join(falta[suya], fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err))
		} else if s != nil {
			todas[suya] = append(todas[suya], candidata{r, s})
		}
	}
	por = map[string]candidata{}
	for suya, l := range todas {
		por[suya] = laDeMasApoyo(conocida, l)
	}
	return por, falta, nil
}

// laDeMasApoyo de las carreras de una misma aspirante: la que tiene más gente conocida, por lo que enseñaba (libro.Apoyo); si es lo mismo, la de más trabajo. Sin lo primero, cualquiera podría abrir otra carrera de la misma aspirante con cuentas
// nuevas y trabajo inventado, copiar al final lo que ha aprendido la buena, que es público, y cobrar en su lugar. Quién presentó a la aspirante no se mira: cada puerta guarda la primera presentación que le llega, y no es igual en todas.
func laDeMasApoyo(conocida map[common.Address]int64, l []candidata) candidata {
	hizo := map[string]map[common.Address]int64{}
	for _, x := range l {
		hizo[x.s.Carrera] = x.s.Unidades
	}
	apoyo := libro.Apoyos(conocida, hizo)
	return slices.MinFunc(l, func(a, b candidata) int {
		return cmp.Or(cmp.Compare(apoyo[b.s.Carrera].Peso, apoyo[a.s.Carrera].Peso), cmp.Compare(b.s.T, a.s.T), cmp.Compare(a.s.Carrera, b.s.Carrera))
	})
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
	var mu sync.Mutex
	vistas := map[string]map[common.Address]bool{} // por carrera: la firma de cada cuenta se mira una vez. Se pregunta por el peso cada vez que crece, y quien la abre puede nombrar en ella a miles
	firmo := func(x *premios.Registros, d common.Address) bool {
		mu.Lock()
		defer mu.Unlock()
		if len(vistas) > 500 {
			clear(vistas)
		}
		m := vistas[x.Conf.ID]
		if m == nil {
			m = map[common.Address]bool{}
			vistas[x.Conf.ID] = m
		}
		si, ya := m[d]
		if !ya {
			si = x.Firmo(d)
			m[d] = si
		}
		return si
	}
	return func(x *premios.Registros) (p carreras.Peso, si bool) {
		e, ok := r.EpocaEn(x.Cadena[0].Ms / 1000)
		if ia, err := r.Aspirante(e); !ok || err != nil || x.Conf.Aspirante == ia {
			return p, false
		}
		var conocida map[common.Address]int64
		if ensenaban != nil {
			antes := ensenaban(e)
			p.SinSaber = antes == NoSeSabe
			conocida = r.Conocida(antes)
		}
		p.Semana = e
		p.Ya = map[common.Address]int64{}
		for d, n := range x.Dichas() {
			if p.Todas += n; min(n, conocida[d]) > 0 && firmo(x, d) { // quien abre una carrera puede escribir en ella que han enseñado otros
				p.Ya[d] = min(n, conocida[d])
			}
		}
		return p, true
	}
}

// NoSeSabe es la historia de enseñar de una semana mientras no se ha podido mirar. No es lo mismo que nadie (nil): recién encendido no se sabe la de ninguna, y con eso no se puede decidir qué registros sobran.
var NoSeSabe = &libro.Ensenaban{}

// Ensenaban es la historia de enseñar de una semana, si este puesto ya la sabe, o NoSeSabe.
func (a *Asiento) Ensenaban(e uint32) *libro.Ensenaban {
	a.ensenaban.mu.Lock()
	defer a.ensenaban.mu.Unlock()
	if h, sabida := a.ensenaban.m[e]; sabida {
		return h
	}
	return NoSeSabe
}

// DeAspirante es lo que hay que examinar de una aspirante en una semana.
type DeAspirante struct {
	Aspirante string
	Examinable
	Respaldo int64 // libro.Ensenaban.Suma: va también en su nota
}

const (
	// maxExaminadas son las aspirantes que se examinan en una semana.
	maxExaminadas = 3
	// minCuentas con trabajo comprobado que hacen falta para examinar a una.
	minCuentas = 2
)

// ParaExaminarAspirantes dice qué aspirantes se examinan de una semana, con lo que hubiera cerrado a esa hora (Unix). A todos los puestos les sale lo mismo. Van primero las que tienen más trabajo de gente conocida
// (libro.Conocida), porque cuentas nuevas se hacen las que se quieran; después, las que tienen más trabajo. No espera a que se comprueben sus registros, que puede tardar horas: lo encarga (pasoAspirantes) y, mientras, da ErrTodavia.
// sabido, como en ParaExaminar: la que a esa hora no se había enseñado aquí, esa semana no se examina.
func (a *Asiento) ParaExaminarAspirantes(ctx context.Context, e uint32, hora int64, sabido ...int64) ([]DeAspirante, error) {
	l, _, err := a.AspirantesYPendientes(ctx, e, hora, sabido...)
	return l, err
}

// AspirantesYPendientes dice además de cuáles no se sabe nada todavía, pasado lo que se las espera: se conoce su carrera y se está comprobando. No es lo mismo que no haberlas. Desde que se fija qué se examina (sabido), solo si ya estaban aquí todos sus ficheros (estaban).
func (a *Asiento) AspirantesYPendientes(ctx context.Context, e uint32, hora int64, sabido ...int64) ([]DeAspirante, []string, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil, nil
	}
	fijado := slices.Max(append([]int64{0}, sabido...)) // 0: todavía no
	a.estaban.mira(a, e, hora, fijado)                  // antes que nada: lo que llegue desde ahora ya no cuenta
	if err := a.sabeIA(ctx, e); err != nil {
		return nil, nil, errors.Join(ErrTodavia, err)
	}
	if a.c.Carreras.Mirado() < a.preguntarDesde(hora*1000) {
		return nil, nil, ErrTodavia
	}
	h, err := a.historiaDeEnsenar(ctx, e)
	if err != nil {
		return nil, nil, errors.Join(ErrTodavia, err)
	}
	a.encargos.pon(e, encargada{hora, fijado})
	conocida := a.r.Conocida(h)
	por, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, hora, fijado, conocida, a.deLasQueEstaban(e, fijado, siHecha(a.c.Carreras)))
	if err != nil {
		return nil, nil, errors.Join(ErrTodavia, err)
	}
	if fijado > 0 { // de la que le falta algo ya se puede decir que no
		maps.DeleteFunc(falta, func(_ string, err error) bool { return !errors.Is(err, carreras.ErrSinComprobar) })
	}
	if len(falta) > 0 && a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia {
		return nil, nil, errors.Join(append(slices.Collect(maps.Values(falta)), ErrTodavia)...)
	}
	maps.DeleteFunc(falta, func(ia string, _ error) bool { _, hay := por[ia]; return hay }) // de esa ya hay otra que sí se ha comprobado
	// A un puesto con menos disco le puede no caber lo de la mejor. Entonces no dice que se examine otra: calla, y lo deciden los que sí pueden mirarla.
	desde, hasta, _ := tramoDe(a.r, e)
	for _, u := range a.c.Carreras.DeLaSemana(desde, hasta) {
		u.Registros = loSabido(u, fijado)
		if k, hay := por[u.Conf.Aspirante]; hay && k.r.Conf.ID != u.Conf.ID && a.c.Carreras.NoCabe(u.Conf.ID) != nil && promete(conocida, u.Registros) > libro.ApoyoDe(conocida, maps.Keys(k.s.Unidades)).Peso {
			delete(por, u.Conf.Aspirante)
			falta[u.Conf.Aspirante] = a.c.Carreras.NoCabe(u.Conf.ID) // calla: tampoco dice que no la haya
		}
	}
	// Pasado el plazo, de cada una cuenta la mejor de las carreras que sí se han comprobado. Si se quitara a la que le falta algo, cualquiera la dejaría sin examen abriendo otra suya y escondiendo sus registros.
	maps.DeleteFunc(por, func(_ string, k candidata) bool { return len(k.s.Unidades) < minCuentas })
	l, apoyan := slices.Collect(maps.Values(por)), apoyos(conocida, por)
	slices.SortFunc(l, func(a, b candidata) int {
		x, y := a.r.Conf.Aspirante, b.r.Conf.Aspirante
		return cmp.Or(cmp.Compare(apoyan[y], apoyan[x]), cmp.Compare(b.s.T, a.s.T), cmp.Compare(x, y))
	})
	var r []DeAspirante
	for _, k := range l[:min(len(l), maxExaminadas)] {
		x := k.r.Cadena[len(k.r.Cadena)-1]
		r = append(r, DeAspirante{k.r.Conf.Aspirante, Examinable{Carrera: k.r.Conf.ID, Apunte: x.ID, Huella: x.Huella, Unidades: k.s.Unidades}, h.Suma(k.s.Unidades)})
	}
	return r, slices.Sorted(maps.Keys(falta)), nil
}

// estaban son, de cada semana, las carreras de aspirantes que tenían aquí todos sus ficheros la primera vez que se pregunta después de fijar qué se examina. Las demás esa semana ya no cuentan. Cuando quedaban pendientes, cualquiera presentaba diez a tiempo, escondía lo que escribieron sus
// equipos, miraba en el sorteo a quién le tocaba examinar cada una y enseñaba los ficheros de la que examinaban cuentas suyas.
type estaban struct {
	mu sync.Mutex
	m  map[uint32]map[string]bool
}

func (x *estaban) mira(a *Asiento, e uint32, hora, fijado int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, ya := x.m[e]; ya || fijado == 0 {
		return
	}
	if x.m == nil || len(x.m) > 100 {
		x.m = map[uint32]map[string]bool{}
	}
	l, g := map[string]bool{}, a.c.Carreras
	desde, hasta, _ := tramoDe(a.r, e)
	for _, u := range g.DeLaSemana(desde, hasta) {
		if y := ultimoPaso(a.r, loSabido(u, fijado), e, hora); u.Conf.Aspirante != "" && y != nil && g.Entera(u.Conf.ID, y.ID, desde, hasta) {
			l[u.Conf.ID] = true
		}
	}
	x.m[e] = l
}

// deLasQueEstaban es semana, y de las que no estaban dice que faltan, aunque hayan llegado después.
func (a *Asiento) deLasQueEstaban(e uint32, fijado int64, semana comprobar) comprobar {
	return func(ctx context.Context, id, ultimo string, desde, hasta int64) (*carreras.Semana, error) {
		a.estaban.mu.Lock()
		falta := fijado > 0 && !a.estaban.m[e][id]
		a.estaban.mu.Unlock()
		if falta {
			return nil, fmt.Errorf("%w: no estaban cuando se fijó qué se examina", premios.ErrFaltan)
		}
		return semana(ctx, id, ultimo, desde, hasta)
	}
}

// promete es el apoyo que tendría una carrera sin comprobar si fuera verdad lo que dice su cadena de la gente conocida. Cada uno tiene que haber firmado algo en ella: así no se puede inventar.
func promete(conocida map[common.Address]int64, r *premios.Registros) int64 {
	return libro.ApoyoDe(conocida, func(pon func(common.Address) bool) {
		for d, n := range r.Dichas() {
			if n > 0 && conocida[d] > 0 && r.Firmo(d) && !pon(d) {
				return
			}
		}
	}).Peso
}

// apoyos es lo que ha enseñado a cada una la gente conocida, y como mucho lo que solía, si lo de cada cuenta contara solo en la que más ha enseñado. Si contara en todas, una sola llenaría con las suyas los sitios del examen.
func apoyos(conocida map[common.Address]int64, por map[string]candidata) map[string]int64 {
	donde := map[common.Address]string{}
	for ia, k := range por {
		for d, n := range k.s.Unidades {
			if y, hay := donde[d]; !hay || n > por[y].s.Unidades[d] || n == por[y].s.Unidades[d] && ia < y {
				donde[d] = ia
			}
		}
	}
	l := map[string]int64{}
	for d, ia := range donde {
		l[ia] += max(0, min(por[ia].s.Unidades[d], conocida[d]))
	}
	return l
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
	pagadas     func(ctx context.Context, e uint32) (*libro.Resumen, error) // las cuentas con las que se pagó una semana; nil si no se pagó nada, y errSinCerrar si todavía no se ha cerrado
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

// cobra dice cuál cobra una semana y con qué (libro.Reglas.Cobra). red es lo que se paga por enseñar a la IA de la red. Cuál es sale de las notas, y solo se miran los registros de esa.
func (m miraAspirantes) cobra(ctx context.Context, e uint32, red *libro.Ensenanza) (q laQueCobra) {
	l, err := m.notasDe(ctx, e)
	if err != nil || len(l) == 0 {
		return laQueCobra{falta: err}
	}
	con := libro.Ensenanza{}
	if red != nil {
		con = *red
	}
	h, err := m.historia(ctx, e)
	if err != nil || h == nil {
		return laQueCobra{falta: err}
	}
	ya, sinCerrar := yaPagado(m.r, e, func(w uint32) (*libro.Resumen, error) { return m.pagadas(ctx, w) })
	if sinCerrar != nil && !errors.Is(sinCerrar, errSinCerrar) {
		return laQueCobra{falta: sinCerrar}
	}
	antes := *h
	antes.Ya, con.Antes = ya, &antes
	for _, n := range l {
		mejora, err := notas.SinLoYaDicho(ctx, n, func(ctx context.Context, w uint32) (*notas.Aprobada, error) { return m.c.NotaDe(ctx, n.Aspirante, w) })
		if err != nil {
			return laQueCobra{falta: err}
		}
		con.Aspirantes = append(con.Aspirantes, libro.DeAspirante{Aspirante: n.Aspirante, Carrera: n.Carrera, Ultimo: n.Apunte, Nota: n.Sha256, Mejora: mejora, Supera: n.Supera, Respaldo: n.Respaldo})
	}
	p, err := m.presupuesto(ctx, e)
	if err != nil {
		return laQueCobra{falta: err}
	}
	for {
		k, i := m.r.Cobra(p, &con)
		if k == nil {
			return laQueCobra{falta: sinCerrar}
		}
		if i < 0 && sinCerrar != nil { // los registros de la que parece que cobrará ya están vistos, que es lo que tarda
			return laQueCobra{falta: sinCerrar}
		}
		if i < 0 {
			q.x, q.d, q.antes = &tipos.EnsenadoAspirante{ID: k.Aspirante, Carrera: k.Carrera, Ultimo: k.Ultimo, Nota: k.Nota}, con.Aspirantes, con.Antes
			return q
		}
		unidades, visto, err := m.unidades(ctx, e, con.Aspirantes[i])
		if err != nil {
			return laQueCobra{falta: err}
		}
		if q.visto = max(q.visto, visto); unidades == nil {
			con.Aspirantes = slices.Delete(con.Aspirantes, i, i+1)
		} else {
			con.Aspirantes[i].Unidades = unidades
		}
	}
}

// unidades es lo que se enseñó a una aspirante en la carrera de su nota, y desde cuándo se tiene. Solo hasta lo que se examinó: lo que venga detrás lo escribe quien lleva la carrera, y podría enseñar a cada
// puesto un final distinto. nil: esa carrera no vale.
func (m miraAspirantes) unidades(ctx context.Context, e uint32, x libro.DeAspirante) (map[common.Address]int64, int64, error) {
	desde, hasta, corte := tramoDe(m.r, e)
	m.g.Pide(x.Carrera) // tiene una nota: que no le falte sitio
	u, ok := m.g.La(x.Carrera)
	if ok {
		u.Registros, ok = u.Registros.Hasta(x.Ultimo)
	}
	if !ok {
		return nil, 0, sinRegistros{x.Carrera}
	}
	r := u.Registros
	if r.Conf.Aspirante != x.Aspirante || r.Cadena[len(r.Cadena)-1].Ms >= corte {
		return nil, 0, nil
	}
	s, err := semanaDe(ctx, m.c, r, e, desde, hasta, m.semana)
	if err != nil || s == nil {
		return nil, 0, err
	}
	if s.Unidades == nil {
		return nil, 0, nil
	}
	return s.Unidades, max(s.Visto, u.VistoHasta(len(r.Cadena))), nil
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
	return miraAspirantes{r: a.r, g: a.c.Carreras, semana: siHecha(a.c.Carreras), c: a.comienzos(), historia: a.historiaDeEnsenar, pagadas: a.pagadasYa, conNota: func(ctx context.Context, e uint32) ([]string, error) {
		if a.c.Red.Contratos.Registro == "" || a.c.Cadena == nil || a.c.Traer == nil {
			return nil, nil // en esta red no hay notas
		}
		if err := a.anunciadas.leer(ctx, a.c.Cadena, a.ahora(), a.t.Copiar); err != nil {
			return nil, err
		}
		return a.anunciadas.conNota(ctx, a.r, a.c.Traer, a.c.Carreras, e), nil
	}, presupuesto: func(ctx context.Context, e uint32) (*big.Int, error) {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		defer fin()
		return a.c.Cadena.Presupuesto(c, e)
	}}
}

// anunciadas son las aprobaciones que se han anunciado en la cadena, por orden, y lo que se sabe de las que son la nota de una aspirante. Una nota no se aprueba sin anunciarla antes: preguntar por cada
// aspirante de la que alguien abra una carrera sería dejar que cualquiera agotase las consultas a la cadena de los puestos.
type anunciadas struct {
	mu    sync.Mutex
	leido time.Time
	l     []anunciada
}

type anunciada struct {
	caduca    int64
	clave     [32]byte
	sha, uri  string
	leida     bool
	aspirante string // vacío si es otra cosa
	semana    uint32
}

// leer las que falten, si hace rato de la última vez.
func (v *anunciadas) leer(ctx context.Context, k cadena.Lector, ahora time.Time, cada time.Duration) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.leido.IsZero() && ahora.Sub(v.leido) < cada {
		return nil
	}
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	nuevas, err := k.Acciones(c, len(v.l))
	if err != nil {
		return fmt.Errorf("no puedo leer qué notas se han aprobado: %w", err)
	}
	for _, x := range nuevas {
		y := anunciada{caduca: x.Caduca, leida: true}
		if metodo, args, ok := cadena.LeerDatos("Registro", x.Datos); ok && metodo == "aprobar" {
			sha := args[1].([32]byte)
			y.clave, y.sha, y.uri, y.leida = args[0].([32]byte), hex.EncodeToString(sha[:]), args[2].(string), false
		}
		v.l = append(v.l, y)
	}
	v.leido = ahora
	return nil
}

// tiene dice si se ha anunciado la nota de una aspirante en una semana, aunque no se consiga su fichero.
func (v *anunciadas) tiene(aspirante string, e uint32) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	clave := notas.ClaveDe(aspirante, e)
	return slices.ContainsFunc(v.l, func(x anunciada) bool { return x.clave == clave })
}

// conNota da los nombres de las aspirantes de las que hay que mirar si tienen una nota aprobada de una semana. El de cada una va en el fichero de su nota; si no se consigue, quizá sea de una de la que aquí hay
// registros. No pregunta por ellas a la cadena: eso, solo de las que tengan alguna anunciada (tiene).
func (v *anunciadas) conNota(ctx context.Context, r *libro.Reglas, traer vigencias.Traer, g *carreras.Guarda, e uint32) (l []string) {
	for _, u := range g.Todas() {
		l = append(l, u.Conf.Aspirante)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	for i := range v.l {
		x := &v.l[i]
		if !x.leida && x.caduca >= r.FinEpoca(e) && x.caduca < r.Madura(e+4) { // la nota de una semana se anuncia cuando ha acabado, y se aprueba antes de cerrar sus cuentas
			b, err := vigencias.Pedir(c, traer, x.sha, "")
			if err != nil && x.uri != "" {
				b, err = vigencias.Pedir(c, traer, x.sha, x.uri)
			}
			if err != nil {
				continue // de lo que no aparece no se sabe ni lo que era. Si llegó a aprobarse, lo tienen las puertas de quienes lo firmaron
			}
			if n, err := notas.Leer(b); err == nil && x.clave == notas.ClaveDe(n.Aspirante, n.Semana) {
				x.aspirante, x.semana = n.Aspirante, n.Semana
			}
			x.leida = true
		}
		if x.aspirante != "" && x.semana == e {
			l = append(l, x.aspirante)
		}
	}
	return l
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
	m  map[uint32]encargada
}

// encargada es hasta qué hora cuenta lo cerrado, y hasta cuál lo que se conocía aquí.
type encargada struct{ hora, sabido int64 }

func (x *encargos) pon(e uint32, hasta encargada) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[uint32]encargada{}
	}
	x.m[e] = hasta
}

func (x *encargos) toma() (m map[uint32]encargada) {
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
		// La de esta semana, desde que empieza, y la de todas las que tengan carreras guardadas: de ella depende de cuáles se guardan los registros (PesoDe).
		semanas := map[uint32]bool{}
		if e, ok := a.r.EpocaEn(a.ahora().Unix()); ok {
			semanas[e] = true
		}
		for _, u := range a.c.Carreras.Todas() {
			if e, ok := a.r.EpocaEn(u.Registros.Cadena[0].Ms / 1000); ok && u.Conf.Aspirante != "" {
				semanas[e] = true
			}
		}
		for e := range semanas {
			if a.c.Cadena == nil {
				break
			}
			if _, err := a.historiaDeEnsenar(ctx, e); err != nil {
				a.reg.Debug("todavía no se sabe quién enseñaba antes de una semana", "epoca", e, "falta", err)
			}
		}
		// Primero la semana más nueva. Empezando por la de antes, un puesto que se atrasa una vez no se recupera: comprueba siempre una a la que ya se le ha pasado el plazo del examen, y a la de ahora no llega.
		pedidas := a.encargos.toma()
		for _, e := range slices.Backward(slices.Sorted(maps.Keys(pedidas))) {
			h, err := a.historiaDeEnsenar(ctx, e)
			if err != nil {
				return err
			}
			if _, falta, err := deCadaUna(ctx, a.c.Carreras, a.r, a.comienzos(), e, pedidas[e].hora, pedidas[e].sabido, a.r.Conocida(h), a.deLasQueEstaban(e, pedidas[e].sabido, a.c.Carreras.Semana)); err != nil {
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

// ensenabanEn recuerda quién enseñaba ya antes de cada semana (nil = nadie), y lo que se pagó cada una por enseñar: sale de semanas ya cerradas, y no cambia.
type ensenabanEn struct {
	mu      sync.Mutex
	m       map[uint32]*libro.Ensenaban
	pagadas map[uint32]*libro.Resumen // de cada una, solo lo de enseñar; nil si no se pagó
	proxima uint32                    // las de antes ya están cerradas: lo dijo la cadena
}

// maxPagadas son las semanas que se recuerdan, casi veinte años. Para saber quién enseñaba se va hacia atrás hasta encontrar la última de cada puesto, y si alguno no abre nunca, un año: olvidándolas, habría que volver a leerlas todas de la cadena y
// del disco cada vez.
const maxPagadas = 1000

// errSinCerrar: esa semana todavía no se ha cerrado, y no se sabe qué se pagará.
var errSinCerrar = errors.New("todavía no se ha cerrado una semana de antes, y no se sabe qué se ha pagado ya")

// yaPagado son los puntos por encima de la IA de la red que ya se habían pagado al llegar a una semana (libro.YaPagado), con lo que da pagadas de cada una de antes mientras la IA de la red era la misma. Se paga
// siempre por orden: cuando toca pagar una, las de antes están cerradas, y a todos les sale lo mismo. Con errSinCerrar, lo que se sabe hasta ahora.
func yaPagado(r *libro.Reglas, e uint32, pagadas func(w uint32) (*libro.Resumen, error)) (ya int64, err error) {
	ia, err := r.Aspirante(e)
	if err != nil {
		return 0, err
	}
	desde := e
	for ; desde > 0 && e-desde < notas.SemanasDeAntes; desde-- {
		if x, err := r.Aspirante(desde - 1); err != nil {
			return 0, err
		} else if x != ia {
			break
		}
	}
	for w := desde; w < e; w++ {
		x, err := pagadas(w)
		if errors.Is(err, errSinCerrar) {
			return ya, err
		} else if err != nil {
			return 0, fmt.Errorf("no consigo las cuentas de la época %d, para saber qué se ha pagado ya por una aspirante: %w", w, err)
		}
		ya = libro.YaPagado(ya, x)
	}
	return ya, nil
}

// pagadasYa es lo de enseñar de las cuentas de una semana, si ya se ha cerrado: de ahí salen lo ya pagado y quién enseñaba. Se pregunta una vez por cada una.
func (a *Asiento) pagadasYa(ctx context.Context, e uint32) (*libro.Resumen, error) {
	v := &a.ensenaban
	v.mu.Lock()
	x, sabida := v.pagadas[e]
	proxima := v.proxima
	v.mu.Unlock()
	if sabida {
		return x, nil
	}
	if proxima <= e {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		var err error
		proxima, err = a.c.Cadena.ProximaEpoca(c)
		if fin(); err != nil {
			return nil, err
		}
		if proxima <= e {
			return nil, errSinCerrar
		}
	}
	r, err := a.cuentasPagadas(ctx, e)
	if err != nil && !errors.Is(err, errSinPagar) {
		return nil, err
	}
	if r != nil {
		x = &libro.Resumen{Ensenado: r.Ensenado, Aspirante: r.Aspirante}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pagadas == nil || len(v.pagadas) >= maxPagadas {
		v.pagadas = map[uint32]*libro.Resumen{}
	}
	v.pagadas[e], v.proxima = x, max(v.proxima, proxima)
	return x, nil
}

// HistoriaDeEnsenar de una semana: cuánto enseñaba ya cada cuenta (libro.HistoriaDeEnsenar). A todos los puestos les sale lo mismo. nil = nadie. Mientras no se cierre la última semana de la que sale, da error: con las que haya saldría otra
// cosa que al hacer las cuentas.
func (a *Asiento) HistoriaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error) {
	return a.historiaDeEnsenar(ctx, e)
}

func (a *Asiento) historiaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error) {
	v := &a.ensenaban
	v.mu.Lock()
	h, sabida := v.m[e]
	v.mu.Unlock()
	if sabida { // sale de semanas ya cerradas: no cambia
		return h, nil
	}
	h, err := libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return a.pagadasYa(ctx, w) })
	if err == nil {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.m == nil || len(v.m) > 100 {
			v.m = map[uint32]*libro.Ensenaban{}
		}
		v.m[e] = h
	}
	return h, err
}

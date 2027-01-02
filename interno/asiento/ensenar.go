package asiento

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// La parte de enseñar de las cuentas de una semana (sección 5 del protocolo). Cada puesto baja los registros de las carreras y los comprueba por su
// cuenta (paquete carreras). La propuesta fija qué carrera se paga, cuál es su último apunte y con qué nota. De eso sale todo lo demás, así que dos
// puestos no pueden llegar a cuentas distintas por haber preguntado a mesas distintas o en momentos distintos. Lo que mira cada uno antes de firmar es
// si esa es la carrera que tocaba y si ese es de verdad el último apunte, igual que mira que a la lista de trabajos no le falte ninguno.

const (
	// codRegistros: a la propuesta le falta una carrera, o su final, y este puesto los tiene. Quien propone se los pide y vuelve a empezar.
	codRegistros = "faltan_registros"
	// diasRegistros: DIA que se espera, pasada la madurez, a tener enteros los registros de una carrera que habría que pagar. Después se cierra sin ella (esperoHasta).
	diasRegistros = 3
)

// ensena dice si en esta red se paga por enseñar.
func (a *Asiento) ensena() bool { return a.c.Red.Perfil.Ensenar.Parte > 0 }

// tramoDe una semana, en milésimas: sus pasos son los cerrados entre desde y hasta. Los repasos y las expulsiones cuentan hasta corte, que es cuando
// se cierra también la entrega de lo demás.
func tramoDe(l *libro.Reglas, e uint32) (desde, hasta, corte int64) {
	return l.InicioEpoca(e) * 1000, l.FinEpoca(e) * 1000, l.CierreEntrega(e) * 1000
}

// eleccion es la carrera que pagaría este puesto por una semana con lo que tiene ahora.
type eleccion struct {
	x     *tipos.Ensenado // nil = ninguna
	s     *carreras.Semana
	r     *premios.Registros
	de    int        // de qué puesto es la semana, de 1 a 9; 0 = de ninguno (Comienzos.deQuienEs)
	m     int64      // la mejora de la nota
	visto int64      // desde cuándo se sabe, en milésimas
	falta error      // hay una que va antes, y sus registros no están enteros
	esa   candidata  // cuál; sin registros, si es que no se conoce ninguna
	noSe  error      // no se puede saber cuál va antes
	ella  laQueCobra // la aspirante que cobra (aspirantes.go)
}

// candidata es una carrera que se podría pagar esa semana: sus registros hasta el corte, y lo que se enseñó. Sin s, no se ha podido comprobar.
type candidata struct {
	r *premios.Registros
	s *carreras.Semana
}

// pocos es cuándo la tomó otra mesa con los votos de casi nadie. 0 = nunca, o no se sabe.
func (x candidata) pocos() int64 {
	if x.s == nil {
		return 0
	}
	return x.s.Pocos
}

// tomada es cuándo la tomó por primera vez otra mesa a la que no consta que siguiera la gente, con pocos votos o en los primeros pasos, en milésimas. 0 = nunca.
func (x candidata) tomada() int64 {
	if x.s == nil {
		return 0
	}
	return cmp.Or(min(x.s.Pocos, x.s.Pronto), x.s.Pocos, x.s.Pronto)
}

func (l eleccion) ensenanza() *libro.Ensenanza {
	if l.x == nil && l.ella.x == nil {
		return nil
	}
	x := &libro.Ensenanza{Aspirantes: l.ella.d, Antes: l.ella.antes}
	if l.x != nil {
		x.Carrera, x.Ultimo, x.Nota, x.Puesto, x.Mejora, x.Unidades = l.x.Carrera, l.x.Ultimo, l.x.Nota, l.de, l.m, l.s.Unidades
	}
	return x
}

// propone es lo que se escribe de todo eso en una propuesta. nil = nada que pagar.
func (l eleccion) propone() *tipos.Ensenado {
	if l.ella.x == nil {
		return l.x
	}
	x := &tipos.Ensenado{Aspirante: l.ella.x}
	if l.x != nil {
		x.Carrera, x.Ultimo, x.Nota = l.x.Carrera, l.x.Ultimo, l.x.Nota
	}
	return x
}

// pagable dice por qué no se puede pagar una carrera en una semana, o "" si se puede. r llega al menos hasta el corte. El error es que no se puede saber.
func pagable(ctx context.Context, c Comienzos, r *premios.Registros, e uint32, nota *notas.Aprobada) (string, error) {
	if nota != nil && r.Conf.ID != nota.Carrera {
		return "la nota de esa semana es de otra carrera", nil
	}
	if por, err := c.abierta(r, e, nota); err != nil || por != "" {
		return por, err
	}
	if err := c.Vale(ctx, r, e); errors.Is(err, ErrFaltaLaAnterior) || errors.Is(err, errNoSeSabe) {
		return "", err
	} else if err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// sePaga es pagable y, si no hay nota, que la carrera sea de esa semana. Se mira al elegir y al firmar, y no en CarreraVale: de la que sigue otra puede contar un paso que cerró tarde. Una que cierra su primer paso antes de abrirse no cuadra, y se ve sin
// comprobarla entera: si no, quien tuvo un puesto podría abrir una cada semana con un primer paso de entonces, esconder sus ficheros y hacer esperar a los demás.
func sePaga(ctx context.Context, c Comienzos, reglas *libro.Reglas, r *premios.Registros, e uint32, nota *notas.Aprobada) (string, error) {
	if w, ok := reglas.SemanaDeCarrera(r.Conf.Desde); nota == nil && (!ok || w != e) {
		return "no es de esa semana, por cuándo se abrió", nil
	}
	if _, abrio, ok := r.Abrio(); nota == nil && ok && abrio < r.Conf.Desde {
		return "dice que se abrió después de cerrar su primer paso", nil
	}
	return pagable(ctx, c, r, e, nota)
}

// turno de una carrera en su semana, para saber cuál va antes: solo hace falta si hay varias y no hay nota. pocos: cuándo la tomó otra mesa con los votos de casi nadie (carreras.Tomada). Sin comprobarla no se sabe, y entonces sale el mejor que puede
// tener.
func (c Comienzos) turno(ctx context.Context, reglas *libro.Reglas, r *premios.Registros, e uint32, pocos int64) (t libro.Turno, err error) {
	orden, err := c.Orden(ctx, e)
	if err != nil {
		return t, err
	}
	sitio, fue := tipos.NumPuestos, false
	if i := c.queLaAbrio(r); i > 0 {
		quien, _, _ := r.Abrio()
		sitio, fue = orden[i-1], c.Puesto(quien, reglas.FinEpoca(e)-1) != i
	}
	return turnoCon(reglas, sitio, fue, r, e, pocos), nil
}

// turnoCon es lo mismo cuando ya se sabe el sitio de quien la abrió, y si seguía en él al acabar la semana.
func turnoCon(reglas *libro.Reglas, sitio int, fue bool, r *premios.Registros, e uint32, pocos int64) libro.Turno {
	ultimo := r.Conf.Desde
	_, hasta, _ := tramoDe(reglas, e)
	if pocos > 0 {
		hasta = min(hasta, pocos)
	}
	for _, x := range r.Antes(hasta).Cadena {
		if x.Paso {
			ultimo = x.Ms
		}
	}
	return reglas.TurnoDe(r.Conf.ID, sitio, fue, r.Conf.Desde, ultimo)
}

// vaAntes dice si de dos carreras de una semana sin nota vale la primera: la que tiene trabajo comprobado y, si lo tienen las dos, o ninguna, la que va antes. De la que no tiene s no se sabe todavía lo que se enseñó.
//
// pasado: cuando ya manda quien propone (propone.go) se comparan también dos cadenas de la misma carrera, y una que tomó otra mesa puede durar más que la de verdad. Entonces, de las de un mismo puesto va primero la que no tomó nadie. Sigue siendo un solo
// orden entre todas, las de una carrera y las de otras, y hace falta que lo sea.
func (c Comienzos) vaAntes(ctx context.Context, reglas *libro.Reglas, a, b candidata, e uint32, pasado ...bool) (bool, error) {
	if a.s != nil && b.s != nil && (a.s.T > 0) != (b.s.T > 0) {
		return a.s.T > 0, nil
	}
	x, err := c.turno(ctx, reglas, a.r, e, a.pocos())
	if err != nil {
		return false, err
	}
	y, err := c.turno(ctx, reglas, b.r, e, b.pocos())
	if slices.Contains(pasado, true) && (a.tomada() > 0) != (b.tomada() > 0) && x.Sitio == y.Sitio && x.Fue == y.Fue && x.Corta == y.Corta && (!x.Corta || x.Dura == y.Dura) {
		return b.tomada() > 0, err
	}
	return x.Antes(y), err
}

// porTurno da las carreras que se podrían pagar una semana, contando de cada una solo lo cerrado hasta una hora, en milésimas. Primero, la que va antes, por lo que se sepa ya de cada una: al comprobar la que sale primera se puede ver que no duró lo que
// parecía, y entonces va más atrás. porque: por qué de una no se sabe todavía si se podría pagar. sabido: solo lo que ya se conocía aquí a esa hora (loSabido).
func porTurno(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, nota *notas.Aprobada, corte int64, sabido ...int64) (l []carreras.Una, porque map[string]error, err error) {
	desde, hasta, _ := tramoDe(reglas, e)
	va := map[string]libro.Turno{}
	porque = map[string]error{}
	for _, u := range g.Todas() {
		if u.Registros = loSabido(u, sabido...).Antes(corte); !u.Registros.Tiene(desde, hasta) {
			continue
		}
		por, err := sePaga(ctx, c, reglas, u.Registros, e, nota)
		if por != "" {
			continue
		}
		l, porque[u.Conf.ID] = append(l, u), err
	}
	if len(l) < 2 {
		return l, porque, nil
	}
	for _, u := range l {
		pocos := int64(0)
		if s, _ := g.Hecha(u.Conf.ID, u.Registros.Ultimo(), desde, hasta); s != nil {
			pocos = s.Pocos
		}
		if va[u.Conf.ID], err = c.turno(ctx, reglas, u.Registros, e, pocos); err != nil {
			return nil, nil, err
		}
	}
	slices.SortFunc(l, func(a, b carreras.Una) int {
		if va[a.Conf.ID].Antes(va[b.Conf.ID]) {
			return -1
		}
		return 1
	})
	return l, porque, nil
}

// elegir busca, entre las carreras guardadas, la que toca pagar por una semana. Las que no se conocen, o de las que falta algo, no se pueden pagar.
func elegir(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, nota *notas.Aprobada) (l eleccion) {
	_, _, corte := tramoDe(reglas, e)
	return elegirA(ctx, g, reglas, c, e, nota, corte)
}

// elegirA es lo mismo, contando de cada carrera solo lo cerrado hasta una hora, en milésimas. Va por su orden hasta la primera que cuadra y tiene trabajo comprobado: de las que van detrás no hace falta ni tener lo que escribieron los equipos, así que con
// esconderlo nadie que vaya detrás hace esperar a los demás. Si al comprobar una se ve que la tomó otra mesa con los votos de casi nadie, se ordenan otra vez: con eso solo puede ir más atrás, nunca más adelante, así que la que queda primera ya comprobada
// va antes que todas.
func elegirA(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, nota *notas.Aprobada, corte int64, sabido ...int64) (l eleccion) {
	desde, hasta, _ := tramoDe(reglas, e)
	hay, porque, err := porTurno(ctx, g, reglas, c, e, nota, corte, sabido...)
	if err != nil {
		return eleccion{noSe: err}
	}
	contada := map[string]bool{}
	for i := 0; i < len(hay); i++ {
		u := hay[i]
		r, s, err := u.Registros, (*carreras.Semana)(nil), porque[u.Conf.ID]
		if err == nil {
			s, err = g.Semana(ctx, u.Conf.ID, r.Ultimo(), desde, hasta)
		}
		if s != nil && s.Pocos > 0 && len(hay) > 1 && !contada[u.Conf.ID] {
			contada[u.Conf.ID] = true
			if hay, porque, err = porTurno(ctx, g, reglas, c, e, nota, corte, sabido...); err != nil {
				return eleccion{noSe: err}
			}
			i, l = -1, eleccion{}
			continue
		}
		if errors.Is(err, carreras.ErrNoCuadra) {
			continue // no es una carrera de verdad
		} else if err != nil {
			if l.falta == nil {
				l.falta, l.esa.r = fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err), r
			}
			continue
		}
		if l.s != nil && s.T == 0 {
			continue
		}
		l.s, l.r, l.x, l.de = s, r, &tipos.Ensenado{Carrera: s.Carrera, Ultimo: s.Ultimo}, c.deQuienEs(reglas, candidata{r, s}, e, nota)
		l.visto = max(s.Visto, u.VistoHasta(len(r.Cadena)))
		if nota != nil {
			l.x.Nota, l.m = nota.Sha256, nota.Mejora
		}
		if s.T > 0 {
			break
		}
	}
	if nota != nil && l.x == nil && l.falta == nil {
		if _, ok := g.La(nota.Carrera); !ok {
			l.falta = fmt.Errorf("la carrera %.12s…, que es la de la nota de esa semana, no la enseña nadie", nota.Carrera)
		}
	}
	return l
}

// sabeIA falla si este puesto no sabe seguro a qué IA se enseñó en una semana, con qué receta y desde dónde. Que le falte ese fichero no quiere decir que lo enseñado no valga: no se mira hasta que lo tenga.
func (a *Asiento) sabeIA(ctx context.Context, e uint32) error {
	return a.c.Vigencias.AlMenos(ctx, a.r.UltimoTurno(e, a.ahora().Unix()))
}

// sabeSillas falla si este puesto no sabe seguro quién ocupaba los nueve al acabar una semana. De quién abrió una carrera depende si se paga, y además se escribe en las cuentas: con una historia más corta le saldrían otras que a los demás.
func (a *Asiento) sabeSillas(ctx context.Context, e uint32) error {
	if a.c.Cadena == nil || a.r.Sillas().Al() >= a.r.FinEpoca(e) {
		return nil
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	ahora, err := a.c.Cadena.Ahora(c)
	if err != nil {
		return fmt.Errorf("no puedo leer la hora de la cadena: %w", err)
	}
	return a.sil.AlMenos(c, min(ahora, a.r.FinEpoca(e)))
}

// iaSabida es una marca de cuándo supo este puesto que la red pasaba a enseñar a otra IA.
type iaSabida struct {
	mu        sync.Mutex
	vigencias int   // las que conocía entonces
	ms        int64 // 0 = ya lo sabía al arrancar
}

// preguntarDesde es cuándo hay que haber preguntado a todos para poder decir que de una semana no hay ninguna carrera: después de corte y de saber a qué IA se enseñaba. Las de una IA que no era la de la red
// ni se bajan, así que lo que se preguntó antes no cuenta.
func (a *Asiento) preguntarDesde(corte int64) int64 {
	a.ia.mu.Lock()
	defer a.ia.mu.Unlock()
	if n := len(a.r.Vigencias()); n != a.ia.vigencias {
		a.ia.vigencias, a.ia.ms = n, a.ahora().UnixMilli()+1
	}
	return max(corte, a.ia.ms)
}

// elegir es lo que pagaría este puesto por enseñar en una semana.
func (a *Asiento) elegir(ctx context.Context, e uint32) (l eleccion, err error) {
	if !a.ensena() {
		return l, nil
	}
	if a.c.Carreras == nil {
		return l, errors.New("este puesto no puede comprobar lo que se ha enseñado")
	}
	if err := a.sabeIA(ctx, e); err != nil {
		return l, err
	}
	if err := a.sabeSillas(ctx, e); err != nil {
		return l, err
	}
	nota, err := a.notaParaCerrar(ctx, e)
	if err != nil {
		return l, err
	}
	if nota != nil {
		a.c.Carreras.Pide(nota.Carrera)
	}
	if l, si := a.fijada(ctx, e, nota); si {
		return l, nil
	}
	if l = elegir(ctx, a.c.Carreras, a.r, a.comienzos(), e, nota); l.noSe != nil {
		return l, l.noSe
	}
	if _, _, corte := tramoDe(a.r, e); l.x == nil && l.falta == nil && a.c.Carreras.Mirado() < a.preguntarDesde(corte) {
		l.falta = errors.New("acabo de arrancar y todavía no he preguntado a todos si hay alguna carrera")
	} else if l.x == nil && l.falta == nil && corte < 1000*a.abierto { // quien lo ocupaba antes la habría visto
		l.falta = errors.New("este puesto es nuevo y no conoce ninguna carrera de esa semana: puede que otro puesto o alguna puerta la tenga")
	}
	a.fijar(e, l)
	return l, nil
}

// esperoHasta es hasta cuándo se niega este puesto a cerrar una semana sin una carrera de la que aún le faltan registros. A quien acaba de ocupar un puesto le esperan semanas que maduraron hace mucho, y
// todavía los está copiando: su plazo empieza con él. Si no, seis recién llegados cerrarían a toda prisa, y sin pagar a nadie, lo que un séptimo sí tiene.
func (a *Asiento) esperoHasta(e uint32) int64 {
	return max(a.r.CuentasDesde(e), a.abierto) + esperaRegistros(a.c.Red.Perfil.Dia)
}

// esperaRegistros son diasRegistros, en segundos. Donde un DIA dura segundos, que es solo en las redes de prueba, un cuarto de hora: bajar los registros, y el programa con el que se comprueban, tarda minutos
// de verdad.
func esperaRegistros(dia int64) int64 { return max(diasRegistros*dia, min(15*60, 20*dia)) }

// miEnsenado es lo que este puesto pondría en una propuesta. Si a la carrera que va antes le faltan registros, la espera unos días antes de pagar la siguiente, o de cerrar sin ninguna. sinElla: sin mirar qué aspirante cobra.
func (a *Asiento) miEnsenado(ctx context.Context, e uint32, sinElla ...bool) (eleccion, error) {
	l, err := a.elegir(ctx, e)
	if err == nil && l.falta != nil && a.ahora().Unix() < a.esperoHasta(e) {
		err = fmt.Errorf("espero a tener enteros los registros de lo que se enseñó en la época %d: %w", e, l.falta)
	}
	if err == nil && a.ensena() && !slices.Contains(sinElla, true) {
		l.ella, err = a.miAspirante(ctx, e, l)
	}
	return l, err
}

// revisarEnsenado comprueba lo que dice una propuesta de la parte de enseñar y devuelve lo que sale de ahí. cuando es el momento en que se hizo: lo que
// este puesto supo después, o justo antes, no se le puede exigir.
func (a *Asiento) revisarEnsenado(ctx context.Context, e uint32, x *tipos.Ensenado, quien int, cuando time.Time) (*libro.Ensenanza, error) {
	if !a.ensena() {
		if x != nil {
			return nil, no(http.StatusConflict, "ensenado", "En esta red no se paga por enseñar.")
		}
		return nil, nil
	}
	var ella *tipos.EnsenadoAspirante
	if x != nil {
		ella = x.Aspirante
	}
	if ella != nil && x.Carrera == "" && x.Ultimo == "" && x.Nota == "" { // solo cobra ella
		x = nil
	}
	l, err := a.revisarLaDeLaRed(ctx, e, x, quien, cuando)
	if err == nil {
		l.ella, err = a.revisarAspirante(ctx, e, ella, l, quien, cuando)
	}
	if err != nil {
		return nil, err
	}
	return l.ensenanza(), nil
}

func (a *Asiento) revisarLaDeLaRed(ctx context.Context, e uint32, x *tipos.Ensenado, quien int, cuando time.Time) (l eleccion, err error) {
	noPuedo := func(err error) error {
		return no(http.StatusServiceUnavailable, "registros", "Este puesto no consigue comprobar lo que se enseñó: %v.", err)
	}
	mia, err := a.elegir(ctx, e)
	if err != nil {
		return l, noPuedo(err)
	}
	exigible := cuando.Add(-a.t.Gracia).UnixMilli()
	// Quien firmó unas cuentas ya publicadas miró su reloj, y cuando se publicaron lo dice la cadena, que puede ir un poco por detrás: por unos segundos no se vetan.
	manda := a.mandaQuienPropone(e, cuando.Add(entre(a.ahora().Sub(cuando), 0, a.t.Gracia)).Unix())
	if manda && mia.x != nil && !a.laPuedenMirar(ctx, e, mia.x) {
		mia = eleccion{}
	}
	falta := func(carrera, que string, v ...any) error {
		z := no(http.StatusConflict, codRegistros, que, v...)
		z.IDs = []string{carrera}
		return z
	}
	if x == nil {
		switch {
		case mia.x != nil && mia.visto <= exigible:
			return l, falta(mia.x.Carrera, "La propuesta no paga a quien enseñó, y aquí están enteros los registros de la carrera %.12s….", mia.x.Carrera)
		case mia.x == nil && mia.falta != nil && cuando.Unix() < a.esperoHasta(e):
			return l, noPuedo(mia.falta)
		}
		return l, nil
	}
	if !libro.EsID(x.Carrera) || !libro.EsID(x.Ultimo) || x.Nota != "" && !libro.EsID(x.Nota) {
		return l, no(http.StatusBadRequest, "ensenado", "La propuesta no dice bien qué carrera se paga.")
	}
	nota, err := a.notaParaCerrar(ctx, e)
	if err != nil {
		return l, noPuedo(err)
	}
	if x.Nota != nota.Huella() {
		return l, no(http.StatusConflict, "nota", "La nota aprobada de esa semana no es la que dice la propuesta.")
	}
	desde, hasta, corte := tramoDe(a.r, e)
	var r *premios.Registros
	if manda { // no se mira si la cadena es la de aquí: se hacen las cuentas con la suya (propone.go)
		r, err = a.laDeQuienPropone(ctx, e, x, quien)
	} else {
		r, err = a.hasta(ctx, x, quien)
	}
	if u, ok := a.c.Carreras.La(x.Carrera); err != nil && !manda && ok && len(u.Registros.Antes(corte).Cadena) > 0 && u.VistoHasta(1) <= exigible {
		return l, falta(x.Carrera, "La cadena de la carrera %.12s… que hay aquí, y que es la buena, no pasa por el último apunte de la propuesta.", x.Carrera)
	} else if err != nil {
		return l, noPuedo(err)
	}
	if n := len(r.Cadena); n == 0 || r.Cadena[n-1].Ms >= corte {
		return l, no(http.StatusConflict, "ensenado", "El último apunte de la propuesta es de después del cierre de esa semana.")
	}
	c := a.comienzos()
	por, err := sePaga(ctx, c, a.r, r, e, nota)
	if (err != nil || por != "") && r.Conf.SigueA != "" { // de la que sigue puede haber dos cadenas, y partir de la que aquí no está
		a.c.Carreras.TraerAnteriores(ctx, a.basesDesde(quien), x.Carrera)
		por, err = sePaga(ctx, c, a.r, r, e, nota)
	}
	for _, i := range ordenDesde(quien) { // si sigue a otra que aquí no está, la tendrá quien propone, o los demás
		var f laAnterior
		if !errors.As(err, &f) {
			break
		}
		if i != a.yo && a.pedirCarrera(ctx, i, f.carrera) == nil {
			por, err = sePaga(ctx, c, a.r, r, e, nota)
		}
	}
	if err != nil {
		return l, noPuedo(err)
	}
	if por != "" {
		return l, no(http.StatusConflict, "ensenado", "Esa carrera no se paga: %s.", por)
	}
	// ¿Es ese el último? Lo que he sabido hace un momento no es motivo para negarse, como con los trabajos.
	u, ok := a.c.Carreras.La(x.Carrera)
	if !ok {
		return l, noPuedo(errors.New("acabo de quitar sus registros"))
	}
	n, mio, v := len(r.Cadena), u.Registros.Antes(corte), u.VistoHasta(len(r.Cadena)+1)
	if manda { // Solo se mira contra lo que pagaría este puesto: si no, alargándola un poco antes de cada intento no se acabaría nunca. Y si a la de aquí la tomó otra mesa después de donde acaba la suya, tampoco: la que no tomó nadie la firman todos (vaAntes).
		if mio, v = mia.r, mia.visto; mia.x == nil || mia.x.Carrera != x.Carrera || (candidata{mia.r, mia.s}).tomada() > r.Cadena[n-1].Ms {
			v = 0
		}
	}
	if v > 0 && v <= exigible && len(mio.Cadena) > n {
		if _, pasa := mio.Hasta(x.Ultimo); pasa {
			return l, falta(x.Carrera, "A la propuesta le faltan los últimos %d apuntes de la carrera %.12s….", len(mio.Cadena)-n, x.Carrera)
		}
	}
	var s *carreras.Semana
	if manda {
		s, err = a.comprobarla(ctx, e, quien, x.Carrera, x.Ultimo)
	} else {
		s, err = a.c.Carreras.Semana(ctx, x.Carrera, x.Ultimo, desde, hasta)
	}
	if errors.Is(err, carreras.ErrNoCuadra) {
		return l, no(http.StatusConflict, "ensenado", "Esa carrera no se paga: %v.", err)
	} else if err != nil {
		return l, noPuedo(err)
	}
	suya := candidata{r, s}
	// Entre dos carreras, la que va antes. Pasado el plazo, de la misma vale la de quien propone, menos si la tomó otra mesa sin que conste que la siguiera la gente, y con eso va detrás de la de aquí: separarse de una honrada a solas, sin un relevo, solo
	// lo puede hacer quien tiene el mando. Si no, al que le tocaba justo entonces se quedaba con la semana de otro, con una versión escrita a solas.
	if nota == nil && mia.x != nil && mia.visto <= exigible && (mia.x.Carrera != x.Carrera || manda && suya.tomada() > 0) {
		if antes, err := c.vaAntes(ctx, a.r, candidata{mia.r, mia.s}, suya, e, manda); err != nil {
			return l, noPuedo(err)
		} else if antes {
			return l, falta(mia.x.Carrera, "Esa semana se paga la carrera %.12s…, que va antes.", mia.x.Carrera)
		}
	}
	if nota == nil && mia.esa.r != nil && mia.esa.r.Conf.ID != x.Carrera && cuando.Unix() < a.esperoHasta(e) { // se la espera, como quien propone
		if antes, err := c.vaAntes(ctx, a.r, mia.esa, suya, e); err != nil || antes {
			return l, noPuedo(cmp.Or(err, mia.falta))
		}
	}
	if l.x, l.s, l.r, l.de = x, s, r, c.deQuienEs(a.r, suya, e, nota); nota != nil {
		l.m = nota.Mejora
	}
	return l, nil
}

// hasta da la cadena de una carrera hasta el apunte que dice una propuesta. Si aquí no está, se le pide a quien propone y después a los demás.
func (a *Asiento) hasta(ctx context.Context, x *tipos.Ensenado, quien int) (*premios.Registros, error) {
	mirar := func() *premios.Registros {
		if u, ok := a.c.Carreras.La(x.Carrera); ok {
			if r, ok := u.Registros.Hasta(x.Ultimo); ok {
				return r
			}
		}
		return nil
	}
	err := errors.New("nadie enseña esa carrera hasta ese apunte")
	for _, i := range ordenDesde(quien) {
		if r := mirar(); r != nil {
			return r, nil
		}
		if i != a.yo {
			err = errors.Join(err, a.pedirCarrera(ctx, i, x.Carrera))
		}
	}
	if r := mirar(); r != nil {
		return r, nil
	}
	return nil, err
}

// pedirCarrera trae de otro puesto lo que él tenga de una carrera y aquí falte.
func (a *Asiento) pedirCarrera(ctx context.Context, i int, carrera string) error {
	b := a.base(i)
	if b == "" {
		return errSinDireccion
	}
	return a.c.Carreras.DePuesto(ctx, b, carrera)
}

// pasoEnsenar baja lo que falte de las carreras y deja comprobadas las semanas que están por cerrar: cuando haya que firmar, ya está hecho.
func (a *Asiento) pasoEnsenar(ctx context.Context) {
	if !a.ensena() || a.c.Carreras == nil || a.yo == SinPuesto {
		return
	}
	a.preguntarDesde(0) // si ha cambiado, que cuente esta vuelta
	a.seguro("carreras", func() error { a.c.Carreras.Paso(ctx); return nil })
	if err := a.c.Carreras.SinSitio(); err != nil { // sin los registros, estos puestos no firman lo que se paga por enseñar: que se vea
		a.problema("disco_carreras", "este puesto no puede guardar lo que hace falta para pagar por enseñar", err)
	} else {
		a.resuelto("disco_carreras")
	}
	if a.c.Cadena == nil || !a.lista.Load() {
		return
	}
	a.seguro("ensenado", func() error {
		a.buscarAnteriores(ctx)
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		proxima, err := a.c.Cadena.ProximaEpoca(c)
		fin()
		if err != nil {
			return err
		}
		defer a.pasoEncargos(ctx, proxima)
		for e := proxima; a.ahora().Unix() >= a.r.CierreEntrega(e); e++ {
			if l, err := a.elegir(ctx, e); err != nil {
				return err
			} else if l.falta != nil {
				a.reg.Debug("a los registros de lo que se enseñó les falta algo", "epoca", e, "falta", l.falta)
			}
		}
		return nil
	})
}

// viva dice si lo que se cerró en un momento está todavía por pagar, o se pagó hace poco: solo se guarda eso.
func (a *Asiento) viva(ms int64) bool {
	e, ok := a.r.EpocaEn(ms / 1000)
	if !ok {
		return false
	}
	s, _, err := a.alm.epoca(e)
	return err != nil || !s.Borrada
}

// pagada dice si lo que se cerró en un momento ya se pagó.
func (a *Asiento) pagada(ms int64) bool {
	e, ok := a.r.EpocaEn(ms / 1000)
	if !ok {
		return false
	}
	s, _, err := a.alm.epoca(e)
	return err == nil && s.Estado == ePagada
}

// corte dice, en milésimas, desde cuándo no entra nada más en las cuentas de la semana de ese momento.
func (a *Asiento) corte(ms int64) int64 {
	e, ok := a.r.EpocaEn(ms / 1000)
	if !ok {
		return math.MaxInt64
	}
	_, _, corte := tramoDe(a.r, e)
	return corte
}

// Cobra dice si una cuenta puede ganar algo por enseñar.
func Cobra(r *libro.Reglas) func(common.Address) bool {
	return func(d common.Address) bool { return !r.EsEmpresa(d) && r.Red.Admite(texto(d)) }
}

// Reservada dice si a una carrera hay que guardarle sitio aunque lleguen otras: su primer paso lo cerró quien la abrió, y era uno de los nueve puestos. Es lo
// único que no se puede inventar cualquiera. Las demás solo se pagan con una nota aprobada, y entonces se piden por su nombre (carreras.Guarda.Pide).
func Reservada(r *libro.Reglas) func(*premios.Registros) bool {
	return func(x *premios.Registros) bool {
		quien, ms, ok := x.Abrio()
		if ok {
			_, ok = r.Sillas().De(quien, ms/1000)
		}
		return ok
	}
}

// Interesa dice si una carrera se podría pagar en esta red: las que no enseñan con su receta a su IA, a una que lo fue o a una aspirante de las que se conocen, ni se bajan.
func Interesa(r *libro.Reglas, conoce ...func(string) (aspirantes.Aspirante, bool)) func(premios.Conf) bool {
	conoce = append(conoce, Conocidas(r, nil))
	return func(c premios.Conf) bool {
		if c.DeOtra(r.Red.Contratos.Liquidador) {
			return false
		}
		if r.Red.Perfil.Ensenar.Parte == 0 || c.Aspirante == "" {
			return r.Red.Perfil.Ensenar.Parte > 0 && r.Ensenada("", c.Receta)
		}
		return slices.ContainsFunc(conoce, func(f func(string) (aspirantes.Aspirante, bool)) bool {
			x, ok := f(c.Aspirante)
			return ok && c.EsDe(x)
		})
	}
}

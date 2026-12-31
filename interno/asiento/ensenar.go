package asiento

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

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
	m     int64       // la mejora de la nota
	visto int64       // desde cuándo se sabe, en milésimas
	falta error       // hay una que habría que pagar, y sus registros no están enteros
	todas []candidata // las que se podrían pagar, también la elegida
}

// candidata es una carrera que se podría pagar esa semana: sus registros hasta el corte, y lo que se enseñó.
type candidata struct {
	r *premios.Registros
	s *carreras.Semana
}

func (l eleccion) ensenanza() *libro.Ensenanza {
	if l.x == nil {
		return nil
	}
	return &libro.Ensenanza{Carrera: l.x.Carrera, Ultimo: l.x.Ultimo, Nota: l.x.Nota, Mejora: l.m, Unidades: l.s.Unidades}
}

// mejorQue: más unidades; si son las mismas, la de identificador menor.
func mejorQue(a, b *carreras.Semana) bool { return a.T > b.T || a.T == b.T && a.Carrera < b.Carrera }

// pagable dice por qué no se puede pagar una carrera en una semana, o "" si se puede. r llega al menos hasta el corte. El error es que no se puede saber.
func pagable(ctx context.Context, c Comienzos, r *premios.Registros, e uint32, nota *notas.Aprobada) (string, error) {
	if nota != nil && r.Conf.ID != nota.Carrera {
		return "la nota de esa semana es de otra carrera", nil
	}
	if por := c.abierta(r, nota); por != "" {
		return por, nil
	}
	if err := c.Vale(ctx, r, e); errors.Is(err, ErrFaltaLaAnterior) {
		return "", err
	} else if err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// elegir busca, entre las carreras guardadas, la que toca pagar por una semana. Las que no se conocen, o de las que falta algo, no se pueden pagar.
func elegir(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, nota *notas.Aprobada) (l eleccion) {
	_, _, corte := tramoDe(reglas, e)
	return elegirA(ctx, g, reglas, c, e, nota, corte)
}

// elegirA es lo mismo, contando de cada carrera solo lo cerrado hasta una hora, en milésimas.
func elegirA(ctx context.Context, g *carreras.Guarda, reglas *libro.Reglas, c Comienzos, e uint32, nota *notas.Aprobada, corte int64) (l eleccion) {
	desde, hasta, _ := tramoDe(reglas, e)
	for _, u := range g.Todas() {
		r := u.Registros.Antes(corte)
		if !r.Tiene(desde, hasta) {
			continue
		}
		if por, err := pagable(ctx, c, r, e, nota); err != nil {
			l.falta = fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err)
			continue
		} else if por != "" {
			continue
		}
		s, err := g.Semana(ctx, u.Conf.ID, r.Ultimo(), desde, hasta)
		switch {
		case errors.Is(err, carreras.ErrNoCuadra):
			continue // no es una carrera de verdad
		case err != nil:
			l.falta = fmt.Errorf("la carrera %.12s…: %w", u.Conf.ID, err)
			continue
		}
		l.todas = append(l.todas, candidata{r, s})
		if l.s == nil || mejorQue(s, l.s) {
			l.s, l.x = s, &tipos.Ensenado{Carrera: s.Carrera, Ultimo: s.Ultimo}
			l.visto = max(s.Visto, u.VistoHasta(len(r.Cadena)))
			if nota != nil {
				l.x.Nota, l.m = nota.Sha256, nota.Mejora
			}
		}
	}
	if nota != nil && l.x == nil && l.falta == nil {
		if _, ok := g.La(nota.Carrera); !ok {
			l.falta = fmt.Errorf("la carrera %.12s…, que es la de la nota de esa semana, no la enseña nadie", nota.Carrera)
		}
	}
	return l
}

// elegir es lo que pagaría este puesto por enseñar en una semana.
func (a *Asiento) elegir(ctx context.Context, e uint32) (l eleccion, err error) {
	if !a.ensena() {
		return l, nil
	}
	if a.c.Carreras == nil {
		return l, errors.New("este puesto no puede comprobar lo que se ha enseñado")
	}
	nota, err := a.notaParaCerrar(ctx, e)
	if err != nil {
		return l, err
	}
	if nota != nil {
		a.c.Carreras.Pide(nota.Carrera)
	}
	l = elegir(ctx, a.c.Carreras, a.r, a.comienzos(), e, nota)
	if _, _, corte := tramoDe(a.r, e); l.x == nil && l.falta == nil && a.c.Carreras.Mirado() < corte {
		l.falta = errors.New("acabo de arrancar y todavía no he preguntado a todos si hay alguna carrera")
	} else if l.x == nil && l.falta == nil && corte < 1000*a.abierto { // quien lo ocupaba antes la habría visto
		l.falta = errors.New("este puesto es nuevo y no conoce ninguna carrera de esa semana: puede que otro puesto o alguna puerta la tenga")
	}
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

// miEnsenado es lo que este puesto pondría en una propuesta. Si hay una carrera que pagar y aún faltan registros, espera unos días antes de cerrar sin ella.
func (a *Asiento) miEnsenado(ctx context.Context, e uint32) (eleccion, error) {
	l, err := a.elegir(ctx, e)
	if err == nil && l.x == nil && l.falta != nil && a.ahora().Unix() < a.esperoHasta(e) {
		err = fmt.Errorf("espero a tener enteros los registros de lo que se enseñó en la época %d: %w", e, l.falta)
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
	noPuedo := func(err error) error {
		return no(http.StatusServiceUnavailable, "registros", "Este puesto no consigue comprobar lo que se enseñó: %v.", err)
	}
	mia, err := a.elegir(ctx, e)
	if err != nil {
		return nil, noPuedo(err)
	}
	exigible := cuando.Add(-a.t.Gracia).UnixMilli()
	falta := func(carrera, que string, v ...any) error {
		z := no(http.StatusConflict, codRegistros, que, v...)
		z.IDs = []string{carrera}
		return z
	}
	if x == nil {
		switch {
		case mia.x != nil && mia.visto <= exigible:
			return nil, falta(mia.x.Carrera, "La propuesta no paga a quien enseñó, y aquí están enteros los registros de la carrera %.12s….", mia.x.Carrera)
		case mia.x == nil && mia.falta != nil && cuando.Unix() < a.esperoHasta(e):
			return nil, noPuedo(mia.falta)
		}
		return nil, nil
	}
	if !libro.EsID(x.Carrera) || !libro.EsID(x.Ultimo) || x.Nota != "" && !libro.EsID(x.Nota) {
		return nil, no(http.StatusBadRequest, "ensenado", "La propuesta no dice bien qué carrera se paga.")
	}
	nota, err := a.notaParaCerrar(ctx, e)
	if err != nil {
		return nil, noPuedo(err)
	}
	if x.Nota != nota.Huella() {
		return nil, no(http.StatusConflict, "nota", "La nota aprobada de esa semana no es la que dice la propuesta.")
	}
	desde, hasta, corte := tramoDe(a.r, e)
	r, err := a.hasta(ctx, x, quien)
	if u, ok := a.c.Carreras.La(x.Carrera); err != nil && ok && len(u.Registros.Antes(corte).Cadena) > 0 && u.VistoHasta(1) <= exigible {
		return nil, falta(x.Carrera, "La cadena de la carrera %.12s… que hay aquí, y que es la buena, no pasa por el último apunte de la propuesta.", x.Carrera)
	} else if err != nil {
		return nil, noPuedo(err)
	}
	if n := len(r.Cadena); n == 0 || r.Cadena[n-1].Ms >= corte {
		return nil, no(http.StatusConflict, "ensenado", "El último apunte de la propuesta es de después del cierre de esa semana.")
	}
	por, err := pagable(ctx, a.comienzos(), r, e, nota)
	for _, i := range ordenDesde(quien) { // si sigue a otra que aquí no está, la tendrá quien propone, o los demás
		var f laAnterior
		if !errors.As(err, &f) {
			break
		}
		if i != a.yo && a.pedirCarrera(ctx, i, f.carrera) == nil {
			por, err = pagable(ctx, a.comienzos(), r, e, nota)
		}
	}
	if err != nil {
		return nil, noPuedo(err)
	}
	if por != "" {
		return nil, no(http.StatusConflict, "ensenado", "Esa carrera no se paga: %s.", por)
	}
	// ¿Es ese el último? Lo que he sabido hace un momento no es motivo para negarse, como con los trabajos.
	u, _ := a.c.Carreras.La(x.Carrera)
	if n := len(r.Cadena); len(u.Registros.Antes(corte).Cadena) > n {
		if v := u.VistoHasta(n + 1); v > 0 && v <= exigible {
			return nil, falta(x.Carrera, "A la propuesta le faltan los últimos %d apuntes de la carrera %.12s….", len(u.Registros.Antes(corte).Cadena)-n, x.Carrera)
		}
	}
	s, err := a.c.Carreras.Semana(ctx, x.Carrera, x.Ultimo, desde, hasta)
	if errors.Is(err, carreras.ErrNoCuadra) {
		return nil, no(http.StatusConflict, "ensenado", "Esa carrera no se paga: %v.", err)
	} else if err != nil {
		return nil, noPuedo(err)
	}
	if mia.x != nil && mia.x.Carrera != x.Carrera && mejorQue(mia.s, s) && mia.visto <= exigible {
		return nil, falta(mia.x.Carrera, "Esa semana se paga la carrera %.12s…, en la que se enseñó más.", mia.x.Carrera)
	}
	l := eleccion{x: x, s: s}
	if nota != nil {
		l.m = nota.Mejora
	}
	return l.ensenanza(), nil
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
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		proxima, err := a.c.Cadena.ProximaEpoca(c)
		fin()
		if err != nil {
			return err
		}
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

// Interesa dice si una carrera se podría pagar en esta red: las que no siguen su receta ni se bajan.
func Interesa(r *libro.Reglas) func(premios.Conf) bool {
	return func(c premios.Conf) bool {
		x := r.Red.Perfil.Ensenar
		return x.Parte > 0 && (x.Receta == "" || x.Receta == c.Receta)
	}
}

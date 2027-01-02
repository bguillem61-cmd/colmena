package asiento

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// ensenado rehace la parte de enseñar de una época. De las cuentas publicadas solo toma qué carrera dicen que se paga, hasta qué apunte y con qué nota: mira si
// era la que tocaba, baja sus registros de los puestos, comprueba la cadena, vuelve a poner todas las notas y cuenta. Si las cuentas no se conocen, lo que tocaría
// pagar con lo que enseñan hoy los puestos.
//
// sinMirar dice por qué no se ha podido comprobar aquí, y entonces devuelve lo que dicen las cuentas: así se puede comprobar todo lo demás, sin dar esto por bueno.
func (c *Comprobador) ensenado(ctx context.Context, e uint32, dicen *libro.Resumen, res *Comprobacion) (x *libro.Ensenanza, sinMirar string, err error) {
	if c.Reglas.Red.Perfil.Ensenar.Parte == 0 {
		return nil, "", nil
	}
	var m *miraAspirantes
	if x, sinMirar, err = c.laDeLaRed(ctx, e, dicen, res, &m); err != nil {
		return x, sinMirar, err
	}
	if m != nil {
		defer os.RemoveAll(m.dir)
	}
	y, antes, porque := c.lasAspirantes(ctx, e, dicen, res, m, x)
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if len(y) > 0 {
		if x == nil {
			x = &libro.Ensenanza{}
		}
		x.Aspirantes, x.Antes = y, antes
	}
	return x, cmp.Or(sinMirar, porque), nil
}

// GuardaDeComprobar pone los ajustes con los que guarda registros quien solo comprueba unas cuentas. De las aspirantes, la que haga falta y ninguna más: las carreras las abre cualquiera, y con unas cuantas muy
// grandes se le llenaría el disco y no le cabría la que tiene que mirar.
func GuardaDeComprobar(r *libro.Reglas, x carreras.Config) carreras.Config {
	if x.Limites == nil {
		l := carreras.LimitesNormales
		x.Limites = &l
	}
	x.Limites.Ajenas, x.Reservada, x.Aspirante = 0, Reservada(r), PesoDe(r, nil)
	return x
}

// registrosDe trae de los puestos los registros de una carrera de la que todavía no se tiene todo. noCabe: algo no se ha guardado porque aquí falta disco, y no porque no lo den.
func (c *Comprobador) registrosDe(ctx context.Context, g *carreras.Guarda, id string) (noCabe bool) {
	fallan := g.EnteroDePuestos(ctx, c.Puestos, id, func(van int64) { c.di("van %d MB de registros, y todavía faltan: sigo bajando", van>>20) })
	for _, u := range c.Puestos {
		if err := fallan[u]; err != nil && ctx.Err() == nil {
			c.di("%s no da los registros enteros: %v", u, err)
			noCabe = noCabe || carreras.NoCabe(err)
		}
	}
	return noCabe
}

// lasAspirantes rehace lo de la aspirante que cobró. Que no cobrara una que podía no hace malas las cuentas: a una aspirante no se la espera. Pero se dice. porque: por qué no se ha podido comprobar, y
// entonces da lo que dicen las cuentas.
func (c *Comprobador) lasAspirantes(ctx context.Context, e uint32, dicen *libro.Resumen, res *Comprobacion, m *miraAspirantes, red *libro.Ensenanza) (l []libro.DeAspirante, antes *libro.Ensenaban, porque string) {
	aviso := func(f string, v ...any) { res.Avisos = append(res.Avisos, fmt.Sprintf(f, v...)) }
	var suyo *libro.PagoAspirante
	if dicen != nil && dicen.Aspirante != nil {
		suyo = dicen.Aspirante
		c.di("La época %d paga también por enseñar a la aspirante %.12s…: compruebo sus registros y su nota", e, suyo.Aspirante)
	}
	if m == nil {
		if suyo != nil {
			l, antes = loQueDicen(suyo, c.Reglas.MinCuentas())
			return l, antes, "este programa no sabe comprobar los registros de una carrera"
		}
		return nil, nil, ""
	}
	if suyo != nil {
		m.ademas = suyo.Aspirante
	}
	q, pedidas := m.cobra(ctx, e, red), map[string]bool{}
	for id := laQueFalta(q.falta); id != "" && !pedidas[id] && ctx.Err() == nil; id = laQueFalta(q.falta) {
		pedidas[id] = true
		c.registrosDe(ctx, m.g, id)
		q = m.cobra(ctx, e, red)
	}
	switch {
	case suyo == nil && q.x != nil && dicen != nil:
		aviso("esta época se cerró sin pagar a la aspirante %.12s…, que podía cobrar: o sus registros llegaron tarde o la dejaron fuera", q.x.ID)
		return nil, nil, ""
	case suyo == nil && q.falta != nil:
		aviso("no puedo saber si tocaba pagar a alguna aspirante: %v", q.falta)
		return nil, nil, ""
	case suyo == nil: // si las cuentas todavía no se conocen, lo que tocaría
	case q.falta != nil:
		l, antes = loQueDicen(suyo, c.Reglas.MinCuentas())
		return l, antes, q.falta.Error()
	case q.x == nil:
		aviso("las cuentas pagan a la aspirante %.12s…, y no tocaba pagar a ninguna", suyo.Aspirante)
	case q.x.ID != suyo.Aspirante || q.x.Carrera != suyo.Carrera || q.x.Nota != suyo.Nota:
		aviso("las cuentas pagan a la aspirante %.12s…, y la que cobra esa semana es la %.12s…", suyo.Aspirante, q.x.ID)
	}
	return q.d, q.antes, ""
}

// loQueDicen inventa una sola aspirante, y una historia, con las que sale lo que dicen unas cuentas. Quiénes le enseñaron sin cobrar no lo dicen, y da igual: basta con que haya las que hacen falta y sumen lo mismo.
func loQueDicen(y *libro.PagoAspirante, minimo int) ([]libro.DeAspirante, *libro.Ensenaban) {
	x := libro.DeAspirante{Aspirante: y.Aspirante, Carrera: y.Carrera, Ultimo: y.Ultimo, Nota: y.Nota, Mejora: y.Mejora, Supera: y.Mejora, Unidades: map[common.Address]int64{}}
	h, queda := &libro.Ensenaban{Semana: y.Semana, Semanas: y.Semanas, De: map[common.Address]int64{}}, y.T-y.R
	for _, z := range y.Cuentas {
		x.Unidades[z.Cuenta], h.De[z.Cuenta] = z.Unidades, z.Unidades
	}
	for i := 0; len(x.Unidades) < minimo; i++ {
		x.Unidades[common.Address{19: byte(i + 1)}], queda = 1, queda-1
	}
	x.Unidades[y.Cuentas[0].Cuenta] += queda // de más de lo que enseñó entonces: no cobra por ello
	return []libro.DeAspirante{x}, h
}

// laDeLaRed es la parte de la IA de la red. En m deja con qué mirar lo de las aspirantes; nil si no se puede.
func (c *Comprobador) laDeLaRed(ctx context.Context, e uint32, dicen *libro.Resumen, res *Comprobacion, m **miraAspirantes) (x *libro.Ensenanza, sinMirar string, err error) {
	aviso := func(f string, v ...any) { res.Avisos = append(res.Avisos, fmt.Sprintf(f, v...)) }
	publicado := dicen != nil && dicen.Ensenado != nil
	var suyo *libro.Ensenanza
	if publicado && dicen.Ensenado.Carrera != "" {
		y := dicen.Ensenado
		suyo = &libro.Ensenanza{Carrera: y.Carrera, Ultimo: y.Ultimo, Nota: y.Nota, Puesto: y.Puesto, Mejora: y.Mejora, Unidades: map[common.Address]int64{}}
		for _, z := range y.Cuentas {
			suyo.Unidades[z.Cuenta] = z.Unidades
		}
	}
	noPuedo := func(err error) (*libro.Ensenanza, string, error) {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if !publicado {
			aviso("no puedo saber cuánto tocaría por enseñar en la época %d: %v", e, err)
			return nil, "", nil
		}
		return suyo, err.Error(), nil
	}
	if c.Carreras == nil || c.Traer == nil {
		return noPuedo(errors.New("este programa no sabe comprobar los registros de una carrera"))
	}
	notaDe := func(ctx context.Context, w uint32) (*notas.Aprobada, error) {
		n, _, err := notas.DeLaSemana(ctx, c.Reglas.Red, c.Cadena, c.Traer, w, c.Reglas.Madura(w))
		return n, err
	}
	nota, err := notaDe(ctx, e)
	if err == nil && nota != nil {
		nota.Mejora, err = notas.SinLoYaDicho(ctx, nota, notaDe)
	}
	if err != nil {
		return noPuedo(err)
	}
	if publicado && suyo == nil && nota == nil {
		c.di("En la época %d no se pagó a nadie por enseñar: miro si hay alguna carrera que tocara pagar", e)
	} else if suyo != nil {
		c.di("La época %d paga por enseñar en la carrera %.12s…: bajo sus registros y vuelvo a poner todas las notas", e, suyo.Carrera)
	}
	d, err := os.MkdirTemp("", "comprobar-")
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if *m == nil {
			os.RemoveAll(d)
		}
	}()
	g, err := c.Carreras(d)
	if err != nil {
		return nil, "", err
	}
	desde, hasta, corte := tramoDe(c.Reglas, e)
	g.Necesita(carreras.Necesidad{Viva: func(ms int64) bool { return desde <= ms && ms < hasta }})
	if nota != nil {
		g.Pide(nota.Carrera)
	}
	if suyo != nil {
		g.Pide(suyo.Carrera)
		g.Fija(suyo.Carrera, suyo.Ultimo) // puede tener dos cadenas, y algún puesto enseñar todavía la otra (propone.go)
	}
	noCabe := c.registrosDe(ctx, g, "") // de todos: alguno puede tener una carrera, o un trozo, que los demás no
	g.TraerAnteriores(ctx, c.Puestos, "")
	inicios := comienzosCon(c.Reglas, g, Conocidas(c.Reglas, c.Aspirantes), c.Azar)
	inicios.Pagada = func(ctx context.Context, w uint32) string {
		raiz, err := c.Cadena.Raiz(ctx, w)
		if err != nil {
			return ""
		}
		if x := c.publicado(ctx, w, raiz); x != nil && x.Ensenado != nil {
			return x.Ensenado.Carrera
		}
		return ""
	}
	inicios.Nota = notaDe
	anuncios := &anunciadas{}
	inicios.NotaDe = func(ctx context.Context, ia string, w uint32) (*notas.Aprobada, error) {
		if err := anuncios.leer(ctx, c.Cadena, time.Now(), time.Hour); err != nil || !anuncios.tiene(ia, w) {
			return nil, err
		}
		n, _, err := notas.DeLaSemana(ctx, c.Reglas.Red, c.Cadena, c.Traer, w, c.Reglas.Madura(w), ia)
		return n, err
	}
	*m = &miraAspirantes{dir: d, r: c.Reglas, g: g, semana: g.Semana, c: inicios, presupuesto: c.Cadena.Presupuesto, historia: c.historiaDeEnsenar, pagadas: c.pagadas, conNota: func(ctx context.Context, e uint32) ([]string, error) {
		if c.Reglas.Red.Contratos.Registro == "" {
			return nil, nil
		}
		if err := anuncios.leer(ctx, c.Cadena, time.Now(), time.Hour); err != nil {
			return nil, err
		}
		return anuncios.conNota(ctx, c.Reglas, c.Traer, g, e), nil
	}}
	hoy := elegir(ctx, g, c.Reglas, inicios, e, nota)
	if hoy.noSe != nil {
		return noPuedo(hoy.noSe)
	}
	if suyo == nil {
		switch {
		case hoy.x != nil && publicado:
			aviso("esta época se cerró sin pagar a nadie por enseñar, y los puestos enseñan hoy los registros de la carrera %.12s…: o llegaron tarde o los dejaron fuera", hoy.x.Carrera)
		case hoy.x != nil:
			return hoy.ensenanza(), "", nil
		case hoy.falta != nil:
			aviso("de una carrera de esta época faltan registros: %v", hoy.falta)
		}
		return nil, "", nil
	}
	if suyo.Nota != nota.Huella() {
		aviso("la nota de esa semana que dicen las cuentas no es la que está aprobada en el Registro")
		return nil, "", nil
	}
	var r *premios.Registros
	u, ok := g.La(suyo.Carrera)
	if ok {
		r, ok = u.Registros.Hasta(suyo.Ultimo)
	}
	if !ok && noCabe { // la culpa no es de los puestos
		return noPuedo(fmt.Errorf("en este ordenador queda poco disco, y no se ha podido bajar la carrera %.12s… para volver a comprobarla. Deja sitio y repítelo", suyo.Carrera))
	}
	if !ok {
		return noPuedo(fmt.Errorf("ningún puesto enseña la carrera %.12s… hasta el apunte que dicen las cuentas", suyo.Carrera))
	}
	if r.Cadena[len(r.Cadena)-1].Ms >= corte {
		aviso("las cuentas llegan hasta un apunte de después del cierre de la semana")
		return nil, "", nil
	}
	if por, err := sePaga(ctx, inicios, c.Reglas, r, e, nota); err != nil {
		return noPuedo(err)
	} else if por != "" {
		aviso("esa carrera no se podía pagar: %s", por)
		return nil, "", nil
	}
	s, err := g.Semana(ctx, suyo.Carrera, suyo.Ultimo, desde, hasta)
	if errors.Is(err, carreras.ErrNoCuadra) {
		aviso("esa carrera no se podía pagar: %v", err)
		return nil, "", nil
	} else if err != nil {
		return noPuedo(err)
	}
	if n := len(u.Registros.Antes(corte).Cadena) - len(r.Cadena); n > 0 {
		aviso("se pagó sin los últimos %d apuntes de la carrera: o llegaron tarde o los dejaron fuera", n)
	}
	if nota == nil && hoy.x != nil && hoy.x.Carrera != suyo.Carrera {
		if antes, err := inicios.vaAntes(ctx, c.Reglas, candidata{hoy.r, hoy.s}, candidata{r, s}, e); err != nil {
			return noPuedo(err)
		} else if antes {
			aviso("se pagó sin nota la carrera %.12s…, que abrió el puesto %d, y los puestos enseñan hoy otra que va antes esa semana, la %.12s…, del puesto %d: o llegó tarde o la dejaron fuera", suyo.Carrera, inicios.queLaAbrio(r), hoy.x.Carrera, inicios.queLaAbrio(hoy.r))
		}
	}
	if nota == nil && hoy.esa.r != nil && hoy.esa.r.Conf.ID != suyo.Carrera {
		if antes, err := inicios.vaAntes(ctx, c.Reglas, hoy.esa, candidata{r, s}, e); err != nil {
			return noPuedo(err)
		} else if antes {
			aviso("no puedo saber si tocaba pagar otra que va antes esa semana: %v", hoy.falta)
		}
	}
	l := eleccion{x: &tipos.Ensenado{Carrera: suyo.Carrera, Ultimo: suyo.Ultimo, Nota: suyo.Nota}, s: s, de: inicios.deQuienEs(c.Reglas, candidata{r, s}, e, nota)}
	if nota != nil {
		l.m = nota.Mejora
	}
	c.di("Registros de la carrera comprobados: %d apuntes, %d cuentas que enseñaron, %d fichas que cuentan y %d aportes con alguna nota falsa", len(r.Cadena), len(s.Unidades), s.T, len(s.Malas))
	return l.ensenanza(), "", nil
}

// historiaDeEnsenar es la misma que la de un puesto, con las cuentas que enseñan ellos: solo valen las que dan la raíz de la cadena.
func (c *Comprobador) historiaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error) {
	return libro.HistoriaDeEnsenar(e, func(w uint32) (*libro.Resumen, error) { return c.pagadas(ctx, w) })
}

// pagadas es lo que se pagó por enseñar en una época, o nil si no se pagó nada.
func (c *Comprobador) pagadas(ctx context.Context, w uint32) (*libro.Resumen, error) {
	if r := c.leidas[w]; r != nil {
		return r, nil
	}
	raiz, err := c.Cadena.Raiz(ctx, w)
	if err != nil || raiz == ([32]byte{}) {
		return nil, err
	}
	r := c.publicado(ctx, w, raiz)
	if r == nil {
		return nil, errors.New("no las enseña nadie")
	}
	if c.leidas == nil {
		c.leidas = map[uint32]*libro.Resumen{}
	}
	c.leidas[w] = &libro.Resumen{Ensenado: r.Ensenado, Aspirante: r.Aspirante}
	return c.leidas[w], nil
}

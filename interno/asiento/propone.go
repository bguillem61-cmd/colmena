package asiento

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"colmena/interno/carreras"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/tipos"
)

// Pasado el plazo, manda quien propone.
//
// Quien abre una carrera puede firmar dos cadenas distintas y enseñar una a cinco puestos y la otra a cuatro. En ella todas las cuentas son suyas, así que ninguna regla que compare las dos sirve: puede preparar mil de peor a mejor y
// enseñar una nueva a la mitad de los puestos justo antes de cada intento. Lo que no puede es que no le toque proponer nunca a uno honrado: se turnan. Por eso, cuando una semana lleva esperaRegistros madura y sin pagarse, quien revisa una
// propuesta ya no mira si la cadena es la suya. Si la de quien propone cumple todo lo de siempre, hace las cuentas con esa y firma. El malo, cuando le toca, pierde su intento.
//
// Cada puesto deja dicho lo suyo al pasar el plazo (fijar), y nada de lo que le digan después lo cambia, tampoco quien no le firma: así lo que propone es siempre algo que siguió y comprobó él, con sus ficheros, y que puede dar entero a los demás. Solo se niega por
// una que vaya antes que la que le proponen. Como ese orden es uno solo (vaAntes), de todas las que tengan los puestos hay siempre una que no va detrás de ninguna: la firman todos, y quien la tiene propone antes de que pase una vuelta de los nueve. Cada regla que se
// añada aquí tiene que salir de ese orden. Si no, tres grupos de puestos podrían negarse cada uno a lo del siguiente, y con eso un solo puesto lo volvería a parar todo.
//
// Comprobar una cadena puede tardar horas, y un intento dura diez minutos. Para que eso acabe hacen falta dos cosas más: que lo que no dé tiempo a comprobar en un intento se acabe aparte y valga para el siguiente (encargar), y que nadie pueda hacer comprobar
// cadenas sin fin (maxCadenas).

// maxCadenas son las que mira un puesto, además de las suyas, por lo que proponga otro en una misma semana.
const maxCadenas = 6

type puestoEn struct {
	e     uint32
	quien int
}

// dicha es una carrera hasta un apunte.
type dicha struct {
	carrera, ultimo, nota string
	visto                 int64
}

// plazos es lo que recuerda un puesto de las semanas que han pasado el plazo sin pagarse.
type plazos struct {
	mu       sync.Mutex
	fijas    map[uint32]dicha
	vistas   map[puestoEn][]string // el último apunte de cada cadena
	encargos map[puestoEn]dicha
	buscado  int64 // cuándo se preguntó por última vez de dónde parten las que siguen a otra
}

func apuntarEn[K comparable, V any](m *map[K]V, k K, v V) {
	if *m == nil || len(*m) > 500 {
		*m = map[K]V{}
	}
	(*m)[k] = v
}

// cabe dice si todavía se mira otra cadena por lo que proponga ese puesto en una semana.
func (p *plazos) cabe(d puestoEn, ultimo string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.vistas[d]
	if slices.Contains(l, ultimo) {
		return true
	}
	if len(l) >= maxCadenas {
		return false
	}
	apuntarEn(&p.vistas, d, append(slices.Clone(l), ultimo))
	return true
}

// mandaQuienPropone dice si en ese momento (Unix) la semana llevaba ya el plazo sin pagarse. Es el de la red y no el de este puesto (esperoHasta): quien acaba de ocupar el suyo no sabe de esas cadenas más que quien propone, y quien
// juzga unas cuentas ya publicadas tiene que mirarlas como pudieron mirarlas los que las firmaron.
func (a *Asiento) mandaQuienPropone(e uint32, cuando int64) bool {
	return cuando >= a.r.CuentasDesde(e)+esperaRegistros(a.c.Red.Perfil.Dia)
}

// fijada es lo que este puesto ya dijo que pagaría por enseñar en una semana, si ha pasado el plazo. Desde entonces nada de lo que le enseñen o le digan lo cambia, salvo una nota: si cambiara cada vez que a una carrera le sale otra cadena, u otro
// apunte, los demás tendrían que volver a comprobarla entera en cada intento.
func (a *Asiento) fijada(ctx context.Context, e uint32, nota *notas.Aprobada) (l eleccion, si bool) {
	if a.ahora().Unix() < a.esperoHasta(e) {
		return l, false
	}
	a.plazos.mu.Lock()
	x, hay := a.plazos.fijas[e]
	a.plazos.mu.Unlock()
	if !hay || x.nota != nota.Huella() {
		return l, false
	}
	l, err := a.laDicha(ctx, e, x.carrera, x.ultimo, nota)
	l.visto = x.visto
	return l, err == nil
}

func (a *Asiento) fijar(e uint32, l eleccion) {
	if l.x == nil || l.s.T == 0 || a.ahora().Unix() < a.esperoHasta(e) {
		return
	}
	a.c.Carreras.Sujeta(l.x.Ultimo)
	a.plazos.mu.Lock()
	defer a.plazos.mu.Unlock()
	apuntarEn(&a.plazos.fijas, e, dicha{l.x.Carrera, l.x.Ultimo, l.x.Nota, l.visto})
}

// laPuedenMirar dice si lo que pagaría este puesto lo podrían firmar los demás: o lo tiene entero, y se lo puede dar, o ya lo han comprobado seis, contándolo a él. Si no, no es motivo para negarse a otra, que nunca se pagaría ninguna de las dos. Un servidor con poco disco borra
// lo que escribieron los equipos cuando lo ha comprobado, y con tres puestos en uno así bastaba con que el malo se lo enseñara solo a ellos. De una honrada, que siguen todos, da igual que lo hayan borrado: ya la ha comprobado cada uno.
func (a *Asiento) laPuedenMirar(ctx context.Context, e uint32, x *tipos.Ensenado) bool {
	desde, hasta, _ := tramoDe(a.r, e)
	if a.c.Carreras.Entera(x.Carrera, x.Ultimo, desde, hasta) {
		return true
	}
	var van atomic.Int32
	a.aTodos(ctx, a.t.Peticion, func(ctx context.Context, i int) error {
		si, err := a.c.Carreras.LaComprobo(ctx, a.base(i), x.Carrera, x.Ultimo)
		if si {
			van.Add(1)
		}
		return err
	})
	return 1+van.Load() >= tipos.Quorum
}

// laDicha es la elección de una carrera hasta un apunte, si se puede pagar y aquí ya está comprobada.
func (a *Asiento) laDicha(ctx context.Context, e uint32, carrera, ultimo string, nota *notas.Aprobada) (l eleccion, err error) {
	desde, hasta, corte := tramoDe(a.r, e)
	r, ok := a.c.Carreras.Con(carrera, ultimo)
	if !ok || r.Cadena[len(r.Cadena)-1].Ms >= corte {
		return l, premios.ErrOtraCadena
	}
	c := a.comienzos()
	if por, err := sePaga(ctx, c, a.r, r, e, nota); err != nil || por != "" {
		return l, cmp.Or(err, errors.New(por))
	}
	s, err := a.c.Carreras.Hecha(carrera, ultimo, desde, hasta)
	if err != nil {
		return l, err
	}
	l = eleccion{s: s, r: r, x: &tipos.Ensenado{Carrera: carrera, Ultimo: ultimo}, de: c.deQuienEs(a.r, candidata{r, s}, e, nota), visto: s.Visto}
	if nota != nil {
		l.x.Nota, l.m = nota.Sha256, nota.Mejora
	}
	return l, nil
}

// basesDesde son las direcciones de los demás puestos, empezando por uno.
func (a *Asiento) basesDesde(quien int) (l []string) {
	for _, i := range ordenDesde(quien) {
		if b := a.base(i); i != a.yo && b != "" {
			l = append(l, b)
		}
	}
	return l
}

// laDeQuienPropone da la cadena de una carrera hasta el apunte que dice una propuesta. Si no es la de aquí, se le pide a quien propone, y si no la da, a los demás, y se guarda al lado: la que sigue este puesto no cambia.
func (a *Asiento) laDeQuienPropone(ctx context.Context, e uint32, x *tipos.Ensenado, quien int) (*premios.Registros, error) {
	g := a.c.Carreras
	if r, ok := g.Con(x.Carrera, x.Ultimo); ok {
		return r, nil
	}
	if !a.plazos.cabe(puestoEn{e, quien}, x.Ultimo) {
		return nil, errors.New("ese puesto ya ha propuesto demasiadas cadenas distintas para esa semana")
	}
	err := errors.New("nadie enseña esa carrera hasta ese apunte")
	for _, b := range a.basesDesde(quien) {
		if _, hay := g.La(x.Carrera); !hay {
			err = errors.Join(err, g.DePuesto(ctx, b, x.Carrera))
		}
		falla := g.TraerAlLado(ctx, b, x.Carrera, x.Ultimo)
		if r, ok := g.Con(x.Carrera, x.Ultimo); ok {
			return r, nil
		}
		if err = errors.Join(err, falla); ctx.Err() != nil {
			break
		}
	}
	return nil, err
}

// comprobarla comprueba una cadena que enseña otro puesto hasta un apunte, y antes pide lo que le falte. Puede tardar más que la petición en la que se nombra: queda encargada (pasoEncargos).
func (a *Asiento) comprobarla(ctx context.Context, e uint32, quien int, carrera, ultimo string) (*carreras.Semana, error) {
	desde, hasta, _ := tramoDe(a.r, e)
	g := a.c.Carreras
	s, err := g.Hecha(carrera, ultimo, desde, hasta)
	if s == nil && !errors.Is(err, carreras.ErrNoCuadra) {
		a.plazos.mu.Lock()
		apuntarEn(&a.plazos.encargos, puestoEn{e, quien}, dicha{carrera: carrera, ultimo: ultimo})
		a.plazos.mu.Unlock()
		for _, b := range a.basesDesde(quien) {
			if g.Completar(ctx, b, carrera, ultimo, desde, hasta) == nil || ctx.Err() != nil {
				break
			}
		}
		s, err = g.Semana(ctx, carrera, ultimo, desde, hasta)
	}
	if s != nil || errors.Is(err, carreras.ErrNoCuadra) {
		a.plazos.mu.Lock()
		delete(a.plazos.encargos, puestoEn{e, quien})
		a.plazos.mu.Unlock()
	}
	return s, err
}

// pasoEncargos acaba de comprobar las cadenas de los demás que no dio tiempo a mirar mientras proponían: la próxima vez, ya está hecho.
func (a *Asiento) pasoEncargos(ctx context.Context, proxima uint32) {
	a.plazos.mu.Lock()
	l := map[puestoEn]dicha{}
	for d, x := range a.plazos.encargos {
		if d.e < proxima {
			delete(a.plazos.encargos, d)
			continue
		}
		l[d] = x
	}
	a.plazos.mu.Unlock()
	for d, x := range l {
		if ctx.Err() != nil {
			return
		}
		if _, err := a.comprobarla(ctx, d.e, d.quien, x.carrera, x.ultimo); err != nil {
			a.reg.Debug("no consigo comprobar una cadena de otro puesto", "epoca", d.e, "de", d.quien+1, "carrera", x.carrera, "motivo", err)
		}
	}
}

// buscarAnteriores pregunta de vez en cuando a los demás de dónde parten las carreras que siguen a otra de la que aquí se sigue otra cadena. Así la semana de después de una con dos cadenas se examina y se paga como cualquiera.
func (a *Asiento) buscarAnteriores(ctx context.Context) {
	a.plazos.mu.Lock()
	ahora := a.ahora().UnixMilli()
	toca := ahora-a.plazos.buscado >= a.t.Intento.Milliseconds()
	if toca {
		a.plazos.buscado = ahora
	}
	a.plazos.mu.Unlock()
	if toca {
		a.c.Carreras.TraerAnteriores(ctx, a.basesDesde((a.yo+1)%tipos.NumPuestos), "")
	}
}

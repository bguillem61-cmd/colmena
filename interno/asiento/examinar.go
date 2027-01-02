package asiento

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// Examinable es lo que hay que examinar de una semana, según lo que ha comprobado este puesto.
type Examinable struct {
	Carrera  string
	Apunte   string // su último paso: el final si ya ha acabado, y si sigue, el último de esa semana
	Huella   string // de lo que había aprendido entonces
	Unidades map[common.Address]int64
}

// ErrTodavia: a los registros de una semana aún les puede faltar algo. Hay que volver a mirarlo.
var ErrTodavia = errors.New("todavía no están enteros los registros de esa semana")

// Compite es una de las carreras de la IA de la red con trabajo comprobado en una semana.
type Compite struct {
	Carrera string
	Puesto  int // el que la abrió, de 1 a 9
}

// maxParaDecir son las carreras que se comprueban de cada vez solo para decir que las hay.
const maxParaDecir = 3

// LasQueCompiten da las carreras de la IA de la red que se podrían pagar una semana y tienen trabajo comprobado, contando lo que hubiera cerrado a esa hora (Unix): primero la que vale, y detrás las demás por su orden. nil si no hay más que una. Las que
// están a medias no salen. Es para decirlo: uno de los nueve puestos puede inventarse una entera, y las semanas en las que va antes que los demás vale la suya. Si eso pasa, las personas que llevan los puestos todavía pueden parar la nota y firmar otra.
//
// Comprobar las que no valen puede tardar horas, así que no se hace donde alguien espere, y va detrás de todo lo demás: con doce suyas que no valían para nada, un puesto dejaba esperando a las aspirantes. De cada puesto basta con una en la que se haya trabajado, y de cada vez se comprueban
// unas pocas: a la siguiente, las otras. Da ErrTodavia si ha tenido que ceder el sitio.
func (a *Asiento) LasQueCompiten(ctx context.Context, e uint32, hora int64) (r []Compite, err error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil
	}
	if err := errors.Join(a.sabeIA(ctx, e), a.sabeSillas(ctx, e)); err != nil {
		return nil, err
	}
	c := a.comienzos()
	l, porque, err := porTurno(ctx, a.c.Carreras, a.r, c, e, nil, hora*1000)
	if err != nil || len(l) < 2 {
		return nil, err
	}
	desde, hasta, _ := tramoDe(a.r, e)
	trabajo, ya, van := map[string]bool{}, map[int]bool{}, 0 // ya: de qué puestos hay una
	for _, u := range l {
		if porque[u.Conf.ID] != nil {
			continue
		}
		quien, ultimo := c.queLaAbrio(u.Registros), u.Registros.Ultimo()
		s, err := a.c.Carreras.Hecha(u.Conf.ID, ultimo, desde, hasta)
		if errors.Is(err, carreras.ErrSinComprobar) {
			if ya[quien] || van == maxParaDecir {
				continue
			}
			van++
			if s, err = a.c.Carreras.Semana(carreras.Detras(ctx), u.Conf.ID, ultimo, desde, hasta); errors.Is(err, carreras.ErrSinComprobar) {
				return nil, errors.Join(ErrTodavia, err)
			}
		}
		if err == nil && s.T > 0 {
			trabajo[u.Conf.ID], ya[quien] = true, true
		}
	}
	if l, _, err = porTurno(ctx, a.c.Carreras, a.r, c, e, nil, hora*1000); err != nil { // ya comprobadas, se sabe lo que duró cada una
		return nil, err
	}
	for _, u := range l {
		if trabajo[u.Conf.ID] {
			r = append(r, Compite{u.Conf.ID, c.queLaAbrio(u.Registros)})
		}
	}
	if len(r) < 2 {
		r = nil
	}
	return r, ctx.Err()
}

// porQueNo dice de cada carrera con pasos de esa semana por qué no se pagaría, para los registros.
func (a *Asiento) porQueNo(ctx context.Context, e uint32, corte int64) error {
	var l []error
	desde, hasta, _ := tramoDe(a.r, e)
	for _, u := range a.c.Carreras.Todas() {
		if r := u.Registros.Antes(corte); r.Tiene(desde, hasta) {
			if por, err := sePaga(ctx, a.comienzos(), a.r, r, e, nil); err != nil || por != "" {
				l = append(l, fmt.Errorf("la %.12s…: %s %w", u.Conf.ID, por, err))
			}
		}
	}
	return errors.Join(l...)
}

// Conocen da la gente conocida de una semana, la de cada puesto aparte (libro.PorPuestos). De ahí sale quién examina. nil: nadie.
//
// Si no se sabe todavía, ErrTodavia: no se han cerrado las semanas de las que sale, o no contestan la cadena o los demás puestos. Solo si las cuentas de una ya pagada se han perdido (errPerdidas: doce DIA buscándolas, y seis puestos que dicen
// que no las tienen) se hace como si nadie tuviera historia. Con cualquier otro fallo no: a un puesto recién encendido le salía otra gente que a los demás, sin decir que le faltara nada, y tres así paran la nota buena.
func (a *Asiento) Conocen(ctx context.Context, e uint32) ([]libro.DePuesto, error) {
	h, err := a.historiaDeEnsenar(ctx, e)
	if err != nil && !errors.Is(err, errPerdidas) {
		return nil, errors.Join(ErrTodavia, err)
	}
	return a.r.PorPuestos(h), nil
}

// loSabido son los registros de una carrera que aquí ya se conocían a una hora (Unix). Sin ella, o si es cero, todos. La fecha de un paso la escribe quien lleva la carrera: uno que se enseña días después puede decir que es de dentro de la semana. Cuándo
// llegó aquí, eso no lo elige él.
func loSabido(u carreras.Una, hora ...int64) *premios.Registros {
	r := u.Registros
	if len(hora) == 0 || hora[0] == 0 {
		return r
	}
	n := sort.Search(len(r.Cadena), func(i int) bool { v := u.VistoHasta(i + 1); return v == 0 || v > hora[0]*1000 })
	return &premios.Registros{Conf: r.Conf, Carpeta: r.Carpeta, Cadena: r.Cadena[:n]}
}

// ParaExaminar dice qué se examina de una semana: la carrera que se pagaría sin nota, contando lo que hubiera cerrado a esa hora (Unix), y hasta su último paso. A todos los
// puestos les sale lo mismo: es la regla de pagar, con la cadena cortada en el mismo sitio. Una carrera acaba con su semana, y su último paso se puede cerrar un poco tarde: si ya ha acabado, es ese, que
// es el que guardan las mesas. nil si esa semana no se enseñó nada que se pueda pagar.
//
// sabido es la hora a la que se fija (examenes.Plazos.Cuenta): de lo que se ha conocido aquí después no cuenta nada, ni otro paso ni otra carrera. Así sale lo mismo se mire cuando se mire.
func (a *Asiento) ParaExaminar(ctx context.Context, e uint32, hora int64, sabido ...int64) (*Examinable, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil
	}
	if err := errors.Join(a.sabeIA(ctx, e), a.sabeSillas(ctx, e)); err != nil { // de qué puesto la abrió depende cuál vale
		return nil, errors.Join(ErrTodavia, err)
	}
	if a.c.Carreras.Mirado() < a.preguntarDesde(hora*1000) { // hay que haber preguntado a todos después de esa hora
		return nil, ErrTodavia
	}
	l := elegirA(ctx, a.c.Carreras, a.r, a.comienzos(), e, nil, hora*1000, sabido...)
	switch {
	case l.noSe != nil:
		return nil, errors.Join(ErrTodavia, l.noSe)
	case l.falta != nil && (l.x == nil || l.s.T == 0 || a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia): // si ya hay una buena, a la que va antes se la espera lo mismo que para pagar
		return nil, errors.Join(ErrTodavia, l.falta)
	case l.x == nil:
		return nil, nil
	case l.s.T == 0: // hay carrera y a nadie se le ha comprobado nada: o no lo hay, o aquí falta otra
		if a.ahora().Unix() < a.r.CierreEntrega(e) {
			return nil, errors.Join(ErrTodavia, errors.New("en ninguna de las carreras que hay se le ha comprobado trabajo a nadie"), a.porQueNo(ctx, e, hora*1000))
		}
		return nil, nil
	}
	u, ok := a.c.Carreras.La(l.x.Carrera)
	if !ok {
		return nil, ErrTodavia
	}
	x := a.UltimoPaso(loSabido(u, sabido...), e, hora)
	if x == nil {
		return nil, nil
	}
	// Lo que va en un final que se cerró tarde no cuenta para esta semana, y para la otra no se mira: esa carrera no es suya. Se comprueba aquí, que sin eso la red no pasa a usar lo que se examina (carreras.PasoComprobado). El examen no lo espera: si
	// falta algo de lo que lleva, se vuelve a intentar cada vez que se pregunta.
	if _, hasta, _ := tramoDe(a.r, e); x.Ms >= hasta {
		_, otra, _ := tramoDe(a.r, e+1)
		_, _ = a.c.Carreras.Semana(ctx, l.x.Carrera, l.r.Ultimo(), hasta, otra)
	}
	return &Examinable{Carrera: l.x.Carrera, Apunte: x.ID, Huella: x.Huella, Unidades: l.s.Unidades}, nil
}

// Examinar dice lo mismo de una carrera de la IA de la red y un paso que han salido en otro puesto. Aquí no salieron, por no conocerlos todavía cuando se fijó; con lo que se conoce ahora se mira que se pudieran pagar esa semana, que el paso sea el último que contaba si la carrera llegara
// hasta ahí, y que haya trabajo comprobado. No se mira si va antes que otras (VaAntes): los puestos no conocían las mismas, y cuál queda lo deciden entre todos (examenes.Acuerdo). sabido: y que el paso ya se conociera aquí a esa hora.
func (a *Asiento) Examinar(ctx context.Context, e uint32, hora int64, carrera, apunte string, sabido ...int64) (*Examinable, error) {
	r, x, err := a.hastaElPaso(ctx, e, hora, carrera, apunte, sabido...)
	if err != nil {
		return nil, err
	}
	if por, err := sePaga(ctx, a.comienzos(), a.r, r, e, nil); err != nil || por != "" {
		return nil, cmp.Or(err, fmt.Errorf("la carrera %.12s… no se pagaría: %s", carrera, por))
	}
	desde, hasta, _ := tramoDe(a.r, e)
	s, err := a.c.Carreras.Semana(ctx, carrera, apunte, desde, hasta)
	if err != nil {
		return nil, err
	}
	if s.T == 0 {
		return nil, fmt.Errorf("en la carrera %.12s… no se le ha comprobado trabajo a nadie", carrera)
	}
	return &Examinable{Carrera: carrera, Apunte: apunte, Huella: x.Huella, Unidades: s.Unidades}, nil
}

// ExaminarAspirante es Examinar con la de una aspirante. Tampoco se mira si es de las tres que se examinan.
func (a *Asiento) ExaminarAspirante(ctx context.Context, e uint32, hora int64, aspirante, carrera, apunte string, sabido ...int64) (*DeAspirante, error) {
	r, x, err := a.hastaElPaso(ctx, e, hora, carrera, apunte, sabido...)
	if err != nil {
		return nil, err
	}
	h, err := a.historiaDeEnsenar(ctx, e)
	if err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	if ia, err := a.r.Aspirante(e); err != nil || r.Conf.Aspirante != aspirante || aspirante == ia {
		return nil, cmp.Or(err, fmt.Errorf("la carrera %.12s… no es de esa aspirante", carrera))
	}
	desde, hasta, _ := tramoDe(a.r, e)
	s, err := semanaDe(ctx, a.comienzos(), r, e, desde, hasta, a.c.Carreras.Semana)
	if err != nil {
		return nil, err
	}
	if s == nil || len(s.Unidades) < minCuentas {
		return nil, fmt.Errorf("la carrera %.12s… no vale para esa aspirante, o no le ha enseñado casi nadie", carrera)
	}
	return &DeAspirante{aspirante, Examinable{Carrera: carrera, Apunte: apunte, Huella: x.Huella, Unidades: s.Unidades}, h.Suma(s.Unidades)}, nil
}

// VaAntes dice si de dos carreras de una semana, cada una hasta un paso, se examinaría la primera: de la IA de la red, la que va antes; de una misma aspirante, la de más apoyo. No comprueba ninguna: lo dice con lo que ya se sabe aquí de ellas.
func (a *Asiento) VaAntes(ctx context.Context, e uint32, aspirante string, una, otra Examinable) (bool, error) {
	desde, hasta, _ := tramoDe(a.r, e)
	var l []candidata
	for _, x := range []Examinable{una, otra} {
		r, ok := a.c.Carreras.Con(x.Carrera, x.Apunte)
		if !ok {
			return false, laAnterior{x.Carrera}
		}
		s, _ := a.c.Carreras.Hecha(x.Carrera, x.Apunte, desde, hasta)
		if s == nil && aspirante != "" {
			return false, carreras.ErrSinComprobar
		}
		l = append(l, candidata{r, s})
	}
	if aspirante == "" {
		return a.comienzos().vaAntes(ctx, a.r, l[0], l[1], e)
	}
	h, err := a.historiaDeEnsenar(ctx, e)
	if err != nil {
		return false, err
	}
	return laDeMasApoyo(a.r.Conocida(h), l).r == l[0].r, nil
}

// hastaElPaso son los registros de una carrera hasta un paso, si es hasta donde se examinaría.
func (a *Asiento) hastaElPaso(ctx context.Context, e uint32, hora int64, carrera, apunte string, sabido ...int64) (*premios.Registros, *premios.Apunte, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil, errors.New("en esta red no se paga por enseñar, o este puesto no lo sigue")
	}
	if err := errors.Join(a.sabeIA(ctx, e), a.sabeSillas(ctx, e)); err != nil {
		return nil, nil, errors.Join(ErrTodavia, err)
	}
	r, ok := a.c.Carreras.Con(carrera, apunte) // también si la cadena que sigue este puesto es otra, y esa está al lado (propone.go)
	if !ok {
		return nil, nil, laAnterior{carrera}
	}
	if u, ok := a.c.Carreras.La(carrera); ok && len(sabido) > 0 && sabido[0] > 0 {
		if _, ya := loSabido(u, sabido...).Hasta(apunte); !ya {
			return nil, nil, fmt.Errorf("ese paso de la carrera %.12s… aquí no se conocía cuando se fijó qué se examina", carrera)
		}
	}
	desde, hasta, _ := tramoDe(a.r, e)
	x := a.UltimoPaso(r, e, hora)
	if x == nil || x.ID != apunte || !r.Tiene(desde, hasta) {
		return nil, nil, fmt.Errorf("ese no es el último paso de la carrera %.12s… en la semana %d", carrera, e)
	}
	return r, x, nil
}

// UltimoPaso de una carrera que se examina por una semana, con lo que hubiera cerrado a esa hora (Unix).
func (a *Asiento) UltimoPaso(r *premios.Registros, e uint32, hora int64) *premios.Apunte {
	return ultimoPaso(a.r, r, e, hora)
}

func ultimoPaso(reglas *libro.Reglas, r *premios.Registros, e uint32, hora int64) *premios.Apunte {
	r = r.Antes(hora * 1000)
	if n := len(r.Cadena); n == 0 || !r.Cadena[n-1].Fin {
		_, hasta, _ := tramoDe(reglas, e)
		r = r.Antes(hasta)
	}
	for _, x := range slices.Backward(r.Cadena) {
		if x.Paso {
			return x
		}
	}
	return nil
}

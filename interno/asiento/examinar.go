package asiento

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"colmena/interno/ensenar"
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

// DosCarreras: esa semana hay dos carreras que se podrían pagar, y ninguna releva a la otra porque se hubiera quedado a medias. Sin nota no se sabe cuál es la de verdad, y lo decide una persona: a la que se examine le ponen la nota los que enseñan en ella, así que un solo puesto
// se podría inventar una con cuentas suyas y ponérsela él. Por eso tampoco vale elegir por quién está en cada una: a unos les bastaría una cuenta conocida con mucho peso, y a otros, la gente de la buena.
type DosCarreras struct {
	Carreras [2]string // la de más unidades, primero
	Puestos  [2]int    // qué puesto abrió cada una, desde 1
}

func (d *DosCarreras) Error() string {
	return fmt.Sprintf("hay dos carreras que se podrían pagar, la %.12s…, que abrió el puesto %d, y la %.12s…, que abrió el puesto %d", d.Carreras[0], d.Puestos[0], d.Carreras[1], d.Puestos[1])
}

// releva dice si b sigue a a, directamente o con otras en medio, y cada una empezó cuando la de antes ya no cerraba más pasos: porque había acabado, o porque se apagó la mesa que la llevaba.
func (c Comienzos) releva(b, a *premios.Registros, corte int64) bool {
	for van := 0; van < maxEslabones && b.Conf.SigueA != ""; van++ {
		antes, ok := a, true
		if b.Conf.SigueA != a.Conf.ID {
			if antes, ok = c.Registros(b.Conf.SigueA); !ok {
				return false
			}
			antes = antes.Antes(corte)
		}
		_, empieza, ok := b.Abrio()
		if !ok || slices.ContainsFunc(antes.Cadena, func(x *premios.Apunte) bool { return x.Paso && x.Ms > empieza }) {
			return false
		}
		if antes.Conf.ID == a.Conf.ID {
			return true
		}
		b = antes
	}
	return false
}

// acabo dice si una carrera de esa semana llegó a su final. De qué semana es lo dice cuándo cerró su primer paso, con la misma cuenta que al abrirla: en el último rato de una semana ya se abren las de la siguiente. O dónde tiene casi todos
// sus pasos. Así no cuenta la de la semana de antes, que puede cerrar tarde su último paso.
func (a *Asiento) acabo(r *premios.Registros, e uint32) bool {
	desde, hasta, _ := tramoDe(a.r, e)
	semana := ensenar.Semana{Genesis: a.r.InicioEpoca(0), Dura: (hasta - desde) / 1000}
	_, abrio, _ := r.Abrio()
	dentro, fuera := 0, 0
	for _, x := range r.Cadena {
		if x.Paso && desde <= x.Ms && x.Ms < hasta {
			dentro++
		} else if x.Paso {
			fuera++
		}
	}
	return (dentro > fuera || semana.De(abrio/1000) == int64(e)) && r.Cadena[len(r.Cadena)-1].Fin
}

// laOtra busca, entre las que se podrían pagar, una que compita con la elegida: con trabajo comprobado y sin que una releve a la otra. También si es del mismo puesto: el que se reinicia sigue con la suya, y el que la pierde abre otra que dice
// a cuál sigue, así que dos sueltas suyas no salen solas. Y también si la elegida releva a una que ya había llegado a su final: todas acaban un rato antes que su semana, y en ese hueco un puesto malo podía abrir la que la sigue, con cuentas
// suyas y más trabajo inventado, y ponerse la nota cualquier semana.
func (a *Asiento) laOtra(e uint32, l eleccion, corte int64) *DosCarreras {
	c := a.comienzos()
	abre := func(r *premios.Registros) int {
		quien, ms, _ := r.Abrio()
		i, _ := a.r.Sillas().De(quien, ms/1000)
		return i + 1
	}
	mia := l.todas[slices.IndexFunc(l.todas, func(x candidata) bool { return x.s == l.s })]
	for _, x := range l.todas {
		if x.s != l.s && x.s.T > 0 && !c.releva(x.r, mia.r, corte) && (!c.releva(mia.r, x.r, corte) || a.acabo(x.r, e)) {
			return &DosCarreras{[2]string{mia.s.Carrera, x.s.Carrera}, [2]int{abre(mia.r), abre(x.r)}}
		}
	}
	return nil
}

// porQueNo dice de cada carrera con pasos de esa semana por qué no se pagaría, para los registros.
func (a *Asiento) porQueNo(ctx context.Context, e uint32, corte int64) error {
	var l []error
	desde, hasta, _ := tramoDe(a.r, e)
	for _, u := range a.c.Carreras.Todas() {
		if r := u.Registros.Antes(corte); r.Tiene(desde, hasta) {
			if por, err := pagable(ctx, a.comienzos(), r, e, nil); err != nil || por != "" {
				l = append(l, fmt.Errorf("la %.12s…: %s %w", u.Conf.ID, por, err))
			}
		}
	}
	return errors.Join(l...)
}

// ParaExaminar dice qué se examina de una semana: la carrera que se pagaría sin nota, contando lo que hubiera cerrado a esa hora (Unix), y hasta su último paso. A todos los
// puestos les sale lo mismo: es la regla de pagar, con la cadena cortada en el mismo sitio. Una carrera acaba con su semana, y su último paso se puede cerrar un poco tarde: si ya ha acabado, es ese, que
// es el que guardan las mesas. nil si esa semana no se enseñó nada que se pueda pagar. *DosCarreras si compiten dos.
func (a *Asiento) ParaExaminar(ctx context.Context, e uint32, hora int64) (*Examinable, error) {
	if !a.ensena() || a.c.Carreras == nil {
		return nil, nil
	}
	if err := a.sabeIA(ctx, e); err != nil {
		return nil, errors.Join(ErrTodavia, err)
	}
	if a.c.Carreras.Mirado() < a.preguntarDesde(hora*1000) { // hay que haber preguntado a todos después de esa hora
		return nil, ErrTodavia
	}
	l := elegirA(ctx, a.c.Carreras, a.r, a.comienzos(), e, nil, hora*1000)
	switch {
	case l.falta != nil && (l.x == nil || l.s.T == 0 || a.ahora().Unix() < hora+diasRegistros*a.c.Red.Perfil.Dia): // si ya hay una buena, a la otra se la espera lo mismo que para pagar
		return nil, errors.Join(ErrTodavia, l.falta)
	case l.x == nil:
		return nil, nil
	case l.s.T == 0: // hay carrera y a nadie se le ha comprobado nada: o no lo hay, o aquí falta otra
		if a.ahora().Unix() < a.r.CierreEntrega(e) {
			return nil, errors.Join(ErrTodavia, errors.New("en la única carrera que hay no se le ha comprobado trabajo a nadie"), a.porQueNo(ctx, e, hora*1000))
		}
		return nil, nil
	}
	if d := a.laOtra(e, l, hora*1000); d != nil {
		return nil, d
	}
	u, ok := a.c.Carreras.La(l.x.Carrera)
	if !ok {
		return nil, ErrTodavia
	}
	x := a.UltimoPaso(u.Registros, e, hora)
	if x == nil {
		return nil, nil
	}
	return &Examinable{Carrera: l.x.Carrera, Apunte: x.ID, Huella: x.Huella, Unidades: l.s.Unidades}, nil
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

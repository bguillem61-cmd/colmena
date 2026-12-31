package asiento

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"colmena/interno/aspirantes"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// De dónde puede partir una carrera para que se pague. Lo de siempre: de lo aprendido que usa la red esa semana. Pero cambiar la IA de todos lleva semanas, y cada carrera
// acaba con la suya: si todas partieran de ahí, se perdería lo de las que hay en medio. Por eso vale también seguir a otra carrera que ya se podía pagar.
//
// Una carrera que sigue a otra dice a cuál (sigue_a) y la huella con la que empieza. Se comprueba solo con los registros: que la otra pasara por esa huella antes de que
// esta cerrara su primer paso, y que la otra se pagara en la semana de ese paso, que lo dicen sus cuentas. Si no se pagó, o esas cuentas no están cerradas, tiene que valer
// ella misma: con la receta de la red, abierta por uno de los nueve puestos o con la nota de esa semana, y partiendo a su vez de donde puede. Que el fichero del que se
// parte dé esa huella lo miran la mesa y los equipos, que lo tienen.

// maxEslabones es cuántas carreras seguidas se miran sin encontrar una que se pagara. Los registros duran un mes, así que en la práctica son menos.
const maxEslabones = 8

// Comienzos es con qué se mira de dónde parte una carrera.
type Comienzos struct {
	Receta  string                                     // de las carreras que paga la red; vacía = vale cualquiera
	DeLaRed func(e uint32) (string, string, error)     // a qué IA enseñaba la red una semana, y con qué receta; nil = a la de siempre, con Receta
	Parches func(e uint32) []string                    // lo aprendido que usaba la red en algún turno de una semana
	EpocaEn func(seg int64) (uint32, bool)             // de qué semana es un momento
	Sentado func(quien common.Address, seg int64) bool // si una cuenta ocupaba entonces uno de los nueve puestos
	// Registros de una carrera, si se tienen.
	Registros func(id string) (*premios.Registros, bool)
	// Pagada es la carrera que se pagó por enseñar en una semana ya cerrada. Vacío si ninguna, o si no se sabe.
	Pagada func(ctx context.Context, e uint32) string
	// Nota aprobada de una semana.
	Nota func(ctx context.Context, e uint32) (*notas.Aprobada, error)
	// Conoce da una aspirante por su nombre, y NotaDe, la nota de una en una semana. nil = no hay ninguna.
	Conoce func(nombre string) (aspirantes.Aspirante, bool)
	NotaDe func(ctx context.Context, aspirante string, e uint32) (*notas.Aprobada, error)
}

// ErrFaltaLaAnterior: una carrera sigue a otra de la que no se tienen los registros. No quiere decir que no valga.
var ErrFaltaLaAnterior = errors.New("faltan los registros de la carrera a la que sigue")

// errNoSeSabe: no se ha podido mirar algo de lo que depende. Tampoco quiere decir que no valga.
var errNoSeSabe = errors.New("no se puede saber si vale")

// laAnterior es ErrFaltaLaAnterior con su identificador, para pedírselos a otro puesto.
type laAnterior struct{ carrera string }

func (f laAnterior) Error() string { return fmt.Sprintf("%v: %.12s…", ErrFaltaLaAnterior, f.carrera) }
func (f laAnterior) Unwrap() error { return ErrFaltaLaAnterior }

// Vale dice si una carrera parte de donde puede para pagarse en una semana. nil si sí; ErrFaltaLaAnterior si no se puede saber.
func (c Comienzos) Vale(ctx context.Context, r *premios.Registros, e uint32) error {
	return c.vale(ctx, r, e, 0)
}

func (c Comienzos) vale(ctx context.Context, r *premios.Registros, e uint32, van int) error {
	if l, err := c.partidas(r, e); err != nil {
		return errors.Join(errNoSeSabe, err)
	} else if slices.Contains(l, r.Conf.ParteDe) {
		return nil
	}
	if r.Conf.SigueA == "" {
		return errors.New("no parte de lo aprendido que se usaba esa semana")
	}
	if van == maxEslabones {
		return errors.New("sigue a demasiadas carreras sin que se pagara ninguna")
	}
	a, ok := c.Registros(r.Conf.SigueA)
	if !ok {
		return laAnterior{r.Conf.SigueA}
	}
	if a.Conf.Aspirante != r.Conf.Aspirante {
		return errors.New("la carrera a la que dice que sigue enseña a otra IA")
	}
	_, empieza, ok := r.Abrio()
	if !ok {
		return errors.New("su primer paso no lo cerró quien la abrió")
	}
	i := slices.IndexFunc(a.Cadena, func(x *premios.Apunte) bool { return x.Paso && x.Huella == r.Conf.Huella })
	switch {
	case i < 0 && (len(a.Cadena) == 0 || !a.Cadena[len(a.Cadena)-1].Fin):
		return laAnterior{r.Conf.SigueA} // quizá aquí falten sus últimos pasos
	case i < 0:
		return errors.New("la carrera a la que dice que sigue nunca pasó por donde empieza ella")
	case a.Cadena[i].Ms > empieza:
		return errors.New("la carrera a la que dice que sigue pasó por ahí después de que empezara ella")
	}
	w, ok := c.EpocaEn(a.Cadena[i].Ms / 1000)
	if !ok || w > e {
		return errors.New("la carrera a la que dice que sigue no es de ninguna semana de esta red")
	}
	por, certificada, err := c.sola(ctx, a, w, w < e)
	switch {
	case err != nil:
		return errors.Join(errNoSeSabe, err)
	case por != "":
		return errors.New("la carrera a la que sigue no se podía pagar: " + por)
	case certificada:
		return nil
	}
	if err := c.vale(ctx, a, w, van+1); err != nil {
		return fmt.Errorf("la carrera a la que sigue: %w", err)
	}
	return nil
}

// sola dice por qué una carrera a la que sigue otra no valía en su semana, sin mirar de dónde partía. certificada: eso ya lo miraron seis puestos, porque se pagó o, si es la de una aspirante, porque
// aprobaron su nota. A las de las aspirantes no se les suele pagar, y si hubiera que llegar hasta la primera, al cabo de un mes ya nadie tendría sus registros.
func (c Comienzos) sola(ctx context.Context, a *premios.Registros, w uint32, cerrada bool) (por string, certificada bool, err error) {
	ia, _, err := c.deLaRed(w)
	if err != nil {
		return "", false, err
	}
	var nota *notas.Aprobada
	if a.Conf.Aspirante != ia {
		if c.NotaDe != nil {
			if nota, err = c.NotaDe(ctx, a.Conf.Aspirante, w); err != nil {
				return "", false, err
			}
		}
		if nota != nil && nota.Carrera == a.Conf.ID {
			if _, pasa := a.Hasta(nota.Apunte); pasa {
				return "", true, nil
			}
		}
		por, err = c.deAspirante(a)
		return por, false, err
	}
	if cerrada && c.Pagada != nil && c.Pagada(ctx, w) == a.Conf.ID {
		return "", true, nil
	}
	if c.Nota != nil {
		if nota, err = c.Nota(ctx, w); err != nil {
			return "", false, err
		}
	}
	por, err = c.abierta(a, w, nota)
	return por, false, err
}

// deLaRed dice a qué IA enseñaba la red una semana, y con qué receta.
func (c Comienzos) deLaRed(e uint32) (ia, receta string, err error) {
	if c.DeLaRed == nil {
		return "", c.Receta, nil
	}
	return c.DeLaRed(e)
}

// partidas es de lo que puede partir una carrera que no sigue a otra. La de la red, de lo que usaba la red esa semana; la de una aspirante, de lo que dice su fichero.
func (c Comienzos) partidas(r *premios.Registros, e uint32) ([]string, error) {
	ia, _, err := c.deLaRed(e)
	if err != nil {
		return nil, err
	}
	if r.Conf.Aspirante == ia {
		return c.Parches(e), nil
	}
	x, err := c.conoce(r.Conf.Aspirante)
	return []string{x.ParteDe}, err
}

func (c Comienzos) conoce(nombre string) (aspirantes.Aspirante, error) {
	if c.Conoce != nil && nombre != "" {
		if x, ok := c.Conoce(nombre); ok {
			return x, nil
		}
	}
	return aspirantes.Aspirante{}, fmt.Errorf("aquí no está el fichero de la aspirante %.12s…", nombre)
}

// deAspirante dice por qué una carrera no vale como la de su aspirante por cómo es. La puede abrir cualquiera: por ella solo se paga lo que diga su nota.
func (c Comienzos) deAspirante(r *premios.Registros) (string, error) {
	x, err := c.conoce(r.Conf.Aspirante)
	if err != nil {
		return "", err
	}
	if !r.Conf.EsDe(x) {
		return "no sigue la receta de su aspirante, o no cumple las reglas de todas", nil
	}
	if !r.Conf.Atada { // lo que firmó alguien en otra se podría copiar en esta, y cobrar con su historia
		return "lo que se firma en ella no vale solo para ella", nil
	}
	if _, _, ok := r.Abrio(); !ok {
		return "su primer paso no lo cerró quien la abrió", nil
	}
	return "", nil
}

// Atras recorre las huellas por las que pasó lo que había aprendido una carrera al final de esos registros: de la última a la primera, y después las de las carreras a las que sigue, hasta una que
// partiera de cero o de lo que usaba la red. Para cuando f diga que basta. ErrFaltaLaAnterior si faltan los registros de alguna.
func (c Comienzos) Atras(r *premios.Registros, f func(huella string) (sigue bool)) error {
	for {
		for _, e := range slices.Backward(r.Cadena) {
			if e.Paso && !f(e.Huella) {
				return nil
			}
		}
		if r.Conf.ParteDe == "" || r.Conf.Huella != "" && !f(r.Conf.Huella) || r.Conf.SigueA == "" {
			return nil
		}
		a, ok := c.Registros(r.Conf.SigueA)
		if !ok {
			return laAnterior{r.Conf.SigueA}
		}
		i := slices.IndexFunc(a.Cadena, func(x *premios.Apunte) bool { return x.Paso && x.Huella == r.Conf.Huella })
		if i < 0 {
			return laAnterior{r.Conf.SigueA}
		}
		if r, ok = a.Hasta(a.Cadena[i].ID); !ok {
			return laAnterior{r.Conf.SigueA}
		}
	}
}

// abierta dice por qué una carrera no se podría pagar una semana por cómo es y por quién la abrió, o "" si por eso sí.
func (c Comienzos) abierta(r *premios.Registros, e uint32, nota *notas.Aprobada) (string, error) {
	ia, receta, err := c.deLaRed(e)
	if err != nil {
		return "", err
	}
	if r.Conf.Aspirante != ia {
		return "no enseña a la IA que tenía la red esa semana", nil
	}
	if receta != "" && r.Conf.Receta != receta {
		return "no sigue la receta de esta red", nil
	}
	if ia != "" { // la receta de una IA con nombre la escribió quien la propuso
		if x, err := c.conoce(ia); err != nil {
			return "", err
		} else if !r.Conf.EsDe(x) {
			return "no cumple las reglas de todas", nil
		}
	}
	if nota != nil && r.Conf.ID == nota.Carrera {
		if _, ok := r.Hasta(nota.Apunte); !ok {
			return "no pasa por lo que se examinó", nil
		}
		return "", nil
	}
	// Sin nota nadie ha mirado si de verdad enseñó algo, y unas cuentas nuevas se pueden avalar entre sí. Que la haya abierto uno de los nueve puestos no se
	// puede inventar.
	quien, ms, ok := r.Abrio()
	if !ok {
		return "su primer paso no lo cerró quien la abrió", nil
	}
	if !c.Sentado(quien, ms/1000) {
		return "no tiene nota y no la abrió ninguno de los nueve puestos", nil
	}
	return "", nil
}

// comienzosCon son los de una red, con los registros que hay en g y las aspirantes que se conocen.
func comienzosCon(l *libro.Reglas, g *carreras.Guarda, conoce func(string) (aspirantes.Aspirante, bool)) Comienzos {
	return Comienzos{Conoce: conoce, DeLaRed: func(e uint32) (string, string, error) {
		ia, err := l.Aspirante(e)
		if err != nil {
			return "", "", err
		}
		x, err := l.Ensenar(e)
		return ia, x.Receta, err
	}, Parches: l.Parches, EpocaEn: l.EpocaEn,
		Sentado: func(quien common.Address, seg int64) bool { _, ok := l.Sillas().De(quien, seg); return ok },
		Registros: func(id string) (*premios.Registros, bool) {
			if g == nil {
				return nil, false
			}
			u, ok := g.La(id)
			return u.Registros, ok
		}}
}

// comienzos es con qué lo mira este puesto.
func (a *Asiento) comienzos() Comienzos {
	c := comienzosCon(a.r, a.c.Carreras, Conocidas(a.r, a.c.Aspirantes))
	c.Pagada, c.NotaDe = a.PagadaPorEnsenar, a.notaDeIA
	c.Nota = a.notaDe
	return c
}

// CarreraVale dice por qué no se podría pagar una carrera en la semana en la que cerró ese paso, con lo que sabe este puesto; nil si sí.
func (a *Asiento) CarreraVale(ctx context.Context, id, apunte string) error {
	c := a.comienzos()
	r, ok := c.Registros(id)
	if ok {
		r, ok = r.Hasta(apunte)
	}
	if !ok {
		return laAnterior{id}
	}
	e, ok := a.r.EpocaEn(r.Cadena[len(r.Cadena)-1].Ms / 1000)
	if !ok {
		return errors.New("ese paso no es de ninguna semana de esta red")
	}
	if err := a.sabeIA(ctx, e); err != nil {
		return err
	}
	if ia, err := a.r.Aspirante(e); err != nil {
		return err
	} else if r.Conf.Aspirante != ia { // entonces no era la de la red
		if por, err := c.deAspirante(r); err != nil || por != "" {
			return cmp.Or(err, errors.New(por))
		}
		return c.Vale(ctx, r, e)
	}
	nota, err := a.notaDe(ctx, e)
	if err != nil && a.PagadaPorEnsenar(ctx, e) == id {
		return nil // esa semana ya se cerró, y se pagó por enseñar en esta: aunque ya no aparezca el fichero de su nota, no hay nada que mirar
	}
	if err != nil {
		return err
	}
	por, err := pagable(ctx, c, r, e, nota)
	if err == nil && por != "" {
		err = errors.New(por)
	}
	return err
}

// Atras es Comienzos.Atras desde un apunte de una carrera; sin apunte, desde el paso que dejó esa huella.
func (a *Asiento) Atras(id, apunte, huella string, f func(huella string) (sigue bool)) error {
	c := a.comienzos()
	r, ok := c.Registros(id)
	if !ok {
		return laAnterior{id}
	}
	if apunte == "" {
		i := slices.IndexFunc(r.Cadena, func(x *premios.Apunte) bool { return x.Paso && x.Huella == huella })
		if i < 0 {
			return laAnterior{id}
		}
		apunte = r.Cadena[i].ID
	}
	if r, ok = r.Hasta(apunte); !ok {
		return laAnterior{id}
	}
	return c.Atras(r, f)
}

// ParaSeguir da la última carrera de la que puede partir la siguiente, con la huella y el número de su último paso: así lo que se aprende una semana no se pierde aunque la IA
// de todos tarde en cambiar. ok es falso si no hay ninguna, o si la nota de la última dice que no mejora: entonces se vuelve a partir de lo que usa la red. Las de otra IA no cuentan. Y si la IA de ahora era
// antes una aspirante, sus carreras de entonces las pudo abrir cualquiera: solo vale seguir una con nota que diga que superaba a la de la red.
func (a *Asiento) ParaSeguir(ctx context.Context, semana ...uint32) (carrera, huella string, paso int, ok bool) {
	if a.c.Carreras == nil {
		return "", "", 0, false
	}
	de, _ := a.r.EpocaEn(a.ahora().Unix())
	if len(semana) > 0 {
		de = semana[0]
	}
	ia, err := a.r.Aspirante(de)
	if err != nil {
		return "", "", 0, false
	}
	var mejor *premios.Apunte
	for _, u := range a.c.Carreras.Todas() {
		if u.Conf.Aspirante != ia {
			continue
		}
		var x *premios.Apunte
		n := 0
		for _, y := range u.Registros.Cadena {
			if y.Paso {
				x, n = y, n+1
			}
		}
		// Hace falta que sus registros sigan aquí cuando se cierren las cuentas de la que la siga: duran un mes.
		if x == nil || mejor != nil && x.Ms <= mejor.Ms || a.ahora().Unix()-x.Ms/1000 > diasParaSeguir*a.c.Red.Perfil.Dia || a.CarreraVale(ctx, u.Conf.ID, x.ID) != nil {
			continue
		}
		e, _ := a.r.EpocaEn(x.Ms / 1000) // CarreraVale ya ha mirado que sea de alguna semana
		if entonces, err := a.r.Aspirante(e); err != nil {
			continue
		} else if entonces != ia {
			if nota, err := a.notaDeIA(ctx, ia, e); err != nil || nota == nil || nota.Carrera != u.Conf.ID || nota.Supera == 0 {
				continue
			}
			mejor, carrera, huella, paso, ok = x, u.Conf.ID, x.Huella, n, true
			continue
		}
		mejor, carrera, huella, paso, ok = x, u.Conf.ID, x.Huella, n, true
		if nota, err := a.notaDe(ctx, e); err == nil && nota != nil && nota.Carrera == u.Conf.ID && nota.Mejora == 0 {
			ok = false
		}
	}
	if !ok {
		return "", "", 0, false
	}
	return carrera, huella, paso, true
}

// diasParaSeguir son los DIA que puede llevar parada una carrera para que la siguiente parta de ella.
const diasParaSeguir = 14

// UltimoPagado es el último apunte con el que se ha pagado una carrera, según las cuentas de las últimas semanas cerradas. Vacío si no se le ha pagado nada, o si no se consigue saber.
func (a *Asiento) UltimoPagado(ctx context.Context, id string) string {
	if a.c.Cadena == nil {
		return ""
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	e, err := a.c.Cadena.ProximaEpoca(c)
	fin()
	for n := 0; err == nil && e > 0 && n < semanasFirmes; n++ {
		e--
		if r, err := a.cuentasPagadas(ctx, e); err != nil {
			continue
		} else if r.Ensenado != nil && r.Ensenado.Carrera == id {
			return r.Ensenado.Ultimo
		} else if r.Aspirante != nil && r.Aspirante.Carrera == id {
			return r.Aspirante.Ultimo
		}
	}
	return ""
}

// semanasFirmes son las que se miran: los registros de una carrera se guardan un mes.
const semanasFirmes = 6

// PagadaPorEnsenar es la carrera que se pagó en una semana ya cerrada, según las cuentas que dan la raíz de la cadena. Vacío si ninguna, o si no se consigue saber.
func (a *Asiento) PagadaPorEnsenar(ctx context.Context, e uint32) string {
	if r, err := a.cuentasPagadas(ctx, e); err == nil && r.Ensenado != nil {
		return r.Ensenado.Carrera
	}
	return ""
}

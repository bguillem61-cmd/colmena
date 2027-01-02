package asiento

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/tipos"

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
	Receta  string                                    // de las carreras que paga la red; vacía = vale cualquiera
	DeLaRed func(e uint32) (string, string, error)    // a qué IA enseñaba la red una semana, y con qué receta; nil = a la de siempre, con Receta
	Parches func(e uint32) []string                   // lo aprendido que usaba la red en algún turno de una semana
	EpocaEn func(seg int64) (uint32, bool)            // de qué semana es un momento
	Puesto  func(quien common.Address, seg int64) int // cuál de los nueve puestos ocupaba entonces una cuenta, de 1 a 9; 0 = ninguno
	// Orden de los nueve puestos en una semana: el sitio de cada uno, contando los dos desde 0. El error es que no se consigue el azar público.
	Orden func(ctx context.Context, e uint32) ([tipos.NumPuestos]int, error)
	// Registros de una carrera, si se tienen.
	Registros func(id string) (*premios.Registros, bool)
	// ConHuella es lo mismo, pero de las cadenas que se conozcan de ella, la que tiene un paso con esa huella. nil = solo se conoce una.
	ConHuella func(id, huella string) (*premios.Registros, bool)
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
	a, ok := c.anterior(r)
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

// anterior da los registros de la carrera a la que sigue otra. Si de ella hay dos cadenas, la que pasa por donde empieza esta: quien la abrió partió de la que tenía él, y no tiene por qué ser la que se paga.
func (c Comienzos) anterior(r *premios.Registros) (*premios.Registros, bool) {
	if c.ConHuella != nil {
		if a, ok := c.ConHuella(r.Conf.SigueA, r.Conf.Huella); ok {
			return a, true
		}
	}
	return c.Registros(r.Conf.SigueA)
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
	if err == nil && por != "" && nota != nil && nota.Carrera == a.Conf.ID { // se examinó otra cadena de la misma carrera: esta vale si valdría sin nota
		por, err = c.abierta(a, w, nil)
	}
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
		a, ok := c.anterior(r)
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
	if _, _, ok := r.Abrio(); !ok {
		return "su primer paso no lo cerró quien la abrió", nil
	}
	if c.queLaAbrio(r) == 0 {
		return "no tiene nota y no la abrió ninguno de los nueve puestos", nil
	}
	return "", nil
}

// queLaAbrio dice cuál de los nueve puestos abrió una carrera, de 1 a 9: el que ocupaba entonces quien cerró su primer paso. 0 = ninguno.
func (c Comienzos) queLaAbrio(r *premios.Registros) int {
	quien, ms, ok := r.Abrio()
	if !ok {
		return 0
	}
	return c.Puesto(quien, ms/1000)
}

// deQuienEs dice de qué puesto es una semana en las cuentas, de 1 a 9, que es de donde sale después quién pesa y quién examina: del que abrió la carrera. De ninguno si, antes de lo que se examina, tomó el mando otra mesa con los votos de casi nadie, o
// en los primeros pasos. Se paga igual, pero lo que venga detrás lo pudo escribir a solas quien la tomó: contándola como de quien la abrió, al puesto que va el primero le bastaba con poner de cebo una que no diera trabajo a nadie, a la que se pasaban todos
// los servidores, y seguir él la del segundo. Se quedaba con su parte del peso y con la del otro. Un relevo que votó la gente no cambia nada.
func (c Comienzos) deQuienEs(reglas *libro.Reglas, x candidata, e uint32, nota *notas.Aprobada) int {
	_, hasta, _ := tramoDe(reglas, e)
	r, ultimo := x.r.Antes(hasta), int64(0) // sin nota no se ha examinado nada: cuenta hasta el último paso de la semana
	if nota != nil {
		r, _ = x.r.Hasta(nota.Apunte) // abierta ya ha mirado que pase por ahí
	}
	for _, y := range r.Cadena {
		if y.Paso {
			ultimo = y.Ms
		}
	}
	for _, ms := range []int64{x.s.Pocos, x.s.Pronto} {
		if ms > 0 && ms <= ultimo {
			return 0
		}
	}
	return c.queLaAbrio(x.r)
}

// comienzosCon son los de una red, con los registros que hay en g y las aspirantes que se conocen.
func comienzosCon(l *libro.Reglas, g *carreras.Guarda, conoce func(string) (aspirantes.Aspirante, bool), az azar.Fuente) Comienzos {
	return Comienzos{Conoce: conoce, DeLaRed: func(e uint32) (string, string, error) {
		ia, err := l.Aspirante(e)
		if err != nil {
			return "", "", err
		}
		x, err := l.Ensenar(e)
		return ia, x.Receta, err
	}, Parches: l.Parches, EpocaEn: l.EpocaEn,
		Puesto: func(quien common.Address, seg int64) int {
			i, ok := l.Sillas().De(quien, seg)
			if !ok {
				return 0
			}
			return i + 1
		},
		Orden: func(ctx context.Context, e uint32) (sitio [tipos.NumPuestos]int, err error) {
			v, err := az.Pedir(ctx, l.RondaDelOrden(e))
			if err != nil {
				return sitio, fmt.Errorf("no consigo el azar público del que sale qué puesto va antes en la semana %d: %w", e, err)
			}
			return libro.OrdenDeLaSemana(v.Azar), nil
		},
		Registros: func(id string) (*premios.Registros, bool) {
			if g == nil {
				return nil, false
			}
			u, ok := g.La(id)
			return u.Registros, ok
		},
		ConHuella: func(id, huella string) (*premios.Registros, bool) {
			if g == nil {
				return nil, false
			}
			return g.ConHuella(id, huella)
		}}
}

// comienzos es con qué lo mira este puesto.
func (a *Asiento) comienzos() Comienzos {
	c := comienzosCon(a.r, a.c.Carreras, Conocidas(a.r, a.c.Aspirantes), a.c.Azar)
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

// ParaSeguir da la carrera de la que puede partir la que se abre para una semana, con la huella y el número de su último paso: así lo que se aprende una semana no se pierde aunque la IA de todos tarde en cambiar. suyas son las que la mesa de este
// servidor llevó hasta el final. Si alguna es de la última semana, esa: ya rehízo y comprobó cada uno de sus pasos. Si no, la que vale de la semana más nueva (libro.Turno). Nunca la que cerró su último paso más tarde: eso lo elige cualquiera de los
// nueve puestos, y con cerrar uno un momento después que la buena hacía que la siguiente partiera de lo suyo. Y de la semana que empieza, solo una que ya haya durado un DIA: si no, le bastaba con abrir el primero. De las que vienen después, ninguna; ni
// una cuyo último paso todavía no haya pasado: con fecharla más tarde, la más nueva era la de cualquiera, fuera en el sitio que fuera.
//
// ok es falso si no hay ninguna, o si las notas dicen que no mejora (noMejora): entonces se vuelve a partir de lo que usa la red. Las de otra IA no cuentan. Y si la IA de ahora era antes una aspirante, sus carreras de entonces las pudo abrir cualquiera:
// solo vale seguir una con nota que diga que superaba a la de la red.
func (a *Asiento) ParaSeguir(ctx context.Context, semana uint32, suyas ...string) (carrera, huella string, paso int, ok bool) {
	if a.c.Carreras == nil {
		return "", "", 0, false
	}
	ia, err := a.r.Aspirante(semana)
	if err != nil {
		return "", "", 0, false
	}
	type una struct {
		id, huella string
		de, e      uint32 // de qué semana es, y en cuál cerró su último paso
		pasos      int
		r          *premios.Registros
		pocos      int64 // cuándo la tomó otra mesa con los votos de casi nadie, si ya se sabe: antes de que acabe su semana no la ha comprobado nadie
	}
	var l []una
	ahora := a.ahora().UnixMilli()
	ultima := int64(-1) // la última semana, de las de antes de esta, de la que hay alguna
	for _, u := range a.c.Carreras.Todas() {
		if u.Conf.Aspirante != ia {
			continue
		}
		var x *premios.Apunte
		y := una{id: u.Conf.ID, r: u.Registros}
		for _, z := range u.Registros.Cadena {
			if z.Paso {
				x, y.pasos = z, y.pasos+1
			}
		}
		// Hace falta que sus registros sigan aquí cuando se cierren las cuentas de la que la siga: duran un mes.
		if x == nil || ahora-x.Ms > 1000*diasParaSeguir*a.c.Red.Perfil.Dia || x.Ms-ahora > min(relojDeMesa, 250*a.c.Red.Perfil.Dia) || a.CarreraVale(ctx, y.id, x.ID) != nil {
			continue
		}
		y.huella = x.Huella
		y.e, _ = a.r.EpocaEn(x.Ms / 1000) // CarreraVale ya ha mirado que sea de alguna semana
		if entonces, err := a.r.Aspirante(y.e); err != nil {
			continue
		} else if entonces != ia {
			if nota, err := a.notaDeIA(ctx, ia, y.e); err != nil || nota == nil || nota.Carrera != y.id || nota.Supera == 0 {
				continue
			}
		}
		if t, hay := a.c.Carreras.Tomada(y.id); hay {
			y.pocos = t.Pocos
		}
		if y.de, ok = a.r.SemanaDeCarrera(u.Conf.Desde); !ok || y.de >= semana && turnoCon(a.r, 0, false, u.Registros, y.de, y.pocos).Corta {
			continue // las de una semana posterior, todas: si sus pasos ya han pasado, no llevan un DIA
		}
		if _, abrio, _ := u.Registros.Abrio(); abrio < u.Conf.Desde {
			continue // no cuadra (sePaga)
		}
		if l = append(l, y); y.de < semana {
			ultima = max(ultima, int64(y.de))
		}
	}
	if len(l) == 0 {
		return "", "", 0, false
	}
	i := slices.IndexFunc(l, func(x una) bool { return int64(x.de) == ultima && slices.Contains(suyas, x.id) })
	if i < 0 {
		nueva := slices.MaxFunc(l, func(x, y una) int { return cmp.Compare(x.de, y.de) }).de
		c, va := a.comienzos(), libro.Turno{}
		for j, x := range l {
			if x.de != nueva {
				continue
			}
			suyo, err := c.turno(ctx, a.r, x.r, x.de, x.pocos)
			if err != nil {
				return "", "", 0, false // la siguiente se abre con azar del mismo sitio: si no contesta, tampoco se puede abrir
			}
			if i < 0 || suyo.Antes(va) {
				i, va = j, suyo
			}
		}
	}
	x := l[i]
	if a.noMejora(ctx, x.r) {
		return "", "", 0, false
	}
	return x.id, x.huella, x.pasos, true
}

const (
	// diasParaSeguir son los DIA que puede llevar parada una carrera para que la siguiente parta de ella.
	diasParaSeguir = 14
	// relojDeMesa es lo que puede ir por delante la hora de un paso, en milésimas: lo que admiten las mesas (HOLGURA, en mejora/enjambre/cuentas.py). Donde un DIA dura segundos, que es solo en las redes de prueba, un cuarto de DIA.
	relojDeMesa = 300_000
)

// noMejora dice si lo que lleva aprendido una carrera no le sirve a la red, según las notas que ya se conocen. Basta la suya, si ya ha salido. Si no, que casi siempre se sabe tarde, hacen falta las dos últimas de la línea de la que viene: la de una y la de
// la siguiente, con cero las dos. Sin esto, la semana en que le tocaba a un puesto malo dejaba lo suyo, y de ahí partían todas las de después aunque las notas dijeran que no mejoraba. Con una sola no: una semana con poca gente también da cero, y se
// tiraría lo aprendido de verdad.
func (a *Asiento) noMejora(ctx context.Context, r *premios.Registros) bool {
	c, suya, malas := a.comienzos(), r.Conf.ID, 0
	for ok := true; ok; r, ok = c.Registros(r.Conf.SigueA) {
		e, es := a.r.SemanaDeCarrera(r.Conf.Desde)
		if !es {
			continue
		}
		nota, err := a.notaDe(ctx, e)
		switch {
		case err != nil || nota == nil || nota.Carrera != r.Conf.ID: // no se conoce, o es de otra: no dice nada de esta línea
		case nota.Mejora > 0:
			return false
		case r.Conf.ID == suya || malas == 1:
			return true
		default:
			malas++
		}
	}
	return false
}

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

// Examinado es el apunte que se examinó de una carrera, si la nota aprobada de su semana es de ella. Vacío si no la hay, o si no se consigue saber. Entre dos cadenas de la misma carrera, la buena es la que pasa por ahí.
func (a *Asiento) Examinado(ctx context.Context, id string) string {
	if a.c.Carreras == nil {
		return ""
	}
	u, ok := a.c.Carreras.La(id)
	if !ok {
		return ""
	}
	e, ok := a.r.SemanaDeCarrera(u.Conf.Desde)
	if !ok {
		if e, ok = a.r.EpocaEn(u.Registros.Cadena[0].Ms / 1000); !ok {
			return ""
		}
	}
	suya := u.Conf.Aspirante
	if ia, err := a.r.Aspirante(e); err != nil {
		return ""
	} else if ia == suya {
		suya = ""
	}
	if n, err := a.notaDeIA(ctx, suya, e); err == nil && n != nil && n.Carrera == id {
		return n.Apunte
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

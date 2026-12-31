package asiento

import (
	"context"
	"errors"
	"fmt"
	"slices"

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
	Parches func(e uint32) []string                    // lo aprendido que usaba la red en algún turno de una semana
	EpocaEn func(seg int64) (uint32, bool)             // de qué semana es un momento
	Sentado func(quien common.Address, seg int64) bool // si una cuenta ocupaba entonces uno de los nueve puestos
	// Registros de una carrera, si se tienen.
	Registros func(id string) (*premios.Registros, bool)
	// Pagada es la carrera que se pagó por enseñar en una semana ya cerrada. Vacío si ninguna, o si no se sabe.
	Pagada func(ctx context.Context, e uint32) string
	// Nota aprobada de una semana.
	Nota func(ctx context.Context, e uint32) (*notas.Aprobada, error)
}

// ErrFaltaLaAnterior: una carrera sigue a otra de la que no se tienen los registros. No quiere decir que no valga.
var ErrFaltaLaAnterior = errors.New("faltan los registros de la carrera a la que sigue")

// laAnterior es ErrFaltaLaAnterior con su identificador, para pedírselos a otro puesto.
type laAnterior struct{ carrera string }

func (f laAnterior) Error() string { return fmt.Sprintf("%v: %.12s…", ErrFaltaLaAnterior, f.carrera) }
func (f laAnterior) Unwrap() error { return ErrFaltaLaAnterior }

// Vale dice si una carrera parte de donde puede para pagarse en una semana. nil si sí; ErrFaltaLaAnterior si no se puede saber.
func (c Comienzos) Vale(ctx context.Context, r *premios.Registros, e uint32) error {
	return c.vale(ctx, r, e, 0)
}

func (c Comienzos) vale(ctx context.Context, r *premios.Registros, e uint32, van int) error {
	if slices.Contains(c.Parches(e), r.Conf.ParteDe) {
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
	if w < e && c.Pagada != nil && c.Pagada(ctx, w) == a.Conf.ID {
		return nil
	}
	var nota *notas.Aprobada
	if c.Nota != nil {
		var err error
		if nota, err = c.Nota(ctx, w); err != nil {
			return err
		}
	}
	if por := c.abierta(a, nota); por != "" {
		return errors.New("la carrera a la que sigue no se podía pagar: " + por)
	}
	if err := c.vale(ctx, a, w, van+1); err != nil {
		return fmt.Errorf("la carrera a la que sigue: %w", err)
	}
	return nil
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

// abierta dice por qué una carrera no se podría pagar por cómo es y por quién la abrió, o "" si por eso sí.
func (c Comienzos) abierta(r *premios.Registros, nota *notas.Aprobada) string {
	if c.Receta != "" && r.Conf.Receta != c.Receta {
		return "no sigue la receta de esta red"
	}
	if nota != nil && r.Conf.ID == nota.Carrera {
		if _, ok := r.Hasta(nota.Apunte); !ok {
			return "no pasa por lo que se examinó"
		}
		return ""
	}
	// Sin nota nadie ha mirado si de verdad enseñó algo, y unas cuentas nuevas se pueden avalar entre sí. Que la haya abierto uno de los nueve puestos no se
	// puede inventar.
	quien, ms, ok := r.Abrio()
	if !ok {
		return "su primer paso no lo cerró quien la abrió"
	}
	if !c.Sentado(quien, ms/1000) {
		return "no tiene nota y no la abrió ninguno de los nueve puestos"
	}
	return ""
}

// comienzosCon son los de una red, con los registros que hay en g.
func comienzosCon(l *libro.Reglas, g *carreras.Guarda) Comienzos {
	return Comienzos{Receta: l.Red.Perfil.Ensenar.Receta, Parches: l.Parches, EpocaEn: l.EpocaEn,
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
	c := comienzosCon(a.r, a.c.Carreras)
	c.Pagada, c.Nota = a.PagadaPorEnsenar, a.notaDe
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
// de todos tarde en cambiar. ok es falso si no hay ninguna, o si la nota de la última dice que no mejora: entonces se vuelve a partir de lo que usa la red.
func (a *Asiento) ParaSeguir(ctx context.Context) (carrera, huella string, paso int, ok bool) {
	if a.c.Carreras == nil {
		return "", "", 0, false
	}
	var mejor *premios.Apunte
	for _, u := range a.c.Carreras.Todas() {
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
		mejor, carrera, huella, paso, ok = x, u.Conf.ID, x.Huella, n, true
		if e, si := a.r.EpocaEn(x.Ms / 1000); si {
			if nota, err := a.notaDe(ctx, e); err == nil && nota != nil && nota.Carrera == u.Conf.ID && nota.Mejora == 0 {
				ok = false
			}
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
		if r, err := a.cuentasPagadas(ctx, e); err == nil && r.Ensenado != nil && r.Ensenado.Carrera == id {
			return r.Ensenado.Ultimo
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

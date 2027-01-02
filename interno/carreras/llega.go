package carreras

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"colmena/interno/premios"
)

// Lo que llega de una cadena se mira al llegar.
//
// La enseña cualquiera que ponga una mesa, y detrás del último paso de una carrera honrada puede poner lo que quiera. Si solo se mirase al comprobar la semana, que es cuando ya están todos los ficheros, bastaría con no darlos: la cadena se quedaría ahí, y la de verdad no
// entraría. Por eso no se guarda nada que no cumpla las reglas: cada paso lo firma la mesa que manda (premios.Registros.Seguir), ninguno es de dentro de un rato, y de un relevo, que es lo único que puede firmar otra, primero dice el programa de la carrera si vale. Hasta
// entonces ni se guarda ni se baja lo que va detrás.

// adelanto es lo que puede ir por delante la hora de un apunte: lo mismo que admiten las mesas (HOLGURA, en mejora/enjambre/cuentas.py). Con más, el resto de la semana se podría escribir a solas detrás del último paso de verdad, y cuando llegara su hora cumpliría las reglas. De una
// aspirante, además, las semanas que no han llegado llenarían los sitios de las que sí.
const adelanto = 5 * time.Minute

// errPronto: ese apunte es de dentro de un rato. Puede ser de una mesa con el reloj mal, o que lo vaya el de aquí: a quien lo enseña no se le apunta nada.
var errPronto = errors.New("dice que es de dentro de un rato")

// soloComprueba dice si aquí solo se comprueban unas cuentas ya hechas (asiento.GuardaDeComprobar), y no hay ningún puesto.
func (g *Guarda) soloComprueba() bool { return g.c.Aspirante != nil && g.l.Ajenas == 0 }

// yaEsHora dice si ese apunte se puede mirar ya. Un relevo, ni un segundo antes: alega que la otra mesa ha callado, y hasta que ese rato no pasa el programa dice que no vale. A quien solo comprueba lo que ya se pagó le da igual: su reloj puede ir mal, y eso no dice nada de las cuentas.
func (g *Guarda) yaEsHora(e *premios.Apunte) error {
	if g.soloComprueba() {
		return nil
	}
	margen := min(adelanto, g.c.Dia/4)
	if !e.Paso {
		margen = 0
	}
	if time.UnixMilli(e.Ms).Sub(g.c.Ahora()) > margen {
		return errPronto
	}
	return nil
}

// CumpleConPython dice si una cadena cumple las reglas de la carrera, sin mirar lo que escribieron los equipos: es premios.ramas con la misma dos veces.
func CumpleConPython(preparar func(context.Context) (Entorno, error)) func(ctx context.Context, ajustes, cadena string) (bool, error) {
	return func(ctx context.Context, ajustes, cadena string) (bool, error) {
		d, err := ramas(ctx, preparar, ajustes, cadena, cadena)
		return err == nil && d.Valen[0], err
	}
}

// duda es una pregunta al programa de la carrera que está en marcha.
type duda struct {
	clave string
	fin   chan struct{} // se cierra cuando contesta
	si    bool
	err   error
}

// errMirando: el programa de la carrera todavía no ha dicho si eso vale.
var errMirando = errors.New("se está mirando si cumple las reglas de la carrera")

// maxDichas son las respuestas del programa que se recuerdan de una carrera.
const maxDichas = 200

// sinPrisas va en el contexto de lo que se pregunta de una carrera que no abrió un puesto. Los relevos de la suya se los vota quien la abre, los que quiera: si fueran a la misma fila, no dejaría mirar los de la carrera de la red, ni las notas.
type sinPrisas struct{}

// pregunta algo de una carrera a su programa, y recuerda lo que contesta. Con una semana de cien equipos tarda uno o dos minutos, y en un servidor lento, bastante más: va aparte, y quien pregunta espera un rato, que si no nadie más podría enseñar nada. La visita siguiente se lo encuentra hecho. De cada carrera,
// una a la vez: cada una ocupa el disco de su cadena entera. prepara deja en la carpeta que se le da lo que hay que mirar. suelta es el candado que tiene quien pregunta, si tiene alguno: mientras espera lo deja, para que los demás sigan, y al volver tiene que mirar si la cadena es la misma.
func (g *Guarda) pregunta(ctx context.Context, k *carrera, suelta *sync.Mutex, clave string, prepara func(d string) error, mira func(ctx context.Context, d string) (bool, error)) (bool, error) {
	g.mu.Lock()
	si, ya := k.dichas[clave]
	x := k.duda
	if !ya && x == nil {
		k.duda = &duda{clave: clave, fin: make(chan struct{})}
	}
	nueva := k.duda
	g.mu.Unlock()
	switch {
	case ya:
		return si, nil
	case x != nil && x.clave != clave:
		return false, errMirando
	case x == nil:
		x = nueva
		acaba := func(si bool, err error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			if x.si, x.err, k.duda = si, err, nil; err == nil {
				apuntarDicha(k, clave, si)
			}
			close(x.fin)
		}
		d, err := os.MkdirTemp(k.dir, "corte-")
		if err == nil {
			err = prepara(d)
		}
		if err != nil {
			os.RemoveAll(d)
			acaba(false, err)
			return false, err
		}
		r := k.registros()
		_, ajena := g.deAspirante(r)
		go func() {
			c, fin := context.WithTimeout(context.Background(), 6*max(g.l.Vuelta, time.Minute))
			defer fin()
			if ajena || !g.reservada(r) {
				c = context.WithValue(c, sinPrisas{}, true)
			}
			si, err := mira(c, d)
			os.RemoveAll(d)
			acaba(si, err)
		}()
	}
	if suelta != nil {
		suelta.Unlock()
		defer suelta.Lock()
	}
	ctx, fin := context.WithTimeout(ctx, g.l.Vuelta/5)
	defer fin()
	select {
	case <-x.fin:
		return x.si, x.err
	case <-ctx.Done():
		return false, errMirando
	}
}

func apuntarDicha(k *carrera, clave string, si bool) {
	if k.dichas == nil || len(k.dichas) > maxDichas {
		k.dichas = map[string]bool{}
	}
	k.dichas[clave] = si
}

// relevoVale pregunta si la cadena que deja prepara en un fichero, y que acaba en ese relevo, cumple las reglas de la carrera. A quien enseña cuatro que no, por hoy no se le mira más.
func (g *Guarda) relevoVale(ctx context.Context, f fuente, k *carrera, suelta *sync.Mutex, relevo *premios.Apunte, prepara func(fichero string) error) error {
	if g.c.Cumple == nil {
		return nil
	}
	clave := "relevo " + relevo.ID
	g.mu.Lock()
	_, sabida := k.dichas[clave]
	g.mu.Unlock()
	si, err := g.pregunta(ctx, k, suelta, clave, func(d string) error { return prepara(filepath.Join(d, premios.FApuntes)) }, func(ctx context.Context, d string) (bool, error) {
		return g.c.Cumple(ctx, filepath.Join(k.dir, premios.FAjustes), filepath.Join(d, premios.FApuntes))
	})
	if err != nil || si {
		return err
	}
	if f.va != nil && !sabida {
		f.va.enVano += g.l.EnBalde/4 + 1
	}
	return errors.New("ese relevo no cumple las reglas de la carrera")
}

// cortarDe copia los primeros n apuntes de la cadena de aquí, si siguen siendo los de r.
func (k *carrera) cortarDe(a string, r *premios.Registros, n int) error {
	if err := k.cortar(a, n); err != nil {
		return err
	}
	if x := k.registros(); n > 0 && (len(x.Cadena) < n || x.Cadena[n-1].ID != r.Cadena[n-1].ID) {
		return errors.New("la cadena de aquí ha cambiado mientras tanto")
	}
	return nil
}

// bajada es la cadena que enseña otro, en un fichero, desde que se separa de la de aquí.
type bajada struct {
	fichero string
	comun   int    // los apuntes que tiene como la de aquí
	n       int    // y los que tiene en total
	ultimo  string // el identificador del último
	antes   int64  // lo que ocupan los comunes
	ocupa   int64  // y lo que ocupa entera
	larga   bool   // tenía más, y no se guardan
}

// bajar trae la cadena que enseña otro, que es como la de aquí hasta el apunte n, y la deja entera en un fichero: hasta uno con el que pare diga que ya está, o hasta donde la dé. Se mira según llega y va al disco; en la memoria solo queda el último apunte, que hasta saber si es la
// buena puede ser cualquier cosa. suelta: como en pregunta.
func (g *Guarda) bajar(ctx context.Context, f fuente, k *carrera, suelta *sync.Mutex, mia *premios.Registros, n int, fichero string, pare func(*premios.Apunte) bool) (x bajada, err error) {
	x = bajada{fichero: fichero, comun: n, n: n}
	if err := k.cortarDe(fichero, mia, n); err != nil {
		return x, err
	}
	i, err := os.Stat(fichero)
	if err != nil {
		return x, err
	}
	x.antes, x.ocupa = i.Size(), i.Size()
	w, err := os.OpenFile(fichero, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return x, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	var pasos []bool // de cada apunte, si es un paso
	for _, e := range mia.Cadena[:n] {
		pasos = append(pasos, e.Paso)
	}
	punta, tope := &premios.Registros{Conf: mia.Conf, Cadena: slices.Clone(mia.Cadena[max(n-1, 0):n])}, g.topeSuelta(mia)
	for {
		x.ultimo = punta.Ultimo()
		l, err := f.apuntes(ctx, k.conf.ID, x.n)
		if err != nil || len(l) == 0 {
			return x, err
		}
		llegan := int64(0)
		for _, e := range l {
			llegan += int64(len(e.Linea)) + 1
		}
		if err := f.hueco(min(x.ocupa+llegan, tope)-x.antes, 0); err != nil {
			return x, err
		}
		for _, e := range l {
			if x.larga = x.ocupa+int64(len(e.Linea))+1 > tope; x.larga {
				return x, x.cortar(max(k.conCopia(pasos), n)) // lo mismo que en crecer: a todos los puestos les tiene que quedar la misma
			}
			if err := errors.Join(punta.Seguir(e), g.yaEsHora(e)); err != nil {
				return x, fmt.Errorf("la otra cadena no encaja: %w", err)
			}
			if _, err := w.Write(append(e.Linea, '\n')); err != nil {
				return x, err
			}
			punta.Cadena = punta.Cadena[len(punta.Cadena)-1:]
			x.ocupa, x.n, pasos, e.Linea = x.ocupa+int64(len(e.Linea))+1, x.n+1, append(pasos, e.Paso), nil
			if !e.Paso {
				if err := g.relevoVale(ctx, f, k, suelta, e, func(a string) error { return enlazar(fichero, a) }); err != nil {
					return x, err
				}
			}
			if pare(e) {
				x.ultimo = e.ID
				return x, nil
			}
		}
	}
}

// cortar deja solo los primeros n.
func (x *bajada) cortar(n int) error {
	if err := anadirEn(x.fichero, n, nil); err != nil {
		return err
	}
	i, err := os.Stat(x.fichero)
	if err != nil {
		return err
	}
	x.n, x.ocupa = n, i.Size()
	return lineas(x.fichero, max(n-1, 0), n, func(b *bufio.Reader, _ int) error {
		l, err := b.ReadBytes('\n')
		if err != nil {
			return err
		}
		e, err := premios.LeerApunte(l)
		if err == nil {
			x.ultimo = e.ID
		}
		return err
	})
}

// leer pone en la memoria la cadena bajada: los apuntes comunes son los mismos de la de aquí.
func (x bajada) leer(mia *premios.Registros, carpeta string) (*premios.Registros, error) {
	r := &premios.Registros{Conf: mia.Conf, Carpeta: carpeta, Cadena: slices.Clip(mia.Cadena[:x.comun])}
	err := lineas(x.fichero, x.comun, x.n, func(b *bufio.Reader, _ int) error { return leerSinLineas(r, b) })
	if err == nil && len(r.Cadena) != x.n {
		err = fmt.Errorf("de %d apuntes se leen %d", x.n, len(r.Cadena))
	}
	return r, err
}

// leerSinLineas lee los apuntes que quedan. Las líneas están en el disco: en la memoria, mientras se lee, no cabrían.
func leerSinLineas(r *premios.Registros, de io.Reader) error { return r.Leer(de, "", false) }

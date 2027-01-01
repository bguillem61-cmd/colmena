package asiento

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Correr hace el trabajo de fondo hasta que se cancele ctx. Un fallo en una tarea no para a las demás.
// Si otra cuenta ocupa este puesto, para y devuelve ErrSillaPerdida.
func (a *Asiento) Correr(ctx context.Context) error {
	que := "puesto"
	if a.yo == SinPuesto {
		que = "árbitro"
	}
	a.reg.Info(que+" en marcha", "direccion", a.dir.Hex(), "arbitro", a.arb != nil)
	ctx, parar := context.WithCancelCause(ctx)
	defer parar(nil)
	var g sync.WaitGroup
	if a.arb != nil {
		g.Add(1)
		go func() {
			defer g.Done()
			for ctx.Err() == nil {
				hubo := false
				a.seguro("arbitro", func() error {
					var err error
					hubo, err = a.arb.uno(ctx)
					return err
				})
				if !hubo {
					dormir(ctx, a.t.Paso)
				}
			}
		}()
	}
	// Los mensajes, la cadena y las carreras van por separado: un puesto que no contesta, o una mesa que tarda, no retrasa la vigilancia.
	for _, f := range []func(context.Context){a.pasoMensajes, a.pasoCadena, a.pasoEnsenar, a.pasoAspirantes} {
		g.Add(1)
		go func() {
			defer g.Done()
			for ctx.Err() == nil {
				f(ctx)
				if a.perdida() {
					parar(ErrSillaPerdida)
				}
				dormir(ctx, a.t.Paso)
			}
		}()
	}
	g.Wait()
	if errors.Is(context.Cause(ctx), ErrSillaPerdida) {
		a.reg.Warn("otra cuenta ocupa ahora este puesto: dejo de llevarlo", "titular", texto(a.r.Sillas().Titular(a.yo).Quien))
		return ErrSillaPerdida
	}
	a.reg.Info(que + " parado")
	return ctx.Err()
}

func dormir(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// seguro ejecuta una tarea de fondo. Un error se apunta como problema y se vuelve a intentar en la
// siguiente vuelta; un fallo del programa no lo tira entero.
func (a *Asiento) seguro(tarea string, f func() error) {
	defer func() {
		if x := recover(); x != nil {
			a.problema(tarea, "fallo interno", fmt.Errorf("%v", x))
			a.reg.Error("fallo interno", "tarea", tarea, "fallo", fmt.Sprint(x), "donde", string(debug.Stack()))
		}
	}()
	if err := f(); err == nil {
		a.resuelto(tarea)
	} else if !errors.Is(err, context.Canceled) && !errors.Is(err, bolt.ErrDatabaseNotOpen) {
		a.problema(tarea, "no se ha podido terminar una tarea ("+tarea+")", err)
	}
}

// Paso da una vuelta a todas las tareas de fondo. Todas se pueden interrumpir en cualquier punto y
// repetir: lo hecho está en el disco o en la cadena.
func (a *Asiento) Paso(ctx context.Context) {
	a.pasoMensajes(ctx)
	a.pasoEnsenar(ctx)
	a.pasoAspirantes(ctx)
	a.pasoCadena(ctx)
}

func (a *Asiento) pasoMensajes(ctx context.Context) {
	a.mensajesMu.Lock()
	defer a.mensajesMu.Unlock()
	a.seguro("sillas", func() error { return a.ponerSillasAlDia(ctx) })
	if a.perdida() {
		a.problema("silla", "este puesto lo ocupa ahora otra cuenta: ya no firma nada", nil)
		return
	}
	a.seguro("azar", func() error { return a.adelantarAzar(ctx) })
	a.seguro("copia", func() error { a.copiar(ctx); return nil })
	if a.yo != SinPuesto {
		a.seguro("provisionales", func() error { return a.rehacerVivas(ctx) })
	}
	a.seguro("limpieza", func() error { return a.podar(ctx) })
}

func (a *Asiento) pasoCadena(ctx context.Context) {
	if a.c.Cadena == nil {
		return
	}
	a.cadenaMu.Lock()
	defer a.cadenaMu.Unlock()
	var f foto
	bien := false
	a.seguro("cadena", func() (err error) {
		f, err = a.mirarCadena(ctx)
		bien = err == nil
		return err
	})
	if !bien {
		return
	}
	if a.silMio { // antes de juzgar o cerrar nada: quién ocupa cada puesto
		a.seguro("sillas_cadena", func() error { return a.sil.AlMenos(ctx, f.ahora) })
	}
	if a.perdida() {
		return
	}
	if a.yo != SinPuesto { // antes que nada: quien aún no puede firmar porque faltan los demás también tiene que conservar su puesto
		a.seguro("silla_viva", func() error { return a.presente(ctx, f) })
	}
	a.seguro("preparar", func() error { return a.preparar(ctx, f) })
	if !a.lista.Load() {
		return // hasta tener los datos de los demás no se opina de nada
	}
	if atraso := f.ahora - a.ahora().Unix(); atraso > 3 {
		a.problema("reloj_cadena", fmt.Sprintf("el reloj de este servidor va al menos %d s atrasado respecto a la cadena", atraso), nil)
	} else {
		a.resuelto("reloj_cadena")
	}
	if a.yo == SinPuesto { // le basta con saber qué está pagado y quién repasa
		a.seguro("pagadas", func() error { return a.pagadas(ctx, f) })
		return
	}
	a.seguro("vigilancia", func() error { return a.vigilar(ctx, f) })
	a.seguro("finalizar", func() error { return a.finalizar(ctx, f) })
	a.seguro("pagadas", func() error { return a.pagadas(ctx, f) })
	a.seguro("historia", func() error { return a.adelantarHistoria(ctx, f) })
	a.seguro("completar", func() error { return a.completarTextos(ctx, f) })
	a.seguro("propuesta", func() error { return a.cerrar(ctx, f) })
	a.seguro("cobros", func() error { return a.cobrar(ctx, f) })
}

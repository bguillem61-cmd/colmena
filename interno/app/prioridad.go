package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"colmena/interno/motor"
	"colmena/interno/tipos"
)

// Reparto comparte un solo motor entre la persona, que va siempre primero, y las tareas de la red.
//
//   - Cuando la persona pregunta, la tarea en marcha se corta y se repite después entera: las tareas
//     son deterministas, así que sale lo mismo y nadie nota la diferencia. Un repaso sigue por donde iba.
//   - En pausa, la tarea se queda quieta entre una ficha y la siguiente, sin gastar procesador.
//   - «Despacio» descansa tanto como trabaja.
type Reparto struct {
	m motor.Motor

	mu       sync.Mutex
	personas int           // charlas en marcha o en espera
	pausa    bool          // las reglas dicen que no se trabaje
	despacio bool          // a medio gas
	cambio   chan struct{} // se cierra y se renueva con cada cambio
	cortar   context.CancelCauseFunc
	turno    chan struct{} // quien lo tiene usa el motor
}

var errCedido = errors.New("la tarea deja paso a la persona")

func NuevoReparto(m motor.Motor) *Reparto {
	r := &Reparto{m: m, cambio: make(chan struct{}), turno: make(chan struct{}, 1)}
	r.turno <- struct{}{}
	return r
}

// avisar despierta a quien espera. Se llama con mu tomado.
func (r *Reparto) avisar() {
	close(r.cambio)
	r.cambio = make(chan struct{})
}

// Pausar o reanudar las tareas. No afecta a la persona.
func (r *Reparto) Pausar(pausa, despacio bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pausa != pausa || r.despacio != despacio {
		r.pausa, r.despacio = pausa, despacio
		r.avisar()
	}
}

// Personas dice cuántas charlas usan o esperan el motor.
func (r *Reparto) Personas() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.personas
}

func (r *Reparto) Cerrar() error { return r.m.Cerrar() }

// Persona da el motor para una charla. Hay que llamar a soltar al terminar.
func (r *Reparto) Persona(ctx context.Context) (m motor.Motor, soltar func(), err error) {
	r.mu.Lock()
	r.personas++
	if r.cortar != nil {
		r.cortar(errCedido)
	}
	r.avisar()
	r.mu.Unlock()
	fuera := func() {
		r.mu.Lock()
		r.personas--
		r.avisar()
		r.mu.Unlock()
	}
	select {
	case <-r.turno:
	case <-ctx.Done():
		fuera()
		return nil, nil, ctx.Err()
	}
	var una sync.Once
	return r.m, func() {
		una.Do(func() {
			r.turno <- struct{}{}
			fuera()
		})
	}, nil
}

// Tareas es el mismo motor visto por la red: cede el paso y respeta las pausas.
func (r *Reparto) Tareas() motor.Motor { return motorDeTareas{r} }

type motorDeTareas struct{ r *Reparto }

// esperar se queda quieto mientras haya pausa o una persona usando la IA.
func (r *Reparto) esperar(ctx context.Context) error {
	for {
		r.mu.Lock()
		quieto, c := r.pausa || r.personas > 0, r.cambio
		r.mu.Unlock()
		if !quieto {
			return ctx.Err()
		}
		select {
		case <-c:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// conMotor toma el motor para una tarea y la repite si una persona la interrumpe.
func (r *Reparto) conMotor(ctx context.Context, hacer func(context.Context) error) error {
	for {
		if err := r.esperar(ctx); err != nil {
			return err
		}
		select {
		case <-r.turno:
		case <-ctx.Done():
			return ctx.Err()
		}
		c, cortar := context.WithCancelCause(ctx)
		r.mu.Lock()
		if r.personas > 0 { // ha llegado alguien justo ahora
			r.mu.Unlock()
			cortar(nil)
			r.turno <- struct{}{}
			continue
		}
		r.cortar = cortar
		r.mu.Unlock()
		err := hacer(c)
		cedido := errors.Is(context.Cause(c), errCedido)
		r.mu.Lock()
		r.cortar = nil
		r.mu.Unlock()
		cortar(nil)
		r.turno <- struct{}{}
		if err != nil && cedido && ctx.Err() == nil {
			continue
		}
		return err
	}
}

func (t motorDeTareas) Info() motor.Info { return t.r.m.Info() }

func (t motorDeTareas) Fichas(ctx context.Context, s string) (f []int32, err error) {
	err = t.r.conMotor(ctx, func(c context.Context) error { f, err = t.r.m.Fichas(c, s); return err })
	return f, err
}

func (t motorDeTareas) Texto(ctx context.Context, x []int32) (s string, err error) {
	err = t.r.conMotor(ctx, func(c context.Context) error { s, err = t.r.m.Texto(c, x); return err })
	return s, err
}

func (t motorDeTareas) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	var resp motor.Respuesta
	e := nuevaEntrega(cada)
	err := t.r.conMotor(ctx, func(c context.Context) error {
		n := 0
		antes := time.Now()
		var err error
		resp, err = t.r.m.Generar(c, p, func(f int32, s string) {
			e.poner(n, f, s)
			n++
			t.r.respirar(c, time.Since(antes))
			antes = time.Now()
		})
		return err
	})
	e.cerrar() // con el motor ya libre: quien recibe las fichas puede pararse sin molestar a nadie
	return resp, err
}

// entrega pasa las fichas a quien las espera desde otro hilo. Así, si quien las recibe se queda
// quieto (el nodo lo hace en las pausas), el motor sigue disponible para la persona. Si la tarea se
// repite, las fichas ya entregadas no se entregan otra vez: son las mismas.
type entrega struct {
	cada func(int32, string)
	mu   sync.Mutex
	hay  *sync.Cond
	cola []fichaDada
	n    int // fichas puestas en la cola desde el principio
	fin  bool
	sale chan struct{}
}

type fichaDada struct {
	f int32
	s string
}

func nuevaEntrega(cada func(int32, string)) *entrega {
	e := &entrega{cada: cada, sale: make(chan struct{})}
	e.hay = sync.NewCond(&e.mu)
	if cada == nil {
		close(e.sale)
		return e
	}
	go func() {
		defer close(e.sale)
		for {
			e.mu.Lock()
			for len(e.cola) == 0 && !e.fin {
				e.hay.Wait()
			}
			if len(e.cola) == 0 {
				e.mu.Unlock()
				return
			}
			x := e.cola[0]
			e.cola = e.cola[1:]
			e.mu.Unlock()
			e.cada(x.f, x.s)
		}
	}()
	return e
}

func (e *entrega) poner(i int, f int32, s string) {
	if e.cada == nil {
		return
	}
	e.mu.Lock()
	if i == e.n {
		e.cola = append(e.cola, fichaDada{f, s})
		e.n++
		e.hay.Signal()
	}
	e.mu.Unlock()
}

func (e *entrega) cerrar() {
	e.mu.Lock()
	e.fin = true
	e.hay.Signal()
	e.mu.Unlock()
	<-e.sale
}

// respirar para entre dos fichas: descansa si va despacio y se queda quieto si hay pausa.
func (r *Reparto) respirar(ctx context.Context, trabajado time.Duration) {
	r.mu.Lock()
	despacio := r.despacio
	r.mu.Unlock()
	if despacio {
		select {
		case <-time.After(min(trabajado, 2*time.Second)):
		case <-ctx.Done():
			return
		}
	}
	for ctx.Err() == nil {
		r.mu.Lock()
		quieto, c := r.pausa, r.cambio
		r.mu.Unlock()
		if !quieto {
			return
		}
		select {
		case <-c:
		case <-ctx.Done():
		}
	}
}

func (t motorDeTareas) Revisar(ctx context.Context, p motor.Peticion, resp motor.Respuesta) (v tipos.Revision, err error) {
	if resp.Avance == nil {
		resp.Avance = &motor.Avance{} // si se corta, después sigue por donde iba
	}
	err = t.r.conMotor(ctx, func(c context.Context) error {
		// El repaso no avisa ficha a ficha: si llega una pausa se corta y sigue después.
		c2, cortar := context.WithCancel(c)
		defer cortar()
		pausado := make(chan bool, 1)
		go func() {
			for {
				t.r.mu.Lock()
				quieto, cambio := t.r.pausa, t.r.cambio
				t.r.mu.Unlock()
				if quieto {
					pausado <- true
					cortar()
					return
				}
				select {
				case <-cambio:
				case <-c2.Done():
					pausado <- false
					return
				}
			}
		}()
		v, err = t.r.m.Revisar(c2, p, resp)
		cortar()
		if <-pausado && err != nil && c.Err() == nil {
			return errRepetir
		}
		return err
	})
	if errors.Is(err, errRepetir) {
		return t.Revisar(ctx, p, resp)
	}
	return v, err
}

var errRepetir = errors.New("repaso cortado por una pausa")

// Cerrar no hace nada: el motor es del programa, no de las tareas.
func (t motorDeTareas) Cerrar() error { return nil }

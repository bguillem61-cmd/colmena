package nodo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

func rondaDe(t time.Time) uint64 { return azar.Ronda(t.Unix()) }

func itoa(n int) string { return fmt.Sprint(n) }

var errDisco = errors.New("no puedo escribir en el disco")

// medida de la velocidad de este ordenador con este modelo. Sirve para no empezar lo que no cabe.
type medida struct {
	Modelo  string        `json:"modelo"`
	Clase   string        `json:"clase"`
	Entrada time.Duration `json:"entrada_ns"` // hasta la primera ficha
	Ficha   time.Duration `json:"ficha_ns"`   // cada ficha siguiente
	Largo   float64       `json:"largo"`      // fichas que suele tener un intento
	Repaso  time.Duration `json:"repaso_ns"`  // cada ficha al repasar
}

func mezclar[T ~int64 | ~float64](viejo, nuevo T) T {
	if viejo == 0 {
		return nuevo
	}
	return T(0.7*float64(viejo) + 0.3*float64(nuevo))
}

func (m *medida) fichasPorSegundoMil() int64 {
	if m.Ficha <= 0 {
		return 0
	}
	return int64(1000 * time.Second / m.Ficha)
}

// intentos calcula lo que tardarían n intentos, con un margen.
func (m *medida) intentos(n int) time.Duration {
	uno := m.Entrada + time.Duration(float64(m.Ficha)*m.Largo)
	return time.Duration(float64(uno) * float64(n) * 1.15)
}

func (m *medida) repaso(fichas int) time.Duration {
	if m.Repaso == 0 { // sin haber hecho ninguno se cuenta de más, para no quitar sitio a lo propio
		return m.repasoCon(m.Ficha*3/2, fichas)
	}
	return m.repasoJusto(fichas)
}

// repasoJusto es lo mismo sin contar de más, para cuando el tiempo sobra: la medida solo se corrige repasando.
func (m *medida) repasoJusto(fichas int) time.Duration {
	return m.repasoCon(max(m.Repaso, m.Ficha), fichas) // repetir la cuenta de una ficha cuesta al menos lo que escribirla
}

func (m *medida) repasoCon(ficha time.Duration, fichas int) time.Duration {
	return m.Entrada + time.Duration(float64(ficha)*float64(fichas+1)*1.15)
}

// hueco es una tarea del turno: un ejercicio con todos sus intentos.
type hueco struct {
	j       int
	ej      tipos.Ejercicio
	entrada []int32
	hechos  []tipos.Intento
}

// tanda son las tareas de un turno. Se hacen en orden y sin saltarse ninguna: un recibo solo vale si lleva
// los huecos 0, 1, 2… seguidos. Así nadie puede quedarse solo con las que le convienen.
type tanda struct {
	turno   uint64
	w       *libro.Trabajo
	azar    [32]byte      // el público de ese turno
	limite  time.Time     // después de esta hora no se genera nada
	hechas  []tipos.Tarea // las primeras, completas
	huecos  []*hueco      // las que faltan
	cerrada bool
}

// guardadoTurno permite seguir tras un reinicio y evita firmar dos recibos distintos del mismo turno.
type guardadoTurno struct {
	Turno   uint64        `json:"turno"`
	Hechas  []tipos.Tarea `json:"hechas"`
	Firmado bool          `json:"firmado"`
	Campana string        `json:"campana"`
}

// margenEntrega es el tiempo que se reserva para reunir los acuses.
func (n *Nodo) margenEntrega() time.Duration {
	return min(max(n.duracionTurno()/10, 2*time.Second), 15*time.Second)
}

func (n *Nodo) limiteRecibo(t uint64) time.Time { return time.Unix(n.reglas.LimiteRecibo(t), 0) }

// pedirAzar insiste hasta un instante. Sin azar público no hay tareas: nunca se sustituye por otro.
func (n *Nodo) pedirAzar(ctx context.Context, ronda uint64, limite time.Time) ([32]byte, error) {
	n.mu.Lock()
	a, ya := n.azares[ronda]
	n.mu.Unlock()
	if ya {
		return a, nil
	}
	c, fin := n.hasta(ctx, limite)
	defer fin()
	toca := time.Unix(azar.Instante(ronda), 0)
	if !n.dormirHasta(c, toca) {
		return a, c.Err()
	}
	pausa := 500 * time.Millisecond
	for {
		v, err := n.azar.Pedir(c, ronda)
		if err == nil {
			n.mu.Lock()
			if len(n.azares) > 64 {
				for r := range n.azares {
					if r+64*n.rondas() < ronda {
						delete(n.azares, r)
					}
				}
			}
			n.azares[ronda], n.ultimo = v.Azar, v.Azar
			n.mu.Unlock()
			return v.Azar, nil
		}
		if c.Err() != nil {
			return a, errors.Join(errors.New("no ha llegado el azar público a tiempo"), err)
		}
		if n.ahora().Sub(toca) > 5*time.Second {
			n.anotarError("no llega el azar público", err)
			n.mu.Lock()
			n.sinAzar = true
			n.mu.Unlock()
			n.despertar()
		}
		if !n.dormir(c, pausa) {
			return a, c.Err()
		}
		pausa = min(pausa*2, 10*time.Second)
	}
}

// turnos prepara las tareas al empezar cada turno.
func (n *Nodo) turnos(ctx context.Context) {
	for ctx.Err() == nil {
		t := n.turno()
		n.mu.Lock()
		a := n.alta.en(t)
		n.mu.Unlock()
		if a != nil && a.Huecos > 0 && n.cuenta(t) {
			n.empezarTurno(ctx, t, a.Huecos)
		}
		n.dormirHasta(ctx, n.inicioTurno(t+1).Add(30*time.Millisecond))
	}
}

// cuenta dice si el trabajo de un turno sirve: ni antes de que empiece la red ni después de que un ensayo
// llegue a su fecha de fin. En esos turnos no se gasta electricidad para nada.
func (n *Nodo) cuenta(t uint64) bool {
	_, hay := n.epocaDe(t)
	fin := n.c.Red.Contratos.Fin
	return hay && (fin == 0 || n.inicioTurno(t).Unix() < fin)
}

func (n *Nodo) empezarTurno(ctx context.Context, t uint64, huecos int) {
	n.mu.Lock()
	ya := n.tanda != nil && n.tanda.turno == t
	n.mu.Unlock()
	if ya {
		return // si corrigen la hora, el mismo turno puede empezar dos veces
	}
	limite := n.limiteRecibo(t).Add(-n.margenEntrega())
	if f := n.inicioTurno(t + 1); f.Before(limite) {
		limite = f
	}
	w := n.trabajoDe(t)
	var g guardadoTurno
	hay := leerJSON(n.disco.ruta("turno.json"), &g) == nil && g.Turno == t
	if w == nil || hay && g.Firmado || !n.ahora().Before(limite) {
		return
	}
	if !hay || g.Campana != w.SHACampana {
		g = guardadoTurno{}
	}
	az, err := n.pedirAzar(ctx, n.reglas.RondaTareas(t), limite)
	n.mu.Lock()
	n.sinAzar = err != nil
	n.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			n.anotarError("este turno no tengo tareas", err)
		}
		return
	}
	x := &tanda{turno: t, w: w, azar: az, limite: limite}
	for j := range huecos {
		i, e := w.Ejercicio(n.reglas.Liquidador, t, az, n.dir, j)
		// De lo hecho antes de un reinicio sirve lo que va seguido y completo desde la primera tarea.
		if j == len(x.hechas) && j < len(g.Hechas) {
			if h := g.Hechas[j]; h.J == j && h.E == e && len(h.R) == w.Campana.Intentos {
				x.hechas = append(x.hechas, h)
				continue
			}
		}
		x.huecos = append(x.huecos, &hueco{j: j, ej: w.Ejercicios()[i]})
	}
	n.mu.Lock()
	n.tanda = x
	n.mu.Unlock()
	n.despertar()
	n.envios.Add(1)
	go func() { // a su hora se cierra aunque el motor esté en pausa o atendiendo a una persona
		defer n.envios.Done()
		if n.dormirHasta(ctx, limite) {
			n.cerrarTanda(ctx, x)
		}
	}()
}

// MensajesDe da la conversación exacta de un ejercicio. Quien repasa construye la misma.
func MensajesDe(e tipos.Ejercicio) []motor.Mensaje {
	var m []motor.Mensaje
	if e.Sistema != "" {
		m = append(m, motor.Mensaje{Rol: "sistema", Texto: e.Sistema})
	}
	return append(m, motor.Mensaje{Rol: "usuario", Texto: e.Enunciado})
}

// PeticionDe da la petición exacta de un intento. Los exámenes van sin azar (temperatura 0) y las
// tareas nunca llevan la marca pública. az es el azar público de la ronda de tareas de ese turno
// y autor, el ordenador que hace el trabajo (no quien lo repasa).
func PeticionDe(entrada []int32, man tipos.Manifiesto, c tipos.Campana, ejercicio, manifiesto string, turno uint64, az [32]byte, autor common.Address, j, a int) (motor.Peticion, error) {
	s, err := sorteo.SemillaIntento(ejercicio, manifiesto, turno, az, autor, j, a)
	if err != nil {
		return motor.Peticion{}, err
	}
	m := motor.Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: s}
	if c.Tipo == "examen" {
		m.TMil = 0
	}
	return motor.Peticion{Entrada: entrada, MaxFichas: c.MaxFichas, Muestreo: m}, nil
}

// trabajar es el único bucle que usa el motor para la red. Los repasos van antes, dentro de su parte del
// tiempo; todo lo demás es para las tareas.
func (n *Nodo) trabajar(ctx context.Context) {
	fallos := 0
	for n.taller.esperar(ctx) {
		err := n.unTrabajo(ctx)
		switch {
		case err == nil:
			fallos = 0
		case errors.Is(err, errNada):
			n.ponerEspera()
			select {
			case <-ctx.Done():
				return
			case <-n.hay:
			case <-n.rel.Espera(2 * time.Second):
			}
		case errors.Is(err, errCedido), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		default:
			n.anotarError("la IA ha fallado", err)
			if fallos++; fallos >= 5 {
				n.romper(fmt.Errorf("la IA ha fallado %d veces seguidas: %w", fallos, err))
				return
			}
			n.dormir(ctx, time.Duration(fallos)*time.Second)
		}
	}
}

var errNada = errors.New("no hay nada que hacer")

// unTrabajo hace lo siguiente que toca, o devuelve errNada.
func (n *Nodo) unTrabajo(ctx context.Context) error {
	if r := n.siguienteRepaso(); r != nil {
		return n.hacerRepaso(ctx, r)
	}
	if x, h := n.siguienteHueco(ctx); h != nil {
		return n.hacerIntento(ctx, x, h)
	}
	return errNada
}

func (n *Nodo) ponerEspera() {
	_, activas := n.puertas.mejor()
	t := n.turno()
	n.mu.Lock()
	sinAzar, vale, sigue := n.sinAzar, n.alta.vale(t), n.alta.vale(t+1)
	n.mu.Unlock()
	genesis, final := n.c.Red.Contratos.Genesis, n.c.Red.Contratos.Fin
	switch ahora := n.ahora(); {
	case n.taller.ocupadoPorPersonas():
		// Quien contesta ya ha puesto su propio estado.
	case activas == 0:
		n.poner(MSinRed, "No llego a la red. Lo vuelvo a intentar solo.", time.Time{})
	case sinAzar:
		n.poner(MSinAzar, "Falta el sorteo público. Espero a que vuelva.", time.Time{})
	case n.c.SoloContesta:
		n.poner(MSinTrabajo, "Espero preguntas.", time.Time{})
	case final > 0 && ahora.Unix() >= final:
		n.poner(MSinTrabajo, "Este ensayo ya ha terminado. Gracias por ayudar.", time.Time{})
	case ahora.Unix() < genesis:
		n.poner(MTurno, "La red todavía no ha empezado a contar trabajo. Empiezo en cuanto se pueda.", time.Unix(genesis, 0))
	case !vale && !sigue:
		n.poner(MPreparando, "Pido sitio en el próximo turno.", time.Time{})
	default:
		n.poner(MTurno, "Espero el próximo turno.", n.inicioTurno(t+1))
	}
}

// siguienteHueco da la próxima tarea que cabe. Si ya no cabe ninguna, cierra el turno y entrega.
func (n *Nodo) siguienteHueco(ctx context.Context) (*tanda, *hueco) {
	n.mu.Lock()
	x := n.tanda
	if x == nil || x.cerrada {
		n.mu.Unlock()
		return nil, nil
	}
	if queda := x.limite.Sub(n.ahora()); len(x.huecos) > 0 && queda > 0 {
		// La primera tarea del turno se intenta siempre. Si no cabe, la corta la hora y no se pierde nada; en
		// cambio, fiarse de una medida lenta dejaría a este ordenador sin trabajo para siempre, porque la
		// medida solo se corrige trabajando. Las demás se dejan si está claro que no llegan.
		if h := x.huecos[0]; len(x.hechas) == 0 || n.faltaPara(x) <= queda {
			n.mu.Unlock()
			return x, h
		}
	}
	n.mu.Unlock()
	n.cerrarTanda(ctx, x)
	return nil, nil
}

// faltaPara calcula lo que se tardará en terminar la tarea que sigue. Con mu tomado.
func (n *Nodo) faltaPara(x *tanda) time.Duration {
	return n.medida.intentos(x.w.Campana.Intentos - len(x.huecos[0].hechos))
}

func (n *Nodo) hacerIntento(ctx context.Context, x *tanda, h *hueco) error {
	c, fin := n.hasta(ctx, x.limite)
	defer fin()
	camp, man := x.w.Campana, x.w.Manifiesto
	a := len(h.hechos)
	n.poner(MExaminando, "Examino a la IA con ejercicios públicos.", x.limite)
	n.mu.Lock()
	n.estado.Accion = &Accion{Hueco: h.j + 1, Huecos: n.c.Huecos, Intento: a + 1, Intentos: camp.Intentos, MaxFichas: camp.MaxFichas}
	n.mu.Unlock()
	var r motor.Respuesta
	ini := n.rel.Ahora()
	var primera time.Time
	var parado time.Duration
	err := n.taller.trabajo(c, false, func(c context.Context) error {
		var err error
		if h.entrada == nil {
			if h.entrada, err = motor.Entrada(c, n.c.Motor, man, MensajesDe(h.ej)); err != nil {
				return err
			}
		}
		p, err := PeticionDe(h.entrada, man, camp, h.ej.ID, x.w.SHAManifiesto, x.turno, x.azar, n.dir, h.j, a)
		if err != nil {
			return err
		}
		k := 0
		r, err = n.c.Motor.Generar(c, p, func(int32, string) {
			if k++; k == 1 {
				primera = n.rel.Ahora()
			}
			n.mu.Lock()
			if n.estado.Accion != nil {
				n.estado.Accion.Fichas = k
			}
			n.mu.Unlock()
			parado += n.taller.respirar(c)
		})
		return err
	})
	total := n.rel.Ahora().Sub(ini) - parado
	n.contar(func(d *CuentaDelDia) { d.Segundos += int64(total.Seconds() + 0.5) })
	if err != nil {
		if c.Err() != nil && ctx.Err() == nil { // se ha hecho la hora
			n.contar(func(d *CuentaDelDia) { d.Descartadas++ })
			n.mu.Lock()
			if len(x.hechas) == 0 && parado == 0 { // con pausas de por medio no se sabe si va justo
				n.enBlanco++
			}
			n.mu.Unlock()
			return context.DeadlineExceeded
		}
		return err
	}
	if !entregable(r, camp.MaxFichas) {
		return fmt.Errorf("ha dado una respuesta imposible: %d fichas, final «%s», evidencia %d", len(r.Fichas), r.Fin, r.W)
	}
	n.mu.Lock()
	k, entrada := len(r.Fichas), total
	if !primera.IsZero() {
		entrada = primera.Sub(ini)
	}
	n.medida.Entrada = mezclar(n.medida.Entrada, entrada)
	n.medida.Largo = mezclar(n.medida.Largo, float64(k))
	if k > 1 {
		n.medida.Ficha = mezclar(n.medida.Ficha, (total-entrada)/time.Duration(k-1))
	}
	m := n.medida
	h.hechos = append(h.hechos, tipos.Intento{F: noNula(r.Fichas), X: r.Fin, W: r.W})
	completo := len(h.hechos) == camp.Intentos && !x.cerrada
	if completo {
		x.hechas = append(x.hechas, tipos.Tarea{J: h.j, E: h.ej.ID, R: h.hechos})
		x.huecos = x.huecos[1:]
		n.enBlanco = 0
	}
	g := guardadoTurno{Turno: x.turno, Campana: x.w.SHACampana, Hechas: x.hechas}
	n.mu.Unlock()
	n.disco.escribirJSON(n.disco.ruta("medida.json"), m)
	if completo {
		n.guardarTurno(g)
	}
	return nil
}

// entregable dice si una respuesta puede ir en un recibo. También vale la vacía: el modelo no ha querido
// decir nada, y así se cuenta. El motor no da otras: si pasa, está averiado.
func entregable(r motor.Respuesta, maxFichas int) bool {
	n := len(r.Fichas)
	if n > maxFichas || r.W < 0 || r.W > tipos.MaxEvidencia(n) {
		return false
	}
	return r.Fin == "eog" || r.Fin == "bucle" && n > 0 || r.Fin == "largo" && n == maxFichas
}

func (n *Nodo) guardarTurno(g guardadoTurno) {
	n.turnoMu.Lock()
	defer n.turnoMu.Unlock()
	var v guardadoTurno
	if leerJSON(n.disco.ruta("turno.json"), &v) == nil && v.Turno == g.Turno && v.Firmado && !g.Firmado {
		return // ya se firmó: no se vuelve atrás
	}
	if err := n.disco.escribirJSON(n.disco.ruta("turno.json"), g); err != nil {
		n.anotarError("no puedo guardar lo hecho en este turno", err)
	}
}

// cerrarTanda firma y entrega lo terminado. Lo que está a medias no se entrega.
func (n *Nodo) cerrarTanda(ctx context.Context, x *tanda) {
	n.mu.Lock()
	if x == nil || x.cerrada {
		n.mu.Unlock()
		return
	}
	x.cerrada = true
	hechas := x.hechas
	n.mu.Unlock()
	if len(hechas) == 0 {
		return
	}
	i := n.c.Motor.Info()
	r := tipos.Recibo{V: 1, Red: n.red, Nodo: n.yo, Turno: x.turno, Manifiesto: x.w.SHAManifiesto, Campana: x.w.SHACampana, Motor: i.Motor, Clase: i.Clase, Tareas: hechas}
	s, err := sobre.Cerrar(n.c.Clave, tipos.TRecibo, r)
	if err != nil {
		n.anotarError("no he podido firmar las tareas", err)
		return
	}
	p := n.nuevaPrueba(s, x.turno, n.limiteRecibo(x.turno))
	// Primero al disco: tras un corte se reenvía este mismo recibo y no se firma otro.
	if err := n.disco.guardarPrueba(p); err != nil {
		n.anotarError("no puedo guardar las tareas en el disco", err)
		n.romper(errors.Join(errDisco, err))
		return
	}
	n.guardarTurno(guardadoTurno{Turno: x.turno, Campana: x.w.SHACampana, Hechas: hechas, Firmado: true})
	n.enviar(ctx, p, func(c *CuentaDelDia) {
		c.Tareas += int64(len(hechas))
		for _, t := range hechas {
			for _, y := range t.R {
				c.Fichas += int64(len(y.F))
			}
		}
	})
}

func (n *Nodo) nuevaPrueba(s tipos.Sobre, turno uint64, limite time.Time) *prueba {
	p := &prueba{Sobre: s, Turno: turno, Limite: limite.UnixMilli()}
	if e, hay := n.epocaDe(turno); hay {
		p.Epoca, p.Cierre = e, n.reglas.CierreEntrega(e)*1000
	}
	return p
}

// enviar entrega en segundo plano y suma a la cuenta del día solo lo que los puestos han aceptado.
func (n *Nodo) enviar(ctx context.Context, p *prueba, sumar func(*CuentaDelDia)) {
	n.envios.Add(1)
	go func() {
		defer n.envios.Done()
		if n.mandar(n.contextoEnvio(ctx), p) {
			n.contar(sumar)
		}
	}()
}

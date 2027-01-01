package nodo

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
)

// plazoDespedida: al parar, lo ya terminado tiene este tiempo para llegar a los puestos.
const plazoDespedida = 6 * time.Second

// Correr trabaja hasta que se cancele el contexto. Los problemas de red se reintentan solos; solo
// devuelve un error si este ordenador no puede ayudar: motor averiado, disco lleno o modelo distinto.
func (n *Nodo) Correr(ctx context.Context) error {
	ctx, romper := context.WithCancelCause(ctx)
	defer romper(nil)
	n.mu.Lock()
	if n.romperF != nil {
		n.mu.Unlock()
		return errors.New("este nodo ya está en marcha")
	}
	n.romperF = romper
	envios, finEnvios := context.WithCancel(context.WithoutCancel(ctx))
	n.ctxEnvios = envios
	n.mu.Unlock()
	defer finEnvios()

	n.poner(MPreparando, "Busco una puerta de entrada a la red.", time.Time{})
	go n.puertas.cuidar(ctx)
	if n.silMio {
		go n.sil.Correr(ctx)
	}
	n.leerAlta()
	if err := n.preparar(ctx); err != nil {
		if ctx.Err() != nil {
			return n.causa(ctx)
		}
		return err
	}
	if n.c.Contesta {
		n.envios.Add(1)
		go func() { defer n.envios.Done(); n.resp.correr(ctx) }()
	}
	if n.c.SoloContesta {
		if n.c.Cuenta != "" {
			go n.mantenerAlta(ctx)
		}
		go n.vigilarModelo(ctx)
		n.trabajar(ctx) // solo mantiene el estado al día
		<-ctx.Done()
	} else {
		if n.c.Motor == nil {
			n.poner(MSinTrabajo, n.c.SinIA, time.Time{})
		} else if err := n.medir(ctx); err != nil && ctx.Err() == nil {
			return fmt.Errorf("la IA no responde bien en este ordenador: %w", err)
		}
		if !n.esperarHora(ctx) { // desde aquí todo depende de la hora: altas, turnos, plazos y qué pruebas sobran
			n.despedirse(false)
			return n.causa(ctx)
		}
		n.podarPruebas()
		go n.repasarPendientes(ctx)
		go n.reentregar(ctx)
		go n.guardarLoDeTodos(ctx)
		go n.vigilarModelo(ctx)
		if n.c.Motor == nil {
			if err := n.darseDeAlta(ctx, 0, time.Time{}); err != nil && ctx.Err() == nil {
				n.anotarError("no puedo darme de baja", err)
			}
		} else {
			go n.mantenerAlta(ctx)
			go n.turnos(ctx)
			go n.buscarRepasos(ctx)
			n.trabajar(ctx)
		}
		<-ctx.Done()
	}
	n.despedirse(errors.Is(n.causa(ctx), ErrOtroModelo) || errors.Is(context.Cause(ctx), versiones.ErrSeActualiza))
	return n.causa(ctx)
}

func (n *Nodo) causa(ctx context.Context) error {
	if c := context.Cause(ctx); c != nil && !errors.Is(c, context.Canceled) && !errors.Is(c, context.DeadlineExceeded) {
		return c
	}
	return nil
}

// romper para el nodo por una avería que no se arregla sola.
func (n *Nodo) romper(err error) {
	n.mu.Lock()
	f := n.romperF
	n.estado.UltimoError = err.Error()
	n.mu.Unlock()
	if f != nil {
		f(err)
	}
}

func (n *Nodo) contextoEnvio(ctx context.Context) context.Context {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctxEnvios != nil {
		return n.ctxEnvios
	}
	return ctx
}

// despedirse entrega lo terminado y se da de baja, sin tardar más de unos segundos.
func (n *Nodo) despedirse(vuelve bool) {
	n.mu.Lock()
	x, a, ctx := n.tanda, n.alta, n.ctxEnvios
	n.mu.Unlock()
	c, fin := context.WithTimeout(ctx, plazoDespedida)
	defer fin()
	if x != nil && n.ahora().Before(n.limiteRecibo(x.turno)) {
		n.cerrarTanda(c, x)
	}
	// Si solo cambia el modelo o la versión del programa, no hay baja: enseguida sigue otro nodo con la misma alta. Con ella se perdería entero el turno siguiente, para el que ya no se puede firmar otra; y si se actualizan muchos a la vez,
	// lo que se acaba de hacer no lo comprobaría casi nadie.
	if !n.c.SoloContesta && a != nil && n.puertas.sabeHora() && !vuelve {
		n.envios.Add(1)
		go func() {
			defer n.envios.Done()
			if err := n.darseDeAlta(c, 0, n.ahora().Add(plazoDespedida/2)); err != nil {
				n.reg.Info("no ha dado tiempo a darse de baja", "error", err)
			}
		}()
	}
	hecho := make(chan struct{})
	go func() { n.envios.Wait(); close(hecho) }()
	select {
	case <-hecho:
	case <-c.Done():
	}
}

var errDistinto = errors.New("el modelo de este ordenador no es el que usa la red; hay que actualizar el programa o volver a bajar la IA")

// esLaMia dice si la IA abierta es la de un manifiesto.
func (n *Nodo) esLaMia(m tipos.Manifiesto) bool {
	if n.c.Motor == nil {
		return false
	}
	i, parche := n.c.Motor.Info(), ""
	if m.Parche != nil {
		parche = m.Parche.Sha256
	}
	return strings.EqualFold(i.Modelo, m.Modelo.Sha256) && strings.EqualFold(i.Parche, parche)
}

// modeloDe da el sha256 del manifiesto que se usa en un turno.
func (n *Nodo) modeloDe(t uint64) string {
	if n.c.Vigencias == nil {
		return strings.ToLower(n.c.Red.Manifiesto)
	}
	v, _ := n.c.Vigencias.Lista().LaDe(t)
	return v.Trabajos[0].Manifiesto
}

// trabajoDe da lo que hace este ordenador en un turno, o nil si no puede. Si la red hace varios trabajos a la vez, cada ordenador hace
// uno en cada turno y se van cambiando.
func (n *Nodo) trabajoDe(t uint64) *libro.Trabajo {
	l := n.reglas.Vigencia(t).Trabajos
	if len(l) == 0 || n.c.Motor == nil {
		return nil
	}
	if w := l[(t+uint64(n.dir[len(n.dir)-1]))%uint64(len(l))]; n.esLaMia(w.Manifiesto) {
		return w
	}
	return nil
}

// vigilarModelo para este nodo cuando la red pasa a otro modelo. Antes se termina lo que solo se puede hacer con el de ahora: los
// repasos del último turno, que tienen como siempre un cuarto del siguiente, y las respuestas a medias.
func (n *Nodo) vigilarModelo(ctx context.Context) {
	if n.c.Vigencias == nil {
		return
	}
	var desde uint64
	if n.reglas != nil {
		desde = n.reglas.Vigencia(n.turno()).Desde
	}
	for ctx.Err() == nil {
		t := n.turno()
		otro := false
		switch {
		case n.c.SoloContesta && n.c.Con != "":
			otro = n.c.Basta()
		case n.c.SoloContesta:
			otro = n.modeloDe(t) != n.abierto
		case n.c.Motor == nil:
			otro = n.reglas.Vigencia(t).Desde != desde
		default:
			otro = n.trabajoDe(t) == nil
		}
		if otro {
			if n.c.Motor != nil && !n.c.SoloContesta && t > 0 && n.trabajoDe(t-1) != nil {
				n.reg.Info("la red cambia de modelo: termino los repasos que quedan del de antes")
				n.dormirHasta(ctx, time.Unix(azar.Instante(n.reglas.RondaRepaso(t-1)), 0).Add(n.duracionTurno()/parteRepasos))
			}
			n.resp.terminar(ctx)
			n.c.Vigencias.PonerHora(n.puertas.desfase())
			if n.c.Relevo != nil {
				n.c.Relevo(ctx)
			}
			n.romper(ErrOtroModelo)
			return
		}
		n.dormirHasta(ctx, n.inicioTurno(t+1).Add(30*time.Millisecond))
	}
}

// preparar consigue los ficheros de la red y comprueba que la IA abierta es una de las suyas.
func (n *Nodo) preparar(ctx context.Context) error {
	if n.c.SoloContesta {
		sha := cmp.Or(strings.ToLower(n.c.Con), n.modeloDe(n.turno()))
		b, err := n.fichero(ctx, sha, "el manifiesto del modelo")
		if err != nil {
			return err
		}
		var m tipos.Manifiesto
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("el manifiesto del modelo no se entiende: %w", err)
		}
		if !n.esLaMia(m) {
			return errDistinto
		}
		n.mu.Lock()
		n.abierto, n.man = sha, m
		n.mu.Unlock()
		return nil
	}
	man, err := n.fichero(ctx, n.c.Red.Manifiesto, "el manifiesto del modelo")
	if err != nil {
		return err
	}
	camp, err := n.fichero(ctx, n.c.Red.Campana, "la campaña")
	if err != nil {
		return err
	}
	var c tipos.Campana
	if err := json.Unmarshal(camp, &c); err != nil {
		return fmt.Errorf("la campaña no se entiende: %w", err)
	}
	banco, err := n.fichero(ctx, c.Banco, "el banco de ejercicios")
	if err != nil {
		return err
	}
	reglas, _, err := libro.Cargar(n.c.Red, camp, man, banco)
	if err != nil {
		return err
	}
	if n.c.Vigencias != nil {
		n.c.Vigencias.Seguir(reglas)
	}
	n.mu.Lock()
	n.reglas = reglas
	for _, v := range reglas.Vigencias() {
		for _, w := range v.Trabajos {
			if n.esLaMia(w.Manifiesto) {
				n.abierto, n.man, n.mio = strings.ToLower(w.SHAManifiesto), w.Manifiesto, w
			}
		}
	}
	mio := n.mio
	n.mu.Unlock()
	if mio == nil && n.c.Motor != nil {
		return errDistinto
	}
	n.sil.AlCambiar(reglas.PonerSillas)
	return nil
}

// fichero busca en el disco y después en las puertas. Solo vale si su resumen es el pedido.
func (n *Nodo) fichero(ctx context.Context, sha, que string) ([]byte, error) {
	sha = strings.ToLower(sha)
	if !enlace.EsID(sha) {
		return nil, fmt.Errorf("la red no dice cuál es %s", que)
	}
	if b, ok := n.disco.fichero(sha); ok {
		return b, nil
	}
	for pausa := 500 * time.Millisecond; ; pausa = min(pausa*2, 30*time.Second) {
		for _, u := range n.puertas.todas() {
			c, fin := context.WithTimeout(ctx, 5*time.Minute)
			var b []byte
			_, err := enlace.Pedir(c, n.http, http.MethodGet, u+"/v1/ficheros/"+sha, nil, &b, 256<<20)
			fin()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				n.anotarError("no puedo bajar "+que, err)
				continue
			}
			if sobre.ID(b) != sha {
				n.anotarError("no puedo bajar "+que, errors.New("una puerta ha dado un fichero que no es"))
				continue
			}
			if err := n.disco.guardarFichero(sha, b); err != nil {
				return nil, errors.Join(errDisco, err)
			}
			return b, nil
		}
		n.poner(MSinRed, "No llego a la red. Lo vuelvo a intentar solo.", time.Time{})
		if !n.dormir(ctx, pausa) {
			return nil, ctx.Err()
		}
	}
}

// medir mira lo rápido que va este ordenador antes de comprometerse a nada.
func (n *Nodo) medir(ctx context.Context) error {
	i := n.c.Motor.Info()
	var m medida
	if leerJSON(n.disco.ruta("medida.json"), &m) == nil && m.Modelo == i.Modelo && m.Clase == i.Clase && m.Ficha > 0 {
		n.mu.Lock()
		n.medida = m
		n.mu.Unlock()
		return nil
	}
	n.poner(MPreparando, "Mido lo rápido que va este ordenador.", time.Time{})
	for {
		if !n.taller.esperar(ctx) {
			return ctx.Err()
		}
		var ini, primera, ultima time.Time
		k := 0
		var parado time.Duration
		err := n.taller.trabajo(ctx, false, func(c context.Context) error {
			e, err := motor.Entrada(c, n.c.Motor, n.man, MensajesDe(n.mio.Ejercicios()[0]))
			if err != nil {
				return err
			}
			ini = n.rel.Ahora()
			_, err = n.c.Motor.Generar(c, motor.Peticion{Entrada: e, MaxFichas: 24, Muestreo: motor.Muestreo{TMil: n.man.Muestreo.TMil, MinPMil: n.man.Muestreo.MinPMil, K: n.man.Muestreo.K, Semilla: 1}}, func(int32, string) {
				ultima = n.rel.Ahora()
				if k++; k == 1 {
					primera = ultima
				}
				parado += n.taller.respirar(c)
			})
			return err
		})
		if errors.Is(err, errCedido) {
			continue
		}
		if err != nil {
			return err
		}
		m = medida{Modelo: i.Modelo, Clase: i.Clase, Largo: float64(n.mio.Campana.MaxFichas) * 0.75, Entrada: time.Second, Ficha: 200 * time.Millisecond}
		if k > 1 {
			m.Entrada, m.Ficha = primera.Sub(ini), max((ultima.Sub(primera)-parado)/time.Duration(k-1), time.Microsecond)
		}
		n.mu.Lock()
		n.medida = m
		n.mu.Unlock()
		n.disco.escribirJSON(n.disco.ruta("medida.json"), m)
		return nil
	}
}

// HuecosRecomendados propone cuántas tareas por turno caben en este ordenador trabajando, como mucho,
// dos tercios del tiempo. Devuelve 0 si no llega ni a una.
func HuecosRecomendados(fichasPorSegundoMil int64, c tipos.Campana, rondasTurno uint64) int {
	porTurno := fichasPorSegundoMil * int64(rondasTurno) * 3 * 2 / 3 / 1000
	porTarea := int64(c.Intentos) * int64(c.MaxFichas) * 3 / 4
	if porTarea <= 0 {
		return 0
	}
	return int(min(porTurno/porTarea, tipos.MaxHuecos))
}

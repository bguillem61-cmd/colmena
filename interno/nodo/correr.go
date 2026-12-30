package nodo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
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
		n.trabajar(ctx) // solo mantiene el estado al día
		<-ctx.Done()
	} else {
		if err := n.medir(ctx); err != nil && ctx.Err() == nil {
			return fmt.Errorf("la IA no responde bien en este ordenador: %w", err)
		}
		if !n.esperarHora(ctx) { // desde aquí todo depende de la hora: altas, turnos, plazos y qué pruebas sobran
			n.despedirse()
			return n.causa(ctx)
		}
		n.podarPruebas()
		go n.repasarPendientes(ctx)
		go n.reentregar(ctx)
		go n.guardarLoDeTodos(ctx)
		go n.mantenerAlta(ctx)
		go n.turnos(ctx)
		go n.buscarRepasos(ctx)
		n.trabajar(ctx)
		<-ctx.Done()
	}
	n.despedirse()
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
func (n *Nodo) despedirse() {
	n.mu.Lock()
	x, a, ctx := n.tanda, n.alta, n.ctxEnvios
	n.mu.Unlock()
	c, fin := context.WithTimeout(ctx, plazoDespedida)
	defer fin()
	if x != nil && n.ahora().Before(n.limiteRecibo(x.turno)) {
		n.cerrarTanda(c, x)
	}
	if !n.c.SoloContesta && a != nil && n.puertas.sabeHora() {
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

// preparar consigue el manifiesto, la campaña y el banco, y comprueba que el modelo es el acordado.
func (n *Nodo) preparar(ctx context.Context) error {
	man, err := n.fichero(ctx, n.c.Red.Manifiesto, "el manifiesto del modelo")
	if err != nil {
		return err
	}
	var m tipos.Manifiesto
	if err := json.Unmarshal(man, &m); err != nil {
		return fmt.Errorf("el manifiesto del modelo no se entiende: %w", err)
	}
	i := n.c.Motor.Info()
	parche := ""
	if m.Parche != nil {
		parche = m.Parche.Sha256
	}
	if !strings.EqualFold(i.Modelo, m.Modelo.Sha256) || !strings.EqualFold(i.Parche, parche) {
		return errors.New("el modelo de este ordenador no es el que usa la red; hay que actualizar el programa o volver a bajar la IA")
	}
	n.mu.Lock()
	n.man = m
	n.mu.Unlock()
	if n.c.SoloContesta {
		return nil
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
	reglas, ejer, err := libro.Cargar(n.c.Red, camp, man, banco)
	if err != nil {
		return err
	}
	n.mu.Lock()
	n.reglas, n.ejer = reglas, ejer
	n.mu.Unlock()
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
			e, err := motor.Entrada(c, n.c.Motor, n.man, MensajesDe(n.ejer[0]))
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
		m = medida{Modelo: i.Modelo, Clase: i.Clase, Largo: float64(n.reglas.Campana.MaxFichas) * 0.75, Entrada: time.Second, Ficha: 200 * time.Millisecond}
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

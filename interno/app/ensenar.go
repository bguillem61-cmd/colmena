package app

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
)

// Enseñar a la IA de la red con la tarjeta gráfica de este ordenador (interno/ensenar). La tarjeta no se comparte: mientras se enseña, este
// ordenador no ayuda de otra forma y su IA de contestar está cerrada.

// Ensenante es quien enseña, con la cartera que hubiera al hacerlo.
type Ensenante interface {
	Correr(ctx context.Context) error // hasta que se cancele o haya algo que no se arregla insistiendo
	Estado() ensenar.Estado
	Oir(func(ensenar.Estado))
	Pausar()
	Seguir()
}

// Ensenanza es lo que pone quien monta el programa. Sin ella, la página no habla de enseñar.
type Ensenanza struct {
	Puede  func() ensenar.Respuesta // si este ordenador puede y, si no, por qué. Puede tardar un segundo
	Bajado func() int64             // bytes que ocupa lo que se ha bajado
	Nuevo  func(antes func(context.Context) error) (Ensenante, error)
	Borrar func() (int64, error)

	// Se puede enseñar a la IA de la red o a una aspirante (interno/aspirantes). Lo de arriba es de la elegida: si no se elige, la de la red. Pueden faltar los tres.
	Cuales   func() []Ensenable                                                       // la primera, la de la red. Puede tardar unos segundos
	Elige    func(id string) error                                                    // vacío: la de la red
	Presenta func(ctx context.Context, fichero []byte) (id, nombre string, err error) // da a conocer una aspirante, con la cartera de aquí
}

// Ensenable es una IA a la que se puede enseñar.
type Ensenable struct {
	Ajena  bool            `json:"ajena"` // no viene con el programa: la presentó alguien, y su nombre lo ha escrito él
	ID     string          `json:"id"`    // vacío: la de la red, sea la que sea en cada momento
	Nombre string          `json:"nombre"`
	Bytes  int64           `json:"bytes"` // lo que ocupa
	Pide   aspirantes.Pide `json:"pide"`
	ensenar.Respuesta
}

type ensenando struct {
	x     Ensenante
	parar context.CancelFunc
	fin   chan struct{}
}

// EstadoEnsenar va en «ensenar» de /local/estado.
type EstadoEnsenar struct {
	ensenar.Respuesta
	Encendido     bool    `json:"encendido"` // pulsó «Enseñar» y no «Parar»
	Pausado       bool    `json:"pausado"`
	AvisoAceptado *string `json:"aviso_aceptado"`
	Bajado        int64   `json:"bajado"`
	ensenar.Estado
	A      string      `json:"a"`      // a cuál se ha elegido enseñar; vacío: a la de la red
	Cuales []Ensenable `json:"cuales"` // entre las que se puede elegir
}

var (
	errEnsenando = errors.New("este ordenador está enseñando a la IA y su tarjeta no se comparte. Para primero")
	errNoEnsena  = errors.New("este programa no puede enseñar")
)

// cadaPuede es cada cuánto se vuelve a mirar si este ordenador puede enseñar: se puede poner otra tarjeta, o llenar el disco.
const cadaPuede = 5 * time.Minute

// mirarEnsenar pone al día lo que tarda en saberse. Corre por detrás mientras el programa está abierto.
func (a *App) mirarEnsenar(ctx context.Context) {
	if a.cfg.Ensenar == nil {
		return
	}
	for {
		a.mirarSiPuede()
		if f := a.cfg.Ensenar.Cuales; f != nil {
			l := f()
			a.mu.Lock()
			a.cualesEns = l
			a.mu.Unlock()
		}
		select {
		case <-time.After(cadaPuede):
		case <-a.puedeYa:
		case <-ctx.Done():
			return
		}
	}
}

func (a *App) mirarSiPuede() {
	r, n := a.cfg.Ensenar.Puede(), a.cfg.Ensenar.Bajado()
	a.mu.Lock()
	a.puedeEns, a.bajadoEns = &r, n
	if a.ens != nil && !a.arrancaIA { // el modelo es el mismo: lo que ha bajado para enseñar ya no hay que bajarlo para contestar
		a.listo = a.cfg.IA.Listo()
		a.verFaltan()
	}
	a.mu.Unlock()
}

// estadoEnsenar se llama con mu tomado. nil = no se sabe todavía, o este programa no enseña.
func (a *App) estadoEnsenar() *EstadoEnsenar {
	if a.cfg.Ensenar == nil || a.puedeEns == nil || a.cartera == nil {
		return nil
	}
	e := &EstadoEnsenar{Respuesta: *a.puedeEns, Encendido: a.g.Ensenando, Pausado: a.g.EnsenarPausado, AvisoAceptado: a.g.EnsenarAviso, Bajado: a.bajadoEns, A: a.g.EnsenarA, Cuales: a.cualesEns}
	if a.ens != nil {
		e.Estado = a.ens.x.Estado()
	} else {
		e.Estado = ensenar.Estado{Fase: ensenar.Parado, Error: a.falloEns}
		if a.falloEns != "" {
			e.Fase = ensenar.ConFallo
		}
	}
	return e
}

// Ensena empieza a enseñar. acepta es la versión del aviso aceptado (la primera vez).
func (a *App) Ensena(acepta string) error {
	if a.cfg.Ensenar == nil || a.miCartera() == nil {
		return errNoEnsena
	}
	if acepta != "" && !reAviso.MatchString(acepta) {
		return errors.New("versión del aviso no válida")
	}
	a.mirarSiPuede()
	a.mu.Lock()
	if a.ens != nil && !a.g.Ensenando {
		a.mu.Unlock()
		return &Averia{Motivo: "parando", Detalle: "Todavía estoy entregando lo de antes. Espera un momento y vuelve a pulsar."}
	}
	if r := a.puedeEns; !r.Puede {
		a.mu.Unlock()
		return &Averia{Motivo: "no_puede", Detalle: r.Motivo}
	}
	if acepta == "" && a.g.EnsenarAviso == nil {
		a.mu.Unlock()
		return errSinAviso
	}
	a.falloEns = ""
	err := a.guardar(func(g *guardado) {
		g.Ensenando, g.EnsenarPausado = true, false
		if acepta != "" {
			g.EnsenarAviso = &acepta
		}
	})
	ayudaba := a.g.Encendido
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if ayudaba {
		if err := a.Parar(); err != nil {
			return err
		}
	}
	return a.encenderEnsenar()
}

// EligeEnsenar cambia a qué IA se enseña. Mientras se enseña no: primero hay que entregar lo hecho.
func (a *App) EligeEnsenar(id string) error {
	if a.cfg.Ensenar == nil || a.cfg.Ensenar.Elige == nil {
		return errNoEnsena
	}
	a.mu.Lock()
	ocupado := a.ens != nil
	a.mu.Unlock()
	if ocupado {
		return errEnsenando
	}
	if err := a.cfg.Ensenar.Elige(id); err != nil {
		return err
	}
	a.mu.Lock()
	a.falloEns = ""
	err := a.guardar(func(g *guardado) { g.EnsenarA = id })
	a.mu.Unlock()
	a.mirarSiPuede()
	return err
}

func (a *App) encenderEnsenar() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.g.Ensenando || a.ens != nil {
		return nil
	}
	x, err := a.cfg.Ensenar.Nuevo(a.dejarTarjeta)
	if err != nil {
		return err
	}
	var fase atomic.Value
	x.Oir(func(e ensenar.Estado) {
		bajando := e.Fase == ensenar.Bajando || e.Fase == ensenar.Comprobando
		if antes := fase.Swap(bajando); antes == true && !bajando {
			select {
			case a.puedeYa <- struct{}{}: // que se vuelva a mirar lo que hay en el disco
			default:
			}
		}
		// La tarjeta queda libre en cuanto no hay carrera en marcha, salvo mientras se busca una con todo ya preparado.
		if e.Carrera == nil && e.Fase != ensenar.Buscando {
			a.tarjetaEns.Store(false)
		}
	})
	if a.g.EnsenarPausado {
		x.Pausar()
	}
	c, parar := context.WithCancel(a.ctx)
	n := &ensenando{x: x, parar: parar, fin: make(chan struct{})}
	a.ens = n
	go func() {
		defer close(n.fin)
		err := x.Correr(c)
		parar()
		a.tarjetaEns.Store(false)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.ens = nil
		if err != nil && !errors.Is(err, context.Canceled) {
			a.falloEns = mayuscula(err.Error())
			var v *ensenar.Averia
			if errors.As(err, &v) {
				a.falloEns = v.Texto
			}
			a.cfg.Registro.Printf("se deja de enseñar: %v", err)
			_ = a.guardar(func(g *guardado) { g.Ensenando = false }) // insistir no lo arregla: que lo vuelva a pulsar la persona
		}
	}()
	return nil
}

// dejarTarjeta cierra la IA de contestar para que quien enseña tenga la tarjeta entera. Deja acabar la charla que haya, un rato.
func (a *App) dejarTarjeta(ctx context.Context) error {
	a.tarjetaEns.Store(true) // desde ahora no se abre
	for fin := time.Now().Add(2 * time.Minute); time.Now().Before(fin); {
		a.mu.Lock()
		usos := a.usosIA
		a.mu.Unlock()
		if usos == 0 {
			break
		}
		if err := esperarUnPoco(ctx); err != nil {
			return err
		}
	}
	a.cerrarIA()
	return nil
}

// NoEnsenes para, entrega lo hecho y espera a que no quede nada vivo.
func (a *App) NoEnsenes() error {
	a.mu.Lock()
	err := a.guardar(func(g *guardado) { g.Ensenando, g.EnsenarPausado = false, false })
	a.falloEns = ""
	a.mu.Unlock()
	a.apagarEnsenar()
	return err
}

// apagarEnsenar sin olvidar que se estaba enseñando: al volver a abrir el programa, sigue.
func (a *App) apagarEnsenar() {
	a.mu.Lock()
	n := a.ens
	a.mu.Unlock()
	if n != nil {
		n.parar()
		<-n.fin
	}
}

// PausaEnsenar suelta la tarjeta y se queda como está hasta que la persona diga que siga.
func (a *App) PausaEnsenar(si bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ens == nil {
		return errors.New("ahora no se está enseñando")
	}
	if err := a.guardar(func(g *guardado) { g.EnsenarPausado = si }); err != nil {
		return err
	}
	if si {
		a.ens.x.Pausar()
	} else {
		a.ens.x.Seguir()
	}
	return nil
}

func (a *App) borrarEnsenar() (int64, error) {
	a.mu.Lock()
	ocupado := a.ens != nil
	a.mu.Unlock()
	if a.cfg.Ensenar == nil || ocupado {
		return 0, errEnsenando
	}
	n, err := a.cfg.Ensenar.Borrar()
	a.mirarSiPuede()
	return n, err
}

// --- Rutas ---

func (s *servidor) rutasEnsenar(m *http.ServeMux) {
	m.HandleFunc("POST /local/ensenar/empezar", func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Acepta string `json:"acepta"`
		}
		if !leerCuerpo(w, r, &c) {
			return
		}
		err := s.a.Ensena(c.Acepta)
		var v *Averia
		switch {
		case errors.Is(err, errNoEnsena):
			fallo(w, http.StatusNotImplemented, "no_disponible", mayuscula(err.Error()))
		case errors.Is(err, errSinAviso):
			fallo(w, http.StatusConflict, "aviso", "Antes de empezar hay que leer y aceptar el aviso.")
		case errors.As(err, &v):
			fallo(w, http.StatusConflict, v.Motivo, v.Detalle)
		default:
			hecho(w, err)
		}
	})
	// Parar puede tardar minuto y medio, lo que tarde en entregar: se contesta ya, y la página ve cómo va en el estado.
	m.HandleFunc("POST /local/ensenar/parar", func(w http.ResponseWriter, _ *http.Request) {
		listo := make(chan error, 1)
		go func() { listo <- s.a.NoEnsenes() }()
		select {
		case err := <-listo:
			hecho(w, err)
		case <-time.After(time.Second):
			hecho(w, nil)
		}
	})
	m.HandleFunc("POST /local/ensenar/pausar", func(w http.ResponseWriter, _ *http.Request) { hecho(w, s.a.PausaEnsenar(true)) })
	m.HandleFunc("POST /local/ensenar/seguir", func(w http.ResponseWriter, _ *http.Request) { hecho(w, s.a.PausaEnsenar(false)) })
	m.HandleFunc("POST /local/ensenar/elegir", func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			A string `json:"a"`
		}
		if !leerCuerpo(w, r, &c) {
			return
		}
		switch err := s.a.EligeEnsenar(c.A); {
		case errors.Is(err, errEnsenando):
			fallo(w, http.StatusConflict, "ensenando", mayuscula(err.Error()))
		case errors.Is(err, errNoEnsena):
			fallo(w, http.StatusNotImplemented, "no_disponible", mayuscula(err.Error()))
		default:
			hecho(w, err)
		}
	})
	m.HandleFunc("POST /local/aspirantes/presentar", func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Fichero string `json:"fichero"`
		}
		if !leerCuerpo(w, r, &c) {
			return
		}
		e := s.a.cfg.Ensenar
		if e == nil || e.Presenta == nil || s.a.miCartera() == nil {
			fallo(w, http.StatusNotImplemented, "no_disponible", mayuscula(errNoEnsena.Error()))
			return
		}
		id, nombre, err := e.Presenta(r.Context(), []byte(c.Fichero))
		if err != nil {
			fallo(w, http.StatusBadRequest, "aspirante", mayuscula(err.Error()))
			return
		}
		select {
		case s.a.puedeYa <- struct{}{}: // que salga ya entre las que se pueden elegir
		default:
		}
		responder(w, http.StatusOK, map[string]string{"id": id, "nombre": nombre})
	})
	m.HandleFunc("POST /local/ensenar/borrar", func(w http.ResponseWriter, _ *http.Request) {
		n, err := s.a.borrarEnsenar()
		if errors.Is(err, errEnsenando) {
			fallo(w, http.StatusConflict, "ensenando", mayuscula(err.Error()))
			return
		}
		if err != nil {
			fallo(w, http.StatusInternalServerError, "fallo", mayuscula(err.Error()))
			return
		}
		responder(w, http.StatusOK, map[string]int64{"libres": n})
	})
}

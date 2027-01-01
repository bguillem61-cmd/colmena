package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/cerrojo"
	"colmena/interno/contestadores"
	"colmena/interno/ensenar"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/tipos"
)

// --- Lo que ponen las demás piezas. Una que falte (nil) no se anuncia a la página. ---

// Preparacion baja y abre la IA.
type Preparacion interface {
	// Manifiesto del modelo y sus bytes exactos. No usa la red si ya se conoce.
	Manifiesto(ctx context.Context) (tipos.Manifiesto, []byte, error)
	// Listo: el motor y el modelo ya están en este ordenador.
	Listo() bool
	// Bajar deja en el disco lo que falte. avance recibe "bajando" o "comprobando".
	Bajar(ctx context.Context, avance func(motivo string, hechos, total int64)) error
	// Abrir arranca el motor con el modelo.
	Abrir(ctx context.Context) (motor.Motor, error)
	// Cambiar pasa a la IA de otro manifiesto. La que estuviera abierta la cierra quien la abrió.
	Cambiar(manifiesto string)
}

// ErrOtroModelo lo devuelve Correr cuando la red pasa a usar otra IA: hay que abrirla y seguir con otro Nodo.
var ErrOtroModelo = errors.New("la red usa ya otra IA")

// Cartera de esta persona. La clave privada no sale de ella.
type Cartera interface {
	Cuenta() string // dirección pública donde llegan las monedas, en minúsculas
	Nodo() string   // dirección pública de este ordenador
	Palabras() ([]string, error)
	CodigoCopia() string // público: para quién cierran los servidores la copia de las llaves de los puestos
}

// EstadoNodo es lo que el trabajador de la red cuenta de sí mismo.
type EstadoNodo struct {
	Motivo    string // examinando, revisando, turno, sin_trabajo, sin_red, sin_azar
	Detalle   string
	SigueEn   *int // segundos
	Conectado bool
	Puerta    string
	Turno     *uint64
	Hoy       EstadoHoy
	Aviso     string // p. ej. el reloj va mal
}

// Nodo es el trabajador de la red.
type Nodo interface {
	Correr(ctx context.Context) error
	Estado() EstadoNodo
	Pausar(motivo string)
	Seguir()
}

// Dinero es lo que se lee de la red y de la cadena sobre las monedas de esta persona.
type Dinero struct {
	Pendientes    *string
	Saldo         *string
	Credito       *string // recargado y sin gastar
	ProximoPagoMs *int64
	Pagos         []Pago
}

// ResultadoMarca del detector público (web/API_LOCAL.md, apartado 9).
type ResultadoMarca struct {
	Fichas          int    `json:"fichas"`
	PMilMillonesima int64  `json:"p_mil_millonesimas"`
	Resultado       string `json:"resultado"` // lleva_marca, no_sabemos
}

type ResultadoCuentas struct {
	Epoca    uint32 `json:"epoca"`
	Coincide bool   `json:"coincide"`
	Recibos  int    `json:"recibos"`
	Cuentas  int    `json:"cuentas"`
	Detalle  string `json:"detalle"`
}

// Config del programa de escritorio.
type Config struct {
	Dir     string // carpeta de datos
	Version string
	Puerto  int   // 0 = PuertoNormal o el siguiente libre
	Web     fs.FS // contenido de web/dist
	Clase   string
	Oculto  bool // no abrir el navegador al empezar
	Mudo    bool // ni navegador ni icono: pruebas y servidores
	Esperar bool // esperar a que se cierre el programa anterior (tras actualizar)

	Argumentos []string // opciones con las que se abrió, para volver a abrirlo igual
	OtroDir    bool     // Dir no es la carpeta de siempre: la ha elegido la persona

	Red      *perfil.Red     // nil = el programa no trae ninguna red
	RedCruda json.RawMessage // red.json tal cual
	Simbolo  string          // de la moneda; vacío si no se sabe

	// Guia sabe por dónde se entra en la red y quién contesta a personas, también si no queda nada de lo que dice red.json. nil = solo eso.
	Guia *contestadores.Guia

	IA      Preparacion
	Oficial string                  // sha256 del manifiesto de la IA de siempre: la de la red o, sin red, la que trae el programa
	Mejora  string                  // y el de la mejorada, que solo se usa en privado y si la persona quiere. Vacío = no hay
	Cartera func() (Cartera, error) // la abre o, la primera vez, la crea
	// Recuperar dice qué cartera sale de unas palabras y, si confirma, la pone en el sitio de la que hay (recuperar.go).
	Recuperar func(palabras []string, confirma bool) (Recuperacion, error)
	// ProbarCopia mira una copia de las llaves de los puestos y, si hay palabras, si la abren (copia.go).
	ProbarCopia func(fichero []byte, palabras []string) (CopiaLlaves, error)
	// NuevoNodo da el trabajador. Sin motor solo entrega lo que ya se hizo.
	NuevoNodo func(ctx context.Context, m motor.Motor, huecos int) (Nodo, error)
	// Vigente dice qué manifiesto usa ahora la red y, si este ordenador no puede con esa IA, por qué. nil = siempre la misma.
	Vigente func(ctx context.Context) (manifiesto string, no *Averia, err error)
	// DeLaRed dice, sin preguntar a nadie, con qué manifiesto trabaja la red y, si esa IA no cabe en este ordenador, por qué. Aquí puede haber abierta otra más pequeña, para
	// hablar en privado: las dos no se confunden. nil = la de este ordenador.
	DeLaRed func() (manifiesto, noCabe string)
	// Ficha da un manifiesto de los que trae el programa, o nil.
	Ficha func(sha string) []byte
	// Seguir está atento, mientras se ayuda, a si la red va a cambiar de IA, y baja la nueva antes de que haga falta.
	Seguir func(ctx context.Context)
	// Huecos dice cuántas tareas por turno puede prometer un equipo de esa velocidad (milésimas de ficha
	// por segundo). 0 = va demasiado justo.
	Huecos    func(ctx context.Context, velocidadMil int64) (int, error)
	Dinero    func(ctx context.Context) (Dinero, error)
	Pagos     Pagos
	Detectar  func(ctx context.Context, m motor.Motor, texto string) (ResultadoMarca, error)
	Comprobar func(ctx context.Context, epoca *uint32) (ResultadoCuentas, error)
	// VersionDePuestos busca la última versión de este programa que han aprobado los nueve puestos, desde una que ya se conoce. N = 0:
	// ninguna. nil = esta red no tiene dónde mirarlo.
	VersionDePuestos func(ctx context.Context, desde int) (VersionAprobada, error)
	Ensenar          *Ensenanza // nil = esta red no tiene dónde enseñar
	// Puertas conocidas ahora: cualquiera puede dar los paquetes de una versión.
	Puertas func(ctx context.Context) []string

	Registro *log.Logger

	// Para pruebas.
	Medir      func(context.Context, motor.Motor, tipos.Manifiesto, time.Duration) (motor.Velocidad, error)
	Senales    Lector
	Ahora      func() time.Time
	DuraPrueba time.Duration
	SinLimites bool
}

// Averia es un fallo con la razón que la página sabe explicar.
type Averia struct {
	Motivo  string // motor, disco, memoria, descarga, version
	Detalle string // frase para la persona
	Causa   error
}

func (a *Averia) Error() string {
	if a.Causa != nil {
		return a.Detalle + " (" + a.Causa.Error() + ")"
	}
	return a.Detalle
}
func (a *Averia) Unwrap() error { return a.Causa }

type App struct {
	cfg     Config
	srv     *servidor
	cartera Cartera
	errCart error

	gasto sync.RWMutex // lo toma quien firma con la cartera; quien la cambia lo necesita entero

	mu        sync.Mutex
	g         guardado
	inicio    time.Time
	desde     time.Time // desde cuándo se está en la fase actual
	faseVista string    // para saber cuándo cambia
	ya        bool      // «Seguir ahora, más despacio»
	decision  Decision
	senales   Senales
	despierto func() // suelta el «no te duermas»
	manif     *tipos.Manifiesto
	manifB    []byte
	listo     bool
	prep      *preparando
	averia    *Averia
	nodo      Nodo
	probando  bool
	arrancaIA bool
	reparto   *Reparto
	infoIA    *motor.Info
	usoIA     time.Time // última vez que se usó la IA
	usosIA    int
	finCharla time.Time
	dinero    *Dinero
	cuentaYa  chan struct{}       // pide leer las monedas sin esperar
	firmadas  map[string]*firmada // preguntas que se ha aceptado pagar, por su número
	halladas  map[string]hallada  // la última versión de la que responde cada uno: versiones.Puestos y versiones.Claves
	ofertas   []*oferta           // las más altas que esta
	vieja     bool                // la red ya no admite esta versión
	avisos    avisosVersion
	parar     context.CancelFunc
	vuelta    sync.WaitGroup // trabajo en marcha
	ctx       context.Context
	salir     context.CancelFunc
	salirPara context.CancelCauseFunc // como salir, y dice para qué
	vista     time.Time               // última vez que la página preguntó algo
	avisoFin  bool                    // ya se ha dicho «Sigo trabajando»
	sinIcono  bool
	oficial   string        // manifiesto de la IA que usa ahora la red
	faltan    int64         // bytes de la IA por bajar; 0 = ninguno o no se sabe
	enDisco   int64         // lo que ocupa el modelo si ya está entero
	abrirIA   chan struct{} // un solo arranque del motor a la vez

	ens        *ensenando         // enseñando ahora; nil = no
	puedeEns   *ensenar.Respuesta // si este ordenador puede; nil = aún no se ha mirado
	cualesEns  []Ensenable        // a cuáles se puede enseñar
	puedeYa    chan struct{}      // pide mirarlo sin esperar
	bajadoEns  int64
	falloEns   string      // por qué se ha dejado de enseñar; vacío si lo paró la persona
	tarjetaEns atomic.Bool // la tarjeta es de quien enseña: la IA de contestar no se abre
}

// preparando es una bajada en marcha; todos los que la necesitan esperan a la misma.
type preparando struct {
	ia      Preparacion // la que se baja: la que se usa, o la siguiente
	motivo  string
	p       Progreso
	muestra []muestraBajada
	hecho   chan struct{}
	err     error
	cortar  context.CancelFunc
	interes int // cuántos la esperan; sin nadie, se corta
}

type muestraBajada struct {
	t time.Time
	n int64
}

const descansoIA = 10 * time.Minute // sin usarla, la IA suelta la memoria

func Nueva(cfg Config) (*App, error) {
	if cfg.Senales == nil {
		cfg.Senales = LeerSenales
	}
	if cfg.Ahora == nil {
		cfg.Ahora = time.Now
	}
	if cfg.Registro == nil {
		cfg.Registro = log.New(os.Stderr, "", log.LstdFlags)
	}
	if cfg.IA == nil {
		return nil, errors.New("falta la preparación de la IA")
	}
	a := &App{cfg: cfg, inicio: cfg.Ahora(), desde: cfg.Ahora(), abrirIA: make(chan struct{}, 1), cuentaYa: make(chan struct{}, 1), puedeYa: make(chan struct{}, 1), avisos: avisosNormales(cfg.Red)}
	a.abrirIA <- struct{}{}
	var err error
	if a.g, err = leerGuardado(cfg.Dir); err != nil {
		// No se pierde nada importante: se avisa y se sigue con los valores de fábrica.
		cfg.Registro.Printf("aviso: %v", err)
	}
	if a.srv, err = nuevoServidor(a, cfg.Web); err != nil {
		return nil, err
	}
	return a, nil
}

// Correr es la vida entera del programa. Vuelve cuando se cierra.
func (a *App) Correr(ctx context.Context) error {
	soltar, err := a.unico(ctx)
	if err != nil {
		return err
	}
	defer soltar()
	// Si la vez anterior se cortó la luz, aquí pone un puerto que ahora puede ser de otro: nadie debe preguntarle.
	_ = os.Remove(filepath.Join(a.cfg.Dir, ficheroInstancia))
	a.limpiarVersiones()

	a.ctx, a.salirPara = context.WithCancelCause(ctx)
	a.salir = func() { a.salirPara(nil) }
	defer a.salir()

	l, err := escuchar(a.cfg.Puerto)
	if err != nil {
		return err
	}
	a.srv.puerto = l.Addr().(*net.TCPAddr).Port
	i := instancia{Puerto: a.srv.puerto, Llave: a.srv.llave, PID: os.Getpid()}
	if err := i.escribir(a.cfg.Dir); err != nil {
		l.Close()
		return fmt.Errorf("no puedo escribir en la carpeta de datos: %w", err)
	}
	defer os.Remove(filepath.Join(a.cfg.Dir, ficheroInstancia))

	if a.cfg.Cartera != nil {
		if a.cartera, a.errCart = a.cfg.Cartera(); a.errCart != nil {
			a.cfg.Registro.Printf("aviso: no puedo abrir la cartera: %v", a.errCart)
		}
	}
	if a.cartera != nil && a.g.Cartera == "" {
		if err := a.guardar(func(g *guardado) { g.Cartera = a.cartera.Cuenta() }); err != nil {
			a.cfg.Registro.Printf("aviso: %v", err)
		}
	}
	if x := a.cfg.Ensenar; x != nil && x.Elige != nil && a.g.EnsenarA != "" {
		if err := x.Elige(a.g.EnsenarA); err != nil { // no se enseña a otra sin que la persona lo diga
			a.cfg.Registro.Printf("aviso: no encuentro la IA a la que se enseñaba: %v", err)
			a.falloEns = "No encuentro la IA a la que enseñabas. Elige otra vez."
			_ = a.guardar(func(g *guardado) { g.EnsenarA, g.Ensenando = "", false })
		}
	}
	a.mu.Lock()
	a.oficial = a.cfg.Oficial
	if a.cfg.Mejora != "" && a.g.Ajustes.Mejora && !a.g.Encendido {
		a.cfg.IA.Cambiar(a.cfg.Mejora)
	}
	a.listo = a.cfg.IA.Listo()
	a.verFaltan()
	seguir := a.g.Encendido // antes de abrir la página: desde ella también se puede empezar
	a.mu.Unlock()

	h := &http.Server{Handler: a.srv, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute,
		ErrorLog: a.cfg.Registro, BaseContext: func(net.Listener) context.Context { return a.ctx }}
	fallo := make(chan error, 1)
	go func() { fallo <- h.Serve(l) }()

	var fondo sync.WaitGroup
	for _, f := range []func(context.Context){a.leerManifiesto, a.vigilar, a.contar, a.buscarVersiones, a.mirarEnsenar} {
		fondo.Go(func() { f(a.ctx) })
	}

	a.cfg.Registro.Printf("%s %s: abierto en el puerto %d de este ordenador", Nombre, a.cfg.Version, a.srv.puerto)
	switch {
	case a.g.Ensenando && a.cfg.Ensenar != nil && a.miCartera() != nil:
		if err := a.encenderEnsenar(); err != nil {
			a.cfg.Registro.Printf("aviso: no sigo enseñando: %v", err)
		}
	case seguir && a.puedeTrabajar():
		a.encender()
	}
	if !a.cfg.Oculto && !a.cfg.Mudo {
		a.abrirPagina()
	}

	quitar := func() {}
	if !a.cfg.Mudo {
		quitar = a.ponerIcono()
	}
	var final error
	select {
	case <-a.ctx.Done():
	case final = <-fallo:
	}
	quitar()
	a.salir()
	a.apagar()
	a.apagarEnsenar() // entrega lo que tenga; como mucho, minuto y medio
	c, fin := context.WithTimeout(context.Background(), 2*time.Second)
	defer fin()
	_ = h.Shutdown(c)
	_ = h.Close()
	fondo.Wait()
	a.cerrarIA()
	if errors.Is(final, http.ErrServerClosed) {
		final = nil
	}
	return final
}

// unico impide dos programas con la misma carpeta de datos.
func (a *App) unico(ctx context.Context) (func(), error) {
	ruta := filepath.Join(a.cfg.Dir, ficheroCerrojo)
	for limite := time.Now().Add(30 * time.Second); ; {
		soltar, ocupado, err := cerrojo.Tomar(ruta)
		switch {
		case err == nil:
			return soltar, nil
		case !ocupado:
			return nil, fmt.Errorf("no puedo usar la carpeta de datos %s: %w", a.cfg.Dir, err)
		case !a.cfg.Esperar || time.Now().After(limite):
			url, err := avisarAlAbierto(ctx, a.cfg.Dir)
			if err != nil {
				return nil, err
			}
			if !a.cfg.Oculto && !a.cfg.Mudo {
				if err := abrirNavegador(url); err != nil {
					a.cfg.Registro.Printf("Abre esta dirección en tu navegador: %s", url)
				}
			}
			return nil, ErrYaAbierto
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// escuchar solo en este ordenador: en el puerto normal o en el siguiente libre.
func escuchar(puerto int) (net.Listener, error) {
	if puerto != 0 {
		l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", puerto))
		if err != nil {
			return nil, fmt.Errorf("el puerto %d está ocupado: %w", puerto, err)
		}
		return l, nil
	}
	var err error
	for p := PuertoNormal; p < PuertoNormal+40; p++ {
		if p == PuertoNormal+1 {
			continue // es el del puente (red puente)
		}
		var l net.Listener
		if l, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			return l, nil
		}
	}
	return nil, fmt.Errorf("no hay ningún puerto libre en este ordenador: %w", err)
}

// abrirPagina abre el navegador con una llave de un solo uso.
func (a *App) abrirPagina() {
	u := a.srv.entrada()
	if err := abrirNavegador(u); err != nil {
		a.cfg.Registro.Printf("No he podido abrir el navegador (%v). Abre tú esta dirección, vale una vez y dos minutos: %s", err, u)
	}
}

func (a *App) puedeTrabajar() bool {
	return a.cfg.Red != nil && a.cfg.NuevoNodo != nil && a.miCartera() != nil
}

// funciones: solo lo que de verdad se puede hacer ahora mismo.
func (a *App) funciones() []string {
	f := []string{"chat", "ajustes", "salir"}
	if a.puedeTrabajar() {
		f = append(f, "trabajar")
	}
	if a.miCartera() != nil {
		f = append(f, "cartera")
		if a.cfg.Ensenar != nil {
			f = append(f, "ensenar")
		}
	}
	if a.cfg.Recuperar != nil {
		f = append(f, "recuperar")
	}
	if a.cfg.ProbarCopia != nil {
		f = append(f, "copia")
	}
	if a.puedePagar() {
		f = append(f, "pagar")
	}
	if a.cfg.Detectar != nil {
		f = append(f, "detectar")
	}
	if a.cfg.Red != nil && a.cfg.Comprobar != nil {
		f = append(f, "comprobar")
	}
	if a.cfg.Guia != nil {
		f = append(f, "responsables")
	}
	a.mu.Lock()
	avisos := a.avisos.claves != ""
	a.mu.Unlock()
	if a.cfg.Mejora != "" {
		f = append(f, "mejora")
	}
	if (avisos || a.cfg.VersionDePuestos != nil) && puedeInstalar(a.cfg.Clase) {
		f = append(f, "actualizar")
	}
	return f
}

// --- Órdenes de la persona ---

var errSinAviso = errors.New("antes de empezar hay que leer y aceptar el aviso")

// Empezar a ayudar. acepta es la versión del aviso aceptado (la primera vez).
func (a *App) Empezar(ya bool, acepta string) error {
	if !a.puedeTrabajar() {
		if a.cfg.Red == nil {
			return errors.New("este programa todavía no trae ninguna red a la que ayudar")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return fmt.Errorf("no se puede empezar: %w", errors.Join(a.errCart, errors.New("la cartera no está lista")))
	}
	if acepta != "" && !reAviso.MatchString(acepta) {
		return errors.New("versión del aviso no válida")
	}
	a.mu.Lock()
	if a.g.Ensenando {
		a.mu.Unlock()
		return errEnsenando
	}
	if acepta == "" && a.g.Ajustes.AvisoAceptado == nil {
		a.mu.Unlock()
		return errSinAviso
	}
	a.ya, a.averia = ya, nil
	err := a.guardar(func(g *guardado) {
		g.Encendido = true
		if acepta != "" {
			g.Ajustes.AvisoAceptado = &acepta
		}
	})
	a.mu.Unlock()
	if err != nil {
		return err
	}
	a.encender()
	a.recontar()
	return nil
}

func (a *App) encender() {
	a.mu.Lock()
	if !a.g.Encendido {
		a.mu.Unlock()
		return // ha pulsado «Parar» mientras se volvía a encender
	}
	if a.parar != nil {
		a.mu.Unlock()
		a.mirar(a.ctx) // ya estaba en marcha: solo cambia el modo
		return
	}
	c, parar := context.WithCancel(a.ctx)
	a.parar = parar
	a.vuelta.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.vuelta.Done()
		a.trabajar(c)
	}()
}

// Parar deja de ayudar. Las charlas siguen funcionando.
func (a *App) Parar() error {
	a.mu.Lock()
	a.g.Encendido, a.ya, a.averia = false, false, nil
	err := a.g.escribir(a.cfg.Dir)
	a.mu.Unlock()
	a.apagar()
	go a.ponerLaElegida(a.ctx)
	return err
}

func (a *App) apagar() {
	a.mu.Lock()
	parar := a.parar
	a.parar = nil
	a.mu.Unlock()
	if parar != nil {
		parar()
		a.vuelta.Wait()
	}
	a.dormir()
}

// Ajustar cambia solo los ajustes recibidos y devuelve todos.
func (a *App) Ajustar(cuerpo []byte) (Ajustes, error) {
	a.mu.Lock()
	viejos := a.ajustes()
	nuevos, err := viejos.conCambios(cuerpo)
	if err != nil {
		a.mu.Unlock()
		return viejos, &errAjuste{err}
	}
	if nuevos.Arranque != viejos.Arranque {
		exe, err := os.Executable()
		if err == nil {
			datos := ""
			if a.cfg.OtroDir {
				datos = a.cfg.Dir // sin esto, al encender el ordenador se abriría con otra cartera
			}
			err = ponerArranque(nuevos.Arranque, exe, datos)
		}
		if err != nil {
			a.mu.Unlock()
			return viejos, fmt.Errorf("no he podido cambiar el inicio con el ordenador: %w", err)
		}
	}
	if err := a.guardar(func(g *guardado) { g.Ajustes = nuevos }); err != nil {
		a.mu.Unlock()
		return viejos, err
	}
	reiniciar := nuevos.Huecos != viejos.Huecos && a.parar != nil
	a.mu.Unlock()
	if nuevos.Mejora != viejos.Mejora && a.ctx != nil {
		go a.ponerLaElegida(a.ctx) // puede esperar a que acabe una charla
	}
	a.recontar() // puede que ahora sí toque leer las monedas
	if reiniciar {
		a.apagar()
		a.encender()
	} else if a.ctx != nil {
		a.mirar(a.ctx)
	}
	return nuevos, nil
}

type errAjuste struct{ error }

// ajustes tal como están de verdad ahora. Se llama con mu tomado.
func (a *App) ajustes() Ajustes {
	j := a.g.Ajustes
	j.Arranque = hayArranque()
	j.NoDisponibles = slices.Clone(j.NoDisponibles)
	if j.NoDisponibles == nil {
		j.NoDisponibles = []string{}
	}
	return j
}

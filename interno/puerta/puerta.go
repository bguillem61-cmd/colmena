// Paquete puerta: servidor de entrada de la red. Cualquiera puede montar uno.
//
// Una puerta reparte objetos firmados a los nueve puestos, pasa preguntas cerradas al equipo que las
// contesta y sirve la página. No puede leer preguntas ni falsificar nada: todo va firmado o cifrado de
// extremo a extremo. No guarda nada en disco: si se apaga, los demás programas siguen por otra.
package puerta

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/contestadores"
	"colmena/interno/cuadernos"
	"colmena/interno/mesas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Config de una puerta. Solo Red y Clave son obligatorios.
type Config struct {
	Red      perfil.Red
	Clave    *ecdsa.PrivateKey
	Version  string
	Ficheros []string // carpetas o ficheros con el manifiesto, la campaña y el banco
	// Guardar, si se da, recibe cada fichero de la red que se copia de otra puerta. Sin él solo están en la memoria: si ya no queda ninguna de las
	// primeras puertas, reiniciar esta los perdería para todos.
	Guardar func(sha string, b []byte)
	// Aspirantes es la carpeta donde se guardan las que se presenten; vacía = solo en la memoria. AspirantesEnUso dice de cuáles hay ahora una carrera, o las nombra una vigencia: esas no se olvidan.
	Aspirantes      string
	AspirantesEnUso func() []string
	// Modelo da el sha256 del manifiesto con el que se trabaja y se contesta ahora. nil = siempre el de red.json.
	Modelo func() string

	Web      http.FileSystem // página incluida en el programa
	WebDisco http.FileSystem // lo que haya aquí manda sobre lo incluido (descargas.json, hechos.json)

	// Sillas dice quién ocupa cada puesto y dónde está. Lo pone al día quien lo crea. nil = los de red.json, fijos.
	Sillas  *sillas.Seguidor
	Puestos map[int]http.Handler // puestos 0..8 que viven en este mismo proceso: no se sale a la red
	HTTP    *http.Client         // si es nil, uno que nunca visita direcciones internas
	Limites *Limites             // si es nil, los normales del perfil

	Registro        *slog.Logger
	Diario          func() []string // últimas líneas del registro, para el diagnóstico firmado
	Maquina         func() any      // cuánto disco y memoria tiene y le queda a este ordenador, para el diagnóstico firmado
	Administradores []string        // direcciones que pueden pedir el diagnóstico
	Responsable     string          // quién lleva esta puerta, para la página Estado
	Pais            string

	// Cuentas contesta GET /v1/cuentas/{dir}. Si es nil se pregunta a los puestos.
	Cuentas func(ctx context.Context, dir string) (any, error)
	// Recargas entrega en la cadena las recargas firmadas y paga su comisión. nil = aquí no se admiten.
	Recargas *ConfigRecargas
	// Epocas da la lista de épocas de la página Estado. Si es nil, el campo no se envía.
	Epocas func(ctx context.Context) (any, error)
	// Ensenan dice qué cuentas enseñan ahora al modelo, por qué paso va la carrera y cuándo se cerró. Si es nil o no hay ninguna, el campo no se envía.
	Ensenan   func() (cuentas []common.Address, paso int, ms int64)
	Cuadernos string        // carpeta donde se dejan los cuadernos de soluciones (interno/cuadernos); vacía: esta puerta no los guarda
	Semana    func() uint32 // la de hoy, para no guardar cuadernos de las que no han llegado
	Azar      azar.Fuente   // el público, para dar el del orden de los puestos a quien no llega a drand; nil: esta puerta no lo da
	// Ias son las IA de la red: la que contesta y las que aspiran, con quién les enseña y su última nota (cmd/red/ias.go). nil = no se cuenta nada.
	Ias func() any
	// Semanas dice cuántas ha cobrado una cuenta por trabajar. Guarda los últimos sitios de la lista de equipos que contestan para quien
	// tiene alguna. nil = no se sabe de nadie.
	Semanas func(ctx context.Context, cuenta common.Address) (uint32, error)

	Ahora func() time.Time // solo para pruebas
}

// Limites de una puerta. Los tiempos se pueden acortar en las pruebas.
type Limites struct {
	Peticiones      float64 // por segundo y red de origen (/24 o /48)
	Rafaga          int
	Preguntas       float64 // por minuto y red de origen
	RafagaPreguntas int
	Datos           int // bytes de cuerpos, ya abiertos, por segundo y red de origen; 0 = no se limita por origen
	RafagaDatos     int

	MaxSondeos     int // conexiones en espera de todos
	MaxSinProbar   int // de esas, cuántas pueden ser de equipos que aún no han demostrado nada
	SondeosPorRed  int // por red de origen, solo para equipos sin probar
	MaxFlujos      int // respuestas en directo a la vez
	FlujosPorRed   int
	Relevo         int   // cuántas veces más que a una red de origen se le admite a otra puerta, que trae lo de mucha gente (relevo.go)
	ColaPorEquipo  int   // preguntas esperando a un mismo equipo
	ColaPorRed     int   // de esas, las de una misma red de origen
	MaxMemoria     int64 // bytes de preguntas y respuestas cifradas
	Cuerpos        int64 // bytes de los cuerpos que llegan o se están abriendo
	EsperaSondeo   time.Duration
	Calma          time.Duration // lo que se guarda la pregunta de quien ya ha tenido su turno; 0 = nada
	EnLinea        time.Duration // sin sondeos durante este tiempo, el equipo se da por ausente
	CaducaEnCola   time.Duration
	PlazoAcepta    time.Duration // entregada y sin noticias: se entrega otra vez
	SinNoticias    time.Duration // aceptada y sin noticias: se avisa de que el equipo se ha perdido
	Callado        time.Duration // lo mismo, si además quien pregunta la entrega otra vez
	EsperaExtrana  time.Duration // cuánto se espera a una pregunta que esta puerta no conoce
	Arranque       time.Duration // recién arrancada: cuánto se espera a que vuelva el equipo pedido
	Puestos        time.Duration // tiempo total para preguntar a los puestos
	Gracia         time.Duration // con 6 acuses, cuánto más se espera a los demás
	LecturaCuerpo  time.Duration // para que un cuerpo empiece a llegar; después crece con lo que va llegando
	EscrituraLenta time.Duration // un cliente que no lee en este tiempo pierde la conexión

	CreditoFresco time.Duration // cuánto sirve el crédito ya leído de una cuenta
	EsperaVale    time.Duration // desde que acaba una respuesta pagada hasta que se echa en falta su vale
	Castigo       time.Duration // sin vale, cuánto tiempo no se dejan pagar más preguntas
}

// LimitesNormales para un perfil, pensados para un servidor de 2 GB y un núcleo. Un ordenador entrega un trabajo
// cada diez minutos: diez de los más grandes seguidos y uno cada cinco segundos bastan para muchos que compartan
// dirección. En «local» no se limita por origen: todo viene de la misma máquina.
func LimitesNormales(p perfil.Perfil) Limites {
	l := Limites{
		Peticiones: 40, Rafaga: 150, Preguntas: 10, RafagaPreguntas: 5, Datos: enlace.MaxSobre / 5, RafagaDatos: 10 * enlace.MaxSobre,
		MaxSondeos: 12000, MaxSinProbar: 2000, SondeosPorRed: 64, MaxFlujos: 2000, FlujosPorRed: 20, Relevo: 8,
		ColaPorEquipo: 16, ColaPorRed: 2, MaxMemoria: 256 << 20, Cuerpos: 64 << 20,
		EsperaSondeo: enlace.EsperaSondeo, Calma: time.Second, EnLinea: 45 * time.Second, CaducaEnCola: 3 * time.Minute,
		PlazoAcepta: 10 * time.Second, SinNoticias: 17 * time.Second, Callado: 7 * time.Second, EsperaExtrana: 4 * time.Second, Arranque: 5 * time.Second,
		Puestos: 5 * time.Second, Gracia: 300 * time.Millisecond,
		LecturaCuerpo: plazoCuerpo, EscrituraLenta: 10 * time.Second,
		CreditoFresco: 30 * time.Second, EsperaVale: 2 * time.Minute, Castigo: time.Hour,
	}
	if p.Nombre == "local" {
		l.Peticiones, l.Rafaga, l.Preguntas, l.RafagaPreguntas, l.Datos = 1e6, 1e6, 1e6, 1e6, 0
		l.SondeosPorRed, l.FlujosPorRed, l.ColaPorRed, l.Calma = l.MaxSondeos, l.MaxFlujos, l.ColaPorEquipo, 0
		// Un turno local dura 6 s: no se puede esperar 5 s a un puesto apagado, y un vale ya no entra
		// pasados tres turnos.
		l.Puestos = 2 * time.Second
		l.EsperaVale, l.Castigo = 25*time.Second, 2*time.Minute
	}
	return l
}

type Puerta struct {
	c       Config
	l       Limites
	red     string // dirección del contrato, en minúsculas
	dir     string
	sal     [16]byte // de las marcas (enlace.Marca): otra cada vez que se arranca, y no sale de aquí
	sil     *sillas.Seguidor
	puestos enlace.Titulares // el mismo sil: con él se comprueban los acuses
	desde   time.Time
	nacida  time.Time // con el reloj de esta máquina

	http          *http.Client
	reg           *slog.Logger
	fich          *ficheros
	pagina        *pagina
	redes         *redes
	entrada       *enlace.Entrada
	casa          *enlace.Servidores // los servidores de red.json; nil en la red de pruebas de una sola máquina
	pares         *enlace.Servidores // y los de las demás puertas conocidas, que también traen preguntas de otros; nil en esa misma red
	correo        *correo
	quienes       *contestadores.Lista // quién contesta a personas: los de red.json y todo el que se anuncie
	mesas         *mesas.Lista         // dónde hay mesas de carreras abiertas
	aspirantes    *aspirantes.Guarda   // otras IA que alguien ha presentado
	cuadernos     *cuadernos.Guarda    // las soluciones buenas de cada carrera
	sillas        [tipos.NumPuestos]silla
	objetos       *memoria[*enlace.Acuses]
	probados      *memoria[time.Time]
	vistos        *memoria[struct{}] // sondeos ya usados
	repasos       *memoria[*repasosVistos]
	colas         colasVistas
	sinPagar      *memoria[struct{}]  // preguntas a las que se acaba de negar el pago
	relevadas     *memoria[*relevada] // y las que se han llevado a otra puerta (relevo.go)
	pagos         *pagos
	recargas      *recargas // nil = esta puerta no entrega recargas
	hoy           hoy
	sucesos       sucesos
	estado        estadoGuardado
	contesta      guardadoUnPoco // GET /v1/contestadores
	verMesas      guardadoUnPoco // GET /v1/mesas
	verAspirantes guardadoUnPoco // GET /v1/aspirantes
	verIas        guardadoUnPoco // GET /v1/ias

	flujos, sinProbar, sondeos atomic.Int64
	bajadas                    atomic.Int64 // de ficheros grandes: ofrecer.go

	cerrarUna sync.Once
	cerrada   chan struct{}
}

func Nuevo(c Config) (*Puerta, error) {
	if c.Clave == nil {
		return nil, errors.New("la puerta necesita una clave")
	}
	if len(c.Red.Puestos) != tipos.NumPuestos {
		return nil, errors.New("la red debe tener 9 puestos")
	}
	red := strings.ToLower(c.Red.Contratos.Liquidador)
	if !enlace.EsDir(red) {
		return nil, errors.New("red.json no dice cuál es el contrato Liquidador")
	}
	p := &Puerta{c: c, red: red, dir: sobre.Dir(crypto.PubkeyToAddress(c.Clave.PublicKey)), sil: c.Sillas, cerrada: make(chan struct{})}
	rand.Read(p.sal[:])
	if p.sil == nil {
		var err error
		if p.sil, err = sillas.Fijas(c.Red); err != nil {
			return nil, err
		}
	}
	p.puestos = p.sil
	if c.Limites != nil {
		p.l = *c.Limites
	} else {
		p.l = LimitesNormales(c.Red.Perfil)
	}
	if p.c.Ahora == nil {
		p.c.Ahora = time.Now
	}
	p.desde, p.nacida = p.c.Ahora(), time.Now()
	if p.reg = c.Registro; p.reg == nil {
		p.reg = slog.New(slog.DiscardHandler)
	}
	if p.http = c.HTTP; p.http == nil {
		p.http = enlace.NuevoHTTP(c.Red.Perfil.Nombre == "local")
	}
	var err error
	if p.fich, err = abrirFicheros(c.Red.Manifiesto, c.Red.Campana, c.Red.Perfil.Ensenar.Vocabulario, c.Red.Aspirante, c.Red.Historia, c.Ficheros); err != nil {
		return nil, err
	}
	p.pagina = &pagina{incluida: c.Web, disco: c.WebDisco, max: 64 << 20}
	p.redes = nuevasRedes(p.l)
	p.entrada = nuevaEntrada(p.l)
	if c.Red.Perfil.Nombre != "local" {
		p.casa = enlace.NuevosServidores(func() []string { return c.Red.Puertas })
	}
	p.correo = nuevoCorreo(p)
	p.quienes = contestadores.NuevaLista(contestadores.Config{Red: c.Red, HTTP: p.http, Puertas: p.sil.Puertas, EnLinea: p.correo.estaEnLinea, Semanas: c.Semanas,
		Registro: p.reg, Ahora: p.ahora})
	if c.Red.Perfil.Nombre != "local" {
		p.pares = enlace.NuevosServidores(func() []string {
			l := append(slices.Clone(c.Red.Puertas), p.quienes.Puertas()...)
			return l[:min(len(l), len(c.Red.Puertas)+puertasConocida)]
		})
	}
	p.mesas = &mesas.Lista{Red: c.Red, HTTP: p.http, Puertas: p.sil.Puertas, Ahora: p.ahora}
	p.aspirantes = &aspirantes.Guarda{Red: c.Red, HTTP: p.http, Puertas: p.sil.Puertas, Ahora: p.ahora, Dir: c.Aspirantes, EnUso: c.AspirantesEnUso, Registro: p.reg}
	p.cuadernos = &cuadernos.Guarda{HTTP: p.http, Puertas: p.sil.Puertas, Dir: c.Cuadernos, Hoy: c.Semana, Registro: p.reg}
	if err := p.cuadernos.Abrir(); err != nil {
		return nil, err
	}
	if err := p.aspirantes.Abrir(); err != nil {
		return nil, err
	}
	p.objetos = nuevaMemoria[*enlace.Acuses](5000, 10*time.Minute)
	p.probados = nuevaMemoria[time.Time](50000, 7*24*time.Hour)
	p.vistos = nuevaMemoria[struct{}](200000, 4*time.Minute)
	p.sinPagar = nuevaMemoria[struct{}](20000, time.Minute)
	p.relevadas = nuevaMemoria[*relevada](5000, p.l.CaducaEnCola+enlace.GuardaTrozos)
	p.pagos = nuevosPagos(p)
	if c.Recargas != nil {
		p.recargas = nuevasRecargas(p, *c.Recargas)
	}
	// Unos segundos bastan para no preguntar lo mismo muchas veces; en turnos muy cortos, menos.
	turno := time.Duration(c.Red.Perfil.RondasTurno) * azar.Periodo * time.Second
	p.repasos = nuevaMemoria[*repasosVistos](500, min(3*time.Second, turno/20))
	for i := range p.sillas {
		p.sillas[i].propia = c.Puestos[i]
	}
	return p, nil
}

// Dir es la dirección con la que firma esta puerta.
func (p *Puerta) Dir() string { return p.dir }

// OtrasPuertas son unas cuantas de las que se han presentado a esta y siguen contestando.
func (p *Puerta) OtrasPuertas() []string {
	l := p.quienes.Puertas()
	return l[:min(len(l), 12)]
}

func (p *Puerta) ahora() time.Time { return p.c.Ahora() }

func (p *Puerta) turno() uint64 {
	return sorteo.TurnoDe(rondaDe(p.ahora()), p.c.Red.Perfil.RondasTurno)
}

// Rutas de la puerta. La página estática atiende todo lo que no empieza por /v1/.
func (p *Puerta) Rutas() http.Handler {
	m := http.NewServeMux()
	grandes := enlace.NuevasGrandes()
	llena := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3")
		p.falla(w, r, http.StatusServiceUnavailable, "llena", "Esta puerta está atendiendo a demasiados a la vez. Prueba con otra.")
	}
	m.HandleFunc("GET /v1/hola", p.getHola)
	m.HandleFunc("GET /v1/red", p.getRed)
	m.HandleFunc("GET /v1/ficheros/{sha}", p.getFichero)
	m.HandleFunc("POST /v1/objetos", p.postObjetos)
	m.HandleFunc("POST /v1/finales", p.postFinales)
	m.HandleFunc("GET /v1/repasos/{turno}/{nodo}", p.getRepasos)
	m.HandleFunc("GET /v1/colas", p.getColas)
	m.HandleFunc("GET /v1/epocas/{e}/cola", grandes.Pasa(p.getCola, llena))
	m.HandleFunc("POST /v1/epocas/{e}/cola", p.postCola)
	m.HandleFunc("GET /v1/arbitrajes/{e}/{nodo}", grandes.Pasa(p.getArbitrajes, llena))
	m.HandleFunc("POST /v1/sondeo", p.postSondeo)
	m.HandleFunc("POST /v1/preguntas", p.postPreguntas)
	m.HandleFunc("GET /v1/preguntas/{id}/flujo", p.getFlujo)
	m.HandleFunc("POST /v1/preguntas/{id}/trozos", p.postTrozos)
	m.HandleFunc("GET /v1/cuentas/{dir}", p.getCuentas)
	m.HandleFunc("POST /v1/recargas", p.postRecargas)
	m.HandleFunc("GET /v1/contestadores", p.getContestadores)
	m.HandleFunc("POST /v1/contestadores", p.postContestadores)
	m.HandleFunc("GET /v1/mesas", p.getMesas)
	m.HandleFunc("GET /v1/azar/{ronda}", enlace.NuevasGrandes().Pasa(p.getAzar, llena)) // de dos en dos: si drand no contesta, cada una espera
	m.HandleFunc("POST /v1/mesas", p.postMesas)
	m.HandleFunc("GET /v1/aspirantes", p.getAspirantes)
	m.HandleFunc("GET /v1/ias", p.getIas)
	m.HandleFunc("GET /v1/cuadernos", p.getCuadernos)
	m.HandleFunc("GET /v1/cuadernos/{sha}", p.getCuaderno)
	m.HandleFunc("POST /v1/aspirantes", p.postAspirantes)
	m.HandleFunc("GET /v1/sillas", p.getSillas)
	m.HandleFunc("POST /v1/sillas", p.postSillas)
	m.HandleFunc("GET /v1/estado", p.getEstado)
	m.HandleFunc("GET /v1/salud", p.getSalud)
	m.HandleFunc("POST /v1/diag", p.postDiag)
	m.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		p.falla(w, r, http.StatusNotFound, "ruta", "Esa dirección no existe en esta puerta.")
	})
	m.Handle("/", p.pagina)
	return p.defender(m)
}

// Correr hace las tareas de fondo hasta que se cancela el contexto. Al terminar despide con orden a
// quien esté esperando, para que siga por otra puerta.
func (p *Puerta) Correr(ctx context.Context) error {
	defer p.Cerrar()
	seg := time.NewTicker(time.Second)
	defer seg.Stop()
	vuelta := 0
	go p.vigilarPuestos(ctx)
	go p.traerFicheros(ctx)
	go p.quienes.Correr(ctx)
	go p.mesas.Correr(ctx)
	go p.aspirantes.Correr(ctx)
	go p.cuadernos.Correr(ctx, max(min(time.Duration(p.c.Red.Perfil.Dia)*time.Second/24, time.Hour), 2*time.Second))
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-seg.C:
			p.correo.limpiar()
			p.pagos.limpiar(ctx)
			p.redes.limpiar(p.ahora())
			p.hoy.cambiarDeDia(p.ahora())
			p.repasos.limpiar(p.ahora()) // pesan: llevan recibos enteros
			if vuelta++; vuelta%60 == 0 {
				p.objetos.limpiar(p.ahora())
				p.vistos.limpiar(p.ahora())
				p.probados.limpiar(p.ahora())
				p.sinPagar.limpiar(p.ahora())
				p.relevadas.limpiar(p.ahora())
				p.pagos.creditos.limpiar(p.ahora())
				if p.recargas != nil {
					p.recargas.limpiar(p.ahora())
				}
			}
		}
	}
}

// Cerrar despide a los que esperan. Se puede llamar varias veces.
func (p *Puerta) Cerrar() { p.cerrarUna.Do(func() { close(p.cerrada) }) }

// Servidor devuelve un http.Server con los plazos adecuados para esperas largas y visitas lentas, y un tope de
// conexiones por dirección.
func Servidor(h http.Handler, reg *slog.Logger) *http.Server {
	s := &http.Server{
		Handler:           nuevasEnVuelo(enVueloPorRed, enVueloTotal).poner(h),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       75 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ConnState:         nuevasConexiones(conexionesPorDireccion, conexionesTotal).cambia,
		// Los bytes que nadie ha leído todavía también ocupan memoria: 256 KB por conexión, no 1 MB.
		HTTP2: &http.HTTP2Config{MaxConcurrentStreams: 128, SendPingTimeout: 30 * time.Second, PingTimeout: 15 * time.Second,
			MaxReceiveBufferPerConnection: 256 << 10, MaxReceiveBufferPerStream: 256 << 10},
	}
	if reg != nil {
		s.ErrorLog = slog.NewLogLogger(sinDirecciones{reg.Handler()}, slog.LevelDebug)
	}
	return s
}

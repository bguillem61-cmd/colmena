// Paquete asiento: un puesto de la red.
//
// Un puesto guarda mensajes firmados y da acuse de lo que llega a tiempo, copia de los demás puestos lo
// que le falta, rehace las cuentas de cada época, firma solo lo que él mismo ha calculado, publica,
// vigila lo publicado por otros y, si hay motor, hace de árbitro. No decide nada que no se pueda
// rehacer con «red comprobar».
package asiento

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/descarga"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Config de un puesto. Son obligatorios Clave, Red, Datos, Reglas y Azar. Sin Cadena guarda y copia, pero no puede cerrar cuentas.
type Config struct {
	Clave *ecdsa.PrivateKey // la de la silla: su dirección debe estar en red.puestos
	Red   perfil.Red
	Datos string // carpeta solo de este puesto

	PocoDisco func() bool // si queda poco sitio en el disco. nil, se mira en el de esa carpeta
	Memoria   int64       // bytes que tiene este servidor; de ahí sale cuántas altas se cogen de quien no tiene trabajo pagado. 0 = no se sabe

	Reglas *libro.Reglas
	// Vigencias tiene al día con qué modelo y qué ejercicios se trabaja en cada turno. nil = siempre los de red.json.
	Vigencias *vigencias.Seguidor

	Azar   azar.Fuente
	Cadena cadena.Cadena // la cartera de servicio que paga comisiones
	// Presente envía la señal de vida de la silla. Debe firmarla la propia silla, no la cartera de
	// servicio. Si es nil se usa Cadena.Presente.
	Presente func(ctx context.Context) (string, error)

	// Motor da la IA con la que se repite un trabajo; nil = este puesto no arbitra. Se pide siempre la del turno en que se hizo.
	Motor        func(*libro.Trabajo) motor.Motor
	ClaveArbitro *ecdsa.PrivateKey // la de un árbitro de red.json; nil = solo como quien ocupa un puesto, si callan los de red.json
	// Puestos da las claves de los puestos que lleva este programa: una sola cuenta sirve para que firmen todos. nil = Clave.
	Puestos func() []*ecdsa.PrivateKey
	// SoloArbitro: no lleva ningún puesto. Copia los trabajos que tienen los nueve, arbitra con ClaveArbitro o, si no la
	// hay, por el puesto que ocupe Clave, y no da acuses ni firma cuentas.
	SoloArbitro bool

	// CerrarVacias cierra las épocas sin trabajo aunque otros impidan pagar una anterior que sí lo tiene. Lo decide una persona:
	// cada una cuenta como pagada, y mientras se cierren no se puede cambiar a quien lo impide. Ver cola.tapa.
	CerrarVacias bool

	// Carreras guarda y comprueba los registros de las carreras en las que se enseña al modelo; los puestos de un mismo servidor comparten la misma.
	// nil = este puesto no puede comprobarlos: en una red que paga por enseñar no firma ninguna semana.
	Carreras *carreras.Guarda
	// Aspirantes son las que conoce este servidor. nil = solo las que trae el programa y las que ha nombrado una vigencia.
	Aspirantes aspirantes.Fuente
	// Traer consigue un fichero de la red por su sha256: las notas de cada semana. nil = como si no hubiera ninguna.
	Traer vigencias.Traer

	// Sillas sigue en la cadena quién ocupa cada puesto y sabe en qué dirección está. Lo pone al día quien lo
	// crea. Si es nil, este puesto lleva uno propio.
	Sillas  *sillas.Seguidor
	Otros   map[int]string       // direcciones fijas de otros puestos, por delante de lo que diga Sillas
	Vecinos map[int]http.Handler // puestos que viven en este mismo proceso: no se sale a la red
	HTTP    *http.Client         // por defecto uno propio que respeta el proxy del sistema

	Limites  *Limites // por defecto los normales
	Tiempos  *Tiempos // por defecto según el perfil
	Registro *slog.Logger
	Ahora    func() time.Time // solo para pruebas
}

// Limites que protegen al puesto. Cero = sin límite.
type Limites struct {
	PorIP       float64 // peticiones por segundo y dirección de origen; las puertas traen a muchos
	Rafaga      int
	Desconocido int   // mensajes por turno de ordenadores sin alta conocida
	AltasTurno  int   // altas nuevas por turno, de cuentas sin trabajo pagado
	SinHistoria int64 // bytes de recibos por turno, de cuentas sin trabajo pagado
	EnVuelo     int64 // bytes de cuerpos en memoria a la vez
	Espera      time.Duration
	MinLibre    uint64 // bytes libres en el disco por debajo de los cuales no se acepta nada nuevo
	MinNuevos   uint64 // lo mismo para altas y recibos de cuentas sin trabajo pagado: el último sitio es de quien ya trabaja
}

// LimitesNormales. Lo que puede ocupar quien no tiene historia va con lo que dura un turno: un día ocupa lo mismo con
// cualquier reloj. En un turno de 10 minutos, 500 altas (72.000 al día, que se guardan siempre) y 64 MB de recibos, que
// es lo que entregan unos 2.500 ordenadores normales o 350 con tarjeta gráfica. El mínimo es para los relojes de prueba.
func LimitesNormales(p perfil.Perfil) Limites {
	turno := int64(p.RondasTurno) * azar.Periodo // segundos
	l := Limites{PorIP: 1000, Rafaga: 10000, Desconocido: 200, AltasTurno: int(max(200, 500*turno/600)), SinHistoria: max(8<<20, (64<<20)*turno/600),
		EnVuelo: 96 << 20, Espera: 3 * time.Second, MinLibre: 1 << 30, MinNuevos: 4 << 30}
	if p.Nombre == "local" {
		l.PorIP, l.Rafaga, l.MinLibre, l.MinNuevos = 0, 0, 100<<20, 200<<20 // todo viene de la misma máquina
	}
	return l
}

// Tiempos entre tareas de fondo. Salen de la duración del DIA del perfil.
type Tiempos struct {
	Paso     time.Duration // vuelta del bucle principal
	Copiar   time.Duration // preguntar a los demás qué finales nuevos tienen
	Cuentas  time.Duration // rehacer las cuentas provisionales
	Intento  time.Duration // cuánto propone cada puesto antes de que le toque al siguiente
	Gracia   time.Duration // un final conocido hace menos que esto no es motivo para negarse a firmar
	Peticion time.Duration // a otro puesto o a la cadena
	Firmar   time.Duration // esperar a que otro puesto rehaga las cuentas y firme
	Retener  int64         // DIA que se guardan los mensajes de una época tras cerrarla. El resumen, siempre
	Saltar   int64         // DIA que insiste un puesto en una época antes de darla por perdida. Largo: si faltan puestos, saltar no arregla nada
}

func entre(x, a, b time.Duration) time.Duration { return min(max(x, a), b) }

func TiemposNormales(p perfil.Perfil) Tiempos {
	d := time.Duration(p.Dia) * time.Second
	return Tiempos{
		Paso: entre(d/6, 400*time.Millisecond, 10*time.Second), Copiar: entre(d/3, time.Second, 30*time.Second),
		Cuentas: entre(d/2, 2*time.Second, time.Minute), Intento: entre(d*2, 6*time.Second, 10*time.Minute),
		Gracia: entre(d*2, 5*time.Second, 5*time.Minute), Peticion: entre(d*2, 4*time.Second, 20*time.Second),
		Firmar: entre(d*2, 5*time.Second, 9*time.Minute), Retener: 30, Saltar: 60,
	}
}

// SinPuesto es el número de quien solo arbitra.
const SinPuesto = -1

// Asiento es un puesto en marcha.
type Asiento struct {
	c    Config
	r    *libro.Reglas
	yo   int // mi número, 0..8, o SinPuesto
	dir  common.Address
	reg  *slog.Logger
	alm  *almacen
	http *http.Client
	t    Tiempos
	l    Limites

	sil     *sillas.Seguidor
	silMio  bool        // lo lleva este puesto y no el servidor
	lista   atomic.Bool // ya puede firmar: ver preparar
	abierto int64       // cuándo se abrió este puesto por primera vez en esta carpeta, en segundos
	cambios int         // cambios de silla ya revisados en lo guardado
	vecMu   sync.Mutex
	vecinos map[int]http.Handler

	altasMu    sync.RWMutex
	altasFuera int // las que no cupieron en la memoria al arrancar
	altas      *libro.Altas
	altasV     atomic.Uint64 // cambia con cada alta final: invalida lo calculado con las anteriores

	azarMu  sync.Mutex
	azares  map[uint64][32]byte
	azarEn  map[uint64]*pedido
	entrada *enlace.Entrada
	casa    *enlace.Servidores // las puertas de red.json
	pares   *enlace.Servidores // los nueve puestos, los lleve quien los lleve
	limite  *porIP
	cuotas  cuotas
	esperan struct { // ver esperados
		mu    sync.Mutex
		turno uint64
		epoca uint32
		n     int64
	}
	porDia  cuotas // las altas de cada DIA
	disco   discoVisto
	cuar    *cuarentena
	copias  *copias
	repasos *tablas
	vivas   vivas

	historias historias
	leidos    leidos
	avisos    avisos
	marcha    marcha

	recientes cargadoReciente // lo recargado por las cuentas que preguntan las puertas
	deVales   lecturasDeVales
	pagando   porCuenta // los vales de una misma cuenta se aceptan de uno en uno

	firmaMu [tipos.NumPuestos]sync.Mutex // de cada puesto, una sola propuesta a la vez: quien da lo suyo a gotas, o lo que tarda horas en comprobarse, no hace esperar a los demás
	vetoMu  sync.Mutex                   // y un solo veto

	evalMu   sync.Mutex
	evaluada map[uint32]bool // épocas maduras que ya se pueden publicar, y si en ellas cobra alguien
	sinDatos struct {        // la que espera a que contesten los demás, y hasta cuándo no se vuelve a mirar
		epoca uint32
		err   error
		hasta time.Time
	}
	propuse     [3]uint32 // última época (+1), intento y veces que he propuesto en él
	vistoMu     sync.Mutex
	visto       veredicto // lo último que pensé del informe pendiente
	mensajesMu  sync.Mutex
	cadenaMu    sync.Mutex
	veces       [tipos.NumPuestos]map[[2]uint32]int // propuestas revisadas de cada puesto, por época e intento; con su firmaMu
	relojes     desfases
	miradaSilla int64 // última vez que miré mi silla, en hora de la cadena
	falloSilla  error
	completas   completas // épocas pagadas de las que está aquí todo
	buscado     time.Time // última vez que preguntó por unas cuentas perdidas
	completar   time.Time // cuándo volver a intentar rehacer enteras las que solo están a medias
	devueltas   devueltas // cuentas que entrega cualquiera
	colas       sync.Map  // sha256 de unas cuentas → su cola, para no recortarla cada vez que alguien la pide
	podado      int64
	apurado     bool // ya ha dicho que borra antes de tiempo porque queda poco disco
	dinero      dinero
	mirados     mirados
	arb         *arbitro
	cerrado     atomic.Bool

	ia             iaSabida
	ensenaban      ensenabanEn
	anunciadas     anunciadas
	encargos       encargos
	estaban        estaban
	notas          notasVistas
	plazos         plazos
	sueltaCarreras func() // deja de necesitar los registros de las carreras; nil si no los usa
}

func direccion(k *ecdsa.PrivateKey) common.Address { return crypto.PubkeyToAddress(k.PublicKey) }

// Nuevo abre el puesto. Quien lo crea debe llamar a Cerrar.
func Nuevo(c Config) (*Asiento, error) {
	if c.Clave == nil || c.Datos == "" || c.Azar == nil || c.Reglas == nil {
		return nil, errors.New("al puesto le falta su clave, su carpeta, las reglas de la red o la fuente de azar público")
	}
	if err := c.Reglas.FaltaInicial(); err != nil {
		return nil, err
	}
	c.Red = c.Reglas.Red
	if c.Red.Contratos.Genesis <= 0 {
		return nil, errors.New("red.json no dice cuándo empieza la red (genesis)")
	}
	if c.Ahora == nil {
		c.Ahora = time.Now
	}
	if c.Registro == nil {
		c.Registro = slog.Default()
	}
	if c.PocoDisco == nil {
		c.PocoDisco = func() bool { return descarga.QuedaPoco(c.Datos) }
	}
	a := &Asiento{c: c, r: c.Reglas, ia: iaSabida{vigencias: len(c.Reglas.Vigencias())}, abierto: c.Ahora().Unix(), dir: direccion(c.Clave), t: TiemposNormales(c.Red.Perfil), l: LimitesNormales(c.Red.Perfil),
		vecinos: map[int]http.Handler{}, azares: map[uint64][32]byte{}, azarEn: map[uint64]*pedido{}}
	if c.Tiempos != nil {
		a.t = *c.Tiempos
	}
	if c.Limites != nil {
		a.l = *c.Limites
	}
	if a.http = c.HTTP; a.http == nil {
		a.http = enlace.NuevoHTTP(c.Red.Perfil.Nombre == "local") // las direcciones las anuncian otros: nunca hacia dentro
	}
	if err := a.seguirSillas(); err != nil {
		return nil, err
	}
	a.yo, a.reg = SinPuesto, c.Registro
	if !c.SoloArbitro {
		yo, ok := a.r.Puesto(a.dir)
		if !ok {
			return nil, fmt.Errorf("la clave de este puesto (%s) no ocupa ninguno de los nueve", a.dir.Hex())
		}
		a.yo, a.reg = yo, c.Registro.With("puesto", yo+1)
	}
	for i, h := range c.Vecinos {
		a.vecinos[i] = h
	}
	if c.Motor != nil {
		var err error
		if a.arb, err = nuevoArbitro(a); err != nil {
			return nil, err
		}
	}
	var err error
	if a.cuar, err = abrirCuarentena(filepath.Join(c.Datos, "en-curso"), c.Ahora); err != nil {
		return nil, err
	}
	if a.alm, err = abrirAlmacen(c.Datos, a.r, a.dir); err != nil {
		return nil, err
	}
	a.cuar.alm = a.alm
	if n, err := a.alm.contador("abierto"); err == nil && n > 0 {
		a.abierto = int64(n)
	} else if err = errors.Join(err, a.alm.ponerContador("abierto", uint64(a.abierto))); err != nil {
		a.alm.cerrar()
		return nil, err
	}
	if err := a.cuar.recuperar(); err != nil {
		a.alm.cerrar()
		return nil, err
	}
	a.entrada = nuevaEntrada(a.l, c.Ahora)
	a.casa, a.pares = enlace.NuevosServidores(func() []string { return c.Red.Puertas }), enlace.NuevosServidores(a.bases)
	a.limite = nuevoPorIP(a.l.PorIP, a.l.Rafaga, c.Ahora)
	a.copias = &copias{}
	a.repasos = &tablas{}
	if err = a.cargarAltas(); err != nil {
		a.alm.cerrar()
		return nil, err
	}
	if err = a.leerPreparada(); err != nil {
		a.alm.cerrar()
		return nil, err
	}
	if c.Carreras != nil && a.yo != SinPuesto {
		a.sueltaCarreras = c.Carreras.Necesita(carreras.Necesidad{Viva: a.viva, Pagada: a.pagada, Corte: a.corte})
	}
	return a, nil
}

// Vecino conecta directamente con otro puesto que vive en el mismo proceso. nil = ya no vive aquí.
func (a *Asiento) Vecino(i int, h http.Handler) {
	a.vecMu.Lock()
	defer a.vecMu.Unlock()
	if h == nil {
		delete(a.vecinos, i)
		return
	}
	a.vecinos[i] = h
}

// Numero de este puesto, de 0 a 8.
func (a *Asiento) Numero() int { return a.yo }

// Reglas con las que juzga este puesto.
func (a *Asiento) Reglas() *libro.Reglas { return a.r }

func (a *Asiento) ahora() time.Time { return a.c.Ahora() }

// Cerrar suelta el disco. Es seguro llamarlo varias veces.
func (a *Asiento) Cerrar() error {
	if a.cerrado.Swap(true) {
		return nil
	}
	if a.sueltaCarreras != nil {
		a.sueltaCarreras()
	}
	return a.alm.cerrar()
}

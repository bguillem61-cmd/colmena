// Paquete nodo: el ordenador que ayuda. Se da de alta, hace las tareas que le tocan en cada turno,
// repasa las que le asigna el sorteo, guarda las pruebas de todo y, si es un equipo identificado,
// contesta preguntas de personas. Solo abre conexiones de salida.
package nodo

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// ErrOtroModelo lo devuelve Correr cuando la red pasa a trabajar con otro modelo y aquí ya no queda nada por hacer con el de antes. Hay
// que abrir la IA que toca y otro nodo en la misma carpeta: sigue donde lo dejó este, con su alta y con lo que estuviera por entregar.
var ErrOtroModelo = errors.New("la red trabaja ya con otro modelo")

// Reloj permite que las pruebas corran más deprisa que la realidad.
type Reloj interface {
	Ahora() time.Time
	Espera(time.Duration) <-chan time.Time
}

type relojNormal struct{}

func (relojNormal) Ahora() time.Time                        { return time.Now() }
func (relojNormal) Espera(d time.Duration) <-chan time.Time { return time.After(d) }

// Config de un nodo. Red, Datos y Clave son obligatorios, y Motor o SinIA.
type Config struct {
	Red   perfil.Red
	Datos string            // carpeta donde se guardan las pruebas de todo lo hecho
	Clave *ecdsa.PrivateKey // clave de este ordenador; no es la que guarda las monedas

	Cuenta      string // dirección donde se cobran las tareas
	FirmaCuenta string // firma de esa cuenta: sobre.FirmarTexto(cuenta, sobre.TextoCuenta(nodo))
	Huecos      int    // tareas por turno, 1..64

	// Motor es la IA abierta. nil = este ordenador no puede con la de ahora: solo entrega lo que ya hizo, y SinIA dice por qué.
	Motor motor.Motor
	SinIA string
	// Con es el manifiesto de la IA que está abierta cuando no es la que usa la red ahora: esa todavía no se puede abrir aquí, y se contesta con la de antes, que se dice en cada respuesta. Solo para quien
	// contesta a personas. Dura hasta que Basta dice que sí.
	Con   string
	Basta func() bool
	// Relevo se llama cuando toca contestar con otra IA, ya contestado todo lo de antes y antes de que Correr acabe: es el momento de abrirla. Una grande tarda minutos, y mientras tanto el equipo sigue en
	// línea sin coger nada: las preguntas esperan en las puertas. Si no, a los 45 segundos lo darían por ausente. Puede ser nil.
	Relevo func(context.Context)

	Vigencias *vigencias.Seguidor // con qué modelo y qué ejercicios se trabaja en cada turno; nil = siempre los de red.json

	Contesta     bool             // equipo identificado: contesta preguntas de personas
	Responde     Responde         // quién responde de él, para anunciarlo; vacío = lo que diga red.json
	SoloContesta bool             // no hace tareas (servidores de la empresa). Con Cuenta se da de alta con 0 huecos: así se sabe a quién se paga lo que gastan por sus respuestas
	ClaveX       *ecdh.PrivateKey // con la que se cifran las preguntas; si es nil se crea y se guarda

	OtrasPuertas []string // apuntadas por la persona, además de las de red.json y las de puertas.json de Datos
	Suyas        []string // de un equipo que contesta: las direcciones de la puerta que lleva la misma persona. Lo dice su anuncio, para que quien pregunta entre por otra

	Azar     azar.Fuente  // nil = el que diga red.json
	HTTP     *http.Client // nil = uno que nunca visita direcciones internas
	Registro *slog.Logger
	Reloj    Reloj
	Sillas   *sillas.Seguidor // quién ocupa cada puesto; nil = lo mira él mismo en la cadena de red.json
}

// Motivos del estado. Los de la página local están en web/API_LOCAL.md; de los demás se enseña Detalle.
const (
	MExaminando  = "examinando"
	MRevisando   = "revisando"
	MContestando = "contestando"
	MTurno       = "turno"
	MSinTrabajo  = "sin_trabajo"
	MSinRed      = "sin_red"
	MSinAzar     = "sin_azar"
	MPreparando  = "preparando"
	MPausa       = "pausa"
)

// Accion es lo que se está haciendo en este momento.
type Accion struct {
	Hueco     int `json:"hueco"` // 1..Huecos
	Huecos    int `json:"huecos"`
	Intento   int `json:"intento"` // 1..Intentos
	Intentos  int `json:"intentos"`
	Fichas    int `json:"fichas"`
	MaxFichas int `json:"max_fichas"`
}

// Estado es lo que se enseña a la persona.
type Estado struct {
	Motivo       string       `json:"motivo"`
	Detalle      string       `json:"detalle"` // frase en español lista para enseñar
	SigueEn      *int         `json:"sigue_en_s"`
	Conectado    bool         `json:"conectado"`
	Puerta       string       `json:"puerta"`
	Puertas      int          `json:"puertas"`
	Turno        uint64       `json:"turno"`
	Nodo         string       `json:"nodo"`
	Cuenta       string       `json:"cuenta"`
	Alta         bool         `json:"alta"` // hay un alta que vale en el turno actual
	Accion       *Accion      `json:"accion"`
	Hoy          CuentaDelDia `json:"hoy"`
	Siempre      CuentaDelDia `json:"siempre"`      // lo mismo desde el primer día en este ordenador, que es Dia
	Pendientes   int          `json:"pendientes"`   // objetos firmados que aún no están guardados en 6 puestos
	VelocidadMil int64        `json:"fichas_s_mil"` // milésimas de ficha por segundo; 0 = sin medir
	UltimoError  string       `json:"ultimo_error"`
	Aviso        string       `json:"aviso"` // p. ej. el reloj del ordenador va mal
}

// CuentaDelDia es lo entregado desde las 00:00 UTC. Está pendiente de comprobar: quien lo enseñe debe decirlo.
type CuentaDelDia struct {
	Dia         string `json:"dia"`
	Tareas      int64  `json:"tareas"`
	Repasos     int64  `json:"repasos"`
	Fichas      int64  `json:"fichas"`
	Segundos    int64  `json:"segundos"`
	Preguntas   int64  `json:"preguntas"`
	Descartadas int64  `json:"descartadas"` // tareas empezadas que no dio tiempo a terminar
}

type Nodo struct {
	c    Config
	dir  common.Address
	yo   string
	red  string
	reg  *slog.Logger
	http *http.Client
	azar azar.Fuente
	rel  Reloj

	sil     *sillas.Seguidor
	silMio  bool // lo pone al día este nodo
	puertas *puertas
	taller  *taller
	disco   *disco
	resp    *respuestas
	anuncia *anunciante // nil = no hay quien responda de este equipo: no se anuncia

	hay chan struct{} // hay trabajo nuevo

	mu       sync.Mutex
	reglas   *libro.Reglas
	mio      *libro.Trabajo // el último trabajo de la red que se hace con la IA abierta
	abierto  string         // sha256 de su manifiesto
	man      tipos.Manifiesto
	estado   Estado
	hastaMs  time.Time // para SigueEn
	alta     *altaGuardada
	tanda    *tanda
	repasos  []*repaso
	vistos   map[string]uint64 // recibos ya repasados o descartados → turno
	azares   map[uint64][32]byte
	ultimo   [32]byte // último azar comprobado
	medida   medida
	repasado gastoRepasos
	enBlanco int // turnos seguidos en los que no ha dado tiempo ni a la primera tarea
	pausaIni time.Time

	sinAzar bool
	cola    []*prueba // entregas a medias

	romperF   context.CancelCauseFunc
	ctxEnvios context.Context // vive unos segundos más que Correr, para entregar lo terminado
	turnoMu   sync.Mutex      // turno.json

	enVuelo atomic.Int64
	envios  sync.WaitGroup
}

func Nuevo(c Config) (*Nodo, error) {
	switch {
	case c.Clave == nil:
		return nil, errors.New("falta la clave de este ordenador")
	case c.Motor == nil && (c.SinIA == "" || c.SoloContesta):
		return nil, errors.New("falta el motor de IA")
	case c.Datos == "":
		return nil, errors.New("falta la carpeta de datos")
	case len(c.Red.Puertas)+len(c.OtrasPuertas)+len(c.Red.RPC) == 0: // con la cadena se encuentran otras
		return nil, errors.New("red.json no trae ninguna puerta")
	case !enlace.EsDir(strings.ToLower(c.Red.Contratos.Liquidador)):
		return nil, errors.New("red.json no dice cuál es el contrato Liquidador")
	}
	n := &Nodo{c: c, dir: crypto.PubkeyToAddress(c.Clave.PublicKey), red: strings.ToLower(c.Red.Contratos.Liquidador),
		vistos: map[string]uint64{}, azares: map[uint64][32]byte{}, hay: make(chan struct{}, 1)}
	n.yo = sobre.Dir(n.dir)
	if c.SoloContesta {
		n.c.Contesta, n.c.Huecos = true, 0
	} else if c.Huecos < 1 || c.Huecos > tipos.MaxHuecos {
		return nil, fmt.Errorf("el número de tareas por turno debe estar entre 1 y %d", tipos.MaxHuecos)
	}
	if !c.SoloContesta || c.Cuenta != "" {
		n.c.Cuenta = strings.ToLower(c.Cuenta)
		q, err := sobre.QuienFirmoTexto(sobre.TextoCuenta(n.dir), c.FirmaCuenta)
		if err != nil || sobre.Dir(q) != n.c.Cuenta {
			return nil, errors.New("la cuenta de cobro no ha aceptado a este ordenador: falta su firma")
		}
	}
	if n.reg = c.Registro; n.reg == nil {
		n.reg = slog.New(slog.DiscardHandler)
	}
	if n.rel = c.Reloj; n.rel == nil {
		n.rel = relojNormal{}
	}
	if n.http = c.HTTP; n.http == nil {
		n.http = enlace.NuevoHTTP(c.Red.Perfil.Nombre == "local")
	}
	var err error
	if n.azar = c.Azar; n.azar == nil {
		if n.azar, err = enlace.AbrirAzar(c.Red); err != nil {
			return nil, err
		}
		if d, es := n.azar.(*azar.Drand); es {
			d.Ahora = n.ahora
		}
	}
	if n.disco, err = abrirDisco(c.Datos); err != nil {
		return nil, err
	}
	if err = n.abrirSillas(); err != nil {
		return nil, err
	}
	if n.c.Contesta && n.c.ClaveX == nil {
		if n.c.ClaveX, err = n.disco.claveX(); err != nil {
			return nil, err
		}
	}
	n.puertas = nuevasPuertas(n)
	if c.Vigencias != nil { // la hora que sabía el nodo de antes. Con el reloj de aquí atrasado, uno que empieza justo en el cambio creería que aún vale la IA de antes
		n.puertas.mediana = c.Vigencias.Hora()
	}
	n.taller = nuevoTaller()
	n.resp = nuevasRespuestas(n)
	if n.c.Contesta {
		if n.anuncia, err = nuevoAnunciante(n); err != nil {
			return nil, err
		}
	}
	n.estado = Estado{Motivo: MPreparando, Detalle: "Me preparo para ayudar.", Nodo: n.yo, Cuenta: n.c.Cuenta, Hoy: n.disco.cuentaDelDia(n.dia())}
	n.estado.Siempre = n.disco.cuentaDeSiempre(n.estado.Hoy)
	return n, nil
}

// ClaveX es la clave pública con la que se cierran las preguntas para este equipo, en base64url.
func (n *Nodo) ClaveX() string {
	if n.c.ClaveX == nil {
		return ""
	}
	return sobre.B64.EncodeToString(n.c.ClaveX.PublicKey().Bytes())
}

// Dir es la dirección pública de este ordenador.
func (n *Nodo) Dir() string { return n.yo }

// ahora es la hora de la red: la de este ordenador corregida con lo que dicen las puertas.
func (n *Nodo) ahora() time.Time { return n.rel.Ahora().Add(n.puertas.desfase()) }
func (n *Nodo) dia() string      { return n.rel.Ahora().UTC().Format(time.DateOnly) }
func (n *Nodo) rondas() uint64   { return n.c.Red.Perfil.RondasTurno }

// dormir espera d o hasta que se cancele. Devuelve false si se ha cancelado.
func (n *Nodo) dormir(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	select {
	case <-ctx.Done():
		return false
	case <-n.rel.Espera(d):
		return true
	}
}

// dormirHasta un instante de la red. Vuelve a mirar la hora cada poco: puede que la corrijan mientras tanto.
func (n *Nodo) dormirHasta(ctx context.Context, t time.Time) bool {
	for {
		falta := t.Sub(n.ahora())
		if !n.dormir(ctx, min(falta, 10*time.Second)) {
			return false
		}
		if falta <= 10*time.Second {
			return true
		}
	}
}

// hasta da un contexto que se cancela en un instante de la red.
func (n *Nodo) hasta(ctx context.Context, t time.Time) (context.Context, context.CancelFunc) {
	c, fin := context.WithCancel(ctx)
	go func() {
		if n.dormirHasta(c, t) {
			fin()
		}
	}()
	return c, fin
}

// esperarHora no deja seguir hasta que alguna puerta ha dicho la hora. El reloj de este ordenador puede ir
// mal, y con él se firmaría un alta para un turno muy lejano.
func (n *Nodo) esperarHora(ctx context.Context) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-n.puertas.hora:
			return true
		case <-n.rel.Espera(5 * time.Second):
			n.poner(MSinRed, "No llego a la red. Lo vuelvo a intentar solo.", time.Time{})
		}
	}
}

func (n *Nodo) despertar() {
	select {
	case n.hay <- struct{}{}:
	default:
	}
}

// --- Estado ---

func (n *Nodo) poner(motivo, detalle string, hasta time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.estado.Motivo, n.estado.Detalle, n.hastaMs = motivo, detalle, hasta
	if motivo != MExaminando && motivo != MRevisando && motivo != MContestando {
		n.estado.Accion = nil
	}
}

func (n *Nodo) anotarError(que string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	n.reg.Warn(que, "error", err)
	n.mu.Lock()
	n.estado.UltimoError = que + ": " + err.Error()
	n.mu.Unlock()
}

func (n *Nodo) contar(f func(*CuentaDelDia)) {
	d := n.dia()
	n.mu.Lock()
	if n.estado.Hoy.Dia != d {
		n.estado.Hoy = CuentaDelDia{Dia: d}
	}
	f(&n.estado.Hoy)
	f(&n.estado.Siempre)
	h, s := n.estado.Hoy, n.estado.Siempre
	n.mu.Unlock()
	n.disco.guardarCuenta(h, s)
}

// Estado no espera a nada: se puede pedir cada segundo.
func (n *Nodo) Estado() Estado {
	pausa, motivo := n.taller.enPausa()
	url, activas := n.puertas.mejor()
	turno := n.turno()
	pend := n.pendientes()
	n.mu.Lock()
	defer n.mu.Unlock()
	e := n.estado
	if e.Accion != nil {
		a := *e.Accion
		e.Accion = &a
	}
	if e.Hoy.Dia != n.dia() {
		e.Hoy = CuentaDelDia{Dia: n.dia()}
	}
	e.Puerta, e.Puertas, e.Conectado, e.Turno, e.Pendientes = url, activas, activas > 0, turno, pend
	e.Alta = n.alta.vale(turno)
	e.VelocidadMil = n.medida.fichasPorSegundoMil()
	if !n.hastaMs.IsZero() {
		if s := int(n.hastaMs.Sub(n.ahora()).Seconds()); s >= 0 {
			e.SigueEn = &s
		}
	}
	if pausa && e.Motivo != MContestando {
		e.Motivo, e.Detalle, e.SigueEn = MPausa, "En pausa"+siHay(": ", motivo)+".", nil
	}
	if n.enBlanco >= 3 {
		e.Aviso = "En los últimos turnos no ha dado tiempo a terminar ninguna tarea. Cierra otros programas; si sigue igual, este ordenador va demasiado justo para ayudar."
	}
	if d := n.puertas.desfase(); d.Abs() >= 5*time.Second {
		que := "atrasado"
		if d < 0 {
			que = "adelantado"
		}
		e.Aviso = fmt.Sprintf("El reloj de este ordenador va %s %s. Ponlo en hora para no perder tareas.", cuanto(d.Abs()), que)
	}
	if activas == 0 && n.puertas.fechaMala() {
		e.Aviso = "Puede que la fecha o la hora de este ordenador estén mal. Ponlas bien: así no me dejan entrar en la red."
	}
	return e
}

// cuanto dice una duración como la diría una persona.
func cuanto(d time.Duration) string {
	switch {
	case d < 2*time.Minute:
		return fmt.Sprintf("%d segundos", int(d.Seconds()))
	case d < 2*time.Hour:
		return fmt.Sprintf("%d minutos", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d horas", int(d.Hours()))
	}
	return fmt.Sprintf("%d días", int(d.Hours()/24))
}

func siHay(antes, s string) string {
	if s == "" {
		return ""
	}
	return antes + s
}

// Pausar deja de gastar procesador enseguida. La tarea en marcha se queda quieta: si se reanuda a
// tiempo, sigue; si no, no se entrega. Lo ya terminado sí se entrega.
func (n *Nodo) Pausar(motivo string) {
	if n.taller.pausar(true, motivo) {
		n.mu.Lock()
		n.pausaIni = n.ahora()
		n.mu.Unlock()
		n.reg.Info("en pausa", "motivo", motivo)
	}
}

// Seguir reanuda el trabajo.
func (n *Nodo) Seguir() {
	if n.taller.pausar(false, "") {
		n.mu.Lock()
		n.pausaIni = time.Time{}
		n.mu.Unlock()
		n.reg.Info("sigo trabajando")
		n.despertar()
	}
}

func sistema() string { return runtime.GOOS + "/" + runtime.GOARCH }

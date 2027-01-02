package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/app"
	"colmena/interno/asiento"
	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/cuidador"
	"colmena/interno/descarga"
	"colmena/interno/examenes"
	"colmena/interno/libro"
	"colmena/interno/mejoras"
	"colmena/interno/motor"
	"colmena/interno/nacer"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/simulacro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"
	"colmena/web"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["servidor"] = orden{"lleva una puerta de entrada y, si tiene sus claves, puestos, árbitro y equipo que contesta", correrServidor}
	ordenes["diagnostico"] = orden{"pide a un servidor sus números y su registro, con una clave de administrador", correrDiagnostico}
}

// correrDiagnostico pregunta a una puerta cómo está. La petición va firmada, vale un minuto y solo para
// esa puerta. La respuesta no lleva preguntas de nadie ni direcciones de internet.
func correrDiagnostico(ctx context.Context, args []string) error {
	op := opciones("diagnostico")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	base := op.String("puerta", "", "dirección de la puerta, p. ej. https://1-2-3-4.sslip.io")
	fichero := op.String("clave-fichero", "", "fichero con la clave de administrador en hexadecimal")
	if err := leer(op, args); err != nil {
		return err
	}
	if *base == "" || *fichero == "" {
		return malUso("faltan --puerta y --clave-fichero")
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	k, err := leerClave(*fichero, false)
	if err != nil {
		return err
	}
	c := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	ctx, fin := context.WithTimeout(ctx, 40*time.Second)
	defer fin()
	s, err := enlace.Hola(ctx, c, *base, strings.ToLower(red.Contratos.Liquidador), time.Now)
	if err != nil {
		return fmt.Errorf("esa puerta no saluda bien: %w", err)
	}
	q, err := puerta.FirmarDiag(func(t string, v any) (tipos.Sobre, error) { return sobre.Cerrar(k, t, v) }, strings.ToLower(red.Contratos.Liquidador), s.Dir, time.Now().Add(s.Desfase))
	if err != nil {
		return err
	}
	var r map[string]any
	if _, err := enlace.PedirBytes(ctx, c, http.MethodPost, s.URL+"/v1/diag", q, &r, 8<<20); err != nil {
		return err
	}
	diario, _ := r["diario"].([]any)
	delete(r, "diario")
	b, _ := json.MarshalIndent(r, "", " ")
	fmt.Println(string(b))
	for _, l := range diario {
		fmt.Println(l)
	}
	return nil
}

// opcionesServidor de «red servidor». Sin opciones: puerta pública con certificado para su dirección, y
// los puestos cuyas claves estén en la carpeta de datos.
type opcionesServidor struct {
	maquina
	red             perfil.Red
	datos           string
	escucha, local  string
	nombres         []string
	ip              string
	ficheros        []string
	web             string
	manifiesto      string
	arbitro         bool
	contesta        bool
	sinRecargas     bool
	carteras        []string // carpetas de carteras cuya cuenta puede ocupar un puesto
	pedirSillas     bool
	vetar           bool     // vetar las acciones del Fondo que no conozca
	cerrarVacias    bool     // ver asiento.Config
	mesas           []string // dónde preguntar por carreras, además de las mesas de red.json
	registros       int64    // disco que se presta para los registros de lo que se enseña, en bytes; negativo = lo decide el programa, 0 = nada
	sinCarreras     bool     // no abrir carreras ni seguir las de otros
	mejorasSolas    bool     // firmar sin preguntar las mejoras del modelo que lo cumplen todo
	notasSolas      bool     // poner sin preguntar la nota de cada semana, con los exámenes de quienes enseñan
	puertoMesa      int      // en qué puerto escucha la mesa de la carrera
	urlMesa         string   // cómo se llega a ella desde fuera; vacío = la dirección de este servidor y ese puerto
	url             string   // con qué dirección se llega a este servidor desde fuera
	otras           []string // otras puertas conocidas, además de las de red.json
	anunciarse      string   // nombre con el que se apunta en el contrato Registro
	administradores []string
	responsable     string
	contacto        string // con --contesta y sin estar en red.json: a quién escribir
	pais            string
	detalle         bool
}

func correrServidor(ctx context.Context, args []string) error {
	op := opciones("servidor")
	var o opcionesServidor
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos y claves")
	op.Bool("puerta", true, "llevar una puerta de entrada (siempre; se admite por claridad)")
	op.StringVar(&o.escucha, "escucha", "", "dirección:puerto sin cifrar, p. ej. 127.0.0.1:8101; solo en esta máquina o en la red de pruebas local")
	op.StringVar(&o.local, "local", "", "dirección local de salud (127.0.0.1:8088 si el servidor es público)")
	nombres := op.String("nombres", "", "nombres de internet para el certificado, separados por comas; vacío = los de su dirección")
	op.StringVar(&o.ip, "ip", "auto", "dirección pública con certificado propio de 6 días; auto = la de esta máquina, no = ninguna")
	ficheros := op.String("ficheros", "", "carpeta con el manifiesto, la campaña y el banco; vacío = la carpeta de datos")
	op.StringVar(&o.web, "web", "", "carpeta con ficheros que mandan sobre la página incluida")
	op.StringVar(&o.manifiesto, "manifiesto", "", "fichero con el manifiesto del modelo, si no está en --ficheros")
	op.BoolVar(&o.arbitro, "arbitro", false, "arrancar la IA para repetir trabajos como árbitro")
	op.BoolVar(&o.contesta, "contesta", false, "arrancar la IA para contestar a personas; si este servidor no está en red.json, hacen falta también --responsable, --contacto y --pais")
	op.BoolVar(&o.sinRecargas, "sin-recargas", false, "no entregar recargas de otras personas; sin esto, la cartera de servicio paga su comisión, con límites")
	carteras := op.String("cartera", "", "carpetas de carteras, separadas por comas, además de las que haya en la carpeta «carteras» de los datos: si su cuenta ocupa uno de los nueve puestos, este servidor lo lleva")
	op.BoolVar(&o.pedirSillas, "pedir-sillas", false, "pide y ocupa sin preguntar un puesto que haya quedado libre, uno por cartera: las de --cartera y las que haya en la carpeta «carteras» de los datos")
	op.BoolVar(&o.vetar, "vetar-lo-que-no-conozca", false, "los puestos de este servidor vetan, un día después de verla, cualquier acción del Fondo que su dueño no haya permitido")
	op.BoolVar(&o.cerrarVacias, "cerrar-vacias", false, "cerrar las semanas sin trabajo aunque otros puestos no dejen pagar una anterior que sí lo tiene. Esas ya no se pagarían nunca y, mientras se haga, solo la mayoría del trabajo podrá cambiar a quien lo impide, y puede que ni ella si es gente que lleva pocas semanas. Lo decide una persona")
	mesas := op.String("mesas", "", "direcciones de mesas en las que se enseña al modelo, separadas por comas, además de las de red.json: los puestos de este servidor copian y comprueban sus registros")
	solas := op.String("mejoras-solas", "", "si o no: los puestos de este servidor firman, sin que se los permitas uno a uno, los cambios de la IA que lo cumplen todo: lo aprendido en una carrera que han comprobado, con una nota aprobada que diga que mejora lo de ahora, o una aspirante que ha superado a la IA de la red. Con «no», los paran, como cualquier decisión que no les permitas. Vacío = sí, en todas las redes")
	deNotas := op.String("notas-solas", "", "si o no: los puestos de este servidor ponen la nota de cada semana sin que se la permitas: reparten el examen por sorteo entre la gente que ya solía enseñar, corrigen lo que contesta y firman solo la que sale de ahí. De ella depende cuánto se crea por enseñar. Con «no», las paran, como cualquier decisión que no les permitas. Vacío = sí, en todas las redes")
	op.BoolVar(&o.sinCarreras, "sin-carreras", false, "no llevar ninguna carrera de las que enseñan al modelo. Sin esto, si este servidor tiene algún puesto y en la red se paga por enseñar, abre una cuando le toque y copia las de los demás; hacen falta 4 GB de memoria y 20 GB libres")
	registros := op.String("registros", "", "cuánto disco se presta para guardar los registros de lo que se enseña, aunque este servidor no lleve ningún puesto: 10GB, 500MB o no. Con ellos se les paga a quienes enseñaron, también si desaparecen todos los que los guardaban. Vacío = la mitad de lo libre, o la cuarta parte si además contesta")
	op.IntVar(&o.puertoMesa, "puerto-mesa", puertoMesaNormal, "en qué puerto escucha la mesa de la carrera; tiene que poder entrarse desde internet")
	op.StringVar(&o.urlMesa, "url-mesa", "", "cómo se llega desde internet a la mesa de la carrera, si no es por la dirección de este servidor y --puerto-mesa: http://IP:PUERTO")
	op.StringVar(&o.url, "url", "", "dirección con la que otros llegan a este servidor, si no es la de su certificado; p. ej. https://red.ejemplo")
	otras := op.String("otras-puertas", "", "otras puertas de la red, separadas por comas, además de las de red.json")
	op.StringVar(&o.anunciarse, "anunciar", "", "nombre de internet de esta puerta, p. ej. puerta.ejemplo.org: pide su certificado y, cuando por él se entra aquí, lo apunta en la lista pública de la red para que cualquiera la encuentre. Cuesta una comisión pequeña, que paga la cuenta de servicio, y se renueva solo")
	admin := op.String("administradores", "", "direcciones que pueden pedir el diagnóstico firmado, separadas por comas")
	op.StringVar(&o.responsable, "responsable", "", "quién lleva este servidor, para la página Estado")
	op.StringVar(&o.contacto, "contacto", "", "con --contesta: cómo escribir a quien responde de lo que contesta, un correo o una página")
	op.StringVar(&o.pais, "pais", "", "país donde está, dos letras")
	op.BoolVar(&o.detalle, "detalle", false, "escribir también los detalles técnicos")
	o.maquina.opciones(op)
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	var err error
	if o.registros, err = leerRegistros(*registros); err != nil {
		return malUso("%v", err)
	}
	if o.red, err = abrirRed(*rutaRed); err != nil {
		return err
	}
	if o.datos, err = carpetaDatos(*datos); err != nil {
		return err
	}
	if o.mejorasSolas = *solas != "no"; !slices.Contains([]string{"", "si", "no"}, *solas) {
		return malUso("--mejoras-solas es si o no")
	}
	if o.notasSolas = *deNotas != "no"; !slices.Contains([]string{"", "si", "no"}, *deNotas) {
		return malUso("--notas-solas es si o no")
	}
	if o.anunciarse, err = leerAnunciar(o.anunciarse); err != nil {
		return err
	}
	o.nombres, o.administradores, o.mesas = porComas(*nombres), porComas(*admin), porComas(*mesas)
	if o.ficheros = porComas(*ficheros); len(o.ficheros) == 0 {
		o.ficheros = []string{o.datos}
	}
	if err := o.leerSillas(porComas(*carteras), porComas(*otras)); err != nil {
		return err
	}
	if o.escucha != "" {
		h, _, err := net.SplitHostPort(o.escucha)
		if err != nil {
			return malUso("--escucha debe ser dirección:puerto")
		}
		a := net.ParseIP(h)
		if (a == nil || !a.IsLoopback()) && o.red.Perfil.Nombre != "local" {
			return malUso("--escucha sin cifrar solo se admite en esta máquina (127.0.0.1); para servir a otros hace falta el certificado")
		}
	} else if o.local == "" {
		o.local = "127.0.0.1:8088"
	}
	s, err := nuevoServidor(ctx, o)
	if err != nil {
		return err
	}
	return s.correr(ctx)
}

func porComas(s string) []string {
	var r []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			r = append(r, x)
		}
	}
	return r
}

type servidor struct {
	o      opcionesServidor
	reg    *slog.Logger
	diario *diario
	claves *claves.Claves
	azar   azar.Fuente
	cadena *cadenaPerezosa
	puerta *puerta.Puerta
	sil    *vivas.Seguidor // quién ocupa cada puesto y dónde está
	gestor *gestorSillas   // los puestos de este servidor
	// las versiones del programa que da la puerta; nil si la red no tiene Registro
	custodia *versiones.Custodia
	// lo que ha aprendido la red, que también da la puerta; nil si la red no tiene Registro
	aprendido  *mejoras.Custodia
	examenes   *examenes.Guarda // los de cada semana, que contestan los ordenadores que enseñan; nil si este servidor no pone notas
	corrige    corrector        // nil: el programa de la red. Para probarlo
	vistas     notasVistas      // las notas aprobadas de cada semana
	enRegistro notasRegistradas // y las que constan en el Registro, se tengan o no
	memoria    memoria          // lo que se le ha querido sumar al modelo
	fondo      delFondo         // lo que han decidido los puestos
	// puertas apuntadas en el contrato Registro
	registradas puertasRegistradas
	enMarcha    chan struct{}            // cerrado cuando los puertos están abiertos
	dice        pizarra                  // lo que sale en «red servicio ver»
	ip          string                   // su dirección pública, si se sabe
	cifrada     func(nombre string) bool // si ya tiene el certificado de ese nombre; nil = el cifrado no lo pone este servidor
	vig         *vigencias.Seguidor
	traer       vigencias.Traer // un fichero de la red por su sha256, de esta puerta o de las demás
	ia          *iaDeTodos
	notas       carreras.Memoria   // las notas que ya ha mirado algún puesto de este servidor
	azares      *carreras.Azares   // el azar público con el que se comprueban las carreras
	bajadas     *vigencias.Bajadas // lo que se baja por su sha256, una vez para todo el servidor
	sinMesa     atomic.Bool        // este servidor no lleva ninguna mesa: no puede, o no quiere su dueño
	ias         atomic.Pointer[[]unaIA]
	mux         *http.ServeMux
	limites     *puerta.Defensa
}

// piezaPuesto es lo que el servidor necesita de un puesto (interno/asiento).
type piezaPuesto interface {
	Rutas() http.Handler
	Correr(ctx context.Context) error
	Cuentas(ctx context.Context, dir string) (any, error)
	Epocas(ctx context.Context) (any, error)
	CarreraVale(ctx context.Context, id, apunte string) error
	ParaSeguir(ctx context.Context, semana uint32, suyas ...string) (carrera, huella string, paso int, ok bool)
	UltimoPagado(ctx context.Context, carrera string) string
	Examinado(ctx context.Context, carrera string) string
	ParaExaminar(ctx context.Context, e uint32, hora int64, sabido ...int64) (*asiento.Examinable, error)
	Examinar(ctx context.Context, e uint32, hora int64, carrera, apunte string, sabido ...int64) (*asiento.Examinable, error)
	ExaminarAspirante(ctx context.Context, e uint32, hora int64, aspirante, carrera, apunte string, sabido ...int64) (*asiento.DeAspirante, error)
	VaAntes(ctx context.Context, e uint32, aspirante string, una, otra asiento.Examinable) (bool, error)
	LasQueCompiten(ctx context.Context, e uint32, hora int64) ([]asiento.Compite, error)
	AspirantesYPendientes(ctx context.Context, e uint32, hora int64, sabido ...int64) (l []asiento.DeAspirante, pendientes []string, err error)
	Ensenaban(e uint32) *libro.Ensenaban
	HistoriaDeEnsenar(ctx context.Context, e uint32) (*libro.Ensenaban, error)
	Conocen(ctx context.Context, e uint32) ([]libro.DePuesto, error)
	UltimoPaso(r *premios.Registros, e uint32, hora int64) *premios.Apunte
	Atras(id, apunte, huella string, f func(huella string) (sigue bool)) error
	Vecino(i int, h http.Handler)
	Avisar(asunto, texto string)
	Cerrar() error
}

// confPuesto es lo que un puesto recibe del servidor.
type confPuesto struct {
	numero     int
	clave      *ecdsa.PrivateKey
	red        perfil.Red
	datos      string
	reglas     *libro.Reglas
	vigencias  *vigencias.Seguidor
	azar       azar.Fuente
	cadena     cadena.Cadena
	presente   func(ctx context.Context) (string, error)
	motor      func(*libro.Trabajo) motor.Motor // solo en un puesto del servidor: hace de árbitro
	arbitro    *ecdsa.PrivateKey                // su clave, si está en red.json
	puestos    func() []*ecdsa.PrivateKey       // las de los puestos de este servidor
	sillas     *vivas.Seguidor
	vecinos    map[int]http.Handler
	vacias     bool             // cerrar las semanas sin trabajo pase lo que pase
	carreras   *carreras.Guarda // los registros de las que enseñan al modelo; nil si en esta red no se paga por eso
	aspirantes aspirantes.Fuente
	traer      vigencias.Traer
	registro   *slog.Logger
}

func nuevoServidor(ctx context.Context, o opcionesServidor) (*servidor, error) {
	s := &servidor{o: o, diario: &diario{max: 500}, enMarcha: make(chan struct{}), mux: http.NewServeMux()}
	nivel := slog.LevelInfo
	if o.detalle {
		nivel = slog.LevelDebug
	}
	s.reg = slog.New(callaAlApagar{slog.NewTextHandler(io.MultiWriter(os.Stderr, s.diario), &slog.HandlerOptions{Level: nivel}), ctx})
	local := o.red.Perfil.Nombre == "local"
	cl, copia, err := s.o.maquina.abrir(o.datos, nil, func(t string, err error) { s.reg.Error(t, "error", err) })
	if err != nil {
		return nil, err
	}
	s.claves = cl

	// Averías a propósito: solo existen mientras el cuidador deja el fichero «simulacro».
	av := simulacro.Nueva(filepath.Join(o.datos, "simulacro"))
	if s.azar, err = enlace.AbrirAzar(o.red); err != nil {
		return nil, err
	}
	s.azares = &carreras.Azares{Fuente: s.azar, Fichero: filepath.Join(s.carpetaRed(), ficheroAzares)}
	if d, es := s.azar.(*azar.Drand); es {
		d.HTTP.Transport = av.Azar(d.HTTP.Transport)
	}
	primero := ""
	if len(o.red.RPC) > 0 {
		if u, err := url.Parse(o.red.RPC[0]); err == nil {
			primero = u.Host
		}
	}
	cadena.EnvolverTransporte = func(rt http.RoundTripper) http.RoundTripper { return av.Cadena(rt, primero) }
	s.cadena = &cadenaPerezosa{red: o.red, clave: s.claves.Servicio, reg: s.reg}

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return nil, err
	}
	var disco http.FileSystem = soloEstos{o.datos, ficherosPublicos}
	if o.web != "" {
		disco = http.Dir(o.web)
	}
	// Si su dueño no dice qué se puede bajar, la última versión aprobada por los puestos, de esta misma puerta.
	disco = enOrden{disco, soloEstos{s.carpetaVersiones(), []string{"/" + versiones.Descargas}}}
	if err := s.seguirSillas(ctx); err != nil {
		return nil, err
	}
	s.traer = func(ctx context.Context, sha, donde string) ([]byte, error) {
		if s.puerta != nil && donde == "" {
			if b, hay := s.puerta.Fichero(sha); hay {
				return b, nil
			}
		}
		return s.bajadas.Traer(ctx, sha, donde)
	}
	s.bajadas = &vigencias.Bajadas{HTTP: enlace.NuevoHTTP(local), Puertas: s.sil.Puertas, Dir: filepath.Join(s.carpetaRed(), "bajadas"), Vive: ctx, Espera: 90 * time.Second}
	s.vig = vigencias.NuevoSeguidor(o.red, s.cadena, s.traer, carpetaVigencias(o.datos, o.red), s.reg)
	if s.gestor, err = nuevoGestor(s); err != nil {
		return nil, err
	}
	base := filepath.Join(s.carpetaRed(), "base")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	guardar := func(sha string, b []byte) {
		ruta := filepath.Join(base, sha)
		err := os.WriteFile(ruta+".nuevo", b, 0o644)
		if err == nil {
			err = os.Rename(ruta+".nuevo", ruta)
		}
		if err != nil {
			s.reg.Warn("no puedo guardar en el disco un fichero de la red; si se reinicia este servidor habrá que volver a pedirlo", "error", err)
		}
	}
	// La primera puerta de una red nueva no tiene a quién pedirle el vocabulario del modelo: lo pone el programa.
	if v := strings.ToLower(o.red.Perfil.Ensenar.Vocabulario); v != "" {
		if _, err := os.Stat(filepath.Join(base, v)); err != nil {
			if b, err := vocabularioPropio(v); err == nil {
				guardar(v, b)
			}
		}
	}
	cp := puerta.Config{Modelo: func() string { return modeloDeAhora(s.vig) }, Red: o.red, Clave: s.claves.Puerta, Version: version, Ficheros: append(slices.Clone(o.ficheros), base), Guardar: guardar, Web: http.FS(dist), WebDisco: disco,
		Semanas: s.cadena.Semanas, Azar: s.azar, Sillas: s.sil, Registro: s.reg, Diario: s.diario.lineas, Maquina: maquinaDe(o.datos), Administradores: o.administradores, Responsable: o.responsable, Pais: o.pais}
	if !o.sinRecargas {
		cp.Recargas = &puerta.ConfigRecargas{Cadena: s.cadena, Moneda: s.cadena.paraRecargar, Comision: s.comisionLibre}
	}
	// Con un puesto en casa, las cuentas y las épocas se leen de él.
	cp.Cuentas = func(ctx context.Context, dir string) (any, error) {
		if p := s.gestor.uno(); p != nil {
			return p.Cuentas(ctx, dir)
		}
		return nil, puerta.ErrSinPuesto
	}
	cp.Epocas = func(ctx context.Context) (any, error) {
		if p := s.gestor.uno(); p != nil {
			return p.Epocas(ctx)
		}
		return nil, puerta.ErrSinPuesto
	}
	cp.Aspirantes, cp.AspirantesEnUso = filepath.Join(s.carpetaRed(), "aspirantes"), func() (l []string) {
		if g := s.gestor.registros(); g != nil {
			for _, u := range g.Todas() {
				l = append(l, u.Conf.Aspirante)
			}
		}
		return l
	}
	cp.Ensenan = func() ([]common.Address, int, int64) {
		if g := s.gestor.registros(); g != nil {
			return g.Ensenando(time.Now())
		}
		return nil, 0, 0
	}
	if s.o.red.Perfil.Ensenar.Parte > 0 {
		cp.Ias = func() any { return s.ias.Load() }
		cp.Cuadernos, cp.Semana = s.carpetaCuadernos(), func() uint32 {
			return uint32(max(0, time.Now().Unix()-s.o.red.Contratos.Genesis) / s.o.red.Perfil.Epoca())
		}
	}
	s.puerta, err = puerta.Nuevo(cp)
	if err != nil {
		return nil, err
	}
	s.registradas.conPuerta(s.puerta)
	s.abrirCustodia()
	s.abrirAprendido()
	s.abrirExamenes()
	if f := s.puerta.FaltanFicheros(); len(f) > 0 {
		s.reg.Info("aquí faltan ficheros de la red: los copio de otra puerta", "faltan", strings.Join(f, ", "))
	}
	mirarModelos(ctx, s.vig, s.reg)
	s.ofrecerVigencias()
	s.vig.AlCambiar(s.ofrecerVigencias)
	if o.arbitro || o.contesta {
		s.ia = nuevaIADeTodos(o.red, o.datos, o.manifiesto, func(sha string) (l [][]byte) {
			if b, hay := s.puerta.Fichero(sha); hay {
				l = append(l, b)
			}
			return l
		}, s.reg)
	}
	if err := s.gestor.revisar(ctx); err != nil {
		if len(o.carteras) == 0 {
			s.cerrar()
			return nil, err
		}
		s.reg.Warn("no puedo abrir todavía un puesto de este servidor; lo vuelvo a intentar", "error", err)
	}
	s.limites = puerta.NuevaDefensa(local, s.reg)
	for n := range tipos.NumPuestos { // los que lleve en cada momento: pueden cambiar sin reiniciar
		pre := fmt.Sprintf("/a%d", n+1)
		s.mux.Handle(pre+"/", http.StripPrefix(pre, s.limites.Poner(s.gestor.rutas(n))))
	}
	if s.o.codigo != "" {
		s.mux.Handle("GET /v1/alta", s.limites.Poner(cuidador.RutaAlta(s.o.id, s.o.codigo, s.claves)))
	}
	if copia != nil {
		s.mux.Handle("GET /"+cuidador.FicheroCopia, s.limites.Poner(cuidador.RutaCopia(s.o.codigo, copia)))
	}
	s.mux.Handle("GET "+nacer.Ruta, s.limites.Poner(darPapeles(append(slices.Clone(o.carteras), o.datos)))) // también la de su carpeta: quien se presenta con el servidor ya encendido no tiene que reiniciarlo
	for _, r := range []string{"GET /v1/carreras", "GET /v1/carrera/"} {
		s.mux.Handle(r, s.limites.Poner(http.HandlerFunc(s.darRegistros)))
	}
	s.mux.Handle("/", s.puerta.Rutas())
	return s, nil
}

// maquinaDe dice, en megas, qué disco y qué memoria tiene y le queda a este ordenador. A un servidor no se puede entrar: es la forma de verlo.
func maquinaDe(datos string) func() any {
	return func() any {
		m := map[string]uint64{}
		if n, err := descarga.Total(datos); err == nil {
			m["disco"] = n >> 20
		}
		if n, err := descarga.Libre(datos); err == nil {
			m["disco_libre"] = n >> 20
		}
		b, _ := os.ReadFile("/proc/meminfo") // solo en Linux, que es lo que llevan los servidores
		for l := range strings.Lines(string(b)) {
			c := strings.Fields(l)
			if len(c) < 2 {
				continue
			}
			nombre, es := map[string]string{"MemTotal:": "memoria", "MemAvailable:": "memoria_libre", "SwapTotal:": "aparte", "SwapFree:": "aparte_libre"}[c[0]]
			if n, err := strconv.ParseUint(c[1], 10, 64); es && err == nil {
				m[nombre] = n >> 10
			}
		}
		return m
	}
}

func contieneDir(l []string, k *ecdsa.PrivateKey) bool {
	d := sobre.Dir(crypto.PubkeyToAddress(k.PublicKey))
	return slices.ContainsFunc(l, func(x string) bool { return strings.EqualFold(x, d) })
}

func (s *servidor) cerrar() {
	s.gestor.cerrar()
	s.registradas.cerrar()
	if s.ia != nil {
		s.ia.Cerrar()
	}
}

func (s *servidor) correr(ctx context.Context) error {
	defer s.cerrar()
	ctx, parar := context.WithCancelCause(ctx)
	defer parar(nil)
	var g sync.WaitGroup
	lanzar := func(que string, f func(context.Context) error) {
		g.Go(func() {
			if err := f(ctx); err != nil && ctx.Err() == nil {
				s.reg.Error("se ha parado una pieza del servidor", "pieza", que, "error", err)
				parar(fmt.Errorf("%s: %w", que, err)) // el sistema vuelve a arrancar el servidor entero
			}
		})
	}
	// Los puertos se abren antes que nada: si están ocupados, se dice y se termina.
	srv := puerta.Servidor(s.mux, s.reg)
	l, dir, err := s.abrirPuertos(ctx)
	if err != nil {
		return err
	}
	servir := func(que string, srv *http.Server, l net.Listener) {
		lanzar(que, func(context.Context) error {
			if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		})
	}
	servir("entrada", srv, l)
	servidores := []*http.Server{srv}
	if s.o.local != "" {
		ll, err := net.Listen("tcp", s.o.local)
		if err != nil {
			return fmt.Errorf("no puedo abrir la dirección local de salud: %w", err)
		}
		m := http.NewServeMux()
		m.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
		sl := &http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
		servir("salud", sl, ll)
		servidores = append(servidores, sl)
	}
	lanzar("puerta", s.puerta.Correr)
	s.gestor.ponerBases(s.bases(dir))
	if b := s.bases(dir); len(b) > 0 {
		s.puerta.Soy(b[0])
	}
	close(s.enMarcha)
	lanzar("sillas", s.sil.Correr)
	lanzar("puestos", s.gestor.correr)
	lanzar("decisiones", s.gestor.decidir)
	lanzar("examenes", s.gestor.examinar)
	lanzar("vigencias", s.vig.Correr)
	lanzar("versiones", s.guardarVersiones)
	lanzar("aprendido", s.guardarAprendido)
	if s.o.red.Perfil.Ensenar.Parte > 0 {
		g.Go(func() { s.contarIAs(ctx) })
		g.Go(func() { s.hacerCuadernos(ctx) })
	}
	g.Go(func() { s.llevarCarreras(ctx) }) // si no puede, lo demás sigue
	g.Go(func() { s.guardarRegistros(ctx) })
	g.Go(func() {
		conservar(ctx, s.o.datos, s.o.red, s.sil.Cadena(), enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), s.sil.Puertas, func(n int) {
			s.reg.Info("los puestos no tenían las cuentas de unas épocas pagadas: se las he dado", "epocas", n)
		})
	})
	if s.ia != nil {
		guarda := time.Duration(0)
		if s.o.arbitro {
			guarda = guardaArbitro(s.o.red)
		}
		g.Go(func() { adelantar(ctx, s.vig, s.o.red, s.o.datos, guarda, s.ia, s.reg) })
	}
	if s.ia != nil && !s.o.contesta {
		g.Go(func() { s.ia.abrirYa(ctx, s.ia.tareas(modeloDeAhora(s.vig))) })
	}
	if s.o.contesta {
		if err := s.contestar(ctx, dir, &g); err != nil {
			return err
		}
	}
	s.reg.Info("servidor en marcha", "version", version, "perfil", s.o.red.Perfil.Nombre, "entrada", dir, "puestos", s.gestor.cuantas(), "aviso", s.o.red.Perfil.Aviso)
	entradas := strings.Join(s.bases(dir), ", ")
	if entradas == "" {
		entradas = dir
	}
	s.dice.di("Se entra por " + entradas + ".")
	if s.o.anunciarse != "" {
		lanzar("anuncio", func(ctx context.Context) error { return s.mantenerAnuncio(ctx, entradas) })
	}

	<-ctx.Done()
	s.reg.Info("apagando con orden")
	s.puerta.Cerrar() // quien espera una respuesta sigue por otra puerta
	fin, soltar := context.WithTimeout(context.Background(), 10*time.Second)
	defer soltar()
	for _, x := range servidores {
		if x.Shutdown(fin) != nil {
			x.Close()
		}
	}
	hecho := make(chan struct{})
	go func() { g.Wait(); close(hecho) }()
	select {
	case <-hecho:
	case <-time.After(20 * time.Second):
		s.reg.Warn("alguna pieza ha tardado demasiado en parar")
	}
	if c := context.Cause(ctx); c != nil && !errors.Is(c, context.Canceled) {
		return c
	}
	return nil
}

func (s *servidor) avisarCertificado(nombre, texto string) { s.avisar("certificado de "+nombre, texto) }

// avisar cuenta algo que tiene que mirar quien lleva este servidor, y lo quita cuando ya está (texto vacío). Si lleva algún puesto, sale en la página Estado, y él lo escribe además en el registro.
func (s *servidor) avisar(asunto, texto string) {
	s.dice.aviso(asunto, texto)
	if p := s.gestor.uno(); p != nil {
		p.Avisar(asunto, texto)
	} else if texto != "" {
		s.reg.Warn(texto)
	}
}

func (s *servidor) abrirPuertos(ctx context.Context) (net.Listener, string, error) {
	if s.o.escucha != "" {
		l, err := net.Listen("tcp", s.o.escucha)
		if err != nil {
			return nil, "", puerta.NoSeAbre(s.o.escucha, err)
		}
		return l, "http://" + l.Addr().String(), nil
	}
	c, suyos, err := s.o.paraCertificado(cuidador.IPPublica)
	if err != nil {
		return nil, "", err
	}
	if c.IP == "" && s.o.ip == "auto" {
		s.reg.Warn("no sé qué dirección de internet tiene este ordenador: solo pido el certificado de sus nombres")
	}
	c.Dir, c.HTTPS, c.HTTP, c.Registro = filepath.Join(s.o.datos, "certificados"), ":443", ":80", s.reg
	c.Avisa = s.avisarCertificado
	l, err := puerta.EscucharTLS(ctx, c)
	if err != nil {
		if errors.As(err, new(puerta.PuertoOcupado)) && os.Getenv("NOTIFY_SOCKET") == "" && slices.ContainsFunc(servicios, func(v unServicio) bool { return v.publico() && v.puesto() }) {
			err = fmt.Errorf("%w. Este ordenador ya lleva una puerta puesta como servicio: si es ella, no hace falta abrir otra. Mírala con %s", err, ordenPara("", "servicio", "ver"))
		}
		return nil, "", err
	}
	s.ip, s.cifrada = c.IP, l.TieneCertificado
	return l, "https://" + strings.Join(suyos, ", https://"), nil
}

// sinDireccion dice qué hacer cuando no se sabe con qué dirección se llega a este ordenador.
func sinDireccion(err error, opcion string) error {
	if errors.Is(err, cuidador.ErrLaLlevaOtro) {
		return fmt.Errorf("no sé con qué dirección de internet se llega a este ordenador, porque la lleva el router o el proveedor. Mírala en la página de tu proveedor y añádela a la orden, con guiones: %s", opcion)
	}
	return fmt.Errorf("este ordenador no tiene conexión a internet ahora mismo (%w). Cuando la tenga, repite la orden", err)
}

// paraCertificado dice para qué nombres y dirección se piden los certificados, y con cuáles se presenta este servidor a los demás. El de --anunciar se pide también, pero con él no se presenta: puede que todavía no lleve aquí.
func (o opcionesServidor) paraCertificado(publica func() (string, error)) (c puerta.ConfigTLS, suyos []string, err error) {
	c.Nombres = slices.Clone(o.nombres)
	switch o.ip {
	case "no", "":
	case "auto":
		ip, err := publica()
		if err != nil && len(c.Nombres) == 0 && o.anunciarse == "" {
			return c, nil, sinDireccion(err, "--nombres 1-2-3-4.sslip.io")
		}
		c.IP = ip
	default:
		c.IP = o.ip
	}
	if len(c.Nombres) == 0 && c.IP != "" {
		c.Nombres = cuidador.NombresIP(c.IP)
	}
	suyos = slices.Clone(c.Nombres)
	if n := o.anunciarse; n != "" && !slices.ContainsFunc(c.Nombres, func(x string) bool { return strings.EqualFold(x, n) }) {
		if c.Nombres = append(c.Nombres, n); len(suyos) == 0 {
			suyos = []string{n}
		}
	}
	return c, suyos, nil
}

// contestar pone en marcha el equipo identificado que responde a personas. dir es la dirección de esta misma puerta: también espera en ella.
func (s *servidor) contestar(ctx context.Context, dir string, g *sync.WaitGroup) error {
	yo := sobre.Dir(crypto.PubkeyToAddress(s.claves.Nodo.PublicKey))
	i := slices.IndexFunc(s.o.red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, yo) })
	if x := sobre.B64.EncodeToString(s.claves.X.PublicKey().Bytes()); i >= 0 && s.o.red.Contestadores[i].ClaveX != x {
		return errors.New("la clave de cifrado de este servidor no es la que dice red.json: nadie podría preguntarle")
	}
	r, err := opcionesResponde{s.o.responsable, s.o.contacto, s.o.pais}.quien(i >= 0)
	if err != nil {
		return err
	}
	mano, err := enlace.LeerPuertas(s.o.datos)
	if err != nil {
		return err
	}
	c := nodo.Config{Red: s.o.red, Datos: filepath.Join(s.o.datos, "contesta"), Clave: s.claves.Nodo, ClaveX: s.claves.X, SoloContesta: true, Responde: r,
		Suyas: s.bases(dir), OtrasPuertas: slices.Concat(s.bases(dir), s.o.otras, mano), Vigencias: s.vig, Azar: s.azar, Registro: s.reg.With("pieza", "contesta")}
	if s.o.red.Contratos.Fin == 0 {
		// En una moneda normal, el 70 % de lo que se gasta en sus respuestas va a la cuenta de este equipo. Se
		// apunta con un alta sin huecos. En un ensayo no hace falta: lo gastado se destruye entero.
		f, err := cartera.FirmarCuenta(s.claves.Nodo, common.HexToAddress(yo))
		if err != nil {
			return err
		}
		c.Cuenta, c.FirmaCuenta = yo, f
	}
	g.Go(func() { contestarSiempre(ctx, c, s.ia, s.reg) })
	return nil
}

// ofrecerVigencias hace que esta puerta dé también los ficheros con los que se trabaja después de los de red.json.
func (s *servidor) ofrecerVigencias() {
	ofrecerCarpeta(s.puerta, carpetaVigencias(s.o.datos, s.o.red), map[string]bool{})
}

// ofrecerCarpeta da los ficheros de una carpeta que se llaman como su sha256, menos los que ya se han mirado. Los grandes no se tienen en la memoria.
func ofrecerCarpeta(p *puerta.Puerta, dir string, vistos map[string]bool) {
	const grande = 4 << 20
	l, _ := os.ReadDir(dir)
	for _, x := range l {
		ruta := filepath.Join(dir, x.Name())
		if i, err := x.Info(); err != nil || !enlace.EsID(x.Name()) || vistos[x.Name()] {
			continue
		} else if i.Size() > grande {
			if descarga.Comprobar(context.Background(), ruta, x.Name(), i.Size()) == nil {
				p.OfrecerDeDisco(x.Name(), ruta, x.Name()[:16])
				vistos[x.Name()] = true
			}
			continue
		}
		if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == x.Name() {
			p.Ofrecer(b)
			vistos[x.Name()] = true
		}
	}
}

// --- Piezas pequeñas ---

// diario guarda las últimas líneas del registro para el diagnóstico firmado.
type diario struct {
	mu  sync.Mutex
	max int
	l   []string
}

func (d *diario) Write(b []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.l = append(d.l, strings.TrimRight(string(b), "\n"))
	if len(d.l) > d.max {
		d.l = slices.Delete(d.l, 0, len(d.l)-d.max)
	}
	return len(b), nil
}

func (d *diario) lineas() []string { d.mu.Lock(); defer d.mu.Unlock(); return slices.Clone(d.l) }

// ficherosPublicos son los únicos de la carpeta de datos que se enseñan. El último lo escribe el cuidador.
var ficherosPublicos = []string{"/descargas.json", "/hechos.json", "/config.json", "/" + cuidador.FicheroOrden}

// soloEstos sirve unos pocos ficheros de una carpeta que contiene también cosas privadas.
type soloEstos struct {
	dir   string
	estos []string
}

func (s soloEstos) Open(n string) (http.File, error) {
	if !slices.Contains(s.estos, n) {
		return nil, fs.ErrNotExist
	}
	return os.Open(filepath.Join(s.dir, filepath.Base(n)))
}

// cadenaPerezosa abre la conexión con los contratos la primera vez que hace falta y la reintenta: un
// servidor arranca, da acuses y atiende preguntas aunque la cadena no conteste.
type cadenaPerezosa struct {
	red   perfil.Red
	clave *ecdsa.PrivateKey
	reg   *slog.Logger
	mu    sync.Mutex
	c     cadena.Cadena
	otra  time.Time
	fallo error

	nombre string // de la moneda, ya leído

	// alQuedarseSin intenta conseguir ETH cuando un envío no se puede pagar; después se repite una vez. nil = no hay de dónde.
	alQuedarseSin func(context.Context, *cadena.ErrSinComision) error
}

func (p *cadenaPerezosa) abrir(ctx context.Context) (cadena.Cadena, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.c != nil {
		return p.c, nil
	}
	if time.Now().Before(p.otra) {
		return nil, p.fallo
	}
	c, err := cadena.Abrir(ctx, p.red, p.clave)
	if err != nil {
		p.fallo, p.otra = fmt.Errorf("no hay conexión con los contratos: %w", err), time.Now().Add(2*time.Second)
		p.reg.Warn("no hay conexión con los contratos; se reintenta", "error", err)
		return nil, p.fallo
	}
	p.c = c
	return c, nil
}

// paraRecargar dice con qué moneda se firma una recarga y cuál es la Caja. Nada de esto cambia nunca.
func (p *cadenaPerezosa) paraRecargar(ctx context.Context) (cartera.Moneda, common.Address, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return cartera.Moneda{}, common.Address{}, err
	}
	x, ok := c.(*cadena.Cliente)
	if !ok {
		return cartera.Moneda{}, common.Address{}, errors.New("conexión a la cadena desconocida")
	}
	p.mu.Lock()
	nombre := p.nombre
	p.mu.Unlock()
	if nombre == "" {
		m, err := x.Moneda(ctx)
		if err != nil {
			return cartera.Moneda{}, common.Address{}, err
		}
		nombre = m.Nombre
		p.mu.Lock()
		p.nombre = nombre
		p.mu.Unlock()
	}
	return cartera.Moneda{CadenaID: p.red.CadenaID, Liquidador: x.Direccion("Liquidador"), Contrato: x.Direccion("Moneda"), Nombre: nombre}, x.Direccion("Caja"), nil
}

func pedirCadena[T any](p *cadenaPerezosa, ctx context.Context, f func(cadena.Cadena) (T, error)) (T, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		var cero T
		return cero, err
	}
	x, err := f(c)
	if sin := (*cadena.ErrSinComision)(nil); p.alQuedarseSin != nil && errors.As(err, &sin) {
		if e := p.alQuedarseSin(ctx, sin); e != nil {
			return x, fmt.Errorf("%w. %w", err, e)
		}
		return f(c)
	}
	return x, err
}

func (p *cadenaPerezosa) Ahora(ctx context.Context) (int64, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (int64, error) { return c.Ahora(ctx) })
}
func (p *cadenaPerezosa) Genesis(ctx context.Context) (int64, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (int64, error) { return c.Genesis(ctx) })
}
func (p *cadenaPerezosa) Dia(ctx context.Context) (int64, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (int64, error) { return c.Dia(ctx) })
}
func (p *cadenaPerezosa) Presupuesto(ctx context.Context, e uint32) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.Presupuesto(ctx, e) })
}
func (p *cadenaPerezosa) Creado(ctx context.Context, e uint32) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.Creado(ctx, e) })
}
func (p *cadenaPerezosa) ProximaEpoca(ctx context.Context) (uint32, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (uint32, error) { return c.ProximaEpoca(ctx) })
}
func (p *cadenaPerezosa) Pendiente(ctx context.Context) (cadena.Pendiente, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (cadena.Pendiente, error) { return c.Pendiente(ctx) })
}
func (p *cadenaPerezosa) UltimaFinalizada(ctx context.Context) (hay bool, e uint32, err error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return false, 0, err
	}
	return c.UltimaFinalizada(ctx)
}
func (p *cadenaPerezosa) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([32]byte, error) { return c.Raiz(ctx, e) })
}
func (p *cadenaPerezosa) Vetos(ctx context.Context, e uint32) (uint32, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (uint32, error) { return c.Vetos(ctx, e) })
}
func (p *cadenaPerezosa) Disponible(ctx context.Context) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.Disponible(ctx) })
}
func (p *cadenaPerezosa) AbiertaEn(ctx context.Context, t int64) (bool, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (bool, error) { return c.AbiertaEn(ctx, t) })
}
func (p *cadenaPerezosa) QuemaDe(ctx context.Context, e uint32, uso *big.Int) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.QuemaDe(ctx, e, uso) })
}
func (p *cadenaPerezosa) Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (cadena.Aprobacion, error) { return c.Aprobado(ctx, que) })
}
func (p *cadenaPerezosa) Acciones(ctx context.Context, desde int) ([]cadena.Anuncio, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([]cadena.Anuncio, error) { return c.Acciones(ctx, desde) })
}
func (p *cadenaPerezosa) Cargado(ctx context.Context, a common.Address) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.Cargado(ctx, a) })
}
func (p *cadenaPerezosa) Asientos(ctx context.Context) ([9]cadena.Asiento, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([9]cadena.Asiento, error) { return c.Asientos(ctx) })
}
func (p *cadenaPerezosa) ResumenInforme(ctx context.Context, i cadena.Informe) ([32]byte, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([32]byte, error) { return c.ResumenInforme(ctx, i) })
}
func (p *cadenaPerezosa) ResumenVeto(ctx context.Context) ([32]byte, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([32]byte, error) { return c.ResumenVeto(ctx) })
}
func (p *cadenaPerezosa) Cobrada(ctx context.Context, e uint32, a common.Address) (bool, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (bool, error) { return c.Cobrada(ctx, e, a) })
}
func (p *cadenaPerezosa) Saldo(ctx context.Context, a common.Address) (*big.Int, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (*big.Int, error) { return c.Saldo(ctx, a) })
}
func (p *cadenaPerezosa) Moneda(ctx context.Context) (cadena.Moneda, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (cadena.Moneda, error) { return c.Moneda(ctx) })
}
func (p *cadenaPerezosa) Publicar(ctx context.Context, i cadena.Informe, f [9][]byte) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Publicar(ctx, i, f) })
}
func (p *cadenaPerezosa) Vetar(ctx context.Context, f [9][]byte) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Vetar(ctx, f) })
}
func (p *cadenaPerezosa) Finalizar(ctx context.Context) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Finalizar(ctx) })
}
func (p *cadenaPerezosa) Cobrar(ctx context.Context, x []cadena.Cobro) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Cobrar(ctx, x) })
}
func (p *cadenaPerezosa) TransferirConFirma(ctx context.Context, de, a common.Address, v *big.Int, desde, hasta int64, num [32]byte, firma []byte) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) {
		return c.TransferirConFirma(ctx, de, a, v, desde, hasta, num, firma)
	})
}
func (p *cadenaPerezosa) Presente(ctx context.Context) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Presente(ctx) })
}
func (p *cadenaPerezosa) Cambios(ctx context.Context) ([]cadena.CambioSilla, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([]cadena.CambioSilla, error) { return c.Cambios(ctx) })
}
func (p *cadenaPerezosa) Candidatos(ctx context.Context) ([9]cadena.Candidato, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) ([9]cadena.Candidato, error) { return c.Candidatos(ctx) })
}
func (p *cadenaPerezosa) Semanas(ctx context.Context, a common.Address) (uint32, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (uint32, error) { return c.Semanas(ctx, a) })
}
func (p *cadenaPerezosa) PuedeAspirar(ctx context.Context, a common.Address, silla int) error {
	c, err := p.abrir(ctx)
	if err != nil {
		return err
	}
	return c.PuedeAspirar(ctx, a, silla)
}
func (p *cadenaPerezosa) Aspirar(ctx context.Context, silla int) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Aspirar(ctx, silla) })
}
func (p *cadenaPerezosa) Ocupar(ctx context.Context, silla int) (string, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (string, error) { return c.Ocupar(ctx, silla) })
}

// conAcciones es lo que solo tiene la cadena de verdad: ver interno/acciones.
func conAcciones[T any](p *cadenaPerezosa, ctx context.Context, f func(*cadena.Cliente) (T, error)) (T, error) {
	return pedirCadena(p, ctx, func(c cadena.Cadena) (T, error) {
		if x, ok := c.(*cadena.Cliente); ok {
			return f(x)
		}
		var cero T
		return cero, errors.New("conexión a la cadena desconocida")
	})
}

func (p *cadenaPerezosa) ResumenAccion(ctx context.Context, a cadena.Accion) ([32]byte, error) {
	return conAcciones(p, ctx, func(c *cadena.Cliente) ([32]byte, error) { return c.ResumenAccion(ctx, a) })
}
func (p *cadenaPerezosa) SePuedeAnunciar(ctx context.Context, a cadena.Accion) error {
	_, err := conAcciones(p, ctx, func(c *cadena.Cliente) (any, error) { return nil, c.SePuedeAnunciar(ctx, a) })
	return err
}
func (p *cadenaPerezosa) ProbarAccion(ctx context.Context, a cadena.Accion) error {
	_, err := conAcciones(p, ctx, func(c *cadena.Cliente) (any, error) { return nil, c.ProbarAccion(ctx, a) })
	return err
}
func (p *cadenaPerezosa) Programar(ctx context.Context, a cadena.Accion, f [9][]byte) (string, error) {
	return conAcciones(p, ctx, func(c *cadena.Cliente) (string, error) { return c.Programar(ctx, a, f) })
}
func (p *cadenaPerezosa) VetarAccion(ctx context.Context, id [32]byte, f [9][]byte) (string, error) {
	return conAcciones(p, ctx, func(c *cadena.Cliente) (string, error) { return c.VetarAccion(ctx, id, f) })
}
func (p *cadenaPerezosa) HacerAccion(ctx context.Context, a cadena.Accion) (string, error) {
	return conAcciones(p, ctx, func(c *cadena.Cliente) (string, error) { return c.HacerAccion(ctx, a) })
}

func leerCampanaDe(b []byte) (c tipos.Campana, err error) {
	if err = json.Unmarshal(b, &c); err != nil {
		err = fmt.Errorf("la campaña no se entiende: %w", err)
	}
	return c, err
}

// abrirPuesto une la pieza de los puestos (interno/asiento) con el servidor.
func abrirPuesto(c confPuesto) (piezaPuesto, error) {
	a, err := asiento.Nuevo(asiento.Config{Clave: c.clave, Red: c.red, Datos: c.datos, Reglas: c.reglas, Vigencias: c.vigencias, Memoria: app.MemoriaTotal(),
		Azar: c.azar, Cadena: c.cadena, Sillas: c.sillas, Presente: c.presente, Motor: c.motor, ClaveArbitro: c.arbitro, Puestos: c.puestos, Vecinos: c.vecinos, CerrarVacias: c.vacias, Carreras: c.carreras, Aspirantes: c.aspirantes, Traer: c.traer, Registro: c.registro})
	if err != nil {
		return nil, err // un *Asiento nulo dentro de la interfaz parecería un puesto que funciona
	}
	return a, nil
}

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
	"strings"
	"sync"
	"time"

	"colmena/interno/app"
	"colmena/interno/asiento"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/cuidador"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/simulacro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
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
	url             string   // con qué dirección se llega a este servidor desde fuera
	otras           []string // otras puertas conocidas, además de las de red.json
	anunciarse      string   // nombre con el que se apunta en el contrato Registro
	administradores []string
	responsable     string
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
	op.BoolVar(&o.contesta, "contesta", false, "arrancar la IA para contestar a personas")
	op.BoolVar(&o.sinRecargas, "sin-recargas", false, "no entregar recargas de otras personas; sin esto, la cartera de servicio paga su comisión, con límites")
	carteras := op.String("cartera", "", "carpetas de carteras, separadas por comas, además de las que haya en la carpeta «carteras» de los datos: si su cuenta ocupa uno de los nueve puestos, este servidor lo lleva")
	op.BoolVar(&o.pedirSillas, "pedir-sillas", false, "pide y ocupa sin preguntar un puesto que haya quedado libre, uno por cartera: las de --cartera y las que haya en la carpeta «carteras» de los datos")
	op.BoolVar(&o.vetar, "vetar-lo-que-no-conozca", false, "los puestos de este servidor vetan, un día después de verla, cualquier acción del Fondo que su dueño no haya permitido")
	op.BoolVar(&o.cerrarVacias, "cerrar-vacias", false, "cerrar las semanas sin trabajo aunque otros puestos no dejen pagar una anterior que sí lo tiene. Esas ya no se pagarían nunca y, mientras se haga, no se podrá cambiar a quien lo impide. Lo decide una persona")
	op.StringVar(&o.url, "url", "", "dirección con la que otros llegan a este servidor, si no es la de su certificado; p. ej. https://red.ejemplo")
	otras := op.String("otras-puertas", "", "otras puertas de la red, separadas por comas, además de las de red.json")
	op.StringVar(&o.anunciarse, "anunciar", "", "nombre de internet de esta puerta: lo apunta en el contrato Registro para que cualquiera la encuentre, y lo renueva")
	admin := op.String("administradores", "", "direcciones que pueden pedir el diagnóstico firmado, separadas por comas")
	op.StringVar(&o.responsable, "responsable", "", "quién lleva este servidor, para la página Estado")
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
	if o.red, err = abrirRed(*rutaRed); err != nil {
		return err
	}
	if o.datos, err = carpetaDatos(*datos); err != nil {
		return err
	}
	o.nombres, o.administradores = porComas(*nombres), porComas(*admin)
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
	// puertas apuntadas en el contrato Registro
	registradas puertasRegistradas
	enMarcha    chan struct{} // cerrado cuando los puertos están abiertos
	ia          *motorFuturo
	mux         *http.ServeMux
	limites     *puerta.Defensa
}

// piezaPuesto es lo que el servidor necesita de un puesto (interno/asiento).
type piezaPuesto interface {
	Rutas() http.Handler
	Correr(ctx context.Context) error
	Cuentas(ctx context.Context, dir string) (any, error)
	Epocas(ctx context.Context) (any, error)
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
	ejercicios []tipos.Ejercicio
	azar       azar.Fuente
	cadena     cadena.Cadena
	presente   func(ctx context.Context) (string, error)
	motor      motor.Motor                // solo en un puesto del servidor: hace de árbitro
	arbitro    *ecdsa.PrivateKey          // su clave, si está en red.json
	puestos    func() []*ecdsa.PrivateKey // las de los puestos de este servidor
	sillas     *vivas.Seguidor
	vecinos    map[int]http.Handler
	vacias     bool // cerrar las semanas sin trabajo pase lo que pase
	registro   *slog.Logger
}

func nuevoServidor(ctx context.Context, o opcionesServidor) (*servidor, error) {
	s := &servidor{o: o, diario: &diario{max: 500}, enMarcha: make(chan struct{}), mux: http.NewServeMux()}
	nivel := slog.LevelInfo
	if o.detalle {
		nivel = slog.LevelDebug
	}
	s.reg = slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, s.diario), &slog.HandlerOptions{Level: nivel}))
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
	if err := s.seguirSillas(ctx); err != nil {
		return nil, err
	}
	if s.gestor, err = nuevoGestor(s); err != nil {
		return nil, err
	}
	cp := puerta.Config{Red: o.red, Clave: s.claves.Puerta, Version: version, Ficheros: o.ficheros, Web: http.FS(dist), WebDisco: disco,
		Sillas: s.sil, Registro: s.reg, Diario: s.diario.lineas, Administradores: o.administradores, Responsable: o.responsable, Pais: o.pais}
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
	s.puerta, err = puerta.Nuevo(cp)
	if err != nil {
		return nil, err
	}
	if f := s.puerta.FaltanFicheros(); len(f) > 0 {
		s.reg.Warn("a esta puerta le faltan ficheros de la red; los demás los pedirán a otra", "faltan", strings.Join(f, ", "))
	}
	if man, hay := s.puerta.Fichero(o.red.Manifiesto); hay && (o.arbitro || o.contesta) {
		m, err := leerManifiestoDe(man)
		if err != nil {
			return nil, err
		}
		s.ia = nuevoMotorFuturo(m)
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
	s.mux.Handle("/", s.puerta.Rutas())
	return s, nil
}

func contieneDir(l []string, k *ecdsa.PrivateKey) bool {
	d := sobre.Dir(crypto.PubkeyToAddress(k.PublicKey))
	return slices.ContainsFunc(l, func(x string) bool { return strings.EqualFold(x, d) })
}

func (s *servidor) cerrar() {
	s.gestor.cerrar()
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
	close(s.enMarcha)
	lanzar("sillas", s.sil.Correr)
	lanzar("puestos", s.gestor.correr)
	lanzar("decisiones", s.gestor.decidir)
	if s.o.anunciarse != "" {
		lanzar("anuncio", s.mantenerAnuncio)
	}
	if s.o.contesta && s.ia == nil {
		man, hay := s.puerta.Fichero(s.o.red.Manifiesto)
		if !hay {
			return errors.New("para contestar hace falta el manifiesto del modelo (--ficheros)")
		}
		m, err := leerManifiestoDe(man)
		if err != nil {
			return err
		}
		s.ia = nuevoMotorFuturo(m)
	}
	if s.ia != nil {
		g.Go(func() { s.arrancarIA(ctx) })
	}
	if s.o.contesta {
		if err := s.contestar(ctx, &g); err != nil {
			return err
		}
	}
	s.reg.Info("servidor en marcha", "version", version, "perfil", s.o.red.Perfil.Nombre, "entrada", dir, "puestos", s.gestor.cuantas(), "aviso", s.o.red.Perfil.Aviso)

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

func (s *servidor) abrirPuertos(ctx context.Context) (net.Listener, string, error) {
	if s.o.escucha != "" {
		l, err := net.Listen("tcp", s.o.escucha)
		if err != nil {
			return nil, "", fmt.Errorf("no puedo abrir %s: %w", s.o.escucha, err)
		}
		return l, "http://" + l.Addr().String(), nil
	}
	c := puerta.ConfigTLS{Dir: filepath.Join(s.o.datos, "certificados"), Nombres: s.o.nombres, HTTPS: ":443", HTTP: ":80", Registro: s.reg}
	switch s.o.ip {
	case "no", "":
	case "auto":
		ip, err := cuidador.IPPublica()
		if err != nil {
			if len(c.Nombres) == 0 {
				return nil, "", fmt.Errorf("no sé qué dirección tiene este servidor (%w); indica un nombre con --nombres", err)
			}
			s.reg.Warn("no pido certificado para la dirección", "motivo", err)
			break
		}
		c.IP = ip
	default:
		c.IP = s.o.ip
	}
	if len(c.Nombres) == 0 && c.IP != "" {
		c.Nombres = cuidador.NombresIP(c.IP)
	}
	l, err := puerta.EscucharTLS(ctx, c)
	return l, "https://" + strings.Join(c.Nombres, ", https://"), err
}

// arrancarIA baja lo que falte y abre el motor sin parar lo demás. Si falla, lo vuelve a intentar.
func (s *servidor) arrancarIA(ctx context.Context) {
	var dentro [][]byte
	if b, hay := s.puerta.Fichero(s.o.red.Manifiesto); hay {
		dentro = append(dentro, b)
	}
	for espera := 10 * time.Second; ; espera = min(2*espera, 10*time.Minute) {
		m, _, err := abrirMotorDeRed(ctx, s.o.datos, s.o.manifiesto, s.o.red, func(t string) { s.reg.Info(t) }, dentro)
		if err == nil {
			s.reg.Info("la IA está en marcha", "motor", m.Info().Motor, "clase", m.Info().Clase)
			s.ia.poner(m)
			return
		}
		if ctx.Err() != nil {
			return
		}
		s.reg.Error("la IA no arranca; el resto del servidor sigue funcionando", "error", err, "reintento", espera.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
}

// contestar pone en marcha el equipo identificado que responde a personas.
func (s *servidor) contestar(ctx context.Context, g *sync.WaitGroup) error {
	yo := sobre.Dir(crypto.PubkeyToAddress(s.claves.Nodo.PublicKey))
	i := slices.IndexFunc(s.o.red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, yo) })
	if i < 0 {
		return errors.New("este servidor no está en la lista de equipos que contestan de red.json")
	}
	if x := sobre.B64.EncodeToString(s.claves.X.PublicKey().Bytes()); s.o.red.Contestadores[i].ClaveX != x {
		return errors.New("la clave de cifrado de este servidor no es la que dice red.json: nadie podría preguntarle")
	}
	c := nodo.Config{Red: s.o.red, Datos: filepath.Join(s.o.datos, "contesta"), Clave: s.claves.Nodo, ClaveX: s.claves.X, SoloContesta: true,
		Motor: s.ia.personas(), Azar: s.azar, Registro: s.reg.With("pieza", "contesta")}
	if s.o.red.Contratos.Fin == 0 {
		// En una moneda normal, el 70 % de lo que se gasta en sus respuestas va a la cuenta de este equipo. Se
		// apunta con un alta sin huecos. En un ensayo no hace falta: lo gastado se destruye entero.
		f, err := cartera.FirmarCuenta(s.claves.Nodo, common.HexToAddress(yo))
		if err != nil {
			return err
		}
		c.Cuenta, c.FirmaCuenta = yo, f
	}
	g.Go(func() {
		if !s.ia.esperar(ctx) {
			return
		}
		for ctx.Err() == nil {
			n, err := nodo.Nuevo(c)
			if err == nil {
				s.reg.Info("contesto preguntas de personas", "equipo", yo)
				err = n.Correr(ctx)
			}
			if ctx.Err() != nil {
				return
			}
			s.reg.Error("el equipo que contesta se ha parado; lo vuelvo a poner en marcha", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
	})
	return nil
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

// motorFuturo es el motor de IA de un servidor: tarda en arrancar y lo comparten el árbitro y quien
// contesta. Las personas van primero.
type motorFuturo struct {
	listo chan struct{}
	info  motor.Info
	mu    sync.Mutex
	r     *app.Reparto
	fin   bool
}

func nuevoMotorFuturo(man tipos.Manifiesto) *motorFuturo {
	i := motor.Info{Motor: man.Motor, Modelo: strings.ToLower(man.Modelo.Sha256), Clase: motor.EsteEquipo().Clase, MaxCtx: 4096}
	if man.Parche != nil {
		i.Parche = strings.ToLower(man.Parche.Sha256)
	}
	return &motorFuturo{listo: make(chan struct{}), info: i}
}

func (m *motorFuturo) poner(x motor.Motor) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fin {
		x.Cerrar()
		return
	}
	m.r, m.info = app.NuevoReparto(x), x.Info()
	close(m.listo)
}

func (m *motorFuturo) esperar(ctx context.Context) bool {
	select {
	case <-m.listo:
		return true
	case <-ctx.Done():
		return false
	}
}

func (m *motorFuturo) Cerrar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.r != nil && !m.fin {
		m.r.Cerrar()
	}
	m.fin = true
}

func (m *motorFuturo) tareas() motor.Motor   { return motorPrestado{m, false} }
func (m *motorFuturo) personas() motor.Motor { return motorPrestado{m, true} }

type motorPrestado struct {
	f       *motorFuturo
	persona bool
}

func (m motorPrestado) con(ctx context.Context, f func(motor.Motor) error) error {
	if !m.f.esperar(ctx) {
		return ctx.Err()
	}
	if !m.persona {
		return f(m.f.r.Tareas())
	}
	x, soltar, err := m.f.r.Persona(ctx)
	if err != nil {
		return err
	}
	defer soltar()
	return f(x)
}

func (m motorPrestado) Info() motor.Info { m.f.mu.Lock(); defer m.f.mu.Unlock(); return m.f.info }
func (m motorPrestado) Fichas(ctx context.Context, t string) (r []int32, err error) {
	err = m.con(ctx, func(x motor.Motor) error { r, err = x.Fichas(ctx, t); return err })
	return r, err
}
func (m motorPrestado) Texto(ctx context.Context, f []int32) (r string, err error) {
	err = m.con(ctx, func(x motor.Motor) error { r, err = x.Texto(ctx, f); return err })
	return r, err
}
func (m motorPrestado) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (r motor.Respuesta, err error) {
	err = m.con(ctx, func(x motor.Motor) error { r, err = x.Generar(ctx, p, cada); return err })
	return r, err
}
func (m motorPrestado) Revisar(ctx context.Context, p motor.Peticion, q motor.Respuesta) (r tipos.Revision, err error) {
	err = m.con(ctx, func(x motor.Motor) error { r, err = x.Revisar(ctx, p, q); return err })
	return r, err
}
func (motorPrestado) Cerrar() error { return nil } // lo cierra el servidor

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
	return f(c)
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

func leerManifiestoDe(b []byte) (m tipos.Manifiesto, err error) {
	if err = json.Unmarshal(b, &m); err != nil {
		err = fmt.Errorf("el manifiesto del modelo no se entiende: %w", err)
	}
	return m, err
}

// abrirPuesto une la pieza de los puestos (interno/asiento) con el servidor.
func abrirPuesto(c confPuesto) (piezaPuesto, error) {
	a, err := asiento.Nuevo(asiento.Config{Clave: c.clave, Red: c.red, Datos: c.datos, Reglas: c.reglas, Ejercicios: c.ejercicios, Campana: c.reglas.Campana, Manifiesto: c.reglas.Manifiesto,
		Azar: c.azar, Cadena: c.cadena, Sillas: c.sillas, Presente: c.presente, Motor: c.motor, ClaveArbitro: c.arbitro, Puestos: c.puestos, Vecinos: c.vecinos, CerrarVacias: c.vacias, Registro: c.registro})
	if err != nil {
		return nil, err // un *Asiento nulo dentro de la interfaz parecería un puesto que funciona
	}
	return a, nil
}

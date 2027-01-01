package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/cliente"
	"colmena/interno/contestadores"
	"colmena/interno/perfil"
	"colmena/interno/puente"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

const puertoPuente = 7789

func init() {
	ordenes["puente"] = orden{"deja usar la IA desde otros programas con el formato de OpenAI", correrPuente}
}

func correrPuente(ctx context.Context, args []string) error {
	op := opciones("puente")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	local := op.Bool("local", false, "contesta la IA de este ordenador: nada sale de él")
	man := op.String("manifiesto", "", "otro modelo: fichero de manifiesto (solo con --local)")
	puerto := op.Int("puerto", puertoPuente, "puerto en 127.0.0.1")
	cola := op.Int("cola", 8, "peticiones que pueden esperar turno; las demás reciben «prueba más tarde»")
	otra := op.Bool("clave-nueva", false, "cambia la clave; la anterior deja de valer (para otro puente que esté abierto, cuando se cierre)")
	pagar := op.Bool("pagar", false, "gasta tus monedas recargadas para que tus preguntas pasen antes en la cola. Quien contesta sabrá qué cartera las hace")
	ajenas := op.Bool("solo-puertas-ajenas", false, "si solo se llega a quien contesta por una puerta suya, no preguntar: sabría también desde qué conexión a internet lo haces")
	responsable := op.String("responsable", "", "quién contesta siempre en este puente: su código, como sale en «red responsables», o el nombre que viene en el programa. Vacío = el que tengas elegido en cada momento o, si no has elegido, el del programa")
	otraPuerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas)")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	if *cola < 0 || *cola > 1000 {
		return malUso("--cola debe estar entre 0 y 1000")
	}
	if *man != "" && !*local {
		return malUso("--manifiesto solo vale con --local")
	}
	if *pagar && *local {
		return malUso("con --local contesta tu ordenador: no hay cola que adelantar")
	}
	if *local && *responsable+*otraPuerta != "" {
		return malUso("con --local contesta tu ordenador: --responsable y --puerta no valen")
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	red, _, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	// Primero el puerto: si está ocupado se sabe antes de arrancar la IA y sin haber cambiado la clave. Otro puente
	// en marcha seguiría aceptando la vieja, y quien la cambia porque se le ha escapado creería que ya no vale.
	l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *puerto))
	if err != nil {
		if *otra {
			return fmt.Errorf("la clave no se ha cambiado: el puerto %d está ocupado. Si es otro puente, ciérralo antes: %w", *puerto, err)
		}
		return fmt.Errorf("el puerto %d está ocupado; elige otro con --puerto: %w", *puerto, err)
	}
	defer l.Close()
	clave, err := clavePuente(dir, *otra)
	if err != nil {
		return err
	}

	var quien puente.Contestador
	var pagador *cliente.Pagador
	aLaVez := 1
	if *local {
		q, cerrar, err := contestadorLocal(ctx, dir, *man, red)
		if err != nil {
			return err
		}
		defer cerrar()
		quien = q
	} else {
		if red == nil {
			return fmt.Errorf("%w. Para usar la IA de este ordenador escribe «red puente --local»", errSinRed)
		}
		if *pagar {
			if pagador, err = pagadorDe(dir, *red); err != nil {
				return err
			}
			pagador.Avisar = func(s string) { log.Print(s) }
			defer pagador.Esperar(20 * time.Second) // que no se quede sin entregar el último vale
		}
		if quien, aLaVez, err = contestadorRed(ctx, dir, *red, *responsable, porComas(*otraPuerta), pagador); err != nil {
			return err
		}
		quien.(*enRed).soloAjenas = *ajenas
	}
	p, err := puente.Nuevo(puente.Config{Clave: clave, Quien: quien, ALaVez: aLaVez, Cola: *cola, Apuntar: func(s string) { log.Print(s) }})
	if err != nil {
		return err
	}
	m, err := quien.Modelo(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Puente listo. Cambia esto en tu programa:\n  base_url = http://127.0.0.1:%d/v1\n  api_key  = %s\n  model    = %s\n", *puerto, clave, m.ID)
	if *local {
		fmt.Println("Contesta la IA de este ordenador: lo que preguntes no sale de él.")
	} else {
		fmt.Printf("Tus preguntas salen de este ordenador y las lee quien contesta: %s. No envíes datos personales de tus clientes. Es gratis y sin garantía.\n", quien.(*enRed).lee)
		if *responsable == "" {
			fmt.Println(conMiOrden("Si eliges a otro con «red responsables elegir» o en el programa, este puente también cambia."))
		}
	}
	if pagador != nil {
		contarPago(ctx, pagador)
	}
	fmt.Println("Hay conversación y respuesta en directo. Todavía no: herramientas, JSON obligatorio ni imágenes.")
	s := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	fin := make(chan struct{})
	go func() {
		defer close(fin)
		<-ctx.Done()
		c, soltar := context.WithTimeout(context.Background(), 5*time.Second)
		defer soltar()
		_ = s.Shutdown(c)
		_ = s.Close()
	}()
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-fin
	return nil
}

var reClavePuente = regexp.MustCompile(`^red-[0-9a-f]{48}$`)

// clavePuente se guarda para que siga valiendo al reiniciar. Solo la puede leer quien usa el programa.
func clavePuente(dir string, otra bool) (string, error) {
	ruta := filepath.Join(dir, "puente.clave")
	if !otra {
		b, err := os.ReadFile(ruta)
		if s := strings.TrimSpace(string(b)); err == nil && reClavePuente.MatchString(s) {
			return s, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	c := puente.ClaveNueva()
	tmp := ruta + ".nueva"
	if err := os.WriteFile(tmp, []byte(c+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("no puedo guardar la clave del puente: %w", err)
	}
	return c, os.Rename(tmp, ruta)
}

// nombreCorto del modelo para la opción "model": minúsculas, números y guiones.
func nombreCorto(man tipos.Manifiesto) string {
	n, _, _ := strings.Cut(man.Modelo.Nombre, "(")
	var b strings.Builder
	guion := false
	for _, c := range strings.ToLower(strings.TrimSpace(n)) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' {
			if guion && b.Len() > 0 {
				b.WriteByte('-')
			}
			guion = false
			b.WriteRune(c)
		} else {
			guion = true
		}
	}
	return b.String()
}

func contestadorLocal(ctx context.Context, dir, man string, red *perfil.Red) (puente.Contestador, func(), error) {
	ia, err := iaLocal(dir, man, red, func(s string) { fmt.Println(s) })
	if err != nil {
		return nil, nil, err
	}
	m, b, err := ia.Manifiesto(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !ia.Listo() {
		visto := int64(-1)
		err := ia.Bajar(ctx, func(motivo string, hechos, total int64) {
			if total <= 0 {
				return
			}
			if p := hechos * 100 / total; motivo == "bajando" && p != visto && p%5 == 0 {
				visto = p
				fmt.Printf("Bajando la IA: %d %%\n", p)
			}
		})
		if err != nil {
			return nil, nil, err
		}
	}
	e, err := ia.Abrir(ctx)
	if err != nil {
		return nil, nil, err
	}
	q := &puente.Local{M: e, Man: m, ID: nombreCorto(m), Manifiesto: sobre.ID(b)}
	return q, func() { _ = e.Cerrar() }, nil
}

// pagadorDe usa la cartera de la carpeta de datos. No crea ninguna: una vacía no serviría para pagar.
func pagadorDe(dir string, red perfil.Red) (*cliente.Pagador, error) {
	k, err := cartera.Abrir(filepath.Join(dir, cartera.Fichero), os.Getenv("RED_CONTRASENA"))
	if err != nil {
		return nil, fmt.Errorf("para pagar hace falta tu cartera: %w", err)
	}
	return cliente.NuevoPagador(red, k.ClaveCuenta())
}

func contarPago(ctx context.Context, p *cliente.Pagador) {
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	cuanto := "no lo sé ahora mismo"
	if n, err := p.Credito(c); err == nil {
		cuanto = cadena.Unidades(n, 4)
	}
	decir("Tus preguntas pasan antes que las que no pagan. Se gasta una moneda por cada 2.000 fichas de respuesta.\nOJO: quien contesta sabrá qué cartera hace cada pregunta que pagues.\nPaga la cuenta %s. Crédito: %s. Para recargar: red cartera recargar CANTIDAD\n", p.Cuenta(), cuanto)
}

// enRed pregunta a los equipos identificados de la red a través de interno/cliente.
type enRed struct {
	c     *cliente.Cliente
	red   perfil.Red
	dir   string
	vig   *vigencias.Seguidor
	ec    string           // el que se pidió con --responsable; vacío = el que tenga elegido la persona al hacer cada pregunta
	lee   string           // quién es, para decirlo
	pagar *cliente.Pagador // nil = sin pagar

	soloAjenas bool // antes sin respuesta que entrar por una puerta de quien contesta

	mu    sync.Mutex
	ahora string // a quién se pregunta desde la última vez que se dijo
}

// dice avisa si la persona ha elegido a otro mientras el puente está abierto: desde ese momento contesta él.
func (e *enRed) dice() {
	h := e.c.Guia().HaElegido()
	switch {
	case e.ec != "":
		return
	case h == nil && len(e.red.Contestadores) == 0:
		return
	case h == nil:
		c := e.red.Contestadores[0]
		h = &contestadores.Elegido{ID: c.Responsable, Nombre: c.Responsable, Contacto: c.Contacto, Pais: c.Pais}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ahora != h.ID {
		e.ahora = h.ID
		log.Printf("has elegido a otro: desde ahora leen tus preguntas y las contestan %s (%s, %s)", h.Nombre, h.Contacto, h.Pais)
	}
}

func (e *enRed) Ruta() string { return "red" }

// Modelo con el que contesta la red en este momento.
func (e *enRed) Modelo(ctx context.Context) (puente.Modelo, error) {
	var m puente.Modelo
	for _, v := range e.vig.Lista().Valen() {
		if v.Desde > e.vig.Turno() {
			break
		}
		r := redCon(e.red, v)
		ia, err := iaLocal(e.dir, "", &r, nil)
		if err != nil {
			return m, err
		}
		man, _, err := ia.Manifiesto(ctx)
		if err != nil {
			return m, err
		}
		antes := m.Antes
		if id := nombreCorto(man); m.ID != "" && m.ID != id {
			antes = append(antes, m.ID)
		}
		m = puente.Modelo{ID: nombreCorto(man), Nombre: man.Modelo.Nombre, Origen: man.Modelo.Origen, Manifiesto: r.Manifiesto, Motor: man.Motor, Antes: antes}
	}
	return m, nil
}

// acordado dice si con ese modelo se puede contestar ahora. Recién cambiado también vale el de antes: la respuesta estaba a medias.
func (e *enRed) acordado(manifiesto string) bool {
	l, t := e.vig.Lista(), e.vig.Turno()
	for _, x := range []uint64{t, t - 1} {
		if v, _ := l.LaDe(x); v.Trabajos[0].Manifiesto == manifiesto {
			return true
		}
	}
	return false
}

func (e *enRed) Responder(ctx context.Context, p puente.Peticion, cada func(string)) (puente.Resultado, error) {
	porque := ""
	e.dice()
	r, err := e.c.Preguntar(ctx, p.Mensajes, cliente.Opciones{MaxFichas: p.MaxFichas, TMil: p.TMil, Responsable: e.ec, Pagar: e.pagar, SoloAjenas: e.soloAjenas, Avisar: func(s cliente.Estado) {
		switch s.Paso {
		case "sin_pagar":
			porque = s.Detalle
			log.Print("esta pregunta va sin pagar: " + s.Detalle)
		case "puerta_suya":
			log.Print("OJO: " + s.Detalle + " Para que no pase nunca: --solo-puertas-ajenas")
		}
	}}, cada)
	x := puente.Resultado{Fin: r.Fin, FichasEntrada: -1, Fichas: r.Fichas, Nodo: r.Nodo, Responsable: r.Responsable, Paga: e.pagar != nil, Pagadas: r.Pagadas, SinPagar: porque}
	if err == nil && r.Modelo != "" && !e.acordado(r.Modelo) {
		// Quien ha contestado dice haber usado otro modelo que el anunciado: no se da por buena.
		return x, errors.New("el equipo que ha contestado usa otro modelo distinto del acordado")
	}
	var f *cliente.Fallo
	if errors.As(err, &f) {
		espera := int((f.Espera + time.Second - 1) / time.Second)
		if espera == 0 {
			espera = 10
		}
		switch {
		case errors.Is(err, cliente.ErrLimite):
			return x, &puente.ErrLimite{Segundos: espera, Texto: f.Detalle}
		case errors.Is(err, cliente.ErrSinEquipos), errors.Is(err, cliente.ErrSinConexion):
			return x, &puente.ErrOcupado{Segundos: espera, Texto: f.Detalle}
		}
		return x, errors.New(f.Detalle)
	}
	return x, err
}

// preguntasALaVez: pocas, para no acaparar los equipos que contestan a todo el mundo.
const preguntasALaVez = 2

// contestadorRed devuelve también cuántas preguntas se hacen a la vez. quien es a quién se pregunta; vacío, el que haya elegido la persona o,
// si no ha elegido, el que viene en red.json.
func contestadorRed(ctx context.Context, dir string, red perfil.Red, quien string, puertas []string, pagar *cliente.Pagador) (puente.Contestador, int, error) {
	g := guiaDe(red, dir, slog.Default())
	g.Apuntar(puertas)
	amplia := conMasPuertas(ctx, red, g)
	c, err := cliente.Con(red, g)
	if err != nil {
		return nil, 0, err
	}
	l := g.Responsables()
	var r contestadores.Responsable
	hay := false
	switch {
	case quien != "":
		r, err = cualEs(l, quien, false)
		if hay = err == nil; !hay {
			return nil, 0, err
		}
		quien = r.ID
	case g.HaElegido() != nil:
		r, hay = g.Elegido()
	case len(red.Contestadores) > 0:
		r, hay = g.Buscar(red.Contestadores[0].Responsable)
	}
	if !hay {
		contarResponsables(l, false)
		return nil, 0, errors.New("di quién quieres que conteste, con --responsable CÓDIGO o con «red responsables elegir»; o prueba «red puente --local»")
	}
	if pagar != nil {
		pagar.ConPuertas(g.Puertas)
	}
	e := &enRed{c: c, red: amplia, dir: dir, vig: seguirModelos(ctx, amplia, dir, slog.Default()), pagar: pagar, ec: quien, ahora: r.ID, lee: fmt.Sprintf("%s (%s, %s)", r.Nombre, r.Contacto, r.Pais)}
	_, err = e.Modelo(ctx)
	return e, preguntasALaVez, err
}

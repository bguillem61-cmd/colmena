package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
)

func (s *servidor) ponerRutas() {
	m := http.NewServeMux()
	s.rutas = m
	m.HandleFunc("GET /", s.fuera)
	m.Handle("GET "+s.camino, http.StripPrefix(strings.TrimSuffix(s.camino, "/"), http.HandlerFunc(s.estatico)))
	m.HandleFunc("GET /entrar", s.entrar)
	m.HandleFunc("POST /control/{orden}", s.control)

	m.HandleFunc("GET /local/estado", func(w http.ResponseWriter, _ *http.Request) { responder(w, 200, s.a.Estado()) })
	m.HandleFunc("POST /local/empezar", s.empezar)
	m.HandleFunc("POST /local/parar", func(w http.ResponseWriter, _ *http.Request) { hecho(w, s.a.Parar()) })
	m.HandleFunc("POST /local/salir", func(w http.ResponseWriter, _ *http.Request) {
		hecho(w, nil)
		time.AfterFunc(200*time.Millisecond, s.a.salir)
	})
	m.HandleFunc("POST /local/actualizar", s.actualizar)
	m.HandleFunc("POST /local/modelo/bajar", s.bajarModelo)

	m.HandleFunc("GET /local/ajustes", func(w http.ResponseWriter, _ *http.Request) {
		s.a.mu.Lock()
		j := s.a.ajustes()
		s.a.mu.Unlock()
		responder(w, 200, j)
	})
	m.HandleFunc("POST /local/ajustes", s.ajustar)

	m.HandleFunc("GET /local/cartera", s.cartera)
	m.HandleFunc("POST /local/cartera/palabras", s.palabras)
	m.HandleFunc("POST /local/cartera/apuntadas", s.apuntadas)
	m.HandleFunc("POST /local/cartera/recuperar", s.recuperar)
	m.HandleFunc("POST /local/copia/probar", s.probarCopia)
	m.HandleFunc("POST /local/cartera/recargar", s.recargar)
	m.HandleFunc("POST /local/cartera/paga", s.paga)
	m.HandleFunc("POST /local/cartera/vale", s.vale)

	m.HandleFunc("GET /local/responsables", s.responsables)
	m.HandleFunc("POST /local/responsable", s.elegir)

	m.HandleFunc("POST /local/chat", s.chat)
	m.HandleFunc("POST /local/detectar", s.detectar)
	m.HandleFunc("POST /local/comprobar", s.comprobar)

	s.rutasEnsenar(m)

	m.HandleFunc("GET "+s.camino+"v1/red", s.red)
	m.HandleFunc("GET "+s.camino+"v1/ficheros/{sha}", s.fichero)
}

func hecho(w http.ResponseWriter, err error) {
	if err != nil {
		fallo(w, http.StatusInternalServerError, "fallo", mayuscula(err.Error()))
		return
	}
	responder(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func mayuscula(s string) string {
	for i, c := range s {
		if i == 0 {
			s = strings.ToUpper(string(c)) + s[len(string(c)):]
		}
		break
	}
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?»)") {
		s += "."
	}
	return s
}

// control: lo usa otra copia del programa para pedir a esta que enseñe su página.
func (s *servidor) control(w http.ResponseWriter, r *http.Request) {
	if !igual(r.Header.Get("X-Llave"), s.llave) || r.Header.Get("Origin") != "" {
		fallo(w, http.StatusForbidden, "llave", "Orden no autorizada.")
		return
	}
	switch r.PathValue("orden") {
	case "abrir":
		if s.a.ctx.Err() != nil { // si enseñara su página, quien pregunta se iría y no quedaría ninguno abierto
			fallo(w, http.StatusServiceUnavailable, "cerrando", "Me estoy cerrando.")
			return
		}
		responder(w, 200, map[string]string{"url": s.entrada()})
	case "salir":
		responder(w, 200, map[string]string{"url": ""})
		time.AfterFunc(200*time.Millisecond, s.a.salir)
	default:
		fallo(w, http.StatusNotFound, "no_existe", "Esa orden no existe.")
	}
}

func (s *servidor) empezar(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Ya     bool   `json:"ya"`
		Acepta string `json:"acepta"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if !s.a.puedeTrabajar() {
		fallo(w, http.StatusNotImplemented, "no_disponible", mayuscula(s.a.Empezar(c.Ya, c.Acepta).Error()))
		return
	}
	if err := s.a.Empezar(c.Ya, c.Acepta); errors.Is(err, errSinAviso) {
		fallo(w, http.StatusConflict, "aviso", "Antes de empezar hay que leer y aceptar el aviso.")
	} else if errors.Is(err, errEnsenando) {
		fallo(w, http.StatusConflict, "ensenando", mayuscula(err.Error()))
	} else {
		hecho(w, err)
	}
}

func (s *servidor) ajustar(w http.ResponseWriter, r *http.Request) {
	b, ok := cuerpo(w, r)
	if !ok {
		return
	}
	j, err := s.a.Ajustar(b)
	var mal *errAjuste
	switch {
	case errors.As(err, &mal):
		fallo(w, http.StatusBadRequest, "ajuste", mayuscula(err.Error()))
	case err != nil:
		fallo(w, http.StatusInternalServerError, "fallo", mayuscula(err.Error()))
	default:
		responder(w, 200, j)
	}
}

func (s *servidor) bajarModelo(w http.ResponseWriter, _ *http.Request) {
	// Sigue aunque se cierre la página: la espera es del programa, no de la petición.
	go func() {
		if err := s.a.bajar(s.a.ctx); err != nil && s.a.ctx.Err() == nil {
			s.a.ponerAveria(err)
		}
	}()
	hecho(w, nil)
}

// --- Cartera ---

func (s *servidor) hayCartera(w http.ResponseWriter) bool {
	s.a.mu.Lock()
	hay, err := s.a.cartera != nil, s.a.errCart
	s.a.mu.Unlock()
	if hay {
		return true
	}
	d := "Este programa no tiene cartera."
	if err != nil {
		d = noAbreCartera(err)
	}
	fallo(w, http.StatusNotImplemented, "no_disponible", d)
	return false
}

func noAbreCartera(err error) string { return mayuscula("no puedo abrir tu cartera: " + err.Error()) }

func (s *servidor) cartera(w http.ResponseWriter, _ *http.Request) {
	if !s.hayCartera(w) {
		return
	}
	a := s.a
	a.mu.Lock()
	defer a.mu.Unlock()
	c := EstadoCartera{Cuenta: a.cartera.Cuenta(), Nodo: a.cartera.Nodo(), Simbolo: a.cfg.Simbolo,
		Pagos: []Pago{}, PalabrasApuntadas: a.g.PalabrasApuntadas && a.g.Cartera == a.cartera.Cuenta(), CodigoCopia: a.cartera.CodigoCopia()}
	if d := a.dinero; d != nil {
		c.Saldo, c.Credito, c.Pendientes, c.ProximoPagoMs = d.Saldo, d.Credito, d.Pendientes, d.ProximoPagoMs
		if d.Pagos != nil {
			c.Pagos = d.Pagos
		}
	}
	responder(w, 200, c)
}

func (s *servidor) palabras(w http.ResponseWriter, r *http.Request) {
	if !s.hayCartera(w) {
		return
	}
	var c struct {
		Confirmo bool `json:"confirmo"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if !c.Confirmo {
		fallo(w, http.StatusBadRequest, "confirmar", "Hay que confirmar que quieres ver tus 12 palabras.")
		return
	}
	p, err := s.a.miCartera().Palabras()
	if err != nil {
		fallo(w, http.StatusInternalServerError, "fallo", "No puedo leer tus 12 palabras: el fichero de la cartera no se abre.")
		return
	}
	responder(w, 200, map[string][]string{"palabras": p})
}

func (s *servidor) apuntadas(w http.ResponseWriter, _ *http.Request) {
	if !s.hayCartera(w) {
		return
	}
	s.a.mu.Lock()
	err := s.a.guardar(func(g *guardado) { g.Cartera, g.PalabrasApuntadas = s.a.cartera.Cuenta(), true })
	s.a.mu.Unlock()
	if err != nil {
		hecho(w, err)
		return
	}
	responder(w, 200, map[string]bool{"ok": true})
}

// --- Lo público ---

func (s *servidor) red(w http.ResponseWriter, _ *http.Request) {
	if s.a.cfg.Red == nil {
		fallo(w, http.StatusNotFound, "sin_red", "Este programa todavía no trae ninguna red.")
		return
	}
	ahora, modelo := s.a.cfg.Ahora(), ""
	if s.a.mu.Lock(); s.a.manifB != nil {
		modelo = sobre.ID(s.a.manifB)
	}
	s.a.mu.Unlock()
	if f := s.a.cfg.DeLaRed; f != nil { // la de la red, aunque aquí se use otra que quepa
		modelo, _ = f()
	}
	responder(w, 200, map[string]any{"red": s.a.cfg.RedCruda, "modelo": modelo, "ahora_ms": ahora.UnixMilli(),
		"turno": sorteo.TurnoDe(azar.Ronda(ahora.Unix()), s.a.cfg.Red.Perfil.RondasTurno), "version": s.a.cfg.Version})
}

func (s *servidor) fichero(w http.ResponseWriter, r *http.Request) {
	s.a.mu.Lock()
	b, sha := s.a.manifB, r.PathValue("sha")
	s.a.mu.Unlock()
	if f := s.a.cfg.Ficha; f != nil && (b == nil || sobre.ID(b) != sha) {
		b = f(sha)
	}
	if b == nil || sobre.ID(b) != sha {
		fallo(w, http.StatusNotFound, "no_existe", "Este programa no tiene ese fichero.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// --- Chat «Solo en mi ordenador» ---

const (
	fichasRespuesta = tipos.MaxFichas
	tMinimaPersonas = 500  // spec/MOTOR.md: con menos, la marca pública no se nota
	tMaxima         = 1200 // spec/MOTOR.md
	esperaMotor     = 90 * time.Second
)

type peticionChat struct {
	Mensajes  []motor.Mensaje `json:"mensajes"`
	MaxFichas int             `json:"max_fichas"`
	TMil      *int            `json:"t_mil"`
}

func (p peticionChat) valida() error {
	if len(p.Mensajes) == 0 || p.Mensajes[len(p.Mensajes)-1].Rol != "usuario" {
		return errors.New("falta tu pregunta")
	}
	for i, m := range p.Mensajes {
		switch {
		case m.Rol == "sistema" && i == 0, m.Rol == "usuario", m.Rol == "asistente":
		default:
			return fmt.Errorf("papel no válido en la conversación: %q", m.Rol)
		}
		if strings.TrimSpace(m.Texto) == "" && m.Rol == "usuario" {
			return errors.New("hay un mensaje vacío")
		}
	}
	if p.MaxFichas < 0 || p.MaxFichas > fichasRespuesta {
		return fmt.Errorf("la respuesta puede tener entre 1 y %d fichas", fichasRespuesta)
	}
	if p.TMil != nil && (*p.TMil < tMinimaPersonas || *p.TMil > tMaxima) {
		return fmt.Errorf("la temperatura debe estar entre %d y %d milésimas", tMinimaPersonas, tMaxima)
	}
	return nil
}

// flujo escribe eventos SSE desde varias partes a la vez.
type flujo struct {
	w  http.ResponseWriter
	c  *http.ResponseController
	mu sync.Mutex
	ok bool // ya se ha mandado la cabecera
}

func (f *flujo) abrir() {
	if f.ok {
		return
	}
	f.ok = true
	f.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	f.w.Header().Set("X-Accel-Buffering", "no")
	f.w.WriteHeader(200)
}

func (f *flujo) evento(nombre string, datos any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.abrir()
	fmt.Fprintf(f.w, "event: %s\ndata: %s\n\n", nombre, jsonDe(datos))
	_ = f.c.Flush()
}

func (f *flujo) sigo() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ok {
		fmt.Fprint(f.w, ": sigo\n\n")
		_ = f.c.Flush()
	}
}

func (s *servidor) chat(w http.ResponseWriter, r *http.Request) {
	var p peticionChat
	if !leerCuerpo(w, r, &p) {
		return
	}
	if err := p.valida(); err != nil {
		fallo(w, http.StatusBadRequest, "peticion", mayuscula(err.Error()))
		return
	}
	a := s.a
	if a.tarjetaEns.Load() {
		fallo(w, http.StatusConflict, "ensenando", detalleDe(errTarjeta()))
		return
	}
	a.mu.Lock()
	man, listo, averia := a.manif, a.listo, a.averia
	arrancado := a.reparto != nil
	a.mu.Unlock()
	if !listo || man == nil {
		d := "La IA todavía no está bajada en este ordenador."
		if averia != nil {
			d += " " + averia.Detalle
		}
		fallo(w, http.StatusConflict, "sin_modelo", d)
		return
	}
	if p.MaxFichas == 0 {
		p.MaxFichas = fichasRespuesta
	}
	ctx, cortar := context.WithCancel(r.Context())
	defer cortar()
	f := &flujo{w: w, c: http.NewResponseController(w)}
	var latido sync.WaitGroup
	latido.Go(func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				f.sigo()
			case <-ctx.Done():
				return
			}
		}
	})
	defer latido.Wait()
	defer cortar()

	if !arrancado {
		f.evento("espera", map[string]any{"segundos": nil, "motivo": "arrancando"})
	}
	mal := func(estado int, codigo, detalle string) {
		f.mu.Lock()
		abierto := f.ok
		f.mu.Unlock()
		if abierto {
			f.evento("error", map[string]string{"codigo": codigo, "detalle": detalle})
		} else {
			fallo(w, estado, codigo, detalle)
		}
	}
	rep, soltarIA, err := a.usarIA(ctx)
	if err != nil {
		if r.Context().Err() == nil {
			a.ponerAveriaChat(err)
			mal(http.StatusInternalServerError, "motor", detalleDe(err))
		}
		return
	}
	defer soltarIA()
	a.mu.Lock()
	man, id := a.manif, sobre.ID(a.manifB) // los de la IA abierta: mientras se use, no se cambia por otra
	a.mu.Unlock()
	t := max(man.Muestreo.TMil, tMinimaPersonas)
	if p.TMil != nil {
		t = *p.TMil
	}
	if rep.Personas() > 0 {
		f.evento("espera", map[string]any{"segundos": nil, "motivo": "ocupado"})
	}
	m, soltar, err := rep.Persona(ctx)
	if err != nil {
		return // la persona se ha ido
	}
	a.mirar(a.ctx) // las tareas se paran ya, no dentro de dos segundos
	defer func() {
		soltar()
		a.mu.Lock()
		a.finCharla = a.cfg.Ahora()
		a.mu.Unlock()
	}()

	entrada, err := motor.Entrada(ctx, m, *man, p.Mensajes)
	if err != nil {
		if r.Context().Err() == nil {
			mal(http.StatusInternalServerError, "motor", "La IA no ha podido leer tu pregunta: "+err.Error())
		}
		return
	}
	libre := m.Info().MaxCtx - len(entrada)
	if libre < 16 {
		mal(http.StatusBadRequest, "demasiado_largo", "La conversación es demasiado larga para esta IA. Empieza una nueva o acorta el texto.")
		return
	}
	resp, err := m.Generar(ctx, motor.Peticion{Entrada: entrada, MaxFichas: min(p.MaxFichas, libre),
		Muestreo: motor.Muestreo{TMil: t, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: semillaPropia(), Marca: true}},
		func(_ int32, texto string) {
			if texto != "" {
				f.evento("trozo", map[string]string{"t": texto})
			}
		})
	if r.Context().Err() != nil {
		return
	}
	if err != nil {
		mal(http.StatusInternalServerError, "motor", "La IA se ha parado a mitad: "+err.Error())
		return
	}
	f.evento("fin", map[string]any{"fin": resp.Fin, "modelo": id, "fichas": len(resp.Fichas)})
}

// ponerAveriaChat enseña el fallo solo si no se está ayudando (el trabajo ya enseña los suyos).
func (a *App) ponerAveriaChat(err error) {
	a.mu.Lock()
	trabajando := a.parar != nil
	a.mu.Unlock()
	if !trabajando {
		a.ponerAveria(err)
	}
}

func detalleDe(err error) string {
	var v *Averia
	if errors.As(err, &v) {
		return v.Detalle
	}
	return mayuscula(err.Error())
}

// semillaPropia: en el chat privado no hay azar público que valga; nadie va a repasar la respuesta.
func semillaPropia() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}

// --- Opcionales ---

const maxLetrasDetector = 200_000

func (s *servidor) detectar(w http.ResponseWriter, r *http.Request) {
	if s.a.cfg.Detectar == nil {
		fallo(w, http.StatusNotImplemented, "no_disponible", "Este programa no trae el detector.")
		return
	}
	var c struct {
		Texto string `json:"texto"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if n := len([]rune(c.Texto)); n == 0 || n > maxLetrasDetector {
		fallo(w, http.StatusBadRequest, "demasiado_largo", "El texto debe tener entre 1 y 200.000 letras.")
		return
	}
	s.a.mu.Lock()
	listo := s.a.listo
	s.a.mu.Unlock()
	if !listo {
		fallo(w, http.StatusConflict, "sin_modelo", "Para buscar la marca hace falta tener la IA bajada en este ordenador.")
		return
	}
	rep, soltarIA, err := s.a.usarIA(r.Context())
	if err != nil {
		fallo(w, http.StatusInternalServerError, "motor", detalleDe(err))
		return
	}
	defer soltarIA()
	m, soltar, err := rep.Persona(r.Context())
	if err != nil {
		return
	}
	defer soltar()
	v, err := s.a.cfg.Detectar(r.Context(), m, c.Texto)
	if err != nil {
		fallo(w, http.StatusInternalServerError, "motor", mayuscula(err.Error()))
		return
	}
	responder(w, 200, v)
}

func (s *servidor) comprobar(w http.ResponseWriter, r *http.Request) {
	if s.a.cfg.Comprobar == nil || s.a.cfg.Red == nil {
		fallo(w, http.StatusNotImplemented, "no_disponible", "Este programa no puede repetir las cuentas todavía.")
		return
	}
	var c struct {
		Epoca *uint32 `json:"epoca"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	ctx, fin := context.WithTimeout(r.Context(), 5*time.Minute)
	defer fin()
	v, err := s.a.cfg.Comprobar(ctx, c.Epoca)
	if err != nil {
		fallo(w, http.StatusBadGateway, "comprobar", mayuscula(err.Error()))
		return
	}
	responder(w, 200, v)
}

// --- Estado ---

// Estado contesta al instante: solo junta lo que ya se sabe.
func (a *App) Estado() Estado {
	f := a.funciones()
	a.mu.Lock()
	defer a.mu.Unlock()
	e := Estado{V: 1, Version: a.cfg.Version, Sistema: nombreSistema(), Funciones: f, Encendido: a.g.Encendido,
		Despierto: a.despierto != nil && !slices.Contains(a.g.Ajustes.NoDisponibles, "despierto"),
		Avisos:    []Aviso{}, Actualizacion: a.ofrecida(0), OtraVersion: a.ofrecida(1)}
	if m := a.manif; m != nil {
		e.Modelo = &EstadoModelo{Nombre: m.Modelo.Nombre, Origen: cmp.Or(m.Modelo.Creador, m.Modelo.Origen), Licencia: m.Modelo.Licencia, Bytes: cmp.Or(a.faltan, m.Modelo.Bytes), Listo: a.listo, EnDisco: a.enDisco}
		if p := m.Parche; p != nil {
			e.Modelo.Parche = &EstadoParche{Nombre: p.Archivo, Etiqueta: p.Etiqueta}
		}
	}
	e.Equipo = EstadoEquipo{Huecos: a.g.Ajustes.Huecos, HuecosMax: a.g.Ajustes.HuecosMax}
	if i := a.infoIA; i != nil {
		e.Equipo.Clase, e.Equipo.Motor = &i.Clase, &i.Motor
	} else if p := a.g.Prueba; p != nil {
		e.Equipo.Clase, e.Equipo.Motor = &p.Clase, &p.Motor
	}
	if p := a.g.Prueba; p != nil {
		e.Equipo.FichasSMil = &p.FichasSMil
	}
	if n := memoriaUnaVez(); n > 0 {
		e.Equipo.MemoriaBytes = &n
		if n < 7<<30 {
			e.Avisos = append(e.Avisos, Aviso{"poca_memoria", fmt.Sprintf("Este ordenador tiene %s de memoria. Puede ir lento con otros programas abiertos.", gb(n))})
		}
	}
	var en EstadoNodo
	if a.nodo != nil {
		en = a.nodo.Estado()
		e.Hoy, e.Siempre = en.Hoy, en.Siempre
		if en.Aviso != "" {
			e.Avisos = append(e.Avisos, Aviso{"nodo", en.Aviso})
		}
	}
	if r := a.cfg.Red; r != nil {
		x := &EstadoRed{Perfil: r.Perfil.Nombre, Aviso: r.Perfil.Aviso, Conectado: en.Conectado, Turno: en.Turno}
		if en.Puerta != "" {
			x.Puerta = &en.Puerta
		}
		if f := a.cfg.DeLaRed; f != nil {
			_, x.NoCabe = f()
		}
		e.Red = x
		if d := a.dinero; d != nil {
			e.Monedas = &EstadoMonedas{Simbolo: a.cfg.Simbolo, Pendientes: d.Pendientes, Recibidas: d.Saldo, ProximoPagoMs: d.ProximoPagoMs}
		}
	}
	if a.g.Encendido && a.senales.Uso == UsoDesconocido && a.g.Ajustes.PausaEnUso && a.parar != nil && !a.senalesSinLeer() {
		e.Avisos = append(e.Avisos, Aviso{"uso_desconocido", "En este sistema no puedo saber si estás usando el ordenador. Trabajo siempre despacio para no molestar."})
	}
	if a.errCart != nil {
		e.Avisos = append(e.Avisos, Aviso{"cartera", noAbreCartera(a.errCart)})
	}
	if k := a.cartera; k != nil && a.g.Cartera != "" && a.g.Cartera != k.Cuenta() {
		e.Avisos = append(e.Avisos, Aviso{"cartera_cambiada", fmt.Sprintf("La cartera de este ordenador ha cambiado: antes era %s y ahora es %s. "+
			"¿No has sido tú? Guarda bien las 12 palabras de antes: con ellas se recupera la otra. Este aviso se quita cuando apuntes las de ahora.",
			corta(a.g.Cartera), corta(k.Cuenta()))})
	}
	if h := a.halladas[versiones.Claves]; !a.vieja && versiones.MasAlta(h.Minima, a.cfg.Version) {
		e.Avisos = append(e.Avisos, Aviso{"version_antigua", fmt.Sprintf("Quien hizo este programa avisa: puede que la red deje de pagar lo que se haga con versiones anteriores a la %s. Tú decides cuándo actualizarlo.", h.Minima)})
	}
	if a.sinIcono {
		e.Avisos = append(e.Avisos, Aviso{"sin_icono", "En este ordenador no hay icono junto al reloj. Para volver aquí, abre otra vez el programa. Para cerrarlo del todo, usa el botón de esta página."})
	}
	e.Ensenar = a.estadoEnsenar()
	e.Fase, e.Motivo, e.Detalle, e.SigueEnS, e.Progreso = a.fase(en)
	clave := e.Fase
	if e.Motivo != nil {
		clave += "/" + *e.Motivo
	}
	if clave != a.faseVista {
		a.faseVista, a.desde = clave, a.cfg.Ahora()
	}
	e.DesdeMs = a.desde.UnixMilli()
	return e
}

// corta enseña el principio y el final de una dirección, como la página.
func corta(d string) string {
	if len(d) < 16 {
		return d
	}
	return d[:8] + "…" + d[len(d)-6:]
}

func (a *App) senalesSinLeer() bool { return a.senales == (Senales{}) }

// fase decide la única línea de estado que ve la persona. Se llama con mu tomado.
func (a *App) fase(n EstadoNodo) (fase string, motivo, detalle *string, sigue *int, pr *Progreso) {
	si := func(f, m string) (string, *string, *string, *int, *Progreso) { return f, &m, nil, nil, nil }
	if a.vieja && a.g.Encendido {
		return "error", punt("version"), punt("Esta versión es antigua y la red ya no la admite."), nil, nil
	}
	if p := a.prep; p != nil {
		f, m, _, _, _ := si("preparando", p.motivo)
		if p.p.Total > 0 {
			c := p.p
			return f, m, nil, nil, &c
		}
		return f, m, nil, nil, nil
	}
	if a.probando {
		return si("preparando", "probando")
	}
	if a.arrancaIA {
		return si("preparando", "arrancando")
	}
	if v := a.averia; v != nil {
		return "error", &v.Motivo, &v.Detalle, nil, nil
	}
	if !a.g.Encendido || a.parar == nil {
		return "parado", nil, nil, nil, nil
	}
	if !a.decision.Trabajar && a.decision.Motivo != "" {
		return "pausa", punt(a.decision.Motivo), nil, a.decision.SigueEn, nil
	}
	if a.nodo == nil {
		return si("preparando", "arrancando")
	}
	switch n.Motivo {
	case "examinando", "revisando":
		f, m, _, _, _ := si("trabajando", n.Motivo)
		return f, m, textoONada(n.Detalle), nil, nil
	case "":
		return "espera", punt("turno"), textoONada(n.Detalle), n.SigueEn, nil
	}
	return "espera", punt(n.Motivo), textoONada(n.Detalle), n.SigueEn, nil
}

func textoONada(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var memoriaUnaVez = sync.OnceValue(MemoriaTotal)

func sistemaPaquete() string { return runtime.GOOS + "-" + runtime.GOARCH }

// copiaJSON se usa para no enseñar punteros compartidos fuera del cerrojo.
func copiaJSON(b json.RawMessage) json.RawMessage { return slices.Clone(b) }

func (s *servidor) actualizar(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Sha256 string `json:"sha256"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if err := s.a.Actualizar(c.Sha256); errors.Is(err, errSinVersion) {
		fallo(w, http.StatusConflict, "sin_version", "No hay ninguna versión nueva que se pueda instalar sola en este ordenador.")
	} else {
		hecho(w, err)
	}
}

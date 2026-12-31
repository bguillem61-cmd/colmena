package nodo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"colmena/interno/cifrado"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
)

// Límites de una conversación. La temperatura mínima para textos a personas es 0,5.
const (
	tMilMinima      = 500
	tMilMaxima      = 1200
	maxMensajes     = 200
	latidoTrozos    = 5 * time.Second       // «sigo vivo» aunque no haya texto nuevo
	juntarTexto     = 90 * time.Millisecond // se junta el texto de este tiempo en un trozo
	ritmoSecundar   = time.Second           // hacia las puertas que solo guardan copia
	sinOyentes      = 30 * time.Second      // nadie lee la respuesta: se deja de escribir
	maxPorEnvio     = 200                   // trozos en una petición
	maxRespuesta    = 15 * time.Minute      // tope de una respuesta
	preguntasEnCasa = 12                    // recogidas a la vez como mucho: una de cada puerta en las que espera, si se la dan todas a la vez
	sueltaSondeo    = 5 * time.Second       // lo que se escucha todavía a una puerta después de volver a pedirle
	nadieEspera     = 5 * time.Second       // libre este tiempo, es que no esperaba nadie en ninguna puerta: las pagadas de antes no se han adelantado a nadie
)

// respuesta en curso o recién terminada. El texto claro solo existe mientras se genera; lo que se
// guarda unos minutos, para reenviarlo si cae una puerta, está cifrado.
type respuesta struct {
	id, origen string
	pagada     bool // va antes que las que no pagan
	conv       enlace.Conversacion
	fallo      string // código, si la pregunta no se puede contestar
	sal        string
	flujo      *cifrado.Flujo

	mu       sync.Mutex
	trozos   []enlace.TrozoCifrado
	fin      bool
	cambio   chan struct{}
	oida     time.Time // última vez que alguien la leía
	contesta bool      // alguna puerta ha contestado a los trozos
	destinos map[string]*destino
	borrar   time.Time
}

type destino struct {
	enviados int
	vivo     bool // hay una gorrutina enviando
}

type respuestas struct {
	n        *Nodo
	mu       sync.Mutex
	m        map[string]*respuesta
	cola     []*respuesta  // recogidas y sin empezar, por orden de llegada; cuál va ahora lo dice siguiente
	hay      chan struct{} // capacidad 1: ha llegado otra a la cola
	en       int           // en marcha o en cola
	vienen   int           // sondeos sin contestar que pueden traer una
	seguidas int           // pagadas que se han empezado seguidas
	libre    time.Time     // desde cuándo no tiene ninguna
	de       string        // la puerta de la que salió la última pregunta
	ultima   bool          // va a cerrar: no coge más
	muda     chan struct{} // se cierra cuando cambia lo que cabe
	ctx      context.Context
}

func nuevasRespuestas(n *Nodo) *respuestas {
	return &respuestas{n: n, m: map[string]*respuesta{}, hay: make(chan struct{}, 1), muda: make(chan struct{})}
}

// avisar de que ha cambiado lo que cabe. Con mu tomado.
func (r *respuestas) avisar() {
	close(r.muda)
	r.muda = make(chan struct{})
}

func (r *respuestas) sumar(d int) {
	r.mu.Lock()
	if r.en += d; r.en == 0 {
		r.libre = time.Now()
	}
	r.avisar()
	r.mu.Unlock()
}

// sitio es lo que cabe ahora: una pregunta cualquiera si no hay ninguna y, si no, una pagada, para contestarla en cuanto acabe la que está en marcha.
type sitio struct {
	libres, pagadas int
	muda            <-chan struct{}
}

// sitio para lo que venga de una puerta. Que una pregunta está pagada lo dice ella: a las que no son fijas no se les cree dos veces seguidas, o una sola se quedaría
// con todo el tiempo de este equipo.
func (r *respuestas) sitio(u string) sitio {
	tope := 1
	if r.n.puertas.fija(u) {
		tope = enlace.PagadasSeguidas
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := sitio{muda: r.muda}
	switch {
	case r.ultima:
	case r.en == 0:
		s.libres = 1
	case r.seguidas < tope && !slices.ContainsFunc(r.cola, func(x *respuesta) bool { return x.pagada }):
		s.pagadas = 1
	}
	return s
}

// siguiente quita de la cola la que toca: antes las pagadas y, tras tres seguidas, una sin pagar, como en las puertas (puerta/pagos.go). nil si no hay ninguna.
func (r *respuestas) siguiente() *respuesta {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.cola) == 0 {
		return nil
	}
	i := max(0, slices.IndexFunc(r.cola, func(x *respuesta) bool { return x.pagada == (r.seguidas < enlace.PagadasSeguidas) }))
	x := r.cola[i]
	r.cola = slices.Delete(r.cola, i, i+1)
	if x.pagada || r.seguidas > 0 { // cambia lo que cabe
		r.avisar()
	}
	if r.seguidas++; !x.pagada {
		r.seguidas = 0
	}
	return x
}

// terminar no coge más preguntas y espera a acabar las que ya tiene, las que una puerta estuviera dando en ese momento, y a que las puertas tengan enteras las
// respuestas.
func (r *respuestas) terminar(ctx context.Context) {
	r.mu.Lock()
	r.ultima = true
	r.avisar()
	r.mu.Unlock()
	c, fin := context.WithTimeout(ctx, maxRespuesta)
	defer fin()
	for {
		r.mu.Lock()
		quedan, muda := r.en+r.vienen, r.muda
		r.mu.Unlock()
		if quedan == 0 {
			break
		}
		select {
		case <-muda:
		case <-c.Done():
			return
		}
	}
	for t := time.Now(); time.Since(t) < 10*time.Second && r.enviando() && c.Err() == nil; { // una puerta apagada no lo para
		time.Sleep(50 * time.Millisecond)
	}
}

func (r *respuestas) enviando() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.m {
		x.mu.Lock()
		vivo := false
		for _, d := range x.destinos {
			vivo = vivo || d.vivo
		}
		x.mu.Unlock()
		if vivo {
			return true
		}
	}
	return false
}

// correr sondea todas las puertas y contesta de una en una.
func (r *respuestas) correr(ctx context.Context) {
	r.mu.Lock()
	r.ctx = ctx
	r.mu.Unlock()
	r.n.envios.Add(1) // Correr no termina hasta que se suelta el motor
	go func() { defer r.n.envios.Done(); r.contestarSiempre(ctx) }()
	go func() { // el azar del turno, listo de antemano para no hacer esperar a nadie
		for ctx.Err() == nil {
			t := r.n.turno()
			r.n.pedirAzar(ctx, sorteo.RondaDeTurno(t, r.n.rondas()), r.n.inicioTurno(t+1))
			r.n.dormirHasta(ctx, r.n.inicioTurno(t+1).Add(30*time.Millisecond))
		}
	}()
	sondeando := map[string]context.CancelFunc{}
	for ctx.Err() == nil {
		quiero := map[string]bool{}
		for _, u := range r.n.puertas.lista() {
			quiero[u] = true
			if sondeando[u] == nil {
				c, fin := context.WithCancel(ctx)
				sondeando[u] = fin
				go r.sondear(c, u)
				r.ponerAlDia(u)
			}
		}
		for u, fin := range sondeando {
			if !quiero[u] {
				fin()
				delete(sondeando, u)
			}
		}
		r.limpiar()
		espera := time.Second
		if len(sondeando) == 0 { // acaba de empezar: en cuanto salude una puerta, puede haber alguien esperando en ella
			espera = 50 * time.Millisecond
		}
		select {
		case <-ctx.Done():
		case <-time.After(espera):
		}
	}
}

// ponerAlDia da a una puerta que acaba de aparecer (o de volver) las respuestas en curso y las recientes,
// por si quien pregunta tiene que seguir por ella.
func (r *respuestas) ponerAlDia(u string) {
	r.mu.Lock()
	var l []*respuesta
	for _, x := range r.m {
		l = append(l, x)
	}
	r.mu.Unlock()
	for _, x := range l {
		r.reenviar(x, u)
	}
}

func (r *respuestas) limpiar() {
	ahora := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, x := range r.m {
		x.mu.Lock()
		if !x.borrar.IsZero() && ahora.After(x.borrar) {
			delete(r.m, id)
		}
		x.mu.Unlock()
	}
}

const (
	cadaEntregaAnuncio = 10 * time.Minute // se repite por si la puerta lo ha olvidado; a ella no le cuesta nada
	turnoDeOtras       = time.Second      // lo que espera la puerta de la última pregunta para que otras puedan dar una
)

// presentarse deja en una puerta el anuncio de este equipo. dado es el último que se le dio, y cuándo. Devuelve false si esa puerta no lo
// quiere: entonces no sirve de nada esperar preguntas en ella.
func (r *respuestas) presentarse(ctx context.Context, u string, dado *tipos.Sobre, cuando *time.Time) bool {
	n := r.n
	if n.anuncia == nil {
		return true
	}
	s, err := n.anuncia.anuncio()
	if err != nil {
		n.anotarError("no puedo firmar el anuncio de este equipo", err)
		if n.enRed() {
			return true // le basta con estar en red.json
		}
		n.dormir(ctx, 10*time.Second)
		return false
	}
	if s == *dado && time.Since(*cuando) < cadaEntregaAnuncio {
		return true
	}
	c, fin := context.WithTimeout(ctx, 10*time.Second)
	defer fin()
	_, err = enlace.Pedir(c, n.http, http.MethodPost, u+"/v1/contestadores", enlace.ConSobre{Sobre: s}, nil, enlace.MaxCuerpo)
	var f *enlace.Fallo
	n.anuncia.admite(u, err == nil || errors.As(err, &f) && n.enRed())
	switch {
	case err == nil:
		*dado, *cuando = s, time.Now()
		return true
	case errors.As(err, &f) && n.enRed():
		*dado, *cuando = s, time.Now() // está en red.json: esa puerta le deja contestar igual, aunque no entienda de anuncios
		return true
	case ctx.Err() != nil:
	case errors.As(err, &f):
		n.anotarError("una puerta no admite a este equipo", err)
		n.dormir(ctx, max(f.Espera, 20*time.Second))
	default:
		n.puertas.mal(u)
		n.dormir(ctx, 500*time.Millisecond)
	}
	return false
}

// enRed dice si este equipo está escrito en red.json.
func (n *Nodo) enRed() bool {
	return slices.ContainsFunc(n.c.Red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, n.yo) })
}

// sondear espera preguntas en una puerta. La petición va firmada y dice para qué puerta es: nadie más puede
// recogerlas, tampoco otra puerta que la repita.
func (r *respuestas) sondear(ctx context.Context, u string) {
	n, nombre := r.n, enlace.NombreDe(u)
	var dado tipos.Sobre
	var cuando time.Time
	var ms int64
	var cortada atomic.Bool
	for ctx.Err() == nil {
		if p, _ := n.taller.enPausa(); p {
			n.dormir(ctx, time.Second)
			continue
		}
		if cortada.Swap(false) {
			cuando = time.Time{} // si ha vuelto a arrancar, ya no tiene el anuncio
		}
		if !r.presentarse(ctx, u, &dado, &cuando) {
			continue
		}
		cabe := r.sitio(u)
		if cabe.libres > 0 && r.repite(u) { // que una sola puerta no se quede con todo el tiempo de este equipo
			n.dormir(ctx, turnoDeOtras)
			cabe = r.sitio(u)
		}
		ms = max(ms+1, n.ahora().UnixMilli()) // dos iguales serían el mismo mensaje, y la puerta no lo admite dos veces
		s, err := sobre.Cerrar(n.c.Clave, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: n.red, Puerta: nombre, Ms: ms, Libres: cabe.libres, Pagadas: cabe.pagadas})
		if err != nil {
			n.anotarError("no puedo firmar", err)
			return
		}
		ini, sale := time.Now(), make(chan error, 1)
		c, fin := context.WithTimeout(ctx, enlace.EsperaSondeo+10*time.Second)
		go func() {
			defer fin()
			err := r.pedir(c, u, s, cabe)
			if errors.Is(err, errCortada) && !errors.Is(c.Err(), context.Canceled) {
				cortada.Store(true)
			}
			sale <- err
		}()
		select {
		case err = <-sale:
		case <-cabe.muda:
			// Ha cambiado lo que cabe: se vuelve a pedir. No se corta la petición de antes, que perdería la pregunta que ya viniera: la puerta la cierra en cuanto le
			// llega la nueva, y lo que traiga se coge igual.
			time.AfterFunc(sueltaSondeo, fin)
			continue
		}
		var f *enlace.Fallo
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, errSinSitio):
			n.puertas.mal(u)
		case errors.Is(err, errOtraVez):
		case err == nil:
			n.puertas.bien(u)
			if time.Since(ini) < time.Second {
				n.dormir(ctx, 500*time.Millisecond)
			}
		case errors.As(err, &f):
			n.anotarError("una puerta no me deja esperar preguntas", err)
			n.dormir(ctx, max(f.Espera, 2*time.Second))
		default:
			n.puertas.mal(u)
			n.dormir(ctx, 500*time.Millisecond)
		}
	}
}

var (
	errOtraVez  = errors.New("hay que volver a pedir ya")
	errCortada  = errors.New("se ha cortado la conexión con una puerta")
	errSinSitio = errors.New("ha dado una pregunta cuando se le ha dicho que aquí no hay sitio")
)

// pedir hace un sondeo y recibe la pregunta que traiga.
func (r *respuestas) pedir(ctx context.Context, u string, s tipos.Sobre, cabe sitio) error {
	if cabe.libres+cabe.pagadas > 0 {
		r.mu.Lock()
		if r.ultima { // desde que se miró
			r.mu.Unlock()
			return errOtraVez
		}
		r.vienen++
		r.mu.Unlock()
		defer func() {
			r.mu.Lock()
			if r.vienen--; r.ultima {
				r.avisar() // terminar lo está esperando
			}
			r.mu.Unlock()
		}()
	}
	var q enlace.RespuestaSondeo
	_, err := enlace.Pedir(ctx, r.n.http, http.MethodPost, u+"/v1/sondeo", enlace.ConSobre{Sobre: s}, &q, 4*enlace.MaxCuerpo)
	var f *enlace.Fallo
	switch {
	case err != nil && !errors.As(err, &f):
		return errors.Join(errCortada, err)
	case err != nil || q.Pregunta == nil:
		return err
	case cabe.libres < 1 && (cabe.pagadas < 1 || !q.Pagada):
		return errSinSitio
	}
	r.n.puertas.sirve(u)
	r.recibir(u, *q.Pregunta, q.Pagada)
	return errOtraVez
}

// repite dice si la última pregunta salió de esa puerta y hay otras que podrían tener alguna esperando. A las de red.json y a las que ha
// apuntado la persona no se les hace esperar.
func (r *respuestas) repite(u string) bool {
	r.mu.Lock()
	de := r.de
	r.mu.Unlock()
	return de == u && !r.n.puertas.fija(u) && len(r.n.puertas.lista()) > 1
}

// recibir abre una pregunta y la pone en marcha. La misma pregunta puede llegar por varias puertas.
func (r *respuestas) recibir(u string, q enlace.Pregunta, pagada bool) {
	r.mu.Lock()
	if x := r.m[q.ID]; x != nil {
		r.mu.Unlock()
		r.reenviar(x, u) // esa puerta no tiene los trozos: se le mandan desde el principio
		return
	}
	enc, e1 := sobre.B64.DecodeString(q.Enc)
	ct, e2 := sobre.B64.DecodeString(q.Ct)
	if !enlace.EsID(q.ID) || e1 != nil || e2 != nil || len(r.cola) >= preguntasEnCasa {
		r.mu.Unlock()
		return
	}
	x := &respuesta{id: q.ID, origen: u, pagada: pagada, cambio: make(chan struct{}), destinos: map[string]*destino{}, oida: time.Now()}
	claro, exp, err := cifrado.Abrir(r.n.c.ClaveX, q.ID, enc, ct)
	if err == nil {
		if x.sal, err = cifrado.NuevaSal(); err == nil {
			x.flujo, err = cifrado.NuevoFlujo(exp, q.ID, x.sal)
		}
	}
	if err != nil {
		// No se puede ni leer ni contestar: la puerta avisará a quien pregunta de que nadie responde. No se apunta su número: puede ser el de una
		// buena, que otra puerta ha visto pasar y manda aquí con basura.
		r.mu.Unlock()
		r.n.reg.Info("ha llegado una pregunta que no está cerrada para este equipo")
		return
	}
	x.conv, x.fallo = leerConversacion(claro)
	clear(claro)
	r.m[q.ID], r.de, r.cola = x, u, append(r.cola, x)
	if r.en == 0 && time.Since(r.libre) > nadieEspera {
		r.seguidas = 0
	}
	r.en++
	r.avisar()
	r.mu.Unlock()
	r.reenviar(x, u)
	for _, v := range r.n.puertas.lista() {
		if v != u {
			r.reenviar(x, v)
		}
	}
	select {
	case r.hay <- struct{}{}:
	default:
	}
}

func leerConversacion(b []byte) (enlace.Conversacion, string) {
	var c enlace.Conversacion
	if json.Unmarshal(b, &c) != nil || len(c.Mensajes) == 0 {
		return enlace.Conversacion{}, "mal_formada"
	}
	if len(c.Mensajes) > maxMensajes {
		return enlace.Conversacion{}, "demasiado_larga"
	}
	for i, m := range c.Mensajes {
		bien := m.Rol == "usuario" || m.Rol == "asistente" || m.Rol == "sistema" && i == 0
		if !bien || !utf8.ValidString(m.Texto) {
			return enlace.Conversacion{}, "mal_formada"
		}
	}
	if u := c.Mensajes[len(c.Mensajes)-1]; u.Rol != "usuario" || strings.TrimSpace(u.Texto) == "" {
		return enlace.Conversacion{}, "mal_formada"
	}
	if c.MaxFichas < 1 || c.MaxFichas > tipos.MaxFichas {
		c.MaxFichas = tipos.MaxFichas
	}
	return c, ""
}

// --- Contestar ---

func (r *respuestas) contestarSiempre(ctx context.Context) {
	for ctx.Err() == nil {
		x := r.siguiente()
		if x == nil {
			select {
			case <-ctx.Done():
			case <-r.hay:
			}
			continue
		}
		r.contestar(ctx, x)
		x.conv = enlace.Conversacion{} // el texto de la persona deja de existir aquí
		r.sumar(-1)
		r.n.despertar()
	}
}

var fallosDeRespuesta = map[string]string{
	"mal_formada":     "La pregunta ha llegado mal formada.",
	"demasiado_larga": "La conversación es demasiado larga para esta IA. Empieza una nueva o acorta el texto.",
	"motor":           "La IA de ese ordenador ha fallado. Prueba otra vez.",
}

func (r *respuestas) contestar(ctx context.Context, x *respuesta) {
	n := r.n
	ctx, fin := context.WithTimeout(ctx, maxRespuesta)
	defer fin()
	fichas := 0
	acabar := func(final enlace.TrozoClaro) {
		final.Modelo, final.Fichas = n.abierto, fichas
		b, _ := json.Marshal(final)
		x.poner(b, true, fichas == 0)
	}
	if x.fallo != "" {
		acabar(enlace.TrozoClaro{Fin: "error", Codigo: x.fallo, Detalle: fallosDeRespuesta[x.fallo]})
		return
	}
	soltar, err := n.taller.persona(ctx)
	if err != nil {
		return
	}
	defer soltar()
	n.poner(MContestando, "Contesto a una persona.", time.Time{})
	ini := time.Now()

	// Si nadie lee la respuesta (la persona la ha parado o se ha ido), no se gasta más tiempo.
	ctx, dejar := context.WithCancel(ctx)
	defer dejar()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				x.mu.Lock()
				ido := x.contesta && time.Since(x.oida) > sinOyentes
				x.mu.Unlock()
				if ido {
					dejar()
				}
			}
		}
	}()

	ms := make([]motor.Mensaje, len(x.conv.Mensajes))
	for i, m := range x.conv.Mensajes {
		ms[i] = motor.Mensaje{Rol: m.Rol, Texto: m.Texto}
	}
	entrada, err := motor.Entrada(ctx, n.c.Motor, n.man, ms)
	if err == nil {
		sitio := n.c.Motor.Info().MaxCtx - len(entrada)
		if sitio < 16 {
			err = motor.ErrLarga
		}
		x.conv.MaxFichas = min(x.conv.MaxFichas, sitio)
	}
	var resp motor.Respuesta
	var texto []byte
	ultimo := time.Time{}
	soltarTexto := func() {
		if len(texto) == 0 {
			return
		}
		b, _ := json.Marshal(enlace.TrozoClaro{T: string(texto), Fichas: fichas})
		x.poner(b, false, false)
		clear(b)
		clear(texto)
		texto, ultimo = texto[:0], time.Now()
	}
	if err == nil {
		resp, err = n.c.Motor.Generar(ctx, motor.Peticion{Entrada: entrada, MaxFichas: x.conv.MaxFichas, Muestreo: n.muestreoDeChat(ctx, x.id, x.conv.TMil)}, func(_ int32, t string) {
			fichas++
			texto = append(texto, t...)
			if time.Since(ultimo) >= juntarTexto {
				soltarTexto()
			}
		})
	}
	soltarTexto()
	switch {
	case err == nil:
		acabar(enlace.TrozoClaro{Fin: resp.Fin})
		n.contar(func(d *CuentaDelDia) { d.Preguntas++; d.Segundos += int64(time.Since(ini).Seconds() + 0.5) })
	case errors.Is(err, motor.ErrLarga):
		acabar(enlace.TrozoClaro{Fin: "error", Codigo: "demasiado_larga", Detalle: fallosDeRespuesta["demasiado_larga"]})
	case ctx.Err() != nil:
		acabar(enlace.TrozoClaro{Fin: "cancelado"})
	default:
		n.anotarError("la IA ha fallado al contestar", errors.New("fallo del motor")) // sin detalles: podrían contener texto
		acabar(enlace.TrozoClaro{Fin: "error", Codigo: "motor", Detalle: fallosDeRespuesta["motor"]})
	}
	clear(entrada)
	clear(resp.Fichas)
}

// muestreoDeChat: con marca pública de texto hecho por IA y una semilla que nadie puede elegir.
func (n *Nodo) muestreoDeChat(ctx context.Context, pregunta string, tMil int) motor.Muestreo {
	return motor.Muestreo{TMil: temperatura(tMil, n.man.Muestreo.TMil), MinPMil: n.man.Muestreo.MinPMil, K: n.man.Muestreo.K,
		Semilla: sorteo.SemillaChat(n.azarDeChat(ctx), pregunta, n.dir), Marca: true}
}

func temperatura(pedida, normal int) int {
	if pedida <= 0 {
		pedida = normal
	}
	return min(max(pedida, tMilMinima), tMilMaxima)
}

// azarDeChat da el azar público del turno, para que quien contesta no pueda elegir la semilla. Si drand
// no responde se usa el último conocido: el chat sigue funcionando y no crea monedas.
func (n *Nodo) azarDeChat(ctx context.Context) [32]byte {
	c, fin := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer fin()
	t := n.turno()
	if a, err := n.pedirAzar(c, sorteo.RondaDeTurno(t, n.rondas()), n.inicioTurno(t+1)); err == nil {
		return a
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ultimo
}

// poner cifra un trozo, con relleno para que su tamaño no diga el largo de las palabras, y avisa a quienes lo
// envían. vacia dice, sin cifrar, que no se ha escrito nada: la puerta sabe así que quien pagaba por ir antes
// no debe nada.
func (x *respuesta) poner(claro []byte, fin, vacia bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.fin || len(x.trozos) >= enlace.MaxTrozos-1 && !fin {
		return
	}
	relleno := enlace.Rellenar(claro, enlace.RellenoTrozo)
	ct, err := x.flujo.Cerrar(relleno, fin)
	clear(relleno)
	if err != nil {
		return
	}
	x.trozos = append(x.trozos, enlace.TrozoCifrado{Ct: sobre.B64.EncodeToString(ct), Fin: fin, Vacia: fin && vacia})
	if fin {
		x.fin, x.borrar = true, time.Now().Add(enlace.GuardaTrozos)
	}
	close(x.cambio)
	x.cambio = make(chan struct{})
}

// reenviar pone a una puerta al día desde el primer trozo. Repetir trozos no hace daño.
func (r *respuestas) reenviar(x *respuesta, u string) {
	r.mu.Lock()
	ctx := r.ctx
	r.mu.Unlock()
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.flujo == nil {
		return
	}
	d := x.destinos[u]
	if d == nil {
		d = &destino{}
		x.destinos[u] = d
	}
	d.enviados = 0
	if d.vivo {
		return
	}
	d.vivo = true
	go r.enviar(ctx, x, u, d)
}

func (r *respuestas) enviar(ctx context.Context, x *respuesta, u string, d *destino) {
	n := r.n
	pausa := 200 * time.Millisecond
	var ultimo time.Time
	primera := true
	for {
		x.mu.Lock()
		desde := min(d.enviados, len(x.trozos))
		lote := x.trozos[desde:min(len(x.trozos), desde+maxPorEnvio)]
		cambio, fin := x.cambio, x.fin
		if ctx.Err() != nil || !x.borrar.IsZero() && time.Now().After(x.borrar) || len(lote) == 0 && fin && !primera {
			d.vivo = false
			x.mu.Unlock()
			return
		}
		x.mu.Unlock()
		if len(lote) == 0 && !primera {
			if falta := latidoTrozos - time.Since(ultimo); falta > 0 {
				select {
				case <-ctx.Done():
				case <-cambio:
				case <-time.After(falta):
				}
				continue
			}
		}
		if u != x.origen && !fin && !primera { // copia de seguridad: basta con una vez por segundo
			if falta := ritmoSecundar - time.Since(ultimo); falta > 0 {
				time.Sleep(falta)
				continue
			}
		}
		s, err := sobre.Cerrar(n.c.Clave, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: n.red, ID: x.id, Sal: x.sal, Desde: desde, Trozos: noNula(lote)})
		if err != nil {
			n.anotarError("no puedo firmar la respuesta", err)
			return
		}
		c, soltar := context.WithTimeout(ctx, 10*time.Second)
		var ok enlace.RespuestaTrozos
		_, err = enlace.Pedir(c, n.http, http.MethodPost, u+"/v1/preguntas/"+x.id+"/trozos", enlace.ConSobre{Sobre: s}, &ok, enlace.MaxCuerpo)
		soltar()
		ultimo = time.Now()
		var f *enlace.Fallo
		x.mu.Lock()
		switch {
		case err == nil:
			primera, pausa = false, 200*time.Millisecond
			d.enviados = max(ok.Tengo, 0)
			x.contesta = true
			if ok.Oyentes > 0 {
				x.oida = ultimo
			}
			x.mu.Unlock()
			continue
		case errors.As(err, &f) && f.Codigo == "faltan":
			primera = false
			d.enviados = max(f.Tengo, 0)
			x.mu.Unlock()
			continue
		case errors.As(err, &f) && f.Estado != http.StatusTooManyRequests && f.Estado < 500:
			d.vivo = false // esa puerta no quiere esta respuesta
			x.mu.Unlock()
			n.reg.Info("una puerta no acepta una respuesta", "codigo", f.Codigo)
			return
		}
		x.mu.Unlock()
		if f == nil {
			n.puertas.mal(u)
		}
		select {
		case <-ctx.Done():
		case <-time.After(pausa):
		}
		pausa = min(pausa*2, 5*time.Second)
	}
}

func noNula[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

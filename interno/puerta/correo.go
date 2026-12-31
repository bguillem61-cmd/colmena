package puerta

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Situación de una pregunta en esta puerta.
const (
	enCola      = iota // esperando a que el equipo la recoja
	entregada          // el equipo la ha recogido, aún no ha dicho que la tiene
	contestando        // el equipo la tiene
	terminada
	fallida
)

// pregunta cerrada y su respuesta cifrada. Solo existe en memoria y se borra a los 5 minutos.
type pregunta struct {
	id, nodo  string
	enc, ct   string
	huella    [32]byte // de enc y ct, para reconocerla cuando ya se han tirado; cero = la pregunta no entró por aquí
	situacion int
	codigo    string // si ha fallado
	entregas  int
	creada    time.Time
	recogida  time.Time
	ultima    time.Time // última noticia del equipo
	borrar    time.Time
	sal       string
	viejas    map[string]bool // sales de intentos anteriores: no pueden volver
	trozos    []enlace.TrozoCifrado
	bytes     int64
	oyentes   int           // conexiones que leen la respuesta
	paga      string        // cuenta que la paga para ir antes; vacía = sin pagar
	origen    netip.Prefix  // red desde la que llegó, solo para repartir los turnos
	vuelta    int           // en cuál sale (pagos.go)
	repite    bool          // a su red de origen ya le ha tocado hace poco, o tiene otra delante
	vuelve    bool          // el equipo no llegó a recibirla: sale la primera
	deCasa    bool          // es para un equipo de red.json
	deFiar    bool          // o para uno con trabajo pagado
	extrana   bool          // entró por otra puerta: aquí solo se guarda la respuesta
	dueno     netip.Prefix  // conexión del equipo que la contesta: a su cuenta va lo que ocupa (sitio.go)
	cambio    chan struct{} // se cierra con cada novedad
}

// cual es una pregunta en esta puerta: su número y el equipo al que va. Con el número solo no basta: quien lo viera pasar por otra puerta podría
// ocuparlo aquí con una respuesta o una pregunta suyas, y la de verdad no entraría.
type cual struct{ id, nodo string }

func (q *pregunta) cual() cual { return cual{q.id, q.nodo} }

func huellaDe(q enlace.Pregunta) [32]byte { return sha256.Sum256([]byte(q.Enc + "|" + q.Ct)) }

func (q *pregunta) avisar() { close(q.cambio); q.cambio = make(chan struct{}) }

// espera es un equipo con la conexión abierta, pendiente de que llegue una pregunta.
type espera struct {
	da      chan *pregunta // capacidad 1
	libres  int
	pagadas int // sin sitios libres: si le cabe una pagada para cuando acabe
	desde   time.Time
	calma   time.Duration // desde entonces, lo que se guarda lo de quien ya ha tenido su turno
}

// nuevaEspera es la de un equipo que acaba de pedir una pregunta.
func (p *Puerta) nuevaEspera(libres, pagadas int, ahora time.Time) *espera {
	e := &espera{da: make(chan *pregunta, 1), libres: libres, pagadas: pagadas, desde: ahora}
	if p.l.Calma > 0 {
		e.calma = p.l.Calma + rand.N(2*p.l.Calma) // al azar: si no, todas las puertas entregarían a la vez
	}
	return e
}

// perdidaEn: si pasado este tiempo el equipo ha vuelto a pedir y no ha dicho que tiene la pregunta que se le
// entregó, es que no le llegó. Pasa cuando otra puerta le da una en el mismo instante y él corta esta espera.
const perdidaEn = 2 * time.Second

// buzon de un equipo que contesta.
type buzon struct {
	cola     []*pregunta // por orden de llegada; cuál sale lo dice elegir (pagos.go)
	seguidas int         // pagadas que han salido seguidas delante de alguna sin pagar
	vuelta   [2]int      // por cuál va, sin pagar y pagadas
	en       *espera
	origen   netip.Prefix // la conexión desde la que espera
	visto    time.Time
	media    time.Duration // cuánto tarda de media en contestar
}

// correo de las preguntas. Con mu tomado no se llama a Puerta.quienes: su lista pregunta aquí quién está en línea.
type correo struct {
	p         *Puerta
	mu        sync.Mutex
	preguntas map[cual]*pregunta
	numeros   map[string][]*pregunta // las mismas, por su número: casi siempre una
	buzones   map[string]*buzon
	bytes     int64
	deFuera   peso                  // de esos, los de equipos que no están en red.json
	porRed    map[netip.Prefix]peso // y de quién son
	extranas  int                   // esperas de preguntas que esta puerta no conoce
}

func nuevoCorreo(p *Puerta) *correo {
	return &correo{p: p, preguntas: map[cual]*pregunta{}, numeros: map[string][]*pregunta{}, buzones: map[string]*buzon{}, porRed: map[netip.Prefix]peso{}}
}

func (c *correo) buzon(nodo string) *buzon {
	b, ok := c.buzones[nodo]
	if !ok {
		b = &buzon{media: 30 * time.Second}
		c.buzones[nodo] = b
	}
	return b
}

func (c *correo) enLinea(b *buzon, ahora time.Time) bool {
	return b != nil && (b.en != nil || ahora.Sub(b.visto) < c.p.l.EnLinea)
}

// reparte entrega la que toca de la cola si el equipo está esperando y tiene sitio. Al quedar libre, el equipo
// pide a todas las puertas a la vez. Si aquí solo esperan los que ya han tenido su turno, se guardan un momento:
// en otra puerta puede esperar alguien que aún no ha tenido ninguno. Sin eso, una sola persona que insista en
// todas las puertas ocupa el equipo tantas veces seguidas como puertas hay.
//
// Una pagada no espera a que quede libre: al acabar, el equipo se queda con lo primero que le llegue de cualquier
// puerta, y podría ser una sin pagar de otra. Se le da antes, si le cabe, y él la pone la siguiente.
func (c *correo) reparte(b *buzon, ahora time.Time) {
	i := elegir(b.cola, b.seguidas)
	switch {
	case b.en == nil || i < 0:
		return
	case b.cola[i].paga != "" && b.en.libres+b.en.pagadas > 0:
	case b.en.libres < 1:
		return
	case ahora.Sub(b.en.desde) < b.en.calma && !slices.ContainsFunc(b.cola, func(q *pregunta) bool { return !q.repite || q.vuelve }):
		return // limpiar vuelve a mirar cada segundo
	}
	q := b.sacarSiguiente()
	e := b.en
	b.en, b.visto = nil, ahora
	q.situacion, q.recogida, q.ultima = entregada, ahora, ahora
	q.entregas++
	q.avisar()
	e.da <- q
}

// devuelve pone otra vez la primera una pregunta que el equipo no llegó a recibir.
func (c *correo) devuelve(q *pregunta) {
	if q.situacion != entregada {
		return
	}
	b := c.buzon(q.nodo)
	q.situacion, q.vuelve = enCola, true
	b.cola = append([]*pregunta{q}, b.cola...)
	q.avisar()
}

func (c *correo) fallar(q *pregunta, codigo string, ahora time.Time) {
	c.sacar(q)
	c.p.pagos.soltar(q.paga, q.id) // sin respuesta no se debe nada
	q.situacion, q.codigo, q.borrar = fallida, codigo, ahora.Add(enlace.GuardaTrozos)
	c.pesa(q, -int64(len(q.enc)+len(q.ct)))
	q.enc, q.ct = "", ""
	q.avisar()
}

func (c *correo) sacar(q *pregunta) {
	b := c.buzones[q.nodo]
	if b == nil {
		return
	}
	for i, x := range b.cola {
		if x == q {
			b.cola = append(b.cola[:i:i], b.cola[i+1:]...)
			return
		}
	}
}

func (c *correo) meter(q *pregunta) {
	c.preguntas[q.cual()] = q
	c.numeros[q.id] = append(c.numeros[q.id], q)
}

func (c *correo) olvidar(q *pregunta) {
	c.sacar(q)
	c.pesa(q, -q.ocupa())
	delete(c.preguntas, q.cual())
	if l := slices.DeleteFunc(c.numeros[q.id], func(x *pregunta) bool { return x == q }); len(l) > 0 {
		c.numeros[q.id] = l
	} else {
		delete(c.numeros, q.id)
	}
}

// limpiar aplica los plazos. Se llama cada segundo.
func (c *correo) limpiar() {
	ahora := c.p.ahora()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, q := range c.preguntas {
		switch q.situacion {
		case enCola:
			if ahora.Sub(q.creada) > c.p.l.CaducaEnCola {
				c.fallar(q, "caducada", ahora)
			} else if !c.enLinea(c.buzones[q.nodo], ahora) {
				c.fallar(q, "sin_equipos", ahora)
			}
		case entregada:
			b := c.buzon(q.nodo)
			perdida := b.en != nil && b.en.desde.After(q.recogida) && ahora.Sub(q.recogida) > perdidaEn
			if perdida || ahora.Sub(q.recogida) > c.p.l.PlazoAcepta {
				if q.entregas >= 3 {
					c.fallar(q, "sin_respuesta", ahora)
				} else {
					c.devuelve(q)
					c.reparte(b, ahora)
				}
			}
		case contestando:
			if ahora.Sub(q.ultima) > c.p.l.SinNoticias {
				c.fallar(q, "equipo_caido", ahora)
			}
		case terminada, fallida:
			if ahora.After(q.borrar) {
				c.olvidar(q)
			}
		}
	}
	for n, b := range c.buzones {
		c.reparte(b, ahora)
		if !c.enLinea(b, ahora) && len(b.cola) == 0 && ahora.Sub(b.visto) > time.Hour {
			delete(c.buzones, n)
		}
	}
}

// lePaso dice si a la red de origen de una pregunta ya le ha tocado con ese equipo en los últimos minutos: las
// contestadas se guardan ese tiempo.
func (c *correo) lePaso(q *pregunta) bool {
	for _, x := range c.preguntas {
		if x != q && x.nodo == q.nodo && x.origen == q.origen && x.clase() == q.clase() && x.situacion != enCola && x.situacion != fallida {
			return true
		}
	}
	return false
}

// lugar y tiempo que faltan para una pregunta en cola.
func (c *correo) lugar(q *pregunta, ahora time.Time) (int, int) {
	b := c.buzones[q.nodo]
	if b == nil {
		return 1, 30
	}
	antes := 0
	var resto time.Duration
	for _, x := range c.preguntas { // las que ya está contestando ese equipo
		if x.nodo == q.nodo && (x.situacion == entregada || x.situacion == contestando) {
			resto = max(resto, b.media-ahora.Sub(x.recogida), 3*time.Second)
			antes++
		}
	}
	puesto := max(b.turnoDe(q), 1)
	return puesto + min(antes, 1), int((resto + time.Duration(puesto-1)*b.media).Round(time.Second).Seconds())
}

// --- Peticiones ---

// postSondeo: un equipo espera, como mucho 25 s, a que llegue una pregunta para él.
func (p *Puerta) postSondeo(w http.ResponseWriter, r *http.Request) {
	var s enlace.ConSobre
	if !p.leerJSON(w, r, enlace.MaxCuerpo, &s) {
		return
	}
	var cu enlace.CuerpoSondeo
	a, err := sobre.AbrirEn(s.Sobre, tipos.TSondeo, &cu)
	if err != nil {
		p.falla(w, r, http.StatusUnauthorized, "firma", "La firma del sondeo no es buena.")
		return
	}
	ahora := p.ahora()
	nodo := sobre.Dir(a.Quien)
	switch d := ahora.Sub(time.UnixMilli(cu.Ms)); {
	case !strings.EqualFold(cu.Red, p.red):
		p.falla(w, r, http.StatusConflict, "otra_red", "Ese mensaje es de otra red.")
		return
	case !enlace.MismoNombre(cu.Puerta, miNombre(r)):
		p.falla(w, r, http.StatusConflict, "otra_puerta", "Ese mensaje es para otra puerta.")
		return
	case d > 90*time.Second || d < -90*time.Second:
		p.falla(w, r, http.StatusConflict, "reloj", "La hora de ese ordenador no coincide con la de la red.")
		return
	case cu.Libres < 0 || cu.Libres > tipos.MaxHuecos || cu.Pagadas < 0 || cu.Pagadas > tipos.MaxHuecos:
		p.falla(w, r, http.StatusBadRequest, "libres", "Número de sitios libres imposible.")
		return
	case !p.vistos.poner(nodo+a.ID, struct{}{}, ahora): // con el firmante: dos equipos pueden escribir lo mismo a la vez
		p.falla(w, r, http.StatusConflict, "repetido", "Ese sondeo ya se ha usado.")
		return
	}
	deFiar := p.quienes.DeFiar(nodo)
	probado := deFiar
	if !probado {
		_, probado = p.probados.leer(nodo, ahora)
	}
	// Los sitios de quien aún no ha demostrado nada son pocos: no pueden echar a los demás.
	lleno := func() {
		w.Header().Set("Retry-After", strconv.Itoa(20+rand.IntN(40)))
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Esta puerta está llena. Prueba con otra o espera un momento.")
	}
	if n := p.sondeos.Add(1); n > int64(p.l.MaxSondeos) && !deFiar {
		p.sondeos.Add(-1)
		lleno()
		return
	}
	defer p.sondeos.Add(-1)
	if !probado {
		if n := p.sinProbar.Add(1); n > int64(p.l.MaxSinProbar) {
			p.sinProbar.Add(-1)
			lleno()
			return
		}
		defer p.sinProbar.Add(-1)
		soltar, ok := p.redes.ocupar(enlace.Origen(r), ahora, false)
		if !ok {
			lleno()
			return
		}
		defer soltar()
	}

	e := p.nuevaEspera(cu.Libres, cu.Pagadas, ahora)
	c := p.correo
	c.mu.Lock()
	b := c.buzon(nodo)
	if b.en != nil { // la conexión anterior del mismo equipo ya no sirve
		close(b.en.da)
	}
	b.en, b.visto, b.origen = e, ahora, enlace.Origen(r)
	c.reparte(b, ahora)
	c.mu.Unlock()

	quitar := func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if b.en == e {
			b.en, b.visto = nil, p.ahora()
		}
		select {
		case q, ok := <-e.da: // llegó una justo al irse
			if ok && q != nil {
				c.devuelve(q)
				c.reparte(b, p.ahora())
			}
		default:
		}
	}
	t := time.NewTimer(p.l.EsperaSondeo)
	defer t.Stop()
	select {
	case q, ok := <-e.da:
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		c.mu.Lock()
		env := enlace.RespuestaSondeo{Pregunta: &enlace.Pregunta{ID: q.id, Enc: q.enc, Ct: q.ct}, Pagada: q.paga != ""}
		c.mu.Unlock()
		escribirJSON(w, r, http.StatusOK, env)
		if err := http.NewResponseController(w).Flush(); err != nil || r.Context().Err() != nil {
			c.mu.Lock()
			c.devuelve(q)
			c.reparte(b, p.ahora())
			c.mu.Unlock()
		}
	case <-t.C:
		quitar()
		w.WriteHeader(http.StatusNoContent)
	case <-r.Context().Done():
		quitar()
	case <-p.cerrada:
		quitar()
		w.WriteHeader(http.StatusNoContent)
	}
}

// miNombre es el nombre con el que se ha llegado a esta puerta. Cuenta el que se pidió al abrir la conexión cifrada:
// solo hay certificado para los suyos, así que otra puerta que reenvíe aquí lo que le mandaron no puede hacer que
// conteste con el nombre de ella, diga lo que diga la cabecera Host. Sin nombre se ha llegado por la dirección
// numérica: la de la conexión es la de este servidor, y si hay un reparto de direcciones por medio no la sabe.
func miNombre(r *http.Request) string {
	switch {
	case r.TLS == nil: // red de pruebas en una máquina, o un intermediario propio que pone el cifrado
		return r.Host
	case r.TLS.ServerName != "":
		return r.TLS.ServerName
	}
	if l, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr); l != nil {
		if ap, err := netip.ParseAddrPort(l.String()); err == nil {
			return ap.Addr().Unmap().String()
		}
	}
	return ""
}

// postPreguntas acepta una pregunta cerrada para un equipo que contesta: uno de red.json o cualquiera con un anuncio vigente.
func (p *Puerta) postPreguntas(w http.ResponseWriter, r *http.Request) {
	var q enlace.Pregunta
	// El límite es del texto cifrado; base64 y las comillas ocupan algo más.
	if !p.leerJSON(w, r, enlace.MaxCuerpo+enlace.MaxCuerpo/2, &q) {
		return
	}
	q.Nodo = strings.ToLower(q.Nodo)
	enc, e1 := sobre.B64.DecodeString(q.Enc)
	ct, e2 := sobre.B64.DecodeString(q.Ct)
	switch {
	case !enlace.EsID(q.ID), !enlace.EsDir(q.Nodo), e1 != nil, e2 != nil, len(enc) != 32, len(ct) < 16:
		p.falla(w, r, http.StatusBadRequest, "pregunta", "La pregunta está mal formada.")
		return
	case len(ct) > enlace.MaxCuerpo:
		p.falla(w, r, http.StatusRequestEntityTooLarge, "tamano", "La conversación es demasiado larga.")
		return
	case !p.quienes.Esta(q.Nodo):
		// Solo a quien ha dicho con su firma quién responde de él.
		p.falla(w, r, http.StatusNotFound, "equipo_desconocido", "Ese ordenador no se ha anunciado aquí para contestar.")
		return
	}
	ahora, de, deCasa, deFiar := p.ahora(), enlace.Origen(r), p.quienes.DeRed(q.Nodo), p.quienes.DeFiar(q.Nodo)
	c, esta := p.correo, cual{q.ID, q.Nodo}
	c.mu.Lock()
	if v := c.preguntas[esta]; v != nil && v.situacion == contestando && ahora.Sub(v.ultima) > p.l.Callado {
		c.fallar(v, "equipo_caido", ahora) // quien pregunta insiste y el equipo calla: se le vuelve a dar
	}
	if v := c.preguntas[esta]; v != nil && v.situacion != fallida { // repetida: no cuesta nada
		igual := v.huella == ([32]byte{}) || v.huella == huellaDe(q)
		lugar, seg := 0, 0
		if v.situacion == enCola {
			lugar, seg = c.lugar(v, ahora)
		}
		c.mu.Unlock()
		if !igual {
			p.falla(w, r, http.StatusConflict, "repetida", "Ya hay otra pregunta con ese identificador.")
			return
		}
		escribirJSON(w, r, http.StatusAccepted, map[string]any{"id": q.ID, "segundos": seg, "puesto": lugar})
		return
	}
	c.mu.Unlock()
	if l := p.pasarA(r, q.Nodo); len(l) > 0 {
		p.pasar(w, r, q, l, de, ahora)
		return
	}
	muchas, porRed := p.traeMuchas(r), p.l.ColaPorRed
	if muchas {
		porRed = max(porRed, p.l.ColaPorEquipo/2) // la mitad de la cola, para que siempre quede sitio a los demás
	}
	// Se mira ya, y otra vez al entrar: volver a probar mientras esperan las de otros no gasta el límite por minuto.
	c.mu.Lock()
	b := c.buzones[q.Nodo]
	esperan := b != nil && b.suyas(de, q.Paga != nil) >= porRed
	c.mu.Unlock()
	yaEsperan := func() {
		w.Header().Set("Retry-After", "20")
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Desde tu conexión a internet ya hay preguntas esperando. Con datos móviles la comparten muchas personas. Prueba dentro de un momento.")
	}
	if esperan {
		yaEsperan()
		return
	}

	// Si un momento antes no se la dejó pagar, puede volver enseguida sin pagar.
	pasa := p.redes.pasaPregunta
	if muchas {
		pasa = p.redes.pasaTraida
	}
	if _, vuelve := p.sinPagar.leer(q.ID, ahora); !vuelve && !pasa(de, ahora) {
		w.Header().Set("Retry-After", "20")
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Has hecho varias preguntas seguidas. Espera unos segundos.")
		return
	}

	paga, dentro := "", false
	if q.Paga != nil {
		if f := p.pagos.admitir(r.Context(), q); f != nil {
			p.sinPagar.poner(q.ID, struct{}{}, ahora)
			p.falla(w, r, f.Estado, f.Codigo, f.Detalle)
			return
		}
		paga = strings.ToLower(q.Paga.Cuenta)
		defer func() {
			if !dentro {
				p.pagos.soltar(paga, q.ID)
			}
		}()
	}

	p.esperarEquipo(r, q.Nodo)
	c.mu.Lock()
	b = c.buzones[q.Nodo]
	tam := int64(len(q.Enc) + len(q.Ct))
	switch {
	case !c.enLinea(b, ahora):
		c.mu.Unlock()
		w.Header().Set("Retry-After", "15")
		p.falla(w, r, http.StatusServiceUnavailable, "sin_equipos", "Ahora no hay ordenadores libres para contestar.")
		return
	case b.suyas(de, paga != "") >= porRed:
		c.mu.Unlock()
		yaEsperan()
		return
	case b.llena(paga != "", p.l.ColaPorEquipo):
		seg := int((time.Duration(len(b.cola)) * b.media / 2).Seconds())
		c.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(min(max(seg, 5), 120)))
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Hay mucha cola. Prueba dentro de un momento.")
		return
	case !c.cabe(&pregunta{deCasa: deCasa, deFiar: deFiar, dueno: b.origen}, tam):
		c.mu.Unlock()
		w.Header().Set("Retry-After", "30")
		p.falla(w, r, http.StatusServiceUnavailable, "llena", "Esta puerta está llena. Prueba con otra.")
		return
	}
	n := c.preguntas[esta]
	switch {
	case n == nil:
		n = &pregunta{id: q.ID, nodo: q.Nodo, deCasa: deCasa, deFiar: deFiar, dueno: b.origen, cambio: make(chan struct{})}
		c.meter(n)
	case n.situacion != fallida: // dos iguales a la vez
		dentro = true
		c.mu.Unlock()
		escribirJSON(w, r, http.StatusAccepted, map[string]any{"id": q.ID})
		return
	default: // había fallado y se intenta otra vez; lo que hubiera de respuesta sigue valiendo
		c.pesa(n, -n.ocupa())
		n.situacion, n.codigo, n.entregas, n.extrana = enCola, "", 0, false
		c.pesa(n, n.ocupa())
		n.avisar()
	}
	dentro = true
	n.enc, n.ct, n.huella, n.creada, n.ultima, n.paga, n.vuelve, n.origen = q.Enc, q.Ct, huellaDe(q), ahora, ahora, paga, false, de
	c.pesa(n, tam)
	b.apuntar(n, c.lePaso(n))
	lugar, seg := c.lugar(n, ahora)
	c.reparte(b, ahora)
	c.mu.Unlock()
	escribirJSON(w, r, http.StatusAccepted, map[string]any{"id": q.ID, "segundos": seg, "puesto": lugar})
}

// esperarEquipo da unos segundos a los equipos que contestan para volver a conectar cuando esta puerta
// acaba de arrancar: sin esto, las primeras visitas recibirían «no hay nadie» sin ser verdad.
func (p *Puerta) esperarEquipo(r *http.Request, nodo string) {
	fin := time.NewTimer(p.l.Arranque)
	defer fin.Stop()
	mira := time.NewTicker(100 * time.Millisecond)
	defer mira.Stop()
	for time.Since(p.nacida) < 2*time.Minute {
		p.correo.mu.Lock()
		en := p.correo.enLinea(p.correo.buzones[nodo], p.ahora())
		p.correo.mu.Unlock()
		if en {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-p.cerrada:
			return
		case <-fin.C:
			return
		case <-mira.C:
		}
	}
}

// postTrozos recibe trozos cifrados del equipo que contesta. Repetirlos no hace daño.
func (p *Puerta) postTrozos(w http.ResponseWriter, r *http.Request) {
	var s enlace.ConSobre
	if !p.leerJSON(w, r, 4*enlace.MaxCuerpo, &s) {
		return
	}
	var cu enlace.CuerpoTrozos
	a, err := sobre.AbrirEn(s.Sobre, enlace.TTrozos, &cu)
	if err != nil {
		p.falla(w, r, http.StatusUnauthorized, "firma", "La firma de los trozos no es buena.")
		return
	}
	nodo := sobre.Dir(a.Quien)
	switch {
	case !strings.EqualFold(cu.Red, p.red):
		p.falla(w, r, http.StatusConflict, "otra_red", "Ese mensaje es de otra red.")
		return
	case cu.ID != r.PathValue("id"), !enlace.EsID(cu.ID), len(cu.Sal) != 32, cu.Desde < 0, cu.Desde+len(cu.Trozos) > enlace.MaxTrozos:
		p.falla(w, r, http.StatusBadRequest, "trozos", "Trozos mal formados.")
		return
	case !p.quienes.Esta(nodo):
		p.falla(w, r, http.StatusForbidden, "equipo_desconocido", "Ese ordenador no se ha anunciado aquí para contestar.")
		return
	}
	de := pregunta{id: cu.ID, nodo: nodo, deCasa: p.quienes.DeRed(nodo), deFiar: p.quienes.DeFiar(nodo), dueno: enlace.Origen(r)}
	tengo, oyentes, err := p.correo.sumaTrozos(de, cu, p.ahora())
	var f *enlace.Fallo
	if errors.As(err, &f) {
		escribirJSON(w, r, f.Estado, map[string]any{"error": f.Codigo, "detalle": f.Detalle, "tengo": tengo, "peticion": idPeticion(r)})
		return
	}
	escribirJSON(w, r, http.StatusOK, enlace.RespuestaTrozos{Tengo: tengo, Oyentes: oyentes})
}

// sumaTrozos los guarda. de dice qué equipo los manda.
func (c *correo) sumaTrozos(de pregunta, cu enlace.CuerpoTrozos, ahora time.Time) (tengo, oyentes int, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tengo, err = c.sumar(de, cu, ahora)
	if q := c.preguntas[de.cual()]; q != nil {
		oyentes = q.oyentes
	}
	return tengo, oyentes, err
}

// oir apunta que alguien empieza (o deja) de leer una respuesta.
func (c *correo) oir(esta cual, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q := c.preguntas[esta]; q != nil {
		q.oyentes = max(0, q.oyentes+n)
	}
}

// porTrozo es lo que ocupa cada uno aunque venga vacío. Sin contarlo, unos equipos que mandaran miles sin nada dentro ocupaban lo que quisieran sin gastar su parte.
const porTrozo = 48

func (c *correo) sumar(de pregunta, cu enlace.CuerpoTrozos, ahora time.Time) (int, error) {
	nodo, q := de.nodo, c.preguntas[de.cual()]
	if q == nil {
		// La pregunta entró por otra puerta: se guardan los trozos por si aquella se cae.
		q = &de
		q.extrana, q.creada, q.recogida, q.cambio = true, ahora, ahora, make(chan struct{})
		if !c.admiteSuelta(q) || !c.cabe(q, 0) {
			return 0, sinSitio()
		}
		c.meter(q)
	}
	if q.sal != cu.Sal {
		if q.viejas[cu.Sal] {
			return len(q.trozos), &enlace.Fallo{Estado: http.StatusConflict, Codigo: "sal_vieja", Detalle: "Esos trozos son de un intento anterior."}
		}
		if q.situacion == terminada {
			return len(q.trozos), nil // ya está contestada: otro intento no aporta nada
		}
		if q.sal != "" { // el equipo se reinició y empieza otra vez
			if q.viejas == nil {
				q.viejas = map[string]bool{}
			}
			if len(q.viejas) >= 8 {
				return len(q.trozos), &enlace.Fallo{Estado: http.StatusConflict, Codigo: "demasiados", Detalle: "Demasiados intentos para una misma pregunta."}
			}
			q.viejas[q.sal] = true
		}
		q.sal, q.trozos = cu.Sal, nil
		c.pesa(q, -q.bytes)
		q.bytes = 0
	}
	if q.situacion != terminada {
		if q.situacion == enCola {
			c.sacar(q)
			q.recogida = ahora
		}
		if q.situacion != contestando {
			q.situacion, q.codigo = contestando, ""
			// El texto cifrado ya no hace falta: el equipo lo tiene.
			c.pesa(q, -int64(len(q.enc)+len(q.ct)))
			q.enc, q.ct = "", ""
		}
		q.ultima = ahora
		if b := c.buzones[nodo]; b != nil {
			b.visto = ahora
		}
	}
	if cu.Desde > len(q.trozos) {
		q.avisar()
		return len(q.trozos), &enlace.Fallo{Estado: http.StatusConflict, Codigo: "faltan", Detalle: fmt.Sprintf("Faltan trozos: aquí hay %d.", len(q.trozos))}
	}
	for i, t := range cu.Trozos {
		n := cu.Desde + i
		if n < len(q.trozos) {
			continue // repetido
		}
		if q.situacion == terminada {
			break
		}
		tam := int64(len(t.Ct))
		if tam > enlace.MaxCuerpo || q.bytes-porTrozo*int64(len(q.trozos))+tam > enlace.MaxBytesFlujo {
			c.fallar(q, "demasiado_larga", ahora)
			return len(q.trozos), &enlace.Fallo{Estado: http.StatusRequestEntityTooLarge, Codigo: "tamano", Detalle: "La respuesta es demasiado larga."}
		}
		tam += porTrozo
		if !c.cabe(q, tam) {
			c.fallar(q, "demasiado_larga", ahora)
			return len(q.trozos), sinSitio()
		}
		q.bytes += tam
		c.pesa(q, tam)
		q.trozos = append(q.trozos, t)
		if t.Fin {
			q.situacion, q.borrar = terminada, ahora.Add(enlace.GuardaTrozos)
			c.p.pagos.terminada(q.paga, q.id, t.Vacia, ahora)
			if b := c.buzones[nodo]; b != nil {
				b.media = (3*b.media + ahora.Sub(q.recogida)) / 4
			}
			c.p.hoy.sumar(ahora, func(h *cuentaHoy) { h.Preguntas++ })
		}
	}
	q.avisar()
	return len(q.trozos), nil
}

// vista es una foto de una pregunta para quien sigue la respuesta.
type vista struct {
	hay       bool
	situacion int
	codigo    string
	sal       string
	total     int
	nuevos    []enlace.TrozoCifrado
	paga      string
	puesto    int
	segundos  int
	cambio    chan struct{}
}

func (c *correo) mirar(esta cual, desde int, ahora time.Time) vista {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.preguntas[esta]
	if q == nil {
		return vista{}
	}
	v := vista{hay: true, situacion: q.situacion, codigo: q.codigo, sal: q.sal, total: len(q.trozos), paga: q.paga, cambio: q.cambio}
	if desde < len(q.trozos) {
		v.nuevos = q.trozos[desde:len(q.trozos):len(q.trozos)]
	}
	switch {
	case q.situacion == enCola:
		v.puesto, v.segundos = c.lugar(q, ahora)
	case q.situacion == contestando && len(q.trozos) == 0:
		// El equipo la tiene y sigue vivo, pero aún no ha escrito nada: está leyendo una conversación
		// larga o terminando otra respuesta.
		if d := ahora.Sub(q.recogida); d > 5*time.Second {
			v.segundos = 3
			if b := c.buzones[q.nodo]; b != nil {
				v.segundos = max(3, int((b.media - d).Seconds()))
			}
		}
	}
	return v
}

var detalles = map[string]string{
	"caducada":        "Nadie ha podido atender la pregunta a tiempo.",
	"sin_equipos":     "Ahora no hay ordenadores libres para contestar.",
	"sin_respuesta":   "El ordenador que debía contestar no responde.",
	"equipo_caido":    "Se ha perdido la conexión con el ordenador que contestaba.",
	"demasiado_larga": "La respuesta era demasiado larga.",
	"no_encontrada":   "Esta puerta no tiene esa pregunta.",
}

// buscar una pregunta por su número. Quien la hizo sabe a qué equipo; si no lo dice, vale la que entró por aquí y, si no, la primera que llegó.
func (c *correo) buscar(id, nodo string) (esta cual, hay bool) {
	if nodo != "" {
		esta = cual{id, nodo}
		return esta, c.preguntas[esta] != nil
	}
	var va *pregunta
	for _, q := range c.numeros[id] {
		if va == nil || va.extrana && !q.extrana || va.extrana == q.extrana && q.creada.Before(va.creada) {
			esta, va = q.cual(), q
		}
	}
	return esta, va != nil
}

// esperarPregunta da unos segundos a que aparezca una pregunta que entró por otra puerta: el equipo que
// contesta reparte sus trozos a varias. Si no aparece, quien pregunta tendrá que entregarla aquí.
func (p *Puerta) esperarPregunta(r *http.Request, id, nodo string) (esta cual, ok bool) {
	c := p.correo
	hay := func(sumar int) (bool, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		var ok bool
		esta, ok = c.buscar(id, nodo)
		cabe := sumar <= 0 || c.extranas < 500
		if cabe {
			c.extranas += sumar
		}
		return ok, cabe
	}
	ok, cabe := hay(1)
	if cabe {
		defer hay(-1)
	}
	fin := time.NewTimer(p.l.EsperaExtrana)
	defer fin.Stop()
	mira := time.NewTicker(100 * time.Millisecond)
	defer mira.Stop()
	for !ok && cabe {
		select {
		case <-r.Context().Done():
			return esta, false
		case <-p.cerrada:
			return esta, false
		case <-fin.C:
			return esta, false
		case <-mira.C:
			ok, _ = hay(0)
		}
	}
	return esta, ok
}

// getFlujo envía la respuesta en directo desde el trozo pedido.
func (p *Puerta) getFlujo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n := 0
	if s := r.URL.Query().Get("desde"); s != "" {
		x, err := strconv.Atoi(s)
		if err != nil || x < 0 || x > enlace.MaxTrozos {
			p.falla(w, r, http.StatusBadRequest, "desde", "El número de trozo no es válido.")
			return
		}
		n = x
	} else if s := r.Header.Get("Last-Event-ID"); s != "" {
		if x, err := strconv.Atoi(s); err == nil && x >= 0 && x < enlace.MaxTrozos {
			n = x + 1
		}
	}
	nodo := strings.ToLower(r.URL.Query().Get("nodo"))
	if !enlace.EsID(id) || nodo != "" && !enlace.EsDir(nodo) {
		p.falla(w, r, http.StatusBadRequest, "pregunta", "Ese identificador no es válido.")
		return
	}
	lleno := func() {
		w.Header().Set("Retry-After", "10")
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Hay demasiadas respuestas abiertas. Prueba con otra puerta.")
	}
	if p.flujos.Add(1) > int64(p.l.MaxFlujos) {
		p.flujos.Add(-1)
		lleno()
		return
	}
	defer p.flujos.Add(-1)
	veces := 1
	if p.traeMuchas(r) {
		veces = p.l.Relevo
	}
	soltar, ok := p.redes.ocuparHasta(enlace.Origen(r), p.ahora(), true, veces)
	if !ok {
		lleno()
		return
	}
	defer soltar()

	if v, llevada := p.llevada(r, id, nodo); llevada {
		p.traerFlujo(w, r, v, id, nodo, n)
		return
	}
	esta, hay := p.esperarPregunta(r, id, nodo)
	if !hay {
		p.falla(w, r, http.StatusNotFound, "no_encontrada", detalles["no_encontrada"])
		return
	}

	rc := http.NewResponseController(w)
	c := w.Header()
	c.Set("Content-Type", "text/event-stream; charset=utf-8")
	c.Set("Cache-Control", "no-store, no-transform")
	c.Set("X-Accel-Buffering", "no")
	escribir := func(s string) bool {
		rc.SetWriteDeadline(time.Now().Add(p.l.EscrituraLenta))
		_, err := w.Write([]byte(s))
		return err == nil && rc.Flush() == nil
	}
	evento := func(nombre string, num int, v any) bool {
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		s := "event: " + nombre + "\ndata: " + string(b) + "\n\n"
		if num >= 0 {
			s = "id: " + strconv.Itoa(num) + "\n" + s
		}
		return escribir(s)
	}
	if !escribir("retry: 1000\n: hola\n\n") {
		return
	}

	p.correo.oir(esta, 1)
	defer p.correo.oir(esta, -1)
	latido := time.NewTicker(time.Second)
	defer latido.Stop()
	sal, puesto, segundos, leida := "", -1, -1, false
	ultimaEspera := time.Time{}
	for {
		ahora := p.ahora()
		v := p.correo.mirar(esta, n, ahora)
		if !v.hay {
			evento("error", -1, enlace.EventoError{Codigo: "caducada", Detalle: "Esa respuesta ya se ha borrado."})
			return
		}
		if v.sal != "" && v.sal != sal {
			if sal != "" { // intento nuevo desde el principio
				n = 0
				v = p.correo.mirar(esta, n, ahora)
			}
			sal = v.sal
			if !evento("sal", -1, enlace.EventoSal{Sal: sal}) {
				return
			}
		}
		for _, t := range v.nuevos {
			if !evento("trozo", n, enlace.EventoTrozo{N: n, Ct: t.Ct, Fin: t.Fin}) {
				return // cliente lento o ido: podrá seguir desde el último número
			}
			if n++; v.paga != "" && !leida {
				leida = true
				p.pagos.leida(v.paga, id)
			}
			if t.Fin {
				return
			}
		}
		if len(v.nuevos) > 0 {
			continue // puede haber más desde que se hizo la foto
		}
		switch v.situacion {
		case fallida:
			evento("error", -1, enlace.EventoError{Codigo: v.codigo, Detalle: detalles[v.codigo]})
			return
		case terminada:
			return // ya los tenía todos
		case enCola:
			// Cada pocos segundos aunque nada cambie: así quien espera sabe que sigue en la cola.
			if v.puesto != puesto || ahora.Sub(ultimaEspera) > 3*time.Second {
				puesto, segundos, ultimaEspera = v.puesto, v.segundos, ahora
				if !evento("espera", -1, enlace.EventoEspera{Segundos: segundos, Puesto: puesto}) {
					return
				}
			}
		case contestando:
			if v.segundos > 0 && ahora.Sub(ultimaEspera) > 3*time.Second {
				ultimaEspera = ahora
				if !evento("espera", -1, enlace.EventoEspera{Segundos: v.segundos}) {
					return
				}
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-p.cerrada:
			return // se corta sin «fin»: quien pregunta sigue por otra puerta
		case <-v.cambio:
		case <-latido.C:
			if !escribir(": sigo\n\n") {
				return
			}
		}
	}
}

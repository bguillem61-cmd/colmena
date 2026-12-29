// Paquete cliente: hace una pregunta a la red. La cierra aquí para un equipo identificado, la entrega
// por cualquier puerta y, si esa puerta falla o engaña, sigue por otra desde el último trozo leído.
//
//   - Las claves de los equipos que contestan salen de red.json, nunca de lo que diga una puerta.
//   - Un trozo que no se puede descifrar nunca se enseña.
//   - La pregunta solo se cierra para equipos del mismo responsable que la persona ha aceptado.
package cliente

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	crand "crypto/rand"
	"encoding/hex"

	"colmena/interno/cifrado"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Motivos de un fallo. Se comprueban con errors.Is; Fallo trae además un texto para la persona.
var (
	ErrSinEquipos  = errors.New("no hay ordenadores libres")
	ErrSinConexion = errors.New("ninguna puerta contesta")
	ErrRota        = errors.New("la respuesta llega alterada")
	ErrCortada     = errors.New("la respuesta se ha cortado a medias")
	ErrCambiada    = errors.New("el equipo ha empezado otra respuesta distinta")
	ErrRechazada   = errors.New("el equipo no puede contestar a esto")
	ErrLimite      = errors.New("demasiadas preguntas seguidas")
)

// Fallo explica por qué no hay respuesta (entera).
type Fallo struct {
	Motivo  error
	Detalle string        // frase en español lista para enseñar
	Espera  time.Duration // cuándo tiene sentido probar otra vez; 0 = no se sabe
	Parcial string        // lo que se llegó a leer
}

func (f *Fallo) Error() string { return f.Detalle }
func (f *Fallo) Unwrap() error { return f.Motivo }

// Estado de una pregunta, para enseñarlo mientras se espera.
type Estado struct {
	Paso     string // buscando, cola, escribiendo, otro_camino, otro_equipo, sin_pagar
	Detalle  string // con «sin_pagar»: por qué va sin pagar, lista para enseñar
	Segundos int    // con «cola»: lo que falta, aproximado
	Puesto   int    // con «cola»: 1 = el siguiente
}

type Opciones struct {
	MaxFichas   int    // 0 = el máximo
	TMil        int    // temperatura en milésimas; 0 = la normal del modelo
	Responsable string // vacío = el del primer equipo de red.json
	Avisar      func(Estado)
	// Pagar, si no es nil, paga la pregunta para ir antes en la cola. Si la puerta no lo admite, la misma
	// pregunta sigue sin pagar.
	Pagar *Pagador
	// Reinicio se llama si el equipo se reinició y su nueva respuesta no empieza igual: hay que borrar
	// lo enseñado. Si es nil, la pregunta termina con ErrCambiada.
	Reinicio func()
}

// Resultado de una pregunta contestada.
type Resultado struct {
	Fin         string // eog, largo, bucle
	Modelo      string // sha256 del manifiesto del modelo que dice haber usado el equipo
	Fichas      int
	Salio       bool // la pregunta ha salido de este ordenador (aquí, siempre)
	Nodo        string
	Responsable string // quién responde legalmente del equipo que ha contestado
	Contacto    string
	Pais        string
	Equipos     int // cuántos equipos han podido leer la pregunta
	ID          string
	Puertas     int // por cuántas puertas ha pasado la respuesta
	Pagadas     int // fichas del vale firmado; 0 = no se ha pagado nada
}

// Tiempos de espera. Las pruebas los acortan.
type Tiempos struct {
	Entregar    time.Duration // que una puerta acepte la pregunta
	Silencio    time.Duration // sin nada, ni «: sigo», la puerta está caída
	SinTrozo    time.Duration // viva pero sin trozos nuevos: se mira también en otra puerta
	SinAvance   time.Duration // nadie da un trozo nuevo: el equipo no contesta
	Reencuentro time.Duration // con la respuesta empezada: lo que se espera a que el equipo aparezca en otra puerta
	Cola        time.Duration // lo más que se espera con las puertas llenas
	Total       time.Duration
}

var tiemposNormales = Tiempos{Entregar: 12 * time.Second, Silencio: 4 * time.Second, SinTrozo: 12 * time.Second,
	SinAvance: 90 * time.Second, Reencuentro: 25 * time.Second, Cola: 3 * time.Minute, Total: 20 * time.Minute}

type Cliente struct {
	red     perfil.Red
	puertas []string
	http    *http.Client
	Tiempos Tiempos
}

// Nuevo prepara un cliente para una red.
func Nuevo(red perfil.Red) (*Cliente, error) {
	c := &Cliente{red: red, http: enlace.NuevoHTTP(red.Perfil.Nombre == "local"), Tiempos: tiemposNormales}
	for _, u := range red.Puertas {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" && !slices.Contains(c.puertas, u) {
			c.puertas = append(c.puertas, u)
		}
	}
	if len(c.puertas) == 0 {
		return nil, errors.New("red.json no trae ninguna puerta")
	}
	if len(red.Contestadores) == 0 {
		return nil, errors.New("en esta red todavía no hay equipos que contesten a personas")
	}
	return c, nil
}

// ConHTTP cambia el cliente HTTP.
func (c *Cliente) ConHTTP(h *http.Client) *Cliente { c.http = h; return c }

// Equipos de un responsable. Con el texto vacío, los del primero de red.json.
func (c *Cliente) Equipos(responsable string) []perfil.Contestador {
	if responsable == "" {
		responsable = c.red.Contestadores[0].Responsable
	}
	var r []perfil.Contestador
	for _, x := range c.red.Contestadores {
		if x.Responsable == responsable {
			r = append(r, x)
		}
	}
	return r
}

// Preguntar hace una pregunta y llama a cada con el texto nuevo según llega. Si falla devuelve *Fallo,
// o el error del contexto si se ha cancelado.
func (c *Cliente) Preguntar(ctx context.Context, mensajes []motor.Mensaje, o Opciones, cada func(string)) (Resultado, error) {
	res := Resultado{Salio: true}
	if len(mensajes) == 0 {
		return res, &Fallo{Motivo: ErrRechazada, Detalle: "No hay ninguna pregunta."}
	}
	conv := enlace.Conversacion{MaxFichas: o.MaxFichas, TMil: o.TMil}
	if conv.MaxFichas <= 0 || conv.MaxFichas > tipos.MaxFichas {
		conv.MaxFichas = tipos.MaxFichas
	}
	for _, m := range mensajes {
		conv.Mensajes = append(conv.Mensajes, enlace.MensajeClaro{Rol: m.Rol, Texto: m.Texto})
	}
	claro, err := json.Marshal(conv)
	if err != nil {
		return res, err
	}
	if claro = enlace.Rellenar(claro, enlace.RellenoPregunta); len(claro) > enlace.MaxPregunta {
		return res, &Fallo{Motivo: motor.ErrLarga, Detalle: "La conversación es demasiado larga. Empieza una nueva o acorta el texto."}
	}
	equipos := c.Equipos(o.Responsable)
	if len(equipos) == 0 {
		return res, &Fallo{Motivo: ErrSinEquipos, Detalle: "Ese responsable no tiene ningún ordenador en esta red."}
	}
	avisar := o.Avisar
	if avisar == nil {
		avisar = func(Estado) {}
	}
	avisar(Estado{Paso: "buscando"})
	ctx, fin := context.WithTimeout(ctx, c.Tiempos.Total)
	defer fin()
	c.ordenar(ctx, equipos)
	var ultimo *Fallo
	for i, e := range equipos {
		if i > 0 {
			avisar(Estado{Paso: "otro_equipo"})
		}
		p := &pregunta{c: c, e: e, o: o, avisar: avisar, cada: cada, puertas: map[string]bool{}}
		if err := p.cerrar(claro); err != nil {
			ultimo = &Fallo{Motivo: ErrSinEquipos, Detalle: "La clave de ese ordenador en red.json no es válida."}
			continue
		}
		err := p.preparar(ctx)
		if err == nil {
			err = p.correr(ctx)
		}
		res.Pagadas += p.pagar() // también si se corta: se paga lo leído
		if p.entregada {
			res.Equipos++
		}
		res.Nodo, res.Responsable, res.Contacto, res.Pais, res.ID, res.Puertas = strings.ToLower(e.Nodo), e.Responsable, e.Contacto, e.Pais, p.id, len(p.puertas)
		if err == nil {
			res.Fin, res.Modelo, res.Fichas = p.fin.Fin, p.fin.Modelo, p.fin.Fichas
			return res, nil
		}
		if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return res, ctx.Err()
		}
		var f *Fallo
		if !errors.As(err, &f) {
			return res, err
		}
		f.Parcial = p.texto.String()
		// Con parte de la respuesta ya enseñada no se empieza otra distinta sin que la persona lo pida.
		if f.Parcial != "" {
			if errors.Is(f, ErrSinEquipos) || errors.Is(f, ErrSinConexion) {
				f.Motivo, f.Detalle = ErrCortada, "La respuesta se ha cortado a medias. Prueba otra vez."
			}
			return res, f
		}
		if errors.Is(f, ErrRechazada) || errors.Is(f, motor.ErrLarga) || errors.Is(f, ErrLimite) {
			return res, f
		}
		if ultimo == nil || errors.Is(ultimo, ErrSinConexion) {
			ultimo = f
		}
	}
	return res, ultimo
}

// ordenar pone primero los equipos con menos cola. Es solo una pista: no cambia de quién son las claves.
func (c *Cliente) ordenar(ctx context.Context, e []perfil.Contestador) {
	rand.Shuffle(len(e), func(i, j int) { e[i], e[j] = e[j], e[i] })
	if len(e) < 2 {
		return
	}
	ctx, fin := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer fin()
	var s struct {
		C []struct {
			Nodo    string `json:"nodo"`
			EnLinea bool   `json:"en_linea"`
			Espera  *int   `json:"espera_s"`
		} `json:"contestadores"`
	}
	u := c.puertas[rand.IntN(len(c.puertas))]
	if _, err := enlace.Pedir(ctx, c.http, http.MethodGet, u+"/v1/estado", nil, &s, 1<<20); err != nil {
		return
	}
	peso := map[string]int{}
	for _, x := range s.C {
		if x.EnLinea {
			peso[strings.ToLower(x.Nodo)] = 1
			if x.Espera != nil {
				peso[strings.ToLower(x.Nodo)] += max(0, *x.Espera)
			}
		}
	}
	slices.SortStableFunc(e, func(a, b perfil.Contestador) int {
		x, y := peso[strings.ToLower(a.Nodo)], peso[strings.ToLower(b.Nodo)]
		if x == 0 {
			x = 1 << 30
		}
		if y == 0 {
			y = 1 << 30
		}
		return x - y
	})
}

// pregunta cerrada para un equipo concreto.
type pregunta struct {
	c      *Cliente
	e      perfil.Contestador
	o      Opciones
	avisar func(Estado)
	cada   func(string)

	id        string
	cuerpo    enlace.Pregunta
	exp       func(string) ([]byte, error)
	sal       string
	flujo     *cifrado.Flujo
	sig       int // siguiente trozo que se espera
	texto     strings.Builder
	saltar    string // tras un reinicio: lo que ya se ha enseñado y debe repetirse igual
	fin       enlace.TrozoClaro
	acabada   bool
	entregada bool
	aceptada  bool            // el equipo ha dicho que la tiene
	enCola    time.Time       // última noticia de que sigue en la cola
	cola      time.Duration   // tiempo ya pasado en colas
	puertas   map[string]bool // las que han dado algún trozo bueno
	turno     uint64          // en el que se firmó que se paga
	pagada    bool            // alguna puerta la ha aceptado pagada
	fichas    int             // las que el equipo dice llevar escritas
}

func (p *pregunta) cerrar(claro []byte) error {
	var b [32]byte
	if _, err := crand.Read(b[:]); err != nil {
		return err
	}
	p.id = hex.EncodeToString(b[:])
	pub, err := sobre.B64.DecodeString(p.e.ClaveX)
	if err != nil {
		return err
	}
	enc, ct, exp, err := cifrado.Cerrar(pub, p.id, claro)
	if err != nil {
		return err
	}
	p.exp = exp
	p.cuerpo = enlace.Pregunta{ID: p.id, Nodo: strings.ToLower(p.e.Nodo), Enc: sobre.B64.EncodeToString(enc), Ct: sobre.B64.EncodeToString(ct)}
	return nil
}

// preparar firma que la pregunta se paga, si toca.
func (p *pregunta) preparar(ctx context.Context) error {
	if p.o.Pagar == nil {
		return nil
	}
	f, t, err := p.o.Pagar.Firmar(ctx, p.id, p.cuerpo.Nodo)
	if err != nil {
		return err
	}
	p.cuerpo.Paga, p.turno = &f, t
	return nil
}

// margenFichas: alguna ficha no escribe nada, como la que cierra la respuesta.
const margenFichas = 4

// pagar firma el vale de lo leído y lo entrega por detrás. Devuelve las fichas pagadas. No se fía del
// número que da el equipo: cada ficha escribe al menos un byte, así que no puede haber más que letras.
func (p *pregunta) pagar() int {
	n := min(p.fichas, p.texto.Len()+margenFichas, tipos.MaxFichas)
	if !p.pagada || n < 1 || p.texto.Len() == 0 {
		return 0
	}
	s, err := p.o.Pagar.Vale(p.id, p.cuerpo.Nodo, p.turno, n)
	if err != nil {
		return 0
	}
	p.o.Pagar.EntregarDetras(s)
	return n
}

// Resultado de un intento con una puerta.
type salida int

const (
	terminada   salida = iota
	caida              // no contesta o ha cortado
	muda               // contesta, pero no da trozos nuevos
	llena              // pide esperar
	mismaPuerta        // hay que volver a pedir desde otro número
	sinEquipo          // la puerta dice que el equipo no está
	rota               // ha dado algo que no se puede descifrar
)

// correr prueba puertas, en el orden que toca a esta pregunta, hasta tener la respuesta entera.
func (p *pregunta) correr(ctx context.Context) error {
	orden := enlace.Orden(p.id, p.c.puertas)
	n := len(orden)
	avance, llenasDesde := time.Now(), time.Time{}
	ult := map[string]salida{} // lo último que ha pasado con cada puerta desde el último avance
	pasos, seguidas := 0, 0
	var espera time.Duration
	hubo := false
	for i := 0; ; {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return &Fallo{Motivo: ErrCortada, Detalle: "La respuesta tarda demasiado. Prueba otra vez."}
			}
			return ctx.Err()
		}
		u := orden[i%n]
		antes := p.sig
		s := caida
		err := p.entregar(ctx, u)
		var f *enlace.Fallo
		switch {
		case err == nil:
			hubo, p.entregada = true, true
			if s, err = p.escuchar(ctx, u); err != nil {
				return err
			}
		case errors.As(err, &f):
			hubo = true
			switch {
			case f.Estado == http.StatusTooManyRequests || f.Codigo == "llena":
				s, espera = llena, max(f.Espera, time.Second)
			case f.Estado == http.StatusServiceUnavailable || f.Estado == http.StatusNotFound:
				s = sinEquipo
			case f.Estado == http.StatusRequestEntityTooLarge:
				return &Fallo{Motivo: motor.ErrLarga, Detalle: f.Detalle}
			}
		}
		if s == terminada {
			return nil
		}
		if p.enCola.After(avance) { // esperar turno no es estar parado
			avance, pasos = p.enCola, 0
			clear(ult)
		}
		if p.sig != antes {
			avance, pasos = time.Now(), 0
			clear(ult)
		}
		if s == mismaPuerta {
			if seguidas++; seguidas <= 2 {
				continue
			}
			s = muda // siempre le falta algo: no es de fiar
		}
		seguidas = 0
		pasos++
		ult[u] = s
		cuenta := map[salida]int{}
		for _, x := range ult {
			cuenta[x]++
		}
		// Si la respuesta ya había empezado, el equipo está vivo: puede tardar en volver a conectar con las
		// puertas que quedan, sobre todo si alguna acaba de arrancar.
		vuelve := p.sig > 0 && time.Since(avance) < p.c.Tiempos.Reencuentro
		tope := p.c.Tiempos.SinAvance
		if p.aceptada { // la tiene y está leyendo una conversación larga o terminando otra respuesta
			tope *= 2
		}
		switch {
		case !vuelve && (cuenta[sinEquipo] == n || pasos >= 2*n && cuenta[sinEquipo] > 0 && cuenta[muda]+cuenta[llena] == 0):
			return &Fallo{Motivo: ErrSinEquipos, Detalle: "Ahora no hay ordenadores libres para contestar. Prueba en un momento.", Espera: 15 * time.Second}
		case cuenta[rota] == n || pasos >= 2*n && cuenta[rota] > 0 && cuenta[muda]+cuenta[llena] == 0:
			return &Fallo{Motivo: ErrRota, Detalle: "La respuesta llega alterada por el camino y no se puede enseñar."}
		case !hubo && pasos >= 2*n:
			return &Fallo{Motivo: ErrSinConexion, Detalle: "No se llega a la red. Mira si hay conexión a internet."}
		case cuenta[llena] > 0 && cuenta[llena]+cuenta[caida]+cuenta[sinEquipo] == n: // se espera lo que pidan, con un límite
			if llenasDesde.IsZero() {
				llenasDesde = time.Now()
			}
			if time.Since(llenasDesde)+espera > p.c.Tiempos.Cola {
				return &Fallo{Motivo: ErrLimite, Detalle: "Hay mucha gente preguntando. Prueba dentro de un momento.", Espera: espera}
			}
			p.avisar(Estado{Paso: "cola", Segundos: int(espera.Seconds())})
			dormir(ctx, espera)
			clear(ult)
			pasos = 0
		case time.Since(avance) > tope:
			return &Fallo{Motivo: ErrSinEquipos, Detalle: "El ordenador que debía contestar no responde. Prueba otra vez.", Espera: 5 * time.Second}
		case n > 1 && s != sinEquipo && s != llena:
			p.avisar(Estado{Paso: "otro_camino"})
		}
		if i++; i%n == 0 {
			dormir(ctx, 700*time.Millisecond)
		}
	}
}

func dormir(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// entregar da la pregunta a una puerta. Repetirla no hace daño: es la misma, con el mismo número.
func (p *pregunta) entregar(ctx context.Context, u string) error {
	c, fin := context.WithTimeout(ctx, p.c.Tiempos.Entregar)
	defer fin()
	var r struct {
		Segundos int `json:"segundos"`
		Puesto   int `json:"puesto"`
	}
	_, err := enlace.Pedir(c, p.c.http, http.MethodPost, u+"/v1/preguntas", p.cuerpo, &r, enlace.MaxCuerpo)
	var f *enlace.Fallo
	if errors.As(err, &f) && f.Estado == http.StatusPaymentRequired && p.cuerpo.Paga != nil { // la misma, sin pagar
		p.cuerpo.Paga = nil
		p.avisar(Estado{Paso: "sin_pagar", Detalle: f.Detalle})
		return p.entregar(ctx, u)
	}
	if err == nil && p.cuerpo.Paga != nil {
		p.pagada = true
	}
	if errors.As(err, &f) && f.Estado == http.StatusConflict {
		return nil // ya la tenía
	}
	if err == nil && r.Puesto > 1 {
		p.avisar(Estado{Paso: "cola", Segundos: r.Segundos, Puesto: r.Puesto})
	}
	return err
}

// escuchar lee la respuesta de una puerta hasta que termina o deja de servir.
func (p *pregunta) escuchar(ctx context.Context, u string) (salida, error) {
	c, cortar := context.WithCancel(ctx)
	defer cortar()
	perro := time.AfterFunc(p.c.Tiempos.Silencio+2*time.Second, cortar)
	defer perro.Stop()
	desde := p.sig
	r, err := http.NewRequestWithContext(c, http.MethodGet, u+"/v1/preguntas/"+p.id+"/flujo?desde="+strconv.Itoa(desde), nil)
	if err != nil {
		return caida, nil
	}
	r.Header.Set("Accept", "text/event-stream")
	resp, err := p.c.http.Do(r)
	if err != nil {
		return p.parado(ctx, caida)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return caida, nil
	}
	trozo := time.Now()
	entra := trozo
	defer func() {
		if p.enCola.After(entra) {
			p.cola += p.enCola.Sub(entra)
		}
	}()
	flujo, sal, sig := p.flujo, p.sal, p.sig
	l := lector{r: bufio.NewReaderSize(resp.Body, 32<<10)}
	for {
		ev, err := l.siguiente()
		if err != nil {
			return p.parado(ctx, caida)
		}
		perro.Reset(p.c.Tiempos.Silencio)
		if ev.tipo == ":" || ev.tipo == "espera" {
			if ev.tipo == "espera" {
				var d enlace.EventoEspera
				if json.Unmarshal([]byte(ev.datos), &d) == nil && d.Segundos >= 0 && d.Segundos < 3600 {
					p.avisar(Estado{Paso: "cola", Segundos: d.Segundos, Puesto: d.Puesto})
					// La cola se respeta un tiempo; pasado ese límite, una puerta podría estar engañando.
					if p.cola+time.Since(entra) < p.c.Tiempos.Cola {
						trozo = time.Now()
						p.enCola = trozo
					}
				}
			}
			// La puerta vive, pero puede estar escondiendo trozos: se mira también en las demás.
			if time.Since(trozo) > p.c.Tiempos.SinTrozo && len(p.c.puertas) > 1 || time.Since(trozo) > p.c.Tiempos.SinAvance {
				return muda, nil
			}
			continue
		}
		switch ev.tipo {
		case "error":
			var d enlace.EventoError
			json.Unmarshal([]byte(ev.datos), &d)
			switch d.Codigo {
			case "sin_equipos", "caducada", "sin_respuesta", "equipo_caido":
				return sinEquipo, nil
			}
			return caida, nil
		case "sal":
			var d enlace.EventoSal
			if json.Unmarshal([]byte(ev.datos), &d) != nil {
				return rota, nil
			}
			p.aceptada = true
			if d.Sal == sal {
				continue
			}
			// No se da por buena hasta abrir un trozo con ella: la puerta podría inventarla.
			f, err := cifrado.NuevoFlujo(p.exp, p.id, d.Sal)
			if err != nil {
				return rota, nil
			}
			flujo, sal = f, d.Sal
			if sig = 0; desde > 0 {
				resp.Body.Close()
				return p.desdeCero(ctx, u)
			}
		case "trozo":
			var d enlace.EventoTrozo
			if json.Unmarshal([]byte(ev.datos), &d) != nil || flujo == nil {
				return rota, nil
			}
			if d.N < sig {
				continue
			}
			if d.N > sig {
				return mismaPuerta, nil
			}
			ct, err := sobre.B64.DecodeString(d.Ct)
			if err != nil {
				return rota, nil
			}
			claro, err := flujo.Abrir(ct, d.Fin)
			if err != nil {
				return rota, nil
			}
			if sal != p.sal { // primera prueba de que esa sal es del equipo de verdad
				if err := p.reiniciar(); err != nil {
					return rota, err
				}
				p.sal, p.flujo = sal, flujo
			}
			sig++
			p.sig = sig
			p.puertas[u] = true
			trozo = time.Now()
			perro.Stop() // lo que tarde quien recibe el texto no es culpa de la puerta
			fin, err := p.recibir(claro, d.Fin)
			perro.Reset(p.c.Tiempos.Silencio)
			if err != nil || fin {
				return terminada, err
			}
		}
	}
}

// desdeCero vuelve a pedir la respuesta entera porque el equipo la ha empezado de nuevo.
func (p *pregunta) desdeCero(ctx context.Context, u string) (salida, error) {
	guarda := *p // si la sal era inventada, se sigue con lo que había
	p.sal, p.flujo, p.sig = "", nil, 0
	if p.saltar == "" {
		p.saltar = p.texto.String()
	}
	s, err := p.escuchar(ctx, u)
	if p.sal == "" && err == nil { // no ha llegado ni un trozo bueno
		p.sal, p.flujo, p.sig, p.saltar = guarda.sal, guarda.flujo, guarda.sig, guarda.saltar
	}
	return s, err
}

// reiniciar prepara la repetición: si el texto nuevo empieza igual, la persona no nota nada.
func (p *pregunta) reiniciar() error {
	if p.sal == "" && p.saltar == "" {
		return nil
	}
	if p.saltar == "" {
		p.saltar = p.texto.String()
	}
	p.sig = 0
	return nil
}

func (p *pregunta) parado(ctx context.Context, s salida) (salida, error) {
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return s, ctx.Err()
	}
	return s, nil
}

// recibir entrega el texto de un trozo ya descifrado. Devuelve true si era el último.
func (p *pregunta) recibir(claro []byte, ultimo bool) (bool, error) {
	var t enlace.TrozoClaro
	if json.Unmarshal(claro, &t) != nil {
		return false, &Fallo{Motivo: ErrRota, Detalle: "El ordenador que contesta ha enviado algo que no se entiende."}
	}
	if t.Fichas > 0 {
		p.fichas = t.Fichas
	}
	if t.T != "" {
		nuevo := t.T
		if p.saltar != "" { // repetición tras un reinicio
			k := min(len(p.saltar), len(nuevo))
			if p.saltar[:k] == nuevo[:k] {
				p.saltar, nuevo = p.saltar[k:], nuevo[k:]
			} else {
				if p.o.Reinicio == nil {
					return false, &Fallo{Motivo: ErrCambiada, Detalle: "El ordenador que contestaba se ha reiniciado y su respuesta ha cambiado. Pregunta otra vez."}
				}
				nuevo = p.texto.String()[:p.texto.Len()-len(p.saltar)] + nuevo
				p.texto.Reset()
				p.saltar = ""
				p.o.Reinicio()
			}
		}
		if nuevo != "" {
			if p.texto.Len() == 0 {
				p.avisar(Estado{Paso: "escribiendo"})
			}
			p.texto.WriteString(nuevo)
			if p.cada != nil {
				p.cada(nuevo)
			}
		}
	}
	if !ultimo {
		return false, nil
	}
	p.fin, p.acabada = t, true
	switch t.Fin {
	case "eog", "largo", "bucle":
		return true, nil
	case "error":
		f := &Fallo{Motivo: ErrRechazada, Detalle: t.Detalle}
		if f.Detalle == "" {
			f.Detalle = "El ordenador que contesta no ha podido con esta pregunta."
		}
		if t.Codigo == "demasiado_larga" {
			f.Motivo = motor.ErrLarga
		}
		return true, f
	}
	return true, &Fallo{Motivo: ErrCortada, Detalle: fmt.Sprintf("La respuesta se ha parado antes de tiempo (%s).", t.Fin)}
}

// lector de «text/event-stream». Los comentarios salen con tipo «:».
type lector struct{ r *bufio.Reader }

type evento struct{ tipo, datos string }

func (l *lector) siguiente() (evento, error) {
	var e evento
	for {
		s, err := l.linea()
		if err != nil {
			return e, err
		}
		switch {
		case s == "":
			if e.datos != "" || e.tipo != "" {
				return e, nil
			}
		case s[0] == ':':
			if e.tipo == "" && e.datos == "" {
				return evento{tipo: ":"}, nil
			}
		default:
			k, v, _ := strings.Cut(s, ":")
			v = strings.TrimPrefix(v, " ")
			switch k {
			case "event":
				e.tipo = v
			case "data":
				if e.datos != "" {
					e.datos += "\n"
				}
				e.datos += v
			}
		}
	}
}

// linea corta las líneas imposibles de largas: una puerta no puede llenar la memoria.
func (l *lector) linea() (string, error) {
	var b []byte
	for {
		p, err := l.r.ReadSlice('\n')
		b = append(b, p...)
		if len(b) > 256<<10 {
			return "", errors.New("línea demasiado larga")
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
}

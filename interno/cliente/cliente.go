// Paquete cliente: hace una pregunta a la red. La cierra aquí para un equipo identificado, la entrega
// por cualquier puerta y, si esa puerta falla o engaña, sigue por otra desde el último trozo leído.
//
//   - Las claves de los equipos que contestan salen de red.json o de un anuncio firmado por el propio equipo, nunca de lo que diga una puerta.
//   - Un trozo que no se puede descifrar nunca se enseña.
//   - La pregunta solo se cierra para equipos del mismo responsable que la persona ha aceptado. Si no contestan, se dice: pasar a otro lo
//     decide ella.
//   - Entra por una puerta que no es de quien contesta, y la elige este ordenador: si no, él sabría qué se pregunta y también desde dónde. Si
//     solo queda alguna suya, se avisa antes de mandarla.
package cliente

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	crand "crypto/rand"
	"encoding/hex"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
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
	// ErrElegir es un ErrSinEquipos que no se arregla esperando: la persona tiene que decir quién quiere que conteste.
	ErrElegir = fmt.Errorf("hay que elegir quién contesta: %w", ErrSinEquipos)
	// errOtroNumero: alguien ha ocupado el número de la pregunta con otra cosa, quizá una puerta por la que ha pasado. Con otro número se arregla.
	errOtroNumero = errors.New("el número de la pregunta está ocupado")
)

const (
	maxNumeros = 6         // que se prueban con un mismo equipo: uno más que las puertas de otra gente en las que espera
	sospecha   = time.Hour // lo que va la última una puerta que ha visto pasar un número que luego ha salido mal
)

// Fallo explica por qué no hay respuesta (entera).
type Fallo struct {
	Motivo  error
	Detalle string        // frase en español lista para enseñar
	Espera  time.Duration // cuándo tiene sentido probar otra vez; 0 = no se sabe
	Parcial string        // lo que se llegó a leer
	Otros   int           // si no contesta el responsable elegido: cuántos otros hay conectados. Nunca se les pregunta sin permiso
}

func (f *Fallo) Error() string { return f.Detalle }
func (f *Fallo) Unwrap() error { return f.Motivo }

// Estado de una pregunta, para enseñarlo mientras se espera.
type Estado struct {
	Paso     string // buscando, cola, escribiendo, otro_camino, otro_equipo, sin_pagar, puerta_suya
	Detalle  string // con «sin_pagar», por qué va sin pagar, y con «puerta_suya», qué va a saber quien contesta: listas para enseñar
	Segundos int    // con «cola»: lo que falta, aproximado
	Puesto   int    // con «cola»: 1 = el siguiente
}

type Opciones struct {
	MaxFichas   int    // 0 = el máximo
	TMil        int    // temperatura en milésimas; 0 = la normal del modelo
	Responsable string // contestadores.Responsable.ID; vacío = el que eligió la persona o, si no ha elegido, el primero de red.json
	Avisar      func(Estado)
	SoloAjenas  bool // no mandarla nunca por una puerta de quien contesta: antes se queda sin respuesta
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
	g       *contestadores.Guia
	http    *http.Client
	Tiempos Tiempos

	mu    sync.Mutex
	malas map[string]time.Time // puertas sospechosas, y desde cuándo
}

// Nuevo prepara un cliente que solo parte de red.json y no recuerda nada.
func Nuevo(red perfil.Red) (*Cliente, error) {
	return Con(red, contestadores.NuevaGuia(contestadores.ConfigGuia{Red: red}))
}

// Con prepara un cliente con lo que ya se sabe de por dónde se entra y quién contesta.
func Con(red perfil.Red, g *contestadores.Guia) (*Cliente, error) {
	c := &Cliente{red: red, g: g, http: g.HTTP(), Tiempos: tiemposNormales}
	if len(g.Puertas()) == 0 && !g.Busca() {
		return nil, errors.New("red.json no trae ninguna puerta y no hay otra apuntada")
	}
	return c, nil
}

// Guia con la que busca este cliente.
func (c *Cliente) Guia() *contestadores.Guia { return c.g }

// ConHTTP cambia el cliente HTTP.
func (c *Cliente) ConHTTP(h *http.Client) *Cliente { c.http = h; c.g.ConHTTP(h); return c }

// quien dice a qué responsable se pregunta: el que se pide, el que eligió la persona o, si no ha elegido, el primero de red.json.
func (c *Cliente) quien(ctx context.Context, id string) (r contestadores.Responsable, err error) {
	mal := c.g.AlDia(ctx)
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	elige := func(s string, a ...any) error {
		f := &Fallo{Motivo: ErrElegir, Detalle: fmt.Sprintf(s, a...), Otros: c.otros("")}
		if mal != nil && f.Otros == 0 {
			f.Motivo, f.Detalle = ErrSinConexion, "No se llega a la red. Mira si hay conexión a internet."
		}
		return f
	}
	e := c.g.HaElegido()
	switch {
	case id != "":
		if r, ok := c.g.Buscar(id); ok {
			return r, nil
		}
		return r, elige("Ese responsable no tiene ahora ningún ordenador en esta red.")
	case e != nil:
		if r, ok := c.g.Elegido(); ok {
			return r, nil
		}
		return r, elige("«%s», a quien elegiste, ya no se anuncia en esta red con ese nombre y ese contacto. Elige quién quieres que conteste.", e.Nombre)
	case len(c.red.Contestadores) == 0:
		return r, elige("Todavía no has elegido quién quieres que conteste. Quien contesta puede leer la pregunta.")
	}
	r, _ = c.g.Buscar(c.red.Contestadores[0].Responsable)
	return r, nil
}

// otros cuenta los responsables conectados, sin contar uno.
func (c *Cliente) otros(menos string) (n int) {
	for _, r := range c.g.Responsables() {
		if r.EnLinea && r.ID != menos {
			n++
		}
	}
	return n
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
	avisar := o.Avisar
	if avisar == nil {
		avisar = func(Estado) {}
	}
	avisar(Estado{Paso: "buscando"})
	ctx, fin := context.WithTimeout(ctx, c.Tiempos.Total)
	defer fin()
	quien, err := c.quien(ctx, o.Responsable)
	if err != nil {
		return res, err
	}
	var ultimo *Fallo
	for i, e := range c.g.Suyos(quien) {
		if i > 0 {
			avisar(Estado{Paso: "otro_equipo"})
		}
		ajenas, suyas := c.g.ParaEntrar(e.Nodo)
		p := &pregunta{c: c, e: e, o: o, avisar: avisar, cada: cada, por: ajenas, puertas: map[string]bool{}, presentado: map[string]bool{}, atras: c.sospechosas()}
		var err error
		for p.numeros = 1; ; p.numeros++ {
			if len(p.por) == 0 { // solo quedan las suyas
				if o.SoloAjenas || len(suyas) == 0 {
					err = &Fallo{Motivo: ErrSinConexion, Detalle: fmt.Sprintf("No encuentro ninguna puerta que no sea de «%s», que es quien contesta, y no le mando la pregunta por una suya.", e.Responsable)}
					break
				}
				avisar(Estado{Paso: "puerta_suya", Detalle: fmt.Sprintf("Solo se llega a «%s» por una puerta suya: además de leer tu pregunta, puede saber desde qué conexión a internet la haces.", e.Responsable)})
				p.por, suyas = suyas, nil
			}
			if err = p.cerrar(claro); err != nil {
				err = &Fallo{Motivo: ErrSinEquipos, Detalle: "La clave de ese ordenador no es válida."}
			} else if err = p.preparar(ctx); err == nil {
				err = p.correr(ctx)
			}
			if p.sig == 0 && p.texto.Len() == 0 && len(suyas) > 0 && !o.SoloAjenas && ctx.Err() == nil && (errors.Is(err, ErrSinEquipos) || errors.Is(err, ErrSinConexion)) {
				p.por = nil // por las de otra gente no se llega
				continue
			}
			if !errors.Is(err, errOtroNumero) {
				break
			}
		}
		res.Pagadas += p.pagar() // también si se corta: se paga lo leído
		if p.entregada {
			res.Equipos++
		}
		c.g.Sirvieron(slices.Collect(maps.Keys(p.puertas)))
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
	if errors.Is(ultimo, ErrSinEquipos) || errors.Is(ultimo, ErrSinConexion) {
		if ultimo.Otros = c.otros(quien.ID); ultimo.Otros > 0 {
			ultimo.Detalle += fmt.Sprintf(" «%s» no contesta ahora, y hay otros que sí: puedes esperar o elegir a otro.", quien.Nombre)
		}
	}
	return res, ultimo
}

// pregunta cerrada para un equipo concreto.
type pregunta struct {
	c      *Cliente
	e      perfil.Contestador
	o      Opciones
	por    []string // puertas por las que se le busca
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
	numeros   int             // cuántos números lleva
	primera   string          // la primera puerta que ha visto este
	// a qué puertas se les ha dicho ya quién es el equipo
	presentado map[string]bool
	atras      []string // las que vieron antes los que salieron mal: van las últimas
}

func (p *pregunta) cerrar(claro []byte) error {
	var b [32]byte
	if _, err := crand.Read(b[:]); err != nil {
		return err
	}
	p.id, p.primera, p.pagada, p.aceptada = hex.EncodeToString(b[:]), "", false, false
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

// otroNumero dice si merece la pena cerrar la pregunta con otro número: no se ha leído nada y quedan intentos. La primera puerta que vio este es
// la única que ha podido estropearlo para las demás, así que la próxima vez va la última.
func (p *pregunta) otroNumero() bool {
	if p.sig > 0 || p.texto.Len() > 0 || p.numeros >= maxNumeros {
		return false
	}
	if p.primera != "" {
		p.c.sospechar(p.primera)
	}
	p.atras = p.c.sospechosas()
	return true
}

func (c *Cliente) sospechar(u string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.malas == nil {
		c.malas = map[string]time.Time{}
	}
	c.malas[u] = time.Now()
}

// sospechosas son las que van las últimas, primero la que lo es desde hace más tiempo. Puede haber alguna buena entre ellas: se siguen usando.
func (c *Cliente) sospechosas() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.malas, func(_ string, t time.Time) bool { return time.Since(t) > sospecha })
	return slices.SortedFunc(maps.Keys(c.malas), func(a, b string) int { return c.malas[a].Compare(c.malas[b]) })
}

// correr prueba puertas, por orden, hasta tener la respuesta entera.
func (p *pregunta) correr(ctx context.Context) error {
	orden := slices.Clone(p.por)
	slices.SortStableFunc(orden, func(a, b string) int { return slices.Index(p.atras, a) - slices.Index(p.atras, b) }) // -1 si no está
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
			case f.Estado == http.StatusConflict: // tiene ese número con otra cosa dentro
				if p.otroNumero() {
					return errOtroNumero
				}
				if s, err = p.escuchar(ctx, u); err != nil { // si el equipo ya le ha dado la respuesta, se lee igual
					return err
				}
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
			if p.otroNumero() { // al equipo ha podido llegarle antes otra pregunta con este
				return errOtroNumero
			}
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
	if errors.As(err, &f) && f.Codigo == "equipo_desconocido" && !p.presentado[u] { // se ha anunciado hace un momento y esta aún no lo sabe: se lo dice quien pregunta
		p.presentado[u] = true
		if s, hay := p.c.g.Anuncio(p.cuerpo.Nodo); hay {
			if _, e := enlace.Pedir(c, p.c.http, http.MethodPost, u+"/v1/contestadores", enlace.ConSobre{Sobre: s}, nil, enlace.MaxCuerpo); e == nil {
				return p.entregar(ctx, u)
			}
		}
	}
	if errors.As(err, &f) && f.Estado == http.StatusPaymentRequired && p.cuerpo.Paga != nil { // la misma, sin pagar
		p.cuerpo.Paga = nil
		p.avisar(Estado{Paso: "sin_pagar", Detalle: f.Detalle})
		return p.entregar(ctx, u)
	}
	if err == nil && p.cuerpo.Paga != nil {
		p.pagada = true
	}
	var marca *net.OpError
	if p.primera == "" && !(errors.As(err, &marca) && marca.Op == "dial") { // si no se ha llegado a conectar, no lo ha visto
		p.primera = u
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
	r, err := http.NewRequestWithContext(c, http.MethodGet, u+"/v1/preguntas/"+p.id+"/flujo?nodo="+p.cuerpo.Nodo+"&desde="+strconv.Itoa(desde), nil)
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
			if time.Since(trozo) > p.c.Tiempos.SinTrozo && len(p.por) > 1 || time.Since(trozo) > p.c.Tiempos.SinAvance {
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

// Paquete puente: servidor en este ordenador con el formato de OpenAI, para que un programa que ya
// usa esas librerías pueda usar la IA abierta cambiando solo la dirección y la clave.
//
// Regla: una opción que no se sabe cumplir se rechaza con un error 400 que la nombra. Nunca se ignora
// en silencio.
package puente

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/motor"
)

// Peticion ya comprobada, sin nada del formato de fuera.
type Peticion struct {
	Mensajes  []motor.Mensaje
	MaxFichas int
	TMil      int // temperatura en milésimas; 0 = la normal del modelo
}

// Resultado de una respuesta.
type Resultado struct {
	Fin           string // eog, largo, bucle
	FichasEntrada int    // -1 si no se sabe
	Fichas        int    // de la respuesta; -1 si no se sabe
	Nodo          string // quién ha contestado, si ha salido de este ordenador
	Responsable   string
	Paga          bool   // se ha pedido pagar para ir antes en la cola
	Pagadas       int    // fichas pagadas; 0 = la pregunta ha ido sin pagar
	SinPagar      string // por qué ha ido sin pagar
}

// Modelo que se anuncia.
type Modelo struct {
	ID         string // nombre corto para la opción "model"
	Nombre     string
	Origen     string
	Manifiesto string // sha256
	Motor      string
	Antes      []string // nombres cortos de los modelos que usó antes la red: quien los tenga puestos en su programa no se queda sin servicio
}

// Contestador es quien responde de verdad: la IA de este ordenador o la red.
type Contestador interface {
	Modelo(ctx context.Context) (Modelo, error)
	// Responder llama a cada con el texto nuevo. Debe parar cuando se cancela ctx.
	Responder(ctx context.Context, p Peticion, cada func(string)) (Resultado, error)
	Ruta() string // "local" o "red"
}

// ErrOcupado: ahora no se puede, pero más tarde sí. Se traduce a 503 con Retry-After.
type ErrOcupado struct {
	Segundos int
	Texto    string
}

func (e *ErrOcupado) Error() string { return e.Texto }

// ErrLimite: demasiadas peticiones. Se traduce a 429 con Retry-After.
type ErrLimite struct {
	Segundos int
	Texto    string
}

func (e *ErrLimite) Error() string { return e.Texto }

const (
	MaxFichas  = 1024 // spec/MOTOR.md
	TMinima    = 500  // spec/MOTOR.md: con menos, la marca pública de texto de IA no se nota
	TMaxima    = 1200
	maxCuerpo  = 1 << 20
	maxStops   = 4
	latido     = 10 * time.Second
	esperaCola = 5
)

type Config struct {
	Clave   string // la que debe mandar el programa cliente
	Quien   Contestador
	ALaVez  int // respuestas a la vez
	Cola    int // peticiones esperando; las demás reciben 429
	Latido  time.Duration
	Apuntar func(string) // una línea por petición, sin textos; puede ser nil
}

type Puente struct {
	c     Config
	mux   *http.ServeMux
	turno chan struct{}
	mu    sync.Mutex
	cola  int
}

func Nuevo(c Config) (*Puente, error) {
	if c.Clave == "" || c.Quien == nil {
		return nil, errors.New("faltan la clave o quien contesta")
	}
	if c.ALaVez < 1 {
		c.ALaVez = 1
	}
	if c.Latido <= 0 {
		c.Latido = latido
	}
	p := &Puente{c: c, mux: http.NewServeMux(), turno: make(chan struct{}, c.ALaVez)}
	p.mux.HandleFunc("GET /v1/models", p.modelos)
	p.mux.HandleFunc("GET /v1/models/{id...}", p.modelo)
	p.mux.HandleFunc("POST /v1/chat/completions", p.conversar)
	return p, nil
}

func (p *Puente) Rutas() http.Handler { return p }

func (p *Puente) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := "req_" + alAzar(12)
	w.Header().Set("X-Request-Id", id)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.HasPrefix(r.URL.Path, "/v1/") {
		mandarError(w, &fallo{estado: 404, codigo: "unknown_url", texto: "Esa dirección no existe. La base es http://127.0.0.1:7789/v1"})
		return
	}
	dada, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a, b := sha256.Sum256([]byte(strings.TrimSpace(dada))), sha256.Sum256([]byte(p.c.Clave))
	if !ok || subtle.ConstantTimeCompare(a[:], b[:]) != 1 {
		mandarError(w, &fallo{estado: 401, codigo: "invalid_api_key", texto: "La clave no es correcta. Usa la que escribe el puente al arrancar."})
		return
	}
	_, patron := p.mux.Handler(r)
	if patron == "" {
		e := &fallo{estado: 404, codigo: "unknown_url", texto: fmt.Sprintf("%s %s no está en este puente. Hay /v1/models y /v1/chat/completions.", r.Method, r.URL.Path)}
		mandarError(w, e)
		return
	}
	p.mux.ServeHTTP(w, r)
}

func alAzar(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// ClaveNueva crea la clave que usará el programa cliente.
func ClaveNueva() string { return "red-" + alAzar(24) }

// fallo con el formato de errores de OpenAI, que sus librerías saben leer.
type fallo struct {
	estado  int
	tipo    string
	param   string
	codigo  string
	texto   string
	espera  int // segundos de Retry-After; 0 = no se manda
	interno error
}

func (f *fallo) Error() string { return f.texto }

func (f *fallo) cuerpo() map[string]any {
	t := f.tipo
	if t == "" {
		switch {
		case f.estado == 401:
			t = "authentication_error"
		case f.estado == 429:
			t = "rate_limit_error"
		case f.estado >= 500:
			t = "server_error"
		default:
			t = "invalid_request_error"
		}
	}
	var param any
	if f.param != "" {
		param = f.param
	}
	return map[string]any{"error": map[string]any{"message": f.texto, "type": t, "param": param, "code": f.codigo}}
}

func mandarError(w http.ResponseWriter, f *fallo) {
	if f.espera > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(f.espera))
	}
	mandar(w, f.estado, f.cuerpo())
}

func mandar(w http.ResponseWriter, estado int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(estado)
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo tipos propios
	}
	_, _ = w.Write(append(b, '\n'))
}

func (p *Puente) fichaModelo(m Modelo) map[string]any {
	return map[string]any{"id": m.ID, "object": "model", "created": 0, "owned_by": "red-abierta",
		"red": map[string]any{"nombre": m.Nombre, "origen": m.Origen, "manifiesto": m.Manifiesto, "ruta": p.c.Quien.Ruta()}}
}

func (p *Puente) modelos(w http.ResponseWriter, r *http.Request) {
	m, err := p.c.Quien.Modelo(r.Context())
	if err != nil {
		mandarError(w, traducir(err))
		return
	}
	mandar(w, 200, map[string]any{"object": "list", "data": []any{p.fichaModelo(m)}})
}

func (p *Puente) modelo(w http.ResponseWriter, r *http.Request) {
	m, err := p.c.Quien.Modelo(r.Context())
	if err != nil {
		mandarError(w, traducir(err))
		return
	}
	if r.PathValue("id") != m.ID {
		mandarError(w, sinModelo(r.PathValue("id"), m.ID))
		return
	}
	mandar(w, 200, p.fichaModelo(m))
}

func sinModelo(pedido, hay string) *fallo {
	return &fallo{estado: 404, param: "model", codigo: "model_not_found", texto: fmt.Sprintf("El modelo «%s» no existe aquí. Usa «%s».", pedido, hay)}
}

func traducir(err error) *fallo {
	var f *fallo
	var oc *ErrOcupado
	var li *ErrLimite
	switch {
	case errors.As(err, &f):
		return f
	case errors.As(err, &oc):
		return &fallo{estado: 503, codigo: "overloaded", texto: oc.Texto, espera: max(1, oc.Segundos)}
	case errors.As(err, &li):
		return &fallo{estado: 429, codigo: "rate_limit_exceeded", texto: li.Texto, espera: max(1, li.Segundos)}
	case errors.Is(err, motor.ErrLarga):
		return &fallo{estado: 400, param: "messages", codigo: "context_length_exceeded", texto: "La conversación es demasiado larga para este modelo: pregunta y respuesta juntas caben en 4096 fichas."}
	}
	return &fallo{estado: 500, codigo: "internal_error", texto: "La IA ha fallado: " + err.Error(), interno: err}
}

// entrar pide turno. Con la cola llena se contesta 429 enseguida: es mejor que dejar esperando.
func (p *Puente) entrar(ctx context.Context) (soltar func(), err error) {
	p.mu.Lock()
	if p.cola >= p.c.Cola+p.c.ALaVez {
		p.mu.Unlock()
		return nil, &ErrLimite{Segundos: esperaCola, Texto: "Hay demasiadas preguntas a la vez en este puente. Prueba otra vez en unos segundos."}
	}
	p.cola++
	p.mu.Unlock()
	fuera := func() {
		p.mu.Lock()
		p.cola--
		p.mu.Unlock()
	}
	select {
	case p.turno <- struct{}{}:
		return func() { <-p.turno; fuera() }, nil
	case <-ctx.Done():
		fuera()
		return nil, ctx.Err()
	}
}

func (p *Puente) conversar(w http.ResponseWriter, r *http.Request) {
	empezo := time.Now()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCuerpo))
	if err != nil {
		var g *http.MaxBytesError
		if errors.As(err, &g) {
			mandarError(w, &fallo{estado: 413, codigo: "request_too_large", texto: "La petición ocupa más de 1 MB."})
		}
		return
	}
	q, err := leerPeticion(b)
	if err != nil {
		mandarError(w, traducir(err))
		return
	}
	m, err := p.c.Quien.Modelo(r.Context())
	if err != nil {
		mandarError(w, traducir(err))
		return
	}
	if q.modelo != m.ID && !slices.Contains(m.Antes, q.modelo) {
		mandarError(w, sinModelo(q.modelo, m.ID))
		return
	}
	w.Header().Set("X-Red-Ruta", p.c.Quien.Ruta())

	ctx, cortar := context.WithCancel(r.Context())
	defer cortar()
	e := &escritor{w: w, c: http.NewResponseController(w), q: q, m: m, ruta: p.c.Quien.Ruta(),
		id: "chatcmpl-" + alAzar(12), creado: time.Now().Unix()}
	soltar, err := p.entrar(ctx)
	if err != nil {
		if r.Context().Err() == nil {
			mandarError(w, traducir(err))
		}
		return
	}
	defer soltar()

	var lat sync.WaitGroup
	if q.directo {
		lat.Go(func() {
			t := time.NewTicker(p.c.Latido)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					e.latir()
				case <-ctx.Done():
					return
				}
			}
		})
	}
	paradas := nuevoCorte(q.stop)
	res, err := p.c.Quien.Responder(ctx, q.Peticion, func(t string) {
		e.texto(paradas.pasar(t))
		if paradas.cortado {
			cortar()
		}
	})
	if paradas.cortado {
		err, res.Fin = nil, "eog"
		if res.Fichas == 0 {
			res.Fichas = -1
		}
	} else if err == nil {
		e.texto(paradas.resto())
	}
	cortar()
	lat.Wait()
	estado := 200
	switch {
	case r.Context().Err() != nil:
		estado = 499 // el cliente se ha ido: no queda nadie a quien contestar
	case err != nil:
		f := traducir(err)
		estado = f.estado
		e.error(f)
	default:
		e.final(res)
	}
	if p.c.Apuntar != nil {
		p.c.Apuntar(fmt.Sprintf("%d %s %d fichas %.1f s", estado, e.ruta, max(0, res.Fichas), time.Since(empezo).Seconds()))
	}
}

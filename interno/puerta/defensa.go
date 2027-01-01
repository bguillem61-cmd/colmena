package puerta

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/letrero"
	"colmena/interno/puerta/enlace"

	"golang.org/x/time/rate"
)

func rondaDe(t time.Time) uint64 { return azar.Ronda(t.Unix()) }

// --- Memoria con caducidad y tamaño máximo ---

type memoria[T any] struct {
	mu  sync.Mutex
	m   map[string]dato[T]
	max int
	ttl time.Duration
}
type dato[T any] struct {
	v     T
	hasta time.Time
}

func nuevaMemoria[T any](max int, ttl time.Duration) *memoria[T] {
	return &memoria[T]{m: map[string]dato[T]{}, max: max, ttl: ttl}
}

func (m *memoria[T]) leer(k string, ahora time.Time) (T, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.m[k]
	if !ok || ahora.After(d.hasta) {
		var cero T
		return cero, false
	}
	return d.v, true
}

// poner guarda un valor y dice si la clave era nueva.
func (m *memoria[T]) poner(k string, v T, ahora time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ya := m.m[k]
	ya = ya && !ahora.After(d.hasta)
	if len(m.m) >= m.max && !ya {
		for x, d := range m.m {
			if ahora.After(d.hasta) {
				delete(m.m, x)
			}
		}
		for x := range m.m { // lleno de datos vivos: se tira una parte al azar
			if len(m.m) < m.max-m.max/10 {
				break
			}
			delete(m.m, x)
		}
	}
	m.m[k] = dato[T]{v, ahora.Add(m.ttl)}
	return !ya
}

// cada recorre lo que no ha caducado.
func (m *memoria[T]) cada(ahora time.Time, f func(T)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.m {
		if !ahora.After(d.hasta) {
			f(d.v)
		}
	}
}

func (m *memoria[T]) quitar(k string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, k)
}

// limpiar tira lo caducado. Sin esto quedaría en memoria hasta llenarse.
func (m *memoria[T]) limpiar(ahora time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, d := range m.m {
		if ahora.After(d.hasta) {
			delete(m.m, k)
		}
	}
}

// --- Límites por red de origen ---

type visita struct {
	todo, preguntas *rate.Limiter
	traidas         *rate.Limiter // las preguntas que trae otra puerta (relevo.go)
	flujos, sondeos int
	visto           time.Time
}

type redes struct {
	mu     sync.Mutex
	m      map[netip.Prefix]*visita
	l      Limites
	ultima time.Time
}

func nuevasRedes(l Limites) *redes { return &redes{m: map[netip.Prefix]*visita{}, l: l} }

func (x *redes) de(o netip.Prefix, ahora time.Time) *visita {
	v, ok := x.m[o]
	if !ok {
		if len(x.m) >= 100000 { // inundación desde muchas redes: comparten un solo cupo
			o = netip.Prefix{}
			if v = x.m[o]; v != nil {
				v.visto = ahora
				return v
			}
		}
		v = &visita{
			todo:      rate.NewLimiter(rate.Limit(x.l.Peticiones), x.l.Rafaga),
			preguntas: rate.NewLimiter(rate.Limit(x.l.Preguntas/60), x.l.RafagaPreguntas),
			traidas:   rate.NewLimiter(rate.Limit(x.l.Preguntas/60)*rate.Limit(x.l.Relevo), x.l.RafagaPreguntas*x.l.Relevo),
		}
		x.m[o] = v
	}
	v.visto = ahora
	return v
}

func (x *redes) pasa(o netip.Prefix, ahora time.Time) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.de(o, ahora).todo.AllowN(ahora, 1)
}

func (x *redes) pasaPregunta(o netip.Prefix, ahora time.Time) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.de(o, ahora).preguntas.AllowN(ahora, 1)
}

// pasaTraida es lo mismo para una puerta que trae las de otros.
func (x *redes) pasaTraida(o netip.Prefix, ahora time.Time) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.de(o, ahora).traidas.AllowN(ahora, 1)
}

// ocupar reserva un sitio de espera (flujo o sondeo) para esa red. Devuelve cómo soltarlo.
func (x *redes) ocupar(o netip.Prefix, ahora time.Time, flujo bool) (func(), bool) {
	return x.ocuparHasta(o, ahora, flujo, 1)
}

// ocuparHasta admite tantas veces lo de una red.
func (x *redes) ocuparHasta(o netip.Prefix, ahora time.Time, flujo bool, veces int) (func(), bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	v := x.de(o, ahora)
	n, max := &v.sondeos, x.l.SondeosPorRed
	if flujo {
		n, max = &v.flujos, x.l.FlujosPorRed*veces
	}
	if *n >= max {
		return nil, false
	}
	*n++
	return func() { x.mu.Lock(); *n--; x.mu.Unlock() }, true
}

func (x *redes) limpiar(ahora time.Time) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if ahora.Sub(x.ultima) < 30*time.Second {
		return
	}
	x.ultima = ahora
	for k, v := range x.m {
		if v.flujos == 0 && v.sondeos == 0 && ahora.Sub(v.visto) > 2*time.Minute {
			delete(x.m, k)
		}
	}
}

// --- Envoltorio común de todas las peticiones ---

type clavePeticion struct{}

func idPeticion(r *http.Request) string {
	s, _ := r.Context().Value(clavePeticion{}).(string)
	return s
}

func (p *Puerta) defender(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b [6]byte
		rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		r = r.WithContext(context.WithValue(r.Context(), clavePeticion{}, id))
		c := w.Header()
		c.Set("X-Peticion", id)
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Referrer-Policy", "no-referrer")
		if r.TLS != nil {
			c.Set("Strict-Transport-Security", "max-age=31536000")
		}
		defer func() {
			e := recover()
			if e == nil {
				return
			}
			if err, es := e.(error); es && errors.Is(err, http.ErrAbortHandler) {
				panic(e)
			}
			// Solo la ruta general y la pila: nunca el contenido de la petición.
			p.reg.Error("fallo interno", "peticion", id, "ruta", rutaCorta(r.URL.Path), "error", fmt.Sprint(e), "pila", string(debug.Stack()))
			p.falla(w, r, http.StatusInternalServerError, "interno", "Ha fallado este servidor. Prueba otra vez.")
		}()
		plazoAlCuerpo(w, r, p.l.LecturaCuerpo)
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			c.Set("Access-Control-Allow-Origin", "*")
			c.Set("Access-Control-Expose-Headers", "Retry-After, X-Peticion")
			if r.Method == http.MethodOptions {
				c.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				c.Set("Access-Control-Allow-Headers", "content-type, content-encoding, last-event-id")
				c.Set("Access-Control-Max-Age", "86400")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			c.Set("Cache-Control", "no-store")
		}
		if !p.redes.pasa(enlace.Origen(r), p.ahora()) {
			c.Set("Retry-After", "2")
			p.falla(w, r, http.StatusTooManyRequests, "espera", "Demasiadas peticiones desde tu conexión. Espera unos segundos.")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// plazoCuerpo es lo que se espera a que un cuerpo empiece a llegar. Quien lo lee lo alarga según llega.
const plazoCuerpo = 6 * time.Second

// plazoAlCuerpo da un tiempo limitado para enviar el cuerpo, lo lea o no quien atiende la petición. Al
// llegar entero se quita: si no, una espera larga posterior parecería una conexión cortada.
func plazoAlCuerpo(w http.ResponseWriter, r *http.Request, d time.Duration) {
	if r.Body == nil || r.ContentLength == 0 {
		return
	}
	rc := http.NewResponseController(w)
	if rc.SetReadDeadline(time.Now().Add(d)) == nil {
		r.Body = &cuerpoConPlazo{ReadCloser: r.Body, rc: rc}
	}
}

type cuerpoConPlazo struct {
	io.ReadCloser
	rc *http.ResponseController
}

func (c *cuerpoConPlazo) Read(b []byte) (int, error) {
	n, err := c.ReadCloser.Read(b)
	if err == io.EOF {
		c.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}

// rutaCorta quita identificadores y direcciones de una ruta para poder escribirla en el registro.
func rutaCorta(s string) string {
	t := strings.Split(s, "/")
	for i, x := range t {
		if len(x) > 20 {
			t[i] = "*"
		}
	}
	if len(t) > 8 {
		t = t[:8]
	}
	return strings.Join(t, "/")
}

func (p *Puerta) falla(w http.ResponseWriter, r *http.Request, estado int, codigo, detalle string) {
	if !strings.HasPrefix(r.URL.Path, "/v1/") && letrero.ParaPersona(r) {
		cabecerasDePagina(w.Header())
		w.Header().Set("Cache-Control", "no-store")
		titulo, frase, _ := strings.Cut(detalle, ". ")
		letrero.Letrero{Titulo: titulo, Frase: frase}.Escribir(w, estado)
		return
	}
	escribirJSON(w, r, estado, map[string]string{"error": codigo, "detalle": detalle, "peticion": idPeticion(r)})
}

func escribirJSON(w http.ResponseWriter, r *http.Request, estado int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"interno","detalle":"No se ha podido escribir la respuesta."}`, http.StatusInternalServerError)
		return
	}
	escribirBytes(w, r, estado, "application/json; charset=utf-8", b)
}

func escribirBytes(w http.ResponseWriter, r *http.Request, estado int, tipo string, b []byte) {
	c := w.Header()
	c.Set("Content-Type", tipo)
	c.Add("Vary", "Accept-Encoding")
	if len(b) > 1400 && admiteGzip(r) {
		b = enlace.Comprimir(b)
		c.Set("Content-Encoding", "gzip")
	}
	if soltar, cabe := enlace.SinLeer.Coger(enlace.Origen(r), int64(len(b))); cabe {
		defer soltar()
	} else {
		c.Set("Retry-After", "3")
		c.Set("Content-Type", "application/json; charset=utf-8")
		c.Del("Content-Encoding")
		estado, b = http.StatusServiceUnavailable, []byte(`{"error":"llena","detalle":"Esta puerta está atendiendo a demasiados a la vez. Prueba con otra."}`)
	}
	c.Set("Content-Length", strconv.Itoa(len(b)))
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(60 * time.Second))
	w.WriteHeader(estado)
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}

func admiteGzip(r *http.Request) bool {
	for _, x := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		n, q, _ := strings.Cut(strings.TrimSpace(x), ";")
		if (n == "gzip" || n == "*") && strings.ReplaceAll(q, " ", "") != "q=0" {
			return true
		}
	}
	return false
}

// nuevaEntrada reparte la memoria de los cuerpos: una sola red de origen no puede llenarla, y los servidores
// de red.json, donde vive el equipo que contesta, tienen un poco aparte.
func nuevaEntrada(l Limites) *enlace.Entrada {
	t := l.Cuerpos / 16
	c := enlace.ConfigEntrada{
		Otros:   enlace.Sitio{Llegando: 5 * t, Abriendo: 7 * t},
		Origen:  enlace.Sitio{Llegando: t, Abriendo: 3 * t},
		Propios: enlace.Sitio{Llegando: t, Abriendo: 3 * t},
		Ritmo:   l.Datos, Seguido: l.RafagaDatos, Plazo: l.LecturaCuerpo, Espera: 2 * time.Second,
	}
	if l.Datos == 0 { // red de pruebas: todos llegan de la misma máquina
		c.Origen = enlace.Sitio{}
	}
	return enlace.NuevaEntrada(c)
}

// leer recibe un cuerpo y lo abre. Quien llama debe soltarlo. Si algo va mal contesta ella misma y devuelve
// false.
func (p *Puerta) leer(w http.ResponseWriter, r *http.Request, max int64) (*enlace.Cuerpo, bool) {
	casa := p.casa != nil && p.casa.Es(r)
	c, err := p.entrada.Leer(w, r, enlace.Envio{Max: max, Origen: enlace.Origen(r), Propio: casa, Libre: casa})
	switch {
	case err == nil:
		return c, true
	case errors.Is(err, enlace.ErrGrande):
		p.falla(w, r, http.StatusRequestEntityTooLarge, "tamano", "Lo que has enviado es demasiado grande.")
	case errors.Is(err, enlace.ErrOcupado):
		w.Header().Set("Retry-After", "3")
		p.falla(w, r, http.StatusServiceUnavailable, "llena", "Esta puerta está atendiendo a demasiados a la vez. Prueba con otra.")
	case errors.Is(err, enlace.ErrDespacio):
		w.Header().Set("Retry-After", "2")
		p.falla(w, r, http.StatusTooManyRequests, "espera", "Llegan demasiados datos seguidos desde tu conexión. Espera unos segundos.")
	case errors.Is(err, enlace.ErrCompresion):
		p.falla(w, r, http.StatusUnsupportedMediaType, "compresion", "Solo se admite gzip.")
	case errors.Is(err, enlace.ErrComprimido):
		p.falla(w, r, http.StatusBadRequest, "compresion", "El cuerpo está mal comprimido.")
	default:
		p.falla(w, r, http.StatusBadRequest, "cuerpo", "No se ha podido leer la petición.")
	}
	return nil, false
}

// leerJSON lee un cuerpo y lo interpreta.
func (p *Puerta) leerJSON(w http.ResponseWriter, r *http.Request, max int64, destino any) bool {
	c, ok := p.leer(w, r, max)
	if !ok {
		return false
	}
	defer c.Soltar()
	return p.interpretar(w, r, c, destino)
}

func (p *Puerta) interpretar(w http.ResponseWriter, r *http.Request, c *enlace.Cuerpo, destino any) bool {
	err := json.Unmarshal(c.B, destino)
	c.B = nil
	if err != nil {
		p.falla(w, r, http.StatusBadRequest, "json", "La petición no es JSON correcto.")
	}
	return err == nil
}

// sinDirecciones borra direcciones de internet de los avisos que escribe la biblioteca HTTP.
type sinDirecciones struct{ slog.Handler }

var esDireccion = regexp.MustCompile(`\[?[0-9a-fA-F]*(?:[.:][0-9a-fA-F]+){3,}\]?(?::\d+)?`)

func (s sinDirecciones) Handle(ctx context.Context, r slog.Record) error {
	n := slog.NewRecord(r.Time, r.Level, esDireccion.ReplaceAllString(r.Message, "(origen)"), r.PC)
	return s.Handler.Handle(ctx, n)
}

// Defensa protege otras piezas que comparten servidor con la puerta, como los puestos: plazos de lectura y
// escritura y límite por red de origen. El tamaño de cada cuerpo lo limita quien lo lee, que sabe qué espera: un
// recibo o una propuesta con cientos de miles de trabajos.
type Defensa struct {
	redes *redes
	reg   *slog.Logger
}

func NuevaDefensa(local bool, reg *slog.Logger) *Defensa {
	l := Limites{Peticiones: 300, Rafaga: 2000, Preguntas: 1, RafagaPreguntas: 1} // las otras puertas traen a mucha gente
	if local {
		l.Peticiones, l.Rafaga = 1e6, 1e6
	}
	return &Defensa{redes: nuevasRedes(l), reg: reg}
}

func (d *Defensa) Poner(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ahora := time.Now()
		d.redes.limpiar(ahora)
		if !d.redes.pasa(enlace.Origen(r), ahora) {
			w.Header().Set("Retry-After", "2")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"espera","detalle":"Demasiadas peticiones desde tu conexión. Espera unos segundos."}`)
			return
		}
		plazoAlCuerpo(w, r, plazoCuerpo)
		// Un puesto puede tardar minutos en rehacer unas cuentas antes de contestar.
		http.NewResponseController(w).SetWriteDeadline(ahora.Add(12 * time.Minute))
		h.ServeHTTP(w, r)
	})
}

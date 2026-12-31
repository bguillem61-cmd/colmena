package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"colmena/interno/letrero"
	"colmena/interno/perfil"
)

// huecoToken es el texto exacto de index.html que se cambia por el token (web/API_LOCAL.md, apartado 1).
const huecoToken = `<script id="local" type="application/json">null</script>`

const politica = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self' https: http://127.0.0.1:* http://localhost:*; manifest-src 'self'; worker-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// reSinCifrar es una dirección sin https, de las que puede haber en el red.json de una prueba. En una red de verdad no hay ninguna.
var reSinCifrar = regexp.MustCompile(`^http://[A-Za-z0-9.-]+(:[0-9]+)?$`)

// politicaPara deja que la página pregunte también a las puertas de esa red que no usan https. Si no, dice que la red no contesta.
func politicaPara(r *perfil.Red) string {
	if r == nil {
		return politica
	}
	p := "connect-src 'self'"
	for _, u := range r.Puertas {
		if u = strings.TrimSuffix(u, "/"); reSinCifrar.MatchString(u) {
			p += " " + u
		}
	}
	return strings.Replace(politica, "connect-src 'self'", p, 1)
}

// La galleta demuestra que la página la abrió este programa. Protege en ordenadores compartidos: otra persona con sesión
// en el mismo equipo también llega a 127.0.0.1. Sin token no sirve para nada. El navegador no mira el puerto y se la
// mandaría a cualquier programa que escuche en 127.0.0.1, también al de otra cuenta: por eso la página vive en un camino
// que no se puede adivinar, la galleta solo viaja ahí, y los dos cambian cada vez que se abre el programa.
const galleta = "red_llave"

const vidaEntrada = 2 * time.Minute

type servidor struct {
	a      *App
	puerto int
	token  string // uno por ejecución; solo viaja dentro de index.html
	llave  string // una por ejecución; solo viaja en la galleta y en app.instancia
	camino string // «/…/», uno por ejecución: dónde vive la página
	indice []byte // index.html partido por el hueco
	resto  []byte
	web    fs.FS
	reglas string // la política de contenidos

	mu       sync.Mutex
	entradas map[string]time.Time // llaves de un solo uso

	rutas *http.ServeMux
}

func nuevoServidor(a *App, web fs.FS) (*servidor, error) {
	s := &servidor{a: a, token: llaveNueva(), llave: llaveNueva(), camino: "/" + llaveNueva()[:32] + "/", web: web, reglas: politicaPara(a.cfg.Red), entradas: map[string]time.Time{}}
	if web == nil {
		return nil, errors.New("falta la página del programa")
	}
	b, err := fs.ReadFile(web, "index.html")
	if err != nil {
		return nil, fmt.Errorf("la página del programa está incompleta: %w", err)
	}
	if bytes.Count(b, []byte(huecoToken)) != 1 {
		return nil, errors.New("la página del programa no trae el hueco para el token (web/API_LOCAL.md, apartado 1)")
	}
	s.indice, s.resto, _ = bytes.Cut(b, []byte(huecoToken))
	s.ponerRutas()
	return s, nil
}

func (s *servidor) cabeceras(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Content-Security-Policy", s.reglas)
}

// ServeHTTP pasa todas las peticiones por la misma puerta: cuenta del ordenador, Host, Origin y token.
func (s *servidor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.cabeceras(w.Header())
	// Lo que piden los letreros se da antes de mirar nada: también los ve quien no puede entrar.
	if letrero.Estilo(w, r) {
		return
	}
	if letrero.DeLaWeb(r.URL.Path) {
		s.servir(w, r, r.URL.Path[1:])
		return
	}
	if l, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && deOtraCuenta(r.RemoteAddr, l.String()) {
		s.sinLlave(w)
		return
	}
	// Otra web puede apuntar su nombre a 127.0.0.1, pero el navegador sigue mandando ese nombre aquí.
	propio := fmt.Sprintf("127.0.0.1:%d", s.puerto)
	local := fmt.Sprintf("localhost:%d", s.puerto)
	if r.Host != propio && r.Host != local {
		s.noVale(w, r, http.StatusForbidden, "host", "Esta página solo se abre desde este ordenador.")
		return
	}
	if o := r.Header["Origin"]; len(o) > 1 || len(o) == 1 && o[0] != "http://"+propio && o[0] != "http://"+local {
		fallo(w, http.StatusForbidden, "origen", "Otra página web ha intentado usar este programa.")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/local/") {
		if !igual(r.Header.Get("X-Token"), s.token) {
			fallo(w, http.StatusUnauthorized, "token", "Esta página es de otra sesión. Vuelve a abrir el programa desde su icono.")
			return
		}
		s.a.mu.Lock()
		s.a.vista, s.a.avisoFin = s.a.cfg.Ahora(), false
		s.a.mu.Unlock()
	}
	s.rutas.ServeHTTP(w, r)
}

func igual(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// entrada crea una dirección que vale una sola vez y poco tiempo. En Linux las demás cuentas del ordenador
// pueden verla en la lista de procesos antes de que el navegador la gaste: las para deOtraCuenta.
func (s *servidor) entrada() string {
	c := llaveNueva()
	s.mu.Lock()
	for k, t := range s.entradas {
		if time.Since(t) > vidaEntrada {
			delete(s.entradas, k)
		}
	}
	s.entradas[c] = time.Now()
	s.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/entrar?c=%s", s.puerto, c)
}

func (s *servidor) gastar(c string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, hay := s.entradas[c]
	delete(s.entradas, c)
	return hay && time.Since(t) <= vidaEntrada
}

// deGuion dice si la página la pide un guion, y no el navegador para enseñarla. Quien ocupó este puerto con el programa
// cerrado pudo dejar uno en otra pestaña, esperando a que la persona entrara para leer el token. Un guion no puede
// cambiar estas cabeceras; un navegador viejo no las manda y se le deja pasar.
func deGuion(w http.ResponseWriter, r *http.Request) bool {
	d := r.Header.Get("Sec-Fetch-Dest")
	if d == "empty" && r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		w.Header().Set("Clear-Site-Data", `"storage"`) // es de los que se meten en medio: que el navegador lo borre
	}
	return d != "" && d != "document"
}

func (s *servidor) entrar(w http.ResponseWriter, r *http.Request) {
	if deGuion(w, r) || !s.gastar(r.URL.Query().Get("c")) {
		s.sinLlave(w)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: galleta, Value: s.llave, Path: s.camino, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 30 * 24 * 3600})
	// No se redirige con 303: con SameSite=Strict algunos navegadores no mandan la galleta si la visita la empezó otro
	// programa. Una página propia que salta sola sí la manda. Antes de saltar quita los guiones que se meten en medio de
	// las peticiones: los pudo dejar en el navegador quien ocupara este puerto con el programa cerrado.
	guion := `(async()=>{try{for(const r of await navigator.serviceWorker.getRegistrations())await r.unregister()}catch{}location.replace("` + s.camino + `")})()`
	h := sha256.Sum256([]byte(guion))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(h[:])+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="es"><meta charset="utf-8"><meta name="color-scheme" content="light dark"><title>Abriendo…</title><p>Abriendo… <a href="%s">Seguir</a></p><script>%s</script></html>`, s.camino, guion)
}

func (s *servidor) tieneLlave(r *http.Request) bool {
	c, err := r.Cookie(galleta)
	return err == nil && igual(c.Value, s.llave)
}

func (s *servidor) sinLlave(w http.ResponseWriter) {
	letrero.Letrero{Titulo: "Abre el programa desde su icono",
		Frase: "Esta página solo se abre así, para que nadie más que use este ordenador pueda entrar en tu cartera.",
		Notas: []string{s.a.comoAbrir(),
			"¿Lo acabas de hacer y sigue saliendo esto? Quizá tu navegador bloquea las cookies. Permítelas solo para esta dirección, 127.0.0.1."},
	}.Escribir(w, http.StatusUnauthorized)
}

// comoAbrir dice cómo se llega a la página. En un Mac y en algunos escritorios no hay icono junto al reloj.
func (a *App) comoAbrir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sinIcono || a.cfg.Mudo {
		return "Abre otra vez «" + Nombre + "»: su página sale sola."
	}
	return "Pulsa el icono de «" + Nombre + "» junto al reloj, o abre otra vez el programa: su página sale sola."
}

// noVale contesta en JSON a la página y con un letrero a la persona que ha escrito la dirección a mano.
func (s *servidor) noVale(w http.ResponseWriter, r *http.Request, estado int, codigo, detalle string) {
	if !letrero.ParaPersona(r) {
		fallo(w, estado, codigo, detalle)
		return
	}
	letrero.Letrero{Titulo: strings.TrimSuffix(detalle, "."), Frase: s.a.comoAbrir()}.Escribir(w, estado)
}

// fuera contesta a quien no sabe el camino de esta vez, como una pestaña de otro día.
func (s *servidor) fuera(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/local/") { // sabe el token: lo que no existe es la orden
		fallo(w, http.StatusNotFound, "no_existe", "Esa orden no existe.")
		return
	}
	s.sinLlave(w)
}

func (s *servidor) portada(w http.ResponseWriter, r *http.Request) {
	if deGuion(w, r) || !s.tieneLlave(r) {
		s.sinLlave(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(s.indice)
	fmt.Fprintf(w, `<script id="local" type="application/json">{"token":"%s"}</script>`, s.token)
	_, _ = w.Write(s.resto)
}

func (s *servidor) estatico(w http.ResponseWriter, r *http.Request) {
	n := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if n == "" || n == "." || n == "index.html" {
		s.portada(w, r)
		return
	}
	s.servir(w, r, n)
}

// servir da un fichero de la web tal cual.
func (s *servidor) servir(w http.ResponseWriter, r *http.Request, n string) {
	b, err := fs.ReadFile(s.web, n)
	if err != nil {
		s.noVale(w, r, http.StatusNotFound, "no_existe", "Esa página no existe.")
		return
	}
	t := mime.TypeByExtension(path.Ext(n))
	switch path.Ext(n) { // en Windows la lista del sistema puede estar cambiada por otros programas
	case ".js", ".mjs":
		t = "text/javascript; charset=utf-8"
	case ".css":
		t = "text/css; charset=utf-8"
	case ".html":
		t = "text/html; charset=utf-8"
	case ".svg":
		t = "image/svg+xml"
	case ".json":
		t = "application/json"
	case ".webmanifest":
		t = "application/manifest+json"
	case ".woff2":
		t = "font/woff2"
	case ".png":
		t = "image/png"
	case ".webp":
		t = "image/webp"
	case ".txt":
		t = "text/plain; charset=utf-8"
	case "":
		t = "application/octet-stream"
	}
	if t != "" {
		w.Header().Set("Content-Type", t)
	}
	http.ServeContent(w, r, n, time.Time{}, bytes.NewReader(b))
}

func fallo(w http.ResponseWriter, estado int, codigo, detalle string) {
	responder(w, estado, map[string]string{"error": codigo, "detalle": detalle})
}

func responder(w http.ResponseWriter, estado int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(estado)
	_, _ = w.Write(append(jsonDe(v), '\n'))
}

const maxCuerpo = 1 << 20

// leerCuerpo interpreta el JSON recibido. Un cuerpo vacío vale como {}.
func leerCuerpo(w http.ResponseWriter, r *http.Request, destino any) bool {
	b, ok := cuerpo(w, r)
	if !ok {
		return false
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return true
	}
	if err := json.Unmarshal(b, destino); err != nil {
		fallo(w, http.StatusBadRequest, "peticion", "La página ha mandado algo que no se entiende.")
		return false
	}
	return true
}

func cuerpo(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	var b bytes.Buffer
	if _, err := b.ReadFrom(http.MaxBytesReader(w, r.Body, maxCuerpo)); err != nil {
		var g *http.MaxBytesError
		if errors.As(err, &g) {
			fallo(w, http.StatusRequestEntityTooLarge, "demasiado_largo", "El texto es demasiado largo.")
		} else {
			fallo(w, http.StatusBadRequest, "peticion", "La petición se ha cortado.")
		}
		return nil, false
	}
	return b.Bytes(), true
}

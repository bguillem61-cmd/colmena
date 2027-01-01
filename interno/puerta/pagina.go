package puerta

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/letrero"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// --- Ficheros fijados por su resumen: manifiesto, campaña y banco ---

type fichero struct {
	claro, gz []byte
	tipo      string
}

type ficheros struct {
	mu    sync.RWMutex
	m     map[string]fichero
	disco map[string]deDisco // los grandes: ofrecer.go
}

func (f *ficheros) leer(sha string) (fichero, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	x, ok := f.m[strings.ToLower(sha)]
	return x, ok
}

// abrirFicheros busca en carpetas o ficheros sueltos lo que nombra red.json: el manifiesto, la campaña, el banco que pide la
// campaña y, si se paga por enseñar, el vocabulario del modelo, y la aspirante y la historia con las que nació. Lo demás ni se guarda ni se sirve, aunque esté en la misma carpeta.
func abrirFicheros(manifiesto, campana, vocabulario, aspirante, historia string, rutas []string) (*ficheros, error) {
	var lista []string
	for _, r := range rutas {
		i, err := os.Stat(r)
		if err != nil {
			return nil, fmt.Errorf("no encuentro los ficheros de la red: %w", err)
		}
		if !i.IsDir() {
			lista = append(lista, r)
			continue
		}
		es, err := os.ReadDir(r)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			n := e.Name()
			if e.Type().IsRegular() && !strings.HasPrefix(n, ".") && n != "claves.json" && n != "cartera.json" &&
				(strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".jsonl") || enlace.EsID(n)) {
				lista = append(lista, filepath.Join(r, n))
			}
		}
	}
	f := &ficheros{m: map[string]fichero{}}
	quiero := map[string]bool{strings.ToLower(manifiesto): true, strings.ToLower(campana): true, vocabulario: true, aspirante: true, strings.ToLower(historia): true}
	buscar := func() error {
		for _, ruta := range lista {
			b, sha, err := leerConResumen(ruta)
			if err != nil {
				return err
			}
			if _, ya := f.m[sha]; quiero[sha] && !ya {
				f.poner(sha, b)
			}
		}
		return nil
	}
	if err := buscar(); err != nil {
		return nil, err
	}
	if x, hay := f.m[strings.ToLower(campana)]; hay {
		var c tipos.Campana
		if err := json.Unmarshal(x.claro, &c); err != nil {
			return nil, fmt.Errorf("la campaña no se entiende: %w", err)
		}
		quiero[strings.ToLower(c.Banco)] = true
		if err := buscar(); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func leerConResumen(ruta string) ([]byte, string, error) {
	i, err := os.Stat(ruta)
	if err != nil {
		return nil, "", err
	}
	if i.Size() > 256<<20 {
		return nil, "", nil // ninguno de los que buscamos es tan grande
	}
	b, err := os.ReadFile(ruta)
	h := sha256.Sum256(b)
	return b, hex.EncodeToString(h[:]), err
}

func (f *ficheros) poner(sha string, b []byte) {
	x := fichero{claro: b, tipo: "application/json; charset=utf-8"}
	if !json.Valid(b) {
		x.tipo = "application/x-ndjson; charset=utf-8"
	}
	if gz := enlace.Comprimir(b); len(gz) < len(b)*9/10 {
		x.gz = gz
	}
	f.mu.Lock()
	f.m[sha] = x
	f.mu.Unlock()
}

// Fichero da un fichero de la red que tenga esta puerta.
func (p *Puerta) Fichero(sha string) ([]byte, bool) {
	if x, ok := p.fich.leer(sha); ok {
		return x.claro, true
	}
	return p.aspirantes.Fichero(strings.ToLower(sha))
}

// traerFicheros pide a otras puertas los ficheros de la red que falten: quien monta una puerta nueva no
// tiene que copiar nada a mano. Solo vale el contenido exacto que dice red.json. Config.Guardar los deja en el disco.
func (p *Puerta) traerFicheros(ctx context.Context) {
	traer := func(sha string) bool {
		sha = strings.ToLower(sha)
		if _, hay := p.Fichero(sha); hay || !enlace.EsID(sha) {
			return true
		}
		for _, u := range p.sil.Puertas() {
			c, fin := enlace.SinPararse(ctx)
			var b []byte
			_, err := enlace.Pedir(c, p.http, http.MethodGet, strings.TrimRight(u, "/")+"/v1/ficheros/"+sha, nil, &b, 256<<20)
			fin()
			if err != nil {
				continue
			}
			if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != sha {
				p.reg.Warn("una puerta ha dado un fichero que no es", "puerta", u)
				continue
			}
			p.fich.poner(sha, b)
			if p.c.Guardar != nil {
				p.c.Guardar(sha, b)
			}
			p.reg.Info("fichero de la red copiado de otra puerta", "sha256", sha[:12], "bytes", len(b))
			return true
		}
		return false
	}
	for espera := 2 * time.Second; ; espera = min(2*espera, 10*time.Minute) {
		listo := traer(p.c.Red.Manifiesto) && traer(p.c.Red.Campana) && traer(p.c.Red.Perfil.Ensenar.Vocabulario) && traer(p.c.Red.Aspirante) && traer(p.c.Red.Historia)
		if b, hay := p.Fichero(p.c.Red.Campana); hay {
			var c tipos.Campana
			listo = json.Unmarshal(b, &c) == nil && traer(c.Banco) && listo
		}
		if listo {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
}

// FaltanFicheros dice qué ficheros de red.json no tiene esta puerta. No es obligatorio, pero conviene avisar.
func (p *Puerta) FaltanFicheros() []string {
	var r []string
	for _, x := range [][2]string{{"el manifiesto del modelo", p.c.Red.Manifiesto}, {"la campaña", p.c.Red.Campana}, {"el vocabulario del modelo", p.c.Red.Perfil.Ensenar.Vocabulario},
		{"la IA con la que nació la red", p.c.Red.Aspirante}, {"las cuentas y los puntos con los que nació la red", strings.ToLower(p.c.Red.Historia)}} {
		if _, hay := p.Fichero(x[1]); x[1] != "" && !hay {
			r = append(r, x[0])
		}
	}
	if b, hay := p.Fichero(p.c.Red.Campana); hay {
		var c tipos.Campana
		if json.Unmarshal(b, &c) == nil {
			if _, hay := p.Fichero(c.Banco); !hay {
				r = append(r, "el banco de ejercicios")
			}
		}
	}
	return r
}

// --- Página estática ---

const politica = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self' https: http://127.0.0.1:* http://localhost:*; manifest-src 'self'; worker-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

var tiposDeFichero = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8", ".map": "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".ico": "image/x-icon",
	".jpg": "image/jpeg", ".webp": "image/webp", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8",
	".xml": "application/xml; charset=utf-8", ".wasm": "application/wasm", ".zip": "application/zip", ".pdf": "application/pdf",
}

type hoja struct {
	claro, gz []byte
	marca     string
	cuando    time.Time
	tam       int64
}

type pagina struct {
	incluida, disco http.FileSystem
	max             int64
	mu              sync.Mutex
	hojas           map[string]*hoja
	bytes           int64
}

func cabecerasDePagina(c http.Header) {
	c.Set("Content-Security-Policy", politica)
	c.Set("X-Frame-Options", "DENY")
	c.Set("Cross-Origin-Opener-Policy", "same-origin")
	c.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
}

func (p *pagina) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := w.Header()
	cabecerasDePagina(c)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		c.Set("Allow", "GET, HEAD")
		noHay(w, r, http.StatusMethodNotAllowed, "Esa petición no se admite aquí.")
		return
	}
	if letrero.Estilo(w, r) {
		return
	}
	n := path.Clean("/" + r.URL.Path)
	if strings.ContainsAny(n, "\\\x00") || strings.Contains(n, "/.") {
		noHay(w, r, http.StatusNotFound, "Esa página no existe.")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/") {
		n = path.Join(n, "index.html")
	}
	for _, x := range []struct {
		fs    http.FileSystem
		cache string
	}{{p.disco, "disco"}, {p.incluida, "dentro"}} {
		if x.fs == nil {
			continue
		}
		if p.servir(w, r, x.fs, x.cache, n) {
			return
		}
	}
	noHay(w, r, http.StatusNotFound, "Esa página no existe.")
}

// noHay contesta con un letrero a las personas y con una línea de texto a los programas.
func noHay(w http.ResponseWriter, r *http.Request, estado int, texto string) {
	c := w.Header()
	c.Set("Cache-Control", "no-store")
	if letrero.ParaPersona(r) {
		l := letrero.Letrero{Titulo: strings.TrimSuffix(texto, "."), Frase: "Puede que la dirección esté mal escrita.", Portada: true}
		if r.URL.Path == "/" {
			l = letrero.Letrero{Titulo: "Este servidor no enseña la página", Frase: "Entra por otra dirección del proyecto."}
		}
		l.Escribir(w, estado)
		return
	}
	c.Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(estado)
	io.WriteString(w, texto+"\n")
}

func (p *pagina) servir(w http.ResponseWriter, r *http.Request, x http.FileSystem, cache, n string) bool {
	f, err := x.Open(n)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, fs.ErrInvalid) {
			return false
		}
		return false
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || i.IsDir() { // nunca se enseña lo que hay dentro de una carpeta
		return false
	}
	c := w.Header()
	tipo := tiposDeFichero[strings.ToLower(path.Ext(n))]
	if tipo == "" {
		tipo = "application/octet-stream"
	}
	switch {
	case strings.HasPrefix(n, "/assets/"):
		c.Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasSuffix(n, ".html"), n == "/sw.js", strings.HasSuffix(n, ".json"), strings.HasSuffix(n, ".webmanifest"):
		c.Set("Cache-Control", "no-cache")
	default:
		c.Set("Cache-Control", "public, max-age=3600")
	}
	c.Set("Content-Type", tipo)
	rc := http.NewResponseController(w)
	if i.Size() > 4<<20 { // instaladores y otros ficheros grandes: por partes y sin copiarlos en memoria
		rc.SetWriteDeadline(time.Now().Add(time.Hour))
		c.Set("Etag", fmt.Sprintf(`"%x-%x"`, i.ModTime().UnixNano(), i.Size()))
		http.ServeContent(w, r, "", i.ModTime(), f)
		return true
	}
	nombre := ""
	if n == "/index.html" && r.TLS != nil {
		nombre = r.TLS.ServerName
	}
	h, err := p.cargar(cache+n, nombre, f, i)
	if err != nil {
		return false
	}
	c.Set("Etag", `"`+h.marca+`"`)
	c.Add("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("If-None-Match"), h.marca) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	b := h.claro
	if len(h.gz) > 0 && admiteGzip(r) {
		c.Set("Content-Encoding", "gzip")
		b = h.gz
	}
	c.Set("Content-Length", strconv.Itoa(len(b)))
	rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(b)
	}
	return true
}

// cargar: nombre es el del certificado con el que se ha entrado, que siempre es de este servidor: nunca el que diga quien pide. La imagen que sale al
// compartir el enlace tiene que llevar la dirección entera, y cada servidor pone la suya.
func (p *pagina) cargar(k, nombre string, f http.File, i fs.FileInfo) (*hoja, error) {
	if nombre != "" {
		k += " " + nombre
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if h, ya := p.hojas[k]; ya && h.cuando.Equal(i.ModTime()) && h.tam == i.Size() {
		return h, nil
	}
	var b bytes.Buffer
	if _, err := io.Copy(&b, io.LimitReader(f, 5<<20)); err != nil {
		return nil, err
	}
	claro := b.Bytes()
	if nombre != "" && !strings.ContainsFunc(nombre, func(r rune) bool { return !(r == '-' || r == '.' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z') }) {
		claro = bytes.Replace(claro, []byte(`content="tarjeta.jpg"`), []byte(`content="https://`+nombre+`/tarjeta.jpg"`), 1)
	}
	s := sha256.Sum256(claro)
	h := &hoja{claro: claro, marca: hex.EncodeToString(s[:12]), cuando: i.ModTime(), tam: i.Size()}
	if gz := enlace.Comprimir(h.claro); len(h.claro) > 600 && len(gz) < len(h.claro)*9/10 {
		h.gz = gz
	}
	n := int64(len(h.claro) + len(h.gz))
	if p.hojas == nil || p.bytes+n > p.max {
		p.hojas, p.bytes = map[string]*hoja{}, 0
	}
	if v := p.hojas[k]; v != nil {
		p.bytes -= int64(len(v.claro) + len(v.gz))
	}
	p.hojas[k] = h
	p.bytes += n
	return h, nil
}

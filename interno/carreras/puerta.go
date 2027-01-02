package carreras

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
)

var reEscrito = regexp.MustCompile(`^respuestas/[0-9]{6,9}-0x[0-9a-f]{40}-[0-9]{18}\.json$`)

// Rutas son las de un puesto que enseña sus registros. Bajo /v1/carrera/<id>/ contesta a lo mismo que una mesa que solo se lee: con esa dirección, los
// programas que copian una carrera de una mesa la copian de aquí.
func (g *Guarda) Rutas(m *http.ServeMux) {
	m.HandleFunc("GET /v1/carreras", g.getLista)
	m.HandleFunc("GET /v1/carrera/{id}/{fichero}", g.getFichero)
	m.HandleFunc("GET /v1/carrera/{id}/respuestas/{nombre}", func(w http.ResponseWriter, r *http.Request) {
		g.escrito(w, r, premios.DRespuestas+"/"+r.PathValue("nombre"))
	})
}

// plazo es lo que se le da a quien pide algo para llevárselo: medio minuto y, además, lo que tarde a 50 KB por segundo. Quien pide y no lee pierde su conexión.
// Y nunca se contesta con un candado cogido: ese mientras tanto pararía al puesto.
func plazo(w http.ResponseWriter, bytes int64) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(minimoLento + time.Duration(bytes/50_000)*time.Second))
}

var minimoLento = 30 * time.Second

func responder(w http.ResponseWriter, r *http.Request, estado int, v any) {
	b, _ := json.Marshal(v)
	if !enlace.EsDeLaRed(r) {
		soltar, cabe := enlace.SinLeer.Coger(enlace.Origen(r), int64(len(b)))
		if !cabe {
			w.Header().Set("Retry-After", "2")
			responder(w, r, http.StatusServiceUnavailable, map[string]string{"error": "ocupado", "detalle": "Este puesto está atendiendo a demasiados a la vez."})
			return
		}
		defer soltar()
	}
	plazo(w, int64(len(b)))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(estado)
	w.Write(b)
}

func noEsta(w http.ResponseWriter, r *http.Request) {
	responder(w, r, http.StatusNotFound, map[string]string{"error": "no_esta", "detalle": "Este puesto no tiene eso."})
}

func (g *Guarda) getLista(w http.ResponseWriter, r *http.Request) {
	l := Lista{Carreras: []EnLista{}, SinMesa: g.c.SinMesa != nil && g.c.SinMesa()}
	for _, u := range g.Todas() {
		n := len(u.Registros.Cadena)
		p, ajena := g.deAspirante(u.Registros)
		l.Carreras = append(l.Carreras, EnLista{ID: u.Conf.ID, Nombre: u.Conf.Nombre, Apuntes: n, Ultimo: u.Registros.Ultimo(), Fin: n > 0 && u.Registros.Cadena[n-1].Fin, Primera: ajena && g.entra(u.Conf.ID, p),
			DeCualquiera: ajena || n > 0 && g.c.Reservada != nil && !g.c.Reservada(u.Registros), Hechas: g.hechasDe(u.Conf.ID)})
	}
	responder(w, r, http.StatusOK, l)
}

func (g *Guarda) getFichero(w http.ResponseWriter, r *http.Request) {
	switch f := r.PathValue("fichero"); f {
	case "config", premios.FAjustes:
		g.servir(w, r, premios.FAjustes)
	case premios.FManifiesto, premios.FBanco, premios.FApuntes:
		g.servir(w, r, f) // de la cadena, la que se pida (laPedida)
	case "fichero":
		g.escrito(w, r, r.URL.Query().Get("ruta"))
	case "apuntes":
		g.getApuntes(w, r)
	default:
		noEsta(w, r)
	}
}

// escrito enseña lo que escribió un equipo. El nombre lo dice quien pregunta: solo vale si es justo el de uno de esos ficheros. Está comprimido: a quien lo sabe
// abrir se le da así, y a los demás, abierto.
func (g *Guarda) escrito(w http.ResponseWriter, r *http.Request, ruta string) {
	k := g.laPedida(r)
	if k == nil || !reEscrito.MatchString(ruta) {
		noEsta(w, r)
		return
	}
	f, err := os.Open(filepath.Join(k.dir, filepath.FromSlash(ruta)+premios.Comprimido))
	if err != nil {
		noEsta(w, r)
		return
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		noEsta(w, r)
		return
	}
	plazo(w, 10*i.Size()) // abierto ocupa bastante más
	c := w.Header()
	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Add("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		c.Set("Content-Encoding", "gzip")
		c.Set("Content-Length", strconv.FormatInt(i.Size(), 10))
		io.Copy(w, f)
		return
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		noEsta(w, r)
		return
	}
	io.Copy(w, z)
}

// laPedida es la carrera por la que se pregunta. Si se tienen varias cadenas suyas, la que se sigue, o la que pase por donde se diga: «apunte», o «huella» de un paso. nil si no está.
func (g *Guarda) laPedida(r *http.Request) *carrera {
	k, q := g.carrera(r.PathValue("id")), r.URL.Query()
	if c := (cual{apunte: q.Get("apunte"), huella: q.Get("huella")}); k != nil && c != (cual{}) {
		return k.con(c)
	}
	return k
}

// servir enseña un fichero de una carrera. ruta la elige este programa, nunca quien pregunta.
func (g *Guarda) servir(w http.ResponseWriter, r *http.Request, ruta string) {
	k := g.laPedida(r)
	if k == nil {
		noEsta(w, r)
		return
	}
	f, err := os.Open(filepath.Join(k.dir, filepath.FromSlash(ruta)))
	if err != nil {
		noEsta(w, r)
		return
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() {
		noEsta(w, r)
		return
	}
	plazo(w, i.Size())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	http.ServeContent(w, r, "", i.ModTime(), f)
}

// getApuntes da los que van desde uno, doscientos como mucho; con solo=ids, únicamente sus identificadores.
func (g *Guarda) getApuntes(w http.ResponseWriter, r *http.Request) {
	k := g.laPedida(r)
	if k == nil {
		noEsta(w, r)
		return
	}
	desde, _ := strconv.Atoi(r.URL.Query().Get("desde"))
	if r.URL.Query().Get("solo") == "ids" {
		cadena := k.registros().Cadena
		ids := []string{}
		for _, e := range cadena[min(max(desde, 0), len(cadena)):] {
			ids = append(ids, e.ID)
		}
		responder(w, r, http.StatusOK, map[string]any{"ids": ids})
		return
	}
	l, err := k.leerApuntes(desde)
	if err != nil {
		responder(w, r, http.StatusInternalServerError, map[string]string{"error": "fallo", "detalle": "Este puesto no consigue leer la cadena."})
		return
	}
	responder(w, r, http.StatusOK, map[string]any{"apuntes": l})
}

// leerApuntes da los que van desde uno, tal como están guardados.
func (k *carrera) leerApuntes(desde int) (l []json.RawMessage, err error) {
	k.ojo.RLock() // que no la cambien por otra a mitad
	defer k.ojo.RUnlock()
	hay := len(k.reg.Cadena)
	desde, l = min(max(desde, 0), hay), []json.RawMessage{}
	err = lineas(filepath.Join(k.dir, premios.FApuntes), desde, min(hay, desde+porVez), func(b *bufio.Reader, n int) error {
		for ocupan := 0; len(l) < n && ocupan < maxRespuesta/2; {
			x, err := b.ReadBytes('\n')
			if err != nil {
				return err
			}
			ocupan += len(x)
			l = append(l, json.RawMessage(x))
		}
		return nil
	})
	return l, err
}

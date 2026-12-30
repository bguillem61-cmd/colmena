package carreras

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"colmena/interno/premios"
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

func responder(w http.ResponseWriter, estado int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(estado)
	w.Write(b)
}

func noEsta(w http.ResponseWriter) {
	responder(w, http.StatusNotFound, map[string]string{"error": "no_esta", "detalle": "Este puesto no tiene eso."})
}

func (g *Guarda) getLista(w http.ResponseWriter, r *http.Request) {
	l := Lista{Carreras: []EnLista{}}
	for _, u := range g.Todas() {
		n := len(u.Registros.Cadena)
		l.Carreras = append(l.Carreras, EnLista{ID: u.Conf.ID, Nombre: u.Conf.Nombre, Apuntes: n, Ultimo: u.Registros.Ultimo(), Fin: n > 0 && u.Registros.Cadena[n-1].Fin})
	}
	responder(w, http.StatusOK, l)
}

func (g *Guarda) getFichero(w http.ResponseWriter, r *http.Request) {
	switch f := r.PathValue("fichero"); f {
	case "config", premios.FAjustes:
		g.servir(w, r, premios.FAjustes)
	case premios.FManifiesto, premios.FBanco, premios.FApuntes:
		g.servir(w, r, f)
	case "fichero":
		g.escrito(w, r, r.URL.Query().Get("ruta"))
	case "apuntes":
		g.getApuntes(w, r)
	default:
		noEsta(w)
	}
}

// escrito enseña lo que escribió un equipo. El nombre lo dice quien pregunta: solo vale si es justo el de uno de esos ficheros.
func (g *Guarda) escrito(w http.ResponseWriter, r *http.Request, ruta string) {
	if !reEscrito.MatchString(ruta) {
		noEsta(w)
		return
	}
	g.servir(w, r, ruta)
}

// servir enseña un fichero de una carrera. ruta la elige este programa, nunca quien pregunta.
func (g *Guarda) servir(w http.ResponseWriter, r *http.Request, ruta string) {
	k := g.carrera(r.PathValue("id"))
	if k == nil {
		noEsta(w)
		return
	}
	f, err := os.Open(filepath.Join(k.dir, filepath.FromSlash(ruta)))
	if err != nil {
		noEsta(w)
		return
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() {
		noEsta(w)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	http.ServeContent(w, r, "", i.ModTime(), f)
}

// getApuntes da los que van desde uno, doscientos como mucho; con solo=ids, únicamente sus identificadores.
func (g *Guarda) getApuntes(w http.ResponseWriter, r *http.Request) {
	k := g.carrera(r.PathValue("id"))
	if k == nil {
		noEsta(w)
		return
	}
	k.ojo.RLock() // que no la cambien por otra a mitad
	defer k.ojo.RUnlock()
	cadena := k.reg.Cadena
	desde, _ := strconv.Atoi(r.URL.Query().Get("desde"))
	desde = min(max(desde, 0), len(cadena))
	if r.URL.Query().Get("solo") == "ids" {
		ids := []string{}
		for _, e := range cadena[desde:] {
			ids = append(ids, e.ID)
		}
		responder(w, http.StatusOK, map[string]any{"ids": ids})
		return
	}
	l := []json.RawMessage{}
	err := lineas(filepath.Join(k.dir, premios.FApuntes), desde, min(len(cadena), desde+porVez), func(b *bufio.Reader, n int) error {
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
	if err != nil {
		responder(w, http.StatusInternalServerError, map[string]string{"error": "fallo", "detalle": "Este puesto no consigue leer la cadena."})
		return
	}
	responder(w, http.StatusOK, map[string]any{"apuntes": l})
}

package puerta

import (
	"mime"
	"net/http"
	"os"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
)

// Ofrecer hace que esta puerta dé también ese fichero a quien lo pida por su sha256, y para siempre. Es para los de una vigencia que su
// dueño permite: tienen que poder bajarse antes de aprobarla.
func (p *Puerta) Ofrecer(b []byte) { p.fich.poner(sobre.ID(b), b) }

// deDisco es un fichero de una versión del programa: se da por su sha256 y no se tiene en la memoria. Van aparte de los de la red: una
// versión que nombrara uno de ellos no puede cambiarlo ni, cuando se borra, llevárselo.
type deDisco struct{ ruta, nombre string }

const (
	// bajadasALaVez de ficheros grandes: con más, irían todas tan despacio que no acabaría ninguna. Quien no cabe prueba con otra puerta.
	bajadasALaVez = 64
	grande        = 1 << 20
)

// OfrecerDeDisco es como Ofrecer para un fichero que está en el disco. nombre es el que tendrá en el ordenador de quien lo baje.
func (p *Puerta) OfrecerDeDisco(sha, ruta, nombre string) {
	p.fich.mu.Lock()
	defer p.fich.mu.Unlock()
	if p.fich.disco == nil {
		p.fich.disco = map[string]deDisco{}
	}
	p.fich.disco[sha] = deDisco{ruta, nombre}
}

// DejarDeOfrecer olvida un fichero que se ofrecía de disco. Los de la red siguen.
func (p *Puerta) DejarDeOfrecer(sha string) {
	p.fich.mu.Lock()
	defer p.fich.mu.Unlock()
	delete(p.fich.disco, sha)
}

// darDeDisco contesta si ese fichero está en el disco. Se puede seguir una bajada cortada.
func (p *Puerta) darDeDisco(w http.ResponseWriter, r *http.Request, sha string) bool {
	p.fich.mu.RLock()
	x, hay := p.fich.disco[sha]
	p.fich.mu.RUnlock()
	if !hay {
		return false
	}
	f, err := os.Open(x.ruta)
	if err != nil {
		return false
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return false
	}
	if i.Size() > grande {
		soltar, cabe := p.redes.ocupar(enlace.Origen(r), p.ahora(), true)
		if cabe {
			defer soltar()
			defer p.bajadas.Add(-1)
		}
		if !cabe || p.bajadas.Add(1) > bajadasALaVez {
			w.Header().Set("Retry-After", "10")
			p.falla(w, r, http.StatusServiceUnavailable, "llena", "Esta puerta está dando ya demasiados ficheros a la vez. Prueba con otra.")
			return true
		}
	}
	c := w.Header()
	c.Set("Cache-Control", "public, max-age=31536000, immutable")
	c.Set("Etag", `"`+sha+`"`)
	c.Set("Content-Type", "application/octet-stream")
	c.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": x.nombre}))
	// Con menos de 32 KB por segundo se corta: si no, unas pocas conexiones paradas ocuparían todos los sitios.
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute + time.Duration(i.Size()>>15)*time.Second))
	http.ServeContent(w, r, "", i.ModTime(), f)
	return true
}

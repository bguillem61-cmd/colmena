package puerta

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
)

// Una puerta deja contestar a cualquiera que se anuncie con su firma (interno/contestadores). Quien aún no tiene trabajo pagado ocupa menos
// sitio: menos conexiones y menos memoria (sitio.go).

// guardadoUnPoco evita hacer el mismo texto largo muchas veces por segundo.
type guardadoUnPoco struct {
	mu    sync.Mutex
	b     []byte
	hasta time.Time
}

func (g *guardadoUnPoco) dar(ahora time.Time, dura time.Duration, hacer func() any) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.b == nil || ahora.After(g.hasta) {
		if b, err := json.Marshal(hacer()); err == nil {
			g.b, g.hasta = b, ahora.Add(dura)
		}
	}
	return g.b
}

// Soy dice a la puerta con qué dirección se llega a ella, para que se dé a conocer a las demás.
func (p *Puerta) Soy(url string) { p.quienes.Soy(url) }

// getContestadores: quién contesta a personas, con el anuncio firmado de cada uno, y qué otras puertas conoce esta. Otra puerta que pregunta
// dice de paso dónde está.
func (p *Puerta) getContestadores(w http.ResponseWriter, r *http.Request) {
	if soy := r.URL.Query().Get("soy"); soy != "" {
		p.quienes.Presentada(soy, enlace.Origen(r).String())
	}
	b := p.contesta.dar(p.ahora(), time.Second, func() any { return p.quienes.Ver(p.correo.espera) })
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", b)
}

// postContestadores recibe el anuncio firmado de un equipo. Lo puede traer cualquiera.
func (p *Puerta) postContestadores(w http.ResponseWriter, r *http.Request) {
	var c enlace.ConSobre
	if !p.leerJSON(w, r, 8<<10, &c) {
		return
	}
	nuevo, err := p.quienes.Poner(r.Context(), c.Sobre, enlace.Origen(r).String())
	var e *contestadores.Error
	switch {
	case errors.As(err, &e):
		if e.Estado == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "20") // para entonces habrá dejado sitio quien se apuntó y no se ha conectado
		}
		p.falla(w, r, e.Estado, e.Codigo, e.Texto)
	case err != nil:
		p.falla(w, r, http.StatusInternalServerError, "interno", "No se ha podido apuntar ese anuncio.")
	default:
		escribirJSON(w, r, http.StatusOK, map[string]bool{"nuevo": nuevo})
	}
}

func (c *correo) estaEnLinea(nodo string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enLinea(c.buzones[nodo], c.p.ahora())
}

// espera dice si un equipo espera preguntas aquí y cuántos segundos de cola tiene.
func (c *correo) espera(nodo string) (bool, *int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ahora := c.p.ahora()
	b := c.buzones[nodo]
	if !c.enLinea(b, ahora) {
		return false, nil
	}
	_, seg := c.lugar(&pregunta{nodo: nodo}, ahora)
	seg += int((time.Duration(len(b.cola)) * b.media).Seconds())
	return true, &seg
}

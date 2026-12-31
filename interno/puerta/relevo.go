package puerta

// Relevo ciego, de un solo salto. Quien pregunta entra por la puerta que quiere; si quien contesta no espera en ella, esa se la lleva cerrada a una en la que sí, y le trae la respuesta. La primera ve
// desde dónde se pregunta, pero no qué. La segunda, y quien contesta, solo ven que la trae otra puerta. Sin esto, quien contesta elegía la entrada: con decir solo las suyas sabía quién preguntaba qué.
//
//   - Solo se lleva a puertas que dice el anuncio firmado de quien contesta, nunca a una dirección que diga quien pregunta.
//   - Lo que ya viene de otra puerta no se lleva a ninguna más.
//   - No se le cuenta a nadie de quién es: ni su dirección ni una marca con la que juntar dos preguntas suyas.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"colmena/interno/puerta/enlace"
)

const (
	vieneDeOtra     = "relevo=1"      // lo que lleva en la dirección lo que trae una puerta
	puertasRelevo   = 3               // a cuántas se prueba a llevar una pregunta
	esperaRelevo    = 5 * time.Second // que otra puerta la acepte
	silencioRelevo  = 6 * time.Second // sin nada, ni «: sigo», la otra puerta está caída
	maxLineaRelevo  = 256 << 10
	maxFlujoRelevo  = 2 * enlace.MaxBytesFlujo // el cifrado va en base64 y con el nombre de cada evento
	puertasConocida = 40                       // de cuántas se mira la dirección para reconocerlas
)

// relevada es una pregunta que esta puerta ha llevado a otra. No guarda lo que dice, ni cerrado.
type relevada struct {
	a    string       // a cuál
	nodo string       // para quién
	de   netip.Prefix // de qué red llegó: solo para que nadie llene la cola de los demás
	en   time.Time
	ya   atomic.Bool // ha empezado la respuesta, o ha fallado: ya no espera
}

func esRelevo(r *http.Request) bool { return r.URL.Query().Get("relevo") == "1" }

// traeMuchas dice si la petición la trae otra puerta de las conocidas: detrás hay mucha gente, y no se le aplican los límites de una sola casa.
func (p *Puerta) traeMuchas(r *http.Request) bool {
	return esRelevo(r) && p.pares != nil && p.pares.Es(r)
}

// pasarA dice a qué puertas se puede llevar una pregunta para un equipo que no espera en esta. Vacía si espera aquí, o si ya la trae otra puerta.
func (p *Puerta) pasarA(r *http.Request, nodo string) []string {
	if esRelevo(r) || p.correo.estaEnLinea(nodo) {
		return nil
	}
	l, soy := p.quienes.EsperaEn(nodo)
	esta := func(u string) bool { return u == soy || enlace.MismoNombre(enlace.NombreDe(u), miNombre(r)) }
	if slices.ContainsFunc(l, esta) { // tenía que estar aquí: si esta puerta acaba de arrancar, estará volviendo
		if p.esperarEquipo(r, nodo); p.correo.estaEnLinea(nodo) {
			return nil
		}
	}
	return slices.DeleteFunc(l, esta)
}

func claveRelevo(id, nodo string) string { return id + "|" + nodo }

// llevada dice a dónde se llevó una pregunta, si se llevó y su respuesta no está aquí: quien contesta puede haber vuelto a esta puerta mientras tanto.
func (p *Puerta) llevada(r *http.Request, id, nodo string) (*relevada, bool) {
	v, hay := p.relevadas.leer(claveRelevo(id, nodo), p.ahora())
	if !hay || esRelevo(r) {
		return nil, false
	}
	p.correo.mu.Lock()
	defer p.correo.mu.Unlock()
	return v, p.correo.preguntas[cual{id, nodo}] == nil
}

// esperan cuenta las preguntas de una red para un equipo que se han llevado a otra puerta y siguen sin empezar.
func (p *Puerta) esperan(de netip.Prefix, nodo string, ahora time.Time) (n int) {
	p.relevadas.cada(ahora, func(v *relevada) {
		if v.de == de && v.nodo == nodo && !v.ya.Load() && ahora.Sub(v.en) < p.l.CaducaEnCola {
			n++
		}
	})
	return n
}

// pasar lleva una pregunta cerrada a una puerta donde espera quien la contesta.
func (p *Puerta) pasar(w http.ResponseWriter, r *http.Request, q enlace.Pregunta, a []string, de netip.Prefix, ahora time.Time) {
	espera := func(d time.Duration, texto string) {
		w.Header().Set("Retry-After", strconv.Itoa(int(min(max(d, time.Second), 2*time.Minute).Seconds())))
		p.falla(w, r, http.StatusTooManyRequests, "espera", texto)
	}
	clave := claveRelevo(q.ID, q.Nodo)
	orden := enlace.Orden(q.ID, a)
	if v, ya := p.relevadas.leer(clave, ahora); ya { // repetida: a la misma, si contesta
		orden = append([]string{v.a}, slices.DeleteFunc(orden, func(u string) bool { return u == v.a })...)
	} else if p.esperan(de, q.Nodo, ahora) >= p.l.ColaPorRed {
		espera(20*time.Second, "Desde tu conexión a internet ya hay preguntas esperando. Con datos móviles la comparten muchas personas. Prueba dentro de un momento.")
		return
	} else if _, vuelve := p.sinPagar.leer(q.ID, ahora); !vuelve && !p.redes.pasaPregunta(de, ahora) {
		espera(20*time.Second, "Has hecho varias preguntas seguidas. Espera unos segundos.")
		return
	}
	var llena *enlace.Fallo
	for _, u := range orden[:min(len(orden), puertasRelevo)] {
		var x struct {
			Segundos int `json:"segundos"`
			Puesto   int `json:"puesto"`
		}
		c, fin := context.WithTimeout(r.Context(), esperaRelevo)
		_, err := enlace.Pedir(c, p.http, http.MethodPost, u+"/v1/preguntas?"+vieneDeOtra, q, &x, enlace.MaxCuerpo)
		fin()
		var f *enlace.Fallo
		switch {
		case err == nil:
			p.relevadas.poner(clave, &relevada{a: u, nodo: q.Nodo, de: de, en: ahora}, ahora)
			escribirJSON(w, r, http.StatusAccepted, map[string]any{"id": q.ID, "segundos": x.Segundos, "puesto": x.Puesto})
			return
		case r.Context().Err() != nil:
			return
		case !errors.As(err, &f):
		case f.Estado == http.StatusPaymentRequired: // la misma vuelve enseguida sin pagar
			p.sinPagar.poner(q.ID, struct{}{}, ahora)
			p.falla(w, r, f.Estado, f.Codigo, recortar(f.Detalle))
			return
		case f.Estado == http.StatusConflict || f.Estado == http.StatusRequestEntityTooLarge || f.Estado == http.StatusBadRequest:
			p.falla(w, r, f.Estado, f.Codigo, recortar(f.Detalle))
			return
		case f.Estado == http.StatusTooManyRequests || f.Codigo == "llena":
			llena = f
		}
	}
	if llena != nil {
		espera(llena.Espera, "Hay mucha cola. Prueba dentro de un momento.")
		return
	}
	w.Header().Set("Retry-After", "15")
	p.falla(w, r, http.StatusServiceUnavailable, "sin_equipos", detalles["sin_equipos"])
}

// recortar lo que dice otra puerta: es solo una frase corta.
func recortar(s string) string { return s[:min(len(s), 300)] }

// traerFlujo copia la respuesta de la puerta que la tiene, tal como llega. No la entiende: va cifrada para quien pregunta.
func (p *Puerta) traerFlujo(w http.ResponseWriter, r *http.Request, v *relevada, id, nodo string, desde int) {
	nada := func() { p.falla(w, r, http.StatusNotFound, "no_encontrada", detalles["no_encontrada"]) }
	c, cortar := context.WithCancel(r.Context())
	defer cortar()
	perro := time.AfterFunc(silencioRelevo+p.l.EsperaExtrana, cortar)
	defer perro.Stop()
	go func() { // al apagar esta puerta se corta sin «fin»: quien pregunta sigue por otra
		select {
		case <-p.cerrada:
			cortar()
		case <-c.Done():
		}
	}()
	q, err := http.NewRequestWithContext(c, http.MethodGet, fmt.Sprintf("%s/v1/preguntas/%s/flujo?nodo=%s&desde=%d&%s", v.a, id, nodo, desde, vieneDeOtra), nil)
	if err != nil {
		nada()
		return
	}
	q.Header.Set("Accept", "text/event-stream")
	x, err := p.http.Do(q)
	if err != nil {
		nada()
		return
	}
	defer x.Body.Close()
	if x.StatusCode != http.StatusOK || !strings.HasPrefix(x.Header.Get("Content-Type"), "text/event-stream") {
		nada()
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store, no-transform")
	h.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	l, total := bufio.NewReaderSize(x.Body, 32<<10), 0
	var evento []byte
	for {
		b, err := l.ReadSlice('\n')
		if evento = append(evento, b...); err != nil && !errors.Is(err, bufio.ErrBufferFull) || len(evento) > maxLineaRelevo {
			return
		}
		perro.Reset(silencioRelevo)
		if len(b) != 1 { // todavía no ha acabado el evento
			continue
		}
		if total += len(evento); total > maxFlujoRelevo {
			return
		}
		if bytes.HasPrefix(evento, []byte("event: error")) || bytes.Contains(evento, []byte("event: trozo")) {
			v.ya.Store(true)
		}
		rc.SetWriteDeadline(time.Now().Add(p.l.EscrituraLenta))
		if _, err := w.Write(evento); err != nil || rc.Flush() != nil {
			return
		}
		evento = evento[:0]
	}
}

package puerta

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// Las cuentas de las épocas pagadas y lo que dicen los árbitros se guardan también en los ordenadores de quien ayuda, por
// si se pierden los puestos. La puerta solo las lleva y las trae: quien las recibe comprueba la raíz con la cadena, y
// las firmas.

// colasVistas es lo último que se sabe de GET /v1/colas: lo piden todos los ordenadores.
type colasVistas struct {
	mu    sync.Mutex
	x     enlace.ColasDeTodos
	hasta time.Time
}

// colasDeTodos cuenta cuántos puestos tienen las cuentas de cada época pagada. Puestos es 0 si no contesta ninguno.
func (p *Puerta) colasDeTodos(ctx context.Context) enlace.ColasDeTodos {
	p.colas.mu.Lock()
	defer p.colas.mu.Unlock()
	if p.ahora().Before(p.colas.hasta) {
		return p.colas.x
	}
	x := enlace.ColasDeTodos{Epocas: map[uint32]int{}}
	p.repartir(ctx, p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x enlace.Colas
		err := p.pedir(ctx, i, http.MethodGet, "/v1/colas", nil, &x, 1<<20)
		return x, err
	}, func(_ int, v any, err error) bool {
		if err == nil {
			x.Puestos++
			for _, e := range v.(enlace.Colas).Epocas {
				x.Epocas[e]++
			}
		}
		return false
	})
	if x.Puestos > 0 {
		p.colas.x, p.colas.hasta = x, p.ahora().Add(2*time.Second)
	}
	return x
}

func (p *Puerta) getColas(w http.ResponseWriter, r *http.Request) {
	x := p.colasDeTodos(r.Context())
	if x.Puestos == 0 {
		p.falla(w, r, http.StatusBadGateway, "puestos", "Ningún puesto contesta ahora.")
		return
	}
	escribirJSON(w, r, http.StatusOK, x)
}

func (p *Puerta) deEpoca(w http.ResponseWriter, r *http.Request) (uint32, bool) {
	e, err := strconv.ParseUint(r.PathValue("e"), 10, 32)
	if err != nil {
		p.falla(w, r, http.StatusBadRequest, "epoca", "El número de la época no es válido.")
	}
	return uint32(e), err == nil
}

func rutaCola(e uint32) string { return fmt.Sprintf("/v1/epocas/%d/cola", e) }

// deGuarda dice si una ruta es de las de este fichero, que los primeros programas no tienen.
func deGuarda(ruta string) bool {
	return ruta == "/v1/colas" || strings.HasSuffix(ruta, "/cola") || strings.HasPrefix(ruta, "/v1/arbitrajes/")
}

// getCola da lo que enseñan más puestos de los que tienen esas cuentas.
func (p *Puerta) getCola(w http.ResponseWriter, r *http.Request) {
	e, ok := p.deEpoca(w, r)
	if !ok {
		return
	}
	votos, mejor := map[string]int{}, ""
	p.repartir(r.Context(), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x enlace.ConCola
		err := p.pedir(ctx, i, http.MethodGet, rutaCola(e), nil, &x, enlace.MaxCola)
		return x.Cola, err
	}, func(_ int, v any, err error) bool {
		if t, _ := v.(string); err == nil && t != "" {
			if votos[t]++; votos[t] > votos[mejor] {
				mejor = t
			}
		}
		return votos[mejor] >= tipos.Veto
	})
	if _, err := libro.LeerResumen([]byte(mejor)); err != nil {
		p.falla(w, r, http.StatusNotFound, "sin_cuentas", "Ningún puesto enseña las cuentas de esa época.")
		return
	}
	escribirJSON(w, r, http.StatusOK, enlace.ConCola{Cola: mejor})
}

// postCola da a los puestos unas cuentas que les falten. Cada uno las comprueba con la cadena; aquí solo se mira que lo
// parezcan y que hagan falta, para no repetir nueve veces lo que mande cualquiera.
func (p *Puerta) postCola(w http.ResponseWriter, r *http.Request) {
	e, ok := p.deEpoca(w, r)
	if !ok {
		return
	}
	c, ok := p.leer(w, r, enlace.MaxCola)
	if !ok {
		return
	}
	defer c.Soltar()
	var x enlace.ConCola
	if !p.interpretar(w, r, c, &x) {
		return
	}
	if t, err := libro.LeerResumen([]byte(x.Cola)); err != nil || t.Epoca != e || t.Red != p.red {
		p.falla(w, r, http.StatusUnprocessableEntity, "cuentas", "Eso no son las cuentas de esa época.")
		return
	}
	if hay := p.colasDeTodos(r.Context()); hay.Epocas[e] > 0 && hay.Epocas[e] >= min(tipos.Quorum, hay.Puestos) {
		escribirJSON(w, r, http.StatusOK, map[string]int{"guardado_en": hay.Epocas[e]})
		return
	}
	cuerpo, _ := json.Marshal(x)
	n := 0
	p.repartir(r.Context(), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		return nil, p.pedir(ctx, i, http.MethodPost, rutaCola(e), cuerpo, nil, enlace.MaxCuerpo)
	}, func(_ int, _ any, err error) bool {
		if err == nil {
			n++
		}
		return false
	})
	escribirJSON(w, r, http.StatusOK, map[string]int{"guardado_en": n})
}

// getArbitrajes une lo que tienen tres puestos cualesquiera sobre los trabajos de un ordenador en una época.
func (p *Puerta) getArbitrajes(w http.ResponseWriter, r *http.Request) {
	e, ok := p.deEpoca(w, r)
	if !ok {
		return
	}
	nodo := strings.ToLower(r.PathValue("nodo"))
	if !enlace.EsDir(nodo) {
		p.falla(w, r, http.StatusBadRequest, "direccion", "Esa dirección no es válida.")
		return
	}
	ruta := fmt.Sprintf("/v1/arbitrajes/%d/%s", e, nodo)
	if d, err := strconv.ParseInt(r.URL.Query().Get("desde"), 10, 64); err == nil {
		ruta += "?desde=" + strconv.FormatInt(d, 10)
	}
	ctx, fin := context.WithTimeout(r.Context(), 3*p.l.Puestos)
	defer fin()
	todas, contestan := map[string]enlace.FinalCompleto{}, 0
	for _, i := range rand.Perm(tipos.NumPuestos) {
		var x enlace.Piezas
		if p.pedir(ctx, i, http.MethodGet, ruta, nil, &x, 32<<20) != nil {
			continue
		}
		for _, y := range x.Piezas {
			if y.Sobre != nil && len(y.Acuses) > len(todas[y.ID].Acuses) {
				todas[y.ID] = y
			}
		}
		if contestan++; contestan == tipos.Veto {
			break
		}
	}
	if contestan == 0 {
		p.falla(w, r, http.StatusBadGateway, "puestos", "Ningún puesto contesta ahora.")
		return
	}
	l := enlace.Piezas{Piezas: []enlace.FinalCompleto{}}
	for _, y := range todas {
		l.Piezas = append(l.Piezas, y)
	}
	escribirJSON(w, r, http.StatusOK, l)
}

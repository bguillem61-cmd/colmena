//go:build pruebas

package nodo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/azar"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// reparto da los repasos como manda el protocolo (sección 4): qué se repasa sale de los puntos y quién, del
// trabajo ya pagado. Aquí todas las cuentas tienen el mismo.
type reparto struct {
	mu         sync.Mutex
	finales    map[string]tipos.Final // con los acuses que han pasado por las puertas
	sinAcuses  atomic.Bool            // como una puerta antigua, que no los manda
	comparten  atomic.Bool            // los puestos se cuentan entre ellos los acuses, como los de verdad
	deLaPuerta atomic.Bool            // lo que toca repasar lo dice la puerta de verdad, y no esta pieza
}

// conRepasos pone el reparto delante de una puerta.
func (c *campo) conRepasos(puerta http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/objetos" && c.reparto.comparten.Load() {
			var o enlace.ConSobre
			var x enlace.RespuestaObjeto
			json.Unmarshal(cuerpoDe(r), &o)
			r.Header.Del("Accept-Encoding") // para poder leer la respuesta
			g := httptest.NewRecorder()
			puerta.ServeHTTP(g, r)
			if json.Unmarshal(g.Body.Bytes(), &x) == nil && len(x.Acuses) >= tipos.Quorum {
				f, _ := json.Marshal(tipos.Final{ID: x.ID, T: o.Sobre.T, Acuses: x.Acuses})
				for _, p := range c.red.Puestos {
					p.Rutas().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/finales", bytes.NewReader(f)))
				}
			}
			maps.Copy(w.Header(), g.Header())
			w.WriteHeader(g.Code)
			w.Write(g.Body.Bytes())
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/finales" {
			b := cuerpoDe(r)
			var f tipos.Final
			if json.Unmarshal(b, &f) == nil && len(f.Acuses) >= tipos.Quorum {
				c.reparto.mu.Lock()
				if c.reparto.finales == nil {
					c.reparto.finales = map[string]tipos.Final{}
				}
				c.reparto.finales[f.ID] = f
				c.reparto.mu.Unlock()
			}
		}
		var t uint64
		var nodo string
		if n, _ := fmt.Sscanf(strings.ReplaceAll(r.URL.Path, "/", " "), " v1 repasos %d %s", &t, &nodo); n != 2 || c.reparto.deLaPuerta.Load() {
			puerta.ServeHTTP(w, r)
			return
		}
		ronda := c.red.Reglas.RondaRepaso(t)
		ctx, fin := context.WithTimeout(r.Context(), time.Second)
		defer fin()
		if c.red.Reloj.Ahora().Unix() < azar.Instante(ronda) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		az, err := c.red.Azar.Pedir(ctx, ronda)
		if err != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"repasos": c.repasosPara(t, nodo, az.Azar)})
	})
}

// cuerpoDe lee el cuerpo de una petición y lo deja como estaba.
func cuerpoDe(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	if r.Header.Get("Content-Encoding") == "gzip" {
		b, _ = enlace.Descomprimir(bytes.NewReader(b), enlace.MaxSobre)
	}
	return b
}

func (c *campo) repasosPara(t uint64, nodo string, az [32]byte) []map[string]any {
	cuentas, activos := map[string]string{}, map[common.Address][]common.Address{}
	historia := map[common.Address]int64{}
	for n, a := range c.altasEn(t + 1) {
		q := common.HexToAddress(a.Cuenta)
		cuentas[n] = a.Cuenta
		if a.Huecos > 0 {
			activos[q] = append(activos[q], common.HexToAddress(n))
			historia[q] = 1000
		}
	}
	for _, l := range activos {
		slices.SortFunc(l, func(a, b common.Address) int { return bytes.Compare(a[:], b[:]) })
	}
	h := sorteo.NuevaHistoria(historia)
	l := []map[string]any{}
	for id, s := range c.red.Finales(tipos.TRecibo) {
		var r tipos.Recibo
		if _, err := sobre.AbrirEn(s, tipos.TRecibo, &r); err != nil || r.Turno != t {
			continue
		}
		q := queToca(az, id, r)
		quien := sorteo.Elegidos(az, id, common.HexToAddress(cuentas[r.Nodo]), h, func(x common.Address) []common.Address { return activos[x] })
		if q < 0 || !slices.Contains(quien, common.HexToAddress(nodo)) {
			continue
		}
		n := len(r.Tareas[0].R) // los de su campaña, que puede no ser ya la primera
		o := map[string]any{"recibo": s, "j": q / n, "a": q % n, "puestos": 9}
		if !c.reparto.sinAcuses.Load() {
			c.reparto.mu.Lock()
			o["acuses"] = c.reparto.finales[id].Acuses
			c.reparto.mu.Unlock()
		}
		l = append(l, o)
	}
	return l
}

// queToca da el intento que se repasa de un recibo, o -1 si no tiene puntos.
func queToca(az [32]byte, id string, r tipos.Recibo) int {
	var puntos []int64
	var suma int64
	for _, t := range r.Tareas {
		for _, x := range t.R {
			p := tipos.PuntosIntento(len(x.F), x.W)
			puntos, suma = append(puntos, p), suma+p
		}
	}
	if suma == 0 {
		return -1
	}
	return sorteo.Que(az, id, puntos)
}

// altasEn da el alta de cada nodo en un turno, como la verían los puestos.
func (c *campo) altasEn(t uint64) map[string]tipos.Nodo {
	m := map[string]tipos.Nodo{}
	for _, s := range c.red.Finales(tipos.TNodo) {
		var a tipos.Nodo
		if x, err := sobre.AbrirEn(s, tipos.TNodo, &a); err == nil && a.Desde <= t {
			if v, ya := m[sobre.Dir(x.Quien)]; !ya || a.Desde > v.Desde {
				m[sobre.Dir(x.Quien)] = a
			}
		}
	}
	return m
}

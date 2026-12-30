package nodo

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"time"

	"colmena/interno/guarda"
	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// guardarLoDeTodos conserva lo que haría falta si se perdieran los nueve puestos: las cuentas de todas las épocas pagadas y
// lo que dicen los árbitros de los trabajos hechos aquí. Con eso y las pruebas de cada uno, los puestos nuevos siguen.
func (n *Nodo) guardarLoDeTodos(ctx context.Context) {
	cada := guarda.Cada(n.c.Red.Perfil.Dia)
	var g *guarda.Guarda
	if c, si := n.sil.Cadena().(guarda.Cadena); si {
		g = &guarda.Guarda{Dir: guarda.Carpeta(n.c.Datos, n.red), Red: n.reglas.TextoRed(), Cadena: c, HTTP: n.http, Puertas: n.puertas.todas}
	}
	desde := map[uint32]int64{}
	for n.dormir(ctx, cada/2+rand.N(cada)) { // cada ordenador a su hora: miles a la vez tumbarían a las puertas
		if g != nil {
			v, err := g.Dar(ctx)
			if err != nil && ctx.Err() == nil {
				n.reg.Debug("no puedo guardar las cuentas de todas las épocas pagadas; lo vuelvo a intentar", "error", err)
			}
			if v.Devueltas > 0 {
				n.reg.Info("los puestos no tenían las cuentas de unas épocas pagadas: se las he dado", "epocas", v.Devueltas)
			}
		}
		n.guardarArbitrajes(ctx, desde)
	}
}

// guardarArbitrajes deja con las demás pruebas lo que dicen los árbitros de los trabajos hechos aquí. desde recuerda hasta
// cuándo se ha preguntado por cada época.
func (n *Nodo) guardarArbitrajes(ctx context.Context, desde map[uint32]int64) {
	es, err := n.disco.epocas()
	if err != nil {
		return // lo cuenta porReentregar
	}
	dia := n.c.Red.Perfil.Dia
	for _, e := range es {
		ahora := n.ahora()
		if ahora.Unix() > n.reglas.EntregaHasta(e)+dia {
			continue // ya no cambia
		}
		var x enlace.Piezas
		err := errors.New("ninguna puerta contesta")
		for _, u := range n.puertas.todas() {
			c, fin := context.WithTimeout(ctx, 30*time.Second)
			_, err = enlace.Pedir(c, n.http, http.MethodGet, fmt.Sprintf("%s/v1/arbitrajes/%d/%s?desde=%d", u, e, n.yo, desde[e]), nil, &x, 32<<20)
			fin()
			if err == nil {
				break
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			n.reg.Debug("no puedo copiar lo que dicen los árbitros de mis trabajos; lo vuelvo a intentar", "epoca", e, "error", err)
			continue
		}
		bien := true
		for _, y := range x.Piezas {
			if y.Sobre == nil {
				continue
			}
			k, err := n.reglas.Comprobar(libro.Pieza{Final: y.Final, Sobre: *y.Sobre})
			if err != nil || k.O.Tipo != tipos.TArbitraje {
				continue
			}
			d, turno := k.O.Dictamen, strconv.FormatUint(k.O.Turno, 10)
			de := n.disco.ruta("pruebas", strconv.FormatUint(uint64(e), 10), turno+"-"+tipos.TRecibo+"-"+d.Recibo[:16]+".json.gz")
			if _, err := os.Stat(de); err != nil {
				continue // habla de un trabajo de otro
			}
			p := &prueba{Sobre: *y.Sobre, Turno: k.O.Turno, Epoca: e, Final: y.Final, Guardado: tipos.NumPuestos}
			if err := n.disco.guardarPrueba(p); err != nil {
				n.anotarError("no puedo guardar lo que dice un árbitro de mi trabajo", err)
				bien = false
			}
		}
		if bien {
			desde[e] = ahora.UnixMilli() - 2*dia*1000 // un puesto lo puede recibir algo más tarde que otro
		}
	}
}

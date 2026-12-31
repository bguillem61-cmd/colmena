package asiento

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/tipos"
)

// conPieza es un puesto que además enseña un mensaje que no enseña nadie más.
func (b *banco) conPieza(i int, p libro.Pieza) *httptest.Server {
	h := *b.mano[i].Load()
	x, _ := json.Marshal(p)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		q.Header.Del("Accept-Encoding")
		h.ServeHTTP(w, q)
		if strings.HasSuffix(q.URL.Path, "/paquete") {
			fmt.Fprintf(w, "%s\n", x)
		}
	}))
	b.t.Cleanup(s.Close)
	return s
}

// firmada es un mensaje con el acuse de seis puestos, dado a esa hora.
func (b *banco) firmada(s tipos.Sobre, ms int64) libro.Pieza {
	o := b.r.Leer(s)
	f := tipos.Final{T: o.Tipo, ID: o.ID}
	for i := range tipos.Quorum {
		f.Acuses = append(f.Acuses, b.firmaDe(b.r.Puestos[i], f, ms))
	}
	return libro.Pieza{Final: f, Sobre: s}
}

// Un puesto que estuvo apagado enseña, con la semana ya pagada, un mensaje con sus seis acuses a tiempo. Las cuentas se hicieron sin él: desde fuera tienen que salir igual, con
// la lista que firmaron los puestos y con la historia de quién repasaba, y decir que se quedó uno fuera.
func TestComprobarConAlgoQueAparecioTarde(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(5)
	b.turnoRepasado(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 200)
	_, hasta := b.r.Reglas.Turnos(e)
	ids, _ := b.as[0].misFinales(e)
	l, _, _ := b.as[0].cerrados(ids)
	for _, x := range l {
		if x.O.Recibo != nil && b.posibles(x.O) > 0 {
			tarde := b.conPieza(0, b.firmada(b.r.Arbitrar(x.O, libro.Mal), b.r.Reglas.InicioTurno(hasta)*1000))
			r, err := b.comprobador(tarde.URL, b.srv[1].URL).Epoca(context.Background(), e)
			if err != nil || !r.Coincide || len(r.Olvidados) != 1 {
				t.Fatalf("%v coincide %v; fuera %d; %s; avisos %q", err, r.Coincide, len(r.Olvidados), r.Detalle, r.Avisos)
			}
			return
		}
	}
	t.Fatal("no hay ningún trabajo")
}

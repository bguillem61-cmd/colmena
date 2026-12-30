package nodo

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

type horaFija time.Time

func (h horaFija) Ahora() time.Time                        { return time.Time(h) }
func (h horaFija) Espera(d time.Duration) <-chan time.Time { return time.After(d) }

// Lo que dicen los árbitros de un trabajo lo guarda también quien lo hizo, con sus otras pruebas: así lo vuelve a entregar si
// los puestos cambian de manos. No se guarda lo que habla de trabajos de otros ni lo que no tiene seis acuses buenos.
func TestGuardaLoQueDicenLosArbitros(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "guarda"})
	g := r.Reglas
	desde, _ := g.Turnos(0)
	yo, otro := r.Nodo("yo"), r.Nodo("otro")
	limite := azar.Instante(g.RondaRepaso(desde))*1000 + 500
	arbitraje := func(s tipos.Sobre, puestos ...int) enlace.FinalCompleto {
		x := r.Arbitrar(r.Leer(s), libro.Bien)
		return enlace.FinalCompleto{Final: r.Final(x, limite, puestos...), Sobre: &x}
	}
	mio, segundo, ajeno := yo.Recibo(desde, 1), yo.Recibo(desde+1, 1), otro.Recibo(desde, 1)
	piezas := []enlace.FinalCompleto{arbitraje(mio), arbitraje(ajeno), arbitraje(segundo, 1, 2, 3, 4, 5), {Final: r.Final(mio, limite)}}
	var pedidas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		pedidas = append(pedidas, q.URL.String())
		json.NewEncoder(w).Encode(enlace.Piezas{Piezas: piezas})
	}))
	defer srv.Close()
	d, err := abrirDisco(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	red := r.Red
	red.Puertas = []string{srv.URL}
	ahora := time.Unix(g.InicioTurno(desde+5), 0)
	n := &Nodo{c: Config{Red: red}, yo: sobre.Dir(yo.Dir()), reglas: g, disco: d, rel: horaFija(ahora), http: enlace.NuevoHTTP(true), reg: slog.New(slog.DiscardHandler)}
	n.puertas = nuevasPuertas(n)
	for _, s := range []tipos.Sobre{mio, segundo} {
		if err := d.guardarPrueba(&prueba{Sobre: s, Turno: r.Leer(s).Turno, Final: r.Final(s, limite), Guardado: 9}); err != nil {
			t.Fatal(err)
		}
	}
	hasta := map[uint32]int64{}
	n.guardarArbitrajes(context.Background(), hasta)
	l, err := d.rutasPruebas(0)
	if x := d.leerPendientes(); err != nil || len(l) != 3 || len(x) != 0 {
		t.Fatalf("%v %v %v", l, x, err)
	}
	f, err := reentrega{ruta: l[0]}.leer()
	if err != nil || f.T != tipos.TArbitraje || f.ID != piezas[0].ID || len(f.Acuses) < tipos.Quorum || f.Sobre == nil {
		t.Fatalf("no serviría para volver a entregarlo: %v %+v", err, f)
	}
	// La próxima vez pide solo lo nuevo, y pasado el plazo ya no pregunta.
	n.guardarArbitrajes(context.Background(), hasta)
	if len(pedidas) != 2 || !strings.HasSuffix(pedidas[0], "?desde=0") || !strings.HasSuffix(pedidas[1], fmt.Sprintf("?desde=%d", ahora.UnixMilli()-2*red.Perfil.Dia*1000)) {
		t.Fatalf("%q", pedidas)
	}
	n.rel = horaFija(time.Unix(g.EntregaHasta(0)+2*red.Perfil.Dia, 0))
	if n.guardarArbitrajes(context.Background(), hasta); len(pedidas) != 2 {
		t.Fatalf("%q", pedidas)
	}
}

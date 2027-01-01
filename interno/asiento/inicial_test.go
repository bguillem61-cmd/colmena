package asiento

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
)

// conInicial hace que la red nazca con la historia de esos ordenadores: todos con los mismos puntos, y uno más con muchos que nunca se enciende.
func conInicial(cuantos int) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i > 0 { // las reglas son las mismas para los nueve
				return
			}
			p := map[string]int64{sobre.Dir(b.r.Nodo("apagado").DirCuenta()): 5000}
			for k := range cuantos {
				p[sobre.Dir(b.r.Nodo(fmt.Sprintf("n%d", k)).DirCuenta())] = 1000
			}
			f, err := libro.EscribirInicial(p)
			if err != nil {
				b.t.Fatal(err)
			}
			g := b.r.Reglas
			g.Red.Historia = sobre.ID(f)
			if _, err := Nuevo(*c); err == nil || !strings.Contains(err.Error(), "historia") {
				b.t.Fatalf("un puesto arranca sin la historia con la que nace la red: %v", err)
			}
			if err := g.Empezar(append(slices.Clone(f), ' ')); err == nil {
				b.t.Fatal("vale una historia que no es la de red.json")
			}
			if err := g.Empezar(f); err != nil {
				b.t.Fatal(err)
			}
		}
	}
}

// Una red puede nacer con la historia de quienes ya trabajaban antes: desde la semana 0 los voluntarios se repasan unos a otros y cobran, sin que hable ningún árbitro. Cuando ya se ha pagado una semana, manda esa.
func TestNaceConHistoria(t *testing.T) {
	b, ctx := nuevoBanco(t, conInicial(5)), context.Background()
	nodos, nuevo := b.nodos(5), b.r.Nodo("recién llegado")
	desde, _ := b.r.Reglas.Turnos(0)
	b.entregar(nuevo.Alta(desde, 4))
	b.turnoRepasado(0, append(nodos, nuevo))
	if c, d := b.get(0, fmt.Sprintf("/v1/repasos/%d/%s", desde, sobre.Dir(nuevo.Dir()))); c != 200 || string(d) != `{"repasos":[]}` {
		t.Fatalf("a quien no está en la historia no le toca ninguno: %d %s", c, d)
	}
	a := b.as[4]
	suyos, todos := a.puntosPagados(nodos[2].DirCuenta(), desde)
	if s, _ := a.puntosPagados(nuevo.DirCuenta(), desde); suyos != 1000 || todos != 10_000 || s != 0 { // para guardarles sitio en los servidores
		t.Fatalf("%d de %d, y el nuevo %d", suyos, todos, s)
	}
	b.madurar(0)
	b.hastaPagada(0, 200)
	r := b.iguales(0)
	if !r.Inicial || r.Ref != -1 || r.Recibos != 42 || len(r.Pagos) != 6 || r.Repasos < 100 || r.Repasos > 126 {
		t.Fatalf("inicial %v, historia %d, recibos %d, cobran %d, repasos %d", r.Inicial, r.Ref, r.Recibos, len(r.Pagos), r.Repasos)
	}
	for k, l := range b.filas(0) {
		if k[0] == 'r' && puntosFila(l) == "0" {
			t.Fatal("un trabajo repasado por tres no ha cobrado", l)
		}
	}
	if v, err := b.comprobador().Epoca(ctx, 0); err != nil || !v.Coincide || len(v.Avisos) != 0 {
		t.Fatalf("%v %+v", err, v)
	}
	// En la 7 se mira a la 0, que ya está pagada; también en un puesto que se había quedado con la del principio.
	e := max(b.proxima(), libro.EpocasHistoria)
	a.historias.mu.Lock()
	a.historias.m = map[uint32]*historiaDe{e: {h: b.r.Reglas.Inicial()}}
	a.historias.mu.Unlock()
	b.reloj.en(b.r.Reglas.InicioEpoca(e)-30, 0)
	b.pasos(2, 2*time.Second)
	if h, err := a.historia(ctx, e); err != nil || h == nil || h.Inicial || h.Epoca != 0 || len(h.Puntos) != 6 || !h.Tiene(nuevo.DirCuenta()) {
		t.Fatalf("%v %+v", err, h)
	}
}

// Mientras no se haya pagado ninguna, sigue valiendo la del principio, aunque pasen más de siete semanas.
func TestLaHistoriaInicialDuraHastaQueSePague(t *testing.T) {
	b := nuevoBanco(t, conInicial(5))
	b.alDia(3)
	e := max(b.proxima(), libro.EpocasHistoria+2)
	b.reloj.en(b.r.Reglas.InicioEpoca(e)-30, 0)
	b.pasos(4, 2*time.Second)
	for i, a := range b.as {
		if h, err := a.historia(context.Background(), e); err != nil || h == nil || !h.Inicial || len(h.Puntos) != 6 {
			t.Fatalf("puesto %d: %v %+v", i+1, err, h)
		}
	}
	if l, err := b.comprobador().historia(context.Background(), e, &Comprobacion{}); err != nil || len(l) != 1 || !l[0].Inicial {
		t.Fatalf("desde fuera: %v %+v", err, l)
	}
}

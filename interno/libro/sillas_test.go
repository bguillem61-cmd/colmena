package libro_test

import (
	"crypto/ecdsa"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// historia de las sillas de una red de mentira: las nueve primeras y los cambios que se digan.
func historia(t testing.TB, r *redfalsa.Red, al int64, mas ...libro.CambioSilla) *libro.Sillas {
	t.Helper()
	var l []libro.CambioSilla
	for i, k := range r.Puestos {
		l = append(l, libro.CambioSilla{Silla: i, Desde: r.Reglas.InicioEpoca(0) - 100, Quien: redfalsa.Dir(k)})
	}
	h, err := libro.NuevasSillas(append(l, mas...), al)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func acuseDe(r *redfalsa.Red, k *ecdsa.PrivateKey, tipo, id string, ms int64) tipos.Sobre {
	return redfalsa.Cerrar(k, tipos.TAcuse, tipos.Acuse{V: 1, Red: r.Red.Contratos.Liquidador, T: tipo, ID: id, Ms: ms})
}

func TestHistoriaDeSillas(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "sillas"})
	g := r.Reglas
	t0 := g.InicioEpoca(1)
	a, b := redfalsa.Dir(redfalsa.Clave("a")), redfalsa.Dir(redfalsa.Clave("b"))
	dos, siete := redfalsa.Dir(r.Puestos[2]), redfalsa.Dir(r.Puestos[7])
	h := historia(t, r, t0+100,
		libro.CambioSilla{Silla: 2, Desde: t0, Quien: a},
		libro.CambioSilla{Silla: 2, Desde: t0 + 50, Quien: b},
		libro.CambioSilla{Silla: 7, Desde: t0 + 50, Quien: a}, // quien dejó una silla ocupa otra el mismo segundo
		libro.CambioSilla{Silla: 4, Desde: t0 + 60, Quien: dos},
	)
	for _, c := range []struct {
		quien common.Address
		t     int64
		silla int // -1 = ninguna
	}{
		{dos, 0, 2}, {dos, t0 - 1, 2}, {dos, t0, -1}, {dos, t0 + 59, -1}, {dos, t0 + 60, 4},
		{a, t0 - 1, -1}, {a, t0, 2}, {a, t0 + 49, 2}, {a, t0 + 50, 7}, {b, t0 + 49, -1}, {b, t0 + 50, 2}, {b, 1 << 40, 2},
		{siete, t0 + 49, 7}, {siete, t0 + 50, -1}, {common.Address{9}, t0, -1},
	} {
		i, ok := h.De(c.quien, c.t)
		if !ok {
			i = -1
		}
		if i != c.silla {
			t.Errorf("%s en %d: silla %d, debía ser %d", c.quien, c.t-t0, i, c.silla)
		}
	}
	if q := h.Titular(2); q.Quien != b || q.Primero || q.Desde != t0+50 {
		t.Fatalf("%+v", q)
	}
	if _, ok := h.Silla(siete); ok {
		t.Fatal("quien la dejó ya no es titular")
	}
	if i, ok := h.Alguna(siete); !ok || i != 7 {
		t.Fatal("pero la ocupó")
	}
	// Una lista que el contrato nunca daría no se acepta.
	bien := h.Cambios()
	for nombre, l := range map[string][]libro.CambioSilla{
		"corta":            bien[:8],
		"desordenada":      append(append([]libro.CambioSilla{}, bien...), libro.CambioSilla{Silla: 1, Desde: 1, Quien: a}),
		"silla 9":          append(append([]libro.CambioSilla{}, bien...), libro.CambioSilla{Silla: 9, Desde: t0 + 99, Quien: a}),
		"sin nadie":        append(append([]libro.CambioSilla{}, bien...), libro.CambioSilla{Silla: 1, Desde: t0 + 99}),
		"empieza a medias": bien[1:],
	} {
		if _, err := libro.NuevasSillas(l, 1); err == nil {
			t.Errorf("se acepta una lista %s", nombre)
		}
	}
	if !h.Empieza(historia(t, r, 1)) || historia(t, r, 1).Empieza(h) {
		t.Fatal("una historia con más cambios continúa a la otra")
	}
}

// Los acuses de quien dejó una silla: ni los tardíos ni los que llevan la hora cambiada cuentan.
func TestAcusesTrasCambiarDeManos(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "manos"})
	g := r.Reglas
	desde, _ := g.Turnos(1)
	corte := g.InicioTurno(desde) + 3 // en mitad del primer turno de la época 1
	nuevo := redfalsa.Clave("titular nuevo")
	g.PonerSillas(historia(t, r, corte+1000, libro.CambioSilla{Silla: 5, Desde: corte, Quien: redfalsa.Dir(nuevo)}))
	viejo := r.Puestos[5]
	n := r.Nodo("n")
	final := func(o *libro.Objeto, l ...tipos.Sobre) bool {
		var ac libro.Acuses
		for _, s := range l {
			if a, err := g.LeerAcuse(s); err == nil {
				g.Juntar(o, &ac, a)
			}
		}
		_, ok := g.MsFinal(o, &ac)
		return ok
	}
	cinco := func(o *libro.Objeto, ms int64) (l []tipos.Sobre) {
		for i := range 5 {
			l = append(l, r.Acuse(i, o.Tipo, o.ID, ms))
		}
		return l
	}
	// Un recibo del turno en el que cambia: vale el de quien la ocupaba a esa hora, y es un solo voto.
	o := r.Leer(n.Recibo(desde, 1))
	antes, despues := (corte-1)*1000, (corte+1)*1000
	for _, c := range []struct {
		nombre string
		k      *ecdsa.PrivateKey
		ms     int64
		vale   bool
	}{
		{"el viejo, antes", viejo, antes, true}, {"el viejo, en la última milésima", viejo, corte*1000 - 1, true}, {"el viejo, en el mismo segundo", viejo, corte * 1000, false},
		{"el viejo, después", viejo, despues, false}, {"el nuevo, antes", nuevo, antes, false}, {"el nuevo, en el mismo segundo", nuevo, corte * 1000, true}, {"el nuevo, después", nuevo, despues, true},
	} {
		if final(o, append(cinco(o, antes), acuseDe(r, c.k, o.Tipo, o.ID, c.ms))...) != c.vale {
			t.Errorf("%s: debía ser %v", c.nombre, c.vale)
		}
	}
	cuatro := cinco(o, antes)[:4]
	if final(o, append(cuatro, acuseDe(r, viejo, o.Tipo, o.ID, antes), acuseDe(r, nuevo, o.Tipo, o.ID, despues))...) {
		t.Fatal("dos titulares del mismo puesto son un solo voto")
	}
	// Un recibo hecho después de dejar la silla: ponerle una hora de cuando la tenía no sirve, porque a esa
	// hora ese trabajo no existía.
	p := r.Leer(n.Recibo(desde+1, 1))
	ms := g.InicioTurno(desde+1)*1000 + 500
	if !final(p, append(cinco(p, ms), acuseDe(r, nuevo, p.Tipo, p.ID, ms))...) {
		t.Fatal("con el titular de verdad es final")
	}
	if final(p, append(cinco(p, ms), acuseDe(r, viejo, p.Tipo, p.ID, corte*1000-1))...) {
		t.Fatal("un acuse con la hora cambiada no puede contar")
	}
	// Lo mismo si los seis se ponen de acuerdo: ninguna hora anterior al turno vale.
	var seis []tipos.Sobre
	for i := range 6 {
		seis = append(seis, r.Acuse(i, p.Tipo, p.ID, corte*1000-1))
	}
	if final(p, seis...) {
		t.Fatal("seis antiguos titulares no pueden dar por bueno el trabajo de hoy")
	}
	// Y los repasos: antes de su sorteo no existe ninguno.
	d := r.Leer(r.Repaso(r.Nodo("m").K, tipos.TDictamen, p, 0, 0, libro.Bien))
	if final(d, append(cinco(d, g.Comienzo(d)), acuseDe(r, r.Puestos[6], d.Tipo, d.ID, g.Comienzo(d)-1))...) {
		t.Fatal("un repaso no puede llegar antes de su sorteo")
	}
	if !final(d, append(cinco(d, g.Comienzo(d)), acuseDe(r, r.Puestos[6], d.Tipo, d.ID, g.Comienzo(d)))...) {
		t.Fatal("en la primera milésima posible, sí")
	}
}

// Un relevo por mayoría cambia varias sillas en el mismo segundo: dos se cruzan, una se renueva y otra cambia de persona. En ningún
// momento tiene nadie dos, ni ninguna.
func TestRelevoPorMayoria(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "mayoría"})
	t0 := r.Reglas.InicioEpoca(5)
	antes := historia(t, r, t0)
	quien := func(i int) common.Address { return antes.Titular(i).Quien }
	nueva := common.Address{0xaa}
	h := historia(t, r, t0+100, libro.CambioSilla{Silla: 0, Desde: t0, Quien: quien(8)}, libro.CambioSilla{Silla: 3, Desde: t0, Quien: quien(3)},
		libro.CambioSilla{Silla: 5, Desde: t0, Quien: nueva}, libro.CambioSilla{Silla: 8, Desde: t0, Quien: quien(0)})
	for _, x := range []struct {
		quien        common.Address
		antes, ahora int // -1 = ninguna
	}{{quien(0), 0, 8}, {quien(8), 8, 0}, {quien(3), 3, 3}, {quien(5), 5, -1}, {nueva, -1, 5}, {quien(1), 1, 1}} {
		for _, y := range []struct {
			unix  int64
			debia int
		}{{t0 - 1, x.antes}, {t0, x.ahora}, {t0 + 100, x.ahora}} {
			i, si := h.De(x.quien, y.unix)
			if si != (y.debia >= 0) || si && i != y.debia {
				t.Fatalf("%s en %d: silla %d (%v), debía ser la %d", x.quien.Hex(), y.unix-t0, i, si, y.debia)
			}
		}
	}
	// Renovar no es cambiar de manos: quien sigue en su puesto ya ha visto los trabajos, y no hay que volver a entregarlos. El suyo sigue
	// siendo el mismo periodo, aunque lo renueven dos veces.
	var l []libro.CambioSilla
	for _, t := range []int64{t0, t0 + 50} {
		for i := range 9 {
			l = append(l, libro.CambioSilla{Silla: i, Desde: t, Quien: quien(i)})
		}
	}
	h = historia(t, r, t0+100, l...)
	if desde, si := h.CambioDeManos(t0 - 1); si {
		t.Fatal(desde, si)
	}
	if p := h.Titular(4); p != antes.Titular(4) || !p.Primero || p.Hasta != libro.SinFin {
		t.Fatalf("%+v", p)
	}
	if h.Numero() != 27 || !h.Empieza(antes) {
		t.Fatal("la lista tiene que guardar todos los cambios, también las renovaciones")
	}
	// Con las nueve en la propuesta solo cuentan los puestos en los que entra otra persona: con cinco no, con seis sí.
	for _, n := range []int{5, 6} {
		l = nil
		for i := range 9 {
			q := quien(i)
			if i < n {
				q = common.Address{0xbb, byte(i)}
			}
			l = append(l, libro.CambioSilla{Silla: i, Desde: t0, Quien: q})
		}
		if desde, si := historia(t, r, t0+100, l...).CambioDeManos(t0 - 1); si != (n == 6) || si && desde != t0 {
			t.Fatalf("con %d nuevos: %d %v", n, desde, si)
		}
	}
}

func TestCambioDeManos(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "relevo"})
	g := r.Reglas
	dia := r.Red.Perfil.Dia
	t0 := g.InicioEpoca(5)
	var mas []libro.CambioSilla
	for i := range 6 {
		mas = append(mas, libro.CambioSilla{Silla: i, Desde: t0 + int64(i), Quien: common.Address{byte(i + 1)}})
	}
	g.PonerSillas(historia(t, r, t0+100, mas[:5]...))
	if _, si := g.Reabierta(1); si || g.EntregaHasta(1) != g.CierreEntrega(1) || g.CuentasDesde(1) != g.Madura(1) {
		t.Fatal("con cuatro titulares de antes no hace falta repetir nada")
	}
	g.PonerSillas(historia(t, r, t0+100, mas...))
	if d, si := g.Reabierta(1); !si || d != t0+5 {
		t.Fatalf("%d %v", d, si)
	}
	if g.EntregaHasta(1) != t0+5+10*dia || g.CuentasDesde(1) != t0+5+12*dia {
		t.Fatal("plazos tras el cambio de manos")
	}
	if g.EntregaHasta(5) != g.CierreEntrega(5) || g.CuentasDesde(5) != g.Madura(5) || g.CuentasDesde(9) != g.Madura(9) {
		t.Fatal("las épocas con plazo de sobra no se retrasan")
	}
	// El plazo de los acuses no cambia nunca: las cuentas ya pagadas salen igual con cualquier historia posterior.
	o := r.Leer(r.Nodo("n").Recibo(func() uint64 { d, _ := g.Turnos(2); return d }(), 1))
	arb := r.Leer(r.Repaso(r.Arbitro, tipos.TArbitraje, o, 0, 0, libro.Bien))
	if p, _ := g.Plazo(arb); p != g.CierreEntrega(2)*1000 {
		t.Fatal("el plazo de un arbitraje no se alarga")
	}
}

// red.json solo es la primera pista: con la historia de la cadena, sus nueve titulares valen desde siempre.
func TestSillasDeRed(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "pista"})
	h, err := libro.SillasDeRed(r.Red)
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Puestos {
		d := redfalsa.Dir(r.Puestos[i])
		if x, ok := h.De(d, 1); !ok || x != i {
			t.Fatal(i)
		}
		if x, ok := historia(t, r, 5).De(d, 1); !ok || x != i {
			t.Fatal("con la cadena, igual que con red.json", i)
		}
	}
	red := r.Red
	red.Puestos = append(red.Puestos[:8:8], red.Puestos[0])
	if _, err := libro.SillasDeRed(red); err == nil {
		t.Fatal("puesto repetido")
	}
	_ = sobre.Dir
}

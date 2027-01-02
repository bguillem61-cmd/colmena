package asiento

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Dos cadenas de la misma carrera (propone.go). Un solo puesto, la semana que va el primero, las firma las dos y enseña una a unos puestos y otra a los demás: antes no se volvía a pagar nada.

// Cada prueba monta sus nueve puestos y no toca nada de las demás: van a la vez, que si no este paquete tardaría demasiado en GitHub.

// partida es una semana en la que pasa eso. Detrás de la del malo va la buena, que conocen todos.
type partida struct {
	*aula
	solo  [9]atomic.Bool // ese puesto no oye a los demás
	mejor carreras.Mejor
	p     []int // los puestos, por su orden de esa semana: el malo es el primero
	buena *falsa.Carrera
	ramas []*falsa.Carrera
	u     []string // de la buena, y de cada rama

	noCuadra   string // de la cadena que pasa por ahí, el programa dice que no cumple las reglas
	enPeticion bool   // mientras contesta a una petición, a un puesto no le da tiempo a comprobar nada
}

// primeraDistinta da los dos apuntes en los que se separan dos cadenas, y cuántos lleva la primera desde ahí.
func primeraDistinta(una, otra string) (a, b string, lleva int, err error) {
	var ls [2][][]byte
	for i, f := range []string{una, otra} {
		x, err := os.ReadFile(f)
		if err != nil {
			return "", "", 0, err
		}
		ls[i] = bytes.Split(bytes.TrimSpace(x), []byte("\n"))
	}
	for i := range min(len(ls[0]), len(ls[1])) {
		x, err := premios.LeerApunte(ls[0][i])
		if err != nil {
			return "", "", 0, err
		}
		y, err := premios.LeerApunte(ls[1][i])
		if err != nil {
			return "", "", 0, err
		}
		if x.ID != y.ID {
			return x.ID, y.ID, len(ls[0]) - i, nil
		}
	}
	return "", "", 0, nil
}

// laRegla es la de la carrera (premios/ramas.py, elegir) cuando nadie de los de antes ha seguido en ninguna de las dos: la de menor primer apunte, y quien ya lleva más de 30 no la deja. Que con el programa de verdad salga eso lo mira
// mejora/enjambre/pruebas/test_dos_cadenas.py.
func laRegla(_ context.Context, _, una, otra string) (bool, error) {
	a, b, lleva, err := primeraDistinta(una, otra)
	return lleva <= 30 && b < a, err
}

// sinTope es la misma sin lo de los 30: todos comparan igual, y siempre se puede preparar otra mejor.
func sinTope(_ context.Context, _, una, otra string) (bool, error) {
	a, b, _, err := primeraDistinta(una, otra)
	return b < a, err
}

var suyas = []string{"suya 1", "suya 2", "suya 3"}

func (y *partida) sirve(c http.Handler) string {
	s := httptest.NewServer(c)
	y.t.Cleanup(s.Close)
	return s.URL
}

func nuevaPartida(t *testing.T, mejor carreras.Mejor, ops ...opcion) *partida {
	t.Helper()
	y := &partida{aula: &aula{}, mejor: mejor}
	y.guardas = func(i int, c *carreras.Config) {
		c.Mejor, c.Dia = y.mejor, time.Duration(perfilPrueba().Dia)*time.Second
		c.Pagado = func(ctx context.Context, id string) string { return y.as[i].UltimoPagado(ctx, id) }
		c.Examinado = func(ctx context.Context, id string) string { return y.as[i].Examinado(ctx, id) }
		comprueba := c.Comprobar
		c.Comprobar = func(ctx context.Context, d string, desde, hasta int64) (carreras.Comprobada, error) {
			if y.enPeticion && ctx.Value(http.ServerContextKey) != nil {
				return carreras.Comprobada{}, context.DeadlineExceeded
			}
			if r, err := premios.Abrir(d, ""); err == nil && y.noCuadra != "" && r.Ultimo() == y.noCuadra {
				return carreras.Comprobada{}, carreras.ErrNoCuadra
			}
			return comprueba(ctx, d, desde, hasta)
		}
		otros := c.Puestos
		c.Puestos = func() []string {
			if y.solo[i].Load() {
				return nil
			}
			return otros()
		}
	}
	y.empieza(t, nil, ops...)
	y.p = y.porSitio(0)
	y.buena = y.anda(y.abreEn("la buena", y.p[1], 0), true, 100, []string{"a", "b", "c"}, .05, .2, .4, .6, .8, .98)
	y.u = []string{y.sirve(y.buena)}
	return y
}

// separa escribe tantas cadenas de la carrera del malo como se digan, con esos pasos cada una desde que se separan, que es enseguida. Lo que entregan en ellas las mismas cuentas a la misma hora se llama igual, y es distinto.
func (y *partida) separa(cuantas, pasos int) {
	tronco := y.anda(y.abreEn("la del malo", y.p[0], 0), false, 300, suyas, .04)
	for g := range cuantas {
		r := tronco.Rama(y.t.TempDir())
		for n := range pasos {
			y.anda(r, n == pasos-1, 300+g, suyas, .05+.9*float64(n)/float64(pasos))
		}
		y.ramas, y.u = append(y.ramas, r), append(y.u, y.sirve(r))
	}
}

// reparte hace la semana, y en la última vuelta cada puesto oye al malo antes que a los demás: a tantos puestos les enseña la primera, a tantos la segunda…
func (y *partida) reparte(grupos ...int) {
	y.t.Helper()
	y.epoca(0, y.nodos(3))
	i := 0
	for g, n := range grupos {
		for range n {
			for y.apagado[i].Load() {
				i++
			}
			y.mesas[i] = []string{y.u[0], y.u[g+1]}
			y.ensenale(i)
			i++
		}
	}
	y.alCorte(0)
}

// ensenale hace que un puesto pregunte a las mesas que le tocan, sin oír a los demás.
func (y *partida) ensenale(i int) {
	y.reloj.mas(time.Millisecond) // en el mismo momento no se pregunta dos veces
	y.solo[i].Store(true)
	defer y.solo[i].Store(false)
	y.g[i].Paso(context.Background())
}

// tienen dice cuántos puestos siguen cada cadena de la carrera del malo.
func (y *partida) tienen() (l []int) {
	for _, r := range y.ramas {
		n := 0
		for i := range y.g {
			if u, ok := y.g[i].La(r.ID); ok && !y.apagado[i].Load() && u.Registros.Ultimo() == r.Ultimo() {
				n++
			}
		}
		l = append(l, n)
	}
	return l
}

func (y *partida) plazo() int64 {
	return y.r.Reglas.CuentasDesde(0) + esperaRegistros(y.r.Red.Perfil.Dia)
}

// publica da vueltas hasta que se publican las cuentas de la semana 0, y dice cuántos segundos después del plazo. Prueba los dos primeros intentos, el último de antes del plazo, y de ahí en adelante esos.
func (y *partida) publica(intentos int) (segundos int64, si bool) {
	intento, paso := int64(y.as[1].t.Intento/time.Second), 8*time.Second
	y.madurar(0)
	for _, x := range [][2]int64{{y.reloj.ahora().Unix(), 2 * intento}, {y.plazo() - intento, (1 + int64(intentos)) * intento}} {
		for y.reloj.en(x[0], 0); y.reloj.ahora().Unix() < x[0]+x[1]; {
			y.pasos(1, paso)
			if f, err := y.mem.Pendiente(context.Background()); err == nil && f.Hay && f.Informe.Epoca == 0 {
				return y.reloj.ahora().Add(-paso).Unix() - y.plazo(), true
			}
		}
	}
	return 0, false
}

// encendidos son las direcciones de los puestos que contestan.
func (y *partida) encendidos() (l []string) {
	for i := range y.srv {
		if !y.apagado[i].Load() {
			l = append(l, y.srv[i].URL)
		}
	}
	return l
}

// propone hace que a un puesto le toque, y dice cuántos firman lo suyo, contándose él, y qué dicen los demás. No se publica.
func (y *partida) propone(i int) (n int, porque []string) {
	y.t.Helper()
	ctx, a := context.Background(), y.as[i]
	for proponente(0, a.intento(0, y.reloj.ahora().Unix())) != i {
		y.reloj.mas(a.t.Intento)
	}
	m, err := a.calcularMias(ctx, 0)
	if err != nil {
		y.t.Fatal(err)
	}
	firmas, _, porque, err := a.reunirFirmas(ctx, y.propuesta(i, m), informeDe(m.Cuentas, false))
	if err != nil {
		y.t.Fatal(err)
	}
	return cuantas(firmas), porque
}

// propuesta son esas cuentas, propuestas por ese puesto ahora.
func (y *partida) propuesta(i int, m mias) tipos.Sobre {
	y.t.Helper()
	a := y.as[i]
	s, err := sobre.Cerrar(a.c.Clave, tipos.TPropuesta, tipos.Propuesta{V: 1, Red: a.r.TextoRed(), Epoca: 0, Intento: a.intento(0, y.reloj.ahora().Unix()), Finales: m.ids, Cargados: m.cargados, Ensenado: m.ensenado,
		U: m.Unidades.String(), Uso: m.Uso.String(), Raiz: hex.EncodeToString(m.Raiz[:]), Datos: hex.EncodeToString(m.Datos[:])})
	if err != nil {
		y.t.Fatal(err)
	}
	return s
}

// Ataque: cinco puestos con una cadena y cuatro con otra, o tres grupos. Hasta que pasa el plazo no cambia nada; en cuanto pasa, las paga el primero al que le toca, sin que nadie firme nada a mano, y los nueve acaban con las mismas cuentas.
func TestDosCadenasDeUnaCarreraNoParanLosPagos(t *testing.T) {
	t.Parallel()
	for _, grupos := range [][]int{{5, 4}, {3, 3, 2}} {
		y := nuevaPartida(t, laRegla)
		y.separa(len(grupos), 40)
		if len(grupos) == 3 { // el malo no está: con los otros ocho basta
			y.apagado[y.p[0]].Store(true)
		}
		y.reparte(grupos...)
		if l := y.tienen(); !slices.Equal(l, grupos) {
			t.Fatalf("la prueba no empieza como tiene que empezar: cada grupo con la suya, y están %v", l)
		}
		tarda, si := y.publica(3)
		if !si || tarda < 0 || tarda > 2*int64(y.as[1].t.Intento/time.Second) {
			t.Fatalf("%v: publicadas %v, a los %d s del plazo. %v", grupos, si, tarda, y.tienen())
		}
		y.hastaPagada(0, 60)
		r := y.iguales(0)
		if r.Ensenado == nil || r.Ensenado.Carrera != y.ramas[0].ID || r.Ensenado.T == 0 || !slices.ContainsFunc(y.ramas, func(c *falsa.Carrera) bool { return c.Ultimo() == r.Ensenado.Ultimo }) {
			t.Fatalf("%v: se paga %+v", grupos, r.Ensenado)
		}
		// Ya pagada, todos se quedan con esa. Y a quien repite las cuentas desde fuera le salen, aunque el primero al que le pregunta siga enseñando otra.
		y.pasos(2, time.Second)
		for i := range y.as {
			if u, _ := y.g[i].La(y.ramas[0].ID); !y.apagado[i].Load() && u.Registros.Ultimo() != r.Ensenado.Ultimo {
				t.Errorf("%v: pagada una, el puesto %d sigue la otra", grupos, i+1)
			}
		}
		i := slices.IndexFunc(y.srv[:], func(s *httptest.Server) bool { return s.URL == y.encendidos()[0] })
		y.enSuPuerta(i, y.ramas[slices.IndexFunc(y.ramas, func(c *falsa.Carrera) bool { return c.Ultimo() != r.Ensenado.Ultimo })])
		c, err := y.fuera(nil, y.encendidos()...).Epoca(t.Context(), 0)
		if err != nil || !c.Coincide || c.SinMirar != "" || len(c.Avisos) > 0 {
			t.Errorf("%v: desde fuera sale %+v %v", grupos, c, err)
		}
		t.Logf("%v: publicada %d s después del plazo, que son %d; un intento dura %v", grupos, tarda, esperaRegistros(y.r.Red.Perfil.Dia), y.as[1].t.Intento)
	}
}

// Le toque a quien le toque de los honrados, le firman los demás; y antes del plazo, solo los que tienen la misma cadena.
func TestPasadoElPlazoCualquieraLoArregla(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.separa(2, 40)
	y.reparte(5, 4)
	y.madurar(0)
	for i := range y.as {
		quiero := 5
		if i >= 5 {
			quiero = 4
		}
		if y.reloj.ahora().Unix() >= y.plazo() {
			t.Fatal("el plazo de la prueba no da para que proponga cada uno una vez")
		}
		if n, porque := y.propone(i); n != quiero || !strings.Contains(fmt.Sprint(porque), "y que es la buena, no pasa por el último apunte") {
			t.Errorf("antes del plazo, al puesto %d le firman %d: %v", i+1, n, porque)
		}
	}
	y.reloj.en(y.plazo(), 0)
	for i := range y.as {
		if n, porque := y.propone(i); n != 9 {
			t.Errorf("pasado el plazo, al puesto %d le firman %d: %v", i+1, n, porque)
		}
	}
	if l := y.tienen(); !slices.Equal(l, []int{5, 4}) {
		t.Errorf("la que sigue cada uno no cambia por lo que propongan: %v", l)
	}
}

// escalera prepara muchas cadenas del malo, cada una mejor que la anterior. Todos empiezan con la peor, y cada vez que alguien propone, a cinco puestos les enseña la siguiente justo antes de que lo miren: con cinco, a quien propone no le quedan seis
// aunque sea uno de ellos. Dice cuántas lleva enseñadas.
func (y *partida) escalera(hay int) (van func() int) {
	tronco := y.anda(y.abreEn("la del malo", y.p[0], 0), false, 300, suyas, .04)
	type peldano struct {
		id string
		c  *falsa.Carrera
	}
	var l []peldano
	for g := range hay {
		c := tronco.Rama(y.t.TempDir())
		id, _ := c.Paso(y.ms(0, .1), false, y.hacen(300+g, suyas...))
		y.anda(c, true, 300, suyas, .5, .95)
		l = append(l, peldano{id, c})
	}
	slices.SortFunc(l, func(a, b peldano) int { return cmp.Compare(b.id, a.id) })
	y.ramas, y.u = []*falsa.Carrera{l[0].c}, append(y.u, y.sirve(l[0].c))
	y.reparte(9)
	var mu sync.Mutex
	vistas := map[string]string{} // por propuesta, la que se enseña
	sube := func(j int, que []byte) {
		mu.Lock()
		u, ya := vistas[sobre.ID(que)]
		if n := len(vistas) + 1; !ya && n < len(l) {
			u = y.sirve(l[n].c)
			vistas[sobre.ID(que)] = u
		}
		mu.Unlock()
		y.mesas[j] = []string{u}
		y.ensenale(j)
	}
	for j := range 5 {
		h := *y.mano[j].Load()
		var z http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/propuestas" {
				b := new(bytes.Buffer)
				b.ReadFrom(r.Body)
				sube(j, b.Bytes())
				r.Body = io.NopCloser(b)
			}
			h.ServeHTTP(w, r)
		})
		y.mano[j].Store(&z)
	}
	return func() int { mu.Lock(); defer mu.Unlock(); return len(vistas) }
}

// Ataque, «la escalera». Con una regla que solo compare las cadenas no se acaba nunca; pasado el plazo se paga en el primer intento. Y también si comprobar una tarda más que una petición: con la que cada uno iba a pagar se queda aunque le enseñen otra mejor, y los
// demás la acaban de comprobar aparte.
func TestLaEscaleraNoParaLosPagos(t *testing.T) {
	t.Parallel()
	for _, tarda := range []bool{false, true} {
		y := nuevaPartida(t, sinTope)
		y.enPeticion = tarda
		hay := 70
		van := y.escalera(hay)
		segundos, si := y.publica(6)
		if !si || segundos < 0 || segundos > 2*int64(y.as[1].t.Intento/time.Second) {
			t.Fatalf("comprobar tarda=%v: publicadas %v, a los %d s del plazo, con %d cadenas enseñadas", tarda, si, segundos, van())
		}
		if van() < 6 || van() >= hay-1 {
			t.Errorf("la prueba no dice nada: ha enseñado %d cadenas de %d", van(), hay)
		}
		y.hastaPagada(0, 60)
		y.iguales(0)
		t.Logf("comprobar tarda=%v: con %d cadenas enseñadas, publicada %d s después del plazo", tarda, van(), segundos)
	}
}

// Lo que un puesto deja dicho al pasar el plazo no cambia, aunque antes de que le toque le enseñen cada vez otra cadena mejor y se pase a ella. Comprobar una no cabe en una petición: si propusiera la que sigue en cada momento, los demás no tendrían nunca
// comprobada la que les toca firmar.
func TestPasadoElPlazoCadaPuestoDiceSiempreLoMismo(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, sinTope)
	y.enPeticion = true
	ctx, quien := t.Context(), y.p[2]
	tronco := y.anda(y.abreEn("la del malo", y.p[0], 0), false, 300, suyas, .04)
	primeros := map[*falsa.Carrera]string{}
	for g := range 4 {
		c := tronco.Rama(t.TempDir())
		primeros[c], _ = c.Paso(y.ms(0, .1), false, y.hacen(300+g, suyas...))
		y.ramas = append(y.ramas, y.anda(c, true, 300, suyas, .5, .95))
	}
	slices.SortFunc(y.ramas, func(a, b *falsa.Carrera) int { return cmp.Compare(primeros[b], primeros[a]) }) // de peor a mejor
	y.epoca(0, y.nodos(3))
	y.reloj.en(y.plazo(), 0)
	for i := range y.as {
		y.mesas[i] = []string{y.u[0], y.sirve(y.ramas[0])}
		if i != quien { // estos no conocen la suya
			y.mesas[i] = y.mesas[i][:1]
		}
		y.ensenale(i)
	}
	if n, _ := y.propone(quien); n >= tipos.Quorum {
		t.Fatalf("la prueba no dice nada: comprobarla cabe en una petición, y a la primera le firman %d", n)
	}
	for _, c := range y.ramas[1:] {
		for _, a := range y.as { // lo que no dio tiempo se acaba aparte
			a.pasoEnsenar(ctx)
		}
		y.mesas[quien] = []string{y.sirve(c)}
		y.ensenale(quien)
		if u, _ := y.g[quien].La(c.ID); u.Registros.Ultimo() != c.Ultimo() {
			t.Fatal("la prueba no dice nada: el puesto no se pasa a la otra")
		}
		if n, porque := y.propone(quien); n != tipos.NumPuestos {
			t.Errorf("le firman %d: %v", n, porque)
		}
	}
}

// Con seis puestos en una y tres en la otra, las seis firmas se juntan enseguida y los otros tres las vetan: eso es como siempre. Pasado el plazo ya no: firman los nueve, y con ocho no se puede vetar.
func TestSeisPuestosConUnaCadenaYTresConOtra(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.separa(2, 40)
	y.reparte(6, 3)
	y.madurar(0)
	for y.reloj.ahora().Unix() < y.plazo()-1 { // sin saltos: el veto tiene su plazo
		y.pasos(1, 6*time.Second)
	}
	van, err := y.mem.Vetos(t.Context(), 0)
	if err != nil || van < 2 {
		t.Fatalf("antes del plazo las vetan, y van %d vetos (%v)", van, err)
	}
	y.hastaPagada(0, 60)
	if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Carrera != y.ramas[0].ID {
		t.Errorf("se paga %+v", r.Ensenado)
	}
	v, err := y.mem.Vetos(t.Context(), 0)
	if err != nil || v > van+1 { // el que ya estuviera en marcha
		t.Errorf("pasado el plazo las siguen vetando: van %d, y antes %d (%v)", v, van, err)
	}
	t.Logf("vetos antes del plazo: %d; al pagarse: %d, %d s después del plazo", van, v, y.reloj.ahora().Unix()-y.plazo())
}

// Las cuentas que se publican así no las veta quien estaba apagado y tiene la otra cadena: las mira como las miraron los que firmaron. Aunque el reloj de estos fuera un poco por delante del de la cadena, y según ella se publicaran antes del plazo.
func TestQuienVuelveNoVetaLasCuentasConLaOtraCadena(t *testing.T) {
	t.Parallel()
	for _, delante := range []time.Duration{0, 10 * time.Second} {
		y := nuevaPartida(t, laRegla)
		y.separa(2, 40)
		y.reparte(5, 4) // al pasar el plazo le toca a uno de los cinco
		for i := range y.as {
			if y.desfase[i] = delante; i >= 6 {
				y.desfase[i] = 0
				y.apagado[i].Store(true)
			}
		}
		if s, si := y.publica(3); !si || (s < 0) != (delante > 0) {
			t.Fatalf("con seis encendidos y su reloj %v por delante: publicadas %v, a los %d s del plazo", delante, si, s)
		}
		for i := 6; i < 9; i++ {
			if u, _ := y.g[i].La(y.ramas[1].ID); u.Registros.Ultimo() != y.ramas[1].Ultimo() {
				t.Fatal("la prueba no empieza como tiene que empezar: los que vuelven tienen la otra")
			}
			y.apagado[i].Store(false)
		}
		y.hastaPagada(0, 60)
		if v, err := y.mem.Vetos(t.Context(), 0); err != nil || v != 0 {
			t.Errorf("su reloj %v por delante: las han vetado %d veces (%v)", delante, v, err)
		}
		if r := y.iguales(0); r.Ensenado.Ultimo != y.ramas[0].Ultimo() {
			t.Errorf("se paga %+v", r.Ensenado)
		}
	}
}

// La semana de después es honrada, y quien la abrió partió de la cadena que tenía él. Se pague la que se pague, los nueve la examinan y quien enseñó en ella cobra, sin esperar al plazo.
func TestLaSemanaDeDespuesDeDosCadenasCobra(t *testing.T) {
	t.Parallel()
	pagadas := map[bool]bool{}
	for sigue := range 2 {
		y := nuevaPartida(t, laRegla)
		ctx := t.Context()
		y.separa(2, 40)
		y.reparte(5, 4)
		abre := 1 + 5*sigue // uno de los que tienen esa
		for abre == y.p[0] {
			abre++
		}
		d := y.ramas[sigue].TrasAbierta(t.TempDir(), "la siguiente", y.r.Puestos[abre], 41, y.ms(0, .99))
		for i, f := range []float64{.01, .3, .6, .98} {
			d.Paso(y.ms(1, f), i == 3, y.hacen(100, "a", "b"))
		}
		u := y.sirve(d)
		for i := range y.mesas {
			y.mesas[i] = append(y.mesas[i], u)
		}
		y.pasos(8, 4*time.Second)
		for i, a := range y.as {
			if e, err := a.ParaExaminar(ctx, 1, y.r.Reglas.FinEpoca(1)+y.r.Red.Perfil.Dia); err != nil || e == nil || e.Carrera != d.ID {
				t.Errorf("sigue la %d: el puesto %d examina %+v (%v)", sigue+1, i+1, e, err)
			}
		}
		if l := y.tienen(); !slices.Equal(l, []int{5, 4}) {
			t.Errorf("por eso nadie cambia la que sigue: %v", l)
		}
		if _, si := y.publica(3); !si {
			t.Fatal("la primera no se paga")
		}
		y.hastaPagada(0, 60)
		era := y.iguales(0).Ensenado.Ultimo == y.ramas[sigue].Ultimo()
		pagadas[era] = true
		y.cerrar(4) // lo que se guarda al lado sigue ahí al volver a encenderse
		y.abrir(4)
		y.madurar(1)
		for f := (cadena.Pendiente{}); !f.Hay && y.reloj.ahora().Unix() < y.r.Reglas.CuentasDesde(1)+esperaRegistros(y.r.Red.Perfil.Dia); f, _ = y.mem.Pendiente(ctx) {
			y.pasos(1, 4*time.Second)
		}
		if y.reloj.ahora().Unix() >= y.r.Reglas.CuentasDesde(1)+esperaRegistros(y.r.Red.Perfil.Dia) {
			t.Errorf("sigue la %d: ha tenido que pasar el plazo", sigue+1)
		}
		y.hastaPagada(1, 60)
		if r := y.iguales(1); r.Ensenado == nil || r.Ensenado.Carrera != d.ID || len(r.Ensenado.Cuentas) != 2 || r.Ensenado.T == 0 {
			t.Errorf("sigue la %d, que es la que se paga=%v: la semana siguiente se paga %+v", sigue+1, era, r.Ensenado)
		}
		c, err := y.fuera(nil).Epoca(ctx, 1)
		if err != nil || !c.Coincide || c.SinMirar != "" || len(c.Avisos) > 0 {
			t.Errorf("sigue la %d: desde fuera sale %+v %v", sigue+1, c, err)
		}
	}
	if len(pagadas) != 2 {
		t.Error("la prueba no dice nada: tiene que seguir una vez a la que se paga y otra a la que no")
	}
}

// Si la nota aprobada es de una de las dos, manda esa: todos se pasan a ella, y no hay que esperar al plazo.
func TestConNotaMandaLaCadenaQueSeExamino(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	p := &publicos{m: map[string][]byte{}}
	y.conNotas(p)
	y.separa(2, 40)
	y.reparte(5, 4)
	y.aprobarNota(p, 0, y.ramas[1], 0, 0, 0)
	// La semana de después partió de la otra, y se examina igual: no hace falta que antes se pague esta.
	d := y.ramas[0].TrasAbierta(t.TempDir(), "la siguiente", y.r.Puestos[y.p[2]], 41, y.ms(0, .99))
	for i, f := range []float64{.01, .3, .6, .98} {
		d.Paso(y.ms(1, f), i == 3, y.hacen(100, "a", "b"))
	}
	u := y.sirve(d)
	for i := range y.mesas {
		y.mesas[i] = append(y.mesas[i], u)
	}
	y.pasos(8, 4*time.Second)
	if l := y.tienen(); !slices.Equal(l, []int{0, 9}) {
		t.Errorf("no se pasan todos a la de la nota: %v", l)
	}
	for i, a := range y.as {
		if e, err := a.ParaExaminar(t.Context(), 1, y.r.Reglas.FinEpoca(1)+y.r.Red.Perfil.Dia); err != nil || e == nil || e.Carrera != d.ID {
			t.Errorf("de la semana siguiente, el puesto %d examina %+v (%v)", i+1, e, err)
		}
	}
	y.madurar(0)
	y.hastaPagada(0, 60)
	if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != y.ramas[1].Ultimo() || r.Ensenado.Nota == "" {
		t.Errorf("se paga %+v", r.Ensenado)
	}
	if y.reloj.ahora().Unix() >= y.plazo() {
		t.Error("ha hecho esperar a la semana")
	}
}

// conLa es la propuesta que haría un puesto malo con una de sus cadenas: las cuentas están bien hechas.
func (y *partida) conLa(malo int, c *falsa.Carrera) tipos.Sobre {
	y.t.Helper()
	ctx, a := context.Background(), y.as[malo]
	l, ids, err := a.misCerrados(0)
	if err != nil {
		y.t.Fatal(err)
	}
	m := mias{ids: ids, ensenado: &tipos.Ensenado{Carrera: c.ID, Ultimo: c.Ultimo()}}
	if m.cargados, err = a.leerCargados(ctx, 0, l); err != nil {
		y.t.Fatal(err)
	}
	y.mesas[malo] = []string{y.sirve(c)}
	z := y.g[malo]
	if _, ok := z.La(c.ID); !ok {
		y.ensenale(malo)
	}
	if _, ok := z.Con(c.ID, c.Ultimo()); !ok {
		if err := z.TraerAlLado(ctx, y.puertaDe(c), c.ID, c.Ultimo()); err != nil {
			y.t.Fatal(err)
		}
	}
	if err := z.Completar(ctx, y.puertaDe(c), c.ID, c.Ultimo(), y.ms(0, 0), y.ms(0, 1)); err != nil {
		y.t.Fatal(err)
	}
	if _, err := z.Semana(ctx, c.ID, c.Ultimo(), y.ms(0, 0), y.ms(0, 1)); err != nil {
		y.t.Fatal(err)
	}
	x, err := a.laDicha(ctx, 0, c.ID, c.Ultimo(), nil)
	if err != nil {
		y.t.Fatal(err)
	}
	if m.Cuentas, err = a.calcular(ctx, 0, l, m.cargados, x.ensenanza()); err != nil {
		y.t.Fatal(err)
	}
	return y.propuesta(malo, m)
}

// puertaDe es la de un puesto que enseña esa cadena: contesta a lo mismo que su mesa, con otra dirección delante.
func (y *partida) puertaDe(c *falsa.Carrera) string {
	return y.sirve(http.StripPrefix("/v1/carrera/"+c.ID, c))
}

// enSuPuerta hace que un puesto enseñe esas cadenas, y ninguna otra de las mismas carreras.
func (y *partida) enSuPuerta(i int, cs ...*falsa.Carrera) {
	h := y.as[i].Rutas()
	var z http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range cs {
			if c != nil && strings.HasPrefix(r.URL.Path, "/v1/carrera/"+c.ID) {
				http.StripPrefix("/v1/carrera/"+c.ID, c).ServeHTTP(w, r)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
	y.mano[i].Store(&z)
}

func (y *partida) leToca(i int) {
	for proponente(0, y.as[i].intento(0, y.reloj.ahora().Unix())) != i {
		y.reloj.mas(y.as[i].t.Intento)
	}
}

// El malo es el primero al que le toca pasado el plazo, y propone una cadena a cada mitad. Pierde su intento, y el siguiente honrado las paga. Con dos malos, dos intentos. Y por lo que proponga uno, cada puesto mira unas pocas cadenas suyas y ya está.
func TestElMaloProponeUnaCadenaACadaMitad(t *testing.T) {
	t.Parallel()
	for _, malos := range []int{1, 2} {
		y := nuevaPartida(t, laRegla)
		y.separa(4, 40)
		ctx := t.Context()
		y.quieto[y.p[0]].Store(true) // no hace nada de lo que hace el programa
		if malos == 2 {
			y.quieto[y.p[8]].Store(true)
		}
		y.reparte(5, 4)
		y.reloj.en(y.plazo(), 0)
		for k := range malos {
			malo := y.p[8*k]
			y.leToca(malo)
			firman := map[int]int{}
			var s [2]tipos.Sobre
			for m := range 2 {
				s[m] = y.conLa(malo, y.ramas[2*k+m])
			}
			for j := range y.as {
				if j != y.p[0] && j != y.p[8] {
					y.enSuPuerta(malo, y.ramas[2*k+j%2])
					if _, err := y.as[j].FirmarPropuesta(ctx, s[j%2], false); err == nil {
						firman[j%2]++
					} else {
						t.Errorf("el puesto %d no firma: %v", j+1, err)
					}
				}
			}
			if firman[0]+1 >= tipos.Quorum || firman[1]+1 >= tipos.Quorum {
				t.Fatalf("la prueba no dice nada: le firman %v", firman)
			}
		}
		t0 := y.reloj.ahora()
		tarda := time.Duration(0)
		for range 12 {
			y.pasos(1, 8*time.Second)
			if f, _ := y.mem.Pendiente(ctx); f.Hay {
				tarda = y.reloj.ahora().Sub(t0)
				break
			}
		}
		if tarda == 0 || tarda > 3*y.as[1].t.Intento {
			t.Errorf("con %d malos, tarda %v en publicarse", malos, tarda)
		}
		for i := range y.quieto {
			y.quieto[i].Store(false)
		}
		y.hastaPagada(0, 60)
		y.iguales(0)
	}
	// Una cadena nueva cada vez.
	y := nuevaPartida(t, laRegla)
	y.separa(maxCadenas+3, 31)
	y.reparte(9)
	y.reloj.en(y.plazo(), 0)
	malo, bien := y.p[0], 0
	y.leToca(malo)
	for _, c := range y.ramas[1:] {
		y.enSuPuerta(malo, c)
		if _, err := y.as[y.p[3]].FirmarPropuesta(t.Context(), y.conLa(malo, c), false); err == nil {
			bien++
		} else if !strings.Contains(err.Error(), "demasiadas cadenas distintas") {
			t.Error(err)
		}
	}
	if bien != maxCadenas {
		t.Errorf("le comprueban %d cadenas, y son %d como mucho", bien, maxCadenas)
	}
	if n, porque := y.propone(y.p[5]); n != 9 {
		t.Errorf("y a los demás les firman igual: %d, %v", n, porque)
	}
}

// Quien propone no da su cadena: si la tiene otro, se coge de él; si no, no se firma, y el siguiente las paga.
func TestQuienProponeNoDaSuCadena(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.separa(3, 40)
	y.reparte(5, 4)
	ctx, malo := t.Context(), y.p[0]
	y.reloj.en(y.plazo(), 0)
	y.leToca(malo)
	suya, sola := y.conLa(malo, y.ramas[1]), y.conLa(malo, y.ramas[2])
	h := *y.mano[malo].Load()
	var calla http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/carrera/") {
			panic(http.ErrAbortHandler)
		}
		h.ServeHTTP(w, r)
	})
	y.mano[malo].Store(&calla)
	otro := 0
	for otro == malo {
		otro++
	}
	if _, err := y.as[otro].FirmarPropuesta(ctx, suya, false); err != nil {
		t.Error("la tienen otros cuatro puestos: ", err)
	}
	if _, err := y.as[otro].FirmarPropuesta(ctx, sola, false); err == nil || !strings.Contains(err.Error(), "no consigue comprobar") {
		t.Error("firma una que no ha visto: ", err)
	}
	if n, porque := y.propone(y.p[4]); n != 9 {
		t.Errorf("al siguiente le firman %d: %v", n, porque)
	}
}

// De la carrera que va antes cinco tienen una cadena larga, y para ellos es la primera, y cuatro otra que no llega a un DIA, o que no tienen entera, o que no cumple las reglas, o en la que no trabajó nadie: para ellos la primera es la buena. A lo de estos cuatro no le
// firman seis, y nadie les hace cambiar. A lo de los otros cinco, los nueve: se paga en cuanto le toca a uno.
func TestDeLaQueVaAntesUnosTienenUnaCadenaQueNoSePuedePagar(t *testing.T) {
	t.Parallel()
	for _, que := range []string{"corta", "sin lo que escribieron", "no cuadra", "sin trabajo"} {
		y := nuevaPartida(t, laRegla)
		ctx, tronco := t.Context(), y.abreEn("la del malo", y.p[0], 0)
		if que != "sin trabajo" {
			y.anda(tronco, false, 300, suyas, .01)
		} else {
			tronco.Paso(y.ms(0, .01), false, nil)
		}
		larga, otra := tronco.Rama(t.TempDir()), tronco.Rama(t.TempDir())
		for n := range 40 {
			f := .02 + .97*float64(n)/40
			y.anda(larga, n == 39, 300, suyas, f)
			switch que {
			case "corta":
				y.anda(otra, n == 39, 301, suyas, .02+.05*float64(n)/40)
			case "sin trabajo":
				otra.Paso(y.ms(0, f), n == 39, nil)
			default:
				y.anda(otra, n == 39, 301, suyas, f)
			}
		}
		y.ramas = []*falsa.Carrera{larga, otra}
		y.u = append(y.u, y.sirve(larga), y.sirve(otra))
		switch que {
		case "sin lo que escribieron":
			y.u[2] = mesaQueEsconde(t, otra)
		case "no cuadra":
			y.noCuadra = otra.Ultimo()
		}
		y.reparte(5, 4)
		y.reloj.en(y.plazo(), 0)
		for i, a := range y.as {
			a.pasoEnsenar(ctx)
			if l, err := a.elegir(ctx, 0); err != nil || l.x == nil || (l.x.Carrera == larga.ID) != (i < 5) {
				t.Errorf("%s: la prueba no empieza como tiene que empezar: el puesto %d paga %+v (%v)", que, i+1, l.x, err)
			}
		}
		for i := range y.as {
			if n, porque := y.propone(i); i < 5 && n != 9 || i >= 5 && n >= tipos.Quorum {
				t.Errorf("%s: al puesto %d le firman %d: %v", que, i+1, n, porque)
			}
		}
		t0 := y.reloj.ahora()
		for y.leToca(5); ; y.pasos(1, 8*time.Second) { // con los cuatro por delante
			if f, _ := y.mem.Pendiente(ctx); f.Hay {
				break
			} else if y.reloj.ahora().Sub(t0) > 2*9*y.as[0].t.Intento {
				t.Fatalf("%s: en una vuelta de los nueve no se publica", que)
			}
		}
		y.hastaPagada(0, 60)
		if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != larga.Ultimo() {
			t.Errorf("%s: se paga %+v", que, r.Ensenado)
		}
	}
}

// Comprobar una semana de verdad puede tardar más que un intento. Lo que no da tiempo a mirar mientras otro propone se acaba aparte, y vale para la vez siguiente. Y aunque el malo alargue su carrera antes de cada vuelta, con pasos con fecha de
// entonces, lo que propone cada uno no cambia: si no, habría que volver a comprobarla siempre.
func TestSiComprobarTardaMasQueUnIntentoTambienSePaga(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.enPeticion = true
	tronco := y.anda(y.abreEn("la del malo", y.p[0], 0), false, 300, suyas, .04)
	for g := range 2 {
		r := tronco.Rama(t.TempDir())
		for n := range 40 {
			y.anda(r, false, 300+g, suyas, .05+.8*float64(n)/40)
		}
		y.ramas, y.u = append(y.ramas, r), append(y.u, y.sirve(r))
	}
	y.reparte(5, 4)
	f := .9
	y.alPaso = func() {
		if y.reloj.ahora().Unix() > y.plazo() {
			for g, r := range y.ramas {
				y.anda(r, false, 300+g, suyas, f)
			}
			f += .0001
		}
	}
	tarda, si := y.publica(18)
	if !si || tarda < 0 {
		t.Fatalf("publicadas %v, a los %d s del plazo", si, tarda)
	}
	y.alPaso = nil
	y.hastaPagada(0, 60)
	y.iguales(0)
	t.Logf("si en una petición no da tiempo a comprobarla, se publica %d s después del plazo: a los %d intentos", tarda, 1+tarda/int64(y.as[1].t.Intento/time.Second))
}

// Con menos de 30 pasos desde que se separan, los puestos se ponen de acuerdo solos y no hay que esperar a nada. Aunque en las dos se llamen igual cosas distintas.
func TestDosCadenasCortasConLosMismosNombres(t *testing.T) {
	t.Parallel()
	y := nuevaPartida(t, laRegla)
	y.separa(2, 20)
	y.reparte(5, 4)
	y.pasos(2, 4*time.Second)
	if l := y.tienen(); !slices.Contains(l, 9) {
		t.Fatalf("no acaban todos en la misma: %v", l)
	}
	y.madurar(0)
	y.hastaPagada(0, 60)
	if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Carrera != y.ramas[0].ID || y.reloj.ahora().Unix() >= y.plazo() {
		t.Errorf("se paga %+v", r.Ensenado)
	}
}

// De una aspirante solo se paga con nota, y hasta lo que se examinó: la cadena que vale es la que pasa por ahí, y los puestos que tienen la otra se pasan a ella. Y si no llegaran a saberlo, pasado el plazo la semana se cierra sin ella.
func TestDosCadenasDeUnaAspirante(t *testing.T) {
	t.Parallel()
	for _, mira := range []bool{true, false} {
		ia := falsa.IA("una")
		x, p, red, u0 := enLaSemana7(t, nil, nil, ia)
		x.mira = mira
		sirve := func(c *falsa.Carrera) string { s := httptest.NewServer(c); t.Cleanup(s.Close); return s.URL }
		una := falsa.De(ia, t.TempDir(), "la suya", x.alumno("quien ataca"), "")
		una.Paso(x.ms(7, .1), false, []falsa.Aporte{{Quien: x.alumno("b"), Fichas: 50, Por: x.alumno("d")}, {Quien: x.alumno("d"), Fichas: 250, Por: x.alumno("b")}})
		otra := una.Rama(t.TempDir())
		for n := range 40 {
			f := .15 + .8*float64(n)/40
			una.Paso(x.ms(7, f), n == 39, []falsa.Aporte{{Quien: x.alumno("b"), Fichas: 10, Por: x.alumno("d")}})
			otra.Paso(x.ms(7, f), n == 39, []falsa.Aporte{{Quien: x.alumno("b"), Fichas: 12, Por: x.alumno("d")}})
		}
		u1, u2 := sirve(una), sirve(otra)
		for i := range x.mesas {
			if x.mesas[i] = []string{u0, u1}; i >= 5 {
				x.mesas[i] = []string{u0, u2}
			}
		}
		x.reloj.en(max(x.r.Reglas.FinEpoca(7)+1, x.reloj.ahora().Unix()), 0)
		for i := range x.as { // cada cual, lo que le enseña su mesa, antes de que se copien unos a otros
			x.apagado[i].Store(true)
		}
		for i := range x.as {
			x.as[i].pasoEnsenar(t.Context())
		}
		for i := range x.as {
			x.apagado[i].Store(false)
		}
		for i, a := range x.as {
			if u, _ := a.c.Carreras.La(una.ID); (u.Registros.Ultimo() == otra.Ultimo()) != (i >= 5) {
				t.Fatalf("la prueba no empieza como tiene que empezar: el puesto %d", i+1)
			}
		}
		x.aprobarNota(p, 7, red, 4000, 0, 0)
		x.aprobarNota(p, 7, una, 6500, 7200, 50)
		x.alCorte(7)
		x.alDia(7)
		x.madurar(7)
		x.pasos(6, 4*time.Second)
		if f, _ := x.mem.Pendiente(t.Context()); !f.Hay && !mira {
			x.reloj.en(max(x.as[0].esperoHasta(7)+1, x.reloj.ahora().Unix()), 0)
		}
		x.hastaPagada(7, 60)
		r := x.iguales(7)
		if r.Ensenado == nil || r.Ensenado.Carrera != red.ID || (r.Aspirante != nil) != mira || mira && r.Aspirante.Ultimo != una.Ultimo() {
			t.Errorf("sabiendo cuál se examinó=%v: se paga %+v y %+v", mira, r.Ensenado, r.Aspirante)
		}
		if mira && x.reloj.ahora().Unix() >= x.as[0].esperoHasta(7) {
			t.Error("ha hecho esperar a la semana")
		}
	}
}

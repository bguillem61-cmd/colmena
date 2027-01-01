package asiento

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// Cómo cobrar sin enseñar, quitarle a otros lo suyo o parar los pagos con una aspirante. Cada prueba es un intento que antes salía.

// Con cuentas nuevas y trabajo inventado se abre otra carrera de la misma aspirante, para examinarse y cobrar en lugar de la buena; y con una sola cuenta que sí enseñaba antes, tres aspirantes más, para llenar
// los sitios del examen.
func TestNadieSuplantaNiTapaALaBuena(t *testing.T) {
	ctx := t.Context()
	var ias []aspirantes.Aspirante
	for i := range 4 {
		ias = append(ias, falsa.IA(fmt.Sprint("la ", i)))
	}
	x, _, _, u := enLaSemana7(t, nil, nil, ias...)
	us := []string{u}
	pon := func(ia int, nombre string, hacen map[string]int) *falsa.Carrera {
		c, u := x.ponen(ias[ia], nombre, 7, hacen)
		us = append(us, u)
		return c
	}
	buena := pon(0, "la buena", map[string]int{"b": 50, "d": 250})
	pon(0, "la que la suplanta", map[string]int{"nueva 1": 100_000, "nueva 2": 100_000})
	for i := range 3 {
		pon(i+1, fmt.Sprint("inventada ", i), map[string]int{"nueva 3": 500_000, "a": 300})
	}
	x.todas(us...)
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	conf, _ := premios.LeerConf(buena.Conf)
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		a.ParaExaminarAspirantes(ctx, 7, hora)
		a.pasoAspirantes(ctx)
		l, err := a.ParaExaminarAspirantes(ctx, 7, hora)
		if err != nil || len(l) != 3 {
			t.Fatalf("puesto %d: %d, %v", i, len(l), err)
		}
		esta := false
		for _, y := range l {
			if y.Aspirante == conf.Aspirante {
				esta = y.Carrera == buena.ID && y.Respaldo == 50
			}
		}
		if !esta {
			t.Errorf("puesto %d: la buena no se examina, o se examina otra en su lugar: %+v", i, l)
		}
	}
}

// Quien lleva la carrera de una aspirante con nota la alarga después, con trabajo de cuentas suyas, y enseña a unos puestos un final y a otros otro. Y quien lleva la de otra parte su cadena en dos, para que
// a unos puestos les falten los registros de su nota. Los nueve hacen las mismas cuentas, cobran los de verdad, y sin esperar.
func TestEnsenarACadaPuestoOtraCosaNoParaElPago(t *testing.T) {
	una, dos := falsa.IA("una"), falsa.IA("dos")
	x, p, red, u0 := enLaSemana7(t, nil, nil, una, dos)
	hace := func(quien string, n int) falsa.Aporte {
		return falsa.Aporte{Quien: x.alumno(quien), Fichas: n, Por: x.alumno("quien repasa")}
	}
	sirve := func(c *falsa.Carrera) string {
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		return s.URL
	}
	// La mejor: las dos versiones tienen lo que se examina, y después cada una lo suyo.
	mejor := falsa.De(una, t.TempDir(), "la mejor", x.alumno("quien ataca"), "")
	mejor.Paso(x.ms(7, 0.3), false, []falsa.Aporte{hace("b", 50), hace("d", 250), hace("e", 80)})
	mejor.Paso(x.ms(7, 0.4), false, nil)
	examinado, mejor2 := mejor.Ultimo(), mejor.Rama(t.TempDir())
	mejor.Paso(x.ms(7, 0.5), true, []falsa.Aporte{hace("nueva 1", 1_000_000)})
	mejor2.Paso(x.ms(7, 0.5), true, []falsa.Aporte{hace("nueva 2", 2_000_000)})
	// La otra: a cuatro puestos no les llega nunca lo que se examinó.
	otra := falsa.De(dos, t.TempDir(), "la otra", x.alumno("quien ataca"), "")
	otra.Paso(x.ms(7, 0.3), false, []falsa.Aporte{hace("a", 500), hace("d", 500)})
	otra2 := otra.Rama(t.TempDir())
	otra.Paso(x.ms(7, 0.4), true, nil)
	otra2.Paso(x.ms(7, 0.45), true, nil)
	unos, otros := []string{u0, sirve(mejor), sirve(otra)}, []string{u0, sirve(mejor2), sirve(otra2)}
	for i := range x.mesas {
		if x.mesas[i] = unos; i%2 == 1 {
			x.mesas[i] = otros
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
	x.pasos(2, time.Second)
	for i, a := range x.as {
		u, _ := a.c.Carreras.La(otra.ID)
		if _, esta := u.Registros.Hasta(otra.Ultimo()); esta == (i%2 == 1) {
			t.Fatalf("el puesto %d no tiene la rama que le tocaba", i)
		}
	}
	x.aprobarNota(p, 7, red, 4000, 0, 0)
	x.aprobarNota(p, 7, mejor, 6500, 7200, 50, examinado)
	x.aprobarNota(p, 7, otra, 300, 300, 300)
	x.alCorte(7)
	x.alDia(7)
	x.madurar(7)
	x.hastaPagada(7, 60)
	r := x.iguales(7)
	if y := r.Aspirante; y == nil || y.Carrera != mejor.ID || y.T != 380 || len(y.Cuentas) != 1 {
		t.Fatalf("cobra %+v", y)
	}
	if x.reloj.ahora().Unix() >= x.as[0].esperoHasta(7) {
		t.Error("ha hecho esperar a la semana")
	}
}

// Lo que pesa una carrera, que decide cuáles se guardan, sale de lo que dice su cadena sin comprobar. Quien la abre puede escribir en ella que ha enseñado alguien con historia: sin su firma no cuenta.
func TestNadiePesaConLaHistoriaDeOtro(t *testing.T) {
	ia := falsa.IA("una")
	x := nuevaAula(t, nil)
	mia := func(id string) string { // la de quien ataca, donde tendría que ir la de b
		f, err := sobre.FirmarTexto(x.alumno("quien ataca"), "rv1/enjambre/aporte\n"+id+"\nx")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	c := falsa.De(ia, t.TempDir(), "la suya", x.alumno("quien ataca"), "")
	c.Paso(x.ms(0, 0.3), true, []falsa.Aporte{{Quien: x.alumno("a"), Fichas: 500}, {Quien: x.alumno("b"), Fichas: 500, Firma: mia}, {Quien: x.alumno("nueva"), Fichas: 1000}})
	r, err := premios.Abrir(c.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	antes := &libro.Ensenaban{De: map[common.Address]int64{x.dir("a"): 300, x.dir("b"): 300}}
	p, suya := PesoDe(x.r.Reglas, func(uint32) *libro.Ensenaban { return antes })(r)
	if dichas := r.Dichas(); !suya || len(p.Ya) != 1 || p.Ya[x.dir("a")] != min(300, dichas[x.dir("a")]) || p.Todas != dichas[x.dir("a")]+dichas[x.dir("b")]+dichas[x.dir("nueva")] {
		t.Errorf("pesa %+v, y la cadena dice %v", p, dichas)
	}
}

// cuentaNotas cuenta las veces que se pregunta a la cadena por una nota, y por la raíz de unas cuentas pagadas.
type cuentaNotas struct {
	cadena.Cadena
	n, raices atomic.Int64
}

func (c *cuentaNotas) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	c.raices.Add(1)
	return c.Cadena.Raiz(ctx, e)
}

func (c *cuentaNotas) Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error) {
	c.n.Add(1)
	return c.Cadena.Aprobado(ctx, que)
}

// Quien presente muchas aspirantes y abra una carrera de cada una no puede agotar las consultas a la cadena de los puestos: de las que no tienen ninguna nota anunciada no se pregunta nada.
func TestLasInventadasNoGastanConsultas(t *testing.T) {
	var ias []aspirantes.Aspirante
	for i := range 8 {
		ias = append(ias, falsa.IA(fmt.Sprint("la ", i)))
	}
	x, p, _, u := enLaSemana7(t, nil, nil, ias...)
	us := []string{u}
	var una *falsa.Carrera
	for i, ia := range ias {
		c, u := x.ponen(ia, fmt.Sprint("la de ", i), 7, map[string]int{"b": 50, "d": 250})
		us, una = append(us, u), c
	}
	x.todas(us...)
	x.reloj.en(max(x.r.Reglas.FinEpoca(7)+1, x.reloj.ahora().Unix()), 0)
	x.aprobarNota(p, 7, una, 6500, 7200, 50)
	a := x.as[4]
	cuenta := &cuentaNotas{Cadena: a.c.Cadena}
	a.c.Cadena = cuenta
	x.alCorte(7)
	for range 5 {
		a.pasoEnsenar(t.Context())
		a.pasoAspirantes(t.Context())
		x.reloj.mas(time.Second)
	}
	if q := a.miraAspirantes().cobra(t.Context(), 7, nil); !errors.Is(q.falta, errSinCerrar) {
		t.Errorf("las semanas de antes no se han cerrado, y ya dice cuál cobra: %+v", q)
	}
	if n := cuenta.n.Load(); n > 20 { // la de la red y la de una aspirante, en las semanas que no son firmes
		t.Errorf("ha preguntado %d veces", n)
	}
	a.c.Cadena = cuenta.Cadena
	x.alDia(7)
	if q := a.miraAspirantes().cobra(t.Context(), 7, nil); q.falta != nil || q.x == nil || q.x.Carrera != una.ID {
		t.Fatalf("no sabe cuál cobra: %+v", q)
	}
}

// Si la semana que dice quién enseñaba antes todavía no se ha cerrado, no se examina a ninguna aspirante con la historia de otra anterior: al hacer las cuentas saldría otro respaldo.
func TestLaHistoriaEsperaASuSemana(t *testing.T) {
	ia := falsa.IA("una")
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ia))
	_, u := x.ponen(ia, "la suya", 7, map[string]int{"b": 50, "d": 250})
	x.todas(u)
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(hora+1, 0)
	x.as[0].pasoEnsenar(t.Context())
	if l, err := x.as[0].ParaExaminarAspirantes(t.Context(), 7, hora); !errors.Is(err, ErrTodavia) || len(l) > 0 {
		t.Errorf("la semana 0 no se ha cerrado, y ya dice cuáles: %v %v", l, err)
	}
	if _, err := x.as[0].historiaDeEnsenar(t.Context(), 7); err == nil {
		t.Error("da por buena la historia que haya")
	}
}

// Quién enseñaba antes se sabe desde que empieza la semana. Si no se mirara hasta el examen, mientras tanto pesarían más las carreras inventadas, que dicen tener más trabajo, y de la buena no se guardarían los
// registros.
func TestLaHistoriaSeSabeDesdeQueEmpiezaLaSemana(t *testing.T) {
	x, _, _, _ := enLaSemana7(t, nil, nil, falsa.IA("una"))
	x.reloj.en(max(x.r.Reglas.InicioEpoca(7)+1, x.reloj.ahora().Unix()), 0)
	a := x.as[2]
	cuenta := &cuentaNotas{Cadena: a.c.Cadena}
	a.c.Cadena = cuenta
	a.pasoAspirantes(t.Context())
	h := a.Ensenaban(7)
	if h == nil || h.Semana != 0 || h.De[x.dir("a")] != 300 || h.De[x.dir("b")] != 100 {
		t.Fatalf("no lo sabe: %+v", h)
	}
	antes := cuenta.raices.Load()
	for range 5 {
		a.pasoAspirantes(t.Context())
	}
	if n := cuenta.raices.Load(); n != antes {
		t.Errorf("lo vuelve a preguntar a la cadena: %d veces más", n-antes)
	}
}

// Ataque: abrir más carreras de aspirantes de las que guarda entera un puesto, con más trabajo inventado que nadie. La buena se guarda y se examina, y no se espera a las que no caben.
func TestLasQueNoCabenNoHacenEsperar(t *testing.T) {
	ctx := t.Context()
	var ias []aspirantes.Aspirante
	for i := range 13 {
		ias = append(ias, falsa.IA(fmt.Sprint("la ", i)))
	}
	x, _, _, u := enLaSemana7(t, nil, nil, ias...)
	us := []string{u}
	var buena *falsa.Carrera
	for i, ia := range ias {
		hacen := map[string]int{fmt.Sprint("nueva ", i): 100_000, fmt.Sprint("nueva también ", i): 100_000}
		if i == 0 {
			hacen = map[string]int{"b": 50, "d": 250}
		}
		c, u := x.ponen(ia, fmt.Sprint("la de ", i), 7, hacen)
		if us = append(us, u); i == 0 {
			buena = c
		}
	}
	x.todas(us...)
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	a := x.as[3]
	var l []DeAspirante
	var err error
	for range 3 {
		a.pasoAspirantes(ctx)
		a.pasoEnsenar(ctx)
		if l, err = a.ParaExaminarAspirantes(ctx, 7, hora); err == nil {
			break
		}
	}
	if err != nil || len(l) != 3 || l[0].Carrera != buena.ID || l[0].Respaldo != 50 {
		t.Fatalf("%v: %+v", err, l)
	}
	if x.reloj.ahora().Unix() >= hora+diasRegistros*x.r.Red.Perfil.Dia {
		t.Error("ha tenido que esperar")
	}
}

// Cambiar de nombre no paga otra vez lo mismo. Lo que aprendió una aspirante se puede presentar con otro nombre a la semana siguiente, y sus notas empiezan de cero: sin contar lo que ya se ha pagado, los mismos
// cobrarían cada semana sin enseñar nada nuevo, y con otro nombre cada vez, ninguna llegaría a ocupar el sitio.
func TestCambiarDeNombreNoPagaOtraVez(t *testing.T) {
	una, misma := falsa.IA("una"), falsa.IA("la misma, con otro nombre")
	x, p, red, u0 := enLaSemana7(t, nil, nil, una, misma)
	hacen, us := map[string]int{"b": 50, "d": 250, "e": 80}, []string{u0}
	for i, ia := range []aspirantes.Aspirante{una, misma} {
		e := uint32(7 + i)
		c, u := x.ponen(ia, ia.Nombre, e, hacen)
		us = append(us, u)
		if i > 0 {
			red, u = x.carrera("de la red, después", x.r.Puestos[1], e, 60)
			us = append(us, u)
		}
		x.todas(us...)
		x.reloj.en(max(x.r.Reglas.FinEpoca(e)+1, x.reloj.ahora().Unix()), 0)
		x.pasos(2, time.Second)
		x.aprobarNota(p, e, red, 0, 0, 0)
		x.aprobarNota(p, e, c, 6500, 7200, 50) // lo mismo las dos veces: es la misma
		x.alCorte(e)
		x.alDia(e)
	}
	x.madurar(7)
	x.hastaPagada(7, 60)
	if y := x.iguales(7).Aspirante; y == nil || y.Mejora != 6500 {
		t.Fatalf("la prueba no prueba nada: la primera vez no cobra bien: %+v", y)
	}
	x.madurar(8)
	x.hastaPagada(8, 60)
	if y := x.iguales(8).Aspirante; y == nil || y.Mejora != 7200-6500 {
		t.Errorf("con otro nombre solo queda por pagar lo que supera a la red y no se pagó: %+v", y)
	}
	c := x.igualDesdeFuera(p, 8)
	// Lo que se pagó en las semanas de antes se baja una vez, aunque se comprueben muchas seguidas: cada una mira hasta cuarenta.
	de7 := 0
	c.HTTP = &http.Client{Transport: porAqui(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v1/epocas/7/resumen") {
			de7++
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	if _, err := c.Epoca(t.Context(), 8); err != nil || de7 != 1 { // una, para saber cuánto se creó la semana anterior
		t.Errorf("baja %d veces las cuentas de la semana 7: %v", de7, err)
	}
}

type porAqui func(*http.Request) (*http.Response, error)

func (f porAqui) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Lo ya pagado se cuenta en las semanas seguidas hacia atrás en que la IA de la red era la misma, y como mucho cuarenta. Si de una no se tienen las cuentas, no se sabe; nunca es cero.
func TestLoYaPagadoConLaMismaIA(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{}).Reglas
	otra := falsa.IA("otra")
	desde := func(e uint32) uint64 { t, _ := r.Turnos(e); return t }
	r.PonerVigencias([]libro.Vigencia{{Desde: desde(2), Aspirante: otra.ID(), Suyo: otra}, {Desde: desde(4)}})
	paga := func(m int64) *libro.Resumen { return &libro.Resumen{Aspirante: &libro.PagoAspirante{Mejora: m}} }
	perdidas := errors.New("no las tiene nadie")
	for _, x := range []struct {
		que     string
		e       uint32
		pagadas func(w uint32) (*libro.Resumen, error)
		ya      int64
		err     error
	}{
		{"lo de antes de que volviera a ser la misma no cuenta", 6, func(w uint32) (*libro.Resumen, error) { return paga(1000 + int64(w)), nil }, 2009, nil}, // las semanas 4 y 5
		{"con la otra, lo suyo", 4 - 1, func(w uint32) (*libro.Resumen, error) { return paga(1000 + int64(w)), nil }, 1002, nil},
		{"la primera semana de una", 4, func(uint32) (*libro.Resumen, error) { return paga(1000), nil }, 0, nil},
		{"como mucho cuarenta", 100, func(uint32) (*libro.Resumen, error) { return paga(1), nil }, 40, nil},
		{"no se pagó nada", 100, func(uint32) (*libro.Resumen, error) { return nil, nil }, 0, nil},
		{"de una nadie tiene las cuentas", 100, func(w uint32) (*libro.Resumen, error) {
			if w == 70 {
				return nil, perdidas
			}
			return paga(1), nil
		}, 0, perdidas},
		{"faltan las dos últimas por cerrar", 100, func(w uint32) (*libro.Resumen, error) {
			if w >= 98 {
				return nil, errSinCerrar
			}
			return paga(1), nil
		}, 38, errSinCerrar},
	} {
		if ya, err := yaPagado(r, x.e, x.pagadas); ya != x.ya || !errors.Is(err, x.err) {
			t.Errorf("%s: %d (%v), y es %d (%v)", x.que, ya, err, x.ya, x.err)
		}
	}
}

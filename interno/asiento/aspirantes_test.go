package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// conAspirantes hace que los puestos conozcan esas aspirantes, y que guarden y comprueben sus carreras.
func conAspirantes(x **aula, l ...aspirantes.Aspirante) opcion {
	return conAspirantesMenos(x, nil, nil, l...)
}

// conAspirantesMenos es lo mismo, pero unos puestos no las conocen, y a otros les falla el programa que comprueba sus carreras.
func conAspirantesMenos(x **aula, ciegos, rotos []int, l ...aspirantes.Aspirante) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		antes, limites := b.conf, carreras.LimitesNormales
		limites.Libre = 0
		b.conf = func(i int, c *Config) {
			antes(i, c)
			if !slices.Contains(ciegos, i) {
				c.Aspirantes = aspirantes.Fijas(l)
			}
			ensenaban := func(e uint32) *libro.Ensenaban {
				if a := b.as[i]; a != nil {
					return a.Ensenaban(e)
				}
				return nil
			}
			g, err := carreras.Nueva(carreras.Config{Dir: filepath.Join(b.dir, fmt.Sprintf("con-aspirantes%d", i)), Local: true, Interesa: Interesa(c.Reglas, Conocidas(c.Reglas, c.Aspirantes)),
				Reservada: Reservada(c.Reglas), Aspirante: PesoDe(c.Reglas, ensenaban), Cobra: Cobra(c.Reglas), Cada: time.Nanosecond, Ahora: c.Ahora, Limites: &limites, Registro: b.reg,
				Mesas: func(context.Context) []string { return (*x).mesas[i] },
				Examinado: func(ctx context.Context, id string) string {
					if a := b.as[i]; a != nil && (*x).mira {
						return a.Examinado(ctx, id)
					}
					return ""
				},
				Comprobar: func(ctx context.Context, d string, desde, hasta int64) (carreras.Comprobada, error) {
					if r, err := premios.Abrir(d, ""); slices.Contains(rotos, i) && err == nil && r.Conf.Aspirante != "" {
						return carreras.Comprobada{}, errors.New("aquí no hay Python")
					}
					return (*x).comprobar(ctx, d, desde, hasta)
				},
				Puestos: func() (l []string) {
					for j := range b.srv {
						if j != i {
							l = append(l, b.srv[j].URL)
						}
					}
					return l
				}})
			if err != nil {
				b.t.Fatal(err)
			}
			c.Carreras = g
		}
	}
}

// ponen abre una carrera de una aspirante en una semana, con lo que hace cada uno de esos equipos, que se repasan entre ellos. La abre cualquiera.
func (x *aula) ponen(ia aspirantes.Aspirante, nombre string, e uint32, hacen map[string]int) (*falsa.Carrera, string) {
	c := falsa.De(ia, x.t.TempDir(), nombre, x.alumno("quien abre "+nombre), "")
	var l []falsa.Aporte
	for _, n := range slices.Sorted(func(yield func(string) bool) {
		for n := range hacen {
			if !yield(n) {
				return
			}
		}
	}) {
		l = append(l, falsa.Aporte{Quien: x.alumno(n), Fichas: hacen[n], Por: x.alumno("quien repasa " + nombre)})
	}
	c.Paso(x.ms(e, 0.3), false, l)
	c.Paso(x.ms(e, 0.9), true, nil)
	s := httptest.NewServer(c)
	x.t.Cleanup(s.Close)
	return c, s.URL
}

// Se examinan tres aspirantes por semana como mucho, las mismas en todos los puestos. Sin nadie que enseñara antes a la IA de la red, las que tienen más trabajo de dos cuentas o más.
func TestQueAspirantesSeExaminan(t *testing.T) {
	ctx := context.Background()
	var ias []aspirantes.Aspirante
	for i := range 6 {
		ias = append(ias, falsa.IA(fmt.Sprint("la ", i)))
	}
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ias[:5]...))
	red, u := x.carrera("de la red", x.r.Puestos[0], 0, 100)
	us := []string{u}
	pon := func(ia aspirantes.Aspirante, nombre string, hacen map[string]int) *falsa.Carrera {
		c, u := x.ponen(ia, nombre, 0, hacen)
		us = append(us, u)
		return c
	}
	pon(ias[0], "poco", map[string]int{"p": 100, "q": 100})
	pon(ias[1], "de uno solo", map[string]int{"p": 100_000})
	chica := pon(ias[2], "la chica", map[string]int{"p": 150, "q": 150})
	grande := pon(ias[2], "la grande", map[string]int{"p": 200, "q": 200}) // de una misma aspirante cuenta la de más trabajo
	mucho := pon(ias[3], "mucho", map[string]int{"p": 5000, "q": 4000, "r": 1})
	igual := pon(ias[4], "igual", map[string]int{"r": 200, "s": 200})
	pon(ias[5], "de una que nadie conoce", map[string]int{"p": 9000, "q": 9000})
	x.todas(us...)
	hora := x.r.Reglas.FinEpoca(0) + x.r.Red.Perfil.Dia
	x.reloj.en(hora-1, 0)
	x.as[0].pasoEnsenar(ctx)
	if _, err := x.as[0].ParaExaminarAspirantes(ctx, 0, hora); !errors.Is(err, ErrTodavia) {
		t.Fatal("a esa hora todavía no ha preguntado a todos:", err)
	}
	x.reloj.en(hora+1, 0)
	quiero := []*falsa.Carrera{mucho, grande, igual}
	if ias[4].ID() < ias[2].ID() { // empatadas, la de menor nombre
		quiero[1], quiero[2] = quiero[2], quiero[1]
	}
	for i, a := range x.as {
		a.pasoEnsenar(ctx)
		if _, err := a.ParaExaminarAspirantes(ctx, 0, hora); !errors.Is(err, ErrTodavia) || !errors.Is(err, carreras.ErrSinComprobar) {
			t.Fatal("dice cuáles sin haber comprobado sus registros:", err)
		}
		a.pasoAspirantes(ctx)
		l, err := a.ParaExaminarAspirantes(ctx, 0, hora)
		if err != nil || len(l) != 3 {
			t.Fatalf("puesto %d: %d, %v", i, len(l), err)
		}
		for j, y := range l {
			c, _ := premios.LeerConf(quiero[j].Conf)
			if y.Carrera != quiero[j].ID || y.Aspirante != c.Aspirante || y.Apunte != quiero[j].Ultimo() || y.Huella == "" || len(y.Unidades) < 2 {
				t.Errorf("puesto %d, la %d: %+v", i, j, y)
			}
		}
		// Lo de la red no cambia.
		if y, err := a.ParaExaminar(ctx, 0, hora); err != nil || y == nil || y.Carrera != red.ID {
			t.Errorf("puesto %d: de la red se examina %+v (%v)", i, y, err)
		}
	}
	if chica.ID == grande.ID {
		t.Fatal()
	}
}

// Comprobar una carrera puede tardar horas, y un puesto que va justo no llega a la de cada semana. Si empezara por la más vieja no se recuperaría nunca: a esa ya se le ha pasado el plazo del examen, y mientras la comprueba se le pasa a la de
// ahora. Visto en una prueba larga: en siete semanas seguidas, ni una nota de la aspirante.
func TestPrimeroSeCompruebaLaAspiranteDeLaSemanaMasNueva(t *testing.T) {
	var x *aula
	ia := falsa.IA("la suya")
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ia))
	var us, quiero, van []string
	for e := range uint32(5) {
		c, u := x.ponen(ia, fmt.Sprint("la de la semana ", e), e, map[string]int{"p": 200, "q": 200})
		us, quiero = append(us, u), append([]string{c.ID}, quiero...)
	}
	x.todas(us...)
	hora := func(e uint32) int64 { return x.r.Reglas.FinEpoca(e) + x.r.Red.Perfil.Dia }
	x.reloj.en(hora(4)+1, 0)
	a := x.as[0]
	a.pasoEnsenar(t.Context())
	for e := range uint32(5) {
		a.encargos.pon(e, encargada{hora: hora(e)})
	}
	x.avisa = func(id string) { van = append(van, id) }
	a.pasoAspirantes(t.Context())
	if !slices.Equal(van, quiero) {
		t.Errorf("las comprueba en este orden:\n%s\nesperaba, de la más nueva a la más vieja:\n%s", strings.Join(van, "\n"), strings.Join(quiero, "\n"))
	}
}

// Una carrera de una aspirante vale si sigue su receta y parte de donde dice su fichero o de otra suya. De una de otra IA, no.
func TestDeDondeParteLaDeUnaAspirante(t *testing.T) {
	una, dos := falsa.IA("una"), falsa.IA("dos")
	dos.ParteDe = strings.Repeat("d", 64)
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, una, dos))
	d, abre, p, q := t.TempDir(), x.alumno("quien abre"), x.alumno("p"), x.alumno("q")
	pasos := func(c *falsa.Carrera, e uint32, desde float64) *falsa.Carrera {
		for i := range 3 {
			c.Paso(x.ms(e, desde+0.02*float64(i)), i == 2, []falsa.Aporte{{Quien: p, Fichas: 100, Por: q}, {Quien: q, Fichas: 100, Por: p}})
		}
		return c
	}
	red := pasos(falsa.Nueva(d, "de la red", x.r.Puestos[0], ""), 0, 0.1)
	primera := pasos(falsa.De(una, d, "la primera", abre, ""), 0, 0.1)
	segunda := pasos(primera.Tras(d, "la segunda", abre, 3), 1, 0.1)
	tercera := pasos(segunda.Tras(d, "la tercera", abre, 2), 2, 0.1)
	conLoSuyo := pasos(falsa.De(dos, d, "con lo suyo", abre, dos.ParteDe), 0, 0.1)
	deCero := pasos(falsa.De(dos, d, "de cero", abre, ""), 0, 0.1) // su fichero dice que parte de otra cosa
	otra := pasos(falsa.De(una, d, "de otra cosa", abre, dos.ParteDe), 0, 0.1)
	sinAtar := pasos(falsa.SinAtar(una, d, "sin atar", abre), 0, 0.1)
	sigueALaRed := pasos(red.TrasOtra(&una, d, "sigue a la de la red", abre, 3), 1, 0.1)
	yLaRedAElla := pasos(primera.TrasOtra(nil, d, "la de la red sigue a la suya", x.r.Puestos[0], 3), 1, 0.1)
	pronto := pasos(primera.Tras(d, "sigue a algo de después", abre, 3), 0, 0.05)
	var us []string
	for _, c := range []*falsa.Carrera{red, primera, segunda, tercera, conLoSuyo, deCero, otra, sinAtar, sigueALaRed, yLaRedAElla, pronto} {
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		us = append(us, s.URL)
	}
	x.todas(us...)
	x.reloj.en(x.r.Reglas.FinEpoca(2)+1, 0)
	x.as[0].pasoEnsenar(t.Context())
	for que, y := range map[string]struct {
		c    *falsa.Carrera
		vale bool
	}{
		"la de la red": {red, true}, "la primera, desde el modelo tal como es": {primera, true}, "la que la sigue": {segunda, true}, "la que sigue a esa": {tercera, true}, "la que parte de lo que dice su fichero": {conLoSuyo, true},
		"la que no parte de eso": {deCero, false}, "la que parte de lo de otra": {otra, false}, "una en la que valen firmas copiadas de otra": {sinAtar, false}, "la que sigue a la de la red": {sigueALaRed, false}, "la de la red que sigue a la de una aspirante": {yLaRedAElla, false},
		"la que sigue a algo que pasó después": {pronto, false},
	} {
		if err := x.as[0].CarreraVale(t.Context(), y.c.ID, y.c.Ultimo()); (err == nil) != y.vale {
			t.Errorf("%s: %v", que, err)
		}
	}
}

// conNotas pone el Registro en la red de esos puestos, y de dónde salen sus ficheros.
func (x *aula) conNotas(p *publicos) {
	for _, a := range x.as {
		a.c.Red.Contratos.Registro, a.c.Traer = "0x"+strings.Repeat("5", 40), p.traer
	}
}

// aprobarNota apunta en el Registro la de una semana: de la IA de la red, o de una aspirante. Se examinó hasta ese apunte; si no se dice, hasta el último.
func (x *aula) aprobarNota(p *publicos, e uint32, c *falsa.Carrera, mejora, supera, respaldo int64, apunte ...string) string {
	x.t.Helper()
	conf, err := premios.LeerConf(c.Conf)
	if err != nil {
		x.t.Fatal(err)
	}
	de := func(que string) string { return sobre.ID([]byte(que + c.ID)) }
	n := notas.Nota{V: 1, Red: strings.ToLower(x.r.Red.Contratos.Liquidador), Semana: e, Carrera: c.ID, Apunte: append(apunte, c.Ultimo())[0], Despues: de("lo aprendido"), Ronda: 1, Examen: de("el examen"), Donde: "https://ejemplo.invalid/x",
		Mejora: mejora, Aspirante: conf.Aspirante, Supera: supera, Respaldo: respaldo}
	if _, err := notas.Leer(n.Fichero()); err != nil {
		x.t.Fatal(err)
	}
	p.poner(n.Fichero())
	sha, _ := hex.DecodeString(sobre.ID(n.Fichero()))
	clave := notas.ClaveDe(conf.Aspirante, e)
	if err := errors.Join(x.mem.Anunciar(x.t.Context(), cadena.Accion{Valor: new(big.Int), Datos: cadena.DatosDeAprobar(clave, [32]byte(sha), ""), Caduca: x.reloj.ahora().Unix() + x.r.Red.Perfil.Dia}),
		x.mem.Aprobar(x.t.Context(), clave, [32]byte(sha), "")); err != nil {
		x.t.Fatal(err)
	}
	return sobre.ID(n.Fichero())
}

// notaSinMejora le pone a la de una semana, cuando acaba, una nota que dice que no mejora: se paga lo mismo que sin ella, pero quien enseñó pasa a tener historia.
func (x *aula) notaSinMejora(p *publicos, e uint32, c *falsa.Carrera) {
	x.t.Helper()
	x.reloj.en(max(x.r.Reglas.FinEpoca(e)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, e, c, 0, 0, 0)
}

// enLaSemana7 es una red en la que por enseñar a su IA cobraron en la semana 0, que tuvo nota, dos cuentas, a (300) y b (100), y que en la 7 le enseña otra vez.
func enLaSemana7(t *testing.T, ciegos, rotos []int, ias ...aspirantes.Aspirante) (x *aula, p *publicos, red *falsa.Carrera, u string) {
	p = &publicos{m: map[string][]byte{}}
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantesMenos(&x, ciegos, rotos, ias...))
	x.conNotas(p)
	c0, u0 := x.carrera("la de la semana 0", x.r.Puestos[0], 0, 100)
	x.todas(u0)
	x.epoca(0, x.nodos(3))
	x.notaSinMejora(p, 0, c0)
	x.madurar(0)
	x.hastaPagada(0, 60)
	red, u = x.carrera("de la red", x.r.Puestos[1], 7, 60) // a 180 y b 60
	return x, p, red, u
}

// conAspiranteQueCobra es una red en la que en la semana 7 hay una carrera de la IA de la red y dos de aspirantes con nota. Una de las cuentas que cobraron antes enseña ahora a la mejor aspirante.
func conAspiranteQueCobra(t *testing.T, ciegos, rotos []int) (x *aula, p *publicos, mejor, otra, red *falsa.Carrera, nota string) {
	una, dos := falsa.IA("una"), falsa.IA("dos")
	x, p, red, u0 := enLaSemana7(t, ciegos, rotos, una, dos)
	mejor, u1 := x.ponen(una, "la mejor", 7, map[string]int{"b": 50, "d": 250, "e": 80})
	otra, u2 := x.ponen(dos, "la otra", 7, map[string]int{"a": 500, "d": 500})
	x.todas(u0, u1, u2)
	x.reloj.en(max(x.r.Reglas.FinEpoca(7)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, 7, red, 4000, 0, 0)
	nota = x.aprobarNota(p, 7, mejor, 6500, 7200, 50) // de b, que entonces hizo 100
	x.aprobarNota(p, 7, otra, 300, 300, 300)          // de a, que entonces hizo 300
	x.alCorte(7)
	x.alDia(7)
	x.madurar(7)
	return x, p, mejor, otra, red, nota
}

// igualDesdeFuera rehace las cuentas de una semana con lo que publican los puestos, como cualquiera. Con los nueve, si no se dice cuáles.
func (x *aula) igualDesdeFuera(p *publicos, e uint32, puestos ...string) *Comprobador {
	x.t.Helper()
	c := x.fuera(nil, puestos...)
	c.Reglas.Red.Contratos.Registro, c.Traer = "0x"+strings.Repeat("5", 40), p.traer
	c.Aspirantes = x.as[0].c.Aspirantes
	c.Carreras = func(d string) (*carreras.Guarda, error) {
		return carreras.Nueva(carreras.Config{Dir: d, Local: true, Ahora: x.reloj.ahora, Interesa: Interesa(c.Reglas, Conocidas(c.Reglas, c.Aspirantes)), Cobra: Cobra(c.Reglas), Limites: &x.limites, Comprobar: x.comprobar})
	}
	if z, err := c.Epoca(x.t.Context(), e); err != nil || !z.Coincide || z.SinMirar != "" || len(z.Avisos) != 0 {
		x.t.Errorf("desde fuera no sale igual: %v %+v", err, z)
	}
	return c
}

// Cobra la aspirante que más saca, y solo por lo que supera a las que tienen al menos su respaldo. Lo que se paga por la IA de la red no cambia. Desde fuera sale lo mismo.
func TestCobraLaAspiranteQueMasSaca(t *testing.T) {
	x, p, mejor, _, red, nota := conAspiranteQueCobra(t, nil, nil)
	pres, err := x.mem.Presupuesto(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	pres.Mul(pres, big.NewInt(700)).Quo(pres, big.NewInt(1000))
	x.hastaPagada(7, 60)
	r := x.iguales(7)
	conf, _ := premios.LeerConf(mejor.Conf)
	y := r.Aspirante
	if y == nil || y.Aspirante != conf.Aspirante || y.Carrera != mejor.ID || y.Ultimo != mejor.Ultimo() || y.Nota != nota || y.Mejora != 6500 || y.T != 380 || y.Semana != 0 || y.R != 50 || len(y.Cuentas) != 1 {
		t.Fatalf("%+v", y)
	}
	if z := r.Ensenado; z == nil || z.Carrera != red.ID || z.Mejora != 4000 || z.T != 240 {
		t.Fatalf("lo de la IA de la red: %+v", z)
	}
	if u := libro.PorAspirante(pres, r.Ensenado.U, 50, 1000, 6500); y.U.Cmp(u) != 0 || u.Sign() == 0 {
		t.Errorf("se crean %s por ella y tocan %s", y.U, u)
	}
	if x.reloj.ahora().Unix() >= x.as[0].esperoHasta(7) {
		t.Error("ha hecho esperar a la semana")
	}
	for n, cobra := range map[string]bool{"b": true, "d": false, "e": false} { // las otras dos no enseñaban antes a la IA de la red
		if s, err := x.mem.Saldo(t.Context(), x.dir(n)); err != nil || (s.Sign() > 0) != cobra {
			t.Errorf("%s ha cobrado %s (%v)", n, s, err)
		}
	}
	if u := x.as[4].UltimoPagado(t.Context(), mejor.ID); u != mejor.Ultimo() {
		t.Errorf("el puesto no sabe hasta dónde se le pagó: %q", u)
	}
	x.igualDesdeFuera(p, 7)
}

// Si cuatro puestos no pueden comprobar lo de una aspirante, ni con ella ni sin ella se juntarían seis firmas y no cobraría nadie. Pasados unos días se cierra sin ella, y lo que cobran los demás es, byte a
// byte, lo mismo que si no la hubiera. Con tres que no puedan bastan los otros seis: cobra, y sin esperar.
func TestUnaAspiranteNoParaLaSemana(t *testing.T) {
	for que, y := range map[string]struct {
		ciegos, rotos []int
		cobra         bool
	}{
		"tres no la conocen":                  {[]int{0, 4, 8}, nil, true},
		"cuatro no la conocen":                {[]int{0, 3, 5, 8}, nil, false},
		"a cuatro les falla el programa":      {nil, []int{1, 2, 6, 7}, false},
		"dos no la conocen y a dos les falla": {[]int{7, 8}, []int{0, 1}, false},
	} {
		x, _, mejor, _, red, _ := conAspiranteQueCobra(t, y.ciegos, y.rotos)
		sana := slices.IndexFunc(x.as[:], func(a *Asiento) bool { return !slices.Contains(y.ciegos, a.yo) && !slices.Contains(y.rotos, a.yo) })
		con, err := x.as[sana].calcularMias(t.Context(), 7)
		if err != nil || con.Aspirante == nil || con.Aspirante.Carrera != mejor.ID {
			t.Fatalf("%s: a un puesto que sí puede no le sale: %v", que, err)
		}
		sin, err := x.as[sana].calcularMias(t.Context(), 7, true)
		if err != nil || sin.Aspirante != nil || sin.Ensenado.Carrera != red.ID {
			t.Fatalf("%s: %v", que, err)
		}
		plazo := x.as[0].esperoHasta(7)
		for range 400 {
			x.pasos(1, 2*time.Second)
			if p, err := x.mem.Pendiente(t.Context()); err == nil && p.Hay && p.Informe.Epoca == 7 {
				break
			}
		}
		ahora, quiero := x.reloj.ahora().Unix(), sin
		if y.cobra {
			quiero = con
		}
		if p, err := x.mem.Pendiente(t.Context()); err != nil || !p.Hay || p.Informe.Datos != quiero.Datos {
			t.Errorf("%s: no se publica lo que toca (%v, %v)", que, p.Hay, err)
		}
		if y.cobra && ahora >= plazo {
			t.Errorf("%s: bastaban seis y han esperado", que)
		}
		if !y.cobra && (ahora < plazo || ahora > plazo+20*x.r.Red.Perfil.Dia) {
			t.Errorf("%s: se cierra a los %d s del plazo", que, ahora-plazo)
		}
		x.hastaPagada(7, 60)  // y nadie lo veta: ni los que la echan de menos, ni los que no la pueden comprobar
		for i := range x.as { // con lo que cada uno guarda de lo pagado
			if _, b := x.get(i, "/v1/epocas/7/resumen"); string(b) != string(quiero.Resumen) {
				t.Errorf("%s: el puesto %d enseña otras cuentas", que, i)
			}
		}
	}
}

// Lo que mira cada puesto de la aspirante que dice una propuesta, y lo que piensa de unas cuentas ya publicadas con una que no es.
func TestQueAspiranteCobra(t *testing.T) {
	x, _, mejor, otra, red, nota := conAspiranteQueCobra(t, nil, []int{8})
	ctx := t.Context()
	suya := func(c *falsa.Carrera) string { y, _ := premios.LeerConf(c.Conf); return y.Aspirante }
	for _, a := range x.as {
		a.Paso(ctx)
	}
	x.reloj.mas(2 * x.as[0].t.Gracia)
	buena := tipos.EnsenadoAspirante{ID: suya(mejor), Carrera: mejor.ID, Ultimo: mejor.Ultimo(), Nota: nota}
	k, err := x.as[4].calcularMias(ctx, 7)
	if err != nil || k.ensenado == nil || k.ensenado.Aspirante == nil || *k.ensenado.Aspirante != buena || k.ensenado.Carrera != red.ID {
		t.Fatalf("un puesto elige %+v (%v)", k.ensenado, err)
	}
	propone := func(i int, y *tipos.EnsenadoAspirante) (int, string) {
		intento := x.as[0].intento(7, x.reloj.ahora().Unix())
		s := x.propuestaFalsa(proponente(7, intento), 7, intento, func(p *tipos.Propuesta) {
			if p.Ensenado.Aspirante = y; y == nil {
				k, err := x.as[4].calcularMias(ctx, 7, true)
				if err != nil {
					t.Fatal(err)
				}
				p.U, p.Uso, p.Raiz, p.Datos = k.Unidades.String(), k.Uso.String(), hex.EncodeToString(k.Raiz[:]), hex.EncodeToString(k.Datos[:])
			}
		})
		n, e := x.post(i, "/v1/propuestas", cuerpoSobre{s}, nil)
		return n, e.Error
	}
	con := func(f func(y *tipos.EnsenadoAspirante)) *tipos.EnsenadoAspirante { y := buena; f(&y); return &y }
	casos := []struct {
		que  string
		y    *tipos.EnsenadoAspirante
		n    int
		dice string
	}{
		{"la buena", &buena, 200, ""},
		{"ninguna", nil, 409, codAspirante},
		{"la que menos supera", &tipos.EnsenadoAspirante{ID: suya(otra), Carrera: otra.ID, Ultimo: otra.Ultimo(), Nota: nota}, 409, codAspirante},
		{"la buena, con la carrera de la otra", con(func(y *tipos.EnsenadoAspirante) { y.Carrera, y.Ultimo = otra.ID, otra.Ultimo() }), 409, codAspirante},
		{"con otra nota", con(func(y *tipos.EnsenadoAspirante) { y.Nota = sobre.ID([]byte("otra")) }), 409, codAspirante},
		{"hasta antes de lo que se examinó", con(func(y *tipos.EnsenadoAspirante) {
			l, _ := x.as[4].c.Carreras.La(mejor.ID)
			y.Ultimo = l.Registros.Cadena[0].ID
		}), 409, codAspirante},
		{"hasta un apunte que no existe", con(func(y *tipos.EnsenadoAspirante) { y.Ultimo = sobre.ID([]byte("nada")) }), 409, codAspirante},
		{"mal escrita", con(func(y *tipos.EnsenadoAspirante) { y.ID = "ella" }), 400, "ensenado"},
	}
	for _, y := range casos {
		if n, dice := propone(6, y.y); n != y.n || dice != y.dice {
			t.Errorf("%s: contesta %d %s, y se esperaba %d %s", y.que, n, dice, y.n, y.dice)
		}
	}
	if n, dice := propone(8, &buena); n != 503 || dice != codAspirante {
		t.Errorf("quien no la puede comprobar contesta %d %s", n, dice)
	}
	// Pasado el plazo da igual que falte, pero nunca se firma una que no es.
	x.reloj.en(x.as[0].esperoHasta(7)+1, 0)
	for _, y := range casos {
		if n, _ := propone(6, y.y); (n == 200) != (y.y == nil || *y.y == buena) {
			t.Errorf("%s, pasado el plazo: contesta %d", y.que, n)
		}
	}
	// Ya publicadas. Con una aspirante que no es, se vetan, menos quien no lo puede saber. Sin ella, no.
	juzga := func(i int, y *tipos.EnsenadoAspirante) (bool, error) {
		sin, err := x.as[4].calcularMias(ctx, 7, true)
		if err != nil {
			t.Fatal(err)
		}
		inf := informeDe(sin.Cuentas, false)
		if y != nil {
			falsa := *sin.Cuentas
			falsa.Raiz, falsa.Datos = [32]byte{1}, [32]byte{2}
			inf = informeDe(&falsa, false)
		}
		bien, _, err := x.as[i].juzgar(ctx, cadena.Pendiente{Hay: true, Informe: inf, FinVentana: x.reloj.ahora().Unix() + libro.DiasVentana*x.r.Red.Perfil.Dia})
		return bien, err
	}
	if bien, err := juzga(6, nil); err != nil || !bien {
		t.Errorf("unas cuentas sin la aspirante, que está de más esperar, no le parecen bien: %v", err)
	}
	if bien, err := juzga(6, &buena); err != nil || bien {
		t.Errorf("unas cuentas falsas le parecen bien, o no lo sabe: %v", err)
	}
	if _, err := juzga(8, &buena); err == nil {
		t.Error("quien no puede comprobar a la aspirante vetaría unas cuentas en las que cobra")
	}
	if bien, err := juzga(8, nil); err != nil || !bien {
		t.Errorf("quien no la puede comprobar no ve bien las cuentas sin ella: %v", err)
	}
}

// Al pasar a ser la IA de la red, su carrera siguiente sigue desde la última suya que tenga nota. Las demás de cuando era aspirante las pudo abrir cualquiera: seguir una sería dejar que un extraño decida qué aprende.
func TestQueSigueAlSerLaDeLaRed(t *testing.T) {
	ia := falsa.IA("la que gana")
	p := &publicos{m: map[string][]byte{}}
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ia), conRegistro(func(int) *publicos { return p }))
	x.conNotas(p)
	_, u0 := x.carrera("la de siempre", x.r.Puestos[0], 2, 500) // la última de todas, y de otra IA
	c1, u1 := x.ponen(ia, "con nota", 1, map[string]int{"p": 50, "q": 50})
	c2, u2 := x.ponen(ia, "de un extraño", 2, map[string]int{"r": 9000, "s": 9000})
	x.todas(u0, u1, u2)
	x.nodos(3)
	lunes, _ := x.r.Reglas.Turnos(3)
	x.aprobarIA(p, 1, lunes, x.r.Otro("otra", 1000), ia)
	x.reloj.en(x.r.Reglas.InicioEpoca(3)+20, 0)
	x.mirarRegistro()
	x.as[0].pasoEnsenar(t.Context())
	sigue := func() string { c, _, _, _ := x.as[0].ParaSeguir(t.Context(), 3); return c }
	if c := sigue(); c != "" {
		t.Errorf("sin ninguna nota sigue a %.12s…", c)
	}
	x.aprobarNota(p, 1, c1, 5000, 6000, 0)
	x.reloj.mas(10 * time.Second)
	if c := sigue(); c != c1.ID {
		t.Errorf("sigue a %.12s…, y la que tiene nota es %.12s…", c, c1.ID)
	}
	x.aprobarNota(p, 2, c2, 0, 0, 0) // no superó a nadie
	x.reloj.mas(10 * time.Second)
	if c := sigue(); c != c1.ID {
		t.Errorf("sigue a %.12s…, que según su nota no superaba a la de la red", c)
	}
}

// La carrera de una semana se abre un poco antes de que empiece. Si esa semana la IA ya es otra, sigue desde lo de la nueva, y no desde lo último que se enseñó a la que deja el sitio.
func TestQueSigueLaQueSeAbreAntesDelRelevo(t *testing.T) {
	ia := falsa.IA("la que gana")
	p := &publicos{m: map[string][]byte{}}
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, ia), conRegistro(func(int) *publicos { return p }))
	x.conNotas(p)
	c0, u0 := x.carrera("la de siempre", x.r.Puestos[0], 2, 500)
	c1, u1 := x.ponen(ia, "con nota", 1, map[string]int{"p": 50, "q": 50})
	x.todas(u0, u1)
	x.nodos(3)
	lunes, _ := x.r.Reglas.Turnos(3)
	x.aprobarIA(p, 1, lunes, x.r.Otro("otra", 1000), ia)
	x.reloj.en(x.r.Reglas.InicioEpoca(3)-5, 0) // todavía es la semana 2, y contesta la de siempre
	x.mirarRegistro()
	x.as[0].pasoEnsenar(t.Context())
	x.aprobarNota(p, 1, c1, 5000, 6000, 0)
	if c, _, _, _ := x.as[0].ParaSeguir(t.Context(), 2); c != c0.ID {
		t.Fatalf("la prueba no empieza como tiene que empezar: esta semana se sigue a %.12s…", c)
	}
	if c, _, _, _ := x.as[0].ParaSeguir(t.Context(), 3); c != c1.ID {
		t.Errorf("la de la semana del relevo sigue a %.12s…, y la que tiene nota es %.12s…", c, c1.ID)
	}
}

// Cuando no se pueden comprobar los registros de la aspirante que cobró, se rehace todo lo demás con lo que dicen de ella las propias cuentas, y tiene que salir lo mismo. No dicen cuántos le enseñaron sin cobrar.
func TestLoQueDicenUnasCuentasDeUnaAspirante(t *testing.T) {
	p := perfilPrueba()
	p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 10_000}
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "lo que dicen", Perfil: p})
	d, x := func(n byte) common.Address { return common.Address{0: 9, 19: n} }, func(c string) string { return strings.Repeat(c, 64) }
	for que, hacen := range map[string]map[common.Address]int64{
		"cobran dos de cuatro":             {d(1): 500, d(2): 2500, d(3): 800, d(4): 200},
		"cobra una, y son justas":          {d(1): 500, d(3): 1, d(4): 1},
		"cobran todas, y más que antes no": {d(1): 1500, d(2): 1000, d(5): 7},
	} {
		en := libro.Entrada{Epoca: 8, Azar: r.Azar, Presupuesto: big.NewInt(1_000_000), Ensenanza: &libro.Ensenanza{Antes: &libro.Ensenaban{Semana: 1, Semanas: 2, De: map[common.Address]int64{d(1): 1500, d(2): 1000, d(5): 7}},
			Aspirantes: []libro.DeAspirante{{Aspirante: x("4"), Carrera: x("5"), Ultimo: x("6"), Nota: x("7"), Mejora: 6500, Supera: 7200, Unidades: hacen}}}}
		k, err := r.Reglas.Cerrar(en)
		if err != nil || k.Aspirante == nil {
			t.Fatal(que, err)
		}
		s, err := libro.LeerResumen(k.Resumen)
		if err != nil {
			t.Fatal(que, err)
		}
		y := en
		y.Ensenanza = &libro.Ensenanza{}
		y.Ensenanza.Aspirantes, y.Ensenanza.Antes = loQueDicen(s.Aspirante, r.Reglas.MinCuentas())
		if z, err := r.Reglas.Cerrar(y); err != nil || string(z.Resumen) != string(k.Resumen) {
			t.Errorf("%s: sale otra cosa (%v)\n%s", que, err, z.Resumen)
		}
	}
}

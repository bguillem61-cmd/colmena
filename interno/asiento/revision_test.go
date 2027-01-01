package asiento

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// mesaQueEsconde sirve una carrera menos lo que escribieron los equipos: la cadena se ve entera, y sus registros no se completan nunca.
func mesaQueEsconde(t *testing.T, c *falsa.Carrera) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "respuestas") {
			http.NotFound(w, r)
			return
		}
		c.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func (x *aula) inventada(c *falsa.Carrera, e uint32) *falsa.Carrera {
	hace := func(quien, por string) falsa.Aporte {
		return falsa.Aporte{Quien: x.alumno(quien), Fichas: 100_000, Por: x.alumno(por)}
	}
	for i := range 3 {
		c.Paso(x.ms(e, 0.3+0.1*float64(i)), false, []falsa.Aporte{hace("nueva 1", "nueva 2"), hace("nueva 2", "nueva 1")})
	}
	c.Paso(x.ms(e, 0.9), true, nil)
	return c
}

// examinan es lo que dice cada puesto que se examina de la semana 7, después de unas vueltas.
func (x *aula) examinan(hora int64) (l [][]DeAspirante) {
	for i, a := range x.as {
		var y []DeAspirante
		var err error
		for range 3 {
			a.pasoEnsenar(x.t.Context())
			a.pasoAspirantes(x.t.Context())
			if y, err = a.ParaExaminarAspirantes(x.t.Context(), 7, hora); err == nil {
				break
			}
		}
		if err != nil {
			x.t.Logf("puesto %d: %v", i, err)
		}
		l = append(l, y)
	}
	return l
}

// Un desconocido abre otra carrera de la misma aspirante, con trabajo inventado, y a unos puestos, o a todos, no les enseña lo que escribieron los equipos. De la buena está todo: pasado el plazo se examina, y
// los nueve eligen la misma, tengan o no la otra, porque manda el respaldo.
func TestEsconderOtraCarreraSuyaNoDejaSinExamen(t *testing.T) {
	for nombre, laTienen := range map[string]func(i int) bool{"a nadie": func(int) bool { return false }, "a cinco": func(i int) bool { return i < 5 }} {
		t.Run(nombre, func(t *testing.T) {
			ia := falsa.IA("la buena")
			x, _, _, u := enLaSemana7(t, nil, nil, ia)
			buena, u1 := x.ponen(ia, "la de siempre", 7, map[string]int{"b": 50, "d": 250})
			mala := x.inventada(falsa.De(ia, t.TempDir(), "la que esconde", x.alumno("quien ataca"), ""), 7)
			entera := httptest.NewServer(mala)
			t.Cleanup(entera.Close)
			esconde := mesaQueEsconde(t, mala)
			for i := range x.mesas {
				if x.mesas[i] = []string{u, u1, esconde}; laTienen(i) {
					x.mesas[i] = []string{u, u1, entera.URL}
				}
			}
			dia := x.r.Red.Perfil.Dia
			hora := x.r.Reglas.FinEpoca(7) + dia
			x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
			x.examinan(hora) // desde que acaba la semana, cada puesto va comprobando lo que tiene
			x.reloj.en(max(hora+diasRegistros*dia+1, x.reloj.ahora().Unix()), 0)
			con := 0
			for i, l := range x.examinan(hora) {
				if len(l) != 1 || l[0].Carrera != buena.ID || l[0].Respaldo != 50 {
					t.Errorf("el puesto %d examina %+v", i, l)
				}
				if ya, _ := x.as[i].c.Carreras.Hecha(mala.ID, mala.Ultimo(), x.ms(7, 0), x.ms(8, 0)); ya != nil {
					con++
				}
			}
			t.Logf("tenían entera la otra %d de los nueve", con)
		})
	}
}

// Con la nota aprobada, la carrera que se paga la dice ella: que haya otra de la misma aspirante sin sus registros no hace esperar ni un día a las cuentas, y cobra la de la nota.
func TestEsconderOtraCarreraSuyaNoHaceEsperarAlPago(t *testing.T) {
	ia := falsa.IA("la buena")
	x, p, red, u := enLaSemana7(t, nil, nil, ia)
	buena, u1 := x.ponen(ia, "la de siempre", 7, map[string]int{"b": 50, "d": 250, "e": 80})
	x.todas(u, u1, mesaQueEsconde(t, x.inventada(falsa.De(ia, t.TempDir(), "la que esconde", x.alumno("quien ataca"), ""), 7)))
	x.reloj.en(max(x.r.Reglas.FinEpoca(7)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, 7, red, 4000, 0, 0)
	x.aprobarNota(p, 7, buena, 6500, 7200, 50)
	x.alCorte(7)
	x.alDia(7)
	x.madurar(7)
	x.hastaPagada(7, 60)
	if y := x.iguales(7).Aspirante; y == nil || y.Carrera != buena.ID || y.R != 50 {
		t.Fatalf("cobra %+v", y)
	}
	if x.reloj.ahora().Unix() >= x.as[0].esperoHasta(7) {
		t.Error("ha hecho esperar a la semana")
	}
}

// A la IA de la red no se le puede hacer lo mismo: una carrera suya que no abrió un puesto no cuenta, le falte lo que le falte. Se examina la buena, y sin esperar.
func TestEsconderUnaCarreraDeLaRedNoParaSuExamen(t *testing.T) {
	x, _, red, u := enLaSemana7(t, nil, nil)
	mala, _ := x.carrera("la que esconde", x.alumno("quien ataca"), 7, 100_000)
	x.todas(u, mesaQueEsconde(t, mala))
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	for i, a := range x.as {
		var y *Examinable
		var err error
		for range 3 {
			a.pasoEnsenar(t.Context())
			if y, err = a.ParaExaminar(t.Context(), 7, hora); err == nil {
				break
			}
		}
		if err != nil || y == nil || y.Carrera != red.ID {
			t.Errorf("el puesto %d examina %+v, %v", i, y, err)
		}
	}
	if x.reloj.ahora().Unix() >= hora+diasRegistros*x.r.Red.Perfil.Dia {
		t.Error("ha tenido que esperar")
	}
}

// Al volver a encender un puesto todavía no se sabe quién enseñaba antes, y por lo que dicen sus cadenas las inventadas pesan más. No se tira nada hasta saberlo: si todos se actualizan a la vez, los registros de
// la buena solo están en ellos.
func TestAlVolverAEncenderNoSeTiraLaBuena(t *testing.T) {
	ia := falsa.IA("la buena")
	x, _, _, u := enLaSemana7(t, nil, nil, ia)
	buena := falsa.De(ia, t.TempDir(), "la de siempre", x.alumno("quien abre"), "")
	buena.Paso(x.ms(7, 0.3), false, []falsa.Aporte{{Quien: x.alumno("b"), Fichas: 50, Por: x.alumno("d")}, {Quien: x.alumno("d"), Fichas: 250, Por: x.alumno("b")}})
	buena.Paso(x.ms(7, 0.9), true, nil)
	mesa := httptest.NewServer(buena)
	us := []string{u, mesa.URL}
	for i := range 10 {
		s := httptest.NewServer(x.inventada(falsa.De(ia, t.TempDir(), fmt.Sprint("inventada ", i), x.alumno("quien ataca"), ""), 7))
		t.Cleanup(s.Close)
		us = append(us, s.URL)
	}
	x.todas(us...)
	hora := x.r.Reglas.FinEpoca(7) + x.r.Red.Perfil.Dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	for i, a := range x.as {
		if _, err := a.HistoriaDeEnsenar(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
		a.pasoEnsenar(t.Context())
		a.pasoEnsenar(t.Context())
		c, _ := a.c.Carreras.La(buena.ID)
		if l, err := os.ReadDir(filepath.Join(c.Registros.Carpeta, premios.DRespuestas)); err != nil || len(l) == 0 {
			t.Fatalf("al puesto %d no le ha llegado la buena: %v", i, err)
		}
	}
	mesa.Close() // acabó la semana
	for i := range x.as {
		x.cerrar(i)
		x.as[i] = nil
	}
	for i := range x.as {
		x.abrir(i)
	}
	x.reloj.en(x.reloj.ahora().Unix()+1, 0)
	for _, a := range x.as {
		a.pasoEnsenar(t.Context()) // su primera vuelta, todos a la vez
	}
	for i, l := range x.examinan(hora) {
		if len(l) != 1 || l[0].Carrera != buena.ID {
			t.Errorf("el puesto %d examina %+v", i, l)
		}
	}
}

// Quien comprueba unas cuentas desde su ordenador no baja todas las carreras que se le ocurran a cualquiera: solo las de la IA de la red y la de la aspirante que cobró. Si no, con unas decenas de inventadas no le
// cabría la que tiene que mirar, y no podría decir si se pagó bien.
func TestQuienCompruebaNoSeLlenaDeInventadas(t *testing.T) {
	x, p, mejor, _, _, _ := conAspiranteQueCobra(t, nil, nil)
	ia, us := falsa.IA("una"), slices.Clone(x.mesas[0])
	for i, n := 0, 0; n < 12; i++ {
		c := falsa.De(ia, t.TempDir(), fmt.Sprint("inventada ", i), x.alumno(fmt.Sprint("quien ataca ", i)), "")
		if c.ID > mejor.ID { // en la lista de un puesto van por orden, y quien las inventa elige cuáles enseña
			continue
		}
		s := httptest.NewServer(x.inventada(c, uint32(4+n%4)))
		t.Cleanup(s.Close)
		us, n = append(us, s.URL), n+1
	}
	x.todas(us...)
	x.hastaPagada(7, 60)
	if y := x.iguales(7).Aspirante; y == nil || y.Carrera != mejor.ID {
		t.Fatalf("cobra %+v", y)
	}
	c := x.fuera(nil)
	c.Reglas.Red.Contratos.Registro, c.Traer, c.Aspirantes = "0x"+strings.Repeat("5", 40), p.traer, x.as[0].c.Aspirantes
	var g *carreras.Guarda
	c.Carreras = func(d string) (*carreras.Guarda, error) {
		l := carreras.LimitesNormales
		l.Libre, l.Carreras = 0, 8 // de verdad son 48
		var err error
		g, err = carreras.Nueva(GuardaDeComprobar(c.Reglas, carreras.Config{Dir: d, Local: true, Interesa: Interesa(c.Reglas, Conocidas(c.Reglas, c.Aspirantes)), Cobra: Cobra(c.Reglas), Limites: &l, Comprobar: x.comprobar}))
		return g, err
	}
	z, err := c.Epoca(t.Context(), 7)
	if err != nil || !z.Coincide || z.SinMirar != "" || len(z.Avisos) != 0 {
		t.Errorf("desde fuera no sale igual: %v, sin mirar %q, %q", err, z.SinMirar, z.Avisos)
	}
	if n, hay := len(g.Todas()), len(x.as[0].c.Carreras.Todas()); n > 5 || hay < 14 {
		t.Errorf("ha bajado %d carreras de las %d que enseña un puesto", n, hay)
	}
}

// conPocoDisco le cambia a un puesto el sitio que tiene para lo de las aspirantes.
func (x *aula) conPocoDisco(i int, bytes int64) {
	a := x.as[i]
	l := carreras.LimitesNormales
	l.Libre, l.Ajeno, l.ParteAjeno = 0, bytes, 0
	g, err := carreras.Nueva(carreras.Config{Dir: x.t.TempDir(), Local: true, Interesa: Interesa(a.r, Conocidas(a.r, a.c.Aspirantes)), Reservada: Reservada(a.r), Aspirante: PesoDe(a.r, a.Ensenaban), Cobra: Cobra(a.r),
		Cada: time.Nanosecond, Ahora: a.c.Ahora, Limites: &l, Registro: a.reg, Mesas: func(context.Context) []string { return x.mesas[i] }, Comprobar: x.comprobar})
	if err != nil {
		x.t.Fatal(err)
	}
	a.c.Carreras = g
}

// Dos puestos con discos distintos no se llevan la contraria. A cuatro no les cabe la carrera buena de una aspirante, y sí otra suya que ha abierto cualquiera: callan, y la que se examina la dicen los otros cinco.
func TestQuienNoTieneSitioNoExaminaOtraCosa(t *testing.T) {
	ia := falsa.IA("la buena")
	x, _, _, u := enLaSemana7(t, nil, nil, ia)
	buena, u1 := x.ponen(ia, "la de siempre", 7, map[string]int{"b": 50, "d": 400_000})
	otra := falsa.De(ia, t.TempDir(), "la de cualquiera", x.alumno("quien ataca"), "")
	otra.Paso(x.ms(7, 0.3), false, []falsa.Aporte{{Quien: x.alumno("nueva 1"), Fichas: 100, Por: x.alumno("nueva 2")}, {Quien: x.alumno("nueva 2"), Fichas: 100, Por: x.alumno("nueva 1")}})
	otra.Paso(x.ms(7, 0.9), true, nil)
	s := httptest.NewServer(otra)
	t.Cleanup(s.Close)
	x.todas(u, u1, s.URL)
	for i := range 4 {
		x.conPocoDisco(i, 60_000)
	}
	dia := x.r.Red.Perfil.Dia
	hora := x.r.Reglas.FinEpoca(7) + dia
	x.reloj.en(max(hora+1, x.reloj.ahora().Unix()), 0)
	x.examinan(hora)
	x.reloj.en(max(hora+diasRegistros*dia+1, x.reloj.ahora().Unix()), 0)
	for i, l := range x.examinan(hora) {
		switch {
		case i < 4 && x.as[i].c.Carreras.NoCabe(buena.ID) == nil:
			t.Errorf("la prueba está mal hecha: al puesto %d le cabe", i)
		case i < 4 && len(l) != 0:
			t.Errorf("al puesto %d no le cabe la buena, y dice que se examine %+v", i, l)
		case i >= 4 && (len(l) != 1 || l[0].Carrera != buena.ID):
			t.Errorf("el puesto %d examina %+v", i, l)
		}
	}
}

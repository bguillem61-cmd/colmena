package asiento

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/examenes"
	"colmena/interno/premios/falsa"
)

// Lo que una persona sin puesto consigue que copien los nueve (carreras/llega.go), de punta a punta: que la semana honrada se pague igual.

// conRelevo dice si una cadena lleva alguno. En estas pruebas la gente no ha votado a nadie: el que aparece se lo ha inventado quien la enseña, y el programa de la carrera dice que esa cadena no vale.
func conRelevo(f string) bool {
	b, _ := os.ReadFile(f)
	return bytes.Contains(b, []byte("enjambre/relevo"))
}

func nadieHaVotado(_ context.Context, _, una, otra string) (bool, error) {
	return conRelevo(una) && !conRelevo(otra), nil
}

// queMiran son los nueve puestos, que preguntan al programa de la carrera por lo que les llega.
func queMiran(t *testing.T) *partida {
	y := &partida{aula: &aula{}}
	y.guardas = func(i int, c *carreras.Config) {
		c.Dia, c.Mejor = time.Duration(perfilPrueba().Dia)*time.Second, nadieHaVotado
		c.Cumple = func(_ context.Context, _, f string) (bool, error) { return !conRelevo(f), nil }
		c.Pagado = func(ctx context.Context, id string) string { return y.as[i].UltimoPagado(ctx, id) }
		c.Examinado = func(ctx context.Context, id string) string { return y.as[i].Examinado(ctx, id) }
		otros := c.Puestos
		c.Puestos = func() []string {
			if y.solo[i].Load() {
				return nil
			}
			return otros()
		}
	}
	y.empieza(t, nil)
	y.p = y.porSitio(0)
	return y
}

// ataca hace que los nueve pregunten a una mesa de cualquiera antes que a la honrada, y dice cuántos se quedan con lo suyo.
func (y *partida) ataca(mala *falsa.Carrera, honrada string, escritos []string) (n int) {
	suya := y.sirve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f := r.URL.Query().Get("ruta"); f != "" && !slices.Contains(escritos, strings.TrimPrefix(f, "respuestas/")) {
			http.NotFound(w, r) // los ficheros que nombran sus pasos no los da: así nadie los puede comprobar
			return
		}
		mala.ServeHTTP(w, r)
	}))
	y.todas(suya, honrada)
	for i := range y.g {
		y.mesas[i] = []string{suya}
		y.ensenale(i)
		y.mesas[i] = []string{suya, honrada}
		y.ensenale(i)
		if u, ok := y.g[i].La(mala.ID); ok && u.Registros.Ultimo() == mala.Ultimo() {
			n++
		}
	}
	return n
}

func TestLaSemanaHonradaSePagaAunqueCualquieraLaAlargue(t *testing.T) {
	gente := []string{"a", "b", "c"}
	for _, c := range []struct {
		que string
		// lo que pone detrás de la honrada, que va por el 4 % de la semana o acaba de abrirse
		abierta bool
		pone    func(y *partida, s *falsa.Carrera) *falsa.Carrera
	}{
		{"treinta y un pasos suyos, sin sus ficheros", false, func(y *partida, s *falsa.Carrera) *falsa.Carrera {
			x := s.Rama(y.t.TempDir())
			x.Relevo(y.ms(0, .0401), y.alumno("cualquiera"))
			for n := range 31 {
				x.Paso(y.ms(0, .0402+.0001*float64(n)), false, y.hacen(1000, "nueva 1", "nueva 2"))
			}
			return x
		}},
		{"el resto de la semana, por adelantado", false, func(y *partida, s *falsa.Carrera) *falsa.Carrera {
			x := s.Rama(y.t.TempDir())
			x.RelevoDePocos(y.ms(0, .2), y.alumno("a")) // cuando llegue su hora cumpliría las reglas: aquí el programa dice siempre que no, así que lo para antes la fecha
			for n := range 31 {
				x.Paso(y.ms(0, .21+.0015*float64(n)), false, nil)
			}
			return x
		}},
		{"un primer paso suyo en la que acaba de abrirse", true, func(y *partida, s *falsa.Carrera) *falsa.Carrera {
			x := s.RamaDe(y.t.TempDir(), y.alumno("cualquiera"))
			x.Paso(y.ms(0, .01), false, nil)
			return x
		}},
	} {
		t.Run(c.que, func(t *testing.T) {
			t.Parallel()
			y := queMiran(t)
			s, nodos := y.abreEn("la honrada", y.p[0], 0), y.nodos(3)
			ahora := .01
			if !c.abierta {
				ahora = .0435
				y.anda(s, false, 100, gente, .02, .04)
			}
			y.reloj.en(y.ms(0, ahora)/1000, 0)
			honrada, escritos := y.sirve(s), s.Escritos()
			if n := y.ataca(c.pone(y, s), honrada, escritos); n != 0 {
				t.Errorf("lo suyo lo copian %d de los 9", n)
			}
			y.anda(s, true, 100, gente, .2, .4, .6, .8, .98)
			y.epoca(0, nodos)
			y.alCorte(0)
			y.pasos(2, time.Second)
			examinan := 0
			for _, a := range y.as {
				if e, err := a.ParaExaminar(t.Context(), 0, y.r.Reglas.FinEpoca(0)+y.r.Red.Perfil.Dia); err == nil && e != nil && e.Apunte == s.Ultimo() {
					examinan++
				}
			}
			if _, si := y.publica(3); !si || examinan != 9 {
				t.Fatalf("publicada %v, y la examinarían %d de los 9", si, examinan)
			}
			y.hastaPagada(0, 60)
			if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != s.Ultimo() || r.Ensenado.T == 0 {
				t.Errorf("no cobra quien enseñó: %+v", r.Ensenado)
			}
		})
	}
}

// Los nueve conocen entera la carrera, y se reinician justo antes o justo después de la hora a la que se fija qué se examina. Dicen lo mismo que si no: antes, el que arrancaba un segundo después no conocía nada a su hora, y esa semana se quedaba sin nota.
func TestReiniciarALaHoraDeFijarNoDejaLaSemanaSinExamen(t *testing.T) {
	t.Parallel()
	for _, cuando := range []int64{-1, 1} {
		x := nuevaAula(t, nil)
		x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000})
		z := examenes.PlazosDe(x.r.Red, 0)
		buena := x.anda(x.abreEn("la buena", x.porSitio(0)[0], 0), true, 100, []string{"a", "b", "c"}, .05, .4, .98)
		x.ensenan([]*falsa.Carrera{buena})
		dicen := func() (n int) {
			for _, a := range x.as {
				for range 3 {
					a.pasoEnsenar(t.Context())
				}
				if e, err := a.ParaExaminar(t.Context(), 0, z.Abre, z.Cuenta); err == nil && e != nil && e.Apunte == buena.Ultimo() {
					n++
				}
			}
			return n
		}
		x.reloj.en(z.Cuenta-5, 0)
		if n := dicen(); n != 9 {
			t.Fatalf("antes de fijarlo lo saben %d", n)
		}
		x.reloj.en(z.Cuenta+cuando, 0)
		for i := range x.as {
			x.cerrar(i)
			x.abrir(i)
		}
		x.reloj.en(z.Cuenta+3, 0)
		if n := dicen(); n != 9 {
			t.Errorf("reiniciados %+d s de la hora de fijarlo, lo dicen %d de los 9", cuando, n)
		}
	}
}

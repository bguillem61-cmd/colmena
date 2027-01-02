package asiento

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/examenes"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

// Cuando otro puesto enseña una carrera distinta de la de aquí, cuál va antes sale de las mismas reglas con las que se elige: de la IA de la red, el orden de los puestos esa semana; de una misma aspirante, el apoyo y el trabajo. Y un paso que aquí no se conocía a una hora no vale para esa
// hora, aunque diga que es de antes.
func TestCualDeDosCarrerasVaAntes(t *testing.T) {
	ctx, ia := t.Context(), falsa.IA("la de siempre")
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, []aspirantes.Aspirante{ia}...))
	p, z := x.porSitio(0), examenes.PlazosDe(x.r.Red, 0)
	antes := x.anda(x.abreEn("la que va antes", p[0], 0), true, 10, []string{"a", "b"}, .05, .4, .98)
	despues := x.abreEn("la que va detrás", p[5], 0)
	despues.Paso(x.ms(0, .05), false, x.hacen(100, "a", "b", "c"))
	viejo := despues.Ultimo()
	mas, u := x.ponen(ia, "con más trabajo", 0, map[string]int{"p": 100, "q": 100})
	menos, v := x.ponen(ia, "con menos trabajo", 0, map[string]int{"r": 10, "s": 10})
	x.ensenan([]*falsa.Carrera{antes, despues})
	for i := range x.mesas {
		x.mesas[i] = append(x.mesas[i], u, v)
	}
	a := x.as[p[4]]
	mira := func(ahora int64) {
		x.reloj.en(ahora, 0)
		for range 4 {
			a.pasoEnsenar(ctx)
			a.AspirantesYPendientes(ctx, 0, z.Abre)
			a.pasoAspirantes(ctx)
		}
	}
	mira(z.Cuenta - 1)
	for _, y := range []struct {
		de         string
		una, otra  *falsa.Carrera
		va, seSabe bool
	}{{"", antes, despues, true, true}, {"", despues, antes, false, true}, {ia.ID(), mas, menos, true, true}, {ia.ID(), menos, mas, false, true}, {"", falsa.Nueva(t.TempDir(), "la que nadie ha visto", x.alumno("nadie"), ""), antes, false, false}} {
		ultimo := func(c *falsa.Carrera) Examinable { return Examinable{Carrera: c.ID, Apunte: c.Ultimo()} }
		if va, err := a.VaAntes(ctx, 0, y.de, ultimo(y.una), ultimo(y.otra)); va != y.va || (err == nil) != y.seSabe {
			t.Errorf("de «%.8s», la %.8s… va antes que la %.8s…: %v %v", y.de, y.una.ID, y.otra.ID, va, err)
		}
	}
	despues.Paso(x.ms(0, .8), false, x.hacen(100, "a", "b", "c")) // se enseña cuando ya se ha fijado
	mira(z.Cuenta + 3600)
	for _, y := range []struct {
		que, apunte string
		sabido      int64
		vale        bool
	}{{"el que ya se conocía", viejo, z.Cuenta, true}, {"el de después", despues.Ultimo(), z.Cuenta, false}, {"el de después, sin mirar cuándo", despues.Ultimo(), 0, true}} {
		if e, err := a.Examinar(ctx, 0, z.Abre, despues.ID, y.apunte, y.sabido); (err == nil) != y.vale {
			t.Errorf("%s: %+v %v", y.que, e, err)
		}
	}
}

// Trampa: una persona sin puesto enseña a tiempo las cadenas de varias aspirantes suyas y esconde lo que escribieron los equipos. Cuando se fijaba qué se examina los nueve las tenían pendientes, y de esas no decían que no. Salía el azar, miraba a quién le tocaba examinar cada una y enseñaba
// los ficheros solo de la que examinaban cuentas suyas: la nota la ponía ella. Ahora solo está pendiente la que ya tenía aquí todo y se está comprobando.
func TestLaPendienteNoSeEligeDespuesDelAzar(t *testing.T) {
	ctx, buena, suya := t.Context(), falsa.IA("la que no esconde nada"), falsa.IA("la que espera al azar")
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, []aspirantes.Aspirante{buena, suya}...))
	_, u := x.carrera("de la red", x.r.Puestos[0], 0, 100)
	_, v := x.ponen(buena, "la que no esconde nada", 0, map[string]int{"p": 100, "q": 100})
	c, _ := x.ponen(suya, "la que espera al azar", 0, map[string]int{"r": 100, "s": 100})
	esconde, err := url.Parse(mesaQueEsconde(t, c))
	if err != nil {
		t.Fatal(err)
	}
	var ya atomic.Bool
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ya.Load() {
			c.ServeHTTP(w, r)
			return
		}
		httputil.NewSingleHostReverseProxy(esconde).ServeHTTP(w, r)
	}))
	t.Cleanup(m.Close)
	x.todas(u, v, m.URL)
	z, dia := examenes.PlazosDe(x.r.Red, 0), x.r.Red.Perfil.Dia
	lento := 8 // tiene los ficheros a tiempo, y no le ha dado tiempo a comprobarlos
	miran := func(ahora int64, comprueba bool, sabido ...int64) (dicen, pendientes map[string]int) {
		x.reloj.en(ahora, 0)
		dicen, pendientes = map[string]int{}, map[string]int{}
		for i, a := range x.as {
			for range 4 {
				a.pasoEnsenar(ctx)
				a.AspirantesYPendientes(ctx, 0, z.Abre, sabido...)
				if comprueba || i != lento {
					a.pasoAspirantes(ctx)
				}
			}
			si, noSe, err := a.AspirantesYPendientes(ctx, 0, z.Abre, sabido...)
			if err != nil && ahora >= z.Cuenta {
				t.Error(err)
			}
			for _, y := range si {
				dicen[y.Aspirante]++
			}
			for _, y := range noSe {
				pendientes[y]++
			}
		}
		return dicen, pendientes
	}
	miran(z.Abre+dia/2, false)
	if d, p := miran(z.Cuenta+30, false, z.Cuenta); len(d) != 1 || d[buena.ID()] != 8 || len(p) != 1 || p[buena.ID()] != 1 {
		t.Errorf("al fijarlo dicen %v, y pendientes %v", d, p)
	}
	ya.Store(true)
	tarde := 0
	x.avisa = func(id string) {
		if id == c.ID {
			tarde++
		}
	}
	for _, horas := range []int64{2, 72} {
		if d, p := miran(z.Cuenta+horas*dia/24, true, z.Cuenta); len(d) != 1 || d[buena.ID()] != 9 || len(p) != 0 {
			t.Errorf("%d horas después dicen %v, y pendientes %v", horas, d, p)
		}
	}
	if tarde > 0 {
		t.Errorf("la que no estaba se ha comprobado %d veces", tarde)
	}
	if d, _ := miran(z.Cuenta+73*dia/24, true); d[suya.ID()] != 9 {
		t.Errorf("la prueba no prueba nada: sin fijarlo dicen %v", d)
	}
}

// Trampa: un puesto abre diez carreras de la IA de la red en las que no ha trabajado nadie. No valen para nada, pero para decir en «Estado» que las hay se comprobaban todas de una vez. Ahora, tres como mucho de cada vez, y de un puesto del que ya hay una con trabajo, ninguna más.
func TestParaDecirQueHayVariasNoSeCompruebanTodas(t *testing.T) {
	x := nuevaAula(t, nil)
	p, quien := x.porSitio(0), map[string]string{}
	pon := func(nombre string, c *falsa.Carrera) *falsa.Carrera { quien[c.ID] = nombre; return c }
	l := []*falsa.Carrera{pon("buena", x.anda(x.abreEn("la buena", p[0], 0), true, 100, []string{"a", "b", "c"}, .05, .4, .98))}
	for i := range 4 { // de otro, todas con trabajo
		l = append(l, pon("con trabajo", x.anda(x.abreEn(fmt.Sprint("con trabajo ", i), p[2], .01*float64(i)), true, 10, []string{"d", "e"}, .1, .5)))
	}
	for i := range 6 { // y de otro, vacías
		c := x.abreEn(fmt.Sprint("vacía ", i), p[8], .01*float64(i))
		c.Paso(x.ms(0, .3), false, nil)
		c.Paso(x.ms(0, .9), true, nil)
		l = append(l, pon("vacía", c))
	}
	x.ensenan(l)
	z, a := examenes.PlazosDe(x.r.Red, 0), x.as[p[4]]
	x.reloj.en(z.Abre+1, 0)
	for range 3 {
		a.pasoEnsenar(t.Context())
	}
	if e, err := a.ParaExaminar(t.Context(), 0, z.Abre); err != nil || e == nil || quien[e.Carrera] != "buena" {
		t.Fatal(e, err)
	}
	var van []string
	x.avisa = func(id string) { van = append(van, quien[id]) }
	for i, quiero := range [][]string{{"con trabajo", "vacía", "vacía"}, {"con trabajo", "vacía", "vacía", "vacía", "vacía", "vacía"}} {
		r, err := a.LasQueCompiten(t.Context(), 0, z.Abre)
		if err != nil || len(r) != 2 || quien[r[0].Carrera] != "buena" || quien[r[1].Carrera] != "con trabajo" || r[1].Puesto != p[2]+1 {
			t.Errorf("la %d.ª vez dice %+v %v", i+1, r, err)
		}
		if slices.Sort(van); !slices.Equal(van, quiero) {
			t.Errorf("la %d.ª vez ha comprobado %v", i+1, van)
		}
	}
}

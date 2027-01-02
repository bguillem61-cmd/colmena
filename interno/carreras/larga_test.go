package carreras

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// Una aspirante a la que enseña mucha gente puede tener más cadena de la que se le guarda. Entonces todos los puestos tienen que quedarse con la misma: de su último paso sale qué se examina, y si cada uno la cortara
// donde le pillase, según cuándo fue preguntando, no habría cinco que pidieran examinar lo mismo.
func TestLaCadenaLargaSeCortaIgualEnTodos(t *testing.T) {
	ctx, ahora := t.Context(), time.Unix(1_800_000_000, 0)
	c := falsa.Nueva(t.TempDir(), "aspirante 5", quien("cualquiera"), "")
	mesa := vigilar(t, c)
	nuevo := func(cambia func(*Config)) *Guarda {
		return guarda(t, &comprobadorFalso{}, func(x *Config) {
			x.Limites = &Limites{Total: 1 << 30, Carreras: 9, Suelta: 200_000, Ajenas: 2, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
			x.Reservada, x.Aspirante, x.Ahora = delPuesto("puesto 1"), deAspirantes, func() time.Time { return ahora }
			cambia(x)
		})
	}
	van := 0
	pasos := func(n int) {
		for range n {
			van++
			var l []falsa.Aporte
			for range 2 {
				l = append(l, falsa.Aporte{Quien: quien("a"), Fichas: 100, Por: quien("b")})
			}
			c.Paso(int64(1000*van), false, l)
		}
	}
	siempre := nuevo(func(x *Config) { x.Mesas = mesas(mesa.URL) }) // pregunta a cada poco
	aRatos := nuevo(func(x *Config) { x.Mesas = mesas(mesa.URL) })  // y este, cada muchos pasos
	for vuelta := range 60 {
		pasos(3)
		siempre.Paso(ctx)
		if vuelta%17 == 16 {
			aRatos.Paso(ctx)
		}
		ahora = ahora.Add(time.Minute)
	}
	m := http.NewServeMux()
	siempre.Rutas(m)
	puerta := httptest.NewServer(m)
	defer puerta.Close()
	alFinal := nuevo(func(x *Config) { x.Mesas = mesas(mesa.URL) })                                   // llega cuando ya ha acabado
	delOtro := nuevo(func(x *Config) { x.Puestos = func() []string { return []string{puerta.URL} } }) // y este solo la ve en otro puesto
	for range 4 {
		for _, g := range []*Guarda{siempre, aRatos, alFinal, delOtro} {
			g.Paso(ctx)
		}
		ahora = ahora.Add(time.Minute)
	}
	quiero, ok := siempre.La(c.ID)
	if n := len(quiero.Registros.Cadena); !ok || n < 60 || n%15 != 0 { // de los demás pasos, la mesa no guarda copia de lo aprendido
		t.Fatalf("guarda %d apuntes de 180", n)
	}
	if i, err := os.Stat(filepath.Join(quiero.Registros.Carpeta, premios.FApuntes)); err != nil || i.Size() > 200_000 {
		t.Fatal(i.Size(), err)
	}
	pedidos := mesa.cuantas("/apuntes")
	for range 5 {
		siempre.Paso(ctx)
		ahora = ahora.Add(time.Minute)
	}
	if n := mesa.cuantas("/apuntes"); n != pedidos {
		t.Errorf("lo que no cabe se vuelve a bajar: %d veces en cinco vueltas", n-pedidos)
	}
	for que, g := range map[string]*Guarda{"el que pregunta a ratos": aRatos, "el que llega al final": alFinal, "el que solo la ve en otro puesto": delOtro} {
		u, _ := g.La(c.ID)
		i, _ := os.Stat(filepath.Join(u.Registros.Carpeta, premios.FApuntes))
		if u.Registros.Ultimo() != quiero.Registros.Ultimo() {
			t.Errorf("%s guarda %d apuntes (%d bytes), y el que pregunta siempre, %d", que, len(u.Registros.Cadena), i.Size(), len(quiero.Registros.Cadena))
		}
	}
}

// Las carreras de las aspirantes se guardan meses, y entre todas tienen un tope. Las de las semanas ya cerradas son las primeras que se van: si contaran como las demás, con mucha gente enseñando la de la semana que
// empieza, que todavía pesa poco, no podría crecer, y esa IA se quedaría sin examen de ahí en adelante.
func TestLasSemanasCerradasDejanSitioALaNueva(t *testing.T) {
	x := deLlenas(t)
	larga := func(e, pasos int) *falsa.Carrera { // todas de la misma gente, que ya enseñaba
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("aspirante conocida ", 100-e), quien(fmt.Sprint("la de la semana ", e)), "")
		for i := range pasos {
			c.Paso(x.cero.Add(time.Duration(e)*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
		}
		x.us = append(x.us, vigilar(t, c).URL)
		return c
	}
	semana := func(ms int64) int { return int(time.UnixMilli(ms).Sub(x.cero) / sieteDias) }
	x.g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return semana(ms) < 5 }})
	var todas []*falsa.Carrera
	for e := range 10 {
		todas = append(todas, larga(e, 30))
	}
	x.vueltas(2, time.Minute)
	var una int64
	for _, c := range todas {
		u, _ := x.g.La(c.ID)
		if i, err := os.Stat(filepath.Join(x.g.c.Dir, c.ID, premios.FApuntes)); err != nil || len(u.Registros.Cadena) != 30 {
			t.Fatal("la prueba no empieza como tiene que empezar", err)
		} else {
			una = i.Size()
		}
	}
	x.g.l.CadenasAjenas = 10 * una // no cabe ni una más
	nueva := larga(10, 30)
	x.vueltas(3, time.Minute)
	if u, ok := x.g.La(nueva.ID); !ok || len(u.Registros.Cadena) != 30 || x.g.escritosDe(nueva.ID) != 30 {
		t.Errorf("la de la semana que empieza no cabe: %d apuntes", len(u.Registros.Cadena))
	}
	quedan := func(cuando string) {
		for e, c := range todas {
			if _, esta := x.g.La(c.ID); esta != (e > 0) { // se va la más vieja de las cerradas, y ninguna más
				t.Errorf("%s, semana %d: %v", cuando, e, esta)
			}
		}
	}
	quedan("al llegar la nueva")
	// Y una inventada, en la que no hay nadie que ya enseñara, no quita ninguna: si no, con unas cuantas se borraría en todos los puestos con qué repetir las cuentas de una aspirante.
	inventada := falsa.Nueva(t.TempDir(), "aspirante 7", quien("quien ataca"), "")
	for i := range 30 {
		inventada.Paso(x.cero.Add(10*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	}
	x.us = append(x.us, vigilar(t, inventada).URL)
	x.vueltas(3, time.Minute)
	quedan("con una inventada")
	if u, ok := x.g.La(inventada.ID); !ok || len(u.Registros.Cadena) == 30 || x.g.NoCabe(inventada.ID) == nil {
		t.Error("la prueba está mal hecha: la inventada cabe")
	}
}

// De una carrera más larga de lo que se guarda, lo que se guarda se puede tener entero. Si un día no cupo lo que escribieron sus equipos y después sí, deja de contar como que aquí no cabe: si no, este puesto callaría
// para siempre sobre esa aspirante.
func TestLaLargaQueYaCabeDejaDeFaltar(t *testing.T) {
	x := deLlenas(t)
	c := falsa.Nueva(t.TempDir(), "aspirante conocida 5", quien("la larga"), "")
	for i := range 40 {
		c.Paso(x.cero.Add(10*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	}
	x.us = append(x.us, vigilar(t, c).URL)
	x.g.l.Suelta, x.g.l.Ajeno = 30_000, 26_000 // la cadena cabe, y lo demás no
	x.vueltas(2, time.Minute)
	u, ok := x.g.La(c.ID)
	if n := len(u.Registros.Cadena); !ok || n != 15 || x.g.escritosDe(c.ID) == 15 || x.g.NoCabe(c.ID) == nil {
		t.Fatalf("la prueba está mal hecha: guarda %d apuntes y %d escritos; %v", n, x.g.escritosDe(c.ID), x.g.NoCabe(c.ID))
	}
	x.g.l.Ajeno = 1 << 30
	x.vueltas(2, time.Minute)
	if n := x.g.escritosDe(c.ID); n != 15 || x.g.NoCabe(c.ID) != nil {
		t.Errorf("guarda %d escritos de 15, y dice: %v", n, x.g.NoCabe(c.ID))
	}
}

// De las aspirantes, lo que escribieron los equipos también tiene un tope entre todas, y se guarda hasta que se cierran las cuentas, más de un mes. Cuando se llena, lo de las semanas ya comprobadas deja sitio a lo de
// la que empieza: si no, con unos quince equipos sin parar, la siguiente no se podría comprobar.
func TestLoYaComprobadoDejaSitioALoNuevo(t *testing.T) {
	x := deLlenas(t)
	fin := func(ms int64) int64 { // de su semana
		return x.cero.Add((time.UnixMilli(ms).Sub(x.cero)/sieteDias + 1) * sieteDias).UnixMilli()
	}
	x.g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(int64) bool { return false }, Corte: func(ms int64) int64 { return fin(ms) + 60_000 }})
	pon := func(nombre string, e int) *falsa.Carrera {
		c := falsa.Nueva(t.TempDir(), nombre, quien(nombre), "")
		for i := range 4 {
			c.Paso(x.cero.Add(time.Duration(e)*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 90_000, Por: quien("b")}})
		}
		x.us = append(x.us, vigilar(t, c).URL)
		return c
	}
	vieja, sin := pon("aspirante conocida 9", 9), pon("aspirante conocida 8", 9)
	x.vueltas(3, time.Minute)
	desde := x.cero.Add(9 * sieteDias).UnixMilli()
	if s, err := x.g.Semana(t.Context(), vieja.ID, vieja.Ultimo(), desde, desde+sieteDias.Milliseconds()); err != nil || s.T == 0 {
		t.Fatal("no se comprueba la de la semana de antes:", err)
	}
	x.g.medir()
	x.g.l.Ajeno = x.g.ajeno + x.g.ajeno/20 // casi lleno
	nueva := pon("aspirante conocida 5", 10)
	x.vueltas(3, time.Minute)
	if v, s, n := x.g.escritosDe(vieja.ID), x.g.escritosDe(sin.ID), x.g.escritosDe(nueva.ID); v != 0 || s != 4 || n != 4 {
		t.Errorf("quedan %d de la comprobada, %d de la que está sin comprobar y %d de la nueva", v, s, n)
	}
	if s, err := x.g.Hecha(vieja.ID, vieja.Ultimo(), desde, desde+sieteDias.Milliseconds()); err != nil || s.T == 0 {
		t.Error("y lo que salió al comprobarla ya no se sabe:", err)
	}
}

// Quien comprueba unas cuentas desde su ordenador pregunta una vez a cada puesto. Si lo de esa semana no da tiempo a bajarlo en lo que dura una visita, sigue: si no, con mucha gente enseñando nadie de fuera podría
// comprobar nada.
func TestQuienPreguntaUnaVezLoBajaEntero(t *testing.T) {
	c := falsa.Nueva(t.TempDir(), "la de la red", quien("puesto 1"), "")
	for i := range 40 {
		c.Paso(int64(1000*(i+1)), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	}
	uno := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(vigilar(t, c).URL) })
	uno.Paso(t.Context())
	m := http.NewServeMux()
	uno.Rutas(m)
	puesto := func(tarda time.Duration) (url string, dados *atomic.Int64) {
		dados = new(atomic.Int64)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/fichero") {
				time.Sleep(tarda)
				dados.Add(1)
			}
			m.ServeHTTP(w, r)
		}))
		t.Cleanup(s.Close)
		return s.URL, dados
	}
	nuevo := func() *Guarda {
		return guarda(t, &comprobadorFalso{}, func(x *Config) { x.Limites.Vuelta = 300 * time.Millisecond })
	}
	lejos, _ := puesto(20 * time.Millisecond)
	fuera := nuevo()
	if fuera.DePuesto(t.Context(), lejos, "") == nil || fuera.escritosDe(c.ID) == 40 {
		t.Fatal("la prueba está mal hecha: ha dado tiempo en una visita")
	}
	rondas := 0
	if l := fuera.EnteroDePuestos(t.Context(), []string{lejos}, "", func(int64) { rondas++ }); len(l) > 0 || fuera.escritosDe(c.ID) != 40 || rondas == 0 {
		t.Errorf("ha bajado %d de 40 en %d rondas más: %v", fuera.escritosDe(c.ID), rondas, l)
	}
	// Uno que da un fichero por visita no hace esperar a los demás: si se le preguntara hasta que acabase, con miles de ficheros no acabaría nunca, y los puestos son justo a quienes se está comprobando.
	aGotas, dados := puesto(200 * time.Millisecond)
	otro := nuevo()
	if l := otro.EnteroDePuestos(t.Context(), []string{aGotas, lejos}, "", nil); otro.escritosDe(c.ID) != 40 {
		t.Errorf("con uno a gotas ha bajado %d de 40: %v", otro.escritosDe(c.ID), l)
	}
	if n := dados.Load(); n == 0 || n > 30 {
		t.Errorf("el que los da a gotas ha dado %d de 40", n)
	}
	// Y con uno que no da nada se acaba enseguida.
	nada := httptest.NewServer(http.NotFoundHandler())
	defer nada.Close()
	if l := nuevo().EnteroDePuestos(t.Context(), []string{nada.URL}, c.ID, func(int64) { t.Error("sigue preguntando a quien no da nada") }); len(l) != 1 {
		t.Errorf("no dice quién no los dio: %v", l)
	}
}

// El sitio de las aspirantes sale del disco: 25 GB como poco, la cuarta parte del que haya libre si es más, y nunca tanto que con todo lo demás se pase del tope del servidor.
func TestElSitioDeLasAspirantesSaleDelDisco(t *testing.T) {
	const gb = 1 << 30
	for _, x := range []struct{ disco, quiero int64 }{{10, 25}, {80, 25}, {100, 25}, {200, 50}, {1000, 90}} {
		if n := LimitesNormales.ajenoCon(x.disco * gb); n != x.quiero*gb {
			t.Errorf("con %d GB libres guarda %d", x.disco, n/gb)
		}
	}
	fijo := Limites{Total: 100 * gb, Ajeno: 60_000}
	if n := fijo.ajenoCon(500 * gb); n != 60_000 {
		t.Error("sin parte, lo que se diga:", n)
	}
}

// Dos cadenas que crecen a la vez no pasan entre las dos del tope: la segunda no mira si cabe hasta que la primera está guardada. Aquí a la primera se la para justo después de mirarlo.
func TestDosQueCrecenALaVezNoPasanDelTope(t *testing.T) {
	x := deLlenas(t)
	x.g.l.CadenasAjenas = 0
	type una struct {
		k *carrera
		f fuente
		l []*premios.Apunte
	}
	var dos []una
	var ocupa int64
	for i := range 2 {
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("aspirante ", 5+i), quien(fmt.Sprint("persona ", i)), "")
		for j := range 20 {
			c.Paso(x.cero.Add(10*sieteDias+time.Duration(j+1)*time.Second).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
		}
		f := fuente{g: x.g, http: x.g.mesa, base: vigilar(t, c).URL}
		l, err := f.apuntes(t.Context(), c.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		conf, err := premios.LeerConf(c.Conf)
		if err != nil {
			t.Fatal(err)
		}
		r := &premios.Registros{Conf: conf}
		if err := r.Seguir(l[0]); err != nil {
			t.Fatal(err)
		}
		k, err := x.g.estrenar(f, c.Conf, r)
		if err != nil {
			t.Fatal(err)
		}
		if f.ajena = true; i == 0 {
			for _, e := range l[1:] {
				ocupa += int64(len(e.Linea)) + 1
			}
		}
		dos = append(dos, una{k, f, l[1:]})
	}
	x.g.l.Ajeno = x.g.ajeno + ocupa*3/2 // cabe una
	dos[0].k.ojo.RLock()                // alguien la está leyendo: mirará si cabe, y para guardarla tendrá que esperar
	salen := make([]error, 2)
	var w sync.WaitGroup
	for i, y := range dos {
		w.Go(func() { salen[i] = x.g.crecer(y.f, y.k, y.l) })
		time.Sleep(50 * time.Millisecond)
	}
	dos[0].k.ojo.RUnlock()
	w.Wait()
	if x.g.ajeno > x.g.l.Ajeno || salen[0] != nil || !errors.Is(salen[1], errLleno) {
		t.Errorf("ocupan %d y el tope es %d; %v, %v", x.g.ajeno, x.g.l.Ajeno, salen[0], salen[1])
	}
}

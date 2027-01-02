package carreras

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"colmena/interno/premios"
	"colmena/interno/premios/falsa"

	"github.com/ethereum/go-ethereum/common"
)

// deAspirantes: en estas pruebas son de aspirantes las que se llaman «aspirante N», y N es lo que pesan. De las que se llaman «aspirante conocida N», lo que hizo la cuenta que la abrió, que ya enseñaba a la IA de
// la red.
func deAspirantes(r *premios.Registros) (p Peso, si bool) {
	n, si := strings.CutPrefix(r.Conf.Nombre, "aspirante ")
	if x, con := strings.CutPrefix(n, "conocida "); con {
		n, _ := strconv.ParseInt(x, 10, 64)
		p.Ya = map[common.Address]int64{r.Cadena[0].Quien: n}
	} else {
		p.Todas, _ = strconv.ParseInt(n, 10, 64)
	}
	return p, si
}

func (g *Guarda) escritosDe(id string) int {
	l, _ := os.ReadDir(filepath.Join(g.c.Dir, id, premios.DRespuestas))
	return len(l)
}

// De las aspirantes se guarda todo solo de las primeras, y de unas cuantas más la cadena. Por muchas que abran, la de la IA de la red tiene su sitio.
func TestLasDeAspirantesNoQuitanSitio(t *testing.T) {
	ctx, ahora := t.Context(), time.Unix(1_800_000_000, 0)
	var us []string
	var todas = map[string]string{}
	pon := func(nombre, abre string, pasos int) string {
		c := abiertaPor(t, nombre, quien(abre), pasos)
		us, todas[nombre] = append(us, vigilar(t, c).URL), c.ID
		return c.ID
	}
	for i := range 20 {
		pon(fmt.Sprint("aspirante ", 100+i), fmt.Sprint("cualquiera ", i), 2)
	}
	conocida := pon("aspirante conocida 5", "otro cualquiera", 2)
	l := &Limites{Total: 1 << 30, Carreras: 2, Seguidas: 2, Sueltas: 1, Suelta: 1 << 20, Ajenas: 3, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Aspirante, x.Ahora = mesas(us...), l, delPuesto("puesto 1", "puesto 2"), deAspirantes, func() time.Time { return ahora }
	})
	vueltas := func(n int) {
		for range n {
			g.Paso(ctx)
			ahora = ahora.Add(61 * time.Minute) // las que no son de las primeras dejan el sitio a las que esperan
		}
	}
	vueltas(12)
	enteras := func() (l []string) {
		for n, id := range todas {
			if g.escritosDe(id) > 0 {
				l = append(l, n)
			}
		}
		slices.Sort(l)
		return l
	}
	if e := enteras(); !slices.Equal(e, []string{"aspirante 118", "aspirante 119", "aspirante conocida 5"}) {
		t.Fatalf("se guardan enteras %q", e)
	}
	if n := len(g.Todas()); n > 12 {
		t.Errorf("se guardan %d", n)
	}
	// Con todo eso dentro, las de la IA de la red caben las dos, y enteras. Y una más de la red, no: sus topes son los de siempre.
	buena, otra := pon("la buena", "puesto 1", 3), pon("otra buena", "puesto 2", 1)
	g.c.Mesas = mesas(us...)
	g.Paso(ctx)
	if g.escritosDe(buena) != 6 || g.escritosDe(otra) != 2 {
		t.Fatalf("no han cabido: %d y %d", g.escritosDe(buena), g.escritosDe(otra))
	}
	tercera := pon("la tercera", "puesto 1", 1)
	g.c.Mesas = mesas(us...)
	if g.Paso(ctx); g.escritosDe(tercera) != 0 {
		t.Error("las de la IA de la red ocupan los sitios de las aspirantes")
	}
	if u, _ := g.La(buena); func() bool { _, si := g.deAspirante(u.Registros); return si }() {
		t.Fatal()
	}
	// Si crece otra y pasa delante, a la que sale se le quita lo que ocupa. La cadena se queda.
	if g.escritosDe(todas["aspirante 118"]) == 0 {
		t.Fatal()
	}
	g.c.Aspirante = func(r *premios.Registros) (Peso, bool) {
		p, si := deAspirantes(r)
		if r.Conf.ID == todas["aspirante 118"] {
			p.Todas = 0
		}
		return p, si
	}
	if vueltas(2); g.escritosDe(todas["aspirante 118"]) != 0 || g.escritosDe(conocida) == 0 {
		t.Errorf("siguen enteras %q", enteras())
	}
}

// Lo aprendido hay que cogerlo en cuanto acaba la semana. Quien abra muchas carreras vacías no puede hacer que se quede sin coger lo de otra.
func TestDeLaSemanaNadieQuitaElTurno(t *testing.T) {
	ctx := t.Context()
	var us []string
	pon := func(nombre, abre string) { us = append(us, vigilar(t, abiertaPor(t, nombre, quien(abre), 1)).URL) }
	for i := range 5 {
		pon(fmt.Sprint("aspirante ", 100+i), fmt.Sprint("cualquiera ", i))
	}
	for i := range 4 {
		pon(fmt.Sprint("de la red ", i), "puesto 1")
	}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Aspirante = mesas(us...), &Limites{Total: 1 << 30, Carreras: 9, Suelta: 1 << 20, Ajenas: 2, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}, delPuesto("puesto 1"), deAspirantes
	})
	g.Paso(ctx)
	if n := len(g.Todas()); n != 9 {
		t.Fatalf("solo se conocen %d", n)
	}
	ms := g.Todas()[0].Registros.Cadena[0].Ms
	red, suyas := 0, []string{}
	for _, u := range g.DeLaSemana(ms-86_400_000, ms+86_400_000) {
		if strings.HasPrefix(u.Conf.Nombre, "aspirante") {
			suyas = append(suyas, u.Conf.Nombre)
		} else {
			red++
		}
	}
	if slices.Sort(suyas); red != 3 || !slices.Equal(suyas, []string{"aspirante 103", "aspirante 104"}) {
		t.Errorf("se coge lo de %d de la red y lo de %q", red, suyas)
	}
	if l := g.DeLaSemana(0, 1); len(l) != 0 {
		t.Errorf("%d carreras de otra semana", len(l))
	}
}

// Si falta sitio para lo de la IA de la red, se va antes lo que escribieron los equipos de las aspirantes: primero, los de la que tiene menos trabajo. Y ellas no pasan de su tope.
func TestSiFaltaSitioSeVaAntesLoDeLasAspirantes(t *testing.T) {
	ctx := t.Context()
	pesada := func(nombre, abre string) *falsa.Carrera { // lo que escriben los equipos ocupa mucho más que la cadena, como en las de verdad
		c := falsa.Nueva(t.TempDir(), nombre, quien(abre), "")
		for i := range 8 {
			c.Paso(int64(1000*(i+1)), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 9000, Por: quien("b")}, {Quien: quien("b"), Fichas: 9000, Por: quien("a")}})
		}
		return c
	}
	poca, mucha := pesada("aspirante 1", "uno"), pesada("aspirante 2", "otro")
	l := &Limites{Total: 1 << 30, Carreras: 5, Suelta: 1 << 20, Ajenas: 3, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	us := []string{vigilar(t, poca).URL, vigilar(t, mucha).URL}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Aspirante = func(context.Context) []string { return us }, l, delPuesto("puesto 1"), deAspirantes
	})
	g.Paso(ctx)
	if g.escritosDe(poca.ID) != 16 || g.escritosDe(mucha.ID) != 16 || g.ajeno == 0 || g.ajeno != g.ocupa {
		t.Fatalf("no se han guardado: %d y %d, %d de %d bytes", g.escritosDe(poca.ID), g.escritosDe(mucha.ID), g.ajeno, g.ocupa)
	}
	red := pesada("la de la red", "puesto 1")
	us = append(us, vigilar(t, red).URL)
	g.l.Total = g.ocupa + g.ocupa/4 // sitio para la mitad de la que llega
	g.Paso(ctx)
	if g.escritosDe(red.ID) != 16 {
		t.Fatalf("de la de la red solo caben %d", g.escritosDe(red.ID))
	}
	if g.escritosDe(poca.ID) != 0 || len(g.Todas()) != 3 {
		t.Errorf("no se ha hecho sitio con lo de la que tiene menos trabajo: quedan %d y %d", g.escritosDe(poca.ID), g.escritosDe(mucha.ID))
	}
	for range 3 { // y no lo vuelven a llenar a costa de ella
		g.Paso(ctx)
	}
	if g.escritosDe(red.ID) != 16 {
		t.Error("las aspirantes le han quitado el sitio")
	}
	// Con su propio tope, no lo pasan aunque haya sitio.
	l = &Limites{Total: 1 << 30, Carreras: 5, Suelta: 1 << 20, Ajenas: 3, Ajeno: 60_000, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	g = guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Aspirante = func(context.Context) []string { return us }, l, delPuesto("puesto 1"), deAspirantes
	})
	for range 2 {
		g.Paso(ctx)
	}
	if g.ajeno > 60_000 || g.escritosDe(red.ID) != 16 || g.escritosDe(poca.ID)+g.escritosDe(mucha.ID) > 31 {
		t.Errorf("las aspirantes ocupan %d bytes, con %d y %d ficheros", g.ajeno, g.escritosDe(poca.ID), g.escritosDe(mucha.ID))
	}
}

// Comprobar una semana puede tardar horas. Si es la de una aspirante y hace falta una de la IA de la red, la de la aspirante se corta y se hace después.
func TestComprobarAUnaAspiranteCedeElTurno(t *testing.T) {
	ctx, f := t.Context(), &comprobadorFalso{}
	suya, red := abiertaPor(t, "aspirante 1", quien("uno"), 2), abiertaPor(t, "la de la red", quien("puesto 1"), 2)
	empieza, libre := make(chan struct{}, 9), make(chan struct{})
	g := guarda(t, f, func(x *Config) {
		x.Mesas, x.Reservada, x.Aspirante = mesas(vigilar(t, suya).URL, vigilar(t, red).URL), delPuesto("puesto 1"), deAspirantes
		de := x.Comprobar
		x.Comprobar = func(ctx context.Context, carpeta string, desde, hasta int64) (Comprobada, error) {
			if r, err := premios.Abrir(carpeta, ""); err != nil || r.Conf.ID != suya.ID {
				return de(ctx, carpeta, desde, hasta)
			}
			empieza <- struct{}{}
			select {
			case <-libre:
				return de(ctx, carpeta, desde, hasta)
			case <-ctx.Done():
				return Comprobada{}, ctx.Err()
			}
		}
	})
	g.Paso(ctx)
	if _, err := g.Hecha(suya.ID, suya.Ultimo(), 0, 9999); !errors.Is(err, ErrSinComprobar) {
		t.Fatal("dice que ya está comprobada:", err)
	}
	sale := make(chan error, 1)
	go func() { _, err := g.Semana(ctx, suya.ID, suya.Ultimo(), 0, 9999); sale <- err }()
	<-empieza
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	if s, err := g.Semana(c, red.ID, red.Ultimo(), 0, 9999); err != nil || s.T == 0 {
		t.Fatal("la de la IA de la red espera a la de una aspirante:", err)
	}
	if err := <-sale; !errors.Is(err, ErrSinComprobar) {
		t.Error("la que se ha cortado no dice que se hará después:", err)
	}
	close(libre)
	if s, err := g.Semana(ctx, suya.ID, suya.Ultimo(), 0, 9999); err != nil || s.T == 0 {
		t.Error("después no se comprueba:", err)
	}
	if s, err := g.Hecha(suya.ID, suya.Ultimo(), 0, 9999); err != nil || s.T == 0 {
		t.Error("y no se recuerda:", err)
	}
}

// Y mientras se comprueba una de la IA de la red, la de una aspirante no se queda en la cola: contesta que después. Cuando acaba la otra, que tarda, puede que haga falta antes la de otra semana, y la que estaba esperando se ponía delante.
func TestLaDeUnaAspiranteNoHaceCola(t *testing.T) {
	ctx, f := t.Context(), &comprobadorFalso{}
	suya, red := abiertaPor(t, "aspirante 1", quien("uno"), 2), abiertaPor(t, "la de la red", quien("puesto 1"), 2)
	empieza, libre := make(chan struct{}, 9), make(chan struct{})
	g := guarda(t, f, func(x *Config) {
		x.Mesas, x.Reservada, x.Aspirante = mesas(vigilar(t, suya).URL, vigilar(t, red).URL), delPuesto("puesto 1"), deAspirantes
		de := x.Comprobar
		x.Comprobar = func(ctx context.Context, carpeta string, desde, hasta int64) (Comprobada, error) {
			if r, err := premios.Abrir(carpeta, ""); err == nil && r.Conf.ID == red.ID {
				empieza <- struct{}{}
				<-libre
			}
			return de(ctx, carpeta, desde, hasta)
		}
	})
	g.Paso(ctx)
	sale := make(chan error, 1)
	go func() { _, err := g.Semana(ctx, red.ID, red.Ultimo(), 0, 9999); sale <- err }()
	<-empieza
	c, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	if _, err := g.Semana(c, suya.ID, suya.Ultimo(), 0, 9999); !errors.Is(err, ErrSinComprobar) || c.Err() != nil {
		t.Error("se queda esperando a que acabe la de la IA de la red:", err)
	}
	close(libre)
	if err := <-sale; err != nil {
		t.Fatal(err)
	}
	if s, err := g.Semana(ctx, suya.ID, suya.Ultimo(), 0, 9999); err != nil || s.T == 0 {
		t.Error("después no se comprueba:", err)
	}
}

// Ataque: una cuenta que sí enseñaba antes a la IA de la red abre muchas carreras de aspirantes para llenar los sitios y que no quepa la de los demás. Solo le cuenta la que más pesa.
func TestUnaCuentaNoLlenaLosSitios(t *testing.T) {
	var us []string
	for i := range 6 {
		us = append(us, vigilar(t, abiertaPor(t, fmt.Sprint("aspirante conocida ", 1000+i), quien("quien ataca"), 1)).URL)
	}
	buena := abiertaPor(t, "aspirante conocida 5", quien("de verdad"), 1)
	us = append(us, vigilar(t, buena).URL)
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Aspirante = mesas(us...), &Limites{Total: 1 << 30, Carreras: 9, Suelta: 1 << 20, Ajenas: 2, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}, deAspirantes
	})
	g.Paso(t.Context())
	g.Paso(t.Context())
	if g.escritosDe(buena.ID) == 0 {
		t.Error("la buena se ha quedado sin sitio")
	}
	enteras := 0
	for _, u := range g.Todas() {
		if g.escritosDe(u.Conf.ID) > 0 {
			enteras++
		}
	}
	if enteras != 2 {
		t.Errorf("se guardan enteras %d", enteras)
	}
}

// Ataque: muchas carreras inventadas con cadenas largas. Las cadenas se tienen en la memoria, y en un servidor de 1 GB no cabrían: entre las de las aspirantes no pasan de un tope, y se quedan las que más pesan.
func TestLasCadenasDeAspirantesNoLlenanLaMemoria(t *testing.T) {
	ctx := t.Context()
	var us []string
	ids := map[string]string{}
	var una int64 // lo que ocupa la cadena de una
	pon := func(nombre, abre string, pasos int) {
		c := abiertaPor(t, nombre, quien(abre), pasos)
		us, ids[nombre] = append(us, vigilar(t, c).URL), c.ID
		if i, err := os.Stat(filepath.Join(c.Dir, premios.FApuntes)); err == nil && pasos == 30 {
			una = max(una, i.Size())
		}
	}
	for i := range 6 {
		pon(fmt.Sprint("aspirante ", 100+i), fmt.Sprint("cualquiera ", i), 30)
	}
	pon("aspirante conocida 5", "de verdad", 30)
	pon("de la red", "puesto 1", 60)
	l := &Limites{Total: 1 << 30, Carreras: 9, Suelta: 1 << 20, Ajenas: 5, CadenasAjenas: una * 5 / 2, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Limites, x.Reservada, x.Aspirante = mesas(us...), l, delPuesto("puesto 1"), deAspirantes
	})
	ocupa := func(id string) int64 {
		i, err := os.Stat(filepath.Join(g.c.Dir, id, premios.FApuntes))
		if err != nil {
			return 0
		}
		return i.Size()
	}
	for vuelta := range 4 {
		g.Paso(ctx)
		n := int64(0)
		for nombre, id := range ids {
			if strings.HasPrefix(nombre, "aspirante") {
				n += ocupa(id)
			}
		}
		if n > l.CadenasAjenas+una/3 { // el primer apunte de cada una entra siempre
			t.Fatalf("vuelta %d: ocupan %d, y el tope es %d", vuelta, n, l.CadenasAjenas)
		}
	}
	entera := func(nombre string) bool {
		u, ok := g.La(ids[nombre])
		return ok && len(u.Registros.Cadena) >= 30
	}
	if !entera("aspirante conocida 5") || !entera("aspirante 105") || entera("aspirante 100") {
		t.Errorf("no se quedan las que más pesan (cada cadena ocupa %d): %v %v %v", una, entera("aspirante conocida 5"), entera("aspirante 105"), entera("aspirante 100"))
	}
	if u, ok := g.La(ids["de la red"]); !ok || len(u.Registros.Cadena) != 60 {
		t.Error("la de la IA de la red no está entera")
	}
}

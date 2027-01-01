package carreras

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
)

// llenas prepara un sitio en el que cada semana caben enteras dos carreras de aspirantes y seis de paso. Es la semana 10 desde cero.
type llenas struct {
	t     *testing.T
	cero  time.Time
	ahora time.Time
	us    []string
	g     *Guarda
}

const sieteDias = 7 * 24 * time.Hour

func deLlenas(t *testing.T) *llenas {
	x := &llenas{t: t, cero: time.Unix(1_800_000_000, 0)}
	x.ahora = x.cero.Add(10*sieteDias + time.Hour)
	x.g = x.guarda()
	return x
}

func (x *llenas) guarda() *Guarda {
	l := LimitesNormales
	l.Libre, l.Ajenas = 0, 2
	return guarda(x.t, &comprobadorFalso{}, func(c *Config) {
		c.Limites, c.Reservada, c.Ahora = &l, delPuesto("puesto 1"), func() time.Time { return x.ahora }
		c.Aspirante = func(r *premios.Registros) (Peso, bool) {
			p, si := deAspirantes(r)
			p.Semana = uint32(time.UnixMilli(r.Cadena[0].Ms).Sub(x.cero) / sieteDias)
			if len(r.Cadena) < 3 { // en estas, quien tiene historia no enseña hasta el tercer paso
				p.Ya = nil
			}
			return p, si
		}
	})
}

// pon abre una carrera de tres pasos en esa semana.
func (x *llenas) pon(nombre string, e int) string {
	c := falsa.Nueva(x.t.TempDir(), nombre, quien(nombre), "")
	for i := range 3 {
		c.Paso(x.cero.Add(time.Duration(e)*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
	}
	x.us = append(x.us, vigilar(x.t, c).URL)
	return c.ID
}

func (x *llenas) vueltas(n int, cada time.Duration) {
	for range n {
		x.g.c.Mesas = mesas(x.us...)
		x.g.Paso(x.t.Context())
		x.ahora = x.ahora.Add(cada)
	}
}

// cadenas son los bytes que ocupan en el disco las cadenas de todas.
func (x *llenas) cadenas() (n int64) {
	for _, u := range x.g.Todas() {
		i, err := os.Stat(filepath.Join(u.Registros.Carpeta, premios.FApuntes))
		if err != nil {
			x.t.Fatal(err)
		}
		n += i.Size()
	}
	return n
}

// Quien quiera puede abrir todas las carreras que se le ocurran de una aspirante, y fecharlas cuando quiera. La que trae trabajo de quien ya enseñaba a la IA de la red tiene sitio igual, y lo de semanas que
// aún no han llegado ni se guarda.
func TestLlenarDeCarrerasNoDejaFueraALaBuena(t *testing.T) {
	for nombre, desde := range map[string]int{"de semanas que no han llegado": 1000, "de las semanas que se guardan": 2, "de más semanas de las que caben": -20} {
		t.Run(nombre, func(t *testing.T) {
			x := deLlenas(t)
			for e := range max(9, 11-desde) {
				for i := range 2 {
					x.pon(fmt.Sprint("aspirante ", 100+10*e+i), desde+e)
				}
			}
			x.vueltas(3, 2*time.Hour)
			if n := len(x.g.Todas()); desde > 10 && n != 0 {
				t.Errorf("se guardan %d que no han llegado", n)
			}
			buena := x.pon("aspirante conocida 5", 10)
			x.vueltas(2, time.Minute)
			if x.g.escritosDe(buena) == 0 {
				t.Errorf("la buena no está; se guardan %d", len(x.g.Todas()))
			}
		})
	}
}

// Los sitios de paso los puede tener siempre llenos cualquiera, con carreras nuevas cada minuto. La buena entra a la primera, aunque en su primer paso no se vea que lo es, y ya no la echa nadie.
func TestLosSitiosDePasoLlenosNoParanALaBuena(t *testing.T) {
	x := deLlenas(t)
	n := 0
	mas := func() {
		for range 8 {
			n++
			x.pon(fmt.Sprint("aspirante ", 1000+n), 10)
		}
		x.us = x.us[max(0, len(x.us)-24):]
	}
	for range 3 {
		mas()
		x.vueltas(1, time.Minute)
	}
	buena := x.pon("aspirante conocida 5", 10)
	url := x.us[len(x.us)-1]
	x.vueltas(1, time.Minute)
	if u, ok := x.g.La(buena); !ok || len(u.Registros.Cadena) != 3 {
		t.Fatal("la buena no ha entrado a la primera")
	}
	mas()
	x.vueltas(1, time.Minute)
	for vuelta := range 5 {
		if x.g.escritosDe(buena) == 0 {
			t.Fatalf("vuelta %d: la buena no está; se guardan %d", vuelta, len(x.g.Todas()))
		}
		if mas(); !slices.Contains(x.us, url) {
			x.us = append(x.us, url)
		}
		x.vueltas(1, 61*time.Minute)
	}
	if n := len(x.g.Todas()); n > 2+3*2+1 {
		t.Errorf("se guardan %d", n)
	}
}

// Lleguen por el orden que lleguen, en todos los sitios se guardan enteras las mismas: de esas salen las que se examinan.
func TestElOrdenNoCambiaLasQueSeGuardan(t *testing.T) {
	x := deLlenas(t)
	for i := range 12 {
		x.pon(fmt.Sprint("aspirante ", 100+i), 10)
	}
	for i := range 4 {
		x.pon(fmt.Sprint("aspirante conocida ", 5+i), 10)
	}
	todas := slices.Clone(x.us)
	for vez := range 4 {
		x.g = x.guarda()
		rand.Shuffle(len(todas), func(i, j int) { todas[i], todas[j] = todas[j], todas[i] })
		x.us = nil
		for _, u := range todas { // de una en una, sin que dé tiempo a que se vaya ninguna
			x.us = append(x.us, u)
			x.vueltas(1, time.Second)
		}
		var l []string
		for _, u := range x.g.Todas() {
			if x.g.escritosDe(u.Conf.ID) > 0 && x.g.reservada(u.Registros) {
				l = append(l, strings.TrimPrefix(u.Conf.Nombre, "aspirante "))
			}
		}
		if slices.Sort(l); !slices.Equal(l, []string{"conocida 7", "conocida 8"}) {
			t.Errorf("vez %d: se guardan enteras %q", vez, l)
		}
	}
}

// Comprobar una puede tardar horas, y se comprueban por este orden. La buena va delante de las inventadas, y de cada semana no salen más de las que se guardan enteras, aunque otras empezaran en semanas de
// antes: si no, con unas cuantas lentas no daría tiempo a comprobarla antes del examen.
func TestPrimeroSeCompruebaLaBuena(t *testing.T) {
	x := deLlenas(t)
	for i := range 6 {
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("aspirante ", 100+i), quien("cualquiera"), "")
		for _, e := range []int{7 + i/2, 10} { // empiezan en otra semana, y siguen en esta
			c.Paso(x.cero.Add(time.Duration(e)*sieteDias+time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
		}
		x.us = append(x.us, vigilar(t, c).URL)
	}
	x.pon("aspirante conocida 5", 10)
	x.vueltas(2, time.Minute)
	var l []string
	for _, u := range x.g.DeLaSemana(x.cero.Add(10*sieteDias).UnixMilli(), x.cero.Add(11*sieteDias).UnixMilli()) {
		l = append(l, strings.TrimPrefix(u.Conf.Nombre, "aspirante "))
	}
	if !slices.Equal(l, []string{"conocida 5", "105"}) {
		t.Errorf("se comprueban, por este orden, %q", l)
	}
}

// Lo que escribieron los equipos de las aspirantes tiene un tope entre todas. Si lo llenan las inventadas, se va lo suyo: la que trae trabajo de quien ya enseñaba a la IA de la red se guarda entera.
func TestLoEscritoPorLasInventadasDejaSitio(t *testing.T) {
	x := deLlenas(t)
	pon := func(nombre string, e int) string { // lo que escriben los equipos ocupa mucho más que la cadena, como en las de verdad
		c := falsa.Nueva(t.TempDir(), nombre, quien(nombre), "")
		for i := range 4 {
			c.Paso(x.cero.Add(time.Duration(e)*sieteDias+time.Duration(i+1)*time.Minute).UnixMilli(), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 90_000, Por: quien("b")}})
		}
		x.us = append(x.us, vigilar(t, c).URL)
		return c.ID
	}
	malas := []string{pon("aspirante 100", 9), pon("aspirante 101", 9)}
	x.vueltas(3, time.Minute)
	x.g.medir()
	x.g.l.Ajeno = x.g.ajeno // justo lo que ocupan
	buena := pon("aspirante conocida 5", 10)
	for range 4 {
		x.vueltas(1, time.Minute)
		if n := x.g.escritosDe(buena); n != 4 {
			t.Fatalf("de la buena se guardan %d de los 4 que escribieron, y de las inventadas %d y %d", n, x.g.escritosDe(malas[0]), x.g.escritosDe(malas[1]))
		}
		// Del tope solo se pueden pasar en lo que ocupan las cadenas, que tienen además el suyo (CadenasAjenas): en Windows, según el orden en que se baja todo, la de la buena entra cuando ya está lo demás.
		if x.g.medir(); x.g.ajeno-x.cadenas() > x.g.l.Ajeno {
			t.Errorf("sin las cadenas ocupan %d, y el tope es %d", x.g.ajeno-x.cadenas(), x.g.l.Ajeno)
		}
	}
	otra := pon("aspirante 102", 10) // y una sin nadie conocido no quita nada a nadie
	x.vueltas(2, time.Minute)
	if x.g.escritosDe(buena) != 4 || x.g.escritosDe(otra) == 4 {
		t.Errorf("quedan %d de la buena, y %d de otra", x.g.escritosDe(buena), x.g.escritosDe(otra))
	}
}

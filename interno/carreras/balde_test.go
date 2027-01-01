package carreras

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/premios/falsa"
)

// deBalde prepara puestos que aguantan 200 KB en balde de cada sitio, y carreras largas de cualquiera con las que gastarlos.
type deBalde struct {
	t     *testing.T
	ahora time.Time
	red   *falsa.Carrera // la de la IA de la red
	n     int
}

func (x *deBalde) carrera(nombre, abre string, pasos int) *falsa.Carrera {
	c := falsa.Nueva(x.t.TempDir(), nombre, quien(abre), "")
	for i := range pasos {
		var l []falsa.Aporte
		for range 8 {
			l = append(l, falsa.Aporte{Quien: quien("a"), Fichas: 100, Por: quien("b")})
		}
		c.Paso(int64(1000*(i+1)), false, l)
	}
	return c
}

func nuevoDeBalde(t *testing.T) *deBalde {
	x := &deBalde{t: t, ahora: time.Unix(1_800_000_000, 0)}
	x.red = x.carrera("de la red", "puesto 1", 2)
	for i := 0; x.red.ID < "c"; i++ { // en la lista de un puesto van por orden, y quien ataca puede inventar todas las que quiera que vayan antes
		x.red = x.carrera(fmt.Sprint("de la red ", i), "puesto 1", 2)
	}
	return x
}

// largas son las mesas de ocho carreras de aspirantes de unos 90 KB cada una.
func (x *deBalde) largas() (us []string) {
	for range 8 {
		x.n++
		us = append(us, vigilar(x.t, x.carrera(fmt.Sprint("aspirante ", 100+x.n), fmt.Sprint("cualquiera ", x.n), 12)).URL)
	}
	return us
}

func (x *deBalde) guarda(cambia func(*Config)) *Guarda {
	return guarda(x.t, &comprobadorFalso{}, func(c *Config) {
		c.Limites = &Limites{Total: 1 << 30, Carreras: 9, Suelta: 1 << 20, Ajenas: 2, EnBalde: 200_000, Peticion: 5 * time.Second, Vuelta: 20 * time.Second}
		c.Reservada, c.Aspirante, c.Ahora = delPuesto("puesto 1"), deAspirantes, func() time.Time { return x.ahora }
		cambia(c)
	})
}

func (x *deBalde) alDia(g *Guarda) bool {
	u, ok := g.La(x.red.ID)
	return ok && u.Registros.Ultimo() == x.red.Ultimo() && g.escritosDe(x.red.ID) > 0
}

// Lo que cualquiera mete de paso en los puestos no hace que dejen de copiarse entre ellos: si no, con unas cuantas carreras inventadas, y largas, a nadie le llegaría la de la IA de la red. Son cuatro puestos, a
// cada uno le meten las suyas, y la mesa de la red solo la ve el primero.
func TestLasDePasoNoCortanALosPuestos(t *testing.T) {
	x := nuevoDeBalde(t)
	var gs []*Guarda
	var puertas []string
	for i := range 4 {
		us := x.largas()
		if i == 0 {
			us = append(us, vigilar(t, x.red).URL)
		}
		g := x.guarda(func(c *Config) {
			c.Mesas = mesas(us...)
			c.Puestos = func() (l []string) {
				for j, u := range puertas {
					if j != i {
						l = append(l, u)
					}
				}
				return l
			}
		})
		m := http.NewServeMux()
		g.Rutas(m)
		s := httptest.NewServer(m)
		t.Cleanup(s.Close)
		gs, puertas = append(gs, g), append(puertas, s.URL)
	}
	for paso := range 5 {
		x.red.Paso(int64(9000+1000*paso), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
		for range 2 {
			for _, g := range gs {
				g.Paso(t.Context())
			}
			x.ahora = x.ahora.Add(11 * time.Minute)
		}
		for i, g := range gs {
			if !x.alDia(g) {
				t.Errorf("paso %d: al puesto %d no le llega la de la IA de la red", paso, i)
			}
		}
	}
	for i, g := range gs { // y lo que se baja en balde de cada uno tiene tope también en su cuenta aparte
		for de, y := range g.gastos {
			if y.bytes > 200_000+150_000 {
				t.Errorf("el puesto %d ha bajado en balde %d bytes de %s", i, y.bytes, de)
			}
		}
	}
}

// Ni una mesa de cualquiera que conteste desde la misma red que un puesto, o a nombre suyo, hace que se le deje de preguntar a él.
func TestUnaMesaDeSuRedNoCortaAUnPuesto(t *testing.T) {
	x := nuevoDeBalde(t)
	uno := x.guarda(func(c *Config) { c.Mesas = mesas(vigilar(t, x.red).URL) })
	uno.Paso(t.Context())
	m := http.NewServeMux()
	uno.Rutas(m)
	m.HandleFunc("GET /config", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, strings.Repeat("x", 90_000)) })
	s := httptest.NewServer(m)
	defer s.Close()
	dos := x.guarda(func(c *Config) {
		c.Mesas, c.Puestos = mesas(s.URL, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)), func() []string { return []string{s.URL} }
	})
	for paso := range 5 {
		x.red.Paso(int64(9000+1000*paso), false, []falsa.Aporte{{Quien: quien("a"), Fichas: 100, Por: quien("b")}})
		x.ahora = x.ahora.Add(11 * time.Minute)
		uno.Paso(t.Context())
		if dos.Paso(t.Context()); !x.alDia(dos) {
			t.Errorf("paso %d: no le llega la de la IA de la red", paso)
		}
	}
}

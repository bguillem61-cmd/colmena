package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/cuidador"
	"colmena/interno/ensenar"
	"colmena/interno/libro"
	"colmena/interno/mesas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// puertoMesaNormal es donde escucha la mesa de un servidor si su dueño no dice otro. Lo abre el cortafuegos de despliegue/nube.sh.tmpl.
const puertoMesaNormal = 8080

// llevarCarreras procura que en la red haya siempre una carrera en marcha para enseñar al modelo, y que haya copias de ella (interno/ensenar/solas.go).
func (s *servidor) llevarCarreras(ctx context.Context) {
	red := s.o.red
	if s.o.sinCarreras || red.Perfil.Ensenar.Parte == 0 {
		s.sinMesa.Store(true)
		return
	}
	reg := s.reg.With("pieza", "carreras")
	local, semana := red.Perfil.Nombre == "local", ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}
	c := ensenar.ConfigSolas{Semana: semana, Turno: min(max(time.Duration(red.Perfil.Dia)*time.Second/288, time.Minute), 5*time.Minute),
		Puestos: s.gestor.firmantes, Serie: func(ctx context.Context) (*ensenar.DeSerie, error) {
			d, err := serieDe(ctx, red, s.vig, s.traer, s.sil.Puertas)
			if err == nil {
				d.Registros = s.carpetaCarreras()
			}
			return d, err
		}, Sigue: s.paraSeguir, Copiar: s.copiarLoMio,
		Puedo: func(si bool) { s.sinMesa.Store(!si) }, NoLleva: func(ctx context.Context, i int) bool {
			u, g := s.sil.URL(i), s.gestor.registros()
			return u != "" && g != nil && g.NoLlevaMesa(ctx, u)
		}}
	dir, err := s.direccionMesa()
	if err != nil {
		reg.Error("no llevo ninguna carrera", "error", err)
		return
	}
	b, _, err := buscadorDe(&red, nil, nil, nil, &iaDe{red: &red, vig: s.vig, traer: s.traer})
	if err != nil {
		reg.Error("no llevo ninguna carrera", "error", err)
		return
	}
	b.DeRed = slices.Concat(red.Mesas, s.o.mesas)
	b.Puertas = func() []string { return slices.Concat(s.sil.Puertas(), s.o.otras) }
	b.Paga, b.EsPuesto = s.sePaga(semana), func(cuenta string) bool {
		r := s.gestor.libroDeReglas()
		if r == nil {
			return false
		}
		_, ok := r.Sillas().Silla(common.HexToAddress(cuenta))
		return ok
	}
	b.Orden = &ensenar.Orden{Semana: semana, Azar: s.azar, Puesto: func(cuenta string, ms int64) (int, bool) { // con lo mismo con lo que sus puestos miran cuál se paga
		if r := s.gestor.libroDeReglas(); r != nil {
			return r.Sillas().De(common.HexToAddress(cuenta), ms/1000)
		}
		return 0, false
	}}
	c.Avanzan = s.avanzan(semana, b.Paga)
	b.Conocidos = func() map[common.Address]int64 { // la misma con la que sus puestos deciden cuál se examina
		r, p := s.gestor.libroDeReglas(), s.gestor.uno()
		if r == nil || p == nil {
			return nil
		}
		return r.Conocida(p.Ensenaban(uint32(semana.De(time.Now().Unix()))))
	}
	c.Mesa = ensenar.ConfigMesa{Datos: s.carpetaRed(), URL: dir, Puerto: s.o.puertoMesa, Opcion: "--puerto-mesa", Buscador: b, Dice: func(t string) { reg.Info(t) }}
	if local {
		if c.Mesa.Prueba, err = pruebaDeCarreras(); err != nil {
			reg.Error("no llevo ninguna carrera", "error", err)
			return
		}
		if p := c.Mesa.Prueba; p != nil {
			if c.Mesa.Crear = p.Crear; p.Turno > 0 {
				c.Turno = time.Duration(p.Turno * float64(time.Second))
			}
		}
	}
	h := enlace.NuevoHTTP(local)
	c.Mesa.Anunciar = func(ctx context.Context, carrera string) error {
		k := s.gestor.firmantes()
		if len(k) == 0 {
			return errors.New("este servidor ya no lleva ningún puesto")
		}
		for i := range tipos.NumPuestos {
			if f, ok := k[i]; ok {
				a, err := mesas.Firmar(red, carrera, dir, time.Now(), f.FirmarTexto)
				if err != nil {
					return err
				}
				_, err = mesas.Anunciar(ctx, h, b.Puertas(), a)
				return err
			}
		}
		return nil
	}
	select {
	case <-ctx.Done():
	case <-s.enMarcha:
		if err := ensenar.LlevarSolas(ctx, c); err != nil && ctx.Err() == nil {
			reg.Error("no llevo ninguna carrera", "error", err)
		}
	}
}

// avanzan son las carreras de esta semana que se pagarían y han cerrado un paso hace poco, según los registros que los puestos se copian unos a otros. Falso mientras este servidor no haya podido preguntar a todos desde que se encendió.
func (s *servidor) avanzan(semana ensenar.Semana, paga func(ensenar.Mesa) string) func(context.Context) ([]ensenar.Mesa, bool) {
	return func(context.Context) (l []ensenar.Mesa, sabe bool) {
		g := s.gestor.registros()
		if g == nil || g.Mirado() == 0 {
			return nil, g == nil
		}
		desde := time.Now().Add(-max(semana.Rato(), 3*s.cadaRegistros())).UnixMilli() // lo que cierra una mesa llega aquí en dos vueltas: de ella a un puesto, y de ese puesto a este
		for _, u := range g.Todas() {
			if l := u.Registros.Cadena; !u.Registros.Tiene(desde, math.MaxInt64) || l[len(l)-1].Fin {
				continue
			}
			if m, err := ensenar.DeRegistros(filepath.Join(s.carpetaCarreras(), u.Conf.ID)); err == nil && paga(m) == "" {
				l = append(l, m)
			}
		}
		return l, true
	}
}

// copiarLoMio pasa a los puestos de este servidor el final de la carrera que ha llevado su mesa. nil cuando ya lo tienen: con eso se paga y se puede seguir desde ahí.
func (s *servidor) copiarLoMio(ctx context.Context, carrera string) error {
	if s.gestor.libroDeReglas() == nil || s.gestor.registros() == nil {
		return errors.New("los puestos de este servidor no guardan registros")
	}
	if err := s.gestor.registros().DeAqui(ctx, s.o.puertoMesa, carrera); err != nil {
		return err
	}
	if u, ok := s.gestor.registros().La(carrera); !ok || len(u.Registros.Cadena) == 0 || !u.Registros.Cadena[len(u.Registros.Cadena)-1].Fin {
		return errors.New("todavía les falta el final")
	}
	return nil
}

// pruebaDeCarreras: en una red de una sola máquina, con qué Python y con qué modelo minúsculo se abren.
func pruebaDeCarreras() (*ensenar.Prueba, error) {
	if f := os.Getenv("RED_CARRERAS"); f != "" {
		return leerPrueba(f, false)
	}
	if p, m := os.Getenv("RED_PYTHON"), os.Getenv("RED_MEJORA"); p != "" && m != "" {
		return &ensenar.Prueba{Python: p, Codigo: m}, nil
	}
	return nil, nil
}

// direccionMesa es cómo se llega desde fuera a la mesa de este servidor: por http y con su número, que es como hablan las mesas.
func (s *servidor) direccionMesa() (string, error) {
	local := s.o.red.Perfil.Nombre == "local"
	if u := strings.TrimRight(s.o.urlMesa, "/"); u != "" {
		if !mesas.Direccion(u, local) {
			return "", errors.New("esa --url-mesa no vale: tiene que ser como http://1.2.3.4:8080")
		}
		return u, nil
	}
	ip := s.o.ip
	switch {
	case local:
		if u, err := url.Parse(s.o.url); err == nil && u.Hostname() != "" {
			ip = u.Hostname()
		} else {
			ip = "127.0.0.1"
		}
	case ip == "" || ip == "auto" || ip == "no":
		var err error
		if ip, err = cuidador.IPPublica(); err != nil {
			return "", fmt.Errorf("no sé por qué dirección se llega a este servidor (%w): dila con --url-mesa http://IP:PUERTO", err)
		}
	}
	return "http://" + ip + ":" + strconv.Itoa(s.o.puertoMesa), nil
}

// firmantes son los puestos que lleva ahora este servidor, por su número desde 0. La clave no sale de aquí.
func (g *gestorSillas) firmantes() map[int]ensenar.Firmante {
	g.mu.RLock()
	defer g.mu.RUnlock()
	m := map[int]ensenar.Firmante{}
	for i, a := range g.abiertas {
		if a != nil {
			m[i] = firmanteClave{g.llaves[a.quien].clave}
		}
	}
	return m
}

// sePaga dice por qué no se pagaría a quien enseñe en una carrera, con lo que se sabe sin copiarla entera (interno/asiento, pagable). Vacío si se paga.
func (s *servidor) sePaga(semana ensenar.Semana) func(ensenar.Mesa) string {
	return func(m ensenar.Mesa) string {
		r := s.gestor.libroDeReglas()
		if r == nil {
			return "este servidor todavía no sabe las reglas de la red"
		}
		if g := s.gestor.registros(); g != nil {
			if u, ok := g.La(m.Carrera); ok && len(u.Registros.Cadena) > 0 {
				if quien, _, ok := u.Registros.Abrio(); !ok || !strings.EqualFold(sobre.Dir(quien), m.Primera) {
					return "su primer paso no lo cerró quien la abrió"
				}
			}
		}
		return sePaga(r, semana, m, s.sigueBien)
	}
}

// sigueBien dice si la carrera a la que dice que sigue otra pasó de verdad por donde empieza esta y se podía pagar. Si aquí no están sus registros no se sabe,
// y no se le niega: la ha abierto un puesto, y al pagar se mira todo.
func (s *servidor) sigueBien(m ensenar.Mesa) bool {
	p, g := s.gestor.uno(), s.gestor.registros()
	if p == nil || g == nil {
		return true
	}
	u, ok := g.La(m.SigueA)
	if !ok {
		return true
	}
	for _, e := range u.Registros.Cadena {
		if e.Paso && e.Huella == m.Huella {
			ctx, fin := context.WithTimeout(context.Background(), 20*time.Second)
			defer fin()
			return p.CarreraVale(ctx, m.SigueA, e.ID) == nil
		}
	}
	return false
}

func sePaga(r *libro.Reglas, semana ensenar.Semana, m ensenar.Mesa, sigueBien func(ensenar.Mesa) bool) string {
	e := uint32(semana.De(m.Desde / 1000))
	ia, err := r.Aspirante(e)
	if err != nil {
		return err.Error()
	}
	if x, err := r.Ensenar(e); err != nil || ia != m.Aspirante || x.Receta != "" && m.Receta != x.Receta {
		return "no sigue la receta de esta red, o enseña a otra IA"
	}
	if !slices.Contains(r.Parches(e), m.ParteDe) && (m.SigueA == "" || !sigueBien(m)) {
		return "no parte de lo aprendido que usa la red esa semana, ni de donde acabó otra que se pague"
	}
	if m.Abre == "" {
		return "no hay ninguna firma de quien dice que la abrió"
	}
	if _, ok := r.Sillas().De(common.HexToAddress(m.Abre), max(m.Abrio, m.Desde)/1000); !ok {
		return "no la abrió ninguno de los nueve puestos"
	}
	return ""
}

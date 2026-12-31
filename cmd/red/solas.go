package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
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
		return
	}
	reg := s.reg.With("pieza", "carreras")
	local, semana := red.Perfil.Nombre == "local", ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}
	c := ensenar.ConfigSolas{Azar: s.azar, Semana: semana, Turno: min(max(time.Duration(red.Perfil.Dia)*time.Second/288, 20*time.Second), 5*time.Minute),
		Puestos: s.gestor.firmantes, Serie: func(ctx context.Context) (*ensenar.DeSerie, error) {
			return serieDe(ctx, red, s.vig, s.traer, s.sil.Puertas)
		}}
	dir, err := s.direccionMesa()
	if err != nil {
		reg.Error("no llevo ninguna carrera", "error", err)
		return
	}
	b, _, err := buscadorDe(&red, nil, nil, nil)
	if err != nil {
		reg.Error("no llevo ninguna carrera", "error", err)
		return
	}
	b.DeRed = slices.Concat(red.Mesas, s.o.mesas)
	b.Puertas = func() []string { return slices.Concat(s.sil.Puertas(), s.o.otras) }
	b.Paga = s.sePaga(semana)
	c.Mesa = ensenar.ConfigMesa{Datos: s.carpetaRed(), URL: dir, Puerto: s.o.puertoMesa, Buscador: b, Dice: func(t string) { reg.Info(t) }}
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

// pruebaDeCarreras: en una red de una sola máquina, con qué Python y con qué modelo minúsculo se abren.
func pruebaDeCarreras() (*ensenar.Prueba, error) {
	if f := os.Getenv("RED_CARRERAS"); f != "" {
		return leerPrueba(f)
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
		if g := s.gestor.carreras; g != nil {
			if u, ok := g.La(m.Carrera); ok && len(u.Registros.Cadena) > 0 {
				if quien, _, ok := u.Registros.Abrio(); !ok || !strings.EqualFold(sobre.Dir(quien), m.Primera) {
					return "su primer paso no lo cerró quien la abrió"
				}
			}
		}
		return sePaga(r, semana, m)
	}
}

func sePaga(r *libro.Reglas, semana ensenar.Semana, m ensenar.Mesa) string {
	if x := r.Red.Perfil.Ensenar.Receta; x != "" && m.Receta != x {
		return "no sigue la receta de esta red"
	}
	if !slices.Contains(r.Parches(uint32(semana.De(m.Desde/1000))), m.ParteDe) {
		return "no parte de lo aprendido que usa la red esa semana"
	}
	if _, ok := r.Sillas().De(common.HexToAddress(m.Primera), m.Desde/1000); !ok {
		return "no la abrió ninguno de los nueve puestos"
	}
	return ""
}

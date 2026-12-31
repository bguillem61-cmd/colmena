package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/notas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// Lo que cuenta una puerta de las IA de la red, para la página: cuál contesta, cuáles aspiran a su sitio, qué practica cada una, quién le enseña y qué nota sacó la última vez.

// unaIA va en la lista de GET /v1/ias.
type unaIA struct {
	ID       string           `json:"id"` // su nombre de verdad; vacío: la IA de siempre, que no lo lleva
	Nombre   string           `json:"nombre"`
	Contesta bool             `json:"contesta,omitempty"`
	Modelo   modeloDeIA       `json:"modelo"`
	Pide     aspirantes.Pide  `json:"pide"`
	Practica map[string][]int `json:"practica"`
	Cuenta   string           `json:"cuenta,omitempty"` // quién la presentó; vacío si viene con el programa
	Ms       int64            `json:"ms,omitempty"`     // y cuándo
	Ensenan  *quienEnsena     `json:"ensenan,omitempty"`
	Nota     *notaDeIA        `json:"nota,omitempty"` // la última aprobada
}

type modeloDeIA struct {
	Nombre   string `json:"nombre"`
	Creador  string `json:"creador"`
	Licencia string `json:"licencia"`
	Origen   string `json:"origen"`
}

type quienEnsena struct {
	Cuentas int   `json:"cuentas"`
	Paso    int   `json:"paso"`
	Ms      int64 `json:"ms"` // cuándo se cerró ese paso
}

type notaDeIA struct {
	Semana  uint32 `json:"semana"`
	Supera  int64  `json:"supera"` // a la que contestaba, en milésimas de punto. En la de esta, siempre 0
	Mejora  int64  `json:"mejora"` // sobre lo que sabía antes
	Empeora bool   `json:"empeora,omitempty"`
}

// notasQueSeCuentan son las semanas que se miran hacia atrás para dar la última nota de cada una.
const notasQueSeCuentan = 6

// contarIAs no vuelve hasta que se cancela ctx.
func (s *servidor) contarIAs(ctx context.Context) {
	for ctx.Err() == nil {
		c, fin := context.WithTimeout(ctx, 2*time.Minute)
		l := s.lasIA(c)
		fin()
		s.ias.Store(&l)
		if !dormir(ctx, s.cadaNota()/3) {
			return
		}
	}
}

func (s *servidor) lasIA(ctx context.Context) (l []unaIA) {
	pon := func(id string, a aspirantes.Aspirante, contesta bool, x aspirantes.Presentada) {
		m, err := a.Modelo()
		if err != nil {
			return
		}
		y := unaIA{ID: id, Nombre: a.Nombre, Contesta: contesta, Modelo: modeloDeIA{m.Modelo.Nombre, m.Modelo.Creador, m.Modelo.Licencia, m.Modelo.Origen}, Pide: a.Pide, Practica: a.Practica(), Cuenta: x.Cuenta, Ms: x.Ms}
		if g := s.gestor.registros(); g != nil {
			c := g.EnsenandoA(id, time.Now())
			if c.Ms > 0 {
				y.Ensenan = &quienEnsena{Cuentas: len(c.Cuentas), Paso: c.Paso, Ms: c.Ms}
			}
			if t := map[string][]int{}; c.Tareas != "" && json.Unmarshal([]byte(c.Tareas), &t) == nil { // los niveles suben solos: esta semana puede practicar otra cosa que la que dice su fichero
				y.Practica = t
			}
		}
		l = append(l, y)
	}
	ahora := s.vig.DeAhora()
	laDeLaRed := ahora.Aspirante()
	if a, err := s.practicaLaRed(ctx, laDeLaRed); err == nil {
		if laDeLaRed == "" {
			a.Nombre, a.Pide = nombreDe(ctx, s.traer, ahora, a), aspirantes.Dentro()[0].Pide // el modelo es el de la primera de las que trae el programa
		}
		pon(laDeLaRed, a, true, aspirantes.Presentada{})
	}
	for _, a := range aspirantes.Dentro() {
		if a.ID() != laDeLaRed {
			pon(a.ID(), a, false, aspirantes.Presentada{})
		}
	}
	for _, x := range s.puerta.Aspirantes().Todas() {
		if _, dentro := aspirantes.Dentro().De(x.ID); !dentro && x.ID != laDeLaRed {
			pon(x.ID, x.Aspirante, false, x)
		}
	}
	s.ponerNotas(ctx, l)
	return l
}

// nombreDe la IA de siempre, que no tiene fichero de aspirante: el de su modelo.
func nombreDe(ctx context.Context, traer vigencias.Traer, v vigencias.Vigencia, a aspirantes.Aspirante) string {
	var m tipos.Manifiesto
	if b, err := vigencias.Pedir(ctx, traer, modeloDe(v), ""); err == nil && json.Unmarshal(b, &m) == nil {
		return m.Modelo.Nombre
	}
	if json.Unmarshal([]byte(a.Manifiesto), &m) == nil {
		return m.Modelo.Nombre
	}
	return ""
}

// ponerNotas busca la última nota de cada una. Si una semana no se consigue saber, se dice lo que se sepa.
func (s *servidor) ponerNotas(ctx context.Context, l []unaIA) {
	r := s.gestor.libroDeReglas()
	if r == nil {
		return
	}
	pon := func(i int, n notas.Nota) {
		if l[i].Nota == nil {
			l[i].Nota = &notaDeIA{Semana: n.Semana, Supera: n.Supera, Mejora: n.Mejora, Empeora: n.Empeora}
		}
	}
	hoy, si := r.EpocaEn(time.Now().Unix())
	for e := int64(hoy); si && e >= max(0, int64(hoy)-notasQueSeCuentan); e-- {
		if ia, err := r.Aspirante(uint32(e)); err == nil && len(l) > 0 && l[0].Contesta && strings.EqualFold(ia, l[0].ID) {
			if n, err := s.notaDe(ctx, uint32(e)); err == nil && n != nil {
				pon(0, n.Nota)
			}
		}
		suyas, err := s.notasDeAspirantes(ctx, uint32(e))
		if err != nil {
			continue
		}
		for _, n := range suyas {
			for i := range l {
				if l[i].ID == n.Aspirante {
					pon(i, n.Nota)
				}
			}
		}
	}
}

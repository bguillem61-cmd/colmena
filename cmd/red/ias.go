package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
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
	Examen   *examenDeIA      `json:"examen,omitempty"`
	Minimo   int64            `json:"minimo,omitempty"` // cuánto tiene que superar a la que contesta para ocupar su sitio, en milésimas de punto. La que contesta no lo lleva
}

// examenDeIA es el último examen de una aspirante, si le faltan examinadores: puede que los demás a los que les ha tocado no tengan sitio para abrirla.
type examenDeIA struct {
	Semana  uint32 `json:"semana"`
	Hay     int    `json:"hay"`               // exámenes que valen, de los tres que hacen falta
	Cerrado bool   `json:"cerrado,omitempty"` // ya no puede llegar ninguno más: esa semana se queda sin nota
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
	Ms      int64 `json:"ms"`                     // cuándo se cerró ese paso
	Dice    bool  `json:"dice_su_mesa,omitempty"` // aquí no hay registros con los que comprobarlo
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
		if !dormir(ctx, max(s.cadaNota()/3, 3*time.Second)) {
			return
		}
	}
}

func (s *servidor) lasIA(ctx context.Context) (l []unaIA) {
	// De una aspirante, este servidor solo guarda registros si le sobra disco. De las que no, lo que digan sus mesas.
	dicen := map[string]ensenar.Mesa{}
	for _, m := range (&ensenar.Buscador{Local: s.o.red.Perfil.Nombre == "local", Red: s.o.red.Contratos.Liquidador, Todas: true, DeRed: s.mesas(ctx)}).EnMarcha(ctx) {
		if x, hay := dicen[m.Aspirante]; !hay || m.Paso > x.Paso {
			dicen[m.Aspirante] = m
		}
	}
	pon := func(id string, a aspirantes.Aspirante, contesta bool, x aspirantes.Presentada) {
		y, err := deSuFichero(id, a, contesta, x)
		if err != nil {
			return
		}
		if g := s.gestor.registros(); g != nil {
			c := g.EnsenandoA(id, time.Now())
			if c.Ms > 0 {
				y.Ensenan = &quienEnsena{Cuentas: len(c.Cuentas), Paso: c.Paso, Ms: c.Ms}
			}
			if t := map[string][]int{}; c.Tareas != "" && json.Unmarshal([]byte(c.Tareas), &t) == nil { // los niveles suben solos: esta semana puede practicar otra cosa que la que dice su fichero
				y.Practica = t
			}
		}
		if m, hay := dicen[id]; hay && y.Ensenan == nil {
			y.Ensenan = &quienEnsena{Cuentas: m.Equipos, Paso: m.Paso, Ms: time.Now().UnixMilli(), Dice: true}
		}
		l = append(l, y)
	}
	ahora := s.vig.DeAhora()
	laDeLaRed := ahora.Aspirante()
	if a, err := s.practicaLaRed(ctx, laDeLaRed); err == nil {
		if laDeLaRed == "" {
			a.Nombre = nombreDe(ctx, s.traer, ahora, a)
			for _, x := range aspirantes.Dentro() { // pide lo mismo que la que tiene su mismo modelo
				if a.Pide == (aspirantes.Pide{}) && mismoModelo(a, x) {
					a.Pide = x.Pide
				}
			}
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
	if s.examenes != nil {
		faltanExaminadores(s.o.red, s.examenes, l, time.Now().Unix())
	}
	return l
}

// deSuFichero es lo que se cuenta de una IA sin preguntar a nadie: quién es, qué pide, qué practica y, si aspira, por cuánto tiene que ganar.
func deSuFichero(id string, a aspirantes.Aspirante, contesta bool, x aspirantes.Presentada) (y unaIA, err error) {
	m, err := a.Modelo()
	if err != nil {
		return y, err
	}
	y = unaIA{ID: id, Nombre: a.Nombre, Contesta: contesta, Modelo: modeloDeIA{m.Modelo.Nombre, m.Modelo.Creador, m.Modelo.Licencia, m.Modelo.Origen}, Pide: a.Pide, Practica: a.Practica(), Cuenta: x.Cuenta, Ms: x.Ms}
	if !contesta {
		y.Minimo = acciones.MinimoRelevo
	}
	return y, nil
}

// faltanExaminadores lo apunta en las aspirantes que han llegado a su último examen con menos de tres.
func faltanExaminadores(red perfil.Red, g *examenes.Guarda, l []unaIA, ahora int64) {
	for _, los := range g.Guardas()[1:] {
		todas := los.Todas()
		if len(todas) == 0 {
			continue
		}
		s := todas[0] // la última semana
		p := examenes.PlazosDe(red, s.Encargo.Semana)
		i := slices.IndexFunc(l, func(x unaIA) bool { return x.ID == s.Encargo.Aspirante })
		if i < 0 || s.Faltan(p, ahora) == 0 || l[i].Nota != nil && l[i].Nota.Semana >= s.Encargo.Semana {
			continue
		}
		l[i].Examen = &examenDeIA{s.Encargo.Semana, len(s.Mejores()), ahora >= p.Tope}
	}
}

func mismoModelo(a, b aspirantes.Aspirante) bool {
	x, err := a.Modelo()
	y, err2 := b.Modelo()
	return errors.Join(err, err2) == nil && strings.EqualFold(x.Modelo.Sha256, y.Modelo.Sha256)
}

// lasQueCuenta una puerta, de las primeras que contesten.
func lasQueCuenta(ctx context.Context, h *http.Client, puertas []string) []unaIA {
	for _, u := range puertas[:min(len(puertas), 5)] {
		c, fin := context.WithTimeout(ctx, 8*time.Second)
		var x struct{ Ias []unaIA }
		_, err := enlace.Pedir(c, h, http.MethodGet, strings.TrimRight(u, "/")+"/v1/ias", nil, &x, 1<<20)
		if fin(); err == nil && len(x.Ias) > 0 {
			return x.Ias
		}
	}
	return nil
}

// frase de sus exámenes, para la terminal.
func (x unaIA) frase() string {
	switch e := x.Examen; {
	case e == nil:
		return x.deSuNota()
	case e.Cerrado:
		return fmt.Sprintf("%s; en la semana %d se quedó sin nota porque faltaron examinadores que pudieran abrirla: hubo %d y hacen falta %d", x.deSuNota(), e.Semana, e.Hay, examenes.PorTanda)
	default:
		return fmt.Sprintf("%s; faltan examinadores que puedan abrirla: en la semana %d hay %d y hacen falta %d", x.deSuNota(), e.Semana, e.Hay, examenes.PorTanda)
	}
}

func (x unaIA) deSuNota() string {
	switch n := x.Nota; {
	case n == nil:
		return "sin nota"
	case x.Contesta:
		return fmt.Sprintf("en la semana %d mejoró %s puntos", n.Semana, puntos(n.Mejora))
	case n.Supera == 0:
		return fmt.Sprintf("en la semana %d no superó a la que contestaba", n.Semana)
	default:
		return fmt.Sprintf("en la semana %d superó a la que contestaba por %s puntos", n.Semana, puntos(n.Supera))
	}
}

func puntos(milesimas int64) string {
	return strings.Replace(strconv.FormatFloat(float64(milesimas)/1000, 'f', 1, 64), ".", ",", 1)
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

package main

// El examen y la nota de las aspirantes (interno/aspirantes). Es otro encargo de la misma semana, con las mismas preguntas que el de la IA de la red, y su nota se aprueba aparte. Lo que falle con una no para a las
// demás, ni a la de la red.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/asiento"
	"colmena/interno/aspirantes"
	"colmena/interno/examenes"
	"colmena/interno/mejoras"
	"colmena/interno/vigencias"
	"colmena/mejora"
)

// aspirante busca una por su nombre: de las que trae el programa o de cualquier puerta.
func (s *servidor) aspirante(ctx context.Context, id string) (aspirantes.Aspirante, error) {
	if a, dentro := aspirantes.Dentro().De(id); dentro {
		return a, nil
	}
	b, err := vigencias.Pedir(ctx, s.traer, id, "")
	if err != nil {
		return aspirantes.Aspirante{}, fmt.Errorf("no consigo el fichero de la aspirante %.12s…: %w", id, err)
	}
	return aspirantes.Leer(b)
}

// loQueUsaba la red al acabar una semana: a qué IA enseñaba, y lo aprendido que ya se le había aprobado sumar a esa hora. Si para entonces se ha aprobado pasar a otra, lo que se enseñó a la de antes se compara con
// la de antes.
func (g *gestorSillas) loQueUsaba(ctx context.Context, e uint32, hora int64) (ia, sabe string, err error) {
	if ia, err = g.libroDeReglas().Aspirante(e); err != nil {
		return "", "", err
	}
	l := g.s.vig.Lista()
	valen, n := l.Valen(), l.Antes(hora).N
	i := slices.IndexFunc(valen, func(v vigencias.Vigencia) bool { return v.N == n })
	for i > 0 && cmp.Or(valen[i].Aspirante(), g.s.o.red.Aspirante) != ia {
		i--
	}
	m, _, err := mejoras.Ficha(ctx, g.s.traer, valen[max(i, 0)])
	return ia, m.Parche.Sigue(), err
}

// deAspirantes es lo que recuerda un servidor de las de una semana.
type deAspirantes struct {
	hecho  bool      // ya se sabe cuáles se examinan
	mirado time.Time // cuándo se miró por última vez
}

// fijarAspirantes dice cuáles se examinarían aquí de una semana, con lo que se conocía en Cuenta. Hace falta saber antes qué se examina de la IA de la red: de ahí sale con qué se las compara, y el relleno.
func (g *gestorSillas) fijarAspirantes(ctx context.Context, e uint32, p examenes.Plazos, a *examenes.Acuerdo) error {
	if g.deNotas.otras == nil {
		g.deNotas.otras = map[uint32]*deAspirantes{}
	}
	d := g.deNotas.otras[e]
	if d == nil {
		d = &deAspirantes{hecho: g.deNotas.arranco >= p.Cuenta} // quien no estaba a esa hora no puede decir que no había ninguna: coge lo de los demás
		g.deNotas.otras[e] = d
		g.s.examenes.Olvidar(e)
	}
	red, hay := a.Tengo("")
	if d.hecho || !hay || !d.mirado.IsZero() && time.Since(d.mirado) < g.cadaRepaso() {
		return nil
	}
	l, noSe, err := g.uno().AspirantesYPendientes(ctx, e, p.Abre, p.Cuenta) // de las pendientes no se dice que no
	if err != nil {
		return fmt.Errorf("las aspirantes de la semana %d: %w", e, err) // enseguida, otra vez
	}
	v, err := g.s.azar.Pedir(ctx, p.Ronda())
	if err != nil {
		return err
	}
	var fallos []error
	var dice []examenes.Fijado
	for _, y := range l {
		x, err := g.encargoDeAspirante(ctx, e, p, red.Encargo, y)
		if err != nil {
			fallos, noSe = append(fallos, fmt.Errorf("la aspirante %.12s… de la semana %d: %w", y.Aspirante, e, err)), append(noSe, y.Aspirante)
			continue
		}
		dice = append(dice, examenes.Sortea(x.encargo, v.Azar, x.conocida, x.unidades))
	}
	a.DigoLasAspirantes(dice, noSe)
	d.mirado, d.hecho = time.Now(), len(noSe) == 0
	return errors.Join(fallos...)
}

// encargoDeAspirante escribe el encargo de una, comparada con lo que se examina esa semana de la IA de la red. Contesta la gente conocida y, detrás, los que enseñaron esa semana a la IA de la red (examenes.Orden): sin ellos no hay a quién sortear.
func (g *gestorSillas) encargoDeAspirante(ctx context.Context, e uint32, p examenes.Plazos, deRed examenes.Encargo, y asiento.DeAspirante) (*tocaExaminar, error) {
	s, red := g.s, g.s.o.red
	x, err := g.uno().Examinar(ctx, e, p.Abre, deRed.Carrera, deRed.Apunte)
	if err != nil {
		return nil, fmt.Errorf("no se sabe quién enseñó a la IA de la red: %w", err)
	}
	conocida, err := g.uno().Conocen(ctx, e)
	if err != nil {
		return nil, err
	}
	ia, usa, err := g.loQueUsaba(ctx, e, p.Abre)
	if err != nil {
		return nil, err
	}
	deLaRed := deRed.Despues
	if deLaRed == usa {
		deLaRed = ""
	}
	laRed, err := s.practicaLaRed(ctx, ia)
	if err != nil {
		return nil, err
	}
	a, err := s.aspirante(ctx, y.Aspirante)
	if err != nil {
		return nil, err
	}
	despues, err := g.loAprendido(ctx, y.Carrera, y.Apunte, y.Huella)
	if err != nil {
		return nil, fmt.Errorf("no consigo lo que aprendió: %w", err)
	}
	enc := examenes.Encargo{V: 1, Red: strings.ToLower(red.Contratos.Liquidador), Semana: e, Carrera: y.Carrera, Apunte: y.Apunte, Huella: y.Huella, Antes: a.ParteDe, Despues: despues, Ronda: p.Ronda(),
		Preguntas: red.Perfil.Cuantas(), Fuera: red.Perfil.CuantasFuera(), Ia: ia, Tareas: g.practicaba(x.Carrera), Aspirante: y.Aspirante, SusTareas: g.practicaba(y.Carrera), Usa: usa, DeLaRed: deLaRed, Respaldo: y.Respaldo}
	enc.Suyas = examenes.Suyas(enc.Preguntas, examenes.Practica(cmp.Or(enc.SusTareas, a.Tareas)), examenes.Practica(cmp.Or(enc.Tareas, laRed.Tareas)))
	if mismaIA(a, laRed) { // y si además partió de lo mismo, no hace falta preguntarle dos veces
		switch a.ParteDe {
		case usa:
			enc.PartidaEs = "red"
		case deLaRed:
			enc.PartidaEs = "carrera"
		}
		if a.ParteDe != "" && usa == "" {
			enc.FabricaEs = "red"
		}
	}
	return &tocaExaminar{enc, conocida, x.Unidades}, nil
}

// practicaba dice qué practicaba una carrera, si no era lo de siempre de su IA.
func (g *gestorSillas) practicaba(carrera string) string {
	if u, ok := g.registros().La(carrera); ok {
		return u.Conf.Tareas
	}
	return ""
}

// practicaLaRed es la IA de la red, con lo que practica: la de su fichero, o la de siempre.
func (s *servidor) practicaLaRed(ctx context.Context, ia string) (aspirantes.Aspirante, error) {
	if ia != "" {
		return s.aspirante(ctx, ia)
	}
	b, err := s.traer(ctx, strings.ToLower(s.o.red.Manifiesto), "")
	return aspirantes.Aspirante{Manifiesto: string(b), Tareas: deSerie()}, err
}

// deSerie es lo que practica la IA de siempre, escrito como en el fichero de una aspirante. Es la misma lista que lee el examen (mejora/abierto/examen_semana.py).
var deSerie = sync.OnceValue(func() string {
	var serie struct{ Tareas string }
	var lista struct {
		Tareas map[string]struct{ Niveles []int }
	}
	b, err := mejora.Codigo.ReadFile("datos/grande/de_serie.json")
	if err == nil {
		err = json.Unmarshal(b, &serie)
	}
	if err == nil {
		b, err = mejora.Codigo.ReadFile(serie.Tareas)
	}
	if err == nil {
		err = json.Unmarshal(b, &lista)
	}
	if err != nil {
		panic(err) // va dentro del programa
	}
	t := map[string][]int{}
	for k, x := range lista.Tareas {
		t[k] = x.Niveles
	}
	b, _ = json.Marshal(t)
	return string(b)
})

// mismaIA dice si dos tienen el mismo modelo y se les pregunta igual: con lo mismo aprendido, contestan lo mismo.
func mismaIA(a, b aspirantes.Aspirante) bool {
	x, err := a.Modelo()
	y, err2 := b.Modelo()
	return errors.Join(err, err2) == nil && strings.EqualFold(x.Modelo.Sha256, y.Modelo.Sha256) && fmt.Sprint(x.Plantilla, x.Fin, x.Prohibidas) == fmt.Sprint(y.Plantilla, y.Fin, y.Prohibidas)
}

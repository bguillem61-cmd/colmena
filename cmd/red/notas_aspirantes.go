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

// vueltaAspirantes fija cuáles se examinan de una semana, si todavía no se sabe o si otro puesto dice otra cosa.
func (g *gestorSillas) vueltaAspirantes(ctx context.Context, e uint32, p examenes.Plazos) error {
	if g.deNotas.otras == nil {
		g.deNotas.otras = map[uint32]*deAspirantes{}
	}
	d := g.deNotas.otras[e]
	if d == nil {
		d = &deAspirantes{}
		g.deNotas.otras[e] = d
		g.s.examenes.Olvidar(e)
	}
	cada := min(max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/8, 5*time.Second), time.Hour)
	if (d.hecho && !g.discrepaEnAspirantes(e)) || !d.mirado.IsZero() && time.Since(d.mirado) < cada {
		return nil
	}
	n, err := g.abrirAspirantes(ctx, e, p)
	if err != nil {
		return fmt.Errorf("las aspirantes de la semana %d: %w", e, err) // enseguida, otra vez
	}
	// Hasta que se cierra la entrega puede aparecer la carrera de otra.
	d.mirado, d.hecho = time.Now(), n > 0 || time.Now().Unix() >= g.libroDeReglas().CierreEntrega(e)
	return nil
}

// discrepaEnAspirantes dice si otro puesto examina de esa semana a una aspirante que aquí no, o de otra manera. No se le hace caso, sino a lo que salga aquí al volver a mirar.
func (g *gestorSillas) discrepaEnAspirantes(e uint32) bool {
	for _, l := range g.deNotas.listas {
		for _, x := range l.Examenes {
			if x.Encargo.Semana != e || x.Encargo.Aspirante == "" {
				continue
			}
			los, hay := g.s.examenes.La(x.Encargo.Aspirante)
			if !hay {
				return true
			}
			if mia, ya := los.De(e); !ya || mia.Encargo != x.Encargo {
				return true
			}
		}
	}
	return false
}

// abrirAspirantes dice cuántas se examinan. Contestan los que enseñaron a la IA de la red, esa semana o la que dice la historia (examenes.Papeletas): sin ellos no hay a quién sortear.
func (g *gestorSillas) abrirAspirantes(ctx context.Context, e uint32, p examenes.Plazos) (int, error) {
	s, red := g.s, g.s.o.red
	l, err := g.uno().ParaExaminarAspirantes(ctx, e, p.Abre)
	if err != nil || len(l) == 0 {
		return 0, err
	}
	x, err := g.uno().ParaExaminar(ctx, e, p.Abre)
	var dos *asiento.DosCarreras
	if errors.As(err, &dos) || err == nil && x == nil {
		return 0, nil // no se sabe quién ha enseñado a la de la red
	}
	if err != nil {
		return 0, err
	}
	h, err := g.uno().HistoriaDeEnsenar(ctx, e)
	if err != nil {
		return 0, err
	}
	papeletas := x.Unidades
	if h != nil {
		papeletas = examenes.Papeletas(x.Unidades, h.De)
	}
	ia, usa, err := g.loQueUsaba(ctx, e, p.Abre)
	if err != nil {
		return 0, err
	}
	deLaRed, err := g.loAprendido(ctx, x.Carrera, x.Apunte, x.Huella)
	if err != nil {
		return 0, fmt.Errorf("no consigo lo que aprendió la IA de la red: %w", err)
	}
	if deLaRed == usa {
		deLaRed = ""
	}
	v, err := s.azar.Pedir(ctx, p.Ronda())
	if err != nil {
		return 0, err
	}
	laRed, err := s.practicaLaRed(ctx, ia)
	if err != nil {
		return 0, err
	}
	var fallos []error
	n := 0
	for _, y := range l {
		a, err := s.aspirante(ctx, y.Aspirante)
		if err != nil {
			fallos = append(fallos, err)
			continue
		}
		despues, err := g.loAprendido(ctx, y.Carrera, y.Apunte, y.Huella, true)
		if err != nil {
			fallos = append(fallos, fmt.Errorf("no consigo lo que aprendió la aspirante %.12s…: %w", y.Aspirante, err))
			continue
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
		n++
		los := s.examenes.Para(y.Aspirante)
		if q, ya := los.De(e); ya && q.Encargo == enc {
			continue
		}
		if err := los.Poner(enc, v.Azar, papeletas); err != nil {
			fallos = append(fallos, err)
			continue
		}
		q, _ := los.De(e)
		s.reg.Info("ya se sabe qué se examina de una aspirante, y a quién le toca", "semana", e, "aspirante", y.Aspirante, "nombre", a.Nombre, "carrera", y.Carrera, "preguntas", enc.Total(), "suyas", enc.Suyas, "partida_es", enc.PartidaEs, "respaldo", enc.Respaldo,
			"toca", strings.Join(q.Orden[:min(len(q.Orden), 2*examenes.PorTanda)], " "))
	}
	return n, errors.Join(fallos...)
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

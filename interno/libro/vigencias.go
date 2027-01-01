package libro

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Trabajo es una de las cosas que hace la red en un turno: con qué modelo, con qué ejercicios y en qué escala van sus puntos.
type Trabajo struct {
	SHACampana    string // tal como tiene que ir en los recibos
	SHAManifiesto string
	Factor        int64 // milésimas
	Campana       tipos.Campana
	Manifiesto    tipos.Manifiesto

	banco  []string          // id de cada ejercicio, en el orden del fichero
	textos []tipos.Ejercicio // el banco completo, si se creó con sus ficheros
}

// Vigencia son los trabajos que se hacen desde un turno hasta que empieza la siguiente. El de un turno se hace, se repasa y se paga
// siempre con la suya, aunque se juzgue cuando ya vale otra.
type Vigencia struct {
	Desde    uint64
	Trabajos []*Trabajo
	NoSe     string // por qué este programa no sabe juzgarla; vacío si sabe
	// Aspirante es a qué IA se enseña desde entonces, por su nombre, y Suyo, lo que dice su fichero. Vacíos: la de red.json.
	Aspirante string
	Suyo      aspirantes.Aspirante
}

func nuevoTrabajo(shaCampana, shaManifiesto string, factor int64, c tipos.Campana, man tipos.Manifiesto, banco []string) (*Trabajo, error) {
	switch {
	case factor < 1:
		return nil, errors.New("el trabajo no dice cuánto valen sus puntos")
	case c.Intentos < 1 || c.Intentos > maxIntentos:
		return nil, errors.New("la campaña no dice bien cuántos intentos lleva cada tarea")
	case c.MaxFichas < 1 || c.MaxFichas > tipos.MaxFichas:
		return nil, errors.New("la campaña no dice bien el máximo de fichas por intento")
	case len(banco) == 0 || c.N != len(banco):
		return nil, fmt.Errorf("la campaña anuncia %d ejercicios y el banco trae %d", c.N, len(banco))
	case !strings.EqualFold(c.Manifiesto, shaManifiesto):
		return nil, errors.New("la campaña es para otro modelo distinto del de la red")
	}
	for i, id := range banco {
		if id == "" || len(id) > 200 {
			return nil, fmt.Errorf("el ejercicio %d del banco no tiene un nombre válido", i)
		}
	}
	return &Trabajo{SHACampana: shaCampana, SHAManifiesto: shaManifiesto, Factor: factor, Campana: c, Manifiesto: man, banco: append([]string(nil), banco...)}, nil
}

// CargarTrabajo lee la campaña, el manifiesto y el banco comprobando el sha256 de cada fichero.
func CargarTrabajo(shaCampana, shaManifiesto string, factor int64, campana, manifiesto, banco []byte) (*Trabajo, error) {
	if !strings.EqualFold(sobre.ID(campana), shaCampana) {
		return nil, errors.New("el fichero de la campaña no es el que dice la red (su sha256 es otro)")
	}
	if !strings.EqualFold(sobre.ID(manifiesto), shaManifiesto) {
		return nil, errors.New("el manifiesto del modelo no es el que dice la red (su sha256 es otro)")
	}
	var c tipos.Campana
	if err := json.Unmarshal(campana, &c); err != nil {
		return nil, fmt.Errorf("campaña ilegible: %w", err)
	}
	if !strings.EqualFold(sobre.ID(banco), c.Banco) {
		return nil, errors.New("el banco de ejercicios no es el que dice la campaña (su sha256 es otro)")
	}
	var man tipos.Manifiesto
	if err := json.Unmarshal(manifiesto, &man); err != nil {
		return nil, fmt.Errorf("manifiesto ilegible: %w", err)
	}
	ej, err := LeerBanco(banco)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ej))
	for i := range ej {
		ids[i] = ej[i].ID
	}
	t, err := nuevoTrabajo(shaCampana, shaManifiesto, factor, c, man, ids)
	if err != nil {
		return nil, err
	}
	t.textos = ej
	return t, nil
}

// Ejercicios del banco en su orden. nil si solo se conocen sus identificadores.
func (t *Trabajo) Ejercicios() []tipos.Ejercicio { return t.textos }

// Ejercicio dice qué ejercicio del banco le toca al hueco j de un nodo.
func (t *Trabajo) Ejercicio(liquidador common.Address, turno uint64, az [32]byte, nodo common.Address, j int) (int, string) {
	i := sorteo.Indice(sorteo.SemillaTarea(liquidador, turno, az, nodo, j), len(t.banco))
	return i, t.banco[i]
}

// TMil es la temperatura con la que se hacen las tareas, en milésimas.
func (t *Trabajo) TMil() int {
	if t.Campana.Tipo == "examen" {
		return 0
	}
	return t.Manifiesto.Muestreo.TMil
}

// Puntos que puede cobrar un intento de n fichas con esa evidencia declarada.
func (t *Trabajo) Puntos(n int, w int64) int64 { return tipos.PuntosIntento(n, w) * t.Factor / 1000 }

// Veredicto que sale de los números de un repaso y de la evidencia que declaró el recibo para ese intento.
func (t *Trabajo) Veredicto(d *Dictamen, declarada int64) string {
	return motor.Veredicto(tipos.Revision{N: d.N, SumaM: d.SumaM, SumaW: d.SumaW, SumaE: d.SumaE, MaxD: d.MaxD, Marca: d.Marca, Dicha: declarada},
		t.TMil(), t.Manifiesto.Umbrales)
}

// --- Las vigencias de unas reglas ---

// Vigencias que se conocen, por orden. La primera es la de red.json.
func (r *Reglas) Vigencias() []Vigencia { return *r.vigencias.Load() }

// PonerVigencias cambia las que siguen a la de red.json, que tienen que ir por orden. Para hacer las cuentas de una época tienen que
// saberse todas las que empiezan antes de que acabe: así todos los programas juzgan igual (ver vigencias.Lista.LaDe).
func (r *Reglas) PonerVigencias(siguen []Vigencia) {
	l := append([]Vigencia{r.Vigencias()[0]}, siguen...)
	r.vigencias.Store(&l)
}

// PonerIA dice cómo es la IA con la que nació la red, si tiene nombre («aspirante» en red.json). Sin su fichero no se puede saber si una carrera es de ella: ni se guardaría, ni se pagaría.
func (r *Reglas) PonerIA(a aspirantes.Aspirante) {
	l := slices.Clone(r.Vigencias())
	l[0].Aspirante, l[0].Suyo = a.ID(), a
	r.vigencias.Store(&l)
}

// Vigencia de un turno.
func (r *Reglas) Vigencia(turno uint64) Vigencia {
	l := r.Vigencias()
	for i := len(l) - 1; i > 0; i-- {
		if l[i].Desde <= turno {
			return l[i]
		}
	}
	return l[0]
}

// Trabajo da el de un turno que lleva esa campaña. nil si en ese turno no la hay, o si este programa no sabe juzgarla.
func (r *Reglas) Trabajo(turno uint64, campana string) *Trabajo {
	for _, t := range r.Vigencia(turno).Trabajos {
		if t.SHACampana == campana {
			return t
		}
	}
	return nil
}

// Ensena dice, para una red, a qué IA se enseña con esta vigencia, por su nombre, y con qué ajustes: los de red.json, con la receta y el vocabulario de ella. Falla si este programa no la entiende.
func (v Vigencia) Ensena(red perfil.Red) (ia string, x perfil.Ensenar, err error) {
	x = red.Perfil.Ensenar
	switch {
	case v.Aspirante == "" || v.Aspirante == red.Aspirante:
		return red.Aspirante, x, nil
	case v.Suyo.Receta == "":
		return v.Aspirante, x, fmt.Errorf("este programa no entiende la IA a la que se enseña (%.12s…): quizá haya que actualizarlo", v.Aspirante)
	}
	x.Receta, x.Vocabulario = v.Suyo.Receta, v.Suyo.Vocabulario
	return v.Aspirante, x, nil
}

// deSemana da la vigencia que valía en el primer turno de una semana. Es la que dice a qué IA se enseña toda esa semana: lo de una semana se paga más de un mes después, y si se mirara con la receta de
// entonces, al pasar a otra IA lo enseñado antes y aún sin pagar valdría cero.
func (r *Reglas) deSemana(e uint32) Vigencia {
	desde, _ := r.Turnos(e)
	return r.Vigencia(desde)
}

// Ensenar son los ajustes de enseñar de una semana.
func (r *Reglas) Ensenar(e uint32) (perfil.Ensenar, error) {
	_, x, err := r.deSemana(e).Ensena(r.Red)
	return x, err
}

// Aspirante es el nombre de la IA de la red en una semana: el sha256 de su fichero, o vacío si es la de siempre.
func (r *Reglas) Aspirante(e uint32) (string, error) {
	ia, _, err := r.deSemana(e).Ensena(r.Red)
	return ia, err
}

// Ensenada dice si esa ha sido alguna semana la IA de la red, con esa receta, o ya se sabe que lo será.
func (r *Reglas) Ensenada(aspirante, receta string) bool {
	return slices.ContainsFunc(r.Vigencias(), func(v Vigencia) bool {
		ia, x, err := v.Ensena(r.Red)
		return err == nil && ia == aspirante && (x.Receta == "" || x.Receta == receta)
	})
}

// Parches son los sha256 de lo aprendido que se usaba en algún turno de una época: de ahí tiene que partir una carrera para que esa semana se
// pague. «» quiere decir el modelo tal como salió de quien lo hizo.
func (r *Reglas) Parches(e uint32) (l []string) {
	desde, hasta := r.Turnos(e)
	vs := r.Vigencias()
	for i, v := range vs {
		if v.Desde >= hasta || i+1 < len(vs) && vs[i+1].Desde <= desde {
			continue
		}
		for _, t := range v.Trabajos {
			if sha := t.Manifiesto.Parche.Sigue(); !slices.Contains(l, sha) {
				l = append(l, sha)
			}
		}
	}
	return l
}

// UltimoTurno que ya ha empezado de una época.
func (r *Reglas) UltimoTurno(e uint32, ahora int64) uint64 {
	_, hasta := r.Turnos(e)
	return min(max(hasta, 1)-1, sorteo.TurnoDe(azar.Ronda(ahora), r.Red.Perfil.RondasTurno))
}

// sabeJuzgar falla si en la época hay turnos con un trabajo que este programa no conoce. Unas cuentas sin él pagarían de menos a quien
// lo hizo y de más a los otros: es mejor no firmar nada.
func (r *Reglas) sabeJuzgar(e uint32) error {
	desde, hasta := r.Turnos(e)
	l := r.Vigencias()
	for i, v := range l {
		if v.NoSe != "" && v.Desde < hasta && (i+1 == len(l) || l[i+1].Desde > desde) {
			return fmt.Errorf("en la época %d hay un trabajo que este programa no sabe juzgar: %s", e, v.NoSe)
		}
	}
	return nil
}

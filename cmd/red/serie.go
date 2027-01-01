package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/ensenar"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// serieDe junta lo que hay que saber de la red para abrir una carrera de las que paga, sin preguntar a nadie: qué modelo usa ahora, qué ha aprendido ya
// y cuándo acaba su semana. puertas puede faltar.
func serieDe(ctx context.Context, red perfil.Red, vig *vigencias.Seguidor, traer vigencias.Traer, puertas func() []string) (*ensenar.DeSerie, error) {
	fuente, err := enlace.AbrirAzar(red)
	if err != nil {
		return nil, err
	}
	dentro, err := leerManifiestos()
	if err != nil {
		return nil, err
	}
	ficha := func(sha string) ([]byte, error) {
		for _, b := range dentro {
			if sobre.ID(b) == sha {
				return b, nil
			}
		}
		c, fin := context.WithTimeout(ctx, time.Minute)
		defer fin()
		return vigencias.Pedir(c, traer, sha, "")
	}
	// Una carrera se paga si enseña a la IA de su semana, que es la que vale en el primer turno, algo después de que empiece. Con la de este instante, cuando otra ocupa su sitio se abriría una de la de antes.
	usa := vig.Lista().DeLaSemana(ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}.Empieza(time.Now().Unix()))
	ahora, err := ficha(modeloDe(usa))
	if err != nil {
		return nil, fmt.Errorf("no consigo la ficha del modelo que usa ahora la red: %w", err)
	}
	var man tipos.Manifiesto
	if err := json.Unmarshal(ahora, &man); err != nil {
		return nil, fmt.Errorf("no se entiende la ficha del modelo que usa ahora la red: %w", err)
	}
	if n := usa.Aspirante(); n != "" { // la de la red fue una aspirante, o nació con una: lo suyo sale de su fichero, y se sigue desde lo que usa la red
		a, err := vigencias.LaAspirante(ctx, traer, n)
		if err != nil {
			return nil, err
		}
		s, err := serieDeAspirante(&red, a, puertas)
		if err != nil {
			return nil, err
		}
		s.Equipos, s.Parte, s.Fuentes = 0, man.Parche.Sigue(), nil
		if p := man.Parche; p != nil && s.Parte != "" {
			for _, u := range p.Fuentes {
				s.Fuentes = append(s.Fuentes, vigencias.Junto(u, s.Parte))
			}
		}
		return s, nil
	}
	s := &ensenar.DeSerie{Receta: red.Perfil.Ensenar.Receta, Parte: man.Parche.Sigue(), Azar: ultimaRonda(fuente), Puertas: puertas, HTTP: enlace.NuevoHTTP(red.Perfil.Nombre == "local"), Red: red.Contratos.Liquidador,
		Semana: ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}}
	if p := man.Parche; p != nil && s.Parte != "" { // quien publica algo aprendido lo deja junto al fichero del motor, con su sha256 por nombre
		for _, u := range p.Fuentes {
			s.Fuentes = append(s.Fuentes, vigencias.Junto(u, s.Parte))
		}
	}
	if x, falso := strings.CutPrefix(red.Azar, "falso:"); falso { // solo en las pruebas de una máquina
		s.Relevo = "falso:" + x + ":1"
	}
	// La receta de la red lleva la ficha con la que se hizo, y tiene que salir la misma cada semana aunque la de la red cambie al aprender. Por eso primero va la
	// del modelo a secas, que no cambia. Las otras, por si la red se creó con ellas.
	s.Fichas = fichasDe(man, dentro)
	if b, err := ficha(strings.ToLower(red.Manifiesto)); err == nil && !igualQue(s.Fichas, b) {
		s.Fichas = append(s.Fichas, b)
	}
	if !igualQue(s.Fichas, ahora) {
		s.Fichas = append(s.Fichas, ahora)
	}
	return s, nil
}

// equiposDeAspirante son con los que empieza su carrera: con menos, nadie comprueba el trabajo de los demás.
const equiposDeAspirante = 3

// serieDeAspirante es lo que hace falta para abrir una carrera de una aspirante: todo sale de su fichero. red puede faltar.
func serieDeAspirante(red *perfil.Red, a aspirantes.Aspirante, puertas func() []string) (*ensenar.DeSerie, error) {
	s := &ensenar.DeSerie{Aspirante: &a, Receta: a.Receta, Parte: a.ParteDe, Fuentes: a.Fuentes, Fichas: [][]byte{[]byte(a.Manifiesto)}, Equipos: equiposDeAspirante, Azar: ultimaRonda(azar.Nuevo())}
	if red == nil {
		return s, nil
	}
	fuente, err := enlace.AbrirAzar(*red)
	if err != nil {
		return nil, err
	}
	s.Azar, s.Puertas, s.HTTP, s.Semana = ultimaRonda(fuente), puertas, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}
	s.Red = red.Contratos.Liquidador
	if x, falso := strings.CutPrefix(red.Azar, "falso:"); falso { // solo en las pruebas de una máquina
		s.Relevo = "falso:" + x + ":1"
	}
	return s, nil
}

// serieSinRed es para probar con un programa que todavía no trae ninguna red: el modelo grande con lo último que ha aprendido, tal como viaja dentro.
func serieSinRed() (*ensenar.DeSerie, error) {
	dentro, err := leerManifiestos()
	if err != nil {
		return nil, err
	}
	b, err := manifiestosDentro.ReadFile("manifiestos/" + manifiestoAprendido)
	if err != nil {
		return nil, err
	}
	var man tipos.Manifiesto
	if err := json.Unmarshal(b, &man); err != nil {
		return nil, err
	}
	return &ensenar.DeSerie{Parte: man.Parche.Sigue(), Azar: ultimaRonda(azar.Nuevo()), Fichas: fichasDe(man, dentro)}, nil
}

// fichasDe son las del mismo modelo, a secas, de entre las que trae el programa.
func fichasDe(man tipos.Manifiesto, dentro [][]byte) (l [][]byte) {
	for _, b := range dentro {
		var x tipos.Manifiesto
		if json.Unmarshal(b, &x) == nil && x.Parche == nil && strings.EqualFold(x.Modelo.Sha256, man.Modelo.Sha256) {
			l = append(l, b)
		}
	}
	return l
}

func igualQue(l [][]byte, b []byte) bool {
	return slices.ContainsFunc(l, func(x []byte) bool { return string(x) == string(b) })
}

// ultimaRonda da el azar público más nuevo: hasta hace unos segundos no lo conocía nadie.
func ultimaRonda(f azar.Fuente) func(context.Context) (uint64, []byte, error) {
	return func(ctx context.Context) (uint64, []byte, error) {
		ctx, fin := context.WithTimeout(ctx, time.Minute)
		defer fin()
		r := azar.Ronda(time.Now().Unix() - 2) // la de ahora mismo puede no haber llegado aún a todos los sitios
		v, err := f.Pedir(ctx, r)
		return r, v.Azar[:], err
	}
}

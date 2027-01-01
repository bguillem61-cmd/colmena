// Paquete examenes: el examen de cada semana lo pone la propia red. De él sale la nota, que dice cuánto ha mejorado el modelo.
//
// Nadie elige nada. Qué se examina, con qué preguntas y quién contesta sale de los registros de la carrera, que para entonces ya están cerrados, y de un número público que hasta ese momento no
// sabía nadie. Contestan unos pocos ordenadores de los que enseñan, por sorteo, y firman lo suyo. La nota es la del medio de tres: con uno solo que mienta no cambia.
package examenes

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// PorTanda son los que se llaman a la vez, y los que hacen falta para no esperar más.
	PorTanda = 3
	// Minimo de exámenes para que haya nota: con uno solo mandaría una persona.
	Minimo = 2
	// maxOrden es hasta dónde llega el sorteo. El de una aspirante acaba antes, y hacen falta los tres exámenes siempre: puede que casi nadie tenga sitio para su modelo y, bajando y bajando, acabaría
	// examinándola solo la gente de quien la propuso. Con el 5 % del trabajo de la semana decidiría 72 notas de cada 100; así, 2 (spec/PROTOCOLO.md, 5.3).
	maxOrden, ordenDeElla = 30, 12
	// diasAbrir son los DIA que se esperan, acabada la semana, antes de fijar qué se examina: lo que tarda de sobra en llegar a todos el final de la carrera.
	diasAbrir = 1
	// diasTanda son los DIA que tienen los que tocan antes de llamar a otros tres, y segundosTanda lo que se les da como poco si en esta red hay sitio.
	diasTanda, segundosTanda = 2, 600
	// diasFirmar son los que quedan, desde que valen dos, para juntar las firmas.
	diasFirmar = 4
)

// Encargo es lo que hay que examinar de una semana. Lo dice la regla, no una persona: a todos los puestos les sale el mismo.
type Encargo struct {
	V         int    `json:"v"`
	Red       string `json:"red"` // contrato Liquidador, en minúsculas
	Semana    uint32 `json:"semana"`
	Carrera   string `json:"carrera"`         // la que se pagaría sin nota
	Apunte    string `json:"apunte"`          // su último paso cerrado antes de acabar la semana
	Huella    string `json:"huella"`          // de los números que había aprendido entonces
	Antes     string `json:"antes,omitempty"` // sha256 de lo aprendido que usaba la red; vacío = el modelo tal como lo dejó quien lo hizo
	Despues   string `json:"despues"`         // y de lo que había aprendido la carrera
	Ronda     uint64 `json:"ronda"`           // la de drand de la que salen las preguntas y el sorteo
	Preguntas int    `json:"preguntas"`       // de lo que se practica: dicen cuánto mejora
	Fuera     int    `json:"fuera,omitempty"` // y de lo que no se practica nunca, detrás: dicen si empeora en lo demás
	Ia        string `json:"ia,omitempty"`    // la IA de la red esa semana, si fue una aspirante (interno/aspirantes): su sha256; vacío, la de siempre
	// Tareas es lo que ha practicado esa semana la carrera de la red, si no es lo de siempre de esa IA: {"tarea":[niveles],…}. De ahí salen las preguntas.
	Tareas string `json:"tareas,omitempty"`
	// El examen de una aspirante es otro encargo, con las mismas preguntas. Entonces la carrera, lo de antes, que es de lo que partió, y lo de después son de ella.
	Aspirante string `json:"aspirante,omitempty"`
	SusTareas string `json:"sus_tareas,omitempty"` // lo que ha practicado su carrera, si no es lo que dice su fichero
	Suyas     int    `json:"suyas,omitempty"`      // preguntas de lo que practica ella y la IA de la red no
	Usa       string `json:"usa,omitempty"`        // lo aprendido que usa la IA de la red; vacío = el modelo tal como lo dejó quien lo hizo
	DeLaRed   string `json:"de_la_red,omitempty"`  // y lo que ha aprendido su carrera esa semana, si es otra cosa
	PartidaEs string `json:"partida_es,omitempty"` // si aquello de lo que partió la aspirante es lo mismo que contesta otra, cuál: «red» o «carrera». No se contesta dos veces
	// Si partió de algo ya aprendido, contesta también su modelo tal como es: si no, bastaría con partir de algo estropeado para mejorar mucho. Es «red» si ya lo contesta la IA de la red.
	FabricaEs string `json:"fabrica_es,omitempty"`
	Respaldo  int64  `json:"respaldo,omitempty"` // el de su carrera (interno/asiento): no se examina, pasa a la nota
}

// ConFabrica dice si contesta aparte el modelo de la aspirante tal como es.
func (e Encargo) ConFabrica() bool { return e.Aspirante != "" && e.Antes != "" && e.FabricaEs == "" }

// Total de preguntas que hay que contestar.
func (e Encargo) Total() int { return e.Preguntas + e.Suyas + e.Fuera }

// Fichero son los bytes exactos de un encargo: solo hay una forma de escribir cada uno.
func (e Encargo) Fichero() []byte {
	var b bytes.Buffer
	x := json.NewEncoder(&b)
	x.SetEscapeHTML(false)
	if err := x.Encode(e); err != nil {
		panic(err) // solo lleva textos y números
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// LeerEncargo entiende uno.
func LeerEncargo(b []byte) (e Encargo, err error) {
	if json.Unmarshal(b, &e) != nil || !bytes.Equal(e.Fichero(), b) {
		return Encargo{}, errors.New("el encargo del examen no está escrito en la forma acordada")
	}
	return e, e.vale()
}

func (e Encargo) vale() error {
	if e.V != 1 || !enlace.EsDir(e.Red) || !enlace.EsID(e.Carrera) || !enlace.EsID(e.Apunte) || !enlace.EsID(e.Huella) || e.Antes != "" && !enlace.EsID(e.Antes) || !enlace.EsID(e.Despues) || e.Ronda < 1 ||
		e.Preguntas < 1 || e.Preguntas > perfil.MaxPreguntas || e.Fuera < 0 || e.Fuera > perfil.MaxPreguntas || e.Suyas < 0 || e.Suyas > e.Preguntas || e.Ia != "" && !enlace.EsID(e.Ia) {
		return errors.New("al encargo del examen le falta algo o lleva un número imposible")
	}
	if !esLista(e.Tareas) || !esLista(e.SusTareas) {
		return errors.New("el encargo del examen no dice bien qué se practicaba")
	}
	si := func(x string) bool { return x == "" || enlace.EsID(x) }
	if e.Aspirante == "" && (e.Suyas > 0 || e.Respaldo != 0 || e.SusTareas+e.Usa+e.DeLaRed+e.PartidaEs+e.FabricaEs != "") || e.Respaldo < 0 || !si(e.Aspirante) || !si(e.Usa) || !si(e.DeLaRed) || e.PartidaEs != "" && e.PartidaEs != "red" && (e.PartidaEs != "carrera" || e.DeLaRed == "") ||
		e.FabricaEs != "" && (e.FabricaEs != "red" || e.Antes == "" || e.Usa != "") {
		return errors.New("el encargo del examen no dice bien de qué aspirante es, o con qué se compara")
	}
	return nil
}

// esLista dice si es una lista de tareas escrita en la única forma en que vale, o vacía.
func esLista(s string) bool {
	var t map[string][]int
	if s == "" {
		return true
	}
	if len(s) > maxLista || json.Unmarshal([]byte(s), &t) != nil || len(t) == 0 {
		return false
	}
	b, _ := json.Marshal(t)
	return string(b) == s
}

// maxLista es de sobra para todas las tareas que hay, con sus niveles.
const maxLista = 6 << 10

// Practica son los niveles de cada tarea, de como van escritos en un encargo.
func Practica(s string) (t map[string][]int) {
	json.Unmarshal([]byte(s), &t)
	return t
}

// Suyas dice cuántas preguntas se le hacen a una aspirante de lo que practica ella y la IA de la red no: las mismas por tarea que de lo que practica la red, y en total no más. Son los niveles de cada tarea.
func Suyas(preguntas int, ella, red map[string][]int) int {
	n := 0
	for t, niveles := range ella {
		if slices.ContainsFunc(niveles, func(k int) bool { return !slices.Contains(red[t], k) }) {
			n++
		}
	}
	return min((2*preguntas*n+len(red))/(2*max(len(red), 1)), preguntas) // al más cercano
}

// Llamados son cuántos del sorteo tienen que contestar este a una hora. Los de una aspirante, el doble cada vez: hará falta quien tenga sitio para otro modelo. Valen igual los tres primeros.
func (e Encargo) Llamados(p Plazos, ahora int64) int {
	if e.Aspirante != "" {
		return min(2*p.Llamados(ahora), ordenDeElla)
	}
	return p.Llamados(ahora)
}

// Minimo de exámenes para que este tenga nota.
func (e Encargo) Minimo() int {
	if e.Aspirante != "" {
		return PorTanda
	}
	return Minimo
}

// Papeletas con las que se sortea quién examina a una aspirante: lo que ha enseñado cada cuenta esa semana a la IA de la red más lo que dice la historia de enseñar. Solo con lo primero, si la gente se va a
// enseñar a una aspirante que gusta, los pocos que queden examinarían a todas.
func Papeletas(esaSemana, historia map[common.Address]int64) map[common.Address]int64 {
	l := maps.Clone(historia)
	if l == nil {
		l = map[common.Address]int64{}
	}
	for c, n := range esaSemana {
		l[c] += n
	}
	return l
}

// Poca dice si a la IA de la red se le enseñó esa semana menos de la cuarta parte que en la historia. Con la gente enseñando a una aspirante, los pocos que queden podrían examinarse a sí mismos: esa nota paga,
// pero no basta para que la red cambie sola lo que usa. En la historia está también lo que se enseñó a la aspirante que cobra: sin eso, a las quince semanas los que quedan ya no parecerían pocos.
func Poca(esaSemana, historia map[common.Address]int64) bool {
	suma := func(m map[common.Address]int64) (n float64) {
		for _, x := range m {
			n += float64(x)
		}
		return n
	}
	return 4*suma(esaSemana) < suma(historia)
}

// Plazos del examen de una semana, en segundos Unix.
type Plazos struct {
	Abre   int64 // de la carrera cuenta lo cerrado hasta aquí: lo que se examina ya no cambia
	Tanda  int64 // cuánto se espera a los que tocan antes de llamar a otros tres
	Cierra int64 // desde aquí basta con dos exámenes
	Tope   int64 // lo más tarde que puede caducar la acción que aprueba la nota: después no contaría
}

// PlazosDe una semana en una red.
func PlazosDe(red perfil.Red, semana uint32) Plazos {
	d := red.Perfil.Dia
	fin := red.Contratos.Genesis + (int64(semana)+1)*red.Perfil.Epoca()
	p := Plazos{Abre: fin + diasAbrir*d, Tope: fin + (libro.DiasMadurez-cadena.DiasAviso-1)*d}
	p.Cierra = p.Tope - diasFirmar*d
	p.Tanda = min(max(diasTanda*d, segundosTanda), (p.Cierra-p.Abre)*3/5)
	return p
}

// Ronda es la primera que sale cuando ya no se puede cambiar nada: ni lo que se examina, ni lo que ha hecho cada uno.
func (p Plazos) Ronda() uint64 { return azar.Ronda(p.Abre) + 1 }

// Llamados son cuántos del sorteo tienen que contestar a una hora, o han tenido que hacerlo.
func (p Plazos) Llamados(ahora int64) int {
	if ahora < p.Abre || ahora >= p.Tope {
		return 0
	}
	return int(min(PorTanda*(1+(ahora-p.Abre)/p.Tanda), maxOrden))
}

// Orden es el del sorteo. Cada cuenta tiene tanta suerte como trabajo suyo se ha comprobado esa semana en esa carrera: repartirse en muchas no da más. Lo que sale de una cuenta depende solo de lo
// suyo, así que dos puestos que hayan contado un repaso de más o de menos ordenan igual a los otros.
func Orden(az [32]byte, e Encargo, unidades map[common.Address]int64) []common.Address {
	type puesto struct {
		c common.Address
		k float64
	}
	var l []puesto
	for c, n := range unidades {
		if n > 0 {
			l = append(l, puesto{c, -math.Log(suerte(az, e, c)) / float64(n)})
		}
	}
	slices.SortFunc(l, func(a, b puesto) int { return cmp.Or(cmp.Compare(a.k, b.k), bytes.Compare(a.c[:], b.c[:])) })
	n := maxOrden
	if e.Aspirante != "" {
		n = ordenDeElla
	}
	r := make([]common.Address, 0, min(len(l), n))
	for _, x := range l[:min(len(l), n)] {
		r = append(r, x.c)
	}
	return r
}

// suerte de una cuenta: un número entre 0 y 1, sin llegar a ninguno de los dos.
func suerte(az [32]byte, e Encargo, c common.Address) float64 {
	h := sha256.New()
	h.Write([]byte("rv1/examen/sorteo"))
	h.Write(az[:])
	h.Write([]byte(e.Carrera))
	h.Write(binary.BigEndian.AppendUint32(nil, e.Semana))
	h.Write(c[:])
	return (float64(binary.BigEndian.Uint64(h.Sum(nil)[:8])>>11) + 0.5) / (1 << 53)
}

// Lugar de una cuenta en el sorteo, contando desde 0; -1 si no está.
func Lugar(orden []common.Address, c common.Address) int { return slices.Index(orden, c) }

func dir(c common.Address) string { return strings.ToLower(sobre.Dir(c)) }

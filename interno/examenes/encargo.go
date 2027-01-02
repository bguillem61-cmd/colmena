// Paquete examenes: el examen de cada semana lo pone la propia red. De él sale la nota, que dice cuánto ha mejorado el modelo.
//
// Nadie elige nada. Primero se cierra todo: a una hora (Plazos.Cuenta), cada puesto fija qué se examina con lo que sabe entonces. Después sale un número público que hasta ese momento no sabía nadie, y de él, con qué preguntas y quién contesta. Contestan
// unos pocos ordenadores de la gente que ya solía enseñar, por sorteo, y firman lo suyo. La nota es la del medio de tres: con uno solo que mienta no cambia.
package examenes

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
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
	// maxConocidos son los de la gente conocida a los que se llega en el sorteo, y maxOrden, contando a los que van detrás, el relleno: los demás que enseñaron esa semana. A ellos se llega siempre. Cuando los conocidos podían llenar los treinta,
	// bastaba con que se hubieran ido para que no hubiera nota; sin nota no hay historia, y a la semana siguiente se llamaba a los mismos.
	maxConocidos, maxOrden = 18, 30
	// El de una aspirante acaba antes, hacen falta los tres exámenes siempre, y de relleno entra uno como mucho: puede que casi nadie tenga sitio para su modelo y, bajando y bajando, acabaría examinándola solo la gente de quien la propuso.
	conocidosDeElla, ordenDeElla, rellenoDeElla = 12, 18, 1
	// diasAbrir son los DIA que se esperan, acabada la semana, antes de mirar qué se examina: lo que tarda de sobra en llegar a todos el final de la carrera.
	diasAbrir = 1
	// diasCuenta son los que pasan desde entonces hasta que se fija. Son los que puede hacer esperar quien esconde los ficheros de una carrera suya (asiento.ParaExaminar). Hasta que pasan no sale el azar ni corre ningún plazo: cuando salía antes,
	// un puesto elegía lo que se examinaba sabiendo ya las preguntas y a quién le tocaba.
	diasCuenta = 3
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

// porTanda son los que se llaman cada vez. A una aspirante, el doble: hará falta quien tenga sitio para otro modelo. Valen igual los tres primeros.
func (e Encargo) porTanda() int {
	if e.Aspirante != "" {
		return 2 * PorTanda
	}
	return PorTanda
}

// llama es desde cuándo tiene que contestar quien ha salido en ese lugar del sorteo, contando desde 0. conocidas son los que van por tandas, delante (Orden). Al relleno se le llama entero, cuando ya queda poco.
func (e Encargo) llama(p Plazos, conocidas, lugar int) int64 {
	if lugar >= conocidas {
		return p.Relleno
	}
	return p.Cuenta + int64(lugar/e.porTanda())*p.Tanda
}

// vence es cuándo se le acaba el plazo a su tanda, y se llama a la siguiente.
func (e Encargo) vence(p Plazos, lugar int) int64 {
	return p.Cuenta + int64(lugar/e.porTanda()+1)*p.Tanda
}

// Toca dice si a una hora tiene que contestar quien ha salido en ese lugar, o ha tenido que hacerlo. Un lugar que no es ninguno (-1) no toca nunca.
func (e Encargo) Toca(p Plazos, conocidas, lugar int, ahora int64) bool {
	return lugar >= 0 && e.llama(p, conocidas, lugar) <= ahora && ahora < p.Tope
}

// Minimo de exámenes para que este tenga nota.
func (e Encargo) Minimo() int {
	if e.Aspirante != "" {
		return PorTanda
	}
	return Minimo
}

// relleno que puede entrar en la nota.
func (e Encargo) relleno() int {
	if e.Aspirante != "" {
		return rellenoDeElla
	}
	return PorTanda
}

// Poca dice si a la IA de la red se le enseñó esa semana menos de la cuarta parte que en la historia. Con la gente enseñando a una aspirante, los pocos que queden podrían examinarse a sí mismos, si de la gente conocida no contestan dos:
// esa nota paga, pero no basta para que la red cambie sola lo que usa. En la historia está también lo que se enseñó a la aspirante que cobra: sin eso, a las trece semanas, de media, los que quedan ya no parecerían pocos.
func Poca(esaSemana, historia map[common.Address]int64) bool {
	suma := func(m map[common.Address]int64) (n float64) {
		for _, x := range m {
			n += float64(x)
		}
		return n
	}
	return 4*suma(esaSemana) < suma(historia)
}

// Plazos del examen de una semana, en segundos Unix. A los tres primeros se los llama en Cuenta, y cada tanda de gente conocida tiene hasta que se llama a la siguiente: la primera, hasta Cuenta + Tanda.
type Plazos struct {
	Abre    int64 // de la carrera cuenta lo cerrado hasta aquí
	Cuenta  int64 // y de eso, lo que cada puesto conoce a esta hora: aquí se fija qué se examina. Después sale el azar, y desde aquí se cuentan las tandas. Hasta entonces puede que se espere a los ficheros de otra carrera
	Tanda   int64 // lo que dura cada una
	Relleno int64 // desde aquí se llama también, a todos a la vez, a los que van detrás de la gente conocida
	Cierra  int64 // desde aquí basta con dos exámenes y, si no los hay de gente conocida, entra el relleno
	Tope    int64 // lo más tarde que puede caducar la acción que aprueba la nota: después no contaría
}

// PlazosDe una semana en una red.
func PlazosDe(red perfil.Red, semana uint32) Plazos {
	d := red.Perfil.Dia
	fin := red.Contratos.Genesis + (int64(semana)+1)*red.Perfil.Epoca()
	p := Plazos{Abre: fin + diasAbrir*d, Cuenta: fin + (diasAbrir+diasCuenta)*d, Tope: fin + (libro.DiasMadurez-cadena.DiasAviso-1)*d}
	p.Cierra = p.Tope - diasFirmar*d
	p.Tanda = min(max(diasTanda*d, segundosTanda), (p.Cierra-p.Abre)*3/5)
	p.Relleno = max(p.Cuenta, p.Cierra-2*p.Tanda)
	return p
}

// Ronda es la primera que sale cuando ya no se puede cambiar nada: ni lo que se examina, ni lo que ha hecho cada uno. De ella salen las preguntas y el sorteo. Cuando era la de Abre, quien llevaba la carrera enseñaba otro paso, u otra carrera entera,
// hecho con las preguntas y sus soluciones delante.
func (p Plazos) Ronda() uint64 { return azar.Ronda(p.Cuenta) + 1 }

// Orden es el del sorteo de quién examina, y conocidas, cuántos de los primeros van por tandas. Primero, la gente conocida, por vueltas entre los puestos de los que viene (porVueltas). Detrás, el relleno: los demás que han enseñado esa semana,
// según lo que han hecho. Solo entra en la nota si al final no hay bastantes exámenes de gente conocida (Semana.Cierre).
//
// Lo de esa semana no decide solo: quien abre la carrera puede apuntar a cuentas suyas el trabajo que quiera, y antes le tocaba a él examinar lo que había hecho él. Lo que enseñaba ya cada uno, eso no lo puede
// hinchar. Si se conoce a menos gente de la que hace falta para que haya nota, como en las primeras semanas de una red que nace sin lista, no hay a quién esperar: van todos por tandas. A una aspirante, entonces, tampoco la examinan más de doce.
//
// de dice de qué fila salió cada una de las conocidas, si vienen de tres filas o más: entonces, en la nota entra como mucho una de cada una (Semana.mejores). Si no, nada, y no se mira: en una red en la que solo abren uno o dos puestos no habría
// nunca tres.
func Orden(az [32]byte, e Encargo, conocida []libro.DePuesto, esaSemana map[common.Address]int64) (orden []common.Address, conocidas int, de []string) {
	tandas, todos, igual := maxConocidos, maxOrden, maxOrden
	if e.Aspirante != "" {
		tandas, todos, igual = conocidosDeElla, ordenDeElla, conocidosDeElla
	}
	orden, de = porVueltas(az, e, conocida, tandas)
	conocidas = len(orden)
	for _, c := range sortear(az, e, "relleno", esaSemana) { // con otra suerte: los conocidos a los que no se ha llegado son los que la tuvieron mala, y con la misma irían detrás de todos
		if !slices.Contains(orden[:conocidas], c) {
			orden = append(orden, c)
		}
	}
	if conocidas < e.Minimo() {
		orden = orden[:min(len(orden), igual)]
		return orden, len(orden), nil
	}
	if len(slices.Compact(slices.Sorted(slices.Values(de)))) < PorTanda {
		de = nil
	}
	return orden[:min(len(orden), todos)], conocidas, de
}

// porVueltas sortea hasta tantas cuentas entre la gente conocida. La de cada puesto es una fila, ya sorteada según lo que hizo cada una en su semana. En cada vuelta se baraja el orden de las filas, y de cada una sale la primera que no haya salido ya:
// tenga quien tenga un puesto, y sigan o no los de los demás, suya es una de cada vuelta. La lista con la que nace la red, en el sitio de un puesto que falta, entra en cada vuelta con probabilidad (52 − semana)/52, que es lo que pesa (libro.Conocida).
//
// Todo sale de sha256 sobre el azar público, y con enteros menos la suerte de cada cuenta. La fórmula está en el protocolo: cualquiera la puede repetir en otro lenguaje.
func porVueltas(az [32]byte, e Encargo, conocida []libro.DePuesto, cuantas int) (orden []common.Address, de []string) {
	type fila struct {
		nombre  string
		cuentas []common.Address // las que quedan
		entra   uint64           // de cada 52 vueltas, en cuántas
		turno   [32]byte         // en esta vuelta
	}
	var l []*fila
	for _, x := range conocida {
		f := &fila{nombre: nombreDe(x), entra: libro.SemanasDeLaLista}
		if x.Lista && x.Puesto > 0 {
			f.entra -= min(uint64(e.Semana), f.entra)
		}
		if f.entra > 0 {
			f.cuentas = sortear(az, e, f.nombre, x.Hizo)
			l = append(l, f)
		}
	}
	for v := 0; ; v++ {
		l = slices.DeleteFunc(l, func(f *fila) bool { return len(f.cuentas) == 0 })
		if len(l) == 0 {
			return orden, de
		}
		for _, f := range l {
			f.turno = resumen(az, e, f.nombre+"/vuelta "+strconv.Itoa(v))
		}
		slices.SortFunc(l, func(a, b *fila) int { return bytes.Compare(a.turno[:], b.turno[:]) })
		for _, f := range l {
			if binary.BigEndian.Uint64(f.turno[24:])%libro.SemanasDeLaLista >= f.entra { // los últimos bytes: los primeros ya dicen el orden
				continue
			}
			i := slices.IndexFunc(f.cuentas, func(c common.Address) bool { return !slices.Contains(orden, c) })
			if i < 0 {
				f.cuentas = nil
				continue
			}
			orden, de, f.cuentas = append(orden, f.cuentas[i]), append(de, f.nombre), f.cuentas[i+1:]
			if len(orden) == cuantas {
				return orden, de
			}
		}
	}
}

// nombreDe una fila en el sorteo: «puesto 3», «lista 3» en el sitio del 3, y «lista» si no hay historia.
func nombreDe(x libro.DePuesto) string {
	switch {
	case x.Lista && x.Puesto == 0:
		return "lista"
	case x.Lista:
		return "lista " + strconv.Itoa(x.Puesto)
	}
	return "puesto " + strconv.Itoa(x.Puesto)
}

// sortear ordena unas cuentas: cada una tiene tanta suerte como peso, y repartirse en muchas no da más. Lo que sale de una depende solo de lo suyo, así que dos puestos que hayan contado un repaso de más o de menos ordenan igual a las otras.
func sortear(az [32]byte, e Encargo, cual string, pesos map[common.Address]int64) []common.Address {
	type puesto struct {
		c common.Address
		k float64
	}
	var l []puesto
	for c, n := range pesos {
		if n > 0 {
			l = append(l, puesto{c, -math.Log(suerte(az, e, cual, c)) / float64(n)})
		}
	}
	slices.SortFunc(l, func(a, b puesto) int { return cmp.Or(cmp.Compare(a.k, b.k), bytes.Compare(a.c[:], b.c[:])) })
	r := make([]common.Address, 0, len(l))
	for _, x := range l {
		r = append(r, x.c)
	}
	return r
}

// suerte de una cuenta en el sorteo de una fila, o en el del relleno: un número entre 0 y 1, sin llegar a ninguno.
func suerte(az [32]byte, e Encargo, cual string, c common.Address) float64 {
	h := resumen(az, e, cual, c[:]...)
	return (float64(binary.BigEndian.Uint64(h[:8])>>11) + 0.5) / (1 << 53)
}

// resumen es el azar que le toca a una cosa en el examen de una semana, y a nada más. Lleva el nombre de la aspirante, si es el de una, para que a cada una la examinen otros. La carrera no: su identificador lo elige quien la abre, y probando nombres
// le salían dos de los tres que examinan en todas las semanas.
func resumen(az [32]byte, e Encargo, cual string, mas ...byte) (r [32]byte) {
	h := sha256.New()
	h.Write([]byte("rv1/examen/" + cual))
	h.Write(az[:])
	h.Write([]byte(e.Aspirante))
	h.Write(binary.BigEndian.AppendUint32(nil, e.Semana))
	h.Write(mas)
	h.Sum(r[:0])
	return r
}

// Lugar de una cuenta en el sorteo, contando desde 0; -1 si no está.
func Lugar(orden []common.Address, c common.Address) int { return slices.Index(orden, c) }

func dir(c common.Address) string { return strings.ToLower(sobre.Dir(c)) }

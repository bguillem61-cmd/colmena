// Paquete aspirantes: otra IA que alguien propone para la red, descrita entera en un fichero público. Lo puede presentar cualquiera, le enseña quien quiere, y cada semana hace el mismo examen que la IA
// que contesta. Si la supera con claridad, ocupa su sitio (interno/acciones). Nadie le da permiso.
//
// Su nombre es el sha256 de su fichero: nadie puede cambiarle nada sin que sea otra. Lleva dentro todo lo que hace falta para enseñarle, menos los pesos del modelo, que se bajan de donde los
// publicó quien lo hizo y se comprueban con el sha256 de su manifiesto.
package aspirantes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"colmena/interno/aprendido"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

const (
	// MaxFichero es lo que puede ocupar una.
	MaxFichero = 64 << 10
	// MaxTarjeta es la memoria de tarjeta, en GB, que puede pedir como mucho la que quiera ser la de la red: con más, no la podría enseñar casi nadie en su casa.
	MaxTarjeta = 24

	maxNombre, maxFuentes, maxTareas, maxNiveles, maxNivel = 80, 8, 60, 40, 99
)

// Aspirante es el fichero. Los textos JSON que lleva dentro van tal cual, como texto: así su sha256 es el del fichero de verdad.
type Aspirante struct {
	V           int      `json:"v"`
	Nombre      string   `json:"nombre"`      // para las personas
	Manifiesto  string   `json:"manifiesto"`  // el fichero del modelo (tipos.Manifiesto), sin nada aprendido
	Config      string   `json:"config"`      // el config.json del modelo original
	Vocabulario string   `json:"vocabulario"` // sha256 de su tokenizer.json
	Serie       string   `json:"serie"`       // con qué ajustes se abren sus carreras, como en mejora/datos/grande/de_serie.json: {"ajustes":{…},"relevo":{…},"ejercicios":24000}
	Tareas      string   `json:"tareas"`      // qué practica: {"tarea":[niveles],…}, por orden y sin espacios
	Receta      string   `json:"receta"`      // sha256 de cómo tienen que ser sus carreras (interno/premios); sale de lo anterior
	Pide        Pide     `json:"pide"`
	ParteDe     string   `json:"parte_de,omitempty"` // sha256 de lo ya aprendido de lo que parte; vacío si parte del modelo tal como es
	Fuentes     []string `json:"fuentes,omitempty"`  // de dónde bajar eso
	Cuaderno    string   `json:"cuaderno,omitempty"` // sha256 del cuaderno de soluciones que estudió antes, si estudió uno
}

// Pide es lo que hace falta para enseñarle, en GB.
type Pide struct {
	Tarjeta int   `json:"tarjeta_gb"`
	Memoria int   `json:"memoria_gb"`
	Modelo  int64 `json:"-"` // bytes de su modelo, para saber cuánto disco hace falta. No va en el fichero: lo dice su manifiesto. 0 = no se sabe
}

// Fichero son los bytes exactos: solo hay una forma de escribir cada una.
func (a Aspirante) Fichero() []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(a); err != nil {
		panic(err) // solo lleva textos y números
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// ID es su nombre.
func (a Aspirante) ID() string { return sobre.ID(a.Fichero()) }

// Modelo es su manifiesto, ya leído.
func (a Aspirante) Modelo() (m tipos.Manifiesto, err error) {
	return m, json.Unmarshal([]byte(a.Manifiesto), &m)
}

// Practica es lo que practica: los niveles de cada tarea.
func (a Aspirante) Practica() (t map[string][]int) {
	json.Unmarshal([]byte(a.Tareas), &t)
	return t
}

// reservadas son las tareas del gimnasio que no practica nadie nunca: con ellas mira el examen si una IA empeora en lo demás (mejora/banco/gimnasio.py). Una que las practicase lo taparía.
var reservadas = []string{"bf", "calendar_arithmetic", "course_schedule", "dice", "graph_color", "group_anagrams", "jugs", "n_queens", "quantum_lock", "rectangle_count", "self_reference", "word_ladder"}

// reSerie: con qué ajustes se abren sus carreras. Son los del programa (mejora/datos/grande/de_serie.json), escritos igual. Quien la presenta solo elige lo que va entre paréntesis, el formato y las piezas. Lo
// demás decide qué se paga: cuánto se repasa, y con qué se da por bueno. Es la misma línea que en mejora/aspirantes.py.
var reSerie = regexp.MustCompile(`^(?:` + serieDeTodas + `)$`)

const serieDeTodas = `\{"ajustes":\{"formato":"(?:q4|fp8)","objetivo":"escrita","objetivos":"[a-z_]{1,20}","r":([0-9]{1,2}),"lr":([0-9.e-]{1,12}),"respuestas":8,"max_fichas":([0-9]{3,4}),"segundos":([0-9]{2,4}),"huecos":([0-9]{2,5}),"plazo":([0-9]{2,5}),"repasar_cada":2,"tope_ficha":3\.0,"coseno_min":0\.7,"filtrar":"no","imitar":"no","apartar":800,"repetir":"si","guardar":"si","equipos_al_empezar":([0-9]{1,2}),"espera_equipos":10\.0\},"relevo":\{"azar":"drand"\},"ejercicios":([0-9]{4,5})\}`

// entre qué números puede ir cada uno: r, lr, max_fichas, segundos, huecos, plazo, equipos_al_empezar y ejercicios.
var entre = [][2]float64{{4, 64}, {1e-6, 1e-3}, {512, 2048}, {60, 3600}, {64, 65_536}, {60, 14_400}, {1, 10}, {2000, 24_000}}

// modeloDePrueba son los bytes que ocupa como mucho un modelo de los de solo pruebas. Son minúsculos: no pueden ganar a nadie.
const modeloDePrueba = 64 << 20

func dePrueba(m tipos.Manifiesto) bool {
	return m.Modelo.Origen == "solo-pruebas" && m.Modelo.Bytes <= modeloDePrueba
}

// valeSerie dice si esos son los ajustes de todas. A los modelos de las pruebas solo se les mira cuántos ejercicios piden: volver a fabricarlos ocupa memoria.
func valeSerie(serie string, m tipos.Manifiesto) bool {
	if dePrueba(m) {
		var o map[string]json.RawMessage
		if json.Unmarshal([]byte(serie), &o) != nil {
			return false
		}
		n, err := strconv.Atoi(string(o["ejercicios"]))
		return err == nil && n >= 1 && float64(n) <= entre[len(entre)-1][1]
	}
	l := reSerie.FindStringSubmatch(serie)
	if l == nil {
		return false
	}
	for i, e := range entre {
		if x, err := strconv.ParseFloat(l[i+1], 64); err != nil || x < e[0] || x > e[1] {
			return false
		}
	}
	return true
}

// DePrueba dice si es uno de los modelos minúsculos de las pruebas: sus carreras pueden ir con otros ajustes, porque no puede ganar a nadie.
func (a Aspirante) DePrueba() bool {
	m, err := a.Modelo()
	return err == nil && dePrueba(m)
}

var (
	reTarea  = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	licencia = []string{"Apache-2.0", "MIT"}
)

// Leer entiende el fichero de una y mira que esté completo. Que de verdad se le pueda enseñar solo se sabe enseñándole.
func Leer(b []byte) (Aspirante, error) {
	var a Aspirante
	mal := func(f string, x ...any) (Aspirante, error) {
		return Aspirante{}, fmt.Errorf("esa aspirante no vale: "+f, x...)
	}
	if len(b) > MaxFichero {
		return mal("ocupa más de %d KB", MaxFichero>>10)
	}
	if json.Unmarshal(b, &a) != nil || !bytes.Equal(a.Fichero(), b) {
		return mal("no está escrita en la forma acordada")
	}
	for _, t := range []string{a.Nombre, a.Manifiesto, a.Config, a.Serie, a.Tareas} {
		if t == "" || strings.ContainsFunc(t, raro) { // con esas letras, dos lenguajes escribirían dos ficheros distintos
			return mal("le falta un texto, o lleva letras que no se admiten")
		}
	}
	m, err := a.Modelo()
	t := a.Practica()
	limpio, _ := json.Marshal(t)
	switch {
	case a.V != 1 || len([]rune(a.Nombre)) > maxNombre || strings.Contains(a.Nombre, "\n"):
		return mal("la versión o el nombre")
	case !enlace.EsID(a.Vocabulario) || !enlace.EsID(a.Receta) || a.ParteDe != "" && !enlace.EsID(a.ParteDe) || a.Cuaderno != "" && !enlace.EsID(a.Cuaderno):
		return mal("falta un sha256")
	case err != nil || m.V != 1 || !enlace.EsID(m.Modelo.Sha256) || m.Modelo.Bytes < 1 || len(m.Modelo.Fuentes) < 1 || m.Parche != nil:
		return mal("su manifiesto, que tiene que ser el del modelo tal como es")
	case !slices.Contains(licencia, m.Modelo.Licencia):
		return mal("la licencia de su modelo es %q, y tiene que ser %s", m.Modelo.Licencia, strings.Join(licencia, " o "))
	case !json.Valid([]byte(a.Config)) || !json.Valid([]byte(a.Serie)):
		return mal("su configuración o sus ajustes")
	case !valeSerie(a.Serie, m):
		return mal("sus ajustes: solo puede cambiar unos pocos, y con un tope")
	case a.Pide.Tarjeta < 1 || a.Pide.Tarjeta > 1024 || a.Pide.Memoria < 1 || a.Pide.Memoria > 4096:
		return mal("no dice qué ordenador pide")
	case len(t) < 1 || len(t) > maxTareas || string(limpio) != a.Tareas:
		return mal("lo que practica")
	case len(a.Fuentes) > maxFuentes || slices.ContainsFunc(append(slices.Clone(a.Fuentes), m.Modelo.Fuentes...), func(u string) bool { return !strings.HasPrefix(u, "https://") || len(u) > 300 }):
		return mal("las direcciones de las que se baja")
	}
	if _, err := aprendido.DeOrigen(m.Modelo.Origen); err != nil {
		return Aspirante{}, errors.Join(errors.New("esa aspirante no vale: es de una clase de modelo que este programa todavía no sabe enseñar"), err)
	}
	for k, l := range t {
		if slices.Contains(reservadas, k) {
			return mal("practica %s, que es de lo que solo se examina", k)
		}
		if !reTarea.MatchString(k) || len(l) < 1 || len(l) > maxNiveles || !slices.IsSorted(l) || len(slices.Compact(slices.Clone(l))) != len(l) || l[0] < 1 || l[len(l)-1] > maxNivel {
			return mal("lo que practica: la tarea %.40q", k)
		}
	}
	a.Pide.Modelo = m.Modelo.Bytes
	return a, nil
}

func raro(r rune) bool {
	return r != '\n' && unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || r == unicode.ReplacementChar
}

package premios

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Los registros de una carrera abierta (mejora/enjambre/cadena.py): sus ajustes, una cadena de apuntes firmados, cada uno con el sha256 del
// anterior, y lo que escribió cada equipo, atado a la cadena por su sha256. Dicho cuál es el último apunte, todo lo demás queda dicho: quien
// tenga los mismos ficheros saca las mismas unidades, se los haya dado quien se los haya dado.
//
// Aquí se comprueban los enlaces, las firmas y los sha256. Que cada apunte cumpla las reglas de la carrera y que las notas sean las del corrector
// lo mira el programa de la carrera («enjambre.cadena comprobar»), que es quien las tiene.

// Ficheros de una carrera, tal como los guarda y los enseña cualquiera.
const (
	FAjustes, FManifiesto, FBanco, FApuntes, DRespuestas = "mesa.json", "manifiesto.json", "banco.jsonl", "apuntes.jsonl", "respuestas"

	maxApunte = 16 << 20 // bytes de una línea de la cadena
)

// Conf son los ajustes de una carrera. Su identificador es el sha256 de todos ellos: nadie puede enseñar otros con el mismo nombre.
type Conf struct {
	ID         string
	Nombre     string
	Receta     string // sha256 de lo que no cambia de una semana a otra
	ParteDe    string // sha256 de lo ya aprendido de lo que parte; vacío si parte de cero
	SigueA     string // la carrera a la que sigue, si no parte de lo que usa la red
	Huella     string // de los números con los que empieza
	Manifiesto string
	Banco      string
	Respuestas int64 // por ejercicio
	MaxFichas  int64 // por respuesta
}

// loDeCadaVez son los ajustes que cambian de una carrera a otra sin que cambie cómo se enseña: no cuentan para la receta.
var loDeCadaVez = map[string][]string{
	"": {"id", "azar", "nombre", "banco", "ejercicios", "parte_de", "sigue_a", "huella", "carreras", "extras"},
	"ajustes": {"minutos", "pasos_max", "equipos_al_empezar", "espera_equipos", // cuánto dura
		"segundos", "vuelta", "huecos", "atraso", "silencio", "plazo", "lr", "subida", "pasos", "apartar", "copia_cada", "guardar"}, // y a qué ritmo
	"relevo": {"primera", "desde", "hasta"},
}

// LeerConf entiende el fichero mesa.json de una carrera abierta y comprueba que su identificador sale de él.
func LeerConf(b []byte) (Conf, error) {
	mal := func(que string) (Conf, error) {
		return Conf{}, fmt.Errorf("los ajustes de la carrera no valen: %s", que)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber() // los números se quedan como están escritos: así el sha256 sale igual que en el programa que los escribió
	var o map[string]any
	if d.Decode(&o) != nil || d.More() || o == nil {
		return mal("no se entienden")
	}
	c := Conf{}
	texto := func(k string) string { s, _ := o[k].(string); return s }
	c.ID, c.Nombre, c.ParteDe, c.Manifiesto, c.Banco = texto("id"), texto("nombre"), texto("parte_de"), texto("manifiesto"), texto("banco")
	c.SigueA, c.Huella = texto("sigue_a"), texto("huella")
	delete(o, "id")
	if c.ID != sobre.ID(justo(nil, o)) {
		return mal("su identificador no es el que sale de ellos")
	}
	ajustes, ok := o["ajustes"].(map[string]any)
	_, abierta := o["relevo"].(map[string]any)
	if !ok || !abierta {
		return mal("no es una carrera de las abiertas")
	}
	entero := func(k string) int64 {
		n, _ := ajustes[k].(json.Number)
		x, _ := strconv.ParseInt(string(n), 10, 32)
		return x
	}
	if c.Respuestas, c.MaxFichas = entero("respuestas"), entero("max_fichas"); c.Respuestas < 1 || c.MaxFichas < 1 {
		return mal("no dicen cuántas respuestas lleva un ejercicio o cuántas fichas caben en una")
	}
	if !esSha(c.Manifiesto) || !esSha(c.Banco) || c.ParteDe != "" && !esSha(c.ParteDe) || c.Huella != "" && !esSha(c.Huella) || c.SigueA != "" && !(esSha(c.SigueA) && esSha(c.Huella) && esSha(c.ParteDe)) {
		return mal("falta un sha256")
	}
	for donde, ks := range loDeCadaVez {
		x := o
		if donde != "" {
			x, _ = o[donde].(map[string]any)
		}
		for _, k := range ks {
			delete(x, k)
		}
	}
	c.Receta = sobre.ID(justo(nil, o))
	return c, nil
}

// justo escribe un JSON como lo escribe el programa de la carrera: sin espacios, con los nombres por orden y las letras tal cual.
func justo(b []byte, x any) []byte {
	switch x := x.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		return strconv.AppendBool(b, x)
	case json.Number:
		return append(b, x...)
	case string:
		b = append(b, '"')
		for _, r := range x {
			if i := strings.IndexRune("\"\\\n\r\t\b\f", r); i >= 0 {
				b = append(b, '\\', "\"\\nrtbf"[i])
			} else if r < 0x20 {
				b = fmt.Appendf(b, `\u%04x`, r)
			} else {
				b = append(b, string(r)...)
			}
		}
		return append(b, '"')
	case []any:
		b = append(b, '[')
		for i, y := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = justo(b, y)
		}
		return append(b, ']')
	case map[string]any:
		ks := make([]string, 0, len(x))
		for k := range x {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		b = append(b, '{')
		for i, k := range ks {
			if i > 0 {
				b = append(b, ',')
			}
			b = justo(append(justo(b, k), ':'), x[k])
		}
		return append(b, '}')
	}
	return b
}

var (
	reSha    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reAporte = regexp.MustCompile(`^([0-9]{6,9})-(0x[0-9a-f]{40})-([0-9]{18})\.sobre$`)
)

func esSha(s string) bool { return reSha.MatchString(s) }

// Apunte es un eslabón de la cadena, con lo que hace falta de él para pagar.
type Apunte struct {
	ID       string // sha256 de su cuerpo
	Anterior string
	Paso     bool           // cierra un paso; si no, es un relevo de mesa
	Quien    common.Address // la mesa que lo firma
	Ms       int64          // cuándo se cerró el paso: dice de qué semana es
	Fin      bool           // con él acaba la carrera
	Huella   string         // de lo aprendido después de este paso (paquete aprendido)
	Linea    []byte         // tal como está escrito

	aportes []entrada // los que entran en el modelo
	esperan []entrada // los de recién llegados, hasta que alguien los repase
	repasos []repasado
	fuera   []common.Address
}

type entrada struct {
	id, nombre string
	cuenta     common.Address
	llega      int64
	resp       string // sha256 de lo que escribió
	pesa       bool
}

type repasado struct {
	de  string
	por common.Address
	voto
}

// LeerApunte abre una línea de la cadena y comprueba su firma. Si encaja detrás de otra lo mira Seguir.
func LeerApunte(l []byte) (*Apunte, error) {
	mal := errors.New("un apunte de la cadena no se entiende")
	if len(l) > maxApunte {
		return nil, errors.New("un apunte de la cadena es demasiado grande")
	}
	x, ok := abrir(l)
	s := tipos.Sobre{T: palabra(x["t"]), C: palabra(x["c"]), F: palabra(x["f"])}
	if !ok || s.T != "enjambre/paso" && s.T != "enjambre/relevo" {
		return nil, mal
	}
	y, err := sobre.Abrir(s, s.T)
	if err != nil {
		return nil, fmt.Errorf("un apunte de la cadena no está bien firmado: %w", err)
	}
	c, ok := abrir(y.Cuerpo)
	e := &Apunte{ID: y.ID, Quien: y.Quien, Anterior: palabra(c["anterior"]), Linea: l, Paso: s.T == "enjambre/paso"}
	var ok2 bool
	if e.Ms, ok2 = entero(c["ms"]); !ok || !ok2 || e.Ms < 0 || !esSha(e.Anterior) {
		return nil, mal
	}
	if !e.Paso {
		return e, nil
	}
	e.Fin, e.Huella = string(c["fin"]) == "true", palabra(c["huella"])
	for _, k := range []struct {
		de string
		a  *[]entrada
	}{{"aportes", &e.aportes}, {"espera", &e.esperan}} {
		xs, ok := lista(c[k.de])
		if !ok {
			return nil, mal
		}
		for _, x := range xs {
			o, _ := abrir(x)
			n := entrada{id: palabra(o["id"]), nombre: palabra(o["nombre"]), resp: palabra(o["resp"])}
			m := reAporte.FindStringSubmatch(n.nombre)
			if m == nil || m[2] != palabra(o["cuenta"]) || !esSha(n.id) || !esSha(n.resp) {
				return nil, mal
			}
			n.cuenta = common.HexToAddress(m[2])
			n.llega, _ = strconv.ParseInt(m[3], 10, 64)
			if k.de == "aportes" {
				w, ok := numero(o["peso"])
				v, ok2 := numero(o["factor"])
				if !ok || !ok2 {
					return nil, mal
				}
				n.pesa = w > 0 && v > 0
			}
			*k.a = append(*k.a, n)
		}
	}
	rs, ok := lista(c["repasos"])
	fs, ok2 := lista(c["fuera"])
	if !ok || !ok2 {
		return nil, mal
	}
	for _, x := range rs {
		o, _ := abrir(x)
		r := repasado{de: palabra(o["de"])}
		if r.por, err = direccion("", palabra(o["por"])); err != nil || !esSha(r.de) {
			return nil, mal
		}
		n, _ := numero(o["notas_iguales"])
		r.cuadra, r.iguales = string(o["bien"]) == "true", n == 1
		e.repasos = append(e.repasos, r)
	}
	for _, x := range fs {
		a, err := direccion("", palabra(x))
		if err != nil {
			return nil, mal
		}
		e.fuera = append(e.fuera, a)
	}
	return e, nil
}

// Registros es una carrera con su cadena leída y enlazada. Los ficheros de lo que escribió cada uno se quedan en Carpeta hasta que hagan falta.
type Registros struct {
	Conf    Conf
	Carpeta string
	Cadena  []*Apunte
}

// Abrir lee los registros de una carpeta, hasta el apunte que se diga; «», hasta el final. Lo que haya después de ese apunte da igual.
func Abrir(carpeta, hasta string) (*Registros, error) {
	b, err := os.ReadFile(filepath.Join(carpeta, FAjustes))
	if err != nil {
		return nil, err
	}
	r := &Registros{Carpeta: carpeta}
	if r.Conf, err = LeerConf(b); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(carpeta, FApuntes))
	if errors.Is(err, os.ErrNotExist) {
		return r, nil // todavía no ha pasado nada
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 0, 64<<10), maxApunte+1)
	for (hasta == "" || r.Ultimo() != hasta) && s.Scan() {
		if len(bytes.TrimSpace(s.Bytes())) == 0 {
			continue
		}
		e, err := LeerApunte(bytes.Clone(s.Bytes()))
		if err == nil {
			err = r.Seguir(e)
		}
		if err != nil {
			return nil, fmt.Errorf("la cadena de la carrera falla en el apunte %d: %w", len(r.Cadena)+1, err)
		}
	}
	if hasta != "" && r.Ultimo() != hasta && s.Err() == nil {
		return nil, ErrOtraCadena
	}
	return r, s.Err()
}

// ErrOtraCadena: el apunte que se busca no está en esta cadena. O le faltan los últimos, o es otra rama.
var ErrOtraCadena = errors.New("ese apunte no está en la cadena de la carrera")

// Seguir pone un apunte detrás de los que hay, si es el que toca.
func (r *Registros) Seguir(e *Apunte) error {
	if e.Anterior != r.Ultimo() {
		return errors.New("no sigue al anterior")
	}
	if n := len(r.Cadena); n > 0 && (e.Ms < r.Cadena[n-1].Ms || r.Cadena[n-1].Fin) {
		return errors.New("es de antes que el anterior, o de después de acabar")
	}
	r.Cadena = append(r.Cadena, e)
	return nil
}

// Ultimo es el sha256 del último apunte; si no hay ninguno, el identificador de la carrera, que es el «anterior» del primero.
func (r *Registros) Ultimo() string {
	if n := len(r.Cadena); n > 0 {
		return r.Cadena[n-1].ID
	}
	return r.Conf.ID
}

// Hasta da los mismos registros cortados justo después de un apunte. false si no está.
func (r *Registros) Hasta(ultimo string) (*Registros, bool) {
	i := slices.IndexFunc(r.Cadena, func(e *Apunte) bool { return e.ID == ultimo })
	if i < 0 {
		return nil, false
	}
	return &Registros{Conf: r.Conf, Carpeta: r.Carpeta, Cadena: r.Cadena[:i+1]}, true
}

// Antes da los registros con solo los apuntes de antes de un momento, en milésimas.
func (r *Registros) Antes(ms int64) *Registros {
	n := len(r.Cadena)
	for n > 0 && r.Cadena[n-1].Ms >= ms {
		n--
	}
	return &Registros{Conf: r.Conf, Carpeta: r.Carpeta, Cadena: r.Cadena[:n]}
}

// Tiene dice si se cerró algún paso entre dos momentos.
func (r *Registros) Tiene(desde, hasta int64) bool {
	return slices.ContainsFunc(r.Cadena, func(e *Apunte) bool { return e.Paso && e.Ms >= desde && e.Ms < hasta })
}

// Abrio dice quién cerró el primer paso de la carrera y cuándo: quien la abrió de verdad. Quién la empezaba según sus ajustes no prueba nada, porque
// ahí se puede poner a cualquiera; ni vale que antes de ese paso ya hubiera tomado el mando otra mesa.
func (r *Registros) Abrio() (quien common.Address, ms int64, ok bool) {
	if len(r.Cadena) == 0 || !r.Cadena[0].Paso {
		return quien, 0, false
	}
	return r.Cadena[0].Quien, r.Cadena[0].Ms, true
}

// Escrito es un fichero con lo que escribió un equipo.
type Escrito struct {
	Fichero string // su nombre, dentro de la carpeta de respuestas
	Sha256  string
	Aporte  string
}

// Escritos dice qué ficheros hacen falta para pagar una semana: los de todos los aportes de sus pasos, entraran o no.
func (r *Registros) Escritos(desde, hasta int64) (l []Escrito) {
	visto := map[string]bool{}
	for _, e := range r.Cadena {
		if e.Ms < desde || e.Ms >= hasta {
			continue
		}
		for _, x := range e.todos() {
			if !visto[x.nombre] { // el que esperaba y después entra sale dos veces
				visto[x.nombre] = true
				l = append(l, Escrito{x.fichero(), x.resp, x.nombre})
			}
		}
	}
	return l
}

func (e *Apunte) todos() []entrada { return append(slices.Clone(e.aportes), e.esperan...) }

// Comprimido es lo que lleva detrás el nombre de un fichero de respuestas guardado así: ocupa unas nueve veces menos. Lo que dice la cadena es el sha256 del fichero sin comprimir.
const Comprimido = ".gz"

// maxEscrito es lo más que puede ocupar, ya abierto, lo que escribió un equipo en un aporte.
const maxEscrito = 1 << 30

// LeerEscrito lee lo que escribió un equipo en un aporte, esté comprimido o no. Quien lo use tiene que mirar que sea lo que dice la cadena.
func LeerEscrito(carpeta, fichero string) ([]byte, error) {
	ruta := filepath.Join(carpeta, DRespuestas, fichero)
	b, err := os.ReadFile(ruta)
	if !errors.Is(err, os.ErrNotExist) {
		return b, err
	}
	f, err := os.Open(ruta + Comprimido)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s está estropeado: %w", fichero, err)
	}
	if b, err = io.ReadAll(io.LimitReader(z, maxEscrito)); err != nil {
		return nil, fmt.Errorf("%s está estropeado: %w", fichero, err)
	}
	return b, nil
}

func (x entrada) fichero() string { return strings.TrimSuffix(x.nombre, ".sobre") + ".json" }

// ErrFaltan: sin todo lo que se escribió no se pueden hacer las cuentas.
var ErrFaltan = errors.New("faltan registros de la carrera")

// Unidades cuenta lo que enseñó cada cuenta en los pasos cerrados entre dos momentos, en milésimas (reglas de mejora/premios/LEEME.md). Los
// repasos y las expulsiones valen hasta el final de estos registros, aunque sean posteriores. falsa dice si un aporte lleva alguna nota que no es la
// del corrector; cobra, si una cuenta puede ganar algo en esta red.
func (r *Registros) Unidades(desde, hasta int64, falsa func(aporte string) bool, cobra func(common.Address) bool) (map[common.Address]int64, error) {
	c := &carrera{respuestas: r.Conf.Respuestas, tope: r.Conf.MaxFichas, fuera: map[common.Address]bool{}, votos: map[string][]voto{}, huecos: map[[2]int64]bool{}, vistas: map[[32]byte]bool{}}
	var entran []entrada
	for _, e := range r.Cadena {
		for _, a := range e.fuera {
			c.fuera[a] = true
		}
		for _, x := range e.repasos {
			v := x.voto
			v.por = dir(x.por)
			c.votos[x.de] = append(c.votos[x.de], v)
		}
		if e.Ms < desde || e.Ms >= hasta {
			continue
		}
		for _, x := range e.todos() {
			if falsa(x.nombre) { // con una nota falsa, todo lo de esa cuenta vale cero, como si la hubieran echado
				c.fuera[x.cuenta] = true
			}
		}
		for _, x := range e.aportes {
			if x.pesa {
				entran = append(entran, x)
			}
		}
	}
	slices.SortFunc(entran, func(a, b entrada) int {
		if a.llega != b.llega {
			return cmp.Compare(a.llega, b.llega)
		}
		return strings.Compare(a.nombre, b.nombre)
	})
	var as []*aporte
	visto := map[string]bool{}
	for _, x := range entran {
		if visto[x.resp] { // el mismo fichero, byte a byte: el segundo no existe
			continue
		}
		visto[x.resp] = true
		a := &aporte{nombre: x.id, equipo: dir(x.cuenta), cuenta: x.cuenta, conCuenta: true}
		vale, bueno := c.repaso(a)
		if c.fuera[x.cuenta] || !cobra(x.cuenta) || !vale {
			continue
		}
		b, err := LeerEscrito(r.Carpeta, x.fichero())
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: no está lo que escribió %s", ErrFaltan, x.nombre)
		} else if err != nil {
			return nil, err
		}
		if sobre.ID(b) != x.resp {
			return nil, fmt.Errorf("%w: lo que escribió %s no es lo que dice la cadena", ErrFaltan, x.nombre)
		}
		if es, ok := c.leer(b, a.equipo); ok {
			a.fichas, a.bueno = c.contar(es), bueno
			as = append(as, a)
		}
	}
	salen := map[common.Address]int64{}
	for a, u := range unidades(as, func(*aporte) *big.Int { return big.NewInt(1) }) {
		if !u.IsInt64() {
			return nil, errors.New("más fichas de las que caben en un número")
		}
		salen[a] = u.Int64()
	}
	return salen, nil
}

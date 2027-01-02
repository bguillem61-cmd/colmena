package premios

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"colmena/interno/aspirantes"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/mejora"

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
	maxFirma  = 200      // letras de la firma de un aporte: las de verdad son 132, y se tiene en la memoria
)

// Conf son los ajustes de una carrera. Su identificador es el sha256 de todos ellos: nadie puede enseñar otros con el mismo nombre.
type Conf struct {
	ID         string
	Nombre     string
	Aspirante  string // a cuál se enseña (interno/aspirantes); vacío: la IA con la que nació la red
	Red        string // para cuál se abrió, por la dirección de su contrato liquidador; vacío, no lo dice: las que se abrían antes
	Receta     string // sha256 de lo que no cambia de una semana a otra
	Reglas     string // sha256 de lo que, además, tiene que ser igual para todas las IA: con qué se paga y qué se repasa
	Tareas     string // lo que practica, si no es lo de siempre de esa IA: {"tarea":[niveles],…}, por orden y sin espacios
	ParteDe    string // sha256 de lo ya aprendido de lo que parte; vacío si parte de cero
	SigueA     string // la carrera a la que sigue, si no parte de lo que usa la red
	Huella     string // de los números con los que empieza
	Desde      int64  // cuándo dice quien la abrió que lo hizo, en milésimas (relevo.desde): de ahí sale de qué semana es y cuánto duró. 0 = no lo dice
	Primera    string // la cuenta que la abre (relevo.primera): su primer paso solo lo puede cerrar ella
	Manifiesto string
	Banco      string
	Respuestas int64 // por ejercicio
	MaxFichas  int64 // por respuesta

	// Atada: cada equipo firma lo suyo para esta carrera y no para otra (cadena.py, lo_firmado). Sin eso, lo que firmó en una se puede copiar en otra.
	Atada bool

	repasa float64 // la suerte que tiene un aporte de que le toque un repaso
	vence  int64   // pasos que hay para hacérselo, contados desde aquel en que se repartió
	veces  int64   // lo que se libra de repaso no pasa de tantas veces lo repasado y bueno; cero en las carreras de antes de esa regla
}

// DeOtra dice si se abrió para otra red. La misma aspirante puede estar en dos a la vez, y sus mesas se conocen: sin esto, un equipo entraría sin saberlo en la de la otra, y en la suya no cobraría.
func (c Conf) DeOtra(red string) bool { return c.Red != "" && !strings.EqualFold(c.Red, red) }

// loDeCadaVez son los ajustes que cambian de una carrera a otra sin que cambie cómo se enseña: no cuentan para la receta.
var loDeCadaVez = map[string][]string{
	"": {"id", "azar", "nombre", "banco", "ejercicios", "parte_de", "sigue_a", "huella", "carreras", "extras", "aspirante", "tareas", "sondeo"},
	"ajustes": {"minutos", "pasos_max", "equipos_al_empezar", "espera_equipos", // cuánto dura
		"segundos", "vuelta", "huecos", "atraso", "silencio", "plazo", "lr", "subida", "pasos", "apartar", "copia_cada", "guardar"}, // y a qué ritmo
	"relevo": {"primera", "desde", "hasta", "final"},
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
	c.SigueA, c.Huella, c.Aspirante = texto("sigue_a"), texto("huella"), texto("aspirante")
	if t, hay := o["tareas"].(map[string]any); hay {
		c.Tareas = string(justo(nil, t))
	}
	if x, hay := o["extras"].(map[string]any); hay {
		if s, _ := x["red"].(string); common.IsHexAddress(s) && len(s) == 42 {
			c.Red = strings.ToLower(s)
		}
	}
	delete(o, "id")
	if c.ID != sobre.ID(justo(nil, o)) {
		return mal("su identificador no es el que sale de ellos")
	}
	ajustes, ok := o["ajustes"].(map[string]any)
	relevo, abierta := o["relevo"].(map[string]any)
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
	cuanto := func(de map[string]any, k string, siNo float64) float64 {
		x, hay := de[k]
		if !hay {
			return siNo
		}
		n, _ := x.(json.Number)
		if v, err := n.Float64(); err == nil && v >= 0 {
			return v
		}
		ok = false
		return 0
	}
	c.repasa = cuanto(ajustes, "repasar", 0)
	if n := cuanto(ajustes, "repasar_cada", 0); n > 0 {
		c.repasa = 1 / n
	}
	c.vence = int64(cuanto(ajustes, "atraso", 0) + cuanto(relevo, "repaso_plazo", 8))
	if !ok {
		return mal("no se entiende cuánto se repasa")
	}
	if !esSha(c.Manifiesto) || !esSha(c.Banco) || c.Aspirante != "" && !esSha(c.Aspirante) || c.ParteDe != "" && !esSha(c.ParteDe) || c.Huella != "" && !esSha(c.Huella) || c.SigueA != "" && !(esSha(c.SigueA) && esSha(c.Huella) && esSha(c.ParteDe)) {
		return mal("falta un sha256")
	}
	_, c.Atada = relevo["final"]
	c.Primera, _ = relevo["primera"].(string)
	if n, ok := relevo["desde"].(json.Number); ok { // escrito como lo escribe la mesa: sin decimales ni exponente
		if v, err := strconv.ParseInt(string(n), 10, 64); err == nil && v > 0 {
			c.Desde = v
		}
	}
	if x, hay := relevo["sin_repasar"]; hay {
		n, _ := x.(json.Number)
		v, err := strconv.ParseInt(string(n), 10, 64)
		if err != nil || v < 1 || v > 999 || string(n) != strconv.FormatInt(v, 10) {
			return mal("no se entiende cuánto puede quedar sin repasar")
		}
		// Con el tope de las cuentas no cambia la receta: ni el de las carreras de antes de que hubiera esa regla, que se pagan con el mismo tope.
		if c.veces = v; v == vecesSin {
			delete(relevo, "sin_repasar")
		}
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
	for _, k := range []string{"r", "objetivos", "formato", "max_fichas"} { // lo que cada IA puede tener distinto
		delete(ajustes, k)
	}
	c.Reglas = sobre.ID(justo(nil, map[string]any{"ajustes": ajustes, "relevo": relevo}))
	return c, nil
}

// reglas son las que tienen que cumplir las carreras de cualquier IA (Conf.Reglas).
var reglas = sync.OnceValue(func() string {
	var x struct{ Reglas string }
	b, err := mejora.Codigo.ReadFile("datos/grande/receta.json")
	if err == nil {
		err = json.Unmarshal(b, &x)
	}
	if err != nil || !esSha(x.Reglas) {
		panic("receta.json, que va dentro del programa, no dice las reglas de todas")
	}
	return x.Reglas
})

// EsDe dice si una carrera con esos ajustes puede ser de esa aspirante: con su nombre, su modelo, su receta y las reglas de todas. La receta la escribe quien la presenta, y podría ser la de unas carreras en
// las que no se repasa nada, o en las que se da por bueno cualquier trabajo.
func (c Conf) EsDe(a aspirantes.Aspirante) bool {
	return c.Aspirante == a.ID() && c.Receta == a.Receta && c.Manifiesto == sobre.ID([]byte(a.Manifiesto)) && (a.DePrueba() || c.Reglas == reglas())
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
	ronda   int64          // la de azar público con la que se sortea qué se repasa de lo que lleva
	azar    []tirada       // el de los sorteos que ya han salido
	manda   common.Address // la mesa que manda después de este apunte (Seguir)
}

type tirada struct {
	ronda int64
	azar  string
}

type entrada struct {
	id, nombre string
	cuenta     common.Address
	llega      int64
	resp       string // sha256 de lo que escribió
	firma      string // de la cuenta, tal como viene
	pesa       bool
	raro       bool  // cuenta menos de lo que le tocaría, o nada: se repasa siempre
	paso       int64 // en el que se repartió
	utiles     int64 // ejercicios que enseñan algo, según el apunte. Sin ninguno no entra en el sorteo
	fichas     int64 // las que enseñan, según el apunte: de ellas depende que el repaso sea seguro. Se comprueban con lo que escribió antes de pagarlo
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
	if !ok {
		return nil, mal
	}
	return leerCuerpo(e, c)
}

// leerCuerpo saca de lo que dice un apunte lo que hace falta para pagar.
func leerCuerpo(e *Apunte, c objeto) (*Apunte, error) {
	mal := errors.New("un apunte de la cadena no se entiende")
	var ok2 bool
	var err error
	if e.Ms, ok2 = entero(c["ms"]); !ok2 || e.Ms < 0 || !esSha(e.Anterior) {
		return nil, mal
	}
	if !e.Paso {
		return e, nil
	}
	if e.Fin, e.Huella = string(c["fin"]) == "true", palabra(c["huella"]); len(e.Huella) > 64 {
		return nil, mal
	}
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
			n := entrada{id: palabra(o["id"]), nombre: palabra(o["nombre"]), resp: palabra(o["resp"]), firma: palabra(o["f"])}
			m := reAporte.FindStringSubmatch(n.nombre)
			if m == nil || m[2] != palabra(o["cuenta"]) || !esSha(n.id) || !esSha(n.resp) || len(n.firma) > maxFirma {
				return nil, mal
			}
			n.cuenta = common.HexToAddress(m[2])
			n.llega, _ = strconv.ParseInt(m[3], 10, 64)
			var bien, bien2 bool
			n.paso, bien = natural(o["paso"])
			if n.utiles, bien2 = natural(o["utiles"]); !bien || !bien2 {
				return nil, mal
			}
			if x, hay := o["fichas"]; hay {
				if n.fichas, bien = natural(x); !bien {
					return nil, mal
				}
			}
			if k.de == "aportes" {
				w, ok := numero(o["peso"])
				v, ok2 := numero(o["factor"])
				if !ok || !ok2 {
					return nil, mal
				}
				n.pesa, n.raro = w > 0 && v > 0, v < w || w == 0
			}
			*k.a = append(*k.a, n)
		}
	}
	rs, ok := lista(c["repasos"])
	fs, ok2 := lista(c["fuera"])
	zs, ok3 := lista(c["azar"])
	if !ok || !ok2 || !ok3 {
		return nil, mal
	}
	if e.ronda, ok = entero(c["ronda"]); !ok || e.ronda < 0 {
		return nil, mal
	}
	for _, x := range zs {
		y, _ := lista(x)
		if len(y) != 2 {
			return nil, mal
		}
		t := tirada{azar: palabra(y[1])}
		if t.ronda, ok = entero(y[0]); !ok || t.ronda < 0 || !esSha(t.azar) {
			return nil, mal
		}
		e.azar = append(e.azar, t)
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
	if err := r.Leer(f, hasta, true); err != nil {
		return nil, err
	}
	if hasta != "" && r.Ultimo() != hasta {
		return nil, ErrOtraCadena
	}
	return r, nil
}

// Leer pone detrás de los que hay los apuntes que vienen ahí, uno por línea, hasta el que se diga; «», todos. Si uno no vale se para, y los de antes se quedan. lineas: si cada uno se queda en la memoria también tal como está escrito, que ocupa más que lo demás.
func (r *Registros) Leer(de io.Reader, hasta string, lineas bool) error {
	s := bufio.NewScanner(de)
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
			return fmt.Errorf("la cadena de la carrera falla en el apunte %d: %w", len(r.Cadena)+1, err)
		}
		if !lineas {
			e.Linea = nil
		}
	}
	return s.Err()
}

// ErrSinPasos: esa carrera no tiene todavía ningún apunte.
var ErrSinPasos = errors.New("esa carrera no ha dado todavía ningún paso")

// LeerPrimero lee el primer apunte de lo que contesta una mesa a «GET /apuntes?desde=0», con su firma comprobada. Lo que venga detrás ni se lee.
func LeerPrimero(r io.Reader) (*Apunte, error) {
	d := json.NewDecoder(r)
	for _, quiero := range []json.Token{json.Delim('{'), "apuntes", json.Delim('[')} {
		if x, err := d.Token(); err != nil || x != quiero {
			return nil, errors.New("la cadena no se entiende")
		}
	}
	if !d.More() {
		return nil, ErrSinPasos
	}
	return LeerSuelto(d)
}

// LeerSuelto lee un apunte tal como lo manda una mesa. Se guardan siempre escritos igual, vengan como vengan.
func LeerSuelto(d *json.Decoder) (*Apunte, error) {
	var y struct {
		C string `json:"c"`
		F string `json:"f"`
		T string `json:"t"`
	}
	if err := d.Decode(&y); err != nil {
		return nil, errors.New("la cadena no se entiende")
	}
	n, _ := json.Marshal(y) // por orden de nombre, como los escribe la mesa
	return LeerApunte(n)
}

// ErrOtraCadena: el apunte que se busca no está en esta cadena. O le faltan los últimos, o es otra rama.
var ErrOtraCadena = errors.New("ese apunte no está en la cadena de la carrera")

// Seguir pone un apunte detrás de los que hay, si es el que toca y lo firma quien puede: cada paso, la mesa que manda, que es la que dicen los ajustes o, después de un relevo, la que lo firmó. El primero es siempre un paso: antes nadie tiene con qué votar
// otra mesa. Si los votos de un relevo valen lo dice el programa de la carrera; aquí lo puede firmar cualquiera.
func (r *Registros) Seguir(e *Apunte) error {
	if e.Anterior != r.Ultimo() {
		return errors.New("no sigue al anterior")
	}
	manda := common.HexToAddress(r.Conf.Primera)
	if n := len(r.Cadena); n > 0 {
		if manda = r.Cadena[n-1].manda; e.Ms < r.Cadena[n-1].Ms || r.Cadena[n-1].Fin {
			return errors.New("es de antes que el anterior, o de después de acabar")
		}
	} else if !e.Paso {
		return errors.New("el primer apunte no es un paso")
	}
	if e.Paso && e.Quien != manda {
		return errors.New("no lo firma la mesa que manda")
	}
	if e.manda = manda; !e.Paso {
		e.manda = e.Quien
	}
	r.Cadena = append(r.Cadena, e)
	return nil
}

// Ultimo es el sha256 del último apunte; si no hay ninguno, el identificador de la carrera, que es el «anterior» del primero.
// Trabajan son las cuentas que han aportado o repasado algo en lo que se ha cerrado desde un momento.
func (r *Registros) Trabajan(desde int64) map[common.Address]bool {
	l := map[common.Address]bool{}
	for i := len(r.Cadena) - 1; i >= 0 && r.Cadena[i].Ms >= desde; i-- {
		e := r.Cadena[i]
		for _, x := range slices.Concat(e.aportes, e.esperan) {
			l[x.cuenta] = true
		}
		for _, x := range e.repasos {
			l[x.por] = true
		}
	}
	return l
}

// Dichas son las fichas que enseñan, por cuenta, según lo que apuntó la mesa: sin comprobar nada. Sirven para decidir qué merece la pena bajar, no para pagar. En las carreras que no lo dicen, sus ejercicios.
func (r *Registros) Dichas() map[common.Address]int64 {
	l := map[common.Address]int64{}
	for _, e := range r.Cadena {
		for _, x := range e.aportes {
			if l[x.cuenta] += x.fichas; r.Conf.veces == 0 {
				l[x.cuenta] += x.utiles
			}
		}
	}
	return l
}

// Firmadas dice cuántas de las entregas que trae esta cadena firmó de verdad cada una de las cuentas que interesan, y en qué momento entró la última (en milésimas; ese lo pone la mesa). Las demás se las puede inventar.
func (r *Registros) Firmadas(interesa func(common.Address) bool) map[common.Address][2]int64 {
	l, vistas, abren := map[common.Address][2]int64{}, map[string]bool{}, []string{r.Conf.ID}
	for _, e := range r.Cadena {
		for _, x := range e.aportes {
			if !interesa(x.cuenta) || vistas[x.id] || x.paso < 0 || x.paso >= int64(len(abren)) || !r.Conf.Atada {
				continue
			}
			vistas[x.id] = true
			if q, err := sobre.QuienFirmoTexto("rv1/enjambre/aporte\n"+x.id+"\n"+abren[x.paso], x.firma); err == nil && q == x.cuenta {
				l[q] = [2]int64{l[q][0] + 1, e.Ms}
			}
		}
		if e.Paso {
			abren = append(abren, e.ID)
		}
	}
	return l
}

// Firmo dice si una cuenta firmó de verdad algo de lo que dice esta cadena que hizo. Lo demás que dice la mesa de ella puede ser inventado.
func (r *Registros) Firmo(d common.Address) bool {
	abren := []string{r.Conf.ID} // con qué apunte se abrió cada paso
	for _, e := range r.Cadena {
		for _, x := range e.aportes {
			if x.cuenta != d || x.paso >= int64(len(abren)) || !r.Conf.Atada {
				continue
			}
			q, err := sobre.QuienFirmoTexto("rv1/enjambre/aporte\n"+x.id+"\n"+abren[x.paso], x.firma)
			return err == nil && q == d // con uno basta: si la mesa se inventa el primero, se inventa los demás
		}
		if e.Paso {
			abren = append(abren, e.ID)
		}
	}
	return false
}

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

// SinTocar son los aportes que cuentan sin que los haya repasado nadie: su sorteo ya está en la cadena, no les tocó y después hubo al menos dos pasos más. Sin esos dos pasos, a quien le
// tocara no daría tiempo a echarle, e inventar sería una lotería gratis. No están los que no llegaron a sortearse, porque la carrera acabó
// antes o porque el apunte dice que no enseñan nada, ni los que les tocó y nadie los repasó: si contaran, lo inventado al final se pagaría sin riesgo. Es lo que hace la carrera
// (sortear, votar_repaso y sumar, en mejora/enjambre/cadena.py), sin lo que aquí no hace falta: quién repasa y el desempate.
func (r *Registros) SinTocar() map[string]bool {
	type cuenta struct {
		probada, fuera bool  // si tiene algo repasado y bueno, y no se le ha pasado el plazo a otro después
		visto, sin     int64 // las fichas de lo repasado y bueno, y las de lo que se ha librado; antes de esa regla, los aportes seguidos que se han librado
	}
	type juicio struct {
		de           common.Address
		paso, fichas int64
		votos        map[common.Address]bool
	}
	type papeleta struct {
		ronda  int64
		x      entrada
		raro   bool
		fichas int64
	}
	var cola []papeleta
	cuentas, juicios := map[common.Address]*cuenta{}, map[string]*juicio{}
	esperan, libres := map[string]bool{}, map[string]int64{} // de los libres, en qué paso salió su sorteo
	la := func(a common.Address) *cuenta {
		if cuentas[a] == nil {
			cuentas[a] = &cuenta{}
		}
		return cuentas[a]
	}
	entra := func(e *Apunte, x entrada, raro bool, fichas int64) {
		if x.utiles > 0 && r.Conf.repasa > 0 {
			cola = append(cola, papeleta{e.ronda, x, raro, fichas})
		}
	}
	paso, veces := int64(0), r.Conf.veces
	for _, e := range r.Cadena {
		if !e.Paso {
			continue
		}
		for _, t := range e.azar {
			for len(cola) > 0 && cola[0].ronda == t.ronda {
				x, raro, fichas, q := cola[0].x, cola[0].raro, cola[0].fichas, la(cola[0].x.cuenta)
				cola = cola[1:]
				if q.fuera || juicios[x.id] != nil {
					continue
				}
				otro := false
				for _, j := range juicios {
					otro = otro || j.de == x.cuenta
				}
				lleno := q.sin+fichas > veces*q.visto
				if veces == 0 {
					lleno = q.sin >= seguidosSin
				}
				toca := raro || !q.probada && !otro || lleno || float64(suerte(t.azar, x.id)) < r.Conf.repasa*(1<<52)
				if toca {
					juicios[x.id] = &juicio{x.cuenta, x.paso, fichas, map[common.Address]bool{}}
					delete(libres, x.id)
				} else {
					libres[x.id] = paso
				}
				switch {
				case veces == 0 && toca:
					q.sin = 0
				case veces == 0:
					q.sin++
				case !toca:
					q.sin += fichas
				}
			}
		}
		for _, x := range e.repasos {
			j := juicios[x.de]
			if j == nil {
				continue
			}
			j.votos[x.por] = x.cuadra
			si, no := 0, 0
			for _, bien := range j.votos {
				if bien {
					si++
				} else {
					no++
				}
			}
			if no > 0 && si < 2 && no < 2 {
				continue // hace falta otro que desempate
			}
			delete(juicios, x.de)
			if no < 2 {
				q := la(j.de)
				q.probada = true
				q.visto += j.fichas
			}
		}
		for _, a := range e.fuera {
			la(a).fuera = true
			maps.DeleteFunc(juicios, func(_ string, j *juicio) bool { return j.de == a })
		}
		for _, x := range e.aportes {
			if !esperan[x.id] {
				n := x.fichas
				if !x.pesa { // no se paga
					n = 0
				}
				entra(e, x, x.raro, n)
				continue
			}
			delete(esperan, x.id) // entró en el sorteo cuando llegó, y entonces ya contaron sus fichas
			if x.raro {
				entra(e, x, true, 0)
			}
		}
		for _, x := range e.esperan {
			if entra(e, x, false, x.fichas); x.utiles > 0 {
				esperan[x.id] = true
			}
		}
		paso++
		for id, j := range juicios {
			if j.paso < paso-r.Conf.vence { // le tocaba y no lo ha repasado nadie a tiempo
				la(j.de).probada = false
				delete(juicios, id)
			}
		}
	}
	cuentan := map[string]bool{}
	for id, en := range libres {
		if paso-1-en >= pasosDespues {
			cuentan[id] = true
		}
	}
	return cuentan
}

const (
	pasosDespues = 2 // los que tiene que haber después del sorteo de un aporte para que valga que no le tocara
	seguidosSin  = 9 // en las carreras que no dicen cuánto puede quedar sin repasar: como mucho, aportes seguidos de una cuenta que se libran
)

// ensenan cuenta las fichas de los ejercicios que enseñan algo.
func ensenan(es []ejercicio) (n int64) {
	for _, e := range es {
		for _, f := range e.respuestas {
			if e.ensena {
				n += int64(len(f))
			}
		}
	}
	return n
}

// suerte es el número que le sale a un aporte en el sorteo de los repasos: 52 bits.
func suerte(azar, id string) uint64 {
	h := sha256.Sum256([]byte("rv1/enjambre/suerte\n" + azar + "\nrepaso\n" + id))
	return binary.BigEndian.Uint64(h[:8]) >> 12
}

// Unidades cuenta lo que enseñó cada cuenta en los pasos cerrados entre dos momentos, en milésimas (reglas de mejora/premios/LEEME.md). Los
// repasos y las expulsiones valen hasta el final de estos registros, aunque sean posteriores. falsa dice si un aporte lleva alguna nota que no es la
// del corrector; cobra, si una cuenta puede ganar algo en esta red.
func (r *Registros) Unidades(desde, hasta int64, falsa func(aporte string) bool, cobra func(common.Address) bool) (map[common.Address]int64, error) {
	c := &carrera{respuestas: r.Conf.Respuestas, tope: r.Conf.MaxFichas, fuera: map[common.Address]bool{}, votos: map[string][]voto{}, huecos: gastados{}, vistas: map[[32]byte]bool{}}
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
	visto, libres, vistas := map[string]bool{}, r.SinTocar(), &respuestas{dir: r.Carpeta}
	defer vistas.cerrar()
	for _, x := range entran {
		if visto[x.resp] { // el mismo fichero, byte a byte: el segundo no existe
			continue
		}
		visto[x.resp] = true
		a := &aporte{nombre: x.id, equipo: dir(x.cuenta), cuenta: x.cuenta, conCuenta: true}
		vale, bueno, alguien := c.repaso(a)
		if c.fuera[x.cuenta] || !cobra(x.cuenta) || !vale || !alguien && !libres[x.id] {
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
			if r.Conf.veces > 0 && ensenan(es) != x.fichas {
				continue // la mesa apuntó otra cantidad: con menos, lo suyo se libraría del repaso seguro
			}
			if err := vistas.contar(c, es, a); err != nil {
				return nil, err
			}
			a.bueno = bueno
			as = append(as, a)
		}
	}
	if err := vistas.sumar(); err != nil {
		return nil, err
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

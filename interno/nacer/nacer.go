// Paquete nacer: quién ocupa los nueve primeros puestos de una red.
//
// No los elige nadie. Se sortean entre quienes ya han enseñado a la IA y tienen un servidor y un ordenador voluntario que funcionan. La suerte de cada cuenta es proporcional a su trabajo comprobado, así que
// repartirse en muchas no da más, y sale de un número público que no conocía nadie cuando se cerró la lista. Con los mismos ficheros, a cualquiera le sale lo mismo.
package nacer

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"colmena/interno/azar"
	"colmena/interno/cartera"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Lo que firma quien quiere un puesto.
const (
	TCandidatura = "nacer/candidatura"
	TAceptacion  = "nacer/aceptacion"
)

const (
	diasSemana = 7
	// diasLista son los DIA que hay entre el cierre y el sorteo, si las reglas no dicen otra cosa («espera»): lo que tarda de sobra en llegar a todos el final de las carreras, y en publicarse la lista. Es lo que espera también el examen de cada semana.
	diasLista = 1
	// MinSemanas distintas con trabajo comprobado que se piden en una red pública: así llenar el sorteo a última hora con tarjetas alquiladas sale más caro.
	MinSemanas = 3
	// diasPago son los DIA de la red de prueba que pasan desde que acaba una semana hasta que se paga: 30 de espera, 3 para frenarla y uno de margen.
	diasPago = 34
)

// Regla es lo que se publica antes de empezar. Con ella no queda nada que elegir después.
type Regla struct {
	V       int    `json:"v"`
	Perfil  string `json:"perfil"`           // el de la red que va a nacer
	Desde   int64  `json:"desde"`            // segundos Unix: cuándo empieza la primera semana que cuenta
	Corte   int64  `json:"corte"`            // hasta cuándo cuenta lo que se enseña y se admiten candidaturas
	Dia     int64  `json:"dia"`              // segundos que dura un día de las semanas que cuentan: 86400, o los de la red de prueba de «ensayo»
	Semanas int    `json:"semanas"`          // en cuántas distintas hay que tener trabajo comprobado
	Receta  string `json:"receta,omitempty"` // de las carreras que cuentan; vacía = vale cualquiera, solo en las pruebas
	// Abren son las cuentas cuyas carreras cuentan. Quien abriera una solo con cuentas suyas se daría por bueno a sí mismo todo lo que dijera haber hecho. Vacía = cualquiera, solo en las pruebas.
	Abren     []string `json:"abren"`
	Excluidas []string `json:"excluidas"` // cuentas de la empresa: no pueden tener ninguno de los nueve
	// Lista es la página pública donde se apunta cada uno con la dirección de su servidor. El sorteo mira los que hay en ella y, como la ve cualquiera, no se puede dejar a nadie fuera sin que se note.
	Lista string `json:"lista,omitempty"`
	// Ensayo es el contrato Liquidador de la red de prueba de la que sale el trabajo: de cada semana cuenta lo que cobró cada cuenta, que está en la cadena. Sus semanas son las de esa red. Vacío: se vuelven a comprobar los registros de
	// las carreras que dicen Receta y Abren.
	Ensayo string `json:"ensayo,omitempty"`
	// Espera son los segundos entre el cierre y el azar; 0 = un DIA. Con Ensayo tiene que dar tiempo a que se pague la última semana y, en una red pública, a que la lista esté un día de verdad a la vista.
	Espera int64  `json:"espera,omitempty"`
	Azar   string `json:"azar"` // «drand»; en las pruebas de una sola máquina, «falso:<semilla>»
}

// LeerRegla entiende el fichero de las reglas de un sorteo.
func LeerRegla(b []byte) (r Regla, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return r, fmt.Errorf("las reglas del sorteo no se entienden: %w", err)
	}
	for _, l := range []*[]string{&r.Abren, &r.Excluidas} {
		for i, x := range *l {
			if (*l)[i], err = cuentaBuena(x); err != nil {
				return r, fmt.Errorf("las reglas del sorteo no valen: %w", err)
			}
		}
		slices.Sort(*l)
		*l = append([]string{}, slices.Compact(*l)...)
	}
	if r.Ensayo != "" {
		if r.Ensayo, err = cuentaBuena(r.Ensayo); err != nil {
			return r, fmt.Errorf("las reglas del sorteo no valen: «ensayo» no es un contrato: %w", err)
		}
	}
	return r, r.vale()
}

func (r Regla) vale() error {
	mal := func(que string) error { return errors.New("las reglas del sorteo no valen: " + que) }
	p, hay := perfil.Perfiles[r.Perfil]
	switch {
	case r.V != 1 || !hay:
		return mal("no conozco esa versión o ese perfil")
	case r.Desde <= 0 || r.Dia <= 0 || r.Semanas < 1 || r.Corte < r.Desde+int64(r.Semanas)*r.semana():
		return mal("entre «desde» y «corte» no caben las semanas que piden")
	case r.Receta != "" && !esSha(r.Receta):
		return mal("la receta no es un sha256")
	case p.Publico() && r.Ensayo == "" && (r.Dia < p.Dia || r.Semanas < MinSemanas || r.Receta == "" || len(r.Abren) == 0):
		return mal("en una red pública los días duran lo que dice su perfil, hacen falta tres semanas distintas o más y hay que decir qué carreras cuentan: su receta y quién las abre. O, en vez de todo eso, de qué red de prueba salen («ensayo»)")
	case p.Publico() && r.Ensayo != "" && (r.Dia < perfil.Perfiles["ensayo-publico"].Dia || r.Semanas < MinSemanas):
		return mal("con «ensayo», cada semana tiene que durar lo que una del ensayo público, un día de verdad, y hacen falta tres distintas o más")
	case r.Espera < 0 || r.Ensayo != "" && r.espera() < diasPago*r.Dia || p.Publico() && r.espera() < 86400 || p.Publico() && r.Ensayo != "" && r.espera() < diasPago*r.Dia+86400:
		return mal(fmt.Sprintf("entre el cierre y el azar tiene que dar tiempo a que se pague la última semana, que son %d días de la red de prueba, y a que la lista esté a la vista un día de verdad: pon más «espera»", diasPago))
	case r.Azar != "drand" && !r.Local():
		return mal("el azar tiene que ser el de drand")
	case r.Lista != "" && !strings.HasPrefix(r.Lista, "https://"):
		return mal("la lista pública tiene que ser una dirección https://")
	}
	return nil
}

// ID es el sha256 de las reglas, estén escritas como estén: lo lleva cada candidatura.
func (r Regla) ID() string { return sobre.ID(escribir(r)) }

// Local dice si es la prueba de una sola máquina.
func (r Regla) Local() bool { return r.Perfil == "local" }

func (r Regla) semana() int64 { return diasSemana * r.Dia }

func (r Regla) espera() int64 { return cmp.Or(r.Espera, diasLista*r.Dia) }

// Tramos son las semanas enteras que cuentan, en segundos.
func (r Regla) Tramos() (l [][2]int64) {
	for t := r.Desde; t+r.semana() <= r.Corte; t += r.semana() {
		l = append(l, [2]int64{t, t + r.semana()})
	}
	return l
}

// Ronda es la de drand de la que sale el sorteo.
func (r Regla) Ronda() uint64 { return azar.Ronda(r.Corte+r.espera()) + 1 }

// Trabajo es lo que hizo cada cuenta. Lo saca cualquiera de los registros de las carreras y de las cuentas de la red de prueba.
type Trabajo struct {
	V       int                `json:"v"`
	Semanas []map[string]int64 `json:"semanas"` // lo que enseñó cada cuenta en cada semana, comprobado, en milésimas de ficha
	Repasos map[string]int64   `json:"repasos"` // cuántos trabajos ajenos repasó bien su ordenador voluntario
}

// Bytes es como se escribe en unidades.json.
func (t Trabajo) Bytes() []byte { return escribir(t) }

// LeerTrabajo entiende el fichero unidades.json.
func LeerTrabajo(b []byte) (t Trabajo, err error) {
	if err := json.Unmarshal(b, &t); err != nil || t.V != 1 {
		return t, errors.New("el fichero con lo que hizo cada cuenta no se entiende")
	}
	for _, m := range append(slices.Clone(t.Semanas), t.Repasos) {
		for c, n := range m {
			if d, err := cuentaBuena(c); err != nil || d != c || n < 0 {
				return t, fmt.Errorf("en lo que hizo cada cuenta hay algo que no vale: %q, %d", c, n)
			}
		}
	}
	return t, nil
}

// de una cuenta: en cuántas semanas trabajó y cuánto en total. false si no cabe en un número.
func (t Trabajo) de(cuenta string) (semanas int, total int64, cabe bool) {
	for _, m := range t.Semanas {
		n := m[cuenta]
		if n > math.MaxInt64-total {
			return 0, 0, false
		}
		if total += n; n > 0 {
			semanas++
		}
	}
	return semanas, total, true
}

// Candidatura es lo que dice, con la firma de su cuenta, quien quiere uno de los nueve puestos.
type Candidatura struct {
	V      int    `json:"v"`
	Regla  string `json:"regla"` // a qué sorteo se presenta
	Cuenta string `json:"cuenta"`
	URL    string `json:"url"` // el servidor en el que llevaría el puesto
	Ms     int64  `json:"ms"`
}

// Aceptacion la firma, ya hecho el sorteo, quien va a ocupar un puesto. Sin ella no se sienta a nadie.
type Aceptacion struct {
	V          int    `json:"v"`
	Nacimiento string `json:"nacimiento"` // sha256 del fichero con el resultado
	Cuenta     string `json:"cuenta"`
	URL        string `json:"url"`
	Ms         int64  `json:"ms"`
}

// Papeles son los de una persona: los guarda junto a su cartera y los enseña su servidor. Que los enseñe es lo que prueba que ese servidor es suyo y que funciona.
type Papeles struct {
	Candidatura tipos.Sobre  `json:"candidatura"`
	Aceptacion  *tipos.Sobre `json:"aceptacion,omitempty"`
}

// Fichero de los papeles, dentro de la carpeta de la cartera, y Ruta por la que los da el servidor.
const (
	Fichero = "nacer.json"
	Ruta    = "/v1/nacer"
)

// Presentarse firma una candidatura.
func Presentarse(w *cartera.Cartera, r Regla, url string, ms int64) (tipos.Sobre, error) {
	return sobre.Cerrar(w.ClaveCuenta(), TCandidatura, Candidatura{1, r.ID(), sobre.Dir(w.Cuenta()), url, ms})
}

// Aceptar firma que se acepta el puesto que haya tocado en un sorteo.
func Aceptar(w *cartera.Cartera, n Nacimiento, url string, ms int64) (tipos.Sobre, error) {
	return sobre.Cerrar(w.ClaveCuenta(), TAceptacion, Aceptacion{1, n.ID(), sobre.Dir(w.Cuenta()), url, ms})
}

// AbrirCandidatura comprueba la firma de una. id es su sha256.
func AbrirCandidatura(s tipos.Sobre) (c Candidatura, id string, err error) {
	a, err := sobre.AbrirEn(s, TCandidatura, &c)
	if err == nil && (c.V != 1 || c.Cuenta != sobre.Dir(a.Quien)) {
		err = errors.New("no la ha firmado la cuenta que dice")
	}
	return c, a.ID, err
}

// AbrirAceptacion comprueba la firma de una.
func AbrirAceptacion(s tipos.Sobre) (c Aceptacion, err error) {
	a, err := sobre.AbrirEn(s, TAceptacion, &c)
	if err == nil && (c.V != 1 || c.Cuenta != sobre.Dir(a.Quien)) {
		err = errors.New("no la ha firmado la cuenta que dice")
	}
	return c, err
}

// Lista es quién entra en el sorteo. Queda fijada antes de que salga el azar.
type Lista struct {
	V          int          `json:"v"`
	Regla      Regla        `json:"regla"`
	Unidades   string       `json:"unidades"` // sha256 del fichero con lo que hizo cada cuenta
	Candidatos []Candidato  `json:"candidatos"`
	Fuera      []Descartado `json:"fuera"`
}

// Candidato es quien lo cumple todo.
type Candidato struct {
	Cuenta      string `json:"cuenta"`
	URL         string `json:"url"`
	Semanas     int    `json:"semanas"`  // distintas, con trabajo comprobado
	Unidades    int64  `json:"unidades"` // la suma: sus papeletas
	Repasos     int64  `json:"repasos"`
	Candidatura string `json:"candidatura"` // su sha256
}

// Descartado es quien se presentó y no entra, con el porqué.
type Descartado struct {
	Cuenta string `json:"cuenta"`
	URL    string `json:"url"`
	Por    string `json:"por"`
}

// NuevaLista mira a cada uno de los que se han presentado. contesta dice por qué no vale el servidor de uno; nil si enseña su candidatura.
func NuevaLista(r Regla, unidades []byte, ss []tipos.Sobre, contesta func(Candidatura) error) (Lista, error) {
	t, err := LeerTrabajo(unidades)
	if err != nil {
		return Lista{}, err
	}
	if n := len(r.Tramos()); len(t.Semanas) != n {
		return Lista{}, fmt.Errorf("lo que hizo cada cuenta es de %d semanas, y las reglas cuentan %d", len(t.Semanas), n)
	}
	l := Lista{V: 1, Regla: r, Unidades: sobre.ID(unidades), Candidatos: []Candidato{}, Fuera: []Descartado{}}
	fuera := func(cuenta, url, por string) { l.Fuera = append(l.Fuera, Descartado{cuenta, url, por}) }
	type suya struct {
		Candidatura
		id string
	}
	suyas, usan := map[string]suya{}, map[string]int{}
	for _, s := range ss {
		c, id, err := AbrirCandidatura(s)
		switch {
		case err != nil:
			fuera("", "", "una candidatura sin una firma buena") // lo que diga ser no se sabe
		case c.Regla != r.ID():
			fuera(c.Cuenta, c.URL, "es para otro sorteo")
		case c.Ms >= 1000*r.Corte:
			fuera(c.Cuenta, c.URL, "llegó después del cierre")
		default: // una por cuenta: vale la última que firmó
			if x, hay := suyas[c.Cuenta]; !hay || cmp.Or(cmp.Compare(x.Ms, c.Ms), cmp.Compare(x.id, id)) < 0 {
				suyas[c.Cuenta] = suya{c, id}
			}
		}
	}
	var contestan []Candidato
	for _, x := range suyas {
		n := Candidato{Cuenta: x.Cuenta, URL: x.URL, Repasos: t.Repasos[x.Cuenta], Candidatura: x.id}
		var cabe bool
		if n.Semanas, n.Unidades, cabe = t.de(x.Cuenta); !cabe {
			fuera(x.Cuenta, x.URL, "su trabajo no cabe en un número")
		} else if por := r.noVale(n); por != "" {
			fuera(x.Cuenta, x.URL, por)
		} else if err := contesta(x.Candidatura); err != nil {
			fuera(x.Cuenta, x.URL, "su servidor no contesta bien: "+err.Error())
		} else {
			usan[x.URL]++
			contestan = append(contestan, n)
		}
	}
	for _, n := range contestan { // solo cuentan las que enseña el propio servidor: si no, con decir que el de otro es tuyo bastaría para dejarle fuera
		if usan[n.URL] > 1 {
			fuera(n.Cuenta, n.URL, "varias cuentas dicen que ese servidor es suyo")
		} else {
			l.Candidatos = append(l.Candidatos, n)
		}
	}
	slices.SortFunc(l.Candidatos, func(a, b Candidato) int { return cmp.Compare(a.Cuenta, b.Cuenta) })
	l.DejarFuera()
	return l, nil
}

// DejarFuera apunta a más gente que no entra, con su porqué: la que estaba en la lista pública y cuyo servidor no enseña nada. Sin esto desaparecería, y parecería que se la ha quitado alguien.
func (l *Lista) DejarFuera(mas ...Descartado) {
	l.Fuera = append(l.Fuera, mas...)
	slices.SortFunc(l.Fuera, func(a, b Descartado) int {
		return cmp.Or(cmp.Compare(a.Cuenta, b.Cuenta), cmp.Compare(a.URL, b.URL), cmp.Compare(a.Por, b.Por))
	})
}

// noVale dice qué le falta a alguien para entrar en el sorteo, de lo que se puede mirar sin preguntar a nadie; vacío si nada.
func (r Regla) noVale(c Candidato) string {
	u, err := enlace.LimpiarPuerta(c.URL, r.Local())
	switch {
	case slices.Contains(r.Excluidas, c.Cuenta):
		return "es una cuenta de la empresa"
	case c.Semanas < r.Semanas || c.Unidades < 1:
		return fmt.Sprintf("tiene trabajo comprobado en %d semanas distintas y hacen falta %d", c.Semanas, r.Semanas)
	case c.Repasos < 1:
		return "su ordenador voluntario no ha repasado bien ningún trabajo"
	case err != nil || u != c.URL:
		return "la dirección de su servidor no vale: tiene que ser como https://servidor.ejemplo"
	}
	return ""
}

// Bytes es la única forma de escribir una lista: su sha256 se publica antes del sorteo.
func (l Lista) Bytes() []byte { return escribir(l) }

func escribir(v any) []byte {
	var b bytes.Buffer
	x := json.NewEncoder(&b)
	x.SetEscapeHTML(false)
	x.SetIndent("", " ")
	if err := x.Encode(v); err != nil {
		panic(err) // solo lleva textos y números
	}
	return b.Bytes()
}

// mismos compara sin lo que se cuela al copiar y pegar: espacios al final y saltos de línea de Windows. El sha256 sale siempre de la forma buena.
func mismos(buena, llega []byte) bool {
	return bytes.Equal(bytes.TrimSpace(buena), bytes.TrimSpace(bytes.ReplaceAll(llega, []byte("\r\n"), []byte("\n"))))
}

// LeerLista entiende una lista ya fijada.
func LeerLista(b []byte) (l Lista, err error) {
	if err := json.Unmarshal(b, &l); err != nil || l.V != 1 || !mismos(l.Bytes(), b) {
		return l, errors.New("la lista del sorteo no está escrita en la forma acordada")
	}
	return l, l.comprobar()
}

func (l Lista) comprobar() error {
	if err := l.Regla.vale(); err != nil {
		return err
	}
	antes, usan := "", map[string]bool{}
	for _, c := range l.Candidatos {
		if d, err := cuentaBuena(c.Cuenta); err != nil || d != c.Cuenta || c.Cuenta <= antes || usan[c.URL] {
			return errors.New("en la lista del sorteo hay una cuenta o un servidor repetidos o mal escritos")
		}
		if por := l.Regla.noVale(c); por != "" {
			return fmt.Errorf("en la lista del sorteo está %s, y no cumple las reglas: %s", c.Cuenta, por)
		}
		antes, usan[c.URL] = c.Cuenta, true
	}
	return nil
}

// Nacimiento es el resultado: la lista, el azar y el orden entero.
type Nacimiento struct {
	V     int      `json:"v"`
	Lista string   `json:"lista"` // sha256 de la lista: el que se publicó antes de que saliera el azar
	Datos Lista    `json:"datos"`
	Ronda uint64   `json:"ronda"`
	Firma string   `json:"firma"` // la de drand: con ella se comprueba el azar sin preguntar a nadie. Vacía solo con el azar de las pruebas
	Azar  string   `json:"azar"`
	Orden []string `json:"orden"` // los nueve primeros, los puestos; los demás, suplentes
}

// Sortear pone en orden a los de la lista con el azar de su ronda.
func Sortear(l Lista, v azar.Valor) (Nacimiento, error) {
	n := Nacimiento{V: 1, Lista: sobre.ID(l.Bytes()), Datos: l, Ronda: v.Ronda, Firma: hex.EncodeToString(v.Firma), Azar: hex.EncodeToString(v.Azar[:]), Orden: Orden(v.Azar, l.Candidatos)}
	return n, n.comprobar()
}

// Bytes es la única forma de escribir un resultado: su sha256 es lo que aceptan los nueve.
func (n Nacimiento) Bytes() []byte { return escribir(n) }

// ID es ese sha256.
func (n Nacimiento) ID() string { return sobre.ID(n.Bytes()) }

// Leer entiende un resultado y vuelve a hacer el sorteo entero.
func Leer(b []byte) (n Nacimiento, err error) {
	if err := json.Unmarshal(b, &n); err != nil || n.V != 1 || !mismos(n.Bytes(), b) {
		return n, errors.New("el resultado del sorteo no está escrito en la forma acordada")
	}
	return n, n.comprobar()
}

// comprobar no pregunta nada a nadie: de la lista, la ronda y la firma de drand sale todo.
func (n Nacimiento) comprobar() error {
	if err := n.Datos.comprobar(); err != nil {
		return err
	}
	if n.Lista != sobre.ID(n.Datos.Bytes()) || n.Ronda != n.Datos.Regla.Ronda() {
		return errors.New("el resultado del sorteo no es el de su lista, o no usa la ronda de azar que dicen las reglas")
	}
	var az [32]byte
	x, err := hex.DecodeString(n.Azar)
	if err != nil || copy(az[:], x) != len(az) || len(x) != len(az) {
		return errors.New("el azar del sorteo no se entiende")
	}
	if n.Datos.Regla.Azar == "drand" {
		f, err := hex.DecodeString(n.Firma)
		if err != nil {
			return errors.New("la firma del azar no se entiende")
		}
		if v, err := azar.Comprobar(n.Ronda, f); err != nil {
			return err
		} else if v != az {
			return errors.New("el azar del sorteo no es el de su ronda")
		}
	}
	if !slices.Equal(n.Orden, Orden(az, n.Datos.Candidatos)) {
		return errors.New("el orden del sorteo no es el que sale de su lista y su azar")
	}
	return nil
}

// Orden es el del sorteo, con la misma fórmula con la que se sortea quién examina cada semana (examenes.Orden) y otro prefijo: cada cuenta tiene tanta suerte como trabajo. Lo que saca una depende solo de
// lo suyo, así que quitar o poner a alguien no cambia el orden de los demás.
func Orden(az [32]byte, l []Candidato) []string {
	type puesto struct {
		c string
		k float64
	}
	ps := make([]puesto, 0, len(l))
	for _, c := range l {
		ps = append(ps, puesto{c.Cuenta, -math.Log(suerte(az, common.HexToAddress(c.Cuenta))) / float64(c.Unidades)})
	}
	slices.SortFunc(ps, func(a, b puesto) int { return cmp.Or(cmp.Compare(a.k, b.k), cmp.Compare(a.c, b.c)) })
	r := make([]string, 0, len(ps))
	for _, p := range ps {
		r = append(r, p.c)
	}
	return r
}

// suerte de una cuenta: un número entre 0 y 1, sin llegar a ninguno de los dos.
func suerte(az [32]byte, c common.Address) float64 {
	h := sha256.New()
	h.Write([]byte("rv1/nacer"))
	h.Write(az[:])
	h.Write(c[:])
	return (float64(binary.BigEndian.Uint64(h.Sum(nil)[:8])>>11) + 0.5) / (1 << 53)
}

// Puesto es uno de los nueve, con quien lo va a llevar.
type Puesto struct {
	Cuenta   string
	URL      string // la del servidor, sin /aN
	Suplente bool   // entra porque ha fallado otro
}

// Sientan da los nueve primeros del orden que han aceptado. acepta dice por qué no vale uno, o nil. faltan son los que iban antes y no han aparecido. Puede dar menos de nueve.
func (n Nacimiento) Sientan(acepta func(cuenta, url string) error) (ps []Puesto, faltan []Descartado) {
	donde := map[string]string{}
	for _, c := range n.Datos.Candidatos {
		donde[c.Cuenta] = c.URL
	}
	for i, c := range n.Orden {
		if len(ps) == tipos.NumPuestos {
			break
		}
		if err := acepta(c, donde[c]); err != nil {
			faltan = append(faltan, Descartado{c, donde[c], err.Error()})
			continue
		}
		ps = append(ps, Puesto{c, donde[c], i >= tipos.NumPuestos})
	}
	return ps, faltan
}

// Asientos es el fichero que lee «red desplegar --asientos»: una línea por puesto, en orden.
func Asientos(ps []Puesto) []byte {
	var b strings.Builder
	for i, p := range ps {
		fmt.Fprintf(&b, "%s %s/a%d\n", p.Cuenta, p.URL, i+1)
	}
	return []byte(b.String())
}

func esSha(s string) bool { return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == "" }

// cuentaBuena da una cuenta en su forma de siempre, en minúsculas.
func cuentaBuena(s string) (string, error) {
	if !strings.HasPrefix(s, "0x") || !common.IsHexAddress(s) || common.HexToAddress(s) == (common.Address{}) {
		return "", fmt.Errorf("%q no es una cuenta", s)
	}
	return sobre.Dir(common.HexToAddress(s)), nil
}

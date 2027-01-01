// Paquete perfil: los mismos programas y contratos con distintos relojes.
package perfil

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"colmena/mejora"
)

type Perfil struct {
	Nombre       string `json:"nombre"`
	Dia          int64  `json:"dia"`           // segundos de un "día" del contrato
	RondasTurno  uint64 `json:"rondas_turno"`  // rondas de drand (3 s) por turno
	DuracionDias int64  `json:"duracion_dias"` // días de calendario hasta que la moneda deja de funcionar; 0 = sin fin
	CerradaDia   int64  `json:"cerrada_dia"`   // DIA del contrato, desde el comienzo, hasta que la moneda se abre sola; 0 = no nace cerrada
	Aviso        string `json:"aviso"`
	MetaFichas   int64  `json:"meta_fichas"`    // fichas por época para gastar todo el presupuesto
	MinNodosPago int    `json:"min_nodos_pago"` // con menos cuentas con trabajo comprobado, esa semana no cobra nadie
	// Ensenar dice qué parte de lo que se puede crear cada semana es para quien enseña al modelo. Sin ella, todo es para lo demás, como siempre.
	Ensenar Ensenar `json:"ensenar,omitzero"`
}

// Ensenar son las monedas de quien enseña al modelo, con su propia meta. Lo que no se crea una semana queda para las siguientes.
type Ensenar struct {
	Parte int64 `json:"parte"` // de cada 1.000, cuántas son para enseñar
	Meta  int64 `json:"meta"`  // fichas que enseñan en una semana para gastar toda esa parte
	// Receta es el sha256 de cómo tiene que ser una carrera para que se pague (interno/premios, Receta). Vacía: vale cualquiera, solo en pruebas.
	Receta string `json:"receta,omitempty"`
	// Vocabulario es el sha256 del tokenizer.json del modelo que se enseña: con él vuelve a leer cada puesto las respuestas para ponerles nota. Tiene que
	// ser el mismo en todos. Lo dan las puertas, como los demás ficheros de la red.
	Vocabulario string `json:"vocabulario,omitempty"`
	// Preguntas son las que tiene el examen de cada semana, del que sale su nota (interno/examenes). 0 = las de siempre para esa clase de red.
	Preguntas int `json:"preguntas,omitempty"`
	// Fuera son las que lleva además de lo que no se practica nunca, para ver si la IA empeora en lo demás. 0 = las de siempre para esa clase de red.
	Fuera int `json:"fuera,omitempty"`
	// Minimo es lo que tiene que decir la nota de la IA de la red, en milésimas de punto, para que los puestos usen ellos solos lo que ha aprendido. 0 = 5.000 en una red pública, y en las demás, cualquier mejora.
	Minimo int64 `json:"minimo,omitempty"`
}

// MaxPreguntas que puede tener un examen.
const MaxPreguntas = 3000

// Cuantas preguntas tiene el examen de cada semana. Con menos se tarda menos, y el margen es más ancho: la nota, que es su extremo bajo, sale menor.
func (p Perfil) Cuantas() int {
	switch {
	case p.Ensenar.Preguntas > 0:
		return p.Ensenar.Preguntas
	case p.Publico():
		return 1500
	}
	return 120
}

// CuantasFuera son las preguntas de lo que nadie practica. Con 390 se ve una bajada de unos cuatro puntos, y el examen se alarga una cuarta parte.
func (p Perfil) CuantasFuera() int {
	switch {
	case p.Ensenar.Fuera > 0:
		return p.Ensenar.Fuera
	case p.Publico():
		return 390
	}
	return 60
}

var reSha = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (e Ensenar) revisar(p Perfil) error {
	switch {
	case e == Ensenar{}:
		return nil
	case e.Parte < 0 || e.Parte > 1000 || e.Meta < 1 || e.Meta > 1<<53:
		return errors.New("red.json: en «ensenar», la parte va de 0 a 1.000 y la meta es de una ficha o más")
	case e.Preguntas < 0 || e.Preguntas > MaxPreguntas || e.Preguntas > 0 && e.Preguntas < 20:
		return errors.New("red.json: en «ensenar», las preguntas del examen van de 20 a 3.000")
	case e.Minimo < 0 || e.Minimo > 100_000:
		return errors.New("«ensenar»: lo que tiene que mejorar la IA de la red para que se use lo que ha aprendido son milésimas de punto, de 1 a 100.000")
	case e.Fuera < 0 || e.Fuera > MaxPreguntas || e.Fuera > 0 && e.Fuera < 20:
		return errors.New("red.json: en «ensenar», las preguntas de fuera van de 20 a 3.000")
	case e.Receta != "" && !reSha.MatchString(e.Receta) || e.Vocabulario != "" && !reSha.MatchString(e.Vocabulario):
		return errors.New("red.json: en «ensenar», la receta o el vocabulario no son un sha256")
	case (e.Receta == "" || e.Vocabulario == "") && e.Parte > 0 && p.Publico():
		return errors.New("red.json: en una red pública hay que decir qué carreras se pagan y con qué se corrigen: faltan la receta o el vocabulario de «ensenar»")
	}
	return nil
}

// Época = 7 DIA. Espera = 30 DIA. Ventana de veto = 3 DIA. Bloqueo de la empresa = 365 DIA.
func (p Perfil) Epoca() int64 { return 7 * p.Dia }

// AperturaMaxima es cuándo se abre sola una moneda que nace cerrada y empieza en genesis. 0 si no nace cerrada.
func (p Perfil) AperturaMaxima(genesis int64) int64 {
	if p.CerradaDia == 0 {
		return 0
	}
	return genesis + p.CerradaDia*p.Dia
}

// Publico dice si es una red en la que entra cualquiera. Las demás son pruebas nuestras y no se publican.
func (p Perfil) Publico() bool { return p.Nombre == "ensayo-publico" || p.Nombre == "definitivo" }

// Moneda dice cómo se llama la moneda de una prueba, que no se elige. Vacío en el definitivo. La de la prueba cerrada
// tiene otro nombre porque llega a poderse enviar y no caduca: nadie debe tomarla por la de ensayo.
func (p Perfil) Moneda() (nombre, simbolo string) {
	switch p.Nombre {
	case "definitivo":
		return "", ""
	case "ensayo-cerrado":
		return "PRUEBA CERRADA SIN VALOR", "PRUEBA"
	}
	return "ENSAYO SIN VALOR", "ENSAYO"
}

var Perfiles = map[string]Perfil{
	"local":          {Nombre: "local", Dia: 3, RondasTurno: 2, DuracionDias: 0, Aviso: "SIMULACIÓN en una sola máquina", MetaFichas: 2000, MinNodosPago: 2},
	"ensayo-cerrado": {Nombre: "ensayo-cerrado", Dia: 12, RondasTurno: 14, DuracionDias: 0, CerradaDia: 365, Aviso: "PRUEBA CERRADA SIN VALOR, solo con carteras del proyecto", MetaFichas: 2000, MinNodosPago: 2},
	// En el ensayo público cada día de verdad es una semana de la red, menos seis segundos: el primer pago se ve al sexto día, y todo cambia siempre a la misma hora. Lo demás es como en la definitiva, también pagar por
	// enseñar: de ahí salen los nueve puestos (interno/nacer). El turno se acorta a 561 s para que quepa entero, 154 veces, en una semana. De comprobar una carrera al día: 45 s fijos y unos 100 por equipo (medido el 1-1-2027).
	"ensayo-publico": {Nombre: "ensayo-publico", Dia: 12342, RondasTurno: 187, DuracionDias: 180, Aviso: "ENSAYO SIN VALOR: no se puede enviar y deja de funcionar en una fecha fija", MetaFichas: 14_000_000, MinNodosPago: 3, Ensenar: deSerie(metaEnsenar / 7)},
	// Con esta meta, un portátil que ayuda ocho horas al día gana lo mismo sean tres o cinco mil: unas 26 monedas la primera semana.
	// Eso era antes de apartar lo de enseñar: con tres de cada diez partes para lo demás, unas 8.
	// El tope de cada semana solo se reparte entero con unos diez mil. Así los primeros no se quedan con todo por casi ningún trabajo.
	"definitivo": {Nombre: "definitivo", Dia: 86400, RondasTurno: 200, DuracionDias: 0, CerradaDia: 365, Aviso: "La moneda nace cerrada: se gana y se gasta en la IA, y no se puede enviar hasta que se abra", MetaFichas: 6_500_000_000, MinNodosPago: 3, Ensenar: deSerie(metaEnsenar)},
}

// metaEnsenar son las fichas que se enseñan en una semana de verdad para repartir toda la parte de enseñar: lo que hacen unos sesenta equipos sin parar.
const metaEnsenar = 50_000_000_000

// deSerie es lo que paga una red pública por enseñar al modelo: siete de cada diez partes, y todas si se llega a la meta. La receta y el vocabulario van con el código que abre las carreras: así no se separan.
func deSerie(meta int64) Ensenar {
	b, err := mejora.Codigo.ReadFile("datos/grande/receta.json")
	var x struct{ Receta, Vocabulario string }
	if err = errors.Join(err, json.Unmarshal(b, &x)); err != nil {
		panic(err) // va dentro del programa
	}
	return Ensenar{Parte: 700, Meta: meta, Receta: x.Receta, Vocabulario: x.Vocabulario}
}

// Contestador: equipo identificado que responde a personas. Hoy son de la empresa.
type Contestador struct {
	Nodo        string `json:"nodo"`
	ClaveX      string `json:"clave_x"`
	Responsable string `json:"responsable"`
	Contacto    string `json:"contacto"`
	Pais        string `json:"pais"`
}

type Puesto struct {
	Dir string `json:"dir"`
	URL string `json:"url"` // base, p. ej. https://p1.ejemplo/a1
}

type Contratos struct {
	Liquidador string `json:"liquidador"`
	Moneda     string `json:"moneda"`
	Caja       string `json:"caja"`
	Boveda     string `json:"boveda"`
	Fondo      string `json:"fondo"`
	Registro   string `json:"registro"`
	Genesis    int64  `json:"genesis"`
	Fin        int64  `json:"fin"` // 0 = moneda normal; si no, fecha unix en que el ensayo deja de funcionar
	// AperturaMaxima es cuándo se puede empezar a enviar entre personas aunque la empresa no haga nada. La empresa puede
	// adelantarlo: la fecha que vale en cada momento la dice el contrato. 0 = nació abierta, o es un ensayo, que no se abre nunca.
	AperturaMaxima int64 `json:"apertura_maxima"`
}

// Red es el fichero red.json: todo lo que un programa necesita para unirse. Va dentro del
// programa publicado y cualquiera puede usar otro distinto con --red.
type Red struct {
	V              int           `json:"v"`
	Perfil         Perfil        `json:"perfil"`
	CadenaID       int64         `json:"cadena_id"`
	RPC            []string      `json:"rpc"`
	Contratos      Contratos     `json:"contratos"`
	Puestos        []Puesto      `json:"puestos"`
	Puertas        []string      `json:"puertas"`
	Contestadores  []Contestador `json:"contestadores"`
	CuentasEmpresa []string      `json:"cuentas_empresa"` // no ganan nada del 85 %
	Arbitros       []string      `json:"arbitros"`
	Manifiesto     string        `json:"manifiesto"` // sha256
	Campana        string        `json:"campana"`    // sha256
	Azar           string        `json:"azar"`       // "drand" o, solo en pruebas, "falso:<semilla>"
	// Mesas son las primeras direcciones en las que se busca una carrera de las que enseñan al modelo. Las demás las dan ellas, las puertas y el contrato
	// Registro: basta con que conteste una.
	Mesas []string `json:"mesas,omitempty"`
	// Aspirante es la IA con la que nace la red (interno/aspirantes), si no es la de siempre: el sha256 de su fichero. Su receta y su vocabulario van también en perfil.ensenar. Después manda la vigencia.
	Aspirante string `json:"aspirante,omitempty"`
	// Historia es el sha256 del fichero con las cuentas y los puntos con los que nace la red (libro/inicial.go): de ahí sale quién repasa a los voluntarios hasta que haya una época pagada.
	Historia string `json:"historia,omitempty"`
	// CuentasAdmitidas son las únicas cuentas de cobro que pueden apuntar ordenadores en una prueba cerrada. Vacío =
	// cualquiera. En una red pública no se admite.
	CuentasAdmitidas []string `json:"cuentas_admitidas,omitempty"`
}

// Admite dice si una cuenta de cobro puede apuntar ordenadores en esta red. Las del proyecto, siempre.
func (r Red) Admite(cuenta string) bool {
	es := func(x string) bool { return strings.EqualFold(x, cuenta) }
	return len(r.CuentasAdmitidas) == 0 || slices.ContainsFunc(r.CuentasAdmitidas, es) || slices.ContainsFunc(r.CuentasEmpresa, es)
}

func Leer(ruta string) (Red, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return Red{}, err
	}
	return Interpretar(b)
}

func Interpretar(b []byte) (Red, error) {
	var r Red
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("red.json: %w", err)
	}
	if r.Perfil.Dia <= 0 || r.Perfil.RondasTurno == 0 {
		return r, errors.New("red.json: perfil incompleto")
	}
	if err := r.Perfil.Ensenar.revisar(r.Perfil); err != nil {
		return r, err
	}
	if r.Aspirante != "" && (!reSha.MatchString(r.Aspirante) || r.Perfil.Ensenar.Receta == "" || r.Perfil.Ensenar.Vocabulario == "") {
		return r, errors.New("red.json: «aspirante» es el sha256 de la IA con la que nace la red, y su receta y su vocabulario van en «ensenar»")
	}
	if r.Historia != "" && !reSha.MatchString(r.Historia) {
		return r, errors.New("red.json: «historia» es el sha256 de un fichero")
	}
	if len(r.Puestos) != 9 {
		return r, errors.New("red.json: deben ser 9 puestos")
	}
	vistos := map[string]bool{}
	for i := range r.Puestos {
		r.Puestos[i].Dir = strings.ToLower(r.Puestos[i].Dir)
		if vistos[r.Puestos[i].Dir] {
			return r, errors.New("red.json: puesto repetido")
		}
		vistos[r.Puestos[i].Dir] = true
	}
	if len(r.CuentasAdmitidas) > 0 && r.Perfil.Publico() {
		return r, errors.New("red.json: en una red pública entra cualquiera: «cuentas_admitidas» solo vale en una prueba cerrada")
	}
	for i, x := range r.CuentasAdmitidas {
		x = strings.ToLower(strings.TrimSpace(x))
		if len(x) != 42 || x[:2] != "0x" || strings.Trim(x[2:], "0123456789abcdef") != "" {
			return r, fmt.Errorf("red.json: en «cuentas_admitidas» hay algo que no es una cuenta: %q", x)
		}
		r.CuentasAdmitidas[i] = x
	}
	if strings.HasPrefix(r.Azar, "falso") && r.Perfil.Nombre != "local" {
		return r, errors.New("red.json: el azar falso solo se admite en pruebas locales")
	}
	return r, nil
}

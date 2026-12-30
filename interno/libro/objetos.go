package libro

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Objeto es un mensaje firmado ya leído y comprobado en todo lo que no depende de otros mensajes.
// Guarda solo lo que hace falta para las cuentas: las fichas de un recibo no están aquí, solo cuántas son.
type Objeto struct {
	ID    string         `json:"id"`
	Tipo  string         `json:"t"`
	Quien common.Address `json:"quien"`           // quien lo firmó
	Turno uint64         `json:"turno,omitempty"` // alta: desde; recibo: el suyo; dictamen y arbitraje: el del recibo; vale: el de la pregunta
	Clave string         `json:"clave"`           // un puesto solo da acuse a un objeto por clave

	Alta     *Alta     `json:"alta,omitempty"`
	Recibo   *Recibo   `json:"recibo,omitempty"`
	Dictamen *Dictamen `json:"dictamen,omitempty"` // también los arbitrajes
	Vale     *Vale     `json:"vale,omitempty"`
}

type Alta struct {
	Cuenta       common.Address `json:"cuenta"`
	Huecos       int            `json:"huecos"`
	ClaveX       string         `json:"clave_x,omitempty"`
	Motor        string         `json:"motor,omitempty"`
	Clase        string         `json:"clase,omitempty"`
	SO           string         `json:"so,omitempty"`
	Identificado bool           `json:"identificado,omitempty"`
}

type Recibo struct {
	Campana    string  `json:"campana,omitempty"`
	Manifiesto string  `json:"manifiesto,omitempty"`
	Tareas     []Tarea `json:"tareas,omitempty"` // la primera es la del hueco 0, y así seguidas
	Clase      string  `json:"clase,omitempty"`
	Malo       string  `json:"malo,omitempty"` // por qué no vale nunca, sea cual sea el trabajo de su turno; ver Reglas.Defecto
}

type Tarea struct {
	E string  `json:"e"`
	N []int32 `json:"n"`           // fichas de cada intento
	W []int64 `json:"w"`           // evidencia que declara cada uno, en milésimas
	L []int   `json:"l,omitempty"` // los intentos que dicen que se cortaron por largo
}

type Dictamen struct {
	Recibo    string `json:"recibo"`
	J         int    `json:"j"`
	A         int    `json:"a"`
	Veredicto string `json:"veredicto"`
	N         int    `json:"n"`
	SumaM     int64  `json:"suma_m"`
	SumaW     int64  `json:"suma_w"`
	SumaE     int64  `json:"suma_e"`
	MaxD      int64  `json:"max_d"`
	Marca     string `json:"marca,omitempty"`
	Lp        []byte `json:"lp,omitempty"`     // un byte por ficha
	Puesto    int    `json:"puesto,omitempty"` // arbitraje de quien ocupa ese puesto, de 1 a 9; 0 = de un árbitro de red.json
}

type Vale struct {
	Nodo     common.Address `json:"nodo"`
	Pregunta string         `json:"pregunta"`
	Fichas   int64          `json:"fichas"`
}

// Veredictos posibles de un repaso.
const (
	Bien     = "bien"
	Duda     = "duda"
	Mal      = "mal"
	SinDatos = "sin_datos"
)

// Error de un mensaje que no se puede ni guardar. Codigo es para programas y Texto para personas.
type Error struct{ Codigo, Texto string }

func (e *Error) Error() string { return e.Texto }

func fallo(codigo, formato string, a ...any) error { return &Error{codigo, fmt.Sprintf(formato, a...)} }

// EsID dice si un texto es un resumen de 32 bytes en hexadecimal y minúsculas.
func EsID(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// esDir exige la forma canónica: 0x y 40 cifras hexadecimales en minúsculas.
func esDir(s string) (common.Address, bool) {
	if len(s) != 42 || s[:2] != "0x" || s != strings.ToLower(s) {
		return common.Address{}, false
	}
	b, err := hex.DecodeString(s[2:])
	if err != nil {
		return common.Address{}, false
	}
	return common.BytesToAddress(b), true
}

// esEtiqueta: textos cortos y visibles que acaban en listados públicos.
func esEtiqueta(s string) bool {
	if len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e || strings.IndexByte("<>&\"'\\", s[i]) >= 0 {
			return false
		}
	}
	return true
}

// canonico exige que el cuerpo sea exactamente el JSON compacto con los campos en el orden de
// interno/tipos. Así dos programas en lenguajes distintos nunca entienden cosas distintas (campos
// repetidos, con otras mayúsculas o con espacios de relleno).
func canonico(cuerpo []byte, v any) error {
	b, err := json.Marshal(v)
	if err != nil || !bytes.Equal(b, cuerpo) {
		return fallo("forma", "el mensaje no está escrito en la forma acordada")
	}
	return nil
}

// clavesExactas es la versión tolerante con el orden, para lo que puede firmar una página web.
func clavesExactas(cuerpo []byte, claves ...string) error {
	var m map[string]json.RawMessage
	if json.Unmarshal(cuerpo, &m) != nil || len(m) != len(claves) {
		return fallo("forma", "el mensaje no tiene los campos acordados")
	}
	for _, c := range claves {
		if _, ok := m[c]; !ok {
			return fallo("forma", "al mensaje le falta el campo %s", c)
		}
	}
	return nil
}

func (r *Reglas) comun(v int, red string) error {
	if v != 1 {
		return fallo("version", "versión de mensaje desconocida: %d", v)
	}
	if red != r.redTexto {
		return fallo("otra_red", "el mensaje es de otra red")
	}
	return nil
}

// firmante: el cuerpo dice quién lo firma y debe ser verdad. Así dos resultados iguales de personas
// distintas tienen identificadores distintos y nadie puede firmar una copia ajena.
func firmante(dice string, firmo common.Address) error {
	if d, ok := esDir(dice); !ok || d != firmo {
		return fallo("firmante", "el mensaje dice ser de otro ordenador distinto del que lo firma")
	}
	return nil
}

func turnoPosible(t uint64) error {
	if t == 0 || t > maxTurno {
		return fallo("turno", "turno imposible: %d", t)
	}
	return nil
}

// abrir comprueba tamaño y firma y lee el cuerpo en v.
func abrir(s tipos.Sobre, v any) (sobre.Abierto, error) {
	max := MaxCuerpoNormal
	if s.T == tipos.TRecibo {
		max = tipos.MaxRecibo
	}
	if sobre.B64.DecodedLen(len(s.C)) > max {
		return sobre.Abierto{}, fallo("grande", "el mensaje es demasiado grande")
	}
	a, err := sobre.AbrirEn(s, s.T, v)
	if err != nil {
		return a, fallo("mensaje", "mensaje no válido: %v", err)
	}
	return a, nil
}

// Leer comprueba firma, forma y límites de un mensaje. Si devuelve error, el mensaje no se guarda.
func (r *Reglas) Leer(s tipos.Sobre) (*Objeto, error) {
	switch s.T {
	case tipos.TNodo:
		return r.leerNodo(s)
	case tipos.TRecibo:
		return r.leerRecibo(s)
	case tipos.TDictamen, tipos.TArbitraje:
		return r.leerDictamen(s)
	case tipos.TVale:
		return r.leerVale(s)
	}
	return nil, fallo("tipo", "los puestos no guardan mensajes de este tipo")
}

func (r *Reglas) leerNodo(s tipos.Sobre) (*Objeto, error) {
	var n tipos.Nodo
	a, err := abrir(s, &n)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(r.comun(n.V, n.Red), turnoPosible(n.Desde), canonico(a.Cuerpo, n)); err != nil {
		return nil, primero(err)
	}
	cuenta, ok := esDir(n.Cuenta)
	if !ok || cuenta == (common.Address{}) {
		return nil, fallo("cuenta", "la cuenta de cobro no es una dirección válida")
	}
	if q, err := sobre.QuienFirmoTexto(sobre.TextoCuenta(a.Quien), n.FirmaCuenta); err != nil || q != cuenta {
		return nil, fallo("firma_cuenta", "la cuenta de cobro no ha firmado que acepta a este ordenador")
	}
	if n.Huecos < 0 || n.Huecos > tipos.MaxHuecos {
		return nil, fallo("huecos", "los huecos deben estar entre 0 y %d", tipos.MaxHuecos)
	}
	if n.ClaveX != "" {
		if x, err := sobre.B64.DecodeString(n.ClaveX); err != nil || len(x) != 32 {
			return nil, fallo("clave_x", "la clave de cifrado del ordenador no es válida")
		}
	}
	if !esEtiqueta(n.Motor) || !esEtiqueta(n.Clase) || !esEtiqueta(n.SO) {
		return nil, fallo("texto", "la descripción del ordenador lleva letras no admitidas")
	}
	return &Objeto{ID: a.ID, Tipo: s.T, Quien: a.Quien, Turno: n.Desde,
		Clave: fmt.Sprintf("nodo|%s|%d", textoDir(a.Quien), n.Desde),
		Alta:  &Alta{Cuenta: cuenta, Huecos: n.Huecos, ClaveX: n.ClaveX, Motor: n.Motor, Clase: n.Clase, SO: n.SO, Identificado: n.Identificado}}, nil
}

// primero se queda con el primer error de una lista unida, que ya es un texto claro.
func primero(err error) error {
	if u, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range u.Unwrap() {
			if e != nil {
				return e
			}
		}
	}
	return err
}

func (r *Reglas) leerRecibo(s tipos.Sobre) (*Objeto, error) {
	var c tipos.Recibo
	a, err := abrir(s, &c)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(r.comun(c.V, c.Red), turnoPosible(c.Turno), canonico(a.Cuerpo, c)); err != nil {
		return nil, primero(err)
	}
	if err := firmante(c.Nodo, a.Quien); err != nil {
		return nil, err
	}
	if !esEtiqueta(c.Motor) || !esEtiqueta(c.Clase) {
		return nil, fallo("texto", "la descripción del ordenador lleva letras no admitidas")
	}
	o := &Objeto{ID: a.ID, Tipo: s.T, Quien: a.Quien, Turno: c.Turno, Clave: fmt.Sprintf("recibo|%s|%d", textoDir(a.Quien), c.Turno),
		Recibo: &Recibo{Campana: c.Campana, Manifiesto: c.Manifiesto, Clase: c.Clase, Malo: defecto(c)}}
	if o.Recibo.Malo != "" { // no se guarda de más lo que nadie va a mirar
		o.Recibo.Campana, o.Recibo.Manifiesto = "", ""
		return o, nil
	}
	o.Recibo.Tareas = make([]Tarea, len(c.Tareas))
	for i, t := range c.Tareas {
		y := Tarea{E: t.E, N: make([]int32, len(t.R)), W: make([]int64, len(t.R))}
		for k, x := range t.R {
			y.N[k], y.W[k] = int32(len(x.F)), x.W
			if x.X == "largo" {
				y.L = append(y.L, k)
			}
		}
		o.Recibo.Tareas[i] = y
	}
	return o, nil
}

const maxIntentos = 1024 // de cada tarea

// Defecto dice por qué un recibo no vale en su turno, sin mirar todavía de quién es ni qué ejercicios le tocaban. Lo que depende del
// trabajo de ese turno se mira cada vez: puede que al llegar aquí el recibo aún no se supiera que había cambiado.
func (r *Reglas) Defecto(o *Objeto) string {
	if o.Recibo.Malo != "" {
		return o.Recibo.Malo
	}
	t := r.Trabajo(o.Turno, o.Recibo.Campana) // los resúmenes, letra por letra: escritos de otra manera nadie los reconocería para repasarlos
	if t == nil {
		return "se hizo con otra lista de ejercicios"
	}
	if o.Recibo.Manifiesto != t.SHAManifiesto {
		return "se hizo con otro modelo de IA"
	}
	for _, x := range o.Recibo.Tareas {
		if len(x.N) != t.Campana.Intentos {
			return fmt.Sprintf("debía traer %d respuestas por tarea", t.Campana.Intentos)
		}
		for _, n := range x.N {
			if int(n) > t.Campana.MaxFichas {
				return fmt.Sprintf("tiene una respuesta de más de %d fichas", t.Campana.MaxFichas)
			}
		}
		for _, k := range x.L {
			if int(x.N[k]) != t.Campana.MaxFichas {
				return "dice que se cortó por largo sin llegar al máximo"
			}
		}
	}
	return ""
}

// defecto dice por qué un recibo no vale nunca, o "" si está bien formado.
func defecto(c tipos.Recibo) string {
	switch {
	case len(c.Campana) > 64 || len(c.Manifiesto) > 64:
		return "no dice con qué se hizo"
	case len(c.Tareas) == 0:
		return "no trae ninguna tarea"
	case len(c.Tareas) > tipos.MaxHuecos:
		return "trae demasiadas tareas"
	}
	for i, t := range c.Tareas {
		if t.J != i {
			return "sus tareas no van seguidas desde la primera: falta alguna o está cambiada de sitio"
		}
		if t.E == "" || len(t.E) > 200 {
			return "tiene un ejercicio sin nombre válido"
		}
		if len(t.R) == 0 || len(t.R) > maxIntentos || len(t.R) != len(c.Tareas[0].R) {
			return "debía traer las mismas respuestas por tarea"
		}
		for _, x := range t.R {
			for _, f := range x.F {
				if f < 0 {
					return "tiene fichas que no existen"
				}
			}
			if x.W < 0 || x.W > tipos.MaxEvidencia(len(x.F)) {
				return "declara más trabajo del que cabe en una respuesta"
			}
			switch x.X {
			case "eog":
			case "bucle", "largo":
				if len(x.F) == 0 {
					return "tiene una respuesta vacía que no termina como debe"
				}
			default:
				return "tiene un final desconocido"
			}
		}
	}
	return ""
}

const maxMedida = 1 << 40 // ninguna suma de milésimas honrada se acerca

func (r *Reglas) leerDictamen(s tipos.Sobre) (*Objeto, error) {
	var d tipos.Dictamen
	a, err := abrir(s, &d)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(r.comun(d.V, d.Red), turnoPosible(d.Turno), canonico(a.Cuerpo, d)); err != nil {
		return nil, primero(err)
	}
	if err := firmante(d.Nodo, a.Quien); err != nil {
		return nil, err
	}
	if !EsID(d.Recibo) {
		return nil, fallo("recibo", "no dice bien qué recibo repasa")
	}
	if d.J < 0 || d.J >= tipos.MaxHuecos || d.A < 0 || d.A >= maxIntentos {
		return nil, fallo("intento", "no dice bien qué intento repasa")
	}
	if d.Puesto < 0 || d.Puesto > tipos.NumPuestos || d.Puesto > 0 && s.T != tipos.TArbitraje {
		return nil, fallo("puesto", "solo el arbitraje de quien ocupa un puesto dice cuál es, de 1 a %d", tipos.NumPuestos)
	}
	v := d.Revision
	switch d.Veredicto {
	case Bien, Duda, Mal, SinDatos:
	default:
		return nil, fallo("veredicto", "veredicto desconocido")
	}
	switch v.Marca {
	case "", "fin", "salto", "prohibida":
	default:
		return nil, fallo("revision", "marca de repaso desconocida")
	}
	for _, x := range []int64{v.SumaM, v.SumaW, v.SumaE, v.MaxD} {
		if x < 0 || x > maxMedida || v.SumaE > v.SumaW+1 { // por tramos nunca hay más que entera, salvo el redondeo
			return nil, fallo("revision", "las medidas del repaso son imposibles")
		}
	}
	lp, err := sobre.B64.DecodeString(v.Lp)
	if err != nil || v.N < 0 || v.N > tipos.MaxFichas || len(lp) != v.N {
		return nil, fallo("revision", "el repaso debe traer un número por cada ficha")
	}
	clave := fmt.Sprintf("dictamen|%s|%s", textoDir(a.Quien), d.Recibo)
	if s.T == tipos.TDictamen && r.arbitros[a.Quien] { // si dijera lo mismo en los dos, tendrían el mismo identificador
		return nil, fallo("arbitro", "un árbitro no repasa además como voluntario")
	}
	if s.T == tipos.TArbitraje {
		if d.Puesto == 0 && !r.arbitros[a.Quien] { // si ocupa el puesto que dice lo deciden los acuses: ver Cuenta
			return nil, fallo("arbitro", "quien firma no es un árbitro de esta red")
		}
		clave = fmt.Sprintf("arbitraje|%s|%s|%d|%d|%d", textoDir(a.Quien), d.Recibo, d.J, d.A, d.Puesto)
	}
	return &Objeto{ID: a.ID, Tipo: s.T, Quien: a.Quien, Turno: d.Turno, Clave: clave,
		Dictamen: &Dictamen{Recibo: d.Recibo, J: d.J, A: d.A, Veredicto: d.Veredicto, N: v.N,
			SumaM: v.SumaM, SumaW: v.SumaW, SumaE: v.SumaE, MaxD: v.MaxD, Marca: v.Marca, Lp: lp, Puesto: d.Puesto}}, nil
}

func (r *Reglas) leerVale(s tipos.Sobre) (*Objeto, error) {
	var v tipos.Vale
	a, err := abrir(s, &v)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(r.comun(v.V, v.Red), turnoPosible(v.Turno), clavesExactas(a.Cuerpo, "v", "red", "turno", "cuenta", "nodo", "pregunta", "fichas")); err != nil {
		return nil, primero(err)
	}
	if c, ok := esDir(v.Cuenta); !ok || c != a.Quien {
		return nil, fallo("cuenta", "el vale debe firmarlo la cuenta que paga")
	}
	n, ok := esDir(v.Nodo)
	if !ok {
		return nil, fallo("nodo", "el vale no dice bien quién contestó")
	}
	if !EsID(v.Pregunta) {
		return nil, fallo("pregunta", "el vale no dice bien a qué pregunta corresponde")
	}
	if v.Fichas < 1 || v.Fichas > tipos.MaxFichas { // ninguna respuesta es más larga
		return nil, fallo("fichas", "cantidad de fichas imposible: una respuesta tiene entre 1 y %d", tipos.MaxFichas)
	}
	return &Objeto{ID: a.ID, Tipo: s.T, Quien: a.Quien, Turno: v.Turno, Clave: ClaveVale(a.Quien, v.Pregunta),
		Vale: &Vale{Nodo: n, Pregunta: v.Pregunta, Fichas: v.Fichas}}, nil
}

// ClaveVale es la clave única de un vale: cada cuenta paga una sola vez cada pregunta.
func ClaveVale(cuenta common.Address, pregunta string) string {
	return fmt.Sprintf("vale|%s|%s", textoDir(cuenta), pregunta)
}

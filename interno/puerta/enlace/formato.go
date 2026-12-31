// Paquete enlace: lo que comparten la puerta, el ordenador que ayuda y quien pregunta. Formato de los
// mensajes HTTP, un cliente HTTP que nunca visita direcciones internas y la comprobación de una puerta.
package enlace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"colmena/interno/tipos"
)

// Límites comunes del protocolo.
const (
	MaxCuerpo     = 64 << 10         // cuerpo normal
	MaxSobre      = 3 << 20          // un recibo de 2 MB en base64 y su envoltorio, ya descomprimido
	MaxCola       = 8 << 20          // las cuentas de una época que hay que conservar: unas 100.000 cuentas que cobran
	EsperaSondeo  = 25 * time.Second // una puerta retiene el sondeo como mucho este tiempo
	GuardaTrozos  = 5 * time.Minute  // los trozos cifrados se borran a los 5 minutos
	MaxTrozos     = 8192             // trozos por respuesta
	MaxBytesFlujo = 1 << 20          // bytes cifrados por respuesta
	TTrozos       = "trozos"         // tipo de sobre con trozos de respuesta
)

// El cifrado no esconde el tamaño: sin relleno, los largos de cada trozo contarían los de cada palabra.
const (
	RellenoTrozo    = 64
	RellenoPregunta = 512
	MaxPregunta     = MaxCuerpo - RellenoPregunta // JSON de una conversación, ya con su relleno
)

// Rellenar añade espacios al final de un JSON hasta un múltiplo de n. Quien lo lee no nota nada. Devuelve
// siempre una copia.
func Rellenar(b []byte, n int) []byte {
	r := bytes.Repeat([]byte(" "), (len(b)+n-1)/n*n)
	copy(r, b)
	return r
}

// Fallo es la respuesta de error de cualquier servidor de la red.
type Fallo struct {
	Estado  int           `json:"-"`
	Codigo  string        `json:"error"`
	Detalle string        `json:"detalle"`
	Espera  time.Duration `json:"-"`               // cabecera Retry-After
	Tengo   int           `json:"tengo,omitempty"` // con «faltan»: cuántos trozos tiene la puerta
}

func (f *Fallo) Error() string {
	if f.Detalle != "" {
		return f.Detalle
	}
	if f.Codigo != "" {
		return "el servidor contestó «" + f.Codigo + "»"
	}
	return fmt.Sprintf("el servidor contestó con el código %d", f.Estado)
}

// ConSobre es el cuerpo de las peticiones que llevan un objeto firmado.
type ConSobre struct {
	Sobre tipos.Sobre `json:"sobre"`
}

// Rechazo cuenta por qué algunos puestos no dieron acuse. Es información, no una prueba.
type Rechazo struct {
	Puesto  int    `json:"puesto"` // 0..8
	Codigo  string `json:"error"`
	Detalle string `json:"detalle"`
}

// FinalCompleto es un objeto final que puede traer también el propio objeto. Hace falta cuando los puestos
// han cambiado de manos y ninguno de los que hay lo vio.
type FinalCompleto struct {
	tipos.Final
	Sobre *tipos.Sobre `json:"sobre,omitempty"`
}

// Ruta a la que se entrega. Si trae el objeto se dice en la dirección: solo entonces se admite un cuerpo grande.
func (f FinalCompleto) Ruta() string {
	if f.Sobre != nil {
		return "/v1/finales?con=objeto"
	}
	return "/v1/finales"
}

// TraeObjeto dice si una entrega avisa de que trae el objeto entero.
func TraeObjeto(u *url.URL) bool { return u.Query().Get("con") == "objeto" }

// ConCola lleva el final de las cuentas de una época pagada: lo que hay que guardar de ellas (libro.Cola).
type ConCola struct {
	Cola string `json:"cola"`
}

// Colas dice de qué épocas pagadas se tienen las cuentas.
type Colas struct {
	Epocas []uint32 `json:"epocas"`
}

// ColasDeTodos dice cuántos puestos contestan y cuántos tienen las cuentas de cada época pagada.
type ColasDeTodos struct {
	Puestos int            `json:"puestos"`
	Epocas  map[uint32]int `json:"epocas"`
}

// Piezas son objetos finales enteros, con sus acuses.
type Piezas struct {
	Piezas []FinalCompleto `json:"piezas"`
}

type RespuestaObjeto struct {
	ID       string        `json:"id"`
	Acuses   []tipos.Sobre `json:"acuses"`
	Rechazos []Rechazo     `json:"rechazos,omitempty"`
}

// Repaso es un recibo que toca repasar. Acuses son los de los puestos que lo ofrecen, uno de cada uno: con
// Acuses.Suma se comprueba que lo tienen de verdad varios puestos distintos.
type Repaso struct {
	Recibo  tipos.Sobre   `json:"recibo"`
	J       int           `json:"j"`
	A       int           `json:"a"`
	Acuses  []tipos.Sobre `json:"acuses"`
	Puestos int           `json:"puestos,omitempty"` // cuántos son
}

type RespuestaRepasos struct {
	Repasos []Repaso `json:"repasos"`
	// SinAlta: ese ordenador no está de alta en el turno en el que tendría que repasar. No se le encarga nada, y lo que haga no cuenta.
	SinAlta bool `json:"sin_alta,omitempty"`
}

// CuerpoSondeo: el equipo que contesta pide una pregunta. Puerta es el nombre con el que ha llegado a ella (el de
// su dirección, con puerto si lo lleva): otra puerta que copie el mensaje no puede usarlo.
type CuerpoSondeo struct {
	V       int    `json:"v"`
	Red     string `json:"red"`
	Puerta  string `json:"puerta"`
	Ms      int64  `json:"ms"`
	Libres  int    `json:"libres"`
	Pagadas int    `json:"pagadas,omitempty"` // con Libres a 0: está contestando, y le cabe una pagada para después
}

// PagadasSeguidas que se contestan antes que las demás. Después sale una sin pagar, para que nadie espere siempre.
const PagadasSeguidas = 3

// Pregunta cerrada, tal como viaja. Enc y Ct en base64url sin relleno.
type Pregunta struct {
	ID   string `json:"id"`
	Nodo string `json:"nodo,omitempty"`
	Enc  string `json:"enc"`
	Ct   string `json:"ct"`
	Paga *Paga  `json:"paga,omitempty"` // solo de quien pregunta a la puerta
}

type RespuestaSondeo struct {
	Pregunta *Pregunta `json:"pregunta"`
	Pagada   bool      `json:"pagada,omitempty"` // va antes que las que no pagan
}

type TrozoCifrado struct {
	Ct    string `json:"ct"`
	Fin   bool   `json:"fin"`
	Vacia bool   `json:"vacia,omitempty"` // con Fin: no se ha escrito nada, así que no hay nada que pagar
}

// CuerpoTrozos: trozos de una respuesta desde el número Desde. Una lista vacía significa «la tengo, sigo vivo».
type CuerpoTrozos struct {
	V      int            `json:"v"`
	Red    string         `json:"red"`
	ID     string         `json:"id"`
	Sal    string         `json:"sal"`
	Desde  int            `json:"desde"`
	Trozos []TrozoCifrado `json:"trozos"`
}

// RespuestaTrozos dice cuántos trozos seguidos tiene ya la puerta y cuántas conexiones los están leyendo.
type RespuestaTrozos struct {
	Tengo   int `json:"tengo"`
	Oyentes int `json:"oyentes"`
}

// Eventos del flujo SSE.
type EventoSal struct {
	Sal string `json:"sal"`
}
type EventoTrozo struct {
	N   int    `json:"n"`
	Ct  string `json:"ct"`
	Fin bool   `json:"fin"`
}
type EventoError struct {
	Codigo  string `json:"codigo"`
	Detalle string `json:"detalle,omitempty"`
}
type EventoEspera struct {
	Segundos int `json:"segundos"`
	Puesto   int `json:"puesto,omitempty"` // 1 = el siguiente
}

// Conversacion es lo que se cifra para el equipo que contesta.
type Conversacion struct {
	Mensajes  []MensajeClaro `json:"mensajes"`
	MaxFichas int            `json:"max_fichas"`
	TMil      int            `json:"t_mil"`
}
type MensajeClaro struct {
	Rol   string `json:"rol"`
	Texto string `json:"texto"`
}

// TrozoClaro es el contenido de cada trozo. El último lleva Fin y no lleva texto.
type TrozoClaro struct {
	T       string `json:"t,omitempty"`
	Fin     string `json:"fin,omitempty"` // eog, largo, bucle o error
	Modelo  string `json:"modelo,omitempty"`
	Fichas  int    `json:"fichas,omitempty"` // las escritas hasta aquí, también a mitad de respuesta
	Codigo  string `json:"codigo,omitempty"` // solo si Fin = error
	Detalle string `json:"detalle,omitempty"`
}

// EsID dice si un texto es un identificador de 32 bytes en hexadecimal y minúsculas.
func EsID(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// EsDir dice si un texto es una dirección en su forma canónica.
func EsDir(s string) bool {
	if len(s) != 42 || s[:2] != "0x" || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s[2:])
	return err == nil
}

// Orden devuelve las puertas en el orden que toca para una pregunta. Quien pregunta y quien contesta
// calculan el mismo, así se encuentran en la siguiente si una cae.
func Orden(id string, puertas []string) []string {
	r := append([]string(nil), puertas...)
	clave := func(u string) string {
		h := sha256.Sum256([]byte(id + "|" + strings.TrimRight(u, "/")))
		return string(h[:])
	}
	sort.SliceStable(r, func(i, j int) bool { return clave(r[i]) < clave(r[j]) })
	return r
}

// Paquete acciones: lo que deciden los nueve puestos fuera de los pagos de cada semana. Son cinco cosas y ninguna más: aprobar una
// vigencia (qué trabajos se hacen y con qué modelo), aprobar la nota de una semana (cuánto ha mejorado el modelo), aprobar una versión
// del programa, cambiar a quien ocupa un puesto y pagar algo del fondo común.
//
// Cada decisión es un fichero que se entiende leyéndolo. De él salen, siempre igual, la acción que admite el contrato Liquidador
// y lo que firma cada puesto. La sal es la huella del fichero: quien firma, firma también el motivo y la fecha.
package acciones

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"colmena/interno/cadena"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// Accion es el fichero de una decisión. Lleva una sola de las cinco cosas.
type Accion struct {
	V        int       `json:"v"`
	Red      string    `json:"red"` // contrato Liquidador, en minúsculas
	Vigencia *Vigencia `json:"vigencia,omitempty"`
	Puesto   *Puesto   `json:"puesto,omitempty"`
	Pago     *Pago     `json:"pago,omitempty"`
	Version  *Version  `json:"version,omitempty"`
	Nota     *Nota     `json:"nota,omitempty"`
	Motivo   string    `json:"motivo"`
	// TrasVeto confirma algo que ya se vetó: hacen falta 8 firmas y no se puede volver a vetar.
	TrasVeto bool      `json:"tras_veto,omitempty"`
	Caduca   time.Time `json:"caduca"` // hasta cuándo se puede anunciar
}

// Vigencia aprueba el fichero de una vigencia (interno/vigencias).
type Vigencia struct {
	Numero    int    `json:"numero"`
	Sha256    string `json:"sha256"`
	Direccion string `json:"direccion"` // dónde está publicado
}

// Puesto cambia a quien ocupa uno de los nueve. Quien entra tiene que haberlo aceptado antes.
type Puesto struct {
	Numero int    `json:"numero"` // de 1 a 9
	Sale   string `json:"sale"`
	Entra  string `json:"entra"`
}

// Pago envía monedas del fondo común.
type Pago struct {
	A       string `json:"a"`
	Monedas string `json:"monedas"` // «1200,5»
}

// Version aprueba una versión del programa (interno/versiones).
type Version struct {
	Numero    int    `json:"numero"`    // 1, 2, 3…: no es el que ve la gente, que está en la ficha
	Sha256    string `json:"sha256"`    // de su ficha, que lleva el de cada paquete
	Direccion string `json:"direccion"` // dónde está publicada la ficha: una pista, nada más
}

// Nota aprueba la de una semana (interno/notas): de qué carrera es y cuánto ha mejorado el modelo. De ahí sale cuánto se crea por enseñar.
type Nota struct {
	Semana    uint32 `json:"semana"`
	Sha256    string `json:"sha256"`
	Direccion string `json:"direccion"` // dónde está publicada
}

// Aspirante es de cuál es la nota (interno/aspirantes): lo dice el final de su dirección. Vacío si es de la IA de la red.
func (n Nota) Aspirante() string { return notas.AspiranteDe(n.Direccion) }

// Aprobada es lo mismo como lo entiende interno/versiones.
func (v Version) Aprobada() versiones.Aprobada {
	return versiones.Aprobada{N: v.Numero, Sha256: v.Sha256, Direccion: v.Direccion}
}

const maxMotivo = 300

var errOtraRed = errors.New("esa acción es de otra red")

// justa es la única forma de escribir una acción, sin espacios. De ella sale la sal.
func (a Accion) justa() []byte {
	var b bytes.Buffer
	c := json.NewEncoder(&b)
	c.SetEscapeHTML(false)
	if err := c.Encode(a); err != nil {
		return nil // una fecha imposible: no es la de ningún fichero
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// Fichero es el texto que se guarda y se enseña.
func (a Accion) Fichero() []byte {
	var b bytes.Buffer
	json.Indent(&b, a.justa(), "", " ")
	return append(b.Bytes(), '\n')
}

// Leer entiende el fichero de una acción. Dan igual los espacios, pero nada más: un campo repetido, de más o en otro sitio podría
// enseñar a quien lo lee una cosa y firmar otra.
func Leer(b []byte) (Accion, error) {
	var a Accion
	var junto bytes.Buffer
	if json.Unmarshal(b, &a) != nil || json.Compact(&junto, b) != nil || !bytes.Equal(junto.Bytes(), a.justa()) {
		return Accion{}, errors.New("la acción no está escrita en la forma acordada: hazla con «red silla accion redactar»")
	}
	return a, a.revisar()
}

// revisar mira lo que se puede saber sin salir del fichero.
func (a Accion) revisar() error {
	n := 0
	for _, hay := range []bool{a.Vigencia != nil, a.Puesto != nil, a.Pago != nil, a.Version != nil, a.Nota != nil} {
		if hay {
			n++
		}
	}
	u := a.Caduca.Unix()
	raro := func(r rune) bool { return !unicode.IsPrint(r) }
	switch {
	case a.V != 1 || !enlace.EsDir(a.Red):
		return errors.New("la acción no dice bien de qué red es")
	case n != 1:
		return errors.New("una acción hace una sola cosa: vigencia, puesto, pago, version o nota")
	case strings.TrimSpace(a.Motivo) == "" || strings.TrimSpace(a.Motivo) != a.Motivo || utf8.RuneCountInString(a.Motivo) > maxMotivo || strings.ContainsFunc(a.Motivo, raro):
		return fmt.Errorf("falta el motivo, o no cabe en una línea de %d letras", maxMotivo)
	case a.Caduca.Location() != time.UTC || a.Caduca.Nanosecond() != 0 || u <= 0 || u >= 1<<40:
		return errors.New("la fecha de «caduca» no está bien escrita")
	}
	switch {
	case a.Vigencia != nil && (a.Vigencia.Numero < 1 || !enlace.EsID(a.Vigencia.Sha256)):
		return errors.New("la acción no dice bien qué vigencia aprueba")
	case a.Puesto != nil && (a.Puesto.Numero < 1 || a.Puesto.Numero > tipos.NumPuestos || !esCuenta(a.Puesto.Sale) || !esCuenta(a.Puesto.Entra) || a.Puesto.Sale == a.Puesto.Entra):
		return errors.New("la acción no dice bien qué puesto cambia, quién sale y quién entra")
	case a.Pago != nil && (!esCuenta(a.Pago.A) || a.Pago.cantidad() == nil):
		return errors.New("la acción no dice bien a quién se paga y cuánto")
	case a.Version != nil && (a.Version.Numero < 1 || !enlace.EsID(a.Version.Sha256)):
		return errors.New("la acción no dice bien qué versión del programa aprueba")
	case a.Nota != nil && !enlace.EsID(a.Nota.Sha256):
		return errors.New("la acción no dice bien qué nota aprueba")
	}
	return nil
}

func esCuenta(s string) bool { return enlace.EsDir(s) && common.HexToAddress(s) != (common.Address{}) }

// cantidad en unidades mínimas, o nil si no está bien escrita. Solo hay una forma de escribir cada una.
func (p Pago) cantidad() *big.Int {
	ent, dec, _ := strings.Cut(p.Monedas, ",")
	if len(ent) > 10 || len(dec) > 18 {
		return nil
	}
	v, ok := new(big.Int).SetString(ent+dec+strings.Repeat("0", 18-len(dec)), 10)
	if !ok || v.Sign() <= 0 || cadena.Unidades(v, 18) != p.Monedas {
		return nil
	}
	return v
}

// ParaElContrato convierte la acción en la que admite el contrato Liquidador de esa red. id es como la llama el Fondo.
func (a Accion) ParaElContrato(red perfil.Red) (r cadena.Accion, id [32]byte, err error) {
	if err := a.revisar(); err != nil {
		return r, id, err
	}
	if !strings.EqualFold(a.Red, red.Contratos.Liquidador) {
		return r, id, errOtraRed
	}
	r = cadena.Accion{Valor: new(big.Int), Firme: a.TrasVeto, Caduca: a.Caduca.Unix(), Sal: sha256.Sum256(append([]byte("rv1/accion\n"), a.justa()...))}
	if r.Destino, r.Datos, err = a.llamada(red); err != nil {
		return r, id, err
	}
	id, err = cadena.IDDeAccion(r)
	return r, id, err
}

// llamada dice a qué contrato se llama y con qué datos.
func (a Accion) llamada(red perfil.Red) (destino common.Address, datos []byte, err error) {
	k := red.Contratos
	aprobar := func(que [32]byte, huella, direccion string) error {
		sha, _ := hex.DecodeString(huella)
		destino, datos = common.HexToAddress(k.Registro), cadena.DatosDeAprobar(que, [32]byte(sha), direccion)
		return publica(direccion, red.Perfil.Nombre == "local")
	}
	switch {
	case a.Vigencia != nil:
		err = aprobar(vigencias.Clave(a.Vigencia.Numero), a.Vigencia.Sha256, a.Vigencia.Direccion)
	case a.Version != nil:
		err = aprobar(versiones.Clave(a.Version.Numero), a.Version.Sha256, a.Version.Direccion)
	case a.Nota != nil:
		err = aprobar(notas.ClaveDe(a.Nota.Aspirante(), a.Nota.Semana), a.Nota.Sha256, a.Nota.Direccion)
	case a.Puesto != nil:
		destino, datos = common.HexToAddress(k.Liquidador), cadena.DatosDeNombrar(a.Puesto.Numero-1, common.HexToAddress(a.Puesto.Sale), common.HexToAddress(a.Puesto.Entra))
	default:
		for _, x := range []string{k.Liquidador, k.Moneda, k.Caja, k.Boveda, k.Fondo, k.Registro} {
			if strings.EqualFold(x, a.Pago.A) {
				return destino, nil, errors.New("esa cuenta es uno de los contratos de la red: lo que se le pague no se puede recuperar")
			}
		}
		destino, datos = common.HexToAddress(k.Moneda), cadena.DatosDePagar(common.HexToAddress(a.Pago.A), a.Pago.cantidad())
	}
	if err == nil && destino == (common.Address{}) {
		err = errors.New("esta red no tiene el contrato que hace falta para eso")
	}
	return destino, datos, err
}

// publica comprueba la dirección de un fichero que tiene que poder bajar cualquiera. local admite esta misma máquina.
func publica(s string, local bool) error {
	u, err := url.Parse(s)
	if err == nil && (len(s) > 300 || u.Host == "" || u.User != nil || u.Fragment != "" || u.String() != s) {
		err = errors.New("está mal escrita")
	}
	if err == nil && !local {
		err = enlace.ComprobarURL(u)
	}
	if err != nil {
		return fmt.Errorf("la dirección del fichero no se puede usar: %w", err)
	}
	return nil
}

// mismoTema dice si dos acciones distintas tratan de lo mismo: la misma vigencia, el mismo puesto o la misma cuenta que cobra. Es
// lo primero que lleva cada llamada.
func mismoTema(a, b cadena.Accion) bool {
	return a.Destino == b.Destino && len(a.Datos) >= 36 && len(b.Datos) >= 36 && bytes.Equal(a.Datos[:36], b.Datos[:36])
}

// --- Explicar ---

// Describir cuenta en una frase lo que hará una acción a partir de lo que va a recibir la cadena, sin fiarse de ningún fichero.
func Describir(red perfil.Red, a cadena.Accion) string {
	k := red.Contratos
	es := func(dir, contrato, metodo string) []any {
		if dir == "" || a.Destino != common.HexToAddress(dir) || a.Valor != nil && a.Valor.Sign() != 0 {
			return nil
		}
		if m, args, ok := cadena.LeerDatos(contrato, a.Datos); ok && m == metodo {
			return args
		}
		return nil
	}
	if x := es(k.Registro, "Registro", "aprobar"); x != nil {
		sha, donde := hex.EncodeToString(bytes32(x[1])), unaLinea(x[2].(string))
		aspirante := notas.AspiranteDe(donde)
		for n := 1; n <= 5000; n++ {
			switch x[0].([32]byte) {
			case vigencias.Clave(n):
				return fmt.Sprintf("Aprueba la vigencia %d: qué trabajos hace la red, con qué modelo y desde cuándo. Su fichero está en %s y su sha256 es %s.", n, donde, sha)
			case versiones.Clave(n):
				return fmt.Sprintf("Aprueba la versión nº %d del programa: se ofrecerá a todos los ordenadores, y nadie la instala sin pulsar. Su ficha está en %s y su sha256 es %s.", n, donde, sha)
			case notas.Clave(uint32(n - 1)):
				return fmt.Sprintf("Aprueba la nota de la semana %d: cuánto ha mejorado el modelo y en qué carrera se le enseñó. De ella sale cuánto se crea esa semana por enseñar. Está en %s y su sha256 es %s.", n-1, donde, sha)
			}
			if aspirante != "" && x[0].([32]byte) == notas.ClaveDe(aspirante, uint32(n-1)) {
				return fmt.Sprintf("Aprueba la nota de la semana %d de la aspirante %.12s…: cuánto ha mejorado y cuánto supera a la IA de la red. Está en %s y su sha256 es %s.", n-1, aspirante, donde, sha)
			}
		}
		return fmt.Sprintf("Aprueba en el Registro algo que este programa no conoce (%x). Su fichero está en %s y su sha256 es %s.", x[0], donde, sha)
	}
	if x := es(k.Liquidador, "Liquidador", "nombrar"); x != nil {
		return fmt.Sprintf("Cambia a quien ocupa el puesto %s: sale %s y entra %s.", new(big.Int).Add(x[0].(*big.Int), big.NewInt(1)), sobre.Dir(x[1].(common.Address)), sobre.Dir(x[2].(common.Address)))
	}
	if x := es(k.Moneda, "Moneda", "transfer"); x != nil {
		return fmt.Sprintf("Paga %s monedas del fondo común a %s.", cadena.Unidades(x[1].(*big.Int), 18), sobre.Dir(x[0].(common.Address)))
	}
	return fmt.Sprintf("Hace algo que este programa no entiende: llama a %s con %d bytes de datos.", sobre.Dir(a.Destino), len(a.Datos))
}

func bytes32(x any) []byte { b := x.([32]byte); return b[:] }

// unaLinea deja un texto ajeno en una línea sin nada raro: lo escribió otro y va a la pantalla.
func unaLinea(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
	if r := []rune(s); len(r) > maxMotivo {
		s = string(r[:maxMotivo]) + "…"
	}
	return s
}

// Dias escribe un plazo de la red: en una prueba, sus días duran menos.
func Dias(p perfil.Perfil, n int64) string {
	t := fmt.Sprintf("%d días", n)
	if n == 1 {
		t = "1 día"
	}
	if p.Dia != 86400 {
		t += fmt.Sprintf(" de la red (aquí, %s)", time.Duration(n*p.Dia)*time.Second)
	}
	return t
}

// Fecha escribe un momento para personas.
func Fecha(unix int64) string {
	return time.Unix(unix, 0).UTC().Format("02-01-2006 15:04:05") + " (UTC)"
}

// Explicar cuenta con palabras sencillas qué hará la acción, por qué, y qué tiene que pasar antes.
func (a Accion) Explicar(red perfil.Red) (string, error) {
	c, _, err := a.ParaElContrato(red)
	if err != nil {
		return "", err
	}
	firmas, parar := tipos.Quorum, fmt.Sprintf("En ese tiempo, y hasta que se haga, %d puestos pueden pararla.", tipos.Veto)
	que := Describir(red, c) + "\nMotivo: " + a.Motivo + "\n"
	if a.Puesto != nil {
		que += fmt.Sprintf("Entre un cambio de puesto y el siguiente pasan al menos %s: si hay varios anunciados, van uno detrás de otro.\n", Dias(red.Perfil, cadena.DiasAviso))
	}
	if a.TrasVeto {
		firmas, parar = tipos.SuperQuorum, "Confirma algo que ya se vetó: esta vez nadie la puede parar."
	}
	return que + fmt.Sprintf(`
Qué tiene que pasar:
  1. La firman %d de los nueve puestos y se anuncia antes del %s. Si no, caduca.
  2. Queda anunciada %s, a la vista de todos. %s
  3. Después la puede hacer cualquiera durante %s. Si nadie la hace, deja de valer.
`, firmas, Fecha(c.Caduca), Dias(red.Perfil, cadena.DiasAviso), parar, Dias(red.Perfil, cadena.DiasHacerla)), nil
}

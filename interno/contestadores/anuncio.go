// Paquete contestadores: quién contesta a personas. Puede hacerlo cualquiera: lo dice en un anuncio firmado, sin estar en red.json y sin
// pedir permiso a nadie.
//
//   - El anuncio lo firma la clave del propio equipo. Vale 24 h, se renueva solo y el más nuevo sustituye al anterior.
//   - Las puertas se copian los anuncios unas a otras. Una puede esconder uno, pero no inventarlo ni cambiarle la clave: quien pregunta
//     vuelve a comprobar la firma.
//   - El nombre lo elige quien se anuncia y no demuestra quién es. Lo que no se puede falsificar es su dirección (Quien).
package contestadores

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

const (
	Vale       = 24 * time.Hour
	Renovar    = 8 * time.Hour // dos intentos de sobra antes de que caduque
	MaxPuertas = 12            // las que puede decir un anuncio
	// MaxSuyas son las que puede decir que lleva él. Pocas: quien pregunta las evita, y con muchas quien contesta volvería a elegir por dónde se entra.
	MaxSuyas = 3

	maxAnuncio    = 2 << 10 // con doce puertas de nombre corriente sobra; más grande, unos cientos de falsos harían lenta la lista de todos
	maxNombre     = 80      // letras
	maxContacto   = 160
	adelanto      = 2 * time.Minute // lo que puede ir adelantado el reloj de quien anuncia
	sinDueno      = "0x0000000000000000000000000000000000000000"
	largoDeClaveX = 32
)

// Error distingue por su código por qué no vale un anuncio.
type Error struct {
	Codigo, Texto string
	Estado        int // código HTTP con el que se contesta
}

func (e *Error) Error() string { return e.Texto }

func no(estado int, codigo, formato string, a ...any) error {
	return &Error{Codigo: codigo, Texto: fmt.Sprintf(formato, a...), Estado: estado}
}

// Anuncio ya comprobado.
type Anuncio struct {
	perfil.Contestador
	Cuenta  string // la que avala al equipo con su firma; vacía = ninguna
	Puertas []string
	Suyas   []string // las que lleva él
	Ms      int64
	Sobre   tipos.Sobre
}

// Quien identifica a quien responde del equipo: la cuenta que lo avala o, si no dice ninguna, el propio equipo. Con la misma cuenta, uno
// puede tener varios.
func (a Anuncio) Quien() string {
	if a.Cuenta != "" {
		return a.Cuenta
	}
	return a.Nodo
}

// Vigente dice si a esa hora todavía vale.
func (a Anuncio) Vigente(ahora time.Time) bool {
	return ahora.Sub(time.UnixMilli(a.Ms)) < Vale
}

// Revisar comprueba un anuncio. Es lo que hacen igual las puertas y quien pregunta.
func Revisar(red perfil.Red, s tipos.Sobre, ahora time.Time) (Anuncio, error) {
	if len(s.C) > maxAnuncio {
		return Anuncio{}, no(http.StatusRequestEntityTooLarge, "tamano", "Ese anuncio es demasiado grande.")
	}
	var t tipos.Contestador
	a, err := sobre.AbrirEn(s, tipos.TContestador, &t)
	if err != nil {
		return Anuncio{}, no(http.StatusBadRequest, "mensaje", "El anuncio no se entiende o no está bien firmado.")
	}
	b, err := json.Marshal(t)
	switch {
	case err != nil || string(b) != string(a.Cuerpo) || t.V != 1:
		return Anuncio{}, no(http.StatusBadRequest, "forma", "El anuncio no está escrito en la forma acordada.")
	case t.Red != strings.ToLower(red.Contratos.Liquidador):
		return Anuncio{}, no(http.StatusConflict, "otra_red", "Ese anuncio es de otra red.")
	case t.Nodo != sobre.Dir(a.Quien):
		return Anuncio{}, no(http.StatusForbidden, "firma", "Ese anuncio no lo firma el equipo del que habla.")
	case time.UnixMilli(t.Ms).After(ahora.Add(adelanto)):
		return Anuncio{}, no(http.StatusConflict, "hora", "Ese anuncio lleva una hora que todavía no ha llegado.")
	case ahora.Sub(time.UnixMilli(t.Ms)) >= Vale:
		return Anuncio{}, no(http.StatusConflict, "caducado", "Ese anuncio ha caducado: valen un día.")
	}
	if err := Datos(t.Responsable, t.Contacto, t.Pais); err != nil {
		return Anuncio{}, no(http.StatusUnprocessableEntity, "datos", "%s", err)
	}
	x, err := sobre.B64.DecodeString(t.ClaveX)
	if err != nil || len(x) != largoDeClaveX || !sirve(x) {
		return Anuncio{}, no(http.StatusUnprocessableEntity, "clave_x", "La clave con la que se cierran las preguntas no es válida.")
	}
	if t.Cuenta != "" || t.FirmaCuenta != "" {
		q, err := sobre.QuienFirmoTexto(sobre.TextoCuenta(a.Quien), t.FirmaCuenta)
		if err != nil || sobre.Dir(q) != t.Cuenta || t.Cuenta == sinDueno {
			return Anuncio{}, no(http.StatusForbidden, "cuenta", "La cuenta que dice ese anuncio no ha firmado por ese equipo.")
		}
	}
	if len(red.CuentasAdmitidas) > 0 && !red.Admite(t.Cuenta) {
		return Anuncio{}, no(http.StatusForbidden, "cerrada", "Esta es una prueba cerrada: solo contestan las cuentas de su lista.")
	}
	if len(t.Puertas) > MaxPuertas || len(t.Suyas) > MaxSuyas {
		return Anuncio{}, no(http.StatusUnprocessableEntity, "puertas", "Ese anuncio dice demasiadas puertas.")
	}
	local := red.Perfil.Nombre == "local"
	for _, us := range [][]string{t.Puertas, t.Suyas} {
		for i, u := range us {
			if l, err := enlace.LimpiarPuerta(u, local); err != nil || l != u || contiene(us[:i], u) {
				return Anuncio{}, no(http.StatusUnprocessableEntity, "puertas", "Ese anuncio dice una puerta que no se puede visitar.")
			}
		}
	}
	return Anuncio{Contestador: perfil.Contestador{Nodo: t.Nodo, ClaveX: t.ClaveX, Responsable: t.Responsable, Contacto: t.Contacto, Pais: t.Pais},
		Cuenta: t.Cuenta, Puertas: t.Puertas, Suyas: t.Suyas, Ms: t.Ms, Sobre: s}, nil
}

func contiene(l []string, x string) bool {
	for _, y := range l {
		if x == y {
			return true
		}
	}
	return false
}

// sirve descarta las pocas claves con las que el cifrado no protegería nada: con ellas, el secreto común lo sabe cualquiera.
func sirve(pub []byte) bool {
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return false
	}
	k, err := ecdh.X25519().NewPrivateKey([]byte(strings.Repeat("\x55", largoDeClaveX)))
	if err != nil {
		return false
	}
	_, err = k.ECDH(p) // falla si el resultado es cero
	return err == nil
}

// Firmar escribe el anuncio de un equipo. Con cuenta hace falta su firma (cartera.FirmarCuenta). Si no caben todas sus puertas, dice las que caben.
func Firmar(k *ecdsa.PrivateKey, red perfil.Red, c tipos.Contestador, ahora time.Time) (tipos.Sobre, error) {
	c.V, c.Red, c.Nodo, c.Ms = 1, strings.ToLower(red.Contratos.Liquidador), sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)), ahora.UnixMilli()
	s, err := sobre.Cerrar(k, tipos.TContestador, c)
	for err == nil && len(s.C) > maxAnuncio && len(c.Puertas) > 0 {
		c.Puertas = c.Puertas[:len(c.Puertas)-1]
		s, err = sobre.Cerrar(k, tipos.TContestador, c)
	}
	if err == nil {
		_, err = Revisar(red, s, ahora)
	}
	return s, err
}

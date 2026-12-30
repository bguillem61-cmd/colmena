package cartera

// Lo que firma una cartera: el alta de su ordenador y los envíos de monedas.

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// MaxValidez es lo que dura como mucho la firma de un envío. Si nadie la entrega, caduca sola.
const MaxValidez = 15 * time.Minute

// antes: segundos que se adelanta el principio de una firma. Quien la entrega puede estar leyendo la cadena en un sitio que va algo por
// detrás, y para él una firma que empieza ahora «todavía no vale».
const antes = 60

// FirmarCuenta es la firma con la que una cuenta de cobro acepta a un nodo.
func FirmarCuenta(cuenta *ecdsa.PrivateKey, nodo common.Address) (string, error) {
	if cuenta == nil {
		return "", errors.New("falta la clave de la cuenta")
	}
	return sobre.FirmarTexto(cuenta, sobre.TextoCuenta(nodo))
}

// Alta prepara y firma el mensaje de alta de este ordenador. Rellena la cuenta, su firma y, si falta,
// la clave X25519; el resto de campos (red, huecos, motor, desde…) los pone quien llama.
func (c *Cartera) Alta(n tipos.Nodo) (tipos.Sobre, error) {
	f, err := FirmarCuenta(c.cuenta, c.Nodo())
	if err != nil {
		return tipos.Sobre{}, err
	}
	n.V, n.Cuenta, n.FirmaCuenta = 1, sobre.Dir(c.Cuenta()), f
	n.Red = strings.ToLower(n.Red)
	if n.ClaveX == "" {
		x, err := c.ClaveX()
		if err != nil {
			return tipos.Sobre{}, err
		}
		n.ClaveX = sobre.B64.EncodeToString(x.PublicKey().Bytes())
	}
	return sobre.Cerrar(c.nodo, tipos.TNodo, n)
}

// RevisarAlta comprueba las dos firmas de un alta: la del nodo y la de la cuenta donde cobra.
func RevisarAlta(s tipos.Sobre) (tipos.Nodo, sobre.Abierto, error) {
	var n tipos.Nodo
	a, err := sobre.AbrirEn(s, tipos.TNodo, &n)
	if err != nil {
		return n, a, err
	}
	q, err := sobre.QuienFirmoTexto(sobre.TextoCuenta(a.Quien), n.FirmaCuenta)
	if err != nil {
		return n, a, fmt.Errorf("la firma de la cuenta no es válida: %w", err)
	}
	if sobre.Dir(q) != n.Cuenta {
		return n, a, errors.New("la cuenta de cobro no ha aceptado a este nodo")
	}
	return n, a, nil
}

// Envio es una orden de envío ya firmada. Quien la recibe puede entregarla y pagar la comisión, pero
// no puede cambiar ni el destino ni la cantidad.
type Envio struct {
	cadena.Autorizacion
	Red   common.Address // contrato Liquidador: dice de qué red es
	Firma []byte
}

type envioJSON struct {
	V      int    `json:"v"`
	Red    string `json:"red"`
	De     string `json:"de"`
	A      string `json:"a"`
	Valor  string `json:"valor"` // unidades mínimas, en decimal
	Desde  int64  `json:"desde"`
	Hasta  int64  `json:"hasta"`
	Numero string `json:"numero"`
	Firma  string `json:"firma"`
}

func (e Envio) MarshalJSON() ([]byte, error) {
	if e.Valor == nil {
		return nil, errors.New("envío sin cantidad")
	}
	return json.Marshal(envioJSON{1, sobre.Dir(e.Red), sobre.Dir(e.De), sobre.Dir(e.A), e.Valor.String(), e.Desde, e.Hasta,
		"0x" + hex.EncodeToString(e.Numero[:]), "0x" + hex.EncodeToString(e.Firma)})
}

func (e *Envio) UnmarshalJSON(b []byte) error {
	var j envioJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	v, ok := new(big.Int).SetString(j.Valor, 10)
	num, err1 := hex.DecodeString(strings.TrimPrefix(j.Numero, "0x"))
	f, err2 := hex.DecodeString(strings.TrimPrefix(j.Firma, "0x"))
	if j.V != 1 || !ok || v.Sign() < 0 || v.BitLen() > 256 || err1 != nil || len(num) != 32 || err2 != nil || len(f) != 65 ||
		!common.IsHexAddress(j.De) || !common.IsHexAddress(j.A) || !common.IsHexAddress(j.Red) {
		return errors.New("envío mal escrito")
	}
	*e = Envio{cadena.Autorizacion{De: common.HexToAddress(j.De), A: common.HexToAddress(j.A), Valor: v, Desde: j.Desde, Hasta: j.Hasta,
		Numero: [32]byte(num)}, common.HexToAddress(j.Red), f}
	return nil
}

// Moneda dice con qué contrato y nombre se firma un envío.
type Moneda struct {
	CadenaID   int64
	Liquidador common.Address
	Contrato   common.Address
	Nombre     string
}

// Autorizar firma un envío de v unidades a la cuenta a. ahora es la hora de la cadena (Ahora de
// cadena.Lector) y dura, como mucho MaxValidez. Recargar el uso de la IA es enviar a la Caja.
func Autorizar(cuenta *ecdsa.PrivateKey, m Moneda, a common.Address, v *big.Int, ahora int64, dura time.Duration) (Envio, error) {
	switch {
	case cuenta == nil:
		return Envio{}, errors.New("falta la clave de la cuenta")
	case v == nil || v.Sign() <= 0:
		return Envio{}, errors.New("la cantidad debe ser mayor que cero")
	case a == common.Address{}:
		return Envio{}, errors.New("falta la dirección de destino")
	case dura <= 0 || dura > MaxValidez:
		return Envio{}, fmt.Errorf("la firma de un envío puede valer como mucho %d minutos", int(MaxValidez.Minutes()))
	case m.CadenaID <= 0 || m.Contrato == common.Address{} || m.Nombre == "":
		return Envio{}, errors.New("falta saber de qué moneda es el envío")
	}
	// El contrato exige que la hora sea mayor que «desde» y menor que «hasta».
	e := Envio{cadena.Autorizacion{De: crypto.PubkeyToAddress(cuenta.PublicKey), A: a, Valor: new(big.Int).Set(v), Desde: ahora - antes,
		Hasta: ahora - antes + int64(dura/time.Second)}, m.Liquidador, nil}
	if e.De == e.A {
		return Envio{}, errors.New("el destino es la misma cuenta")
	}
	if _, err := rand.Read(e.Numero[:]); err != nil {
		return Envio{}, err
	}
	r, err := cadena.ResumenDeAutorizacion(m.CadenaID, m.Contrato, m.Nombre, e.Autorizacion)
	if err != nil {
		return Envio{}, err
	}
	if e.Firma, err = cadena.FirmarResumen(cuenta, r); err != nil {
		return Envio{}, err
	}
	return e, nil
}

// Revisar comprueba que el envío es de esta moneda y que lo ha firmado su dueño, sin preguntar a nadie.
func (e Envio) Revisar(m Moneda) error {
	if e.Red != m.Liquidador {
		return errors.New("ese envío es de otra red")
	}
	if e.Hasta-e.Desde > int64(MaxValidez/time.Second) {
		return errors.New("ese envío vale durante demasiado tiempo")
	}
	r, err := cadena.ResumenDeAutorizacion(m.CadenaID, m.Contrato, m.Nombre, e.Autorizacion)
	if err != nil {
		return err
	}
	if q, err := cadena.QuienFirmo(r, e.Firma); err != nil || q != e.De {
		return errors.New("el envío no está firmado por el dueño de las monedas")
	}
	return nil
}

// Entregar manda el envío a la cadena. Paga la comisión la cartera de c.
func (e Envio) Entregar(ctx context.Context, c cadena.Escritor) (string, error) {
	return c.TransferirConFirma(ctx, e.De, e.A, e.Valor, e.Desde, e.Hasta, e.Numero, e.Firma)
}

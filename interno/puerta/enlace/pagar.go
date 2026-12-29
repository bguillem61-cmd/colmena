package enlace

import (
	"strings"

	"colmena/interno/tipos"
)

// Paga acompaña a una pregunta de quien quiere ir antes en la cola: una cuenta acepta pagar con sus
// monedas las fichas de esa respuesta. Firma es personal_sign de TextoPaga.
type Paga struct {
	Cuenta string `json:"cuenta"`
	Firma  string `json:"firma"`
}

// TextoPaga es lo que firma la cuenta. Lleva la red, la pregunta y quién la contesta: no vale para otra.
func TextoPaga(red, id, nodo string) string {
	return tipos.VersionProtocolo + "paga\n" + strings.ToLower(red) + "\n" + strings.ToLower(id) + "\n" + strings.ToLower(nodo)
}

// Códigos con los que una puerta no deja pagar una pregunta (estado 402). Sin pagar se puede hacer igual.
const (
	SinCredito = "sin_credito"
	FirmaPaga  = "firma_paga"
	Debe       = "debe" // falta el vale de otra respuesta, o hay demasiadas sin terminar
)

// Recarga es un envío firmado hacia la Caja de la red, para gastar monedas en la IA. La puerta pone el
// destino y paga la comisión; no puede cambiar la cantidad ni quedarse con nada.
type Recarga struct {
	De     string `json:"de"`
	Valor  string `json:"valor"` // unidades mínimas, en decimal
	Desde  int64  `json:"desde"`
	Hasta  int64  `json:"hasta"`
	Numero string `json:"numero"` // 32 bytes en hexadecimal con 0x
	Firma  string `json:"firma"`
}

// RespuestaRecarga: Tx vacía significa que esa recarga ya estaba hecha. SinConfirmar, que se ha enviado
// pero todavía no consta; repetir la misma petición no hace daño y dice cómo ha acabado.
type RespuestaRecarga struct {
	Tx           string `json:"tx"`
	SinConfirmar bool   `json:"sin_confirmar,omitempty"`
}

// CreditoVisto es lo que un puesto reconoce a una cuenta.
type CreditoVisto struct {
	Credito *string `json:"credito"` // nil = ahora no lo sabe
}

// ValeVisto dice lo que un puesto sabe del vale de una pregunta.
type ValeVisto struct {
	ID    string `json:"id"`
	Final bool   `json:"final"`
}

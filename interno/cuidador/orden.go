// Paquete cuidador: mantiene un servidor sin entrar en él. Cada pocos minutos lee una orden pública
// firmada, comprueba firmas, número y caducidad, y pone la versión indicada. Si la versión nueva no
// arranca bien, vuelve sola a la anterior.
package cuidador

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Fichero descargable fijado por su resumen.
type Fichero struct {
	URL    string `json:"url"`
	Sha256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Orden para los servidores del proyecto. No sirve para los ordenadores de voluntarios.
type Orden struct {
	V         int                  `json:"v"`
	Num       int64                `json:"num"` // solo puede subir
	Caduca    int64                `json:"caduca"`
	Programa  Fichero              `json:"programa"` // red para linux-amd64
	Red       Fichero              `json:"red"`      // red.json; vacío mientras no hay contratos
	Extras    map[string]Fichero   `json:"extras,omitempty"`
	Args      map[string][]string  `json:"args,omitempty"` // opciones por servidor
	Solo      []string             `json:"solo,omitempty"` // si no está vacío, solo la aplican estos servidores
	Simulacro map[string]Simulacro `json:"simulacro,omitempty"`
	// Decisiones es lo que pueden firmar los puestos de los servidores (interno/acciones). El cuidador no lo mira: lo deja en
	// FicheroDecisiones tal como viene.
	Decisiones json.RawMessage `json:"decisiones,omitempty"`
}

// Simulacro provoca una avería real y reversible para demostrar que la red la aguanta.
type Simulacro struct {
	Tipo     string `json:"tipo"` // parar o cualquiera de interno/simulacro
	Desde    int64  `json:"desde"`
	Segundos int64  `json:"segundos"`
}

type Firma struct {
	K string `json:"k"`
	F string `json:"f"`
}

type OrdenFirmada struct {
	Cuerpo string  `json:"cuerpo"` // base64url de los bytes exactos
	Firmas []Firma `json:"firmas"`
}

// Llaves de quien publica versiones. Hasta SoloHasta basta con una; después hacen falta dos.
type Llaves struct {
	Publicas  map[string]string `json:"publicas"` // nombre → ed25519 en hex
	SoloHasta int64             `json:"solo_hasta"`
}

const contexto = "rv1/orden\n"

func mensaje(b []byte) []byte {
	h := sha256.Sum256(b)
	return []byte(contexto + hex.EncodeToString(h[:]))
}

func Firmar(nombre string, k ed25519.PrivateKey, o OrdenFirmada, cuerpo []byte) OrdenFirmada {
	o.Cuerpo = base64.RawURLEncoding.EncodeToString(cuerpo)
	o.Firmas = append(o.Firmas, Firma{nombre, hex.EncodeToString(ed25519.Sign(k, mensaje(cuerpo)))})
	return o
}

// Comprobar valida firmas, caducidad y que el número no baje.
func Comprobar(b []byte, ll Llaves, ultimo int64, ahora time.Time) (Orden, error) {
	var of OrdenFirmada
	if err := json.Unmarshal(b, &of); err != nil {
		return Orden{}, errors.New("orden ilegible")
	}
	cuerpo, err := base64.RawURLEncoding.DecodeString(of.Cuerpo)
	if err != nil {
		return Orden{}, errors.New("orden mal codificada")
	}
	buenas := map[string]bool{}
	for _, f := range of.Firmas {
		p, ok := ll.Publicas[f.K]
		if !ok {
			continue
		}
		pub, e1 := hex.DecodeString(p)
		sig, e2 := hex.DecodeString(f.F)
		if e1 == nil && e2 == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, mensaje(cuerpo), sig) {
			buenas[p] = true // por clave, no por nombre: la misma clave con dos nombres cuenta una vez
		}
	}
	hacen := 2
	if ahora.Unix() <= ll.SoloHasta {
		hacen = 1
	}
	if len(buenas) < hacen {
		return Orden{}, fmt.Errorf("orden con %d firmas buenas; hacen falta %d", len(buenas), hacen)
	}
	var o Orden
	if err := json.Unmarshal(cuerpo, &o); err != nil || o.V != 1 {
		return Orden{}, errors.New("contenido de la orden no válido")
	}
	if o.Caduca <= ahora.Unix() {
		return Orden{}, errors.New("orden caducada")
	}
	if o.Num < ultimo {
		return Orden{}, fmt.Errorf("orden antigua: %d es menor que %d", o.Num, ultimo)
	}
	return o, nil
}

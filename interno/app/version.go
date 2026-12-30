package app

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"colmena/interno/versiones"
)

// Avisos de versión nueva que firma quien hace el programa. Reglas: dos firmas buenas de tres claves distintas que viajan dentro del
// programa, la versión solo puede subir, el aviso caduca, cada fichero lleva su resumen SHA-256 y nunca se instala nada sin que la persona
// pulse el botón. El otro camino, las que aprueban los nueve puestos, no necesita estas claves (interno/versiones).

// ClavesVersion son las tres claves públicas ed25519 (hexadecimal, separadas por comas) y
// FuentesVersion las direcciones del aviso firmado. Las pone el constructor de paquetes a partir de
// herramientas/versiones.json. Vacías = este programa solo hace caso a los nueve puestos.
var (
	ClavesVersion  = ""
	FuentesVersion = ""
)

const (
	contextoVersion = "rv1/version\n" // para que una firma de otra cosa no valga aquí
	firmasVersion   = 2
)

// Firmado: el mismo envoltorio que las órdenes de los servidores.
type Firmado struct {
	Cuerpo string         `json:"cuerpo"` // base64url de los bytes exactos
	Firmas []FirmaVersion `json:"firmas"`
}

type FirmaVersion struct {
	K string `json:"k"` // nombre de la clave, solo para personas
	F string `json:"f"` // hexadecimal
}

func mensajeVersion(b []byte) []byte {
	h := sha256.Sum256(b)
	return []byte(contextoVersion + hex.EncodeToString(h[:]))
}

// FirmarVersion añade una firma. Lo usa herramientas/firmar, nunca el programa de los voluntarios.
func FirmarVersion(f Firmado, nombre string, k ed25519.PrivateKey, cuerpo []byte) Firmado {
	f.Cuerpo = base64.RawURLEncoding.EncodeToString(cuerpo)
	f.Firmas = append(f.Firmas, FirmaVersion{nombre, hex.EncodeToString(ed25519.Sign(k, mensajeVersion(cuerpo)))})
	return f
}

// LeerClaves interpreta las tres claves públicas. Deben ser tres y distintas.
func LeerClaves(s string) ([]ed25519.PublicKey, error) {
	var r []ed25519.PublicKey
	vistas := map[string]bool{}
	for _, h := range strings.Split(s, ",") {
		b, err := hex.DecodeString(strings.TrimSpace(h))
		if err != nil || len(b) != ed25519.PublicKeySize || vistas[string(b)] {
			return nil, errors.New("clave de versiones no válida o repetida")
		}
		vistas[string(b)] = true
		r = append(r, b)
	}
	if len(r) != 3 {
		return nil, errors.New("deben ser tres claves de versiones")
	}
	return r, nil
}

// ComprobarVersion valida un aviso firmado. vista es la versión más alta ofrecida hasta hoy.
func ComprobarVersion(b []byte, claves []ed25519.PublicKey, vista string, ahora time.Time) (versiones.Ficha, error) {
	var nada versiones.Ficha
	var f Firmado
	if err := json.Unmarshal(b, &f); err != nil {
		return nada, errors.New("el aviso de versión no se entiende")
	}
	cuerpo, err := base64.RawURLEncoding.Strict().DecodeString(f.Cuerpo)
	if err != nil {
		return nada, errors.New("el aviso de versión está mal codificado")
	}
	buenas := map[int]bool{} // por clave: la misma clave dos veces cuenta una
	for _, x := range f.Firmas {
		s, err := hex.DecodeString(x.F)
		if err != nil || len(s) != ed25519.SignatureSize {
			continue
		}
		for i, k := range claves {
			if ed25519.Verify(k, mensajeVersion(cuerpo), s) {
				buenas[i] = true
			}
		}
	}
	if len(buenas) < firmasVersion {
		return nada, fmt.Errorf("el aviso de versión tiene %d firmas buenas y hacen falta %d", len(buenas), firmasVersion)
	}
	var v versiones.Ficha
	if err := json.Unmarshal(cuerpo, &v); err != nil {
		return nada, errors.New("el aviso de versión tiene un contenido que no se entiende")
	}
	if err := v.Comprobar(); err != nil {
		return nada, err
	}
	if v.Caduca <= ahora.Unix() {
		return nada, errors.New("el aviso de versión ha caducado")
	}
	if vista != "" {
		if c, err := versiones.Comparar(v.Version, vista); err != nil || c < 0 {
			return nada, fmt.Errorf("el aviso ofrece la versión %s, más vieja que la %s ya vista", v.Version, vista)
		}
	}
	return v, nil
}

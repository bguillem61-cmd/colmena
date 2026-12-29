package app

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Avisos de versión nueva. Reglas: dos firmas buenas de tres claves distintas que viajan dentro del
// programa, la versión solo puede subir, el aviso caduca, cada fichero lleva su resumen SHA-256 y
// nunca se instala nada sin que la persona pulse el botón.

// ClavesVersion son las tres claves públicas ed25519 (hexadecimal, separadas por comas) y
// FuentesVersion las direcciones del aviso firmado. Las pone el constructor de paquetes a partir de
// herramientas/versiones.json. Vacías = este programa no busca versiones nuevas.
var (
	ClavesVersion  = ""
	FuentesVersion = ""
)

const (
	contextoVersion = "rv1/version\n" // para que una firma de otra cosa no valga aquí
	firmasVersion   = 2
	maxFichero      = 600 << 20
)

type VersionNueva struct {
	V        int              `json:"v"`
	Version  string           `json:"version"` // 1.2.3
	Caduca   int64            `json:"caduca"`  // segundos unix
	Notas    string           `json:"notas"`
	Minima   string           `json:"minima,omitempty"` // las versiones anteriores a esta ya no pueden trabajar
	Ficheros []FicheroVersion `json:"ficheros"`
}

type FicheroVersion struct {
	Sistema string   `json:"sistema"` // windows-amd64, linux-amd64, linux-arm64, darwin-arm64
	Clase   string   `json:"clase"`   // instalador, zip, deb, tgz, app
	Nombre  string   `json:"nombre"`
	Bytes   int64    `json:"bytes"`
	Sha256  string   `json:"sha256"`
	Fuentes []string `json:"fuentes"`
}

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

var (
	reVersion = regexp.MustCompile(`^v?(\d{1,5})\.(\d{1,5})\.(\d{1,5})(?:-([0-9A-Za-z.-]{1,40}))?$`)
	reNombre  = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,99}$`)
	reSha     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// CompararVersiones devuelve -1, 0 o 1. Una versión con sufijo (-prueba) va antes que la misma sin él.
func CompararVersiones(a, b string) (int, error) {
	x, y := reVersion.FindStringSubmatch(a), reVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return 0, fmt.Errorf("versión no válida: %q o %q", a, b)
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			if m < n {
				return -1, nil
			}
			return 1, nil
		}
	}
	switch {
	case x[4] == y[4]:
		return 0, nil
	case x[4] == "":
		return 1, nil
	case y[4] == "":
		return -1, nil
	}
	return strings.Compare(x[4], y[4]), nil
}

// ComprobarVersion valida un aviso firmado. vista es la versión más alta ofrecida hasta hoy.
func ComprobarVersion(b []byte, claves []ed25519.PublicKey, vista string, ahora time.Time) (VersionNueva, error) {
	var nada VersionNueva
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
	var v VersionNueva
	if err := json.Unmarshal(cuerpo, &v); err != nil || v.V != 1 {
		return nada, errors.New("el aviso de versión tiene un contenido que no se entiende")
	}
	if !reVersion.MatchString(v.Version) || v.Minima != "" && !reVersion.MatchString(v.Minima) {
		return nada, errors.New("el aviso de versión no trae un número de versión válido")
	}
	if v.Caduca <= ahora.Unix() {
		return nada, errors.New("el aviso de versión ha caducado")
	}
	if vista != "" {
		if c, err := CompararVersiones(v.Version, vista); err != nil || c < 0 {
			return nada, fmt.Errorf("el aviso ofrece la versión %s, más vieja que la %s ya vista", v.Version, vista)
		}
	}
	for _, x := range v.Ficheros {
		if !reNombre.MatchString(x.Nombre) || !reSha.MatchString(x.Sha256) || x.Bytes <= 0 || x.Bytes > maxFichero || len(x.Fuentes) == 0 {
			return nada, fmt.Errorf("el aviso de versión trae un fichero mal descrito: %q", x.Nombre)
		}
		for _, u := range x.Fuentes {
			if p, err := url.Parse(u); err != nil || p.Host == "" || p.Scheme != "https" && p.Hostname() != "127.0.0.1" {
				return nada, fmt.Errorf("el aviso de versión trae una dirección no válida: %q", u)
			}
		}
	}
	return v, nil
}

// Para elige el fichero de este sistema y de esta forma de instalación.
func (v VersionNueva) Para(sistema, clase string) (FicheroVersion, bool) {
	for _, f := range v.Ficheros {
		if f.Sistema == sistema && f.Clase == clase {
			return f, true
		}
	}
	return FicheroVersion{}, false
}

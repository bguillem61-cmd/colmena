// Paquete versiones: qué versiones del programa hay y quién responde de cada una.
//
// Cada versión se cuenta en un fichero público, su ficha: el número, qué cambia y la huella de cada paquete. Hay dos formas de darla por
// buena, y ninguna necesita a la otra:
//
//   - la firman dos de las tres claves que lleva dentro el programa (interno/app/version.go);
//   - la aprueban seis de los nueve puestos en el contrato Registro, con 7 DIA de aviso y veto de tres, como una vigencia.
//
// Con la segunda la red puede seguir publicando aunque falte quien la empezó. Manda siempre el sha256: da igual de dónde se baje cada
// cosa. Nada se instala sin que lo pida una persona, y el programa le dice quién responde de lo que va a instalar.
package versiones

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Quién responde de una versión.
const (
	Puestos = "puestos" // los nueve puestos, en el contrato Registro
	Claves  = "claves"  // dos de las tres claves que lleva dentro el programa
)

// Codigo es el sistema y la clase del código fuente con el que se ha hecho una versión, que va en la ficha como un paquete más. Sin él
// nadie podría comprobarla ni hacer la siguiente.
const Codigo = "codigo"

// Topes de una ficha. Cada puerta guarda todos los paquetes de la última: no pueden llenarle el disco.
const (
	maxFicha    = 256 << 10
	maxFicheros = 32
	maxFichero  = 600 << 20
	maxTotal    = 1 << 30
	maxNotas    = 1000
)

// Ficha de una versión del programa.
type Ficha struct {
	V        int       `json:"v"`
	Version  string    `json:"version"` // 1.2.3
	Caduca   int64     `json:"caduca"`  // segundos unix. Solo cuenta si la firman las claves: lo que aprueban los puestos no caduca
	Notas    string    `json:"notas"`
	Minima   string    `json:"minima,omitempty"` // las versiones anteriores a esta ya no pueden trabajar
	Ficheros []Fichero `json:"ficheros"`
}

// Fichero es el paquete para un sistema y una forma de instalarlo.
type Fichero struct {
	Sistema string   `json:"sistema"` // windows-amd64, linux-amd64, linux-arm64, darwin-arm64 o codigo
	Clase   string   `json:"clase"`   // instalador, zip, deb, tgz, app o codigo
	Nombre  string   `json:"nombre"`
	Bytes   int64    `json:"bytes"`
	Sha256  string   `json:"sha256"`
	Fuentes []string `json:"fuentes"` // de dónde se puede bajar. Son pistas: también lo da cualquier puerta, por su sha256
}

var (
	reVersion = regexp.MustCompile(`^v?(\d{1,5})\.(\d{1,5})\.(\d{1,5})(?:-([0-9A-Za-z.-]{1,40}))?$`)
	reSistema = regexp.MustCompile(`^([a-z0-9]{1,20})-([a-z0-9]{1,20})$`)
	reClase   = regexp.MustCompile(`^[a-z0-9]{1,20}$`)
	reSha     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Cómo se escriben en el nombre de un paquete un sistema, un procesador y una clase. Lo que no esté aquí se escribe igual: así un programa
// viejo sigue entendiendo la ficha de uno nuevo que traiga otro sistema.
var (
	enElNombre = map[string]string{"darwin": "mac", "amd64": "x64"}
	acaba      = map[string]string{"instalador": "exe", "zip": "zip", "deb": "deb", "tgz": "tar.gz", "app": "zip"}
)

// Rotulo es el único nombre que puede llevar un paquete. Cada ordenador elige el suyo por el sistema y la clase, y quien firma lee nombres
// y compara por el nombre: si pudieran no casar, seis puestos aprobarían para Linux algo que creían de Windows y que nadie ha mirado.
// Vacío si ese sistema o esa clase no se escriben así.
func Rotulo(version, sistema, clase string) string {
	version = "red-" + strings.TrimPrefix(version, "v") + "-"
	if sistema == Codigo && clase == Codigo {
		return version + "codigo.tar.gz"
	}
	m := reSistema.FindStringSubmatch(sistema)
	if m == nil || clase == Codigo || !reClase.MatchString(clase) {
		return ""
	}
	for i, x := range m {
		if x == "mac" || x == "x64" { // solo hay una forma de decir cada uno
			return ""
		}
		if y := enElNombre[x]; y != "" {
			m[i] = y
		}
	}
	ext := acaba[clase]
	if ext == "" {
		ext = clase
	}
	return version + m[1] + "-" + m[2] + "." + ext
}

// Escrita es la única forma de escribir una ficha, salvo los espacios. Son los bytes que se publican y se aprueban.
func (f Ficha) Escrita() []byte {
	var b bytes.Buffer
	c := json.NewEncoder(&b)
	c.SetEscapeHTML(false)
	c.SetIndent("", "  ")
	if err := c.Encode(f); err != nil {
		panic(err) // solo lleva textos y números
	}
	return b.Bytes()
}

// Leer entiende la ficha que aprueban los puestos. Dan igual los espacios y nada más: un campo repetido o de más podría enseñar una cosa a
// quien la firma y otra a quien la instala.
func Leer(b []byte) (Ficha, error) {
	var f Ficha
	var junta, justa bytes.Buffer
	if len(b) > maxFicha || json.Unmarshal(b, &f) != nil || json.Compact(&junta, b) != nil || json.Compact(&justa, f.Escrita()) != nil || !bytes.Equal(junta.Bytes(), justa.Bytes()) {
		return Ficha{}, errors.New("la ficha de la versión no está escrita en la forma acordada: la escribe «herramientas/paquete publicar»")
	}
	return f, f.Comprobar()
}

// Comprobar mira que diga bien todo lo que hace falta. No dice si alguien responde de ella.
func (f Ficha) Comprobar() error {
	if f.V != 1 {
		return errors.New("el aviso de versión tiene un contenido que no se entiende")
	}
	if !reVersion.MatchString(f.Version) || f.Minima != "" && !reVersion.MatchString(f.Minima) {
		return errors.New("el aviso de versión no trae un número de versión válido")
	}
	if MasAlta(f.Minima, f.Version) { // pararía a todos, también a quien la instalara
		return errors.New("el aviso de versión pide una mínima más alta que ella misma")
	}
	if utf8.RuneCountInString(f.Notas) > maxNotas || strings.ContainsFunc(f.Notas, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return fmt.Errorf("las notas del aviso de versión no caben en una línea de %d letras", maxNotas)
	}
	total := int64(0)
	vistos := map[string]bool{}
	for _, x := range f.Ficheros {
		n := Rotulo(f.Version, x.Sistema, x.Clase)
		switch {
		case n == "" || !reSha.MatchString(x.Sha256) || x.Bytes <= 0 || x.Bytes > maxFichero || len(x.Fuentes) == 0:
			return fmt.Errorf("el aviso de versión trae un fichero mal descrito: %q", x.Nombre)
		case x.Nombre != n:
			return fmt.Errorf("el aviso de versión engaña: el paquete para %s se llama %q y tiene que llamarse %s", x.Es(), x.Nombre, n)
		case vistos[n]:
			return fmt.Errorf("el aviso de versión trae dos paquetes para %s: solo puede haber uno", x.Es())
		}
		vistos[n] = true
		total += x.Bytes
		for _, u := range x.Fuentes {
			if p, err := url.Parse(u); err != nil || p.Host == "" || p.Scheme != "https" && p.Hostname() != "127.0.0.1" {
				return fmt.Errorf("el aviso de versión trae una dirección no válida: %q", u)
			}
		}
	}
	if len(f.Ficheros) > maxFicheros || total > maxTotal {
		return errors.New("el aviso de versión trae demasiados ficheros")
	}
	return nil
}

// Para elige el fichero de este sistema y de esta forma de instalación. Solo puede haber uno.
func (f Ficha) Para(sistema, clase string) (Fichero, bool) {
	for _, x := range f.Ficheros {
		if x.Sistema == sistema && x.Clase == clase {
			return x, true
		}
	}
	return Fichero{}, false
}

// deSiempre son los paquetes que salen de herramientas/construir.sh y, los de Windows, de instaladores/windows/construir.ps1.
var deSiempre = []Fichero{{Sistema: "windows-amd64", Clase: "instalador"}, {Sistema: "windows-amd64", Clase: "zip"}, {Sistema: "darwin-arm64", Clase: "app"},
	{Sistema: "linux-amd64", Clase: "deb"}, {Sistema: "linux-amd64", Clase: "tgz"}, {Sistema: "linux-arm64", Clase: "deb"}, {Sistema: "linux-arm64", Clase: "tgz"}}

// Es dice para quién es un paquete.
func (x Fichero) Es() string { return x.Sistema + ", " + x.Clase }

// Faltan dice qué paquetes de otra versión no trae esta. Con nil, cuáles de los de siempre: quien los tenga no podrá actualizarse.
func (f Ficha) Faltan(otra []Fichero) (l []string) {
	if otra == nil {
		otra = deSiempre
	}
	for _, x := range otra {
		if _, hay := f.Para(x.Sistema, x.Clase); !hay {
			l = append(l, x.Es())
		}
	}
	return l
}

// Comparar devuelve -1, 0 o 1. Una versión con sufijo (-prueba) va antes que la misma sin él.
func Comparar(a, b string) (int, error) {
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

// MasAlta dice si la versión a va después de la b. Falso si no se entiende alguna.
func MasAlta(a, b string) bool { c, err := Comparar(a, b); return err == nil && c > 0 }

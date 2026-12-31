// Paquete notas: la nota de cada semana, que dice cuánto ha mejorado el modelo y de eso sale cuánto se crea por enseñarle.
//
// Una nota es un fichero público fijado por su sha256. Dice de qué carrera es, qué se examinó, con qué preguntas y qué contestó cada uno: cualquiera
// puede repetir la cuenta. La aprueban seis puestos en el contrato Registro, con 7 DIA de aviso, y solo hay una por semana. Vale si se aprueba antes de
// que se puedan cerrar las cuentas de esa semana: desde ese momento, a todos les sale la misma.
package notas

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/vigencias"
)

// Nota de una semana.
type Nota struct {
	V       int    `json:"v"`
	Red     string `json:"red"` // contrato Liquidador, en minúsculas
	Semana  uint32 `json:"semana"`
	Carrera string `json:"carrera"`         // la que se paga
	Apunte  string `json:"apunte"`          // hasta dónde había llegado su cadena en lo que se examinó
	Antes   string `json:"antes,omitempty"` // sha256 de lo aprendido con lo que se compara; sin él, el modelo tal como lo dejó quien lo hizo
	Despues string `json:"despues"`         // sha256 de lo aprendido que se examinó
	Ronda   uint64 `json:"ronda"`           // la de drand de la que salen las preguntas: posterior a lo aprendido, nadie las conocía
	Examen  string `json:"examen"`          // sha256 del paquete con las preguntas y todas las respuestas
	Donde   string `json:"donde"`           // dónde está ese paquete
	Mejora  int64  `json:"mejora"`          // extremo bajo del margen de la mejora, en milésimas de punto; si no mejora, 0
	// Las de una aspirante (interno/aspirantes) se aprueban aparte: ninguna para a la de la red ni a las otras. Su «antes» es aquello de lo que partió.
	Aspirante string `json:"aspirante,omitempty"` // su nombre; vacío: la nota es de la IA de la red
	Supera    int64  `json:"supera,omitempty"`    // y cuánto supera a la IA de la red, en milésimas de punto; si no la supera, 0
	Respaldo  int64  `json:"respaldo,omitempty"`  // lo que le han enseñado cuentas que ya enseñaban a la IA de la red (interno/asiento). Si la superan varias, pasa delante la que más tenga
	// Empeora dice por qué no mejora nada: contesta claramente peor en lo que nadie practica o, si es una aspirante, en lo que practica la IA de la red.
	Empeora bool `json:"empeora,omitempty"`
}

// MaxMejora: cien puntos.
const MaxMejora = 100_000

// Fichero son los bytes exactos que se aprueban y se publican.
func (n Nota) Fichero() []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(n); err != nil {
		panic(err) // solo lleva textos y números
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// Leer entiende el fichero de una nota. Solo hay una forma de escribir cada una: así todos los programas admiten los mismos ficheros.
func Leer(b []byte) (Nota, error) {
	var n Nota
	if err := json.Unmarshal(b, &n); err != nil || !bytes.Equal(n.Fichero(), b) {
		return Nota{}, errors.New("la nota no está escrita en la forma acordada")
	}
	if n.V != 1 || !enlace.EsDir(n.Red) || !enlace.EsID(n.Carrera) || !enlace.EsID(n.Apunte) || n.Antes != "" && !enlace.EsID(n.Antes) || !enlace.EsID(n.Despues) || n.Ronda < 1 || !enlace.EsID(n.Examen) ||
		len(n.Donde) > 300 || n.Mejora < 0 || n.Mejora > MaxMejora || n.Supera < 0 || n.Supera > MaxMejora || n.Aspirante != "" && !enlace.EsID(n.Aspirante) ||
		n.Aspirante == "" && n.Supera+n.Respaldo != 0 || n.Respaldo < 0 || n.Aspirante != "" && n.Mejora > n.Supera || n.Empeora && n.Mejora+n.Supera > 0 {
		return Nota{}, errors.New("a la nota le falta algo o lleva un número imposible")
	}
	return n, nil
}

// Clave es el nombre con el que se aprueba en el Registro la nota de una semana.
func Clave(semana uint32) [32]byte { return cadena.Version("rv1/nota", int(semana)) }

// ClaveDe una aspirante; «» es la IA de la red.
func ClaveDe(aspirante string, semana uint32) [32]byte {
	if aspirante == "" {
		return Clave(semana)
	}
	return cadena.Version("rv1/nota/"+aspirante, int(semana))
}

// conAspirante es lo último que lleva la dirección en la que se publica la nota de una aspirante. Queda en la cadena para siempre: con ella, cualquiera sabe de cuál es sin conocerlas todas.
const conAspirante = "?aspirante="

// Direccion de una nota: base es la carpeta en la que está, y sha, el sha256 de su fichero.
func Direccion(base, sha, aspirante string) string {
	if aspirante != "" {
		sha += conAspirante + aspirante
	}
	return base + "/" + sha
}

// AspiranteDe dice de qué aspirante es la nota que está en esa dirección; vacío si es de la IA de la red.
func AspiranteDe(direccion string) string {
	if _, a, hay := strings.Cut(direccion, conAspirante); hay && enlace.EsID(a) {
		return a
	}
	return ""
}

// Aprobada es una nota que ya está en el Registro.
type Aprobada struct {
	Nota
	Sha256 string
}

// ErrSinFichero: hay una nota aprobada y nadie da su fichero.
var ErrSinFichero = errors.New("no consigo su fichero")

// Huella de la nota, o vacío si no la hay.
func (a *Aprobada) Huella() string {
	if a == nil {
		return ""
	}
	return a.Sha256
}

// DeLaSemana busca la nota aprobada de una semana. madura es cuándo se pueden cerrar sus cuentas: una aprobada después no cuenta. nil si no la hay, o si
// lo aprobado no es la nota de esa semana en esta red. firme dice si eso ya no puede cambiar. Si está aprobada y no se consigue su fichero, falla: no es lo
// mismo que no haberla. aspirante: de cuál; si no se dice, o es «», de la IA de la red.
func DeLaSemana(ctx context.Context, red perfil.Red, reg vigencias.Registro, traer vigencias.Traer, semana uint32, madura int64, aspirante ...string) (n *Aprobada, firme bool, err error) {
	de := strings.Join(aspirante, "")
	ahora, err := reg.Ahora(ctx) // primero la hora: así es seguro que hasta entonces no falta nada
	if err != nil {
		return nil, false, err
	}
	a, err := reg.Aprobado(ctx, ClaveDe(de, semana))
	if err != nil {
		return nil, false, err
	}
	if a.Cuando == 0 || a.Cuando >= madura {
		return nil, a.Cuando != 0 || ahora >= madura, nil
	}
	sha := hex.EncodeToString(a.SHA256[:])
	b, err := vigencias.Pedir(ctx, traer, sha, "")
	if err != nil && a.URI != "" {
		b, err = vigencias.Pedir(ctx, traer, sha, a.URI)
	}
	if err != nil {
		return nil, false, fmt.Errorf("la nota de la semana %d está aprobada y %w: %w", semana, ErrSinFichero, err)
	}
	x, err := Leer(b)
	if err != nil || x.Red != strings.ToLower(red.Contratos.Liquidador) || x.Semana != semana || x.Aspirante != de {
		return nil, true, nil
	}
	return &Aprobada{x, sha}, true, nil
}

// SemanasDeAntes son las que se miran hacia atrás para no pagar dos veces la misma mejora. Tienen tope porque hace falta el fichero de cada una, y las puertas guardan los de las últimas 60
// (interno/mejoras, SemanasDeNota): las cuentas de una semana se cierran más de cuatro después, y así queda sitio para que se retrasen.
const SemanasDeAntes = 40

// SinLoYaDicho es lo que mejora el modelo según una nota, menos lo que ya dijo la más alta de las anteriores que se comparan con lo mismo. Cada carrera sigue donde acabó la anterior, y mientras la IA de todos no
// cambia, cada nota vuelve a medir todo lo aprendido desde entonces: sin esto, una mejora se pagaría otra vez cada semana, aunque no se aprendiera nada más. de da la nota con la que se cerró una semana anterior,
// o nil. Cuando se pueden cerrar las cuentas de una semana, las notas de las anteriores ya no pueden cambiar: a todos les sale lo mismo.
func SinLoYaDicho(ctx context.Context, n *Aprobada, de func(ctx context.Context, semana uint32) (*Aprobada, error)) (int64, error) {
	if n == nil || n.Mejora == 0 {
		return 0, nil
	}
	alta := int64(0)
	for i := uint32(1); i <= min(n.Semana, SemanasDeAntes); i++ {
		x, err := de(ctx, n.Semana-i)
		if err != nil {
			return 0, err
		}
		if x != nil && x.Antes == n.Antes {
			alta = max(alta, x.Mejora)
		}
	}
	return max(n.Mejora-alta, 0), nil
}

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
		len(n.Donde) > 300 || n.Mejora < 0 || n.Mejora > MaxMejora {
		return Nota{}, errors.New("a la nota le falta algo o lleva un número imposible")
	}
	return n, nil
}

// Clave es el nombre con el que se aprueba en el Registro la nota de una semana.
func Clave(semana uint32) [32]byte { return cadena.Version("rv1/nota", int(semana)) }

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
// mismo que no haberla.
func DeLaSemana(ctx context.Context, red perfil.Red, reg vigencias.Registro, traer vigencias.Traer, semana uint32, madura int64) (n *Aprobada, firme bool, err error) {
	ahora, err := reg.Ahora(ctx) // primero la hora: así es seguro que hasta entonces no falta nada
	if err != nil {
		return nil, false, err
	}
	a, err := reg.Aprobado(ctx, Clave(semana))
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
	if err != nil || x.Red != strings.ToLower(red.Contratos.Liquidador) || x.Semana != semana {
		return nil, true, nil
	}
	return &Aprobada{x, sha}, true, nil
}

package examenes

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// MaxExamen es lo que ocupa como mucho un examen abierto, y MaxComprimido, por el camino. Con 1.500 preguntas contestadas dos veces y todas las respuestas largas son unos 25 MB.
	MaxExamen     = 32 << 20
	MaxComprimido = 16 << 20
	maxCabeza     = 4 << 10
)

// Cabeza es la primera línea de un examen: el encargo que se contesta y quién lo contesta. Detrás va una línea por pregunta, por orden, con lo que contesta el modelo antes y después.
type Cabeza struct {
	Encargo
	Cuenta string `json:"cuenta"` // de cobro, en minúsculas
}

// Linea son los bytes exactos de la primera línea, sin el salto.
func (c Cabeza) Linea() []byte {
	var b bytes.Buffer
	x := json.NewEncoder(&b)
	x.SetEscapeHTML(false)
	if err := x.Encode(c); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// TextoAFirmar es lo que firma con su cartera quien contesta: con eso responde de lo que dice.
func TextoAFirmar(e Encargo, sha string) string {
	return fmt.Sprintf("%sexamen\nred: %s\nsemana: %d\ncarrera: %s\nsha256: %s", tipos.VersionProtocolo, e.Red, e.Semana, e.Carrera, sha)
}

// Firmado es un examen con su firma.
type Firmado struct {
	Cuenta string `json:"cuenta"`
	Sha256 string `json:"sha256"`
	Firma  string `json:"firma"`
}

// Es dice si esa firma es de esa cuenta y sobre ese examen de ese encargo.
func (f Firmado) Es(e Encargo) error {
	if !enlace.EsDir(f.Cuenta) || !enlace.EsID(f.Sha256) {
		return errors.New("la firma del examen no dice bien de quién es")
	}
	q, err := sobre.QuienFirmoTexto(TextoAFirmar(e, f.Sha256), f.Firma)
	if err != nil || dir(q) != f.Cuenta {
		return errors.New("ese examen no lo ha firmado esa cuenta")
	}
	return nil
}

// Revisar mira que un examen sea de ese encargo y de quien lo firma. Si las respuestas valen lo dice el corrector.
func Revisar(e Encargo, f Firmado, b []byte) error {
	if len(b) > MaxExamen {
		return errors.New("ese examen ocupa demasiado")
	}
	if sobre.ID(b) != f.Sha256 {
		return errors.New("ese examen no es el que está firmado")
	}
	l, _, hay := bytes.Cut(b[:min(len(b), maxCabeza)], []byte("\n"))
	if !hay || !bytes.Equal(l, Cabeza{e, f.Cuenta}.Linea()) {
		return errors.New("ese examen no es de lo que se ha encargado: dice otra semana, otra carrera, otras preguntas u otra cuenta")
	}
	if err := lineas(e, b[len(l)+1:]); err != nil {
		return err
	}
	return f.Es(e)
}

// maxLinea es de sobra para las dos respuestas a una pregunta: 2.048 fichas cada una.
const maxLinea = 256 << 10

// lineas mira la forma de lo que contesta, antes de dárselo a nadie: una línea por pregunta y en cada una lo que toca, sin nada dentro de nada. Es lo mismo para todos los puestos.
func lineas(e Encargo, b []byte) error {
	mal := errors.New("ese examen no tiene una respuesta bien escrita por pregunta")
	type respuesta struct {
		Fichas *int64  `json:"fichas"`
		Final  *string `json:"final"`
		Texto  *string `json:"texto"`
	}
	n := 0
	for l := range bytes.Lines(b) {
		var x struct {
			Antes   *respuesta `json:"antes"`
			Despues *respuesta `json:"despues"`
			ID      *string    `json:"id"`
		}
		if n++; n > e.Preguntas || len(l) > maxLinea {
			return mal
		}
		d := json.NewDecoder(bytes.NewReader(l))
		d.DisallowUnknownFields()
		if d.Decode(&x) != nil || x.Antes == nil || x.Despues == nil || x.ID == nil {
			return mal
		}
		if _, err := d.Token(); err != io.EOF {
			return mal
		}
	}
	if n != e.Preguntas {
		return mal
	}
	return nil
}

// Comprimir y Abrir, para el camino y para el disco.
func Comprimir(b []byte) []byte {
	var r bytes.Buffer
	z := gzip.NewWriter(&r)
	z.Write(b)
	z.Close()
	return r.Bytes()
}

func Abrir(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("el examen no viene bien comprimido")
	}
	r, err := io.ReadAll(io.LimitReader(z, MaxExamen+1))
	if err != nil || len(r) > MaxExamen {
		return nil, errors.New("el examen no viene entero, u ocupa demasiado")
	}
	return r, nil
}

// --- El paquete de una nota ---

// Con respuestas de varios: el encargo, las firmas y un examen por cuenta. Sale igual siempre, sin horas ni dueños.
const (
	fEncargo = "encargo.json"
	fFirmas  = "firmas.json"
	dExamen  = "examenes/"
)

// Paquete es lo que se publica con una nota: con eso, cualquiera repite la cuenta.
type Paquete struct {
	Encargo  Encargo
	Firmas   []Firmado         // por orden de cuenta
	Examenes map[string][]byte // por cuenta
}

// PocoParecidos: con menos preguntas de cada cien contestadas igual, conviene que alguien mire dos exámenes. Todos contestan lo mismo sin azar: el 31-12-2026, dos RTX 3090 de dos países coincidieron
// letra por letra en todo. Con tarjetas distintas no se sabe, y por eso solo es un aviso.
const PocoParecidos = 90

// Parecido es lo que coinciden los exámenes de dos cuentas.
type Parecido struct {
	A, B    string
	Iguales int // preguntas de cada cien contestadas igual, letra por letra, las dos veces
}

// Parecidos compara los exámenes de dos en dos.
func (p Paquete) Parecidos() (l []Parecido) {
	lineas := func(c string) [][]byte {
		_, resto, _ := bytes.Cut(bytes.TrimSuffix(p.Examenes[c], []byte("\n")), []byte("\n"))
		return bytes.Split(resto, []byte("\n"))
	}
	for i, a := range p.Firmas {
		for _, b := range p.Firmas[i+1:] {
			x, y, n := lineas(a.Cuenta), lineas(b.Cuenta), 0
			for j := range min(len(x), len(y)) {
				if bytes.Equal(x[j], y[j]) {
					n++
				}
			}
			l = append(l, Parecido{a.Cuenta, b.Cuenta, 100 * n / max(len(x), len(y))})
		}
	}
	return l
}

// Fichero junta un paquete.
func (p Paquete) Fichero() ([]byte, error) {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err := p.junto(z); err != nil {
		return nil, err
	}
	err := z.Close()
	return b.Bytes(), err
}

// junto escribe el paquete sin comprimir: de los mismos exámenes salen siempre los mismos bytes. Comprimido puede cambiar de una versión del programa a otra.
func (p Paquete) junto(a io.Writer) error {
	firmas := slices.Clone(p.Firmas)
	slices.SortFunc(firmas, func(a, b Firmado) int { return strings.Compare(a.Cuenta, b.Cuenta) })
	fb, err := json.Marshal(firmas)
	if err != nil {
		return err
	}
	t := tar.NewWriter(a)
	poner := func(nombre string, x []byte) {
		if err == nil {
			err = t.WriteHeader(&tar.Header{Name: nombre, Mode: 0o644, Size: int64(len(x)), Format: tar.FormatUSTAR})
		}
		if err == nil {
			_, err = t.Write(x)
		}
	}
	poner(fEncargo, p.Encargo.Fichero())
	poner(fFirmas, fb)
	for _, f := range firmas {
		x, hay := p.Examenes[f.Cuenta]
		if !hay {
			return errors.New("falta el examen de una de las firmas")
		}
		poner(dExamen+f.Cuenta+".jsonl", x)
	}
	return errors.Join(err, t.Close())
}

// EsPaquete dice si un paquete es de estos, sin abrirlo entero. Los otros llevan el examen que ha preparado una persona.
func EsPaquete(b []byte) bool {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return false
	}
	h, err := tar.NewReader(z).Next()
	return err == nil && h.Name == fEncargo
}

// maxEnPaquete: en una nota entran tres exámenes como mucho.
const maxEnPaquete = PorTanda

// LeerPaquete abre uno y mira que cuadre: cada examen, del encargo y de quien lo firma, y uno por cuenta. En la memoria solo están los exámenes, una vez cada uno: lo hace también un servidor de 1 GB.
func LeerPaquete(b []byte) (p Paquete, err error) {
	mal := errors.New("el paquete del examen no viene bien")
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return p, mal
	}
	p.Examenes = map[string][]byte{}
	entero := sha256.New()
	todo := io.TeeReader(io.LimitReader(z, (maxEnPaquete+1)*MaxExamen), entero)
	for t, n := tar.NewReader(todo), 0; ; n++ {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || h.Size > MaxExamen || n >= maxEnPaquete+2 {
			return Paquete{}, mal
		}
		x := make([]byte, h.Size)
		if _, err := io.ReadFull(t, x); err != nil {
			return Paquete{}, mal
		}
		cuenta, es := strings.CutPrefix(h.Name, dExamen)
		cuenta, jsonl := strings.CutSuffix(cuenta, ".jsonl")
		switch {
		case n == 0 && h.Name == fEncargo:
			if p.Encargo, err = LeerEncargo(x); err != nil {
				return Paquete{}, err
			}
		case n == 1 && h.Name == fFirmas:
			if json.Unmarshal(x, &p.Firmas) != nil || len(p.Firmas) < Minimo || len(p.Firmas) > maxEnPaquete {
				return Paquete{}, mal
			}
		case n > 1 && es && jsonl && p.Examenes[cuenta] == nil:
			p.Examenes[cuenta] = x
		default:
			return Paquete{}, fmt.Errorf("%w: trae algo que no toca (%.80q)", mal, h.Name)
		}
	}
	if len(p.Examenes) != len(p.Firmas) || len(p.Firmas) < Minimo {
		return Paquete{}, mal
	}
	for i, f := range p.Firmas {
		x, hay := p.Examenes[f.Cuenta]
		if !hay || i > 0 && p.Firmas[i-1].Cuenta >= f.Cuenta {
			return Paquete{}, mal
		}
		if err := Revisar(p.Encargo, f, x); err != nil {
			return Paquete{}, fmt.Errorf("el examen de %s: %w", f.Cuenta, err)
		}
	}
	// Solo hay una forma de juntar cada uno: nadie mete nada más. Lo que quede detrás también cuenta.
	otra := sha256.New()
	if _, err := io.Copy(io.Discard, todo); err != nil || p.junto(otra) != nil || !bytes.Equal(otra.Sum(nil), entero.Sum(nil)) {
		return Paquete{}, mal
	}
	return p, nil
}

// Cuentas de un paquete.
func (p Paquete) Cuentas() (l []common.Address) {
	for _, f := range p.Firmas {
		l = append(l, common.HexToAddress(f.Cuenta))
	}
	return l
}

// Nota sale de lo que mejora según cada examen, en milésimas de punto: de tres, el del medio; de dos, el menor. Con menos no hay.
func Nota(mejoras []int64) (int64, bool) {
	l := slices.Sorted(slices.Values(mejoras))
	switch len(l) {
	case 2:
		return l[0], true
	case 3:
		return l[1], true
	}
	return 0, false
}

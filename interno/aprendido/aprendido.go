// Paquete aprendido: lo que sale de una carrera, como fichero. Cualquiera, sin tarjeta y sin Python, comprueba con él dos cosas: que es justo lo que había en un
// paso de esa carrera, según su cadena de apuntes firmados, y que el fichero que abre el motor lleva los mismos números. Así lo aprendido puede pasar a ser el
// modelo de todos sin fiarse de quien lo publica.
package aprendido

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
)

// Topes de lo que se abre. El añadido del modelo grande ocupa 77 MB, y para el motor, 38.
const (
	MaxBytes   = 512 << 20
	maxNombres = 20_000
)

type matriz struct {
	filas, columnas int
	datos           []byte
}

var errNoEs = errors.New("no es un añadido como los que salen de una carrera")

// leer abre un safetensors: ocho bytes con lo que ocupa la cabecera, la cabecera en JSON y los números, seguidos.
func leer(b []byte) (map[string]matriz, []byte, error) {
	if len(b) < 8 || len(b) > MaxBytes {
		return nil, nil, errNoEs
	}
	n := binary.LittleEndian.Uint64(b)
	if n > uint64(len(b)-8) {
		return nil, nil, errNoEs
	}
	var cab map[string]json.RawMessage
	if err := json.Unmarshal(b[8:8+n], &cab); err != nil || len(cab) > maxNombres {
		return nil, nil, errNoEs
	}
	delete(cab, "__metadata__")
	datos := b[8+n:]
	nombres := make([]string, 0, len(cab))
	for k := range cab {
		nombres = append(nombres, k)
	}
	slices.Sort(nombres)
	r, sigue := map[string]matriz{}, 0
	for _, k := range nombres { // por orden de nombre y sin huecos, como los escribe la carrera: de ahí sale la huella
		var x struct {
			Dtype  string `json:"dtype"`
			Shape  []int  `json:"shape"`
			Donde  [2]int `json:"data_offsets"`
			Sobran string `json:"-"`
		}
		if err := json.Unmarshal(cab[k], &x); err != nil || x.Dtype != "F32" || len(x.Shape) != 2 || x.Shape[0] < 1 || x.Shape[1] < 1 || x.Shape[0] > 1<<20 || x.Shape[1] > 1<<20 ||
			x.Donde[0] != sigue || x.Donde[1] != sigue+4*x.Shape[0]*x.Shape[1] || x.Donde[1] > len(datos) {
			return nil, nil, errNoEs
		}
		r[k], sigue = matriz{x.Shape[0], x.Shape[1], datos[x.Donde[0]:x.Donde[1]]}, x.Donde[1]
	}
	if len(r) == 0 || sigue != len(datos) {
		return nil, nil, errNoEs
	}
	return r, datos, nil
}

// Huella de lo aprendido: la misma que lleva cada apunte de su carrera (mejora/enjambre/paquetes.py, huella).
func Huella(b []byte) (string, error) {
	_, datos, err := leer(b)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(datos)
	return hex.EncodeToString(h[:]), nil
}

// Numeros son los de lo aprendido, seguidos y sin la cabecera: la huella es solo de ellos, y la cabecera la puede haber escrito cualquiera de otra manera. Con DePlano se escribe de la única forma que vale.
func Numeros(b []byte) ([]byte, error) {
	_, datos, err := leer(b)
	return datos, err
}

// --- El fichero del motor ---

var (
	reAprendido = regexp.MustCompile(`\.layers\.([0-9]+)\..*\.lora_([AB])\.weight$`)
	reMotor     = regexp.MustCompile(`^blk\.([0-9]+)\..*\.lora_([ab])$`)
)

// lector de un GGUF. Al primer trozo que no cabe se queda parado.
type lector struct {
	b   []byte
	i   int
	mal bool
}

func (l *lector) coger(n uint64) []byte {
	if l.mal || n > uint64(len(l.b)-l.i) {
		l.mal = true
		return nil
	}
	x := l.b[l.i : l.i+int(n)]
	l.i += int(n)
	return x
}

func (l *lector) u32() uint32 {
	if x := l.coger(4); x != nil {
		return binary.LittleEndian.Uint32(x)
	}
	return 0
}

func (l *lector) u64() uint64 {
	if x := l.coger(8); x != nil {
		return binary.LittleEndian.Uint64(x)
	}
	return 0
}

func (l *lector) texto() string { return string(l.coger(l.u64())) }

var anchos = map[uint32]uint64{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}

// valor de la cabecera. Solo importan los textos y los números sueltos; las listas se saltan.
func (l *lector) valor(tipo uint32) any {
	switch tipo {
	case 4:
		return l.u32()
	case 6:
		return math.Float32frombits(l.u32())
	case 8:
		return l.texto()
	case 9:
		de, n := l.u32(), l.u64()
		if a, hay := anchos[de]; hay && n <= uint64(len(l.b)) {
			l.coger(a * n)
			return nil
		}
		if de != 8 {
			l.mal = true
		}
		for range n {
			if l.texto(); l.mal {
				break
			}
		}
		return nil
	}
	if a, hay := anchos[tipo]; hay {
		l.coger(a)
	} else {
		l.mal = true
	}
	return nil
}

const deF16 = 1

func leerMotor(b []byte) (map[string]matriz, map[string]any, error) {
	mal := errors.New("no es un añadido de los que abre el motor")
	l := &lector{b: b}
	if len(b) > MaxBytes || string(l.coger(4)) != "GGUF" || l.u32() != 3 {
		return nil, nil, mal
	}
	matrices, claves := l.u64(), l.u64()
	if matrices > maxNombres || claves > maxNombres {
		return nil, nil, mal
	}
	cab := map[string]any{}
	for range claves {
		k := l.texto()
		cab[k] = l.valor(l.u32())
	}
	type info struct {
		nombre string
		n, m   uint64
		donde  uint64
	}
	var is []info
	for range matrices {
		x := info{nombre: l.texto(), m: 1}
		if d := l.u32(); d != 2 {
			return nil, nil, mal
		}
		x.n, x.m = l.u64(), l.u64()
		if t := l.u32(); t != deF16 || x.n > 1<<20 || x.m > 1<<20 {
			return nil, nil, mal
		}
		x.donde = l.u64()
		is = append(is, x)
	}
	al := uint64(32)
	if a, ok := cab["general.alignment"].(uint32); ok && a > 0 && a <= 1<<16 {
		al = uint64(a)
	}
	ini := (uint64(l.i) + al - 1) / al * al
	r := map[string]matriz{}
	for _, x := range is {
		if l.mal || ini+x.donde+2*x.n*x.m > uint64(len(b)) || ini+x.donde < ini {
			return nil, nil, mal
		}
		if _, ya := r[x.nombre]; ya {
			return nil, nil, mal
		}
		r[x.nombre] = matriz{int(x.m), int(x.n), b[ini+x.donde : ini+x.donde+2*x.n*x.m]}
	}
	if l.mal {
		return nil, nil, mal
	}
	return r, cab, nil
}

// Iguales dice si el fichero que abre el motor lleva los números de lo aprendido, redondeados a 16 bits, y con la misma fuerza. El conversor puede cambiar de
// sitio filas o columnas dentro de una matriz, porque el motor guarda en otro orden algunas partes de la atención: se comparan ordenados. Los nombres de las piezas
// son otros; lo que no cambia es la capa y si es la mitad A o la B.
func Iguales(aprendido, motor []byte) error {
	a, _, err := leer(aprendido)
	if err != nil {
		return err
	}
	m, cab, err := leerMotor(motor)
	if err != nil {
		return err
	}
	if len(a) != len(m) {
		return fmt.Errorf("el fichero del motor tiene %d matrices y lo aprendido, %d", len(m), len(a))
	}
	rango := 0
	suma := func(capa, mitad string, l []uint16) string {
		slices.Sort(l)
		h := sha256.New()
		binary.Write(h, binary.LittleEndian, l)
		return capa + mitad + hex.EncodeToString(h.Sum(nil))
	}
	hay := map[string]int{}
	for k, x := range a {
		y := reAprendido.FindStringSubmatch(k)
		if y == nil {
			return errNoEs
		}
		if y[2] == "A" {
			if rango != 0 && rango != x.filas {
				return errNoEs
			}
			rango = x.filas
		}
		l := make([]uint16, x.filas*x.columnas)
		for i := range l {
			l[i] = AF16(math.Float32frombits(binary.LittleEndian.Uint32(x.datos[4*i:])))
		}
		hay[suma(y[1], y[2], l)]++
	}
	for k, x := range m {
		y := reMotor.FindStringSubmatch(k)
		if y == nil {
			return fmt.Errorf("el fichero del motor cambia algo más que lo aprendido: %q", k)
		}
		l := make([]uint16, x.filas*x.columnas)
		for i := range l {
			l[i] = binary.LittleEndian.Uint16(x.datos[2*i:])
		}
		s := suma(y[1], string(bytes.ToUpper([]byte(y[2]))), l)
		if hay[s]--; hay[s] < 0 {
			return fmt.Errorf("los números de %s no son los que se aprendieron", k)
		}
	}
	// La fuerza con la que se suma es alfa entre el rango, y en las carreras de esta red alfa es siempre el doble.
	if t, _ := cab["adapter.type"].(string); t != "lora" {
		return errors.New("el fichero del motor no es de los que se suman al modelo")
	}
	if alfa, _ := cab["adapter.lora.alpha"].(float32); alfa != float32(2*rango) {
		return fmt.Errorf("el fichero del motor suma lo aprendido con otra fuerza: %s en vez de %d", strconv.FormatFloat(float64(alfa), 'g', -1, 32), 2*rango)
	}
	return nil
}

// AF16 redondea un número a 16 bits como lo hacen numpy y el conversor: al más cercano y, en el empate, al par.
func AF16(f float32) uint16 {
	b := math.Float32bits(f)
	signo, e, m := uint16(b>>16)&0x8000, int(b>>23&0xff), b&0x7fffff
	switch {
	case e == 0xff && m != 0: // no es un número
		return signo | 0x7e00
	case e == 0xff:
		return signo | 0x7c00
	}
	e += 15 - 127
	if e >= 0x1f {
		return signo | 0x7c00
	}
	quita := uint(13)
	if e <= 0 { // tan pequeño que pierde precisión
		if e < -10 {
			return signo
		}
		m |= 0x800000
		quita, e = uint(14-e), 0
	}
	r := uint32(e)<<10 | m>>quita
	resto, medio := m&(1<<quita-1), uint32(1)<<(quita-1)
	if resto > medio || resto == medio && r&1 == 1 {
		r++ // si se lleva una, sube el exponente: es lo que toca
	}
	return signo | uint16(r)
}

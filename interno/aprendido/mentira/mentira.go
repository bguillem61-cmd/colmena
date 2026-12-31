// Paquete mentira fabrica añadidos pequeños para las pruebas: lo que sale de una carrera y el fichero que abriría el motor. No entra en los programas.
package mentira

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"colmena/interno/aprendido"
)

// Pieza es una matriz: cómo se llama al entrenar y cómo la llama el motor.
type Pieza struct {
	Nombre, Motor string
	Filas, Cols   int
	N             []float32
}

// Piezas de un modelo de tres capas, con números al azar.
func Piezas(semilla uint64, rango int) (l []Pieza) {
	azar := rand.New(rand.NewPCG(semilla, 2))
	for capa := range 3 {
		for _, x := range [][2]string{{"self_attn.q_proj", "attn_q"}, {"mlp.gate_proj", "ffn_gate"}} {
			for _, m := range []string{"A", "B"} {
				p := Pieza{fmt.Sprintf("base_model.model.model.layers.%d.%s.lora_%s.weight", capa, x[0], m), fmt.Sprintf("blk.%d.%s.weight.lora_%s", capa, x[1], strings.ToLower(m)), rango, 24, nil}
				if m == "B" {
					p.Filas, p.Cols = 24, rango
				}
				for range p.Filas * p.Cols {
					p.N = append(p.N, float32(azar.NormFloat64()*0.02))
				}
				l = append(l, p)
			}
		}
	}
	return l
}

// EnSafetensors es como salen de una carrera.
func EnSafetensors(l []Pieza) []byte {
	l = slices.Clone(l)
	slices.SortFunc(l, func(a, b Pieza) int { return strings.Compare(a.Nombre, b.Nombre) })
	cab, datos := map[string]any{"__metadata__": map[string]string{"format": "pt"}}, []byte{}
	for _, p := range l {
		i := len(datos)
		for _, x := range p.N {
			datos = binary.LittleEndian.AppendUint32(datos, math.Float32bits(x))
		}
		cab[p.Nombre] = map[string]any{"dtype": "F32", "shape": []int{p.Filas, p.Cols}, "data_offsets": []int{i, len(datos)}}
	}
	h, _ := json.Marshal(cab)
	return slices.Concat(binary.LittleEndian.AppendUint64(nil, uint64(len(h))), h, datos)
}

// EnGGUF es como los abre el motor. tipo 1 son números de 16 bits.
func EnGGUF(l []Pieza, alfa float32, tipo uint32) []byte {
	var b bytes.Buffer
	n := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	s := func(x string) { n(uint64(len(x))); b.WriteString(x) }
	b.WriteString("GGUF")
	n(uint32(3))
	n(uint64(len(l)))
	n(uint64(5))
	s("general.architecture")
	n(uint32(8))
	s("qwen")
	s("adapter.type")
	n(uint32(8))
	s("lora")
	s("adapter.lora.alpha")
	n(uint32(6))
	n(alfa)
	s("unos.numeros")
	n(uint32(9))
	n(uint32(4))
	n(uint64(2))
	n(uint32(7))
	n(uint32(8))
	s("unos.textos")
	n(uint32(9))
	n(uint32(8))
	n(uint64(2))
	s("a")
	s("bc")
	var datos []byte
	for _, p := range l {
		s(p.Motor)
		n(uint32(2))
		n(uint64(p.Cols))
		n(uint64(p.Filas))
		n(tipo)
		n(uint64(len(datos)))
		for _, x := range p.N {
			datos = binary.LittleEndian.AppendUint16(datos, aprendido.AF16(x))
		}
		datos = append(datos, make([]byte, -len(datos)&31)...)
	}
	b.Write(make([]byte, -b.Len()&31))
	b.Write(datos)
	return b.Bytes()
}

// Origen es el del modelo de estos añadidos: lo dice su ficha.
const Origen = "solo-pruebas"

// Uno da los dos ficheros de un mismo añadido, para un modelo de Origen.
func Uno(semilla uint64) (sabe, motor []byte) {
	sabe = EnSafetensors(Piezas(semilla, 4))
	m, err := aprendido.DeOrigen(Origen)
	if err == nil {
		motor, err = aprendido.EnMotor(sabe, m)
	}
	if err != nil {
		panic(err)
	}
	return sabe, motor
}

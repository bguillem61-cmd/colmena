package aprendido

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Modelo dice cómo guarda el motor un modelo al que la red sabe enseñar. Es lo mismo que mejora/entrenar/modelos.py: para enseñar a otro hacen falta los dos.
type Modelo struct {
	Motor  string            // cómo llama el motor a su clase (general.architecture)
	Piezas map[string]string // cómo se llama cada pieza al entrenar, y cómo la llama el motor
	// En la atención lineal el motor guarda en otro orden las cabezas de los valores. Cuántas cabezas tienen las claves y los valores, y lo que ocupa cada una.
	Claves, Valores, AnchoClave, AnchoValor int
}

var (
	atencion   = map[string]string{"self_attn.q_proj": "attn_q", "self_attn.k_proj": "attn_k", "self_attn.v_proj": "attn_v", "self_attn.o_proj": "attn_output"}
	lineal     = map[string]string{"linear_attn.in_proj_qkv": "attn_qkv", "linear_attn.in_proj_z": "attn_gate", "linear_attn.out_proj": "ssm_out"}
	compartido = map[string]string{"mlp.shared_expert.gate_proj": "ffn_gate_shexp", "mlp.shared_expert.up_proj": "ffn_up_shexp", "mlp.shared_expert.down_proj": "ffn_down_shexp"}
	delMLP     = map[string]string{"mlp.gate_proj": "ffn_gate", "mlp.up_proj": "ffn_up", "mlp.down_proj": "ffn_down"}
)

// modelos por la página de la que salen: es lo que dice su ficha en modelo.origen.
var modelos = map[string]Modelo{
	"https://huggingface.co/Qwen/Qwen3.6-35B-A3B": {"qwen35moe", juntas(atencion, lineal, compartido), 16, 32, 128, 128},
	"https://huggingface.co/Qwen/Qwen3.5-4B":      {"qwen35", juntas(atencion, lineal, delMLP), 16, 32, 128, 128},
	"solo-pruebas":                                {"qwen35", juntas(atencion, lineal, delMLP), 2, 4, 16, 16}, // el minúsculo de mejora/entrenar/pruebas/diminuto.py
}

func juntas(l ...map[string]string) map[string]string {
	r := map[string]string{}
	for _, m := range l {
		for k, v := range m {
			r[k] = v
		}
	}
	return r
}

// Conocidos son los nombres de los modelos a los que sabe enseñar este programa.
func Conocidos() (l []string) {
	for o := range modelos {
		if i := strings.LastIndexByte(o, '/'); i >= 0 { // el de las pruebas no tiene página
			l = append(l, o[i+1:])
		}
	}
	slices.Sort(l)
	return l
}

// DeOrigen busca un modelo por lo que dice su ficha.
func DeOrigen(origen string) (Modelo, error) {
	m, hay := modelos[strings.TrimRight(origen, "/")]
	if !hay {
		return m, fmt.Errorf("este programa no sabe pasar al motor lo que aprende el modelo de %q: quizá haya que actualizarlo", origen)
	}
	return m, nil
}

// orden en el que quedan unas filas o unas columnas; nil si se quedan como están. Es _reorder_v_heads de llama.cpp (conversion/qwen.py): de una cabeza de claves
// detrás de otra, con todos sus valores, a todos los primeros valores, después todos los segundos…
func (m Modelo) orden(pieza, mitad string) []int {
	antes := 0
	switch pieza + mitad {
	case "linear_attn.in_proj_qkvB":
		antes = 2 * m.Claves * m.AnchoClave // las preguntas y las claves van delante, y no se mueven
	case "linear_attn.in_proj_zB", "linear_attn.out_projA":
	default:
		return nil
	}
	if m.Claves == m.Valores {
		return nil
	}
	l := make([]int, 0, antes+m.Valores*m.AnchoValor)
	for i := range antes {
		l = append(l, i)
	}
	por := m.Valores / m.Claves
	for v := range por {
		for k := range m.Claves {
			for i := range m.AnchoValor {
				l = append(l, antes+(k*por+v)*m.AnchoValor+i)
			}
		}
	}
	return l
}

var rePieza = regexp.MustCompile(`^base_model\.model\.model\.layers\.(0|[1-9][0-9]*)\.([a-z0-9_.]+)\.lora_([AB])\.weight$`)

// EnMotor pasa lo aprendido al fichero que abre el motor. Sale igual, byte a byte, en cualquier ordenador, y es el mismo que saca convert_lora_to_gguf.py de llama.cpp
// b13368 tal como lo usa mejora/entrenar/convertir.py: así cualquiera comprueba un fichero publicado haciéndolo otra vez, sin tarjeta y sin Python.
func EnMotor(sabe []byte, m Modelo) ([]byte, error) {
	ms, _, err := leer(sabe)
	if err != nil {
		return nil, err
	}
	nombres := make([]string, 0, len(ms))
	for k := range ms {
		nombres = append(nombres, k)
	}
	slices.Sort(nombres)
	rango, ocupa := 0, 0
	for i, k := range nombres { // van por parejas: la mitad A y, justo detrás, la B
		x, otra := ms[k], "A"
		if i%2 == 1 {
			otra = "B"
		}
		y := rePieza.FindStringSubmatch(k)
		if y == nil || m.Piezas[y[2]] == "" || y[3] != otra || i%2 == 1 && strings.TrimSuffix(nombres[i-1], "A.weight") != strings.TrimSuffix(k, "B.weight") {
			return nil, fmt.Errorf("no es para este modelo: no sé qué es %q", k)
		}
		if otra == "A" && rango == 0 {
			rango = x.filas
		}
		lado := x.filas
		if otra == "B" {
			lado = x.columnas
		}
		if lado != rango {
			return nil, errNoEs
		}
		ocupa += alinear(2 * x.filas * x.columnas)
	}
	if len(nombres)%2 != 0 {
		return nil, errNoEs
	}
	b := append([]byte("GGUF"), 3, 0, 0, 0)
	n32 := func(n uint32) { b = binary.LittleEndian.AppendUint32(b, n) }
	n64 := func(n int) { b = binary.LittleEndian.AppendUint64(b, uint64(n)) }
	texto := func(s string) { n64(len(s)); b = append(b, s...) }
	n64(len(nombres))
	n64(6)
	for _, x := range [][2]string{{"general.architecture", m.Motor}, {"general.type", "adapter"}, {"adapter.type", "lora"}, {"general.name", "Anadido"}} {
		texto(x[0])
		n32(8)
		texto(x[1])
	}
	texto("adapter.lora.alpha")
	n32(6)
	n32(math.Float32bits(float32(2 * rango))) // en las carreras de esta red alfa es siempre el doble del rango
	texto("general.quantization_version")
	n32(4)
	n32(2)
	donde := 0
	for _, k := range nombres {
		x, y := ms[k], rePieza.FindStringSubmatch(k)
		texto(fmt.Sprintf("blk.%s.%s.weight.lora_%s", y[1], m.Piezas[y[2]], strings.ToLower(y[3])))
		n32(2)
		n64(x.columnas)
		n64(x.filas)
		n32(deF16)
		n64(donde)
		donde += alinear(2 * x.filas * x.columnas)
	}
	r := make([]byte, 0, alinear(len(b))+ocupa)
	r = append(r, b...)
	r = r[:alinear(len(b))]
	for _, k := range nombres {
		x, y := ms[k], rePieza.FindStringSubmatch(k)
		o := m.orden(y[2], y[3])
		if o != nil && len(o) != map[string]int{"A": x.columnas, "B": x.filas}[y[3]] {
			return nil, fmt.Errorf("no es para este modelo: %q tiene otro tamaño", k)
		}
		ini := len(r)
		for f := range x.filas {
			if o != nil && y[3] == "B" {
				f = o[f]
			}
			for c := range x.columnas {
				if o != nil && y[3] == "A" {
					c = o[c]
				}
				h := AF16(math.Float32frombits(binary.LittleEndian.Uint32(x.datos[4*(f*x.columnas+c):])))
				if h&0x7c00 == 0x7c00 {
					return nil, errors.New("en lo aprendido hay un número que no cabe, o que no lo es")
				}
				r = binary.LittleEndian.AppendUint16(r, h)
			}
		}
		r = r[:ini+alinear(len(r)-ini)]
	}
	return r, nil
}

// alinear redondea hacia arriba a 32 bytes, que es donde empieza cada matriz en el fichero del motor.
func alinear(n int) int { return (n + 31) &^ 31 }

// DePlano escribe lo aprendido como lo escribe la mesa de una carrera (mejora/enjambre/paquetes.py, guardar_copia), a partir de lo que ella enseña: todos los números
// seguidos, de 32 bits, y la forma de cada matriz, que está en los ajustes de la carrera.
func DePlano(formas map[string][2]int, plano []byte) ([]byte, error) {
	nombres := make([]string, 0, len(formas))
	for k := range formas {
		nombres = append(nombres, k)
	}
	slices.Sort(nombres)
	cab, i := []byte(`{"__metadata__":{"format":"pt"}`), 0
	for _, k := range nombres {
		f := formas[k]
		if f[0] < 1 || f[1] < 1 || f[0] > 1<<20 || f[1] > 1<<20 || i > MaxBytes {
			return nil, errNoEs
		}
		n, _ := json.Marshal(k)
		cab = fmt.Appendf(cab, `,%s:{"dtype":"F32","shape":[%d,%d],"data_offsets":[%d,%d]}`, n, f[0], f[1], i, i+4*f[0]*f[1])
		i += 4 * f[0] * f[1]
	}
	cab = append(cab, '}')
	for len(cab)%8 != 0 {
		cab = append(cab, ' ')
	}
	if i != len(plano) || i == 0 {
		return nil, fmt.Errorf("lo aprendido tendría que ocupar %d bytes y ocupa %d", i, len(plano))
	}
	b := slices.Concat(binary.LittleEndian.AppendUint64(nil, uint64(len(cab))), cab, plano)
	_, _, err := leer(b)
	return b, err
}

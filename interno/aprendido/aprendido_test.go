package aprendido

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

func deF16aF32(h uint16) float32 {
	s, e, m := float64(1), int(h>>10&0x1f), float64(h&0x3ff)
	if h&0x8000 != 0 {
		s = -1
	}
	switch e {
	case 0:
		return float32(s * m * math.Pow(2, -24))
	case 0x1f:
		return float32(s * math.Inf(1))
	}
	return float32(s * (1 + m/1024) * math.Pow(2, float64(e-15)))
}

// Redondear a 16 bits sale como en numpy: exacto en los que ya caben, al más cercano en los demás y, en el empate, al par.
func TestRedondeaComoElConversor(t *testing.T) {
	for i := range 1 << 16 {
		h := uint16(i)
		if e, m := h>>10&0x1f, h&0x3ff; e == 0x1f && m != 0 {
			continue
		}
		f := deF16aF32(h)
		if f == 0 && h&0x8000 != 0 {
			f = float32(math.Copysign(0, -1))
		}
		if AF16(f) != h {
			t.Fatalf("%04x → %g → %04x", h, f, AF16(f))
		}
	}
	// Entre dos seguidos, el punto medio va al par, y lo que se mueve un pelo, a su lado.
	for i := range 0x7bff {
		h := uint16(i)
		a, b := float64(deF16aF32(h)), float64(deF16aF32(h+1))
		m := float32((a + b) / 2)
		if q := AF16(m); q != h+h&1 {
			t.Fatalf("el medio de %04x y el siguiente da %04x", h, q)
		}
		if lo, hi := AF16(math.Nextafter32(m, -1)), AF16(math.Nextafter32(m, 1e9)); lo != h || hi != h+1 {
			t.Fatalf("junto al medio de %04x: %04x y %04x", h, lo, hi)
		}
	}
	for f, h := range map[float32]uint16{65504: 0x7bff, 65519.996: 0x7bff, 65520: 0x7c00, 1e30: 0x7c00, -1e30: 0xfc00, 1e-30: 0, 1. / 3: 0x3555} {
		if AF16(f) != h {
			t.Errorf("%g → %04x y toca %04x", f, AF16(f), h)
		}
	}
}

type pieza struct {
	nombre, motor string
	filas, cols   int
	n             []float32
}

func piezas(azar *rand.Rand, rango int) (l []pieza) {
	for capa := range 3 {
		for _, x := range [][2]string{{"self_attn.q_proj", "attn_q"}, {"mlp.gate_proj", "ffn_gate"}} {
			for _, m := range []string{"A", "B"} {
				p := pieza{fmt.Sprintf("base_model.model.model.layers.%d.%s.lora_%s.weight", capa, x[0], m), fmt.Sprintf("blk.%d.%s.weight.lora_%s", capa, x[1], strings.ToLower(m)), rango, 24, nil}
				if m == "B" {
					p.filas, p.cols = 24, rango
				}
				for range p.filas * p.cols {
					p.n = append(p.n, float32(azar.NormFloat64()*0.02))
				}
				l = append(l, p)
			}
		}
	}
	return l
}

func enSafetensors(l []pieza) []byte {
	l = slices.Clone(l)
	slices.SortFunc(l, func(a, b pieza) int { return strings.Compare(a.nombre, b.nombre) })
	cab, datos := map[string]any{"__metadata__": map[string]string{"format": "pt"}}, []byte{}
	for _, p := range l {
		i := len(datos)
		for _, x := range p.n {
			datos = binary.LittleEndian.AppendUint32(datos, math.Float32bits(x))
		}
		cab[p.nombre] = map[string]any{"dtype": "F32", "shape": []int{p.filas, p.cols}, "data_offsets": []int{i, len(datos)}}
	}
	h, _ := json.Marshal(cab)
	return slices.Concat(binary.LittleEndian.AppendUint64(nil, uint64(len(h))), h, datos)
}

func enGGUF(l []pieza, alfa float32, tipo uint32) []byte {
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
		s(p.motor)
		n(uint32(2))
		n(uint64(p.cols))
		n(uint64(p.filas))
		n(tipo)
		n(uint64(len(datos)))
		for _, x := range p.n {
			datos = binary.LittleEndian.AppendUint16(datos, AF16(x))
		}
		datos = append(datos, make([]byte, -len(datos)&31)...)
	}
	b.Write(make([]byte, -b.Len()&31))
	b.Write(datos)
	return b.Bytes()
}

// El fichero del motor tiene que llevar los números de lo aprendido, cada uno en su capa, y sumarlos con la misma fuerza.
func TestElFicheroDelMotorLlevaLoAprendido(t *testing.T) {
	azar := rand.New(rand.NewPCG(1, 2))
	l := piezas(azar, 4)
	st, bueno := enSafetensors(l), enGGUF(l, 8, deF16)
	if err := Iguales(st, bueno); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(st[8+binary.LittleEndian.Uint64(st):])
	if x, err := Huella(st); err != nil || x != hex.EncodeToString(h[:]) {
		t.Error(x, err)
	}
	cambia := func(f func([]pieza)) []byte {
		c := slices.Clone(l)
		for i := range c {
			c[i].n = slices.Clone(c[i].n)
		}
		f(c)
		return enGGUF(c, 8, deF16)
	}
	// El conversor puede cambiar de sitio las filas de una matriz: eso vale.
	if err := Iguales(st, cambia(func(c []pieza) { slices.Reverse(c[1].n) })); err != nil {
		t.Error("no deja cambiar el orden dentro de una matriz:", err)
	}
	for que, b := range map[string][]byte{
		"un número cambiado":     cambia(func(c []pieza) { c[2].n[5] += 0.01 }),
		"dos capas cambiadas":    cambia(func(c []pieza) { c[0].motor, c[4].motor = c[4].motor, c[0].motor }),
		"la mitad A por la B":    cambia(func(c []pieza) { c[0].motor, c[1].motor = c[1].motor, c[0].motor }),
		"falta una matriz":       enGGUF(l[1:], 8, deF16),
		"otra fuerza":            enGGUF(l, 16, deF16),
		"otro formato":           enGGUF(l, 8, 0),
		"cambia otra cosa":       cambia(func(c []pieza) { c[0].motor = "token_embd.weight" }),
		"cortado":                bueno[:len(bueno)-40],
		"cortado en la cabecera": bueno[:90],
		"vacío":                  nil,
		"lo aprendido tal cual":  st,
	} {
		if Iguales(st, b) == nil {
			t.Errorf("vale con %s", que)
		}
	}
	roto := bytes.Replace(st, []byte(`"F32"`), []byte(`"F16"`), 1)
	for que, b := range map[string][]byte{"otro tipo de número": roto, "cortado": st[:len(st)-4], "con algo detrás": append(slices.Clone(st), 0, 0, 0, 0), "vacío": nil, "una cabecera enorme": bytes.Repeat([]byte{255}, 64)} {
		if _, err := Huella(b); err == nil || Iguales(b, bueno) == nil {
			t.Errorf("se admite lo aprendido con %s", que)
		}
	}
}

// Con los ficheros de verdad, si están: RED_APRENDIDO=adapter_model.safetensors RED_APRENDIDO_MOTOR=anadido.gguf [RED_APRENDIDO_HUELLA=…]
func TestRealLoAprendido(t *testing.T) {
	if os.Getenv("RED_APRENDIDO") == "" {
		t.Skip("no hay ficheros de verdad: RED_APRENDIDO y RED_APRENDIDO_MOTOR")
	}
	a, err := os.ReadFile(os.Getenv("RED_APRENDIDO"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := os.ReadFile(os.Getenv("RED_APRENDIDO_MOTOR"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Iguales(a, m); err != nil {
		t.Error(err)
	}
	h, err := Huella(a)
	if q := os.Getenv("RED_APRENDIDO_HUELLA"); err != nil || q != "" && h != q {
		t.Error(h, err)
	}
	t.Log("huella", h)
	m[len(m)-9000] ^= 1
	if Iguales(a, m) == nil {
		t.Error("no nota un número cambiado")
	}
}

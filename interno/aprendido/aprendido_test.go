package aprendido_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"slices"
	"testing"

	"colmena/interno/aprendido"
	"colmena/interno/aprendido/mentira"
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
		if aprendido.AF16(f) != h {
			t.Fatalf("%04x → %g → %04x", h, f, aprendido.AF16(f))
		}
	}
	// Entre dos seguidos, el punto medio va al par, y lo que se mueve un pelo, a su lado.
	for i := range 0x7bff {
		h := uint16(i)
		a, b := float64(deF16aF32(h)), float64(deF16aF32(h+1))
		m := float32((a + b) / 2)
		if q := aprendido.AF16(m); q != h+h&1 {
			t.Fatalf("el medio de %04x y el siguiente da %04x", h, q)
		}
		if lo, hi := aprendido.AF16(math.Nextafter32(m, -1)), aprendido.AF16(math.Nextafter32(m, 1e9)); lo != h || hi != h+1 {
			t.Fatalf("junto al medio de %04x: %04x y %04x", h, lo, hi)
		}
	}
	for f, h := range map[float32]uint16{65504: 0x7bff, 65519.996: 0x7bff, 65520: 0x7c00, 1e30: 0x7c00, -1e30: 0xfc00, 1e-30: 0, 1. / 3: 0x3555} {
		if aprendido.AF16(f) != h {
			t.Errorf("%g → %04x y toca %04x", f, aprendido.AF16(f), h)
		}
	}
}

// El fichero del motor tiene que llevar los números de lo aprendido, cada uno en su capa, y sumarlos con la misma fuerza.
func TestElFicheroDelMotorLlevaLoAprendido(t *testing.T) {
	l := mentira.Piezas(1, 4)
	st, bueno := mentira.EnSafetensors(l), mentira.EnGGUF(l, 8, 1)
	if err := aprendido.Iguales(st, bueno); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(st[8+binary.LittleEndian.Uint64(st):])
	if x, err := aprendido.Huella(st); err != nil || x != hex.EncodeToString(h[:]) {
		t.Error(x, err)
	}
	cambia := func(f func([]mentira.Pieza)) []byte {
		c := slices.Clone(l)
		for i := range c {
			c[i].N = slices.Clone(c[i].N)
		}
		f(c)
		return mentira.EnGGUF(c, 8, 1)
	}
	// El conversor puede cambiar de sitio las filas de una matriz: eso vale.
	if err := aprendido.Iguales(st, cambia(func(c []mentira.Pieza) { slices.Reverse(c[1].N) })); err != nil {
		t.Error("no deja cambiar el orden dentro de una matriz:", err)
	}
	for que, b := range map[string][]byte{
		"un número cambiado":     cambia(func(c []mentira.Pieza) { c[2].N[5] += 0.01 }),
		"dos capas cambiadas":    cambia(func(c []mentira.Pieza) { c[0].Motor, c[4].Motor = c[4].Motor, c[0].Motor }),
		"la mitad A por la B":    cambia(func(c []mentira.Pieza) { c[0].Motor, c[1].Motor = c[1].Motor, c[0].Motor }),
		"falta una matriz":       mentira.EnGGUF(l[1:], 8, 1),
		"otra fuerza":            mentira.EnGGUF(l, 16, 1),
		"otro formato":           mentira.EnGGUF(l, 8, 0),
		"cambia otra cosa":       cambia(func(c []mentira.Pieza) { c[0].Motor = "token_embd.weight" }),
		"cortado":                bueno[:len(bueno)-40],
		"cortado en la cabecera": bueno[:90],
		"vacío":                  nil,
		"lo aprendido tal cual":  st,
	} {
		if aprendido.Iguales(st, b) == nil {
			t.Errorf("vale con %s", que)
		}
	}
	roto := bytes.Replace(st, []byte(`"F32"`), []byte(`"F16"`), 1)
	for que, b := range map[string][]byte{"otro tipo de número": roto, "cortado": st[:len(st)-4], "con algo detrás": append(slices.Clone(st), 0, 0, 0, 0), "vacío": nil, "una cabecera enorme": bytes.Repeat([]byte{255}, 64)} {
		if _, err := aprendido.Huella(b); err == nil || aprendido.Iguales(b, bueno) == nil {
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
	if err := aprendido.Iguales(a, m); err != nil {
		t.Error(err)
	}
	h, err := aprendido.Huella(a)
	if q := os.Getenv("RED_APRENDIDO_HUELLA"); err != nil || q != "" && h != q {
		t.Error(h, err)
	}
	t.Log("huella", h)
	m[len(m)-9000] ^= 1
	if aprendido.Iguales(a, m) == nil {
		t.Error("no nota un número cambiado")
	}
}

package libro_test

import (
	"math/rand"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// mutar cambia un texto al azar: bytes sueltos, trozos repetidos, cortes y cifras enormes.
func mutar(g *rand.Rand, b []byte) []byte {
	b = append([]byte(nil), b...)
	for range 1 + g.Intn(4) {
		if len(b) < 4 {
			return append(b, byte(g.Intn(256)))
		}
		i, j := g.Intn(len(b)), g.Intn(len(b))
		if i > j {
			i, j = j, i
		}
		switch g.Intn(6) {
		case 0:
			b[i] = byte(g.Intn(256))
		case 1:
			b = append(b[:i], b[j:]...)
		case 2:
			j = min(j, i+200)
			b = append(b[:j:j], append(append([]byte(nil), b[i:j]...), b[j:]...)...)
		case 3:
			b = append(b[:i:i], append([]byte("99999999999999999999999"), b[i:]...)...)
		case 4:
			b[i], b[j] = b[j], b[i]
		case 5:
			b = append(b[:i:i], append([]byte([]string{"null", "{}", "[]", "\"\"", "-1", "1e9", "\n", " "}[g.Intn(8)]), b[i:]...)...)
		}
	}
	return b
}

// Miles de mensajes y resúmenes estropeados al azar, siempre los mismos. Ninguno puede tirar el programa,
// y lo que se acepte debe poder contarse sin error.
func TestEstropeadosAlAzar(t *testing.T) {
	r := nueva(t)
	n := r.Nodo("n")
	desde, _ := r.Reglas.Turnos(0)
	o := r.Leer(n.Recibo(desde, 1))
	k, err := r.Reglas.Cerrar(azaroso(t, r, 3).entrada())
	if err != nil {
		t.Fatal(err)
	}
	g := rand.New(rand.NewSource(11))
	var modelos []tipos.Sobre
	modelos = append(modelos, n.Alta(desde, 1), n.Recibo(desde, 1), r.Repaso(n.K, tipos.TDictamen, o, 0, 0, libro.Bien))
	t0 := time.Now()
	aceptados := 0
	for i := range 6000 {
		m := modelos[i%len(modelos)]
		b, _ := sobre.B64.DecodeString(m.C)
		s, err := sobre.CerrarBytes(n.K, m.T, mutar(g, b))
		if err != nil {
			t.Fatal(err)
		}
		if x, err := r.Reglas.Leer(s); err == nil {
			aceptados++
			e := &escena{t: t, r: r}
			e.objeto(x)
			e.cerrar()
		}
		if s, err := libro.LeerResumen(mutar(g, k.Resumen)); err == nil {
			s.Raiz()
		}
	}
	t.Logf("6.000 mensajes y 6.000 resúmenes estropeados en %v; %d mensajes seguían siendo aceptables", time.Since(t0).Round(time.Millisecond), aceptados)
}

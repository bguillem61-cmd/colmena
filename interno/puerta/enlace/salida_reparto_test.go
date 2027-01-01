package enlace

import (
	"net/netip"
	"testing"
)

// Quien pide respuestas grandes y no las lee solo se quita el sitio a sí mismo. Una persona tiene dos o tres redes de internet, la de su casa y la de su teléfono: con ellas no puede dejar sin las suyas a todos los que
// entran por esa puerta.
func TestQuienNoLeeNoDejaSinNadaALosDemas(t *testing.T) {
	var s Salida
	red := func(i int) netip.Prefix {
		return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
	}
	var sueltan []func()
	llena := func(redes ...int) {
		for _, n := range []int64{8 << 20, 1 << 20, 100 << 10} { // lo que quepa, de mayor a menor
			for _, i := range redes {
				for {
					soltar, cabe := s.Coger(red(i), n)
					if !cabe {
						break
					}
					sueltan = append(sueltan, soltar)
				}
			}
		}
	}
	llena(1, 2, 3, 4)
	otros := 0
	for i := range 40 { // otras cuarenta, cada una con lo que tiene que repasar un ordenador
		if soltar, cabe := s.Coger(red(100+i), 700<<10); cabe {
			otros++
			sueltan = append(sueltan, soltar)
		}
	}
	if otros < 40 {
		t.Errorf("con cuatro redes que no leen, de otras cuarenta solo %d reciben lo suyo", otros)
	}
	if s.total > sinLeerTotal {
		t.Errorf("ocupan %d MB", s.total>>20)
	}
	for _, f := range sueltan {
		f()
	}
	if s.total != 0 || len(s.de) != 0 {
		t.Errorf("quedan %d bytes apuntados, de %d redes", s.total, len(s.de))
	}
	if _, cabe := s.Coger(red(1), 200<<20); !cabe {
		t.Error("una sola cabe siempre")
	}
}

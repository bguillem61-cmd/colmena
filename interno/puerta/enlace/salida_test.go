package enlace

import (
	"net/netip"
	"testing"
)

func TestSitioParaLoQueNoSeLee(t *testing.T) {
	var s Salida
	una, otra := netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("198.51.100.0/24")
	var suelta []func()
	coge := func(o netip.Prefix, n int64) bool {
		f, cabe := s.Coger(o, n)
		if cabe {
			suelta = append(suelta, f)
		}
		return cabe
	}
	if !coge(una, 200<<20) || coge(una, 1<<20) || coge(otra, 1<<20) || !coge(otra, 1<<10) {
		t.Error("una muy grande cabe si no hay otra, y entonces solo caben las chicas")
	}
	suelta[0]()
	suelta = suelta[1:]
	for range 32 {
		if !coge(una, 1<<20) {
			t.Error("no caben 32 MB de una misma red")
		}
	}
	if coge(una, 1<<20) || !coge(otra, 1<<20) {
		t.Error("lo que no lee una red le quita el sitio a otra")
	}
	for _, f := range suelta {
		f()
	}
	if s.total != 0 || len(s.de) != 0 {
		t.Error("no se suelta todo: ", s.total, s.de)
	}
}

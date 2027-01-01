package carreras

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"colmena/interno/puerta/enlace"
)

// Los puestos se copian unos a otros los registros con los que pagan, y las listas de una semana de verdad son megas. Aunque unos desconocidos llenen con lo que no leen el sitio de las respuestas grandes, ellos reciben las
// suyas; los demás, que vuelvan luego.
func TestLosPuestosNoEsperanDetrasDeQuienNoLee(t *testing.T) {
	var sueltan []func()
	defer func() {
		for _, f := range sueltan {
			f()
		}
	}()
	for i := range 200 {
		for {
			soltar, cabe := enlace.SinLeer.Coger(netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24), 2<<20)
			if !cabe {
				break
			}
			sueltan = append(sueltan, soltar)
		}
	}
	pide := func(deLaRed bool) int {
		r := httptest.NewRequest("GET", "/v1/carrera/x/apuntes", nil)
		r.RemoteAddr = "9.8.7.6:1234"
		if deLaRed {
			r = r.WithContext(enlace.ComoDeLaRed(r.Context()))
		}
		w := httptest.NewRecorder()
		responder(w, r, http.StatusOK, map[string]string{"apuntes": strings.Repeat("a", 4<<20)})
		return w.Code
	}
	if n := pide(false); n != http.StatusServiceUnavailable {
		t.Fatalf("la prueba no ha llenado el sitio: %d", n)
	}
	if n := pide(true); n != http.StatusOK {
		t.Errorf("a un puesto le contesta %d", n)
	}
}

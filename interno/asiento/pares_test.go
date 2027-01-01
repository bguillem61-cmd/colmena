package asiento

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"colmena/interno/puerta/enlace"
)

// atascado es quien pide algo grande y no lo lee: la escritura no acaba hasta que se suelta.
type atascado struct {
	*httptest.ResponseRecorder
	escribe, suelta chan struct{}
}

func (a atascado) Write(b []byte) (int, error) {
	a.escribe <- struct{}{}
	<-a.suelta
	return a.ResponseRecorder.Write(b)
}

// Lo que pide otro puesto no espera detrás de unos desconocidos que ocupan los sitios de lo grande.
func TestLoDeOtroPuestoNoEsperaDetrasDeDesconocidos(t *testing.T) {
	b := nuevoBanco(t)
	a := b.as[0]
	a.pares = enlace.NuevosServidores(func() []string { return []string{"https://9.8.7.6/a2"} })
	h := a.Rutas()
	pide := func(w http.ResponseWriter, de string) {
		r := httptest.NewRequest("GET", "/v1/altas", nil)
		r.RemoteAddr = de + ":1234"
		h.ServeHTTP(w, r)
	}
	suelta := make(chan struct{})
	hechos := make(chan struct{})
	for range 2 {
		w := atascado{httptest.NewRecorder(), make(chan struct{}, 9), suelta}
		go func() { pide(w, "5.6.7.8"); hechos <- struct{}{} }()
		<-w.escribe
	}
	defer func() { close(suelta); <-hechos; <-hechos }()
	for de, quiero := range map[string]int{"5.6.7.9": http.StatusServiceUnavailable, "9.8.7.6": http.StatusOK, "127.0.0.1": http.StatusOK} {
		w := httptest.NewRecorder()
		if pide(w, de); w.Code != quiero {
			t.Errorf("a %s le contesta %d", de, w.Code)
		}
	}
}

package enlace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"colmena/interno/azar"
)

// firmaMillon es la de la ronda un millón de drand, y firmaOtra, la misma con un bit cambiado.
const (
	firmaMillon = "83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe72"
	firmaOtra   = "83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe73"
)

// sinDrand es el azar de quien no llega a drand.
type sinDrand struct{}

func (sinDrand) Pedir(context.Context, uint64) (azar.Valor, error) {
	return azar.Valor{}, errors.New("no llego a drand")
}

// Quien enseña en casa y no llega a drand consigue el azar público de una puerta, y no tiene que fiarse de ella: la ronda va firmada. Una que da otra cosa no cuela, y se pregunta a la siguiente.
func TestElAzarTambienLoDanLasPuertas(t *testing.T) {
	puerta := func(da string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/azar/1000000" && r.URL.Path != "/v1/azar/1000001" || da == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"round":1000000,"signature":"%s"}`, da)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	buena, no, miente, rara := puerta(firmaMillon), puerta(""), puerta(firmaOtra), puerta("zz")
	de := func(f azar.Fuente, puertas ...string) ConPuertas {
		return ConPuertas{Azar: f, HTTP: NuevoHTTP(true), Puertas: func() []string { return puertas }}
	}
	if v, err := de(sinDrand{}, no, miente, rara, buena+"/").Pedir(t.Context(), 1_000_000); err != nil || v.Ronda != 1_000_000 || fmt.Sprintf("%x", v.Firma) != firmaMillon || v.Azar == [32]byte{} {
		t.Errorf("de la puerta buena: %+v %v", v, err)
	}
	for que, c := range map[string]ConPuertas{"ninguna": de(sinDrand{}), "una que miente": de(sinDrand{}, miente), "una que no lo da": de(sinDrand{}, no)} {
		if v, err := c.Pedir(t.Context(), 1_000_000); err == nil || v.Azar != [32]byte{} {
			t.Errorf("con %s: %+v", que, v)
		}
	}
	if v, err := de(sinDrand{}, buena).Pedir(t.Context(), 1_000_001); err == nil {
		t.Errorf("la firma de una ronda no vale para otra: %+v", v)
	}
	// Con drand, las puertas no hacen falta.
	d := azar.Nuevo()
	d.URLs = []string{buena + "/v1/azar/%d"}
	if v, err := de(d, miente).Pedir(t.Context(), 1_000_000); err != nil || v.Ronda != 1_000_000 {
		t.Errorf("sin puertas que lo den: %+v %v", v, err)
	}
}

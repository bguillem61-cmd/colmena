package simulacro

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
)

func poner(t *testing.T, a *Averia, tipo string) {
	t.Helper()
	if tipo == "" {
		os.Remove(a.Ruta)
	} else if err := os.WriteFile(a.Ruta, []byte(Texto(tipo, time.Now().Unix()+60)), 0o600); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.visto = time.Time{}
	a.mu.Unlock()
}

// Con el azar público de verdad. Sin conexión, la prueba se salta y lo dice.
func TestAzarRealConAverias(t *testing.T) {
	a := Nueva(filepath.Join(t.TempDir(), "simulacro"))
	pedir := func(ronda uint64) error {
		d := azar.Nuevo() // sin memoria: cada vez pregunta de nuevo
		d.HTTP.Transport = a.Azar(d.HTTP.Transport)
		ctx, fin := context.WithTimeout(context.Background(), 25*time.Second)
		defer fin()
		_, err := d.Pedir(ctx, ronda)
		return err
	}
	r := azar.Ronda(time.Now().Unix()) - 50
	if err := pedir(r); err != nil {
		t.Skipf("sin conexión con el azar público: %v", err)
	}
	for _, x := range []struct{ tipo, dice string }{{SinAzar, "simulacro"}, {AzarFalso, ""}, {AzarViejo, ""}} {
		poner(t, a, x.tipo)
		err := pedir(r)
		if err == nil || !strings.Contains(err.Error(), x.dice) {
			t.Fatalf("%s: debía rechazarse y dio %v", x.tipo, err)
		}
		t.Logf("%s rechazado: %v", x.tipo, err)
	}
	poner(t, a, "")
	if err := pedir(r); err != nil {
		t.Fatalf("al terminar la avería debe volver solo: %v", err)
	}
}

func TestCadena(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"id":1,"result":"0xa4b1"}`)) }))
	defer s.Close()
	a := Nueva(filepath.Join(t.TempDir(), "simulacro"))
	c := &http.Client{Transport: a.Cadena(nil, strings.TrimPrefix(s.URL, "http://"))}
	leer := func() string {
		r, err := c.Get(s.URL)
		if err != nil {
			return "error"
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	for tipo, espera := range map[string]string{"": `{"id":1,"result":"0xa4b1"}`, CadenaMentirosa: `{"id":1,"result":"0xa4b2"}`, SinCadena: "error"} {
		poner(t, a, tipo)
		if x := leer(); x != espera {
			t.Fatalf("%q: %s", tipo, x)
		}
	}
}

// Si el cuidador o la máquina se paran durante una avería, el fichero se queda: pasada su hora ya no rompe nada.
func TestTerminaSolaAunqueElFicheroSiga(t *testing.T) {
	a := Nueva(filepath.Join(t.TempDir(), "simulacro"))
	ahora := time.Now().Unix()
	for texto, espera := range map[string]string{
		Texto(SinCadena, ahora+60): SinCadena,
		Texto(SinCadena, ahora-1):  "",
		SinCadena:                  "", // sin hora de fin no hay avería
		"":                         "",
	} {
		if err := os.WriteFile(a.Ruta, []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
		a.visto = time.Time{}
		if x := a.Tipo(); x != espera {
			t.Errorf("%q: sale %q y debía ser %q", texto, x, espera)
		}
	}
}

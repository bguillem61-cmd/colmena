package descarga

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// deMentira contesta lo mismo a todo, sin salir a ninguna parte, y dice si es de una red de prueba.
type deMentira struct {
	da     []byte
	prueba bool
	pide   []string
}

func (d *deMentira) SinCertificado() bool { return d.prueba }
func (d *deMentira) RoundTrip(r *http.Request) (*http.Response, error) {
	d.pide = append(d.pide, r.URL.String())
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(d.da)), ContentLength: int64(len(d.da)), Request: r}, nil
}

func resumen(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// En una red de prueba las puertas pueden no tener certificado: lo aprendido se baja igual, comprobando su sha256. En las demás, solo por https. Quién es quién lo dice el cliente HTTP de cada red.
func TestSinCertificadoSoloEnPruebas(t *testing.T) {
	bueno := []byte("lo aprendido")
	man := tipos.Manifiesto{Parche: &tipos.Parche{Archivo: "red-1.gguf", Sha256: resumen(bueno), Bytes: int64(len(bueno)), Fuentes: []string{"http://203.0.113.7:8080/v1/ficheros/" + resumen(bueno)}}}
	for _, x := range []struct {
		da     []byte
		prueba bool
		sale   bool
	}{{bueno, true, true}, {[]byte("otra cosa !!"), true, false}, {bueno, false, false}} {
		d := &deMentira{da: x.da, prueba: x.prueba}
		datos := t.TempDir()
		ruta, err := ParcheDe(context.Background(), &http.Client{Transport: d}, datos, man, nil, nil)
		if (err == nil) != x.sale {
			t.Errorf("de prueba %v: %q %v", x.prueba, ruta, err)
		}
		if !x.prueba && (len(d.pide) > 0 || err == nil || !strings.Contains(err.Error(), "solo se admiten direcciones https")) {
			t.Errorf("en una red de verdad ha llegado a pedir %v: %v", d.pide, err)
		}
	}
	if sinCertificado(enlace.NuevoHTTP(false)) || !sinCertificado(enlace.NuevoHTTP(true)) || sinCertificado(nuevoHTTP()) || sinCertificado(nil) {
		t.Error("el cliente de cada red no dice lo que es")
	}
}

// Lo que ya guarda otra pieza de este ordenador no se baja: se coge de ahí si es justo ese fichero, y si no, nada.
func TestDeAqui(t *testing.T) {
	datos, guarda, b := t.TempDir(), t.TempDir(), []byte("lo aprendido")
	sha := resumen(b)
	pon := func(n string, b []byte) {
		if err := os.WriteFile(filepath.Join(guarda, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	coge := func() bool {
		return DeAqui(t.Context(), datos, "red-1.gguf", sha, int64(len(b)), filepath.Join(guarda, "no-esta"), guarda)
	}
	ruta := filepath.Join(CarpetaModelos(datos), "red-1.gguf")
	pon(sha+".gguf", []byte("lo estropeado"))
	if _, err := os.Stat(ruta); coge() || err == nil {
		t.Fatal("coge un fichero que no es")
	}
	pon(sha+".gguf", b)
	if !coge() {
		t.Fatal("no lo coge")
	}
	os.RemoveAll(guarda) // aunque quien lo guardaba lo borre
	if x, err := os.ReadFile(ruta); err != nil || !bytes.Equal(x, b) {
		t.Fatal(string(x), err)
	}
	if l, _ := os.ReadDir(CarpetaModelos(datos)); len(l) != 1 {
		t.Error("deja restos", l)
	}
}

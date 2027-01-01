package carreras

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"colmena/interno/aprendido"
	"colmena/interno/premios"
)

// La huella de lo aprendido son solo sus números. Una mesa de cualquiera puede dar a cada puesto los buenos con otra cabecera: si se guardaran tal como vienen, cada uno examinaría un fichero distinto, y no habría
// nota, tampoco de la IA de la red. Lo que diga la cabecera da igual: el fichero se vuelve a escribir con la forma que dicen los ajustes de la carrera.
func TestLoAprendidoSeEscribeDeUnaSolaForma(t *testing.T) {
	formas, plano := map[string][2]int{"m.layers.0.x.lora_A.weight": {2, 3}, "m.layers.0.x.lora_B.weight": {3, 2}}, bytes.Repeat([]byte{1, 2, 3, 4}, 12)
	bueno, err := aprendido.DePlano(formas, plano)
	if err != nil {
		t.Fatal(err)
	}
	x := sha256.Sum256(plano)
	h := Hasta{Conf: premios.Conf{ID: strings.Repeat("a", 64)}, Paso: 1, Visto: Visto{Huella: hex.EncodeToString(x[:])}, formas: formas}
	n := binary.LittleEndian.Uint64(bueno)
	for que, cambia := range map[string]func(cab string) string{
		"igual": func(c string) string { return c },
		"con algo de más": func(c string) string {
			return strings.Replace(c, `"format":"pt"`, `"format":"pt","para":"el puesto 3"`, 1)
		},
		"con espacios": func(c string) string { return strings.ReplaceAll(c, ",", " , ") },
		"con las matrices giradas": func(c string) string {
			return strings.NewReplacer("[2,3]", "[3,2]", "[3,2]", "[2,3]").Replace(c)
		},
	} {
		cab := cambia(string(bueno[8 : 8+n]))
		otro := append(append(binary.LittleEndian.AppendUint64(nil, uint64(len(cab))), cab...), plano...)
		mesa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/fichero" {
				http.NotFound(w, r)
				return
			}
			w.Write(otro)
		}))
		if b, err := h.DeMesa(t.Context(), ClienteDeMesas(true), mesa.URL); err != nil || !bytes.Equal(b, bueno) {
			t.Errorf("%s: no sale el mismo fichero (%v)", que, err)
		}
		mesa.Close()
	}
}

package carreras

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"testing"
)

// Con una mesa de verdad: lo que da ella, y lo mismo escrito con otra cabecera, acaba siendo aquí el mismo fichero.
func TestLoAprendidoDeUnaMesaDeVerdad(t *testing.T) {
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), pythonDeVerdad(t, mejora), "-c", unaSemana, t.TempDir(), mejora, "0")
	entra, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	sale, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { entra.Close(); c.Wait() }()
	var x mesaDeVerdad
	if err := json.NewDecoder(sale).Decode(&x); err != nil {
		t.Fatal(err)
	}
	g := guarda(t, &comprobadorFalso{}, func(y *Config) { y.Mesas = mesas(x.URL) })
	g.Paso(t.Context())
	h, err := g.HastaDe(x.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.DeMesa(t.Context(), http.DefaultClient, x.URL)
	if err != nil || h.Es(b) != nil {
		t.Fatal("la mesa no da lo que ha aprendido:", err)
	}
	n := binary.LittleEndian.Uint64(b)
	otro := binary.LittleEndian.AppendUint64(nil, n+1)
	otro = append(append(append(otro, b[8:8+n]...), ' '), b[8+n:]...)
	if z, err := h.Limpio(otro); err != nil || h.Es(otro) != nil || !bytes.Equal(z, b) {
		t.Errorf("con otra cabecera sale otro fichero: %v", err)
	}
}

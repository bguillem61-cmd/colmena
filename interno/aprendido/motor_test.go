package aprendido_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"

	"colmena/interno/aprendido"
	"colmena/interno/sobre"
)

// Con los ficheros de verdad, si están: el que se publicó salió del conversor de llama.cpp, y el de aquí tiene que ser el mismo, byte a byte.
//
//	RED_APRENDIDO=adapter_model.safetensors RED_APRENDIDO_MOTOR=anadido.gguf [RED_APRENDIDO_ORIGEN=https://huggingface.co/Qwen/Qwen3.6-35B-A3B]
func TestRealSaleElMismoFicheroQueDelConversor(t *testing.T) {
	if os.Getenv("RED_APRENDIDO") == "" {
		t.Skip("no hay ficheros de verdad: RED_APRENDIDO y RED_APRENDIDO_MOTOR")
	}
	sabe, err := os.ReadFile(os.Getenv("RED_APRENDIDO"))
	if err != nil {
		t.Fatal(err)
	}
	motor, err := os.ReadFile(os.Getenv("RED_APRENDIDO_MOTOR"))
	if err != nil {
		t.Fatal(err)
	}
	origen := os.Getenv("RED_APRENDIDO_ORIGEN")
	if origen == "" {
		origen = "https://huggingface.co/Qwen/Qwen3.6-35B-A3B"
	}
	m, err := aprendido.DeOrigen(origen)
	if err != nil {
		t.Fatal(err)
	}
	b, err := aprendido.EnMotor(sabe, m)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, motor) {
		i := 0
		for i < min(len(b), len(motor)) && b[i] == motor[i] {
			i++
		}
		t.Fatalf("salen %d bytes, sha256 %s, y el del conversor tiene %d, sha256 %s; el primero distinto es el %d", len(b), sobre.ID(b), len(motor), sobre.ID(motor), i)
	}
	t.Logf("%d bytes, sha256 %s", len(b), sobre.ID(b))
	// Y de lo que enseña una mesa sale el mismo fichero que guarda ella.
	n := binary.LittleEndian.Uint64(sabe)
	var cab map[string]json.RawMessage
	json.Unmarshal(sabe[8:8+n], &cab)
	delete(cab, "__metadata__")
	formas := map[string][2]int{}
	for k, x := range cab {
		var y struct{ Shape [2]int }
		json.Unmarshal(x, &y)
		formas[k] = y.Shape
	}
	if otra, err := aprendido.DePlano(formas, sabe[8+n:]); err != nil || !bytes.Equal(otra, sabe) {
		t.Errorf("lo aprendido, escrito aquí, no es igual que el de la mesa: %v", err)
	}
}

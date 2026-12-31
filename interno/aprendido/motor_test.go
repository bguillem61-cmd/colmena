package aprendido_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"colmena/interno/aprendido"
	"colmena/interno/aprendido/mentira"
	"colmena/interno/sobre"
)

// Un añadido con todas las clases de piezas, para el modelo minúsculo. El sha256 del fichero del motor lo dio convert_lora_to_gguf.py de llama.cpp b13368: así se nota cualquier
// cambio sin tener delante ni el conversor ni los ficheros de verdad. Para repetirlo, con RED_ESCRIBE=CARPETA se escribe adapter_model.safetensors, y se le da a
// mejora/entrenar/convertir.py con el config.json de diminuto.config_qwen35(capas=4), rango 16 y alfa 32.
func TestTodasLasPiezasComoElConversor(t *testing.T) {
	const deAntes, delMotor = "137008936f5323b94c99f0e387b74d547049206dad48e5e013c7bcc58d2ff85a", "60aae9a5e64e0880bb74bc49a937b5d1ef6b6e8d4a789d043584e36c4d42b384"
	var l []mentira.Pieza
	pon := func(capa int, pieza string, entra, sale int) {
		for _, m := range []struct {
			mitad       string
			filas, cols int
		}{{"A", 16, entra}, {"B", sale, 16}} {
			p := mentira.Pieza{Nombre: fmt.Sprintf("base_model.model.model.layers.%d.%s.lora_%s.weight", capa, pieza, m.mitad), Filas: m.filas, Cols: m.cols}
			for i := range m.filas * m.cols {
				// Números de todos los tamaños que caben en 16 bits, y los que caen justo entre dos.
				x := float32((i*7919+len(l)*31)%4099-2049) / 2048
				p.N = append(p.N, x/float32(int(1)<<(i%23)))
			}
			l = append(l, p)
		}
	}
	for capa := range 4 {
		if capa < 3 {
			pon(capa, "linear_attn.in_proj_qkv", 64, 2*2*16+4*16)
			pon(capa, "linear_attn.in_proj_z", 64, 4*16)
			pon(capa, "linear_attn.out_proj", 4*16, 64)
		} else {
			pon(capa, "self_attn.q_proj", 64, 4*64)
			pon(capa, "self_attn.k_proj", 64, 2*64)
			pon(capa, "self_attn.v_proj", 64, 2*64)
			pon(capa, "self_attn.o_proj", 4*64, 64)
		}
		pon(capa, "mlp.gate_proj", 64, 128)
		pon(capa, "mlp.up_proj", 64, 128)
		pon(capa, "mlp.down_proj", 128, 64)
	}
	sabe := mentira.EnSafetensors(l)
	if d := os.Getenv("RED_ESCRIBE"); d != "" {
		if err := os.WriteFile(d+"/adapter_model.safetensors", sabe, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := aprendido.DeOrigen(mentira.Origen)
	if err != nil {
		t.Fatal(err)
	}
	b, err := aprendido.EnMotor(sabe, m)
	if err != nil {
		t.Fatal(err)
	}
	if sobre.ID(sabe) != deAntes || sobre.ID(b) != delMotor {
		t.Errorf("de %s sale %s, y el conversor saca %s de %s", sobre.ID(sabe), sobre.ID(b), delMotor, deAntes)
	}
}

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

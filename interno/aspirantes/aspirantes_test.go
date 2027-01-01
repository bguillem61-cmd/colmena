package aspirantes

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// La del modelo grande la escribió el programa en Python: los dos tienen que leer y escribir los mismos bytes.
func TestLeer(t *testing.T) {
	b, err := os.ReadFile("../../mejora/datos/aspirantes/qwen3.6-35b-a3b.json")
	if err != nil {
		t.Fatal(err)
	}
	a, err := Leer(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Fichero(), b) || a.Practica()["palindrome_generation"][1] != 6 {
		t.Fatal("no sale lo mismo que se leyó")
	}
	if m, err := a.Modelo(); err != nil || m.Modelo.Licencia != "Apache-2.0" {
		t.Fatal(m.Modelo.Licencia, err)
	}
	for que, cambio := range map[string][2]string{
		"un espacio de más":        {`{"v":1,`, `{"v":1, `},
		"otro orden":               {`"nombre":"Qwen3.6 de 35.000 millones","manifiesto"`, `"manifiesto":"x","nombre"`},
		"una licencia cerrada":     {`\"licencia\": \"Apache-2.0\"`, `\"licencia\": \"Llama\"`},
		"un modelo desconocido":    {`Qwen/Qwen3.6-35B-A3B\"`, `Qwen/Qwen9-35B-A3B\"`},
		"una tarea sin niveles":    {`\"power_function\":[10,11,12,13]`, `\"power_function\":[]`},
		"niveles desordenados":     {`[10,11,12,13]`, `[11,10,12,13]`},
		"sin receta":               {`"receta":"58dc8dca`, `"receta":"zzzzzzzz`},
		"no dice qué hace falta":   {`"tarjeta_gb":24`, `"tarjeta_gb":0`},
		"una letra que no se ve":   {`Qwen3.6 de`, "Qwen3.6\u2028de"},
		"una dirección sin cifrar": {`https://huggingface.co/unsloth`, `http://huggingface.co/unsloth`},
		"practica lo reservado":    {`\"power_function\":[10,11,12,13]`, `\"quantum_lock\":[1]`},
	} {
		x := strings.Replace(string(b), cambio[0], cambio[1], 1)
		if x == string(b) {
			t.Fatalf("%s: la prueba no cambia nada", que)
		}
		if _, err := Leer([]byte(x)); err == nil {
			t.Errorf("%s: la da por buena", que)
		}
	}
}

// Las que trae el programa. La grande es la IA de siempre: su receta es la que ya paga la red.
func TestDentro(t *testing.T) {
	l := Dentro().Todas()
	if len(l) != 2 || l[0].ID > l[1].ID {
		t.Fatal(l)
	}
	b, err := os.ReadFile("../../mejora/datos/grande/receta.json")
	if err != nil {
		t.Fatal(err)
	}
	grande, ok := Dentro().De("74b4eae99485d08299b848fb947279deb75bb2870d12fa77f498083a1d0104d9")
	if !ok || !strings.Contains(string(b), `"receta": "`+grande.Receta+`"`) || !strings.Contains(string(b), `"vocabulario": "`+grande.Vocabulario+`"`) {
		t.Fatal("la del modelo grande no lleva la receta que paga la red")
	}
}

// La lista de lo que solo se examina es la misma en los dos programas. Que sea la del gimnasio lo mira mejora/pruebas/test_aspirantes.py.
func TestLasReservadasSonLasMismas(t *testing.T) {
	b, err := os.ReadFile("../../mejora/aspirantes.py")
	if err != nil {
		t.Fatal(err)
	}
	if quiero := `RESERVADAS = ("` + strings.Join(reservadas, `", "`) + `")`; !strings.Contains(string(b), quiero) {
		t.Error("en mejora/aspirantes.py no está ", quiero)
	}
}

// Quien presenta una solo elige unos pocos ajustes de sus carreras, y con un tope. Volver a fabricar sus ejercicios lo hacen todos los puestos: con mil millones no les cabrían en la memoria.
func TestLosAjustesQueSeEligen(t *testing.T) {
	a := Dentro()[1]
	b := string(a.Fichero())
	con := func(x [2]string) error {
		y := strings.Replace(b, x[0], x[1], 1)
		if y == b {
			t.Fatal("la prueba no cambia nada:", x[0])
		}
		_, err := Leer([]byte(y))
		return err
	}
	for _, x := range [][2]string{{`\"r\":16`, `\"r\":32`}, {`\"max_fichas\":2048`, `\"max_fichas\":512`}, {`\"lr\":0.0001`, `\"lr\":1e-05`}, {`\"ejercicios\":24000`, `\"ejercicios\":3000`}, {`\"formato\":\"q4\"`, `\"formato\":\"fp8\"`}} {
		if err := con(x); err != nil {
			t.Errorf("no deja elegir %s: %v", x[1], err)
		}
	}
	for _, x := range [][2]string{{`\"coseno_min\":0.7`, `\"coseno_min\":0.0`}, {`\"repasar_cada\":2`, `\"repasar_cada\":1000000000`}, {`\"ejercicios\":24000`, `\"ejercicios\":1000000000`}, {`\"ejercicios\":24000`, `\"ejercicios\":24001`},
		{`{\"azar\":\"drand\"}`, `{\"azar\":\"drand\",\"sin_repasar\":999}`}, {`\"azar\":\"drand\"`, `\"azar\":\"falso:x:1\"`}, {`\"max_fichas\":2048`, `\"max_fichas\":4096`}, {`\"max_fichas\":2048`, `\"max_fichas\":256`}, {`\"lr\":0.0001`, `\"lr\":1`},
		{`\"respuestas\":8`, `\"respuestas\":64`}, {`\"repasar_cada\":2`, `\"repasar_cada\":2,\"notas_min\":0.0`}, {`{\"ajustes\":{`, `{ \"ajustes\":{`}} {
		if con(x) == nil {
			t.Errorf("deja elegir %s", x[1])
		}
	}
	// Los modelos minúsculos de las pruebas van con otros ajustes, pero de esos nadie puede hacer pasar uno de verdad.
	grande := strings.Replace(b, `\"coseno_min\":0.7`, `\"coseno_min\":0.0`, 1)
	m, _ := a.Modelo()
	if grande = strings.Replace(grande, `\"origen\": \"`+m.Modelo.Origen, `\"origen\": \"solo-pruebas`, 1); !strings.Contains(grande, "solo-pruebas") {
		t.Fatal("la prueba no cambia nada")
	}
	if _, err := Leer([]byte(grande)); err == nil {
		t.Error("a un modelo grande le basta con decir que es de pruebas")
	}
	py, err := os.ReadFile("../../mejora/aspirantes.py")
	if err != nil || !strings.Contains(string(py), "SERIE = re.compile(r'''"+serieDeTodas+"''')") {
		t.Error("el programa en Python no mira lo mismo", err)
	}
}

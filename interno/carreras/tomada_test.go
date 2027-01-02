package carreras

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"colmena/interno/premios"
)

// tomadas escribe, con las reglas de la carrera, una de la que se van todos y que toma una cuenta con su solo voto.
const tomadas = `
import json, sys
from pathlib import Path
d, mejora = Path(sys.argv[1]), Path(sys.argv[2])
sys.path[:0] = [str(mejora), str(mejora / "enjambre/pruebas"), str(mejora / "entrenar/pruebas")]
import relevistas as rv
from enjambre import cuentas as cu
from test_relevo import cadena_a_mano
carpeta, mesa = rv.crear(d, segundos=1.0, relevo={"espera_larga": 5.0, "desde": 0, "joven": 10})
k = [cu.Cuenta.nueva() for _ in range(5)]
cad, paso, relevo = cadena_a_mano(json.loads((carpeta / "mesa.json").read_text()), mesa)
for _ in range(12):
    paso(k, repasan=True)
relevo(k[:1], k[0], ms=6000)
pocos = cad.ms
paso(k[:1], quien=k[0], repasan=True, claves=k)
(carpeta / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in cad.es))
rv.vocabulario(d / "v.json")
print(json.dumps({"carpeta": str(carpeta), "pocos": pocos}))
`

// Las dos mitades casan: el programa de verdad dice a qué hora la tomó otra mesa sin la gente, y aquí llega. De eso depende qué carrera vale y de quién es la semana: si cambiara cómo lo escribe, todas serían de quien las abrió y nadie lo notaría.
func TestQuienLaTomoConElProgramaDeVerdad(t *testing.T) {
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	python, d := pythonDeVerdad(t, mejora), t.TempDir()
	c := exec.Command(python, "-c", tomadas, d, mejora)
	c.Dir = d
	sale, err := c.Output()
	var x struct {
		Carpeta string
		Pocos   int64
	}
	if err == nil {
		err = json.Unmarshal([]byte(ultimaLinea(sale)), &x)
	}
	if err != nil || x.Pocos == 0 {
		t.Fatalf("no se ha podido escribir la carrera: %v %s", err, sale)
	}
	comprobar := ConPython(func(context.Context) (Entorno, error) {
		return Entorno{Python: python, Codigo: mejora, Vocabulario: filepath.Join(d, "v.json"), Corrector: "relevistas:corregir",
			Rutas: []string{filepath.Join(mejora, "enjambre/pruebas"), filepath.Join(mejora, "entrenar/pruebas")}}, nil
	})
	if r, err := comprobar(t.Context(), x.Carpeta, 1<<60, 1<<61); err != nil || r.Tomada != (Tomada{Pocos: x.Pocos}) {
		t.Errorf("dice %+v (%v), y fue a las %d", r.Tomada, err, x.Pocos)
	}
}

// De una carrera se sabe quién la tomó por lo que ya se ha comprobado de ella: antes de que acabe su semana, nada. Y si después se dejó esa rama por otra, lo que se comprobó en la de antes no cuenta.
func TestQuienLaTomoSeSabeCuandoSeComprueba(t *testing.T) {
	k := &carrera{reg: &premios.Registros{Cadena: []*premios.Apunte{{ID: "uno"}, {ID: "dos"}, {ID: "tres"}}}, hechas: map[string]*Semana{}}
	g := &Guarda{por: map[string]*carrera{"esta": k}}
	for _, x := range []struct {
		hecha  Semana
		quiero Tomada
	}{
		{Semana{Ultimo: "uno"}, Tomada{}},
		{Semana{Ultimo: "de otra rama", Tomada: Tomada{Pocos: 9, Pronto: 8}}, Tomada{}},
		{Semana{Ultimo: "dos", Tomada: Tomada{Pronto: 5}}, Tomada{Pronto: 5}},
		{Semana{Ultimo: "tres", Tomada: Tomada{Pocos: 7, Pronto: 5}}, Tomada{Pocos: 7, Pronto: 5}},
	} {
		k.hechas[x.hecha.Ultimo] = &x.hecha
		if y, hay := g.Tomada("esta"); y != x.quiero || hay != (y != Tomada{}) {
			t.Errorf("con lo comprobado hasta «%s» dice %+v (%v)", x.hecha.Ultimo, y, hay)
		}
	}
	if _, hay := g.Tomada("otra"); hay {
		t.Error("dice algo de una que no conoce")
	}
}

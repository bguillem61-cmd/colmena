package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"colmena/interno/premios"
)

// conYSinVotos escribe, con el código de la carrera, una de hace ocho días a la que la gente le cambia la mesa, y la misma con un relevo que no ha votado nadie y los pasos de quien se lo inventa.
const conYSinVotos = `
import json, sys, time
from pathlib import Path
from types import SimpleNamespace
d, mejora = Path(sys.argv[1]), Path(sys.argv[2])
sys.path[:0] = [str(mejora), str(mejora / "enjambre/pruebas"), str(mejora / "entrenar/pruebas")]
import relevistas as rv, test_relevo
from enjambre import cadena as ca, cuentas as cu
hace = int(time.time() * 1000) - 8 * 86400_000
test_relevo.time = SimpleNamespace(time=lambda: (hace + 1500_000) / 1000)
c, mesa = rv.crear(d, segundos=900.0, minutos=7 * 24 * 60 - 60, relevo={"espera_larga": 300.0, "calla": 30.0, "turno": 10.0, "nuevas": 99, "desde": hace, "joven": 10, "hasta": hace + 7 * 86400_000 - 3600_000})
conf, k, otra, listo = json.loads((c / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(3)], cu.Cuenta.nueva(), cu.Cuenta.nueva()
cad, paso, relevo = test_relevo.cadena_a_mano(conf, mesa)
for _ in range(15):
    paso(k, ms=900_000, repasan=bool(cad.es), claves=k)
buena, ultimo, ms, va = [e.s for e in cad.es], cad.ultimo, cad.ms, cad.paso
relevo(k, otra, ms=3 * 900_000 + 60_000)
for _ in range(3):
    paso(k, ms=900_000, quien=otra, repasan=True, claves=k)
mala = list(buena)
for n in range(32):
    cuerpo = {"v": 1, "carrera": conf["id"], "mandato": 1, "paso": va, "anterior": ultimo, "votos": [], "motivo": "", "ms": ms + 3_600_000} if not n else json.loads(json.dumps(cad.es[-1].c)) | {"anterior": ultimo, "paso": va + n - 1, "ms": ms + 3_600_000 + n}
    mala.append(listo.sellar("enjambre/relevo" if not n else "enjambre/paso", cuerpo))
    ultimo = cu.abrir(mala[-1], mala[-1]["t"])[0]
ramas = []
for n in range(2):
    r, p, _ = test_relevo.cadena_a_mano(conf, mesa, cad.hasta(15))
    for _ in range(32):
        p(k, ms=900_000 + n, repasan=True, claves=k)
    ramas.append(r)
if not ca.mejor(*ramas):
    ramas.reverse()
for que, x in (("votado", [e.s for e in cad.es]), ("inventado", mala), ("peor", [e.s for e in ramas[0].es]), ("mejor", [e.s for e in ramas[1].es])):
    (d / que).write_text("".join(json.dumps(s) + "\n" for s in x))
(d / "ajustes").write_bytes((c / "mesa.json").read_bytes())
`

// Lo mismo que TestUnRelevoDeVerdad y TestUnaColaInventadaNoEntra, pero quien dice si un relevo vale es el programa de la carrera, con una cadena que de verdad cumple todas sus reglas.
func TestLosRelevosConElProgramaDeVerdad(t *testing.T) {
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	python, d := pythonDeVerdad(t, mejora), t.TempDir()
	c := exec.Command(python, "-B", "-c", conYSinVotos, d, mejora)
	c.Dir = d
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	ajustes, err := os.ReadFile(filepath.Join(d, "ajustes"))
	if err != nil {
		t.Fatal(err)
	}
	conf, err := premios.LeerConf(ajustes)
	if err != nil {
		t.Fatal(err)
	}
	da := func(que string) (string, int) {
		b, err := os.ReadFile(filepath.Join(d, que))
		if err != nil {
			t.Fatal(err)
		}
		l, ids := []json.RawMessage{}, []string{}
		for _, x := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			e, err := premios.LeerApunte(x)
			if err != nil {
				t.Fatal(err)
			}
			l, ids = append(l, x), append(ids, e.ID)
		}
		return sirve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			desde, _ := strconv.Atoi(r.URL.Query().Get("desde"))
			switch desde = min(desde, len(l)); {
			case r.URL.Path == "/config":
				w.Write(ajustes)
			case r.URL.Path == "/apuntes" && r.URL.Query().Get("solo") == "ids":
				json.NewEncoder(w).Encode(map[string]any{"ids": ids[desde:]})
			case r.URL.Path == "/apuntes":
				json.NewEncoder(w).Encode(map[string]any{"apuntes": l[desde:]})
			default:
				http.NotFound(w, r)
			}
		})), len(l)
	}
	entorno := func(context.Context) (Entorno, error) { return Entorno{Python: python, Codigo: mejora}, nil }
	abre := func() *Guarda {
		return guarda(t, &comprobadorFalso{}, func(x *Config) { x.Cumple, x.Mejor = CumpleConPython(entorno), MejorConPython(entorno) })
	}
	g := abre()
	inventado, _ := da("inventado")
	votado, n := da("votado")
	tiene := func() int { u, _ := g.La(conf.ID); return len(u.Registros.Cadena) }
	if g.pasaPor(t, inventado); tiene() != 15 {
		t.Errorf("del inventado se queda con %d apuntes; los buenos son 15", tiene())
	}
	if g.pasaPor(t, votado); tiene() != n || n != 19 {
		t.Errorf("con el que votó la gente tiene %d de %d", tiene(), n)
	}
	if g.pasaPor(t, inventado); tiene() != n {
		t.Error("deja el bueno por el inventado")
	}
	// A quien vuelve después de días apagado no lo ata la primera cadena que le enseñen, aunque lleve más de treinta apuntes desde que se separan: no conoció ninguno a su hora.
	g = abre()
	peor, _ := da("peor")
	mejor, n := da("mejor")
	g.pasaPor(t, peor)
	antes := g.ultimoDe(conf.ID)
	if g.pasaPor(t, mejor); tiene() != n || antes == g.ultimoDe(conf.ID) {
		t.Error("se queda con la primera que le enseñaron")
	}
	if g.pasaPor(t, peor); antes == g.ultimoDe(conf.ID) {
		t.Error("y vuelve a ella")
	}
}

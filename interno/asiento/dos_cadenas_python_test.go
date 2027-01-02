package asiento

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/carreras"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
)

// dosDeVerdad escribe dos cadenas de una carrera con el código de la carrera, que las comprueba apunte a apunte: las firma la clave de un puesto, y las tres cuentas que enseñan son suyas. Se separan en el segundo paso.
const dosDeVerdad = `
import json, shutil, sys
from pathlib import Path
d, mejora, clave, desde, cada, pasos = Path(sys.argv[1]), Path(sys.argv[2]), int(sys.argv[3], 16), *map(int, sys.argv[4:7])
sys.path[:0] = [str(mejora), str(mejora / "enjambre/pruebas"), str(mejora / "entrenar/pruebas")]
import relevistas as rv
from enjambre import cadena as ca, cuentas as cu
mesa, k = cu.Cuenta(clave), [cu.Cuenta(7000 + i) for i in range(3)]
base, _ = rv.crear(d, relevo={"primera": mesa.dir, "desde": desde, "nuevas": 99})
conf = json.loads((base / "mesa.json").read_text())

def paso(cad, ms, g, donde):
    al_dia, azar, rs = rv.repasar_todo(cad, {q.dir: q for q in k})
    xs = []
    for i, q in enumerate(k):
        js, ident = [4 * i + j for j in range(4)], cu.sha(f"{len(cad.es)}-{q.dir}-{cad.ultimo}".encode())
        nombre = ca.nombre_de(cad.paso, q.dir, ms, ident)
        b = (json.dumps({"equipo": q.dir, "paso": cad.paso, "huecos": [{"i": j, "j": j} for j in js],
                         "respuestas": [{"e": "solo-pruebas/1", "n": [1, 0], "r": [{"f": [g, j, 3, 4, 5], "x": "eog"}, {"f": [5, 4, 3, j, g], "x": "eog"}]} for j in js]}) + "\n").encode()
        (donde / "respuestas" / (nombre.removesuffix(".sobre") + ".json")).write_bytes(b)
        xs.append({"id": ident, "cuenta": q.dir, "nombre": nombre, "f": q.firmar(cad.lo_firmado(ident, cad.paso)), "paso": cad.paso, "js": js, "mv": cad.mandato, "posiciones": 1, "utiles": 4, "fichas": 40, "resp": cu.sha(b), "ms": ms,
                   "peso": 1.0, "factor": 1.0})
    prueba = {x["cuenta"]: al_dia.a_prueba(x["cuenta"]) for x in xs}
    dura = (ms - (cad.ms if cad.es else desde)) / 1000
    e = ca.leer_apunte(mesa.sellar("enjambre/paso", {"v": 1, "carrera": conf["id"], "mandato": cad.mandato, "paso": cad.paso, "anterior": cad.ultimo, "ms": ms, "segundos": dura, "usados": cad.usados + dura, "azar": azar,
        "ronda": cad.azar.tras(ms), "repasos": rs, "fuera": [], "aportes": [x for x in xs if not prueba[x["cuenta"]]], "espera": [{n: v for n, v in x.items() if n not in ("peso", "factor")} for x in xs if prueba[x["cuenta"]]],
        "base": cad.base, "repartidos": 4 * len(xs), "lr": 1.0, "k": 1.0, "norma": 1.0, "cambio": "0" * 64, "huella": cu.sha(f"{g} {len(cad.es)}".encode()), "fin": 0 < cad.r["hasta"] <= ms}))
    cad.comprobar(e)
    cad.sumar(e)
    with open(donde / "apuntes.jsonl", "a") as f:
        f.write(json.dumps(e.s) + "\n")

for g in range(2):
    c = d / f"cadena-{g}"
    shutil.copytree(base, c)
    (c / "respuestas").mkdir(exist_ok=True)
    (c / "apuntes.jsonl").unlink(missing_ok=True)
    cad = ca.Cadena(conf)
    for n in range(pasos + 1):
        paso(cad, desde + (n + 1) * cada, g if n else 9, c)
print(conf["id"])
`

// falsaDeCarpeta contesta como una mesa con lo que hay en una carpeta. Da también el último apunte.
func falsaDeCarpeta(t *testing.T, d string) (http.Handler, string) {
	t.Helper()
	r, err := premios.Abrir(d, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, premios.FApuntes))
	if err != nil {
		t.Fatal(err)
	}
	l, ids := []json.RawMessage{}, []string{}
	for _, x := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		l = append(l, x)
	}
	for _, e := range r.Cadena {
		ids = append(ids, e.ID)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		desde, _ := strconv.Atoi(q.URL.Query().Get("desde"))
		desde = min(desde, len(l))
		switch q.URL.Path {
		case "/config":
			http.ServeFile(w, q, filepath.Join(d, premios.FAjustes))
		case "/fichero":
			http.ServeFile(w, q, filepath.Join(d, filepath.Clean("/"+q.URL.Query().Get("ruta"))))
		case "/apuntes":
			if q.URL.Query().Get("solo") == "ids" {
				json.NewEncoder(w).Encode(map[string]any{"ids": ids[desde:]})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"apuntes": l[desde:min(len(l), desde+200)]})
		default:
			http.ServeFile(w, q, filepath.Join(d, filepath.Clean(q.URL.Path)))
		}
	}), r.Ultimo()
}

// Lo mismo que TestDosCadenasDeUnaCarreraNoParanLosPagos, pero lo que decide cuál de las dos deja un puesto es el programa de la carrera (mejora/premios/ramas.py), con dos cadenas que de verdad cumplen todas sus reglas.
func TestDosCadenasConElProgramaDeVerdad(t *testing.T) {
	t.Parallel()
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	python := ""
	for _, p := range []string{os.Getenv("RED_PYTHON_PRUEBAS"), "/root/herr/venv-entrenar/bin/python", "/root/herr/venv-grande/bin/python", "python3"} {
		c := exec.Command(p, "-c", "import numpy, pytest, enjambre.cadena")
		if c.Dir = mejora; p != "" && c.Run() == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("no hay un Python con lo de mejora/requisitos: di cuál en RED_PYTHON_PRUEBAS")
	}
	deVerdad, veces := carreras.MejorConPython(func(context.Context) (carreras.Entorno, error) {
		return carreras.Entorno{Python: python, Codigo: mejora}, nil
	}), 0
	y := nuevaPartida(t, func(ctx context.Context, ajustes, una, otra string) (bool, error) {
		veces++
		mejor, err := deVerdad(ctx, ajustes, una, otra)
		_, _, lleva, err2 := primeraDistinta(una, otra)
		return mejor && lleva <= 30, errors.Join(err, err2) // aquí les llega todo de golpe, al final; se hace como si cada uno hubiera ido viendo la suya a su hora, que entonces no la deja (carreras.maxAtras)
	}, func(o *redfalsa.Opciones, _ *banco) { // el programa no se cree un paso que todavía no ha pasado: una red que empezó hace meses
		o.Genesis = azar.Instante(30_000_000 / uint64(o.Perfil.RondasTurno) * uint64(o.Perfil.RondasTurno))
	})
	d := t.TempDir()
	c := exec.Command(python, "-B", "-c", dosDeVerdad, d, mejora, fmt.Sprintf("%064x", y.r.Puestos[y.p[0]].D), fmt.Sprint(y.ms(0, .01)), "1900", "40")
	c.Dir = d
	var falla bytes.Buffer
	c.Stderr = &falla
	if b, err := c.Output(); err != nil {
		t.Fatalf("%v %s\n%s", err, b, falla.String())
	}
	var ultimos []string
	for g := range 2 {
		h, ultimo := falsaDeCarpeta(t, filepath.Join(d, fmt.Sprintf("cadena-%d", g)))
		y.u, ultimos = append(y.u, y.sirve(h)), append(ultimos, ultimo)
	}
	y.reparte(5, 4)
	tienen := map[string]int{}
	for i := range y.g {
		for _, u := range y.g[i].Todas() {
			tienen[u.Registros.Ultimo()]++
		}
	}
	if tienen[ultimos[0]] != 5 || tienen[ultimos[1]] != 4 || veces == 0 {
		t.Fatalf("la prueba no empieza como tiene que empezar: preguntado el programa %d veces, cada grupo tiene que seguir con la suya, y están %v", veces, tienen)
	}
	tarda, si := y.publica(3)
	if !si || tarda < 0 || tarda > 2*int64(y.as[1].t.Intento/time.Second) {
		t.Fatalf("publicadas %v, a los %d s del plazo", si, tarda)
	}
	y.hastaPagada(0, 60)
	if r := y.iguales(0); r.Ensenado == nil || r.Ensenado.Ultimo != ultimos[0] && r.Ensenado.Ultimo != ultimos[1] || r.Ensenado.T == 0 {
		t.Fatalf("se paga %+v", r.Ensenado)
	}
	t.Logf("con la regla de verdad, preguntada %d veces: publicada %d s después del plazo", veces, tarda)
}

package carreras

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"colmena/interno/sobre"
)

// unaSemana lleva una carrera con la mesa de verdad y un equipo que inventa lo que aprende. Se para a medias y, cuando se lo dicen, la acaba y la archiva como hace el programa. Con un puerto, es la mesa que se
// enciende después, en la misma dirección, con la carrera siguiente. Son dos procesos, como de verdad: uno solo seguiría contestando por las conexiones que tuviera abiertas la primera.
const unaSemana = `
import hashlib, json, sys
from pathlib import Path
d, mejora, puerto = Path(sys.argv[1]), Path(sys.argv[2]), int(sys.argv[3])
sys.path[:0] = [str(mejora), str(mejora / "enjambre/pruebas"), str(mejora / "entrenar/pruebas")]
import relevistas as rv
sale, sys.stdout = sys.stdout, sys.stderr # la mesa va diciendo lo que hace
dice = lambda **x: print(json.dumps(x), file=sale, flush=True)
propia = d / "mesas/propia"
propia.parent.mkdir(exist_ok=True)
(d / f"semana-{puerto}").mkdir()
c, cuenta = rv.crear(d / f"semana-{puerto}", pasos_max=8)
p = rv.Puesta(c.rename(propia), cuenta, puerto=puerto)
if puerto:
    dice(id=p.mesa.conf["id"])
    sys.stdin.read()
    sys.exit()
def ensenar(hasta, que):
    e = rv.Equipo([p.url], d / f"equipo-{que}")
    e.start()
    rv.hasta(hasta, que, 60)
    e.matar()
    e.join(30)
ensenar(lambda: len(p.mesa.cad.es) >= 3, "a medias")
dice(url=p.url, puerto=p.puerto, id=p.mesa.conf["id"])
sys.stdin.readline()
ensenar(lambda: p.mesa.fin, "hasta el final")
p.apagar()
a = propia.rename(propia.with_name(p.mesa.conf["id"][:16]))
sabe = sorted(a.glob("copias/*/anadido/adapter_model.safetensors"))[-1]
dice(ultimo=p.mesa.cad.ultimo, apuntes=len(p.mesa.cad.es), sabe=hashlib.sha256(sabe.read_bytes()).hexdigest())
`

type mesaDeVerdad struct {
	URL, ID, Ultimo, Sabe string
	Puerto, Apuntes       int
}

// Las dos mitades casan: la mesa de verdad, que ya va por la carrera siguiente, da el final de la de antes con los mismos nombres con los que se lo piden la guarda y quien examina.
func TestElFinalDeUnaMesaDeVerdadQueYaVaPorOtra(t *testing.T) {
	mejora, err := filepath.Abs("../../mejora")
	if err != nil {
		t.Fatal(err)
	}
	python, d, ctx := pythonDeVerdad(t, mejora), t.TempDir(), t.Context()
	abre := func(puerto int) (dice func() mesaDeVerdad, sigue func(), acaba func()) {
		c := exec.CommandContext(ctx, python, "-c", unaSemana, d, mejora, strconv.Itoa(puerto))
		var avisos strings.Builder
		c.Dir, c.Stderr = d, &avisos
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
		l := bufio.NewReader(sale)
		acaba = func() { entra.Close(); c.Wait() }
		return func() (x mesaDeVerdad) {
			t.Helper()
			b, err := l.ReadBytes('\n')
			if err == nil {
				err = json.Unmarshal(b, &x)
			}
			if err != nil {
				acaba()
				t.Fatalf("la mesa no llega: %v (%s)\n%s", err, b, avisos.String())
			}
			return x
		}, func() { io.WriteString(entra, "sigue\n") }, acaba
	}
	dice, sigue, acaba := abre(0)
	vieja := dice()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(vieja.URL) })
	g.Paso(ctx)
	if u, ok := g.La(vieja.ID); !ok || len(u.Registros.Cadena) < 3 || u.Registros.Cadena[len(u.Registros.Cadena)-1].Fin {
		t.Fatal("la prueba no empieza como tiene que empezar: la carrera tiene que estar a medias")
	}
	sigue()
	x := dice()
	acaba()
	dice, _, acaba = abre(vieja.Puerto)
	defer acaba()
	if nueva := dice(); nueva.ID == vieja.ID {
		t.Fatal("la segunda mesa tiene que llevar otra carrera")
	}
	g.Paso(ctx)
	u, _ := g.La(vieja.ID)
	if n := len(u.Registros.Cadena); n != x.Apuntes || u.Registros.Ultimo() != x.Ultimo || !u.Registros.Cadena[n-1].Fin {
		t.Errorf("de la de antes tiene %d apuntes de %d", n, x.Apuntes)
	}
	if n, dice := g.escritosDe(vieja.ID), len(u.Registros.Escritos(0, 1<<62)); n != dice || n == 0 {
		t.Errorf("y %d ficheros de lo que escribió el equipo, de los %d que dice la cadena", n, dice)
	}
	h, err := En(ctx, http.DefaultClient, vieja.URL, vieja.ID, x.Ultimo)
	if err != nil {
		t.Fatal("quien examina no ve hasta dónde llegó: ", err)
	}
	if b, err := h.DeMesa(ctx, http.DefaultClient, vieja.URL); err != nil || sobre.ID(b) != x.Sabe {
		t.Errorf("ni consigue lo que aprendió: %v", err)
	}
}

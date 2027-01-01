package ensenar

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/tipos"
)

// deTurno hace de los puestos: en cuanto el equipo se pone a enseñar, le toca examinar.
type deTurno struct {
	mu      sync.Mutex
	estado  func() Estado
	empezo  bool
	falla   error // al entregar
	intento int
	hecho   string   // lo que ha entregado
	bajando int      // cuántas veces dice todavía que lo está bajando
	fases   []string // en qué estaba el equipo cada vez que lo dijo
}

func (x *deTurno) Cada() time.Duration { return 20 * time.Millisecond }

func (x *deTurno) Toca(context.Context) (*Examen, error) {
	fase := x.estado().Fase
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.empezo = x.empezo || fase == Escribiendo; !x.empezo || x.hecho != "" {
		return nil, nil
	}
	return &Examen{Semana: 3, Preguntas: 2, Cabeza: []byte(`{"v":1,"semana":3}` + "\n"), Azar: "abcd"}, nil
}

func (x *deTurno) Listo(context.Context, *Examen) (bool, string) {
	fase := x.estado().Fase
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.bajando > 0 {
		x.bajando--
		x.fases = append(x.fases, fase)
		return false, "van 3 MB de 77 MB"
	}
	return true, ""
}

func (x *deTurno) Preparar(_ context.Context, e *Examen, _ tipos.Manifiesto, carpeta string) error {
	e.Ficha, e.Despues = filepath.Join(carpeta, "ficha.json"), filepath.Join(carpeta, "despues.gguf")
	return errors.Join(os.WriteFile(e.Ficha, []byte("la ficha"), 0o600), os.WriteFile(e.Despues, []byte("lo aprendido"), 0o600))
}

func (x *deTurno) Entregar(_ context.Context, _ *Examen, ruta string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.intento++
	if x.falla != nil {
		return x.falla
	}
	b, err := os.ReadFile(ruta)
	x.hecho = string(b)
	return err
}

// conExamen pone, además del equipo, un programa que examina. El equipo se queda enseñando hasta que lo paran la primera vez, y la segunda acaba la carrera.
func conExamen(t *testing.T) (*Ensenador, *deTurno, func() string) {
	t.Helper()
	veces := filepath.Join(t.TempDir(), "veces")
	x, datos := ensenador(t, `
signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
n = int(open("`+veces+`").read()) if os.path.exists("`+veces+`") else 0
open("`+veces+`", "w").write(str(n + 1))
di(t="fase", fase="escribiendo", detalle="")
if n == 0: time.sleep(60)
time.sleep(0.3)
`)
	d := filepath.Join(x.cfg.Prueba.Codigo, "abierto")
	if err := errors.Join(os.MkdirAll(d, 0o755), os.WriteFile(filepath.Join(d, "__init__.py"), nil, 0o644), os.WriteFile(filepath.Join(d, "examen_semana.py"), []byte(`
import sys
a = sys.argv[1:]
o = dict(zip(a[::2], a[1::2]))
assert o["--azar"] == "abcd" and open(o["--despues"]).read() == "lo aprendido" and open(o["--manifiesto"]).read() == "la ficha" and "--antes" not in o
open(o["--salida"], "wb").write(open(o["--cabeza"], "rb").read() + b"respuestas\n")
print("contestadas")
`), 0o644)); err != nil {
		t.Fatal(err)
	}
	e := &deTurno{estado: x.Estado}
	x.cfg.Examen = e
	return x, e, func() string {
		b, _ := os.ReadFile(veces)
		if _, err := os.Stat(filepath.Join(datos, "ensenar", "examen")); err == nil {
			t.Error("quedan restos del examen")
		}
		return string(b)
	}
}

// A quien enseña le toca examinar: deja la carrera a medias, contesta, lo entrega y vuelve a la misma. También si solo quería enseñar en una.
func TestDejaLaCarreraParaExaminar(t *testing.T) {
	x, e, veces := conExamen(t)
	var fases []string
	var mu sync.Mutex
	x.Oir(func(e Estado) {
		mu.Lock()
		defer mu.Unlock()
		if len(fases) == 0 || fases[len(fases)-1] != e.Fase {
			fases = append(fases, e.Fase)
		}
	})
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.hecho != `{"v":1,"semana":3}`+"\nrespuestas\n" {
		t.Errorf("ha entregado %q", e.hecho)
	}
	if v := veces(); v != "2" {
		t.Errorf("ha enseñado %s veces, y son dos: antes y después del examen", v)
	}
	i := slices.Index(fases, Examinando)
	if i < 1 || fases[i-1] != Buscando && fases[i-1] != Parando || !slices.Contains(fases[:i], Escribiendo) || !slices.Contains(fases[i:], Escribiendo) {
		t.Errorf("%v", fases)
	}
}

// Si no hay manera de entregarlo, no se queda atascado: lo intenta tres veces, con una espera entre una y otra, y sigue enseñando.
func TestUnExamenQueNoSaleNoParaLaCarrera(t *testing.T) {
	antes := esperas
	esperas = []time.Duration{10 * time.Millisecond}
	defer func() { esperas = antes }()
	x, e, veces := conExamen(t)
	e.falla = errors.New("nadie lo coge")
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.intento != intentosExamen || veces() != "2" {
		t.Errorf("lo ha intentado %d veces y ha enseñado %s", e.intento, veces())
	}
	b, _ := os.ReadFile(filepath.Join(x.cfg.Datos, "ensenar", "registro.txt"))
	if strings.Count(string(b), "contestadas") != intentosExamen {
		t.Errorf("%s", b)
	}
}

// Mientras se baja lo que hay que examinar se sigue enseñando, y se dice por dónde va. Solo se para cuando ya está aquí.
func TestMientrasBajaLoDelExamenSigueEnsenando(t *testing.T) {
	antes := cadaDecir
	cadaDecir = 30 * time.Millisecond
	defer func() { cadaDecir = antes }()
	x, e, veces := conExamen(t)
	e.bajando = 10
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.fases) != 10 || slices.ContainsFunc(e.fases, func(f string) bool { return f != Escribiendo }) {
		t.Errorf("mientras lo bajaba estaba: %v", e.fases)
	}
	if e.hecho == "" || veces() != "2" {
		t.Errorf("ha entregado %q y ha enseñado %s veces", e.hecho, veces())
	}
}

// Si le toca antes de ponerse a enseñar, espera un rato, diciéndolo en la pantalla. Si tarda más, se pone a enseñar mientras.
func TestAntesDeEnsenarEsperaUnRatoLoDelExamen(t *testing.T) {
	d, p := cadaDecir, esperaParado
	cadaDecir = 20 * time.Millisecond
	defer func() { cadaDecir, esperaParado = d, p }()
	for _, tarda := range []bool{false, true} {
		x, e, veces := conExamen(t)
		e.empezo, e.bajando, esperaParado = true, 5, 5*time.Second
		if tarda {
			e.bajando, esperaParado = 25, 60*time.Millisecond
		}
		var dice []string
		ctx, basta := context.WithCancel(context.Background())
		x.Oir(func(s Estado) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if s.Fase == Examinando || s.Fase == Escribiendo {
				dice = append(dice, s.Fase+" "+s.Detalle)
			}
			if s.Fase == Escribiendo && e.hecho != "" { // ya lo ha entregado y vuelve a enseñar: no hay más que ver
				basta()
			}
		})
		if err := x.Correr(ctx); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		basta()
		if len(dice) == 0 || dice[0] != Examinando+" bajo lo que hay que examinar (van 3 MB de 77 MB)" {
			t.Errorf("no lo dice en la pantalla: %q", dice)
		}
		primero := slices.IndexFunc(dice, func(s string) bool { return strings.HasPrefix(s, Escribiendo) })
		if entrega := slices.Index(dice, Examinando+" la entrega"); (primero < entrega) != tarda || e.hecho == "" {
			t.Errorf("si tarda (%v), enseña en el %d y entrega en el %d: %q; ha enseñado %s", tarda, primero, entrega, dice, veces())
		}
	}
}

// conOtras apunta qué exámenes se dejan para después de los demás, o para nunca.
type conOtras struct {
	*deTurno
	relegados []bool
}

func (x *conOtras) Relegar(_ *Examen, paraSiempre bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.relegados = append(x.relegados, paraSiempre)
}

// Uno que falla pasa detrás de los demás cada vez, y el que ya ha fallado tres se deja para siempre: el de una aspirante que falla no puede dejar sin examen a las otras.
func TestElExamenQueFallaDejaPasarALosDemas(t *testing.T) {
	antes := esperas
	esperas = []time.Duration{10 * time.Millisecond}
	defer func() { esperas = antes }()
	x, e, _ := conExamen(t)
	y := &conOtras{deTurno: e}
	x.cfg.Examen, e.falla = y, errors.New("nadie lo coge")
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(y.relegados) <= intentosExamen || slices.Contains(y.relegados[:intentosExamen], true) || slices.Contains(y.relegados[intentosExamen:], false) {
		t.Errorf("%v", y.relegados)
	}
}

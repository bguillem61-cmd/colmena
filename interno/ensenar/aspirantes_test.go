package ensenar

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Hay tres carreras a la vez, cada una de una IA. Quien enseña a una no ve las de las otras, tengan los equipos que tengan; y si la de la red cambia, pasa a la nueva.
func TestCadaUnoALaSuya(t *testing.T) {
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo = strings.Repeat("7", 64), "el-modelo"
	una, otra := strings.Repeat("1", 64), strings.Repeat("2", 64)
	m := func(n, asp string, equipos int) mesaDePega {
		return mesaDePega{nombre: n, aspirante: asp, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos, desde: 1000}.abiertaPor(n)
	}
	red, dos, tres := m("la de la red", "", 2), m("la de una", una, 50), m("la de otra", otra, 90)
	ahora := ""
	b := &Buscador{Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return bueno, true }, Cual: func() Ensenada { return Ensenada{Aspirante: ahora} }, DeRed: []string{red.abrir(t), dos.abrir(t), tres.abrir(t)},
		Paga: func(Mesa) string { return "" }}
	for asp, nombre := range map[string]string{"": red.nombre, una: dos.nombre, otra: tres.nombre} {
		ahora = asp
		if l, _, err := b.Buscar(context.Background()); err != nil || l[0].Nombre != nombre || len(l) != 1 {
			t.Errorf("%.4s: %+v %v", asp, l, err)
		}
	}
	ahora = strings.Repeat("3", 64)
	if _, _, err := b.Buscar(context.Background()); !errors.Is(err, ErrNinguna) {
		t.Errorf("a esa no le enseña nadie: %v", err)
	}
	if l := b.EnMarcha(context.Background()); len(l) != 3 {
		t.Errorf("no ve todas las que hay: %+v", l)
	}
	// La red pasa a otra IA mientras se enseña a la de antes.
	ahora = ""
	l, _, err := b.Buscar(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	x, sinVer := &Ensenador{cfg: Config{Buscador: b, Firmante: deMentira{}}}, 0
	if x.hayOtraMejor(context.Background(), l, &sinVer) {
		t.Error("se va sin que haya cambiado nada")
	}
	ahora = una
	if !x.hayOtraMejor(context.Background(), l, &sinVer) {
		t.Error("la red ya enseña a otra y se queda en la de antes")
	}
	// Quien dice una mesa que enseña a otra se entera de por qué no entra.
	ahora, b.Fijas = "", []string{dos.abrir(t)}
	var a *Averia
	if _, _, err := b.Buscar(context.Background()); !errors.As(err, &a) || !strings.Contains(a.Texto, "--a") {
		t.Errorf("%v", err)
	}
}

// La carrera de una aspirante se abre con lo que dice su fichero, y lleva su nombre.
func TestAbrirLaDeUnaAspirante(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hace de Python un guion de sh; y en Windows no se llevan mesas")
	}
	a := aspirantes.Dentro()[1]
	a.Serie = strings.Replace(a.Serie, `"relevo":{"azar":"drand"}`, `"relevo":{"azar":"drand","calla":4.0}`, 1)
	d, dejado := t.TempDir(), t.TempDir()
	conf := mesaDePega{nombre: "suya", aspirante: a.ID(), manifiesto: sobre.ID([]byte(a.Manifiesto)), formato: "q4", abierta: true}.conf()
	os.WriteFile(filepath.Join(d, "mesa.json"), conf, 0o600)
	// Hace de «gimnasio fabricar» y de «mesa crear»: guarda con qué lo llaman y los ficheros que le dan.
	guion := `#!/bin/sh
echo "$@" >> '` + dejado + `/ordenes'
while [ $# -gt 0 ]; do
  case "$1" in
    --config|--tareas|--manifiesto) cp "$2" '` + dejado + `'/"${1#--}" ;;
    --salida) echo '{}' > "$2" ;;
    --carpeta) mkdir -p "$2" && cp '` + d + `/mesa.json' "$2/mesa.json" ;;
  esac
  shift
done
`
	python := filepath.Join(d, "python")
	if err := os.WriteFile(python, []byte(guion), 0o700); err != nil {
		t.Fatal(err)
	}
	var suya Mesa
	if err := suya.leer(conf); err != nil || suya.Aspirante != a.ID() {
		t.Fatal(suya, err)
	}
	c := ConfigMesa{Datos: t.TempDir(), Firmante: nadie{}, Dice: func(string) {}, Serie: &DeSerie{Aspirante: &a, Receta: suya.Receta, Exige: true, Equipos: 3, Fichas: [][]byte{[]byte(a.Manifiesto)},
		Azar: func(context.Context) (uint64, []byte, error) { return 77, make([]byte, 32), nil }}}
	donde := filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)
	if err := c.abrir(t.Context(), python, d, donde); err != nil {
		t.Fatal(err)
	}
	for f, quiero := range map[string]string{"config": a.Config, "manifiesto": a.Manifiesto, "tareas": `{"tareas":{"decimal_arithmetic":{"niveles":[15]},"manipulate_matrix":{"niveles":[1,5,10,13]},`} {
		if b, err := os.ReadFile(filepath.Join(dejado, f)); err != nil || !strings.HasPrefix(string(b), quiero) {
			t.Errorf("%s no es lo que dice la aspirante: %.80s %v", f, b, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dejado, "ordenes"))
	for _, x := range []string{"--aspirante " + a.ID(), "--equipos-al-empezar 3", "--formato q4", "--n 24000", "--nombre ronda 77", `"calla":4.0`} {
		if !strings.Contains(string(b), x) {
			t.Errorf("falta %q en:\n%s", x, b)
		}
	}
	if _, err := os.Stat(filepath.Join(donde, "mesa.json")); err != nil {
		t.Error(err)
	}
	// Con otra receta que la suya no se abre: sus propios ajustes no darían la que dice.
	c.Datos, c.Serie.Receta = t.TempDir(), strings.Repeat("9", 64)
	if err := c.abrir(t.Context(), python, d, filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)); err == nil {
		t.Error("abre una carrera que no tiene su receta")
	}
}

// En una carrera cuyos ejercicios los ha puesto a su gusto quien la abre no se enseña: se dice, se deja y se pasa a otra, aunque aquella se abriera antes. Y a quien mira se le da el fichero de la IA.
func TestDejaLaDeLosEjerciciosRegalados(t *testing.T) {
	antes := esperas
	esperas = []time.Duration{10 * time.Millisecond}
	defer func() { esperas = antes }()
	a := aspirantes.Dentro()[0]
	d := t.TempDir()
	x, _ := ensenador(t, `
import hashlib
f = sys.argv[sys.argv.index("--ejercicios-de") + 1]
assert hashlib.sha256(open(f, "rb").read()).hexdigest() == "`+a.ID()+`"
mesa = sys.argv[sys.argv.index("--mesa") + 1]
open("`+d+`/entra", "a").write(mesa + "\n")
if mesa == open("`+d+`/mala").read():
    di(t="error", texto="los ejercicios no son los que salen de su azar", grave=True)
    sys.exit(8)
`)
	con := func(nombre string, desde int64) string {
		return mesaDePega{nombre: nombre, aspirante: a.ID(), manifiesto: conocido, formato: "q4", abierta: true, desde: desde, paso: 3}.abiertaPor(nombre).abrir(t)
	}
	mala, buena := con("mala", 1000), con("buena", 2000)
	os.WriteFile(filepath.Join(d, "mala"), []byte(mala), 0o600)
	b := x.cfg.Buscador
	b.Fijas, b.Paga, b.Cual = []string{buena, mala}, func(Mesa) string { return "" }, func() Ensenada { return Ensenada{Aspirante: a.ID(), Fichero: a.Fichero()} }
	var dicho []string
	x.Oir(func(e Estado) { dicho = append(dicho, e.Error) })
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if entra, _ := os.ReadFile(filepath.Join(d, "entra")); string(entra) != mala+"\n"+buena+"\n" {
		t.Errorf("ha entrado en:\n%s", entra)
	}
	if !strings.Contains(strings.Join(dicho, "\n"), "no son los que salen de su azar") {
		t.Errorf("no dice por qué la deja: %q", dicho)
	}
}

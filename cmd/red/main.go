// Programa red: una sola pieza con todas las órdenes. Cada fichero de esta carpeta apunta la suya
// en el mapa ordenes dentro de su func init().
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"colmena/interno/motor"
	"colmena/interno/perfil"
)

type orden struct {
	ayuda  string
	correr func(ctx context.Context, args []string) error
}

// ordenes se llena desde los init() de los demás ficheros:
//
//	func init() { ordenes["nodo"] = orden{"ayuda en una línea", correrNodo} }
var ordenes = map[string]orden{}

// Estos dos valores los pone el constructor de paquetes con -ldflags "-X main.version=… -X main.fecha=…".
var (
	version = "0.0.0-desarrollo"
	fecha   = ""
)

// Códigos de salida: 0 bien, 1 fallo, 2 mal uso.
const (
	salidaBien  = 0
	salidaFallo = 1
	salidaUso   = 2
)

// errorDeUso distingue «lo has escrito mal» (salida 2) de «ha fallado» (salida 1).
type errorDeUso struct{ texto string }

func (e errorDeUso) Error() string { return e.texto }

// malUso crea un error de uso. Las órdenes lo devuelven cuando faltan o sobran opciones.
func malUso(formato string, a ...any) error { return errorDeUso{fmt.Sprintf(formato, a...)} }

// opciones prepara las opciones de una orden con los mensajes en español. Se lee con leer().
func opciones(nombre string) *flag.FlagSet {
	fs := flag.NewFlagSet("red "+nombre, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// leer interpreta las opciones. Devuelve flag.ErrHelp si se ha pedido ayuda (y ya la ha escrito).
func leer(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, flag.ErrHelp):
		var b strings.Builder
		fmt.Fprintf(&b, "Uso: %s [opciones]\n\nOpciones:\n", fs.Name())
		fs.SetOutput(&b)
		fs.PrintDefaults()
		fmt.Print(conMiOrden(b.String()))
		return flag.ErrHelp
	default:
		return malUso("%s (mira «%s --help»)", traducirOpcion(err.Error()), fs.Name())
	}
}

func traducirOpcion(s string) string {
	for _, c := range [][2]string{
		{"flag provided but not defined:", "no existe la opción"},
		{"flag needs an argument:", "falta el valor de la opción"},
		{"bad flag syntax:", "opción mal escrita:"},
		{"invalid value", "valor no válido"},
		{"invalid boolean value", "valor de sí o no no válido"},
		{" for flag ", " en la opción "},
		{": parse error", ""},
		{": value out of range", ": es demasiado grande"},
	} {
		s = strings.Replace(s, c[0], c[1], 1)
	}
	return s
}

// redIncluida es el red.json que viaja dentro del programa. Mientras no haya red dice {"sin_red":true}.
//
//go:embed red.json
var redIncluida []byte

// errSinRed: este programa todavía no trae una red a la que unirse. No está roto: es que aún no la hay.
var errSinRed = errors.New("la red todavía no está abierta. Cuando se abra, habrá una versión nueva del programa. Para probar con otra: --red FICHERO")

// abrirRed lee el red.json indicado o, si la ruta está vacía, el que viaja dentro del programa.
func abrirRed(ruta string) (perfil.Red, error) {
	if ruta != "" {
		return perfil.Leer(ruta)
	}
	return interpretarIncluida(redIncluida)
}

func interpretarIncluida(b []byte) (perfil.Red, error) {
	var s struct {
		SinRed bool `json:"sin_red"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return perfil.Red{}, fmt.Errorf("el red.json de dentro del programa está mal: %w", err)
	}
	if s.SinRed {
		return perfil.Red{}, errSinRed
	}
	return perfil.Interpretar(b)
}

// carpetaDatos devuelve (y crea) la carpeta de datos: la indicada o la normal de cada sistema.
func carpetaDatos(dir string) (string, error) {
	if dir == "" {
		dir = os.Getenv("RED_DATOS")
	}
	if dir == "" {
		b, err := carpetaDatosNormal()
		if err != nil {
			return "", fmt.Errorf("no sé dónde guardar los datos: %w", err)
		}
		dir = b
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("no puedo crear la carpeta de datos %s: %w", dir, err)
	}
	estrenar(dir)
	carpetaUsada = dir
	return dir, nil
}

// carpetaUsada es la última carpeta de datos que ha pedido la orden en marcha.
var carpetaUsada string

// carpetaDatosNormal: Windows %LocalAppData%\Red, macOS ~/Library/Application Support/Red,
// Linux ~/.local/share/red (o XDG_DATA_HOME).
func carpetaDatosNormal() (string, error) {
	casa, err := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if l := os.Getenv("LocalAppData"); l != "" {
			return filepath.Join(l, "Red", "datos"), nil
		}
		return filepath.Join(casa, "AppData", "Local", "Red", "datos"), err
	case "darwin":
		return filepath.Join(casa, "Library", "Application Support", "Red"), err
	}
	if x := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "red"), nil
	}
	return filepath.Join(casa, ".local", "share", "red"), err
}

func textoVersion() string {
	s := "red " + version
	if fecha != "" {
		s += " (" + fecha + ")"
	}
	rev := ""
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, x := range b.Settings {
			if x.Key == "vcs.revision" && len(x.Value) >= 12 {
				rev = " " + x.Value[:12]
			}
		}
	}
	return fmt.Sprintf("%s %s/%s %s%s", s, runtime.GOOS, runtime.GOARCH, runtime.Version(), rev)
}

func init() {
	ordenes["version"] = orden{"dice qué versión es esta", func(_ context.Context, args []string) error {
		if len(args) > 0 {
			return malUso("«red version» no lleva opciones")
		}
		fmt.Println(textoVersion())
		return nil
	}}
}

// grupos ordena la ayuda por lo que quiere hacer cada persona. Las que no están en ninguno son para quien hace el programa, y salen al final: una prueba mira que se haya elegido a propósito.
var grupos = []struct {
	titulo  string
	ordenes []string
}{
	{"Para usar la IA y ayudar con este ordenador", []string{"app", "preguntar", "ensena", "nodo", "contesta", "cartera", "responsables", "puente", "cerrar", "version"}},
	{"Para llevar un servidor o un puesto, y para comprobar lo que hacen los demás", []string{"servidor", "mesa", "servicio", "silla", "versiones", "comprobar", "aspirante", "cuaderno", "arbitro", "cuentas", "puertas", "moneda", "detectar"}},
}

func ayuda(w io.Writer) {
	linea := func(k string) { fmt.Fprintf(w, "  %-17s %s\n", k, conMiOrden(ordenes[k].ayuda)) }
	fmt.Fprint(w, conMiOrden(`red: una IA abierta que funciona con los ordenadores de quienes quieren ayudar.

Uso: red ORDEN [opciones]
`))
	resto := maps.Clone(ordenes)
	for _, g := range grupos {
		fmt.Fprintf(w, "\n%s:\n", g.titulo)
		for _, k := range g.ordenes {
			linea(k)
			delete(resto, k)
		}
	}
	fmt.Fprint(w, "\nPara quien hace el programa y lleva sus servidores:\n")
	for _, k := range slices.Sorted(maps.Keys(resto)) {
		linea(k)
	}
	fmt.Fprint(w, conMiOrden(`
La mayoría admite --red FICHERO (otra red.json) y --datos CARPETA, pero no todas.
Ayuda de una orden, con lo que admite: red ORDEN --help
Salida: 0 si va bien, 1 si algo falla, 2 si la orden está mal escrita.
`))
}

// comoOrden encuentra una orden aunque se escriba con eñe, con acentos o en mayúsculas. Si no es ninguna, da la que más se le parece, o nada.
func comoOrden(s string) (nombre string, es bool) {
	s = strings.NewReplacer("ñ", "n", "á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u").Replace(strings.ToLower(s))
	if _, hay := ordenes[s]; hay {
		return s, true
	}
	cerca := 3
	for _, k := range slices.Sorted(maps.Keys(ordenes)) {
		if n := distancia(s, k); n < cerca && n < len(k)/2 {
			nombre, cerca = k, n
		}
	}
	return nombre, false
}

// distancia son las letras que hay que poner, quitar o cambiar para pasar de una palabra a otra.
func distancia(a, b string) int {
	fila := make([]int, len(b)+1)
	for j := range fila {
		fila[j] = j
	}
	for i := range len(a) {
		antes := fila[0]
		fila[0] = i + 1
		for j := range len(b) {
			n := antes
			if a[i] != b[j] {
				n = min(antes, fila[j], fila[j+1]) + 1
			}
			antes, fila[j+1] = fila[j+1], n
		}
	}
	return fila[len(b)]
}

func main() {
	motor.SinVolcados() // también lo heredan los programas que arranque este
	os.Exit(ejecutar(os.Args[1:]))
}

func ejecutar(args []string) int {
	if len(args) == 0 {
		// Con doble clic no hay ventana de texto donde leer la ayuda: se abre el programa.
		if o, hay := ordenes["app"]; hay && abiertoConDobleClic() {
			if hecho, codigo := abrirAparte(); hecho {
				return codigo
			}
			return correr("app", o, nil)
		}
		ayuda(os.Stdout)
		return salidaBien
	}
	switch args[0] {
	case "ayuda", "help", "-h", "--help", "-help":
		ayuda(os.Stdout)
		return salidaBien
	case "-v", "--version", "-version":
		args[0] = "version"
	}
	nombre, es := comoOrden(args[0])
	if !es {
		dice := fmt.Sprintf("red: no conozco la orden «%s».", args[0])
		if nombre != "" {
			dice += fmt.Sprintf(" ¿Será «red %s»?", nombre)
		}
		fmt.Fprintln(os.Stderr, conMiOrden(dice+" Las que hay: «red ayuda»."))
		return salidaUso
	}
	return correr(nombre, ordenes[nombre], args[1:])
}

func correr(nombre string, o orden, args []string) int {
	// La primera señal pide parar con orden; la segunda corta en seco.
	ctx, parar := context.WithCancel(context.Background())
	defer parar()
	sen := make(chan os.Signal, 2)
	signal.Notify(sen, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // cerrar la terminal es pedir que pare: entrega lo que tenga hecho. Con «nohup» la persona ha dicho que siga
		signal.Notify(sen, syscall.SIGHUP)
	}
	defer signal.Stop(sen)
	defer func(desde time.Time) { devolverAlDueno(carpetaUsada, desde) }(time.Now())
	go func() {
		if <-sen == syscall.SIGHUP {
			signal.Ignore(syscall.SIGPIPE) // ya no hay dónde escribir, y eso no puede cortar la entrega
		}
		parar()
		// Quien lo lanza a veces manda la misma señal dos veces seguidas (la orden timeout, o una terminal a todo el grupo): esa no cuenta.
		for t := time.Now(); time.Since(t) < time.Second; {
			<-sen
		}
		fmt.Fprintln(os.Stderr, "red: cierre forzado.")
		os.Exit(salidaFallo)
	}()

	err := o.correr(ctx, args)
	var u errorDeUso
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return salidaBien
	case errors.Is(err, context.Canceled) && ctx.Err() != nil:
		return salidaBien // la persona ha pedido parar
	case errors.As(err, &u):
		fmt.Fprintf(os.Stderr, "red %s: %s\n", nombre, conMiOrden(u.texto))
		return salidaUso
	default:
		fmt.Fprintf(os.Stderr, "red %s: %s\n", nombre, conMiOrden(err.Error()))
		return salidaFallo
	}
}

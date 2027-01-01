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
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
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
		fmt.Fprintf(os.Stdout, "Uso: %s [opciones]\n\nOpciones:\n", fs.Name())
		fs.SetOutput(os.Stdout)
		fs.PrintDefaults()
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

// errSinRed: este programa todavía no trae una red a la que unirse.
var errSinRed = errors.New("este programa todavía no trae ninguna red a la que unirse; indica una con --red FICHERO")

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
	return dir, nil
}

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

func ayuda(w io.Writer) {
	fmt.Fprint(w, `red: una IA abierta que funciona con los ordenadores de quienes quieren ayudar.

Uso: red ORDEN [opciones]

Órdenes:
`)
	var n []string
	for k := range ordenes {
		n = append(n, k)
	}
	sort.Strings(n)
	for _, k := range n {
		fmt.Fprintf(w, "  %-17s %s\n", k, ordenes[k].ayuda)
	}
	fmt.Fprint(w, `
La mayoría admite --red FICHERO (otra red.json) y --datos CARPETA, pero no todas.
Ayuda de una orden, con lo que admite: red ORDEN --help
Salida: 0 si va bien, 1 si algo falla, 2 si la orden está mal escrita.
`)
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
	o, hay := ordenes[args[0]]
	if !hay {
		fmt.Fprintf(os.Stderr, "red: no conozco la orden «%s». Escribe «red ayuda» para ver las que hay.\n", args[0])
		return salidaUso
	}
	return correr(args[0], o, args[1:])
}

func correr(nombre string, o orden, args []string) int {
	// La primera señal pide parar con orden; la segunda corta en seco.
	ctx, parar := context.WithCancel(context.Background())
	defer parar()
	sen := make(chan os.Signal, 2)
	signal.Notify(sen, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sen)
	go func() {
		<-sen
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
		fmt.Fprintf(os.Stderr, "red %s: %s\n", nombre, u.texto)
		return salidaUso
	default:
		fmt.Fprintf(os.Stderr, "red %s: %v\n", nombre, err)
		return salidaFallo
	}
}

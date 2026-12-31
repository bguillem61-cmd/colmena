package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/app"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/web"
)

func init() {
	ordenes["app"] = orden{"abre el programa con su página en este ordenador", correrApp}
}

// manifiestosDentro son copias exactas de spec/manifiestos (lo vigila una prueba): así el chat privado
// funciona aunque no haya red. El primero es el modelo de siempre.
//
//go:embed manifiestos/*.json
var manifiestosDentro embed.FS

const manifiestoNormal = "qwen3.5-4b.json"

func leerManifiestos() ([][]byte, error) {
	r := make([][]byte, 1)
	fs, err := manifiestosDentro.ReadDir("manifiestos")
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		b, err := manifiestosDentro.ReadFile(path.Join("manifiestos", f.Name()))
		if err != nil {
			return nil, err
		}
		if f.Name() == manifiestoNormal {
			r[0] = b
		} else {
			r = append(r, b)
		}
	}
	if r[0] == nil {
		return nil, errors.New("falta el manifiesto del modelo de siempre")
	}
	return r, nil
}

// iaLocal prepara el modelo que pide la red o, sin red, el de siempre. fichero lo cambia por otro.
func iaLocal(datos, fichero string, red *perfil.Red, aviso func(string)) (*app.IALocal, error) {
	dentro, err := leerManifiestos()
	if err != nil {
		return nil, err
	}
	i := &app.IALocal{Datos: datos, Dentro: dentro, Aviso: aviso, Carpeta: os.Getenv("RED_MOTOR")}
	if fichero != "" {
		b, err := os.ReadFile(fichero)
		if err != nil {
			return nil, err
		}
		if _, err := app.LeerManifiesto(b); err != nil {
			return nil, err
		}
		i.Dentro = [][]byte{b}
	} else if red != nil {
		i.Sha = red.Manifiesto
	}
	if red != nil { // también las que se conocen de otros días: puede que ya no quede ninguna de red.json
		i.Local = red.Perfil.Nombre == "local"
		mano, _ := enlace.LeerPuertas(datos)
		i.Puertas = slices.Concat(red.Puertas, mano, enlace.PuertasVistas(datos, i.Local))
		if l := red.Contratos.Liquidador; len(l) == 42 { // lo que guarda para los demás la puerta de este mismo servidor, si lo es
			suya := filepath.Dir(deCartera(datos, l))
			i.Cerca = []string{filepath.Join(suya, "aprendido"), filepath.Join(suya, "ficheros")}
		}
	}
	return i, nil
}

// noCabe dice por qué la IA elegida no puede abrirse en este ordenador, o nil si puede. No pregunta a nadie: si no se sabe cuál es, lo dirá
// quien la abra.
func noCabe(i *app.IALocal) error {
	ctx, fin := context.WithCancel(context.Background())
	fin()
	m, _, err := i.Manifiesto(ctx)
	if err != nil {
		return nil
	}
	e := motor.EsteEquipo()
	e.Libre = 0 // la de ahora no importa: aún no se va a abrir
	return e.Apto(m)
}

// deSiempreYMejorada da los resúmenes del manifiesto que se usa y, si el programa trae una mejora de ese mismo modelo, del suyo.
func deSiempreYMejorada(i *app.IALocal) (oficial, mejora string) {
	oficial = strings.ToLower(i.Sha)
	if oficial == "" {
		oficial = sobre.ID(i.Dentro[0])
	}
	var suyo string
	if m, err := app.LeerManifiesto(i.Dentro[0]); err == nil && sobre.ID(i.Dentro[0]) == oficial && m.Parche == nil { // con el grande no se ofrece: lo que aprende lo pone la red para todos
		suyo = m.Modelo.Sha256
	}
	for _, b := range i.Dentro {
		if m, err := app.LeerManifiesto(b); err == nil && m.Parche != nil && suyo != "" && m.Modelo.Sha256 == suyo {
			mejora = sobre.ID(b)
		}
	}
	return oficial, mejora
}

// abrirRedCruda devuelve además los bytes exactos, que la página necesita tal cual. nil = sin red.
func abrirRedCruda(ruta string) (*perfil.Red, json.RawMessage, error) {
	b := redIncluida
	if ruta != "" {
		var err error
		if b, err = os.ReadFile(ruta); err != nil {
			return nil, nil, err
		}
	}
	r, err := interpretarIncluida(b)
	if errors.Is(err, errSinRed) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &r, b, nil
}

// iaFalsa: el manifiesto es de verdad, pero el motor es el modelo de mentira de las pruebas.
type iaFalsa struct{ *app.IALocal }

func (iaFalsa) Listo() bool                                             { return true }
func (iaFalsa) Bajar(context.Context, func(string, int64, int64)) error { return nil }
func (i iaFalsa) Abrir(ctx context.Context) (motor.Motor, error) {
	m, _, err := i.Manifiesto(ctx)
	if err != nil {
		return nil, err
	}
	return motor.FalsoDe(m.Modelo.Sha256, m.Parche.Huella())
}

func correrApp(ctx context.Context, args []string) error {
	op := opciones("app")
	red := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	puerto := op.Int("puerto", 0, "puerto de la página; 0 = 7788 o el siguiente libre")
	oculto := op.Bool("oculto", false, "no abrir el navegador al empezar")
	mudo := op.Bool("mudo", false, "ni navegador ni icono junto al reloj")
	esperar := op.Bool("esperar", false, "esperar a que se cierre la copia anterior")
	man := op.String("manifiesto", "", "otro modelo: fichero de manifiesto")
	prueba := op.Bool("prueba", false, "arranca, pregunta algo a la IA de este ordenador y termina")
	pregunta := op.String("pregunta", "¿Cuál es la capital de Francia? Contesta en una frase corta.", "pregunta para --prueba")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	r, cruda, err := abrirRedCruda(*red)
	if err != nil {
		return err
	}
	registro, cerrar := abrirRegistro(dir)
	defer cerrar()

	pagina, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	ia, err := iaLocal(dir, *man, r, func(s string) { registro.Print(s) })
	if err != nil {
		return err
	}
	c := app.Config{Dir: dir, Version: version, Puerto: *puerto, Web: pagina, Clase: app.LeerClase(),
		Oculto: *oculto, Mudo: *mudo || *prueba, Esperar: *esperar, Argumentos: args, OtroDir: *datos != "" || os.Getenv("RED_DATOS") != "", Red: r, RedCruda: cruda, IA: ia, Registro: registro}
	if r != nil && r.Perfil.Nombre == "local" {
		// En la red de pruebas de una sola máquina el modelo puede ser de mentira. Eso solo funciona en
		// los programas compilados para pruebas, y las esperas son más cortas.
		if m, _, err := ia.Manifiesto(ctx); err == nil && m.Motor == "falso" {
			registro.Print("AVISO: modelo de mentira, solo para pruebas.")
			c.IA = iaFalsa{ia}
			c.Medir = func(context.Context, motor.Motor, tipos.Manifiesto, time.Duration) (motor.Velocidad, error) {
				return motor.Velocidad{Escribe: 1000, Lee: 1000}, nil // no hay nada que medir
			}
		}
	}
	if *man == "" {
		if r != nil && noCabe(ia) != nil {
			ia.Cambiar("") // la de la red no cabe: aquí, la de siempre para hablar en privado. La grande se usa igual por la red
		}
		c.Oficial, c.Mejora = deSiempreYMejorada(ia)
	}
	conectar(&c)
	a, err := app.Nueva(c)
	if err != nil {
		return err
	}
	if *prueba {
		return probarApp(ctx, a, dir, *pregunta)
	}
	if err := a.Correr(ctx); errors.Is(err, app.ErrYaAbierto) {
		fmt.Println("El programa ya estaba abierto: te enseño su página.")
		return nil
	} else if err != nil {
		avisarFallo(err)
		return err
	}
	return nil
}

// probarApp demuestra que el programa entero funciona: página, llave, motor y una respuesta de verdad.
func probarApp(ctx context.Context, a *app.App, dir, pregunta string) error {
	ctx, fin := context.WithTimeout(ctx, time.Hour)
	defer fin()
	fallo := make(chan error, 1)
	c, parar := context.WithCancel(ctx)
	defer parar()
	go func() { fallo <- a.Correr(c) }()
	type final struct {
		r   app.ResultadoPrueba
		err error
	}
	listo := make(chan final, 1)
	go func() {
		r, err := app.Autoprueba(c, dir, pregunta, func(s string) { fmt.Println(s) })
		listo <- final{r, err}
	}()
	select {
	case err := <-fallo:
		if err == nil {
			err = errors.New("el programa se ha cerrado antes de tiempo")
		}
		return err
	case f := <-listo:
		parar()
		if err := errors.Join(f.err, <-fallo); err != nil {
			return err
		}
		fmt.Printf("Respuesta: %s\n", strings.TrimSpace(f.r.Respuesta))
		fmt.Printf("Fin: %s, %d fichas, modelo %s\n", f.r.Fin, f.r.Fichas, f.r.Modelo)
		fmt.Println("PRUEBA BIEN: la IA de este ordenador ha contestado de verdad.")
		return nil
	}
}

const maxRegistro = 2 << 20

// abrirRegistro escribe en la terminal y en registro.txt, para poder ayudar a quien tenga un problema.
// Nunca se apuntan preguntas, respuestas, claves ni palabras.
func abrirRegistro(dir string) (*log.Logger, func()) {
	ruta := filepath.Join(dir, "registro.txt")
	if i, err := os.Stat(ruta); err == nil && i.Size() > maxRegistro {
		_ = os.Remove(ruta + ".anterior")
		_ = os.Rename(ruta, ruta+".anterior")
	}
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	return log.New(dosSalidas{f}, "", log.LstdFlags), func() { f.Close() }
}

// dosSalidas: el programa de ventana de Windows no tiene terminal, y eso no debe impedir apuntar.
type dosSalidas struct{ f *os.File }

func (d dosSalidas) Write(b []byte) (int, error) {
	_, _ = os.Stderr.Write(b)
	return d.f.Write(b)
}

package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"colmena/interno/premios"
)

// Entorno es con qué se comprueban los registros: el programa de la carrera, que está en Python (mejora/enjambre/registros.py).
type Entorno struct {
	Python      string   // el ejecutable
	Codigo      string   // la carpeta «mejora», desde la que se lanza
	Vocabulario string   // el tokenizer.json del modelo, para volver a leer las respuestas y ponerles nota
	Corrector   string   // «modulo:funcion»; vacío, el de siempre. Otro, solo en pruebas
	Rutas       []string // más sitios donde buscar módulos; solo en pruebas
	Azares      *Azares  // el azar público, para compararlo con el que lleva escrito la carrera; nil solo en pruebas
	// VocabularioDe da el de la IA a la que enseña una carrera: no todas tienen el mismo. nil = siempre Vocabulario.
	VocabularioDe func(ctx context.Context, aspirante string) (string, error)
	// EjerciciosDe da el fichero de la IA a la que enseña una carrera: con él se vuelven a fabricar sus ejercicios, que no los puede elegir quien la abre. Vacío si es la IA con la que nació la red. mirar
	// es falso si en esta red eso no se mira. nil = no se mira.
	EjerciciosDe func(ctx context.Context, aspirante string) (fichero string, mirar bool, err error)
	Reloj        string // el de la red (ensenar.Semana): con él se rehace además la lista de lo que practica una carrera que sigue a otra
}

// maxSalida de lo que dice el programa: con miles de notas falsas la lista es larga.
const maxSalida = 64 << 20

// ConPython comprueba con el programa de la carrera. preparar da el entorno cada vez: la primera puede tener que bajarlo.
func ConPython(preparar func(context.Context) (Entorno, error)) func(context.Context, string, int64, int64) (Comprobada, error) {
	return func(ctx context.Context, carpeta string, desde, hasta int64) (r Comprobada, err error) {
		e, err := preparar(ctx)
		if err != nil {
			return r, fmt.Errorf("no puedo preparar con qué comprobar una carrera: %w", err)
		}
		var suyos []string
		if e.VocabularioDe != nil || e.EjerciciosDe != nil {
			b, err := os.ReadFile(filepath.Join(carpeta, premios.FAjustes))
			if err != nil {
				return r, err
			}
			c, err := premios.LeerConf(b)
			if err != nil {
				return r, err
			}
			if e.VocabularioDe != nil {
				if e.Vocabulario, err = e.VocabularioDe(ctx, c.Aspirante); err != nil { // que no se consiga no quiere decir que la carrera esté mal
					return r, err
				}
			}
			if e.EjerciciosDe != nil {
				f, mirar, err := e.EjerciciosDe(ctx, c.Aspirante)
				if err != nil {
					return r, err
				}
				if mirar {
					suyos = []string{"--ejercicios-de", f, "--reloj", e.Reloj}
				}
			}
		}
		a := []string{"-m", "enjambre.cadena", "comprobar", carpeta, "--desde", strconv.FormatInt(desde, 10), "--hasta", strconv.FormatInt(hasta, 10)}
		if e.Vocabulario != "" {
			a = append(a, "--vocabulario", e.Vocabulario)
		}
		if e.Corrector != "" {
			a = append(a, "--corrector", e.Corrector)
		}
		err = e.correrConAzar(ctx, largos, &r, "NO CUADRA: ", ErrNoCuadra, append(a, suyos...)...)
		return r, err
	}
}

// Los programas de Python que repiten cuentas van de uno en uno en todo el servidor, sea cual sea el puesto que lo pida: cada uno ocupa hasta 200 MB, y un servidor pequeño tiene 1 GB
// para todo. Hay dos filas: una para comprobar semanas, que puede tardar horas, y otra para lo que son segundos, que es una nota o cuál de dos ramas vale. Si no, una nota
// esperaría detrás de una semana hasta que ya no diera tiempo a firmarla.
// Lo que no hace falta para pagar tiene la suya y va por detrás de todo.
var largos, cortos, sinPrisa = make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)

// respuestasDeCuaderno son las que se leen como mucho para hacer un cuaderno: con más, no cabría en la memoria de un servidor pequeño.
const respuestasDeCuaderno = 20_000

// HechoCuaderno es lo que dice el programa que hace un cuaderno.
type HechoCuaderno struct {
	Sha256     string `json:"sha256"`
	Soluciones int    `json:"soluciones"`
	Ejercicios int    `json:"ejercicios"`
}

// ErrDespues: se ha dejado a medias porque hay que comprobar una semana, que es con lo que se paga.
var ErrDespues = errors.New("primero hay que comprobar una carrera")

// Cuaderno saca las soluciones buenas de una carrera ya comprobada (mejora/enjambre/cuaderno_comun.py) y las deja en salida, que no pasa de esos bytes. Se quita de en medio en cuanto hay que comprobar otra:
// ErrDespues.
func (e Entorno) Cuaderno(ctx context.Context, carpeta, aspirante, salida string, cabe int) (h HechoCuaderno, err error) {
	if e.VocabularioDe != nil {
		if e.Vocabulario, err = e.VocabularioDe(ctx, aspirante); err != nil {
			return h, err
		}
	}
	c, fin := context.WithCancel(ctx)
	defer fin()
	go func() {
		for ; c.Err() == nil; time.Sleep(200 * time.Millisecond) {
			if len(largos) > 0 {
				fin()
			}
		}
	}()
	a := []string{"-m", "enjambre.cuaderno_comun", carpeta, "--fichero", e.Vocabulario, "--salida", salida, "--respuestas", strconv.Itoa(respuestasDeCuaderno), "--cabe", strconv.Itoa(cabe), "--semillas"}
	if e.Corrector != "" {
		a = append(a, "--corrector", e.Corrector)
	}
	if err = e.correr(c, sinPrisa, &h, "\x00", nil, a...); c.Err() != nil && ctx.Err() == nil {
		return h, ErrDespues
	}
	return h, err
}

// Revisado es lo que queda de un cuaderno que ha dado una puerta después de volver a corregirlo.
type Revisado struct {
	Bien       int      `json:"bien"`
	Ejercicios int      `json:"ejercicios"`
	Mal        int      `json:"mal"`
	PorQue     []string `json:"por_que"` // de las primeras que no valen
}

// RevisarCuaderno fabrica otra vez cada ejercicio, corrige cada solución y deja en salida las que valen. Son segundos: si tarda mucho más, es que está hecho para que no acabe.
func (e Entorno) RevisarCuaderno(ctx context.Context, fichero, salida string) (r Revisado, err error) {
	ctx, fin := context.WithTimeout(ctx, 10*time.Minute)
	defer fin()
	return r, e.correr(ctx, sinPrisa, &r, "\x00", nil, "-m", "enjambre.cuaderno_comun", "revisar", fichero, "--salida", salida)
}

// correr lanza el programa y lee el JSON de su última línea. Si sale con 1 y lo último que dice empieza por no, no es un fallo suyo: es lo que contesta, y va con el error que.
func (e Entorno) correr(ctx context.Context, fila chan struct{}, destino any, no string, que error, a ...string) error {
	select {
	case fila <- struct{}{}:
		defer func() { <-fila }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// Python ejecuta lo que encuentre en la carpeta personal. La suya es una vacía de este puesto, y además se le dice que no mire: la temporal es de todas las cuentas del ordenador.
	casa, err := os.MkdirTemp("", "casa-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(casa)
	c := exec.CommandContext(ctx, e.Python, append([]string{"-s"}, a...)...)
	c.Dir, c.WaitDelay = e.Codigo, 5*time.Second
	// Lee ficheros que ha escrito cualquiera: no ve nada de lo que tiene este programa en su entorno, y va por detrás de lo demás.
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + casa, "PYTHONNOUSERSITE=1", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8", "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1",
		"PYTHONPATH=" + strings.Join(e.Rutas, string(os.PathListSeparator))}
	sale, falla := &tope{max: maxSalida}, &tope{max: 64 << 10}
	c.Stdout, c.Stderr = sale, falla
	bajarPrioridad(c)
	if fila == sinPrisa && len(c.Args) > 2 && c.Args[0] == "nice" {
		c.Args[2] = "19"
	}
	err = c.Run()
	var x *exec.ExitError
	switch dice := ultimaLinea(falla.b.Bytes()); {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &x) && x.ExitCode() == 1 && strings.HasPrefix(dice, no):
		return fmt.Errorf("%w: %s", que, strings.TrimPrefix(dice, no))
	case errors.As(err, &x) && x.ExitCode() == faltaAzar:
		return leerFaltan(sale.b.Bytes())
	case err != nil:
		return fmt.Errorf("el programa que lo comprueba ha fallado: %w: %s", err, dice)
	}
	if err := json.Unmarshal([]byte(ultimaLinea(sale.b.Bytes())), destino); err != nil {
		return errors.New("no entiendo lo que contesta el programa que lo comprueba")
	}
	return nil
}

func ultimaLinea(b []byte) string {
	b = bytes.TrimSpace(b)
	return string(b[bytes.LastIndexByte(b, '\n')+1:])
}

// tope guarda lo que cabe y tira lo demás.
type tope struct {
	b   bytes.Buffer
	max int
}

func (t *tope) Write(b []byte) (int, error) {
	if cabe := t.max - t.b.Len(); cabe > 0 {
		t.b.Write(b[:min(len(b), cabe)])
	}
	return len(b), nil
}

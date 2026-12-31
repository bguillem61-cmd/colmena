package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Entorno es con qué se comprueban los registros: el programa de la carrera, que está en Python (mejora/enjambre/registros.py).
type Entorno struct {
	Python      string   // el ejecutable
	Codigo      string   // la carpeta «mejora», desde la que se lanza
	Vocabulario string   // el tokenizer.json del modelo, para volver a leer las respuestas y ponerles nota
	Corrector   string   // «modulo:funcion»; vacío, el de siempre. Otro, solo en pruebas
	Rutas       []string // más sitios donde buscar módulos; solo en pruebas
	Azares      *Azares  // el azar público, para compararlo con el que lleva escrito la carrera; nil solo en pruebas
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
		a := []string{"-m", "enjambre.cadena", "comprobar", carpeta, "--desde", strconv.FormatInt(desde, 10), "--hasta", strconv.FormatInt(hasta, 10)}
		if e.Vocabulario != "" {
			a = append(a, "--vocabulario", e.Vocabulario)
		}
		if e.Corrector != "" {
			a = append(a, "--corrector", e.Corrector)
		}
		err = e.correrConAzar(ctx, &r, "NO CUADRA: ", ErrNoCuadra, a...)
		return r, err
	}
}

// correr lanza el programa y lee el JSON de su última línea. Si sale con 1 y lo último que dice empieza por no, no es un fallo suyo: es lo que contesta, y va con el error que.
func (e Entorno) correr(ctx context.Context, destino any, no string, que error, a ...string) error {
	c := exec.CommandContext(ctx, e.Python, a...)
	c.Dir, c.WaitDelay = e.Codigo, 5*time.Second
	// Lee ficheros que ha escrito cualquiera: no ve nada de lo que tiene este programa en su entorno, y va por detrás de lo demás.
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8", "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1",
		"PYTHONPATH=" + strings.Join(e.Rutas, string(os.PathListSeparator))}
	sale, falla := &tope{max: maxSalida}, &tope{max: 64 << 10}
	c.Stdout, c.Stderr = sale, falla
	bajarPrioridad(c)
	err := c.Run()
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

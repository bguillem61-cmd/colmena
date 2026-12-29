package cartera

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// ErrSinPantalla: no hay nadie delante a quien preguntar (por ejemplo, dentro de otro programa).
var ErrSinPantalla = errors.New("no hay una ventana de texto donde preguntar")

// EsPantalla dice si f es una ventana de texto con una persona delante.
func EsPantalla(f *os.File) bool { return esPantalla(f.Fd()) }

// LeerOculto pregunta algo sin que se vea lo que se escribe.
func LeerOculto(pregunta string) (string, error) {
	if !EsPantalla(os.Stdin) {
		return "", ErrSinPantalla
	}
	fmt.Fprint(os.Stderr, pregunta)
	volver, err := ocultar(os.Stdin.Fd())
	if err != nil {
		return "", fmt.Errorf("no puedo ocultar lo que se escribe: %w", err)
	}
	s, err := LeerLinea(os.Stdin)
	err = errors.Join(err, volver())
	fmt.Fprintln(os.Stderr)
	return s, err
}

// LeerLinea lee una línea sin quedarse con lo que venga detrás.
func LeerLinea(r io.Reader) (string, error) {
	s, err := bufio.NewReaderSize(io.LimitReader(r, 4096), 16).ReadString('\n')
	if err != nil && (err != io.EOF || s == "") {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

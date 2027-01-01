package ensenar

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Códigos con los que sale el proceso que enseña.
const (
	saleBien     = 0 // acabó o se le pidió parar
	saleSinFirma = 3
	saleNoPuede  = 4 // este ordenador no puede; por qué, en un «error» grave
	saleFuera    = 5 // la carrera lo ha echado
	saleNoVale   = 8 // la carrera no es lo que dice ser; por qué, en un «error» grave
)

// plazoParar es lo que se le da para acabar el lote y entregarlo. Después se le mata, con todo lo que haya abierto. Variable para poder probarlo.
var plazoParar = 90 * time.Second

// variables del entorno que pasan. Las demás no: pueden llevar la contraseña de la cartera, o cambiar lo que cargan los programas.
var variables = map[string]bool{
	"PATH": true, "HOME": true, "TMPDIR": true, "TEMP": true, "TMP": true, "LANG": true, "LC_ALL": true, "USER": true, "TZ": true,
	"SYSTEMROOT": true, "WINDIR": true, "SYSTEMDRIVE": true, "COMSPEC": true, "USERPROFILE": true, "LOCALAPPDATA": true, "APPDATA": true,
	"CUDA_VISIBLE_DEVICES": true, "NVIDIA_VISIBLE_DEVICES": true, "NVIDIA_DRIVER_CAPABILITIES": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
}

func entornoLimpio(extra []string) []string {
	var e []string
	for _, v := range os.Environ() {
		if n, _, ok := strings.Cut(v, "="); ok && variables[strings.ToUpper(n)] {
			e = append(e, v)
		}
	}
	return append(e, extra...)
}

// orden es lo que hay que lanzar.
type orden struct {
	Python, Carpeta string
	Args            []string // después de «python -u -s»; los números de los descriptores ya van puestos
	Entorno         []string
	Marca           string    // una variable, NOMBRE=valor, que heredan todos sus hijos: por ella se encuentran, aunque él ya no esté
	Salida          io.Writer // su registro
	Firmante        Firmante
	Suceso          func(suceso)
}

// Los dos descriptores que hereda el proceso. Los da la forma en que Go los pasa: el primero extra es el 3.
const (
	descriptorFirma  = "3"
	descriptorEstado = "4"
)

// proceso en marcha.
type proceso struct {
	cmd    *exec.Cmd
	marca  string
	fin    chan struct{} // cerrado cuando ya no existe y se ha leído todo lo que contó
	codigo int           // válido tras fin; -1 si murió por una señal
	err    error
}

// parar le pide que acabe y, si no lo hace a tiempo, lo mata con todos sus hijos.
func (p *proceso) parar() { p.pararEn(plazoParar) }

func (p *proceso) pararEn(plazo time.Duration) {
	if p.vivo() {
		pedirFin(p.cmd)
		t := time.NewTimer(plazo)
		defer t.Stop()
		select {
		case <-p.fin:
		case <-t.C:
		}
	}
	p.matar()
}

func (p *proceso) vivo() bool {
	select {
	case <-p.fin:
		return false
	default:
		return true
	}
}

// matar no deja nada vivo de ese proceso.
func (p *proceso) matar() {
	if p.vivo() {
		matarTodo(p.cmd, p.marca)
		<-p.fin
	}
}

func codigoDe(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}

// correrUna lanza una orden de Python corta, sin canales, y devuelve lo que ha dicho.
func correrUna(ctx context.Context, python, carpeta string, args, entorno []string) (string, error) {
	q := exec.CommandContext(ctx, python, args...)
	q.Dir, q.Env = carpeta, entorno
	b, err := q.CombinedOutput()
	return string(b), err
}

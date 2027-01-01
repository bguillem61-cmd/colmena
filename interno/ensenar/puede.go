package ensenar

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/descarga"
	"colmena/interno/motor"
)

// Lo que hace falta para enseñar. Las tarjetas y la memoria dicen siempre algo menos de lo que pone en la caja: una de 24 GB, 23,99; y un
// ordenador de 32 GB, unos 31.
const (
	tarjetaGrande = 23 << 30 // de «24 GB»: el modelo entero cabe en ella
	tarjetaChica  = 11 << 30 // de «12 GB»: los especialistas se quedan en la memoria del ordenador
	memoriaPoca   = 30e9     // con la grande, «32 GB»
	memoriaMucha  = 58e9     // con la chica, «60 GB»
)

// conChicas deja enseñar con tarjetas de 12 GB. Está apagado: funciona, y una RTX 3060 da los mismos resultados que las grandes, pero escribe a 48 fichas
// por segundo, diez veces menos que una de 24 GB (medido el 31-12-2026, mejora/enjambre/LEEME.md), y el programa instalado no se ha probado así.
var conChicas = false

// Equipo es lo que importa de un ordenador para saber si puede enseñar.
type Equipo struct {
	SO, Arq     string
	Memoria     uint64        // bytes en total; 0 si no se sabe
	Disco       uint64        // bytes libres donde se guardan los datos
	Bajado      int64         // lo que ya se bajó otra vez: no hace falta sitio para ello
	Tarjeta     motor.Grafica // la de NVIDIA con más memoria; vacía si no hay
	Cual        int           // qué número tiene, contando desde 0 por el orden en que están puestas
	Controlador int           // 580 en «580.95.05»; 0 si no contesta
}

// Respuesta de si este ordenador puede enseñar.
type Respuesta struct {
	Puede      bool   `json:"puede"`
	Motivo     string `json:"motivo"`      // una frase: con qué enseñaría o qué le falta
	Otra       string `json:"otra"`        // qué otra cosa puede hacer, si no puede
	ConMemoria bool   `json:"con_memoria"` // parte del modelo se queda en la memoria del ordenador: va más despacio
}

// Puede mira si este ordenador puede enseñar a una IA, según lo que pide.
func Puede(datos string, p aspirantes.Pide) Respuesta { return esteEquipo(datos).Puede(p) }

// comoLaGrande dice si a una IA se le aplican las reglas de la de siempre: las suyas no se saben, o pide una tarjeta como la suya.
func comoLaGrande(p aspirantes.Pide) bool {
	return p.Tarjeta == 0 || p.Tarjeta >= aspirantes.MaxTarjeta
}

func esteEquipo(datos string) Equipo {
	x := motor.EsteEquipo()
	e := Equipo{SO: x.SO, Arq: x.Arq, Memoria: x.RAM, Bajado: Ocupa(datos)}
	for i, g := range x.Graficas {
		if g.Total > e.Tarjeta.Total {
			e.Tarjeta, e.Cual = g, i
		}
	}
	if e.Tarjeta.Total > 0 {
		e.Controlador = controlador()
	}
	e.Disco = descarga.EspacioLibre(datos)
	return e
}

const otraCosa = "Sí puede examinar a la IA y contestar preguntas, si le cabe: la grande pide 32 GB de memoria o una tarjeta de 24, y la pequeña, 8 GB de memoria. Poner una mesa no pide tarjeta."

// bytesGrande es lo que ocupa la IA grande. El sitio que pide la ficha del taller la cuenta.
const bytesGrande = 22_360_456_160

// Puede aplica las reglas. El motivo es siempre una sola frase que entiende cualquiera.
func (e Equipo) Puede(p aspirantes.Pide) Respuesta {
	// El sitio en el disco, con todo por bajar, y el controlador, porque PyTorch no arranca con uno más viejo, los dice la ficha del taller.
	hace := ficha().Hace
	no := func(f string, a ...any) Respuesta { return Respuesta{Motivo: fmt.Sprintf(f, a...), Otra: otraCosa} }
	gb := func(n float64) string { return strconv.Itoa(int(n/1e9+0.5)) + " GB" }
	grande, memoria := int64(tarjetaGrande), memoriaPoca
	if !comoLaGrande(p) {
		grande, memoria = int64(p.Tarjeta-1)<<30, 0.94e9*float64(p.Memoria)
		if p.Modelo > 0 {
			hace.Disco += float64(p.Modelo-bytesGrande) / 1e9
		} else { // si no se sabe lo que ocupa: un modelo que cabe en esa tarjeta ocupa en el disco menos que ella
			hace.Disco += float64(p.Tarjeta - aspirantes.MaxTarjeta)
		}
	}
	switch t := e.Tarjeta; {
	case e.SO != "linux":
		return no("Enseñar todavía es solo para ordenadores con Linux y una tarjeta gráfica de NVIDIA.")
	case e.Arq != "amd64":
		return no("Enseñar todavía es solo para ordenadores con procesador Intel o AMD de 64 bits y una tarjeta gráfica de NVIDIA.")
	case t.Total == 0:
		return no("No encuentro ninguna tarjeta gráfica de NVIDIA con su controlador en marcha: hace falta una de %d GB.", redondo(grande)+1)
	case t.Total < grande && !(conChicas && comoLaGrande(p)):
		return no("Tu tarjeta (%s) tiene %d GB y para enseñar hace falta una de %d.", t.Texto, redondo(t.Total), redondo(grande)+1)
	case t.Total < tarjetaChica:
		return no("Tu tarjeta (%s) tiene %d GB y hacen falta 12 o más.", t.Texto, redondo(t.Total))
	case e.Controlador > 0 && e.Controlador < hace.Controlador:
		return no("El controlador de tu tarjeta es el %d y hace falta el %d o uno más nuevo: actualízalo y vuelve a probar.", e.Controlador, hace.Controlador)
	case e.Memoria > 0 && float64(e.Memoria) < memoria:
		return no("Este ordenador tiene %s de memoria y hacen falta %d GB.", gb(float64(e.Memoria)), int(memoria/0.94e9+0.5))
	case t.Total < grande && e.Memoria > 0 && e.Memoria < memoriaMucha:
		return no("Con una tarjeta de %d GB hacen falta 60 GB de memoria, y este ordenador tiene %s. Con una tarjeta de 24 GB bastan 32.", redondo(t.Total), gb(float64(e.Memoria)))
	}
	if falta := hace.Disco*1e9 - float64(e.Bajado); e.Disco > 0 && float64(e.Disco) < max(falta, 5e9) {
		return no("Hacen falta %s libres en el disco y quedan %s.", gb(max(falta, 5e9)), gb(float64(e.Disco)))
	}
	r := Respuesta{Puede: true, Motivo: fmt.Sprintf("Este ordenador puede enseñar con su tarjeta %s.", e.Tarjeta.Texto)}
	if e.Tarjeta.Total < grande {
		r.ConMemoria = true
		r.Motivo = fmt.Sprintf("Este ordenador puede enseñar con su tarjeta %s y parte de su memoria. Irá más despacio que con una de 24 GB.", e.Tarjeta.Texto)
	}
	return r
}

// Lo que tiene que quedar libre en la tarjeta para empezar. Con la grande, lo que ocupa el modelo; un escritorio encendido gasta alrededor de 1 GB.
const (
	libreGrande = 21.5e9
	libreChica  = 10.5e9
)

// sitioEnLaTarjeta mira, justo antes de usarla, que no la tenga otro programa. Es un fallo que se arregla solo: se vuelve a intentar.
func sitioEnLaTarjeta(e Equipo, libre int64, p aspirantes.Pide) error {
	hace := int64(libreGrande)
	if !comoLaGrande(p) {
		hace = int64(p.Tarjeta) * 7e8
	} else if e.Tarjeta.Total < tarjetaGrande {
		hace = libreChica
	}
	if e.Tarjeta.Total == 0 || libre <= 0 || libre >= hace {
		return nil // si no se sabe, se intenta
	}
	return &Averia{Texto: fmt.Sprintf("Otro programa está usando tu tarjeta: quedan %s libres y hacen falta %s. Ciérralo y seguiré solo.", descarga.Tamano(libre), descarga.Tamano(hace))}
}

// libreEn dice cuánta memoria le queda ahora a una tarjeta. 0 si no se sabe.
func libreEn(ctx context.Context, cual int) int64 {
	c, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	b, err := exec.CommandContext(c, "nvidia-smi", "-i", strconv.Itoa(cual), "--query-gpu=memory.free", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n << 20
}

func redondo(n int64) int64 { return (n + 1<<29) >> 30 }

// controlador es la primera cifra de la versión del controlador de NVIDIA. 0 si no se sabe.
func controlador() int {
	c, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	b, err := exec.CommandContext(c, "nvidia-smi", "--query-gpu=driver_version", "--format=csv,noheader").Output()
	if err != nil {
		return 0
	}
	n, _, _ := strings.Cut(strings.TrimSpace(string(b)), ".")
	v, _ := strconv.Atoi(n)
	return v
}

// Ocupa es lo que ya hay bajado para enseñar, contando el modelo, que se comparte con el de contestar.
func Ocupa(datos string) int64 { return SeBorra(datos, true) }

// SeBorra es lo que quitaría Borrar: lo que se le dice a la persona antes de que lo pulse.
func SeBorra(datos string, conModelo bool) int64 {
	var n int64
	l := []string{Carpeta(datos)}
	for i := range ficha().Motor.Juegos {
		l = append(l, carpetaCUDA(datos, i))
	}
	if conModelo {
		l = append(l, filepath.Join(descarga.CarpetaModelos(datos), modeloGrande))
	}
	for _, d := range l {
		_ = filepath.WalkDir(d, func(ruta string, x os.DirEntry, err error) error {
			if ruta == carpetaModelo(datos) {
				return filepath.SkipDir // es otro nombre del mismo fichero: no ocupa
			}
			if err == nil && x.Type().IsRegular() {
				if i, err := x.Info(); err == nil {
					n += i.Size()
				}
			}
			return nil
		})
	}
	return n
}

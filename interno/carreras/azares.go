package carreras

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/azar"
)

// Azares son las rondas de azar público que hacen falta para comprobar carreras. Los apuntes traen escrito el azar de sus sorteos; quien lo escribe podría
// poner el que le conviniera, y elegir así quién le repasa. Por eso el programa que comprueba lo compara con el de verdad, que le da este. Cada ronda se pide
// una vez, con su firma comprobada, y se queda en un fichero.
type Azares struct {
	Fuente  azar.Fuente
	Fichero string           // donde se guardan; vacío = solo en la memoria
	Ahora   func() time.Time // solo para pruebas

	mu    sync.Mutex
	leido bool
	m     map[uint64]string
}

const (
	faltaAzar  = 7      // con esto sale el programa que comprueba si le falta alguna ronda, y dice cuáles
	maxRondas  = 50_000 // que puede pedir de una vez: una carrera de un mes no llega a la décima parte
	rondasALaV = 8      // que se piden a la vez
	maxGuarda  = 200_000
)

// imposible es lo que se le dice de una ronda que no ha salido todavía, o que no existe: nadie puede haberla escrito, y no le cuadrará.
var imposible = strings.Repeat("0", 64)

func (a *Azares) leer() {
	if a.leido {
		return
	}
	a.leido, a.m = true, map[uint64]string{}
	if a.Fichero == "" {
		return
	}
	var x map[string]string
	if b, err := os.ReadFile(a.Fichero); err == nil && json.Unmarshal(b, &x) == nil {
		for r, v := range x {
			if n, err := strconv.ParseUint(r, 10, 64); err == nil && reID.MatchString(v) {
				a.m[n] = v
			}
		}
	}
}

// Con da las que se tienen y las que se piden, para escribirlas en el fichero que lee el programa.
func (a *Azares) Con(ctx context.Context, rondas []uint64) (map[string]string, error) {
	if len(rondas) > maxRondas {
		return nil, fmt.Errorf("el programa que comprueba una carrera pide %d rondas de azar", len(rondas))
	}
	ahora := time.Now
	if a.Ahora != nil {
		ahora = a.Ahora
	}
	ultima := azar.Ronda(ahora().Unix())
	r, quiero := map[string]string{}, map[uint64]bool{}
	a.mu.Lock()
	a.leer()
	var faltan []uint64
	for _, n := range rondas {
		if n == 0 || n > ultima {
			r[strconv.FormatUint(n, 10)] = imposible
		} else if a.m[n] == "" && !quiero[n] {
			quiero[n], faltan = true, append(faltan, n)
		}
	}
	a.mu.Unlock()
	valores, fallos := make([]string, len(faltan)), make([]error, len(faltan))
	turno := make(chan struct{}, rondasALaV)
	var w sync.WaitGroup
	for i, n := range faltan {
		w.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			if ctx.Err() != nil {
				fallos[i] = ctx.Err()
				return
			}
			c, fin := context.WithTimeout(ctx, 2*time.Minute)
			defer fin()
			v, err := a.Fuente.Pedir(c, n)
			valores[i], fallos[i] = hex.EncodeToString(v.Azar[:]), err
		})
	}
	w.Wait()
	a.mu.Lock()
	defer a.mu.Unlock()
	nuevas := 0
	for i, n := range faltan {
		if fallos[i] == nil {
			a.m[n] = valores[i]
			nuevas++
		}
	}
	if nuevas > 0 && a.Fichero != "" { // aunque alguna falle, lo bajado no se vuelve a pedir
		a.podar()
		x := make(map[string]string, len(a.m))
		for n, v := range a.m {
			x[strconv.FormatUint(n, 10)] = v
		}
		b, _ := json.Marshal(x)
		fallos = append(fallos, escribir(a.Fichero, b))
	}
	if err := errors.Join(fallos...); err != nil {
		return nil, fmt.Errorf("no consigo el azar público de alguna ronda: %w", err)
	}
	for n, v := range a.m {
		r[strconv.FormatUint(n, 10)] = v
	}
	return r, nil
}

// podar deja las más nuevas. Con a.mu tomado.
func (a *Azares) podar() {
	if len(a.m) <= maxGuarda {
		return
	}
	l := make([]uint64, 0, len(a.m))
	for n := range a.m {
		l = append(l, n)
	}
	slices.Sort(l)
	for _, n := range l[:len(l)-maxGuarda/2] {
		delete(a.m, n)
	}
}

// correrConAzar lanza el programa que comprueba dándole el azar público que pida. La primera vez no se sabe qué rondas quiere: lo dice él.
func (e Entorno) correrConAzar(ctx context.Context, fila chan struct{}, destino any, no string, que error, a ...string) error {
	if e.Azares == nil {
		return e.correr(ctx, fila, destino, no, que, a...)
	}
	f, err := os.CreateTemp("", "azar-")
	if err != nil {
		return err
	}
	f.Close()
	defer os.Remove(f.Name())
	pedidas := map[uint64]bool{}
	var rondas []uint64
	for range 4 { // cada vez pide todas las que le faltan: con dos basta
		x, err := e.Azares.Con(ctx, rondas)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(x)
		if err := os.WriteFile(f.Name(), b, 0o600); err != nil {
			return err
		}
		err = e.correr(ctx, fila, destino, no, que, append(slices.Clone(a), "--azar-de", f.Name())...)
		var falta errFaltaAzar
		if !errors.As(err, &falta) {
			return err
		}
		antes := len(rondas)
		for _, n := range falta.rondas {
			if !pedidas[n] {
				pedidas[n], rondas = true, append(rondas, n)
			}
		}
		if len(rondas) == antes {
			return errors.New("el programa que comprueba una carrera pide otra vez las mismas rondas de azar")
		}
	}
	return errors.New("el programa que comprueba una carrera no para de pedir rondas de azar")
}

// errFaltaAzar: el programa que comprueba necesita esas rondas.
type errFaltaAzar struct{ rondas []uint64 }

func (e errFaltaAzar) Error() string {
	return fmt.Sprintf("faltan %d rondas de azar público", len(e.rondas))
}

func leerFaltan(b []byte) error {
	var x struct {
		Rondas []uint64 `json:"faltan_rondas"`
	}
	if json.Unmarshal([]byte(ultimaLinea(b)), &x) != nil || len(x.Rondas) == 0 {
		return errors.New("no entiendo qué rondas de azar pide el programa que comprueba")
	}
	return errFaltaAzar{x.Rondas}
}

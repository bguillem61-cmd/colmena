//go:build pruebas

package motor

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"colmena/interno/tipos"
)

// Falso es un modelo de mentira, instantáneo y determinista, SOLO para pruebas automáticas.
// Los programas publicados se compilan sin la etiqueta "pruebas" y no lo contienen.
type Falso struct {
	Base
	Variante int    // distinta de 0 imita a quien usa otro modelo
	Modelo   string // sha256 del que dice ser; vacío = todo ceros
	Parche   string // sha256 de lo aprendido que dice llevar; vacío = nada
}

func NuevoFalso(variante int) (*Falso, error) {
	f := &Falso{Variante: variante}
	f.Base = NuevaBase(f, []int32{1}, []int32{0})
	return f, nil
}

// FalsoDe da un modelo de mentira distinto para cada sha256, y otro si además lleva algo aprendido.
func FalsoDe(sha, parche string) (Motor, error) {
	n := 0
	for _, s := range []string{sha, parche} {
		if s == "" {
			continue
		}
		x, err := strconv.ParseUint(s[:min(4, len(s))], 16, 16)
		if err != nil {
			return nil, err
		}
		n ^= int(x)
	}
	f, err := NuevoFalso(n)
	f.Modelo, f.Parche = sha, strings.ToLower(parche)
	return f, err
}

// pausaFalso permite que el modelo de mentira tarde en escribir (RED_FALSO_MS por ficha), para apagar
// cosas a mitad de una respuesta.
var pausaFalso = func() time.Duration {
	n, _ := strconv.Atoi(os.Getenv("RED_FALSO_MS"))
	return time.Duration(n) * time.Millisecond
}()

// inventaFalso hace de tramposo (RED_FALSO_INVENTA=1): contesta fichas cualquiera, sin usar el modelo, y declara toda la
// evidencia que cabe.
var inventaFalso = os.Getenv("RED_FALSO_INVENTA") != ""

// largasFalso (RED_FALSO_LARGAS=1) hace que a las personas les escriba siempre todas las fichas que piden. Si no, acaba cuando le toca por sorteo, y
// una prueba no sabe cuánto tiempo tendrá ocupado al equipo.
var largasFalso = os.Getenv("RED_FALSO_LARGAS") != ""

func (f *Falso) Siguientes(ctx context.Context, x []int32) ([]Paso, error) {
	if pausaFalso > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pausaFalso):
		}
	}
	u := int(x[len(x)-1]) + f.Variante*31
	o := make([]Paso, 0, 64)
	for i := 0; i < 64; i++ {
		id := (i*17 + u*7) % 900
		o = append(o, Paso{int32(id + 2), float64((id*7919+u*104729)%10007) / 2500})
	}
	if len(x) > 40 && u%11 == 0 {
		o = append(o, Paso{1, 4.1})
	}
	return o, nil
}

func (f *Falso) Info() Info {
	i := Info{Motor: "falso", Clase: "falso", Modelo: f.Modelo, Parche: f.Parche, Falso: true, MaxCtx: 4096}
	if i.Modelo == "" {
		i.Modelo = strings.Repeat("0", 64)
	}
	return i
}

func (f *Falso) Fichas(_ context.Context, s string) ([]int32, error) {
	var r []int32
	for _, p := range strings.Fields(s) {
		h := 0
		for _, c := range p {
			h = (h*31 + int(c)) % 900
		}
		r = append(r, int32(h+2))
	}
	if len(r) == 0 {
		r = []int32{2}
	}
	return r, nil
}

func (f *Falso) Texto(_ context.Context, x []int32) (string, error) {
	var b strings.Builder
	for _, i := range x {
		b.WriteString("p")
		b.WriteString(string(rune('a' + i%26)))
		b.WriteString(" ")
	}
	return b.String(), nil
}

func (f *Falso) Generar(ctx context.Context, p Peticion, cada func(int32, string)) (Respuesta, error) {
	if inventaFalso {
		r := Respuesta{Fichas: make([]int32, p.MaxFichas), Fin: "largo", W: tipos.MaxEvidencia(p.MaxFichas - 1)}
		for i := range r.Fichas {
			r.Fichas[i] = int32(2 + (int(uint16(p.Muestreo.Semilla))+i*i)%900)
		}
		return r, nil
	}
	b := f.Base
	if largasFalso && p.Muestreo.Marca {
		b.Prohibidas = conjunto([]int32{0, 1}) // la 1 es la de acabar
	}
	return b.Generar(ctx, p, func(i int32) {
		if cada != nil {
			s, _ := f.Texto(ctx, []int32{i})
			cada(i, s)
		}
	})
}

func (f *Falso) Revisar(ctx context.Context, p Peticion, r Respuesta) (tipos.Revision, error) {
	return f.Base.Revisar(ctx, p, r)
}

func (f *Falso) Cerrar() error { return nil }

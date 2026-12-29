package motor

import (
	"context"
	"math"
)

// Las dos únicas respuestas posibles del detector. Nunca se dice que un texto sea "de una persona":
// un texto corto, traducido o retocado pierde la marca, y cualquiera puede usar el modelo sin ella.
const (
	LlevaMarca  = "lleva la marca"
	NoLoSabemos = "no lo sabemos"
)

const (
	minFichasMarca = 200   // con menos texto no se contesta que sí
	maxAzarMarca   = 0.001 // probabilidad máxima de que sea casualidad
	varianzaMarca  = 0.82  // 0,9² + 0,1²: cada ficha sin marca suma de media 1 con esta varianza
)

// Deteccion es el resultado de buscar la marca pública en un texto.
type Deteccion struct {
	Lleva     bool    `json:"lleva"`
	Respuesta string  `json:"respuesta"` // LlevaMarca o NoLoSabemos
	Fichas    int     `json:"fichas"`    // fichas que cuentan
	Azar      float64 `json:"azar"`      // probabilidad de ver algo así por casualidad
}

// Detectar busca la marca pública. Solo usa las claves públicas y el diccionario del modelo.
func Detectar(ctx context.Context, m Motor, texto string) (Deteccion, error) {
	f, err := m.Fichas(ctx, texto)
	if err != nil {
		return Deteccion{Respuesta: NoLoSabemos}, err
	}
	return DetectarFichas(f), nil
}

// DetectarFichas es Detectar para un texto que ya está en fichas.
func DetectarFichas(f []int32) Deteccion {
	n, x := puntosMarca(f)
	d := Deteccion{Respuesta: NoLoSabemos, Fichas: n, Azar: 1}
	if n > 0 {
		d.Azar = colaGamma(float64(n)/varianzaMarca, x/varianzaMarca)
	}
	if n >= minFichasMarca && d.Azar < maxAzarMarca {
		d.Lleva, d.Respuesta = true, LlevaMarca
	}
	return d
}

// puntosMarca suma lo que cada ficha se parece a haber sido elegida con las claves públicas. Se
// saltan las cuatro primeras y los grupos de cuatro repetidos, que se escriben sin marca.
func puntosMarca(f []int32) (int, float64) {
	vistos := map[contexto4]bool{}
	n, x := 0, 0.0
	for t := 4; t < len(f); t++ {
		c := contexto4{f[t-4], f[t-3], f[t-2], f[t-1]}
		if vistos[c] {
			continue
		}
		vistos[c] = true
		x += -0.9*math.Log1p(-uClave(claveA, c, f[t])) - 0.1*math.Log1p(-uClave(claveB, c, f[t]))
		n++
	}
	return n, x
}

// colaGamma es Q(a, x), la función gamma incompleta superior regularizada.
func colaGamma(a, x float64) float64 {
	if x <= 0 || a <= 0 {
		return 1
	}
	lg, _ := math.Lgamma(a)
	base := math.Exp(-x + a*math.Log(x) - lg)
	if x < a+1 { // serie
		s, t := 1/a, 1/a
		for i := 1; i < 100000; i++ {
			t *= x / (a + float64(i))
			s += t
			if t < s*1e-16 {
				break
			}
		}
		return math.Max(0, 1-s*base)
	}
	const minimo = 1e-300 // fracción continua (método de Lentz)
	b := x + 1 - a
	c, d := 1/minimo, 1/b
	h := d
	for i := 1; i < 100000; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		if d = an*d + b; math.Abs(d) < minimo {
			d = minimo
		}
		if c = b + an/c; math.Abs(c) < minimo {
			c = minimo
		}
		d = 1 / d
		k := d * c
		h *= k
		if math.Abs(k-1) < 1e-15 {
			break
		}
	}
	return math.Min(1, base*h)
}

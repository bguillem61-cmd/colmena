package motor

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"colmena/interno/tipos"
)

//go:embed autotest.json
var autotestJSON []byte

// RAutoprueba: desviación máxima total, en milésimas, para empezar a trabajar (0,05).
const RAutoprueba = 50

// ErrSinReferencias: el programa no trae respuestas de referencia para ese modelo.
var ErrSinReferencias = errors.New("este programa no trae respuestas de prueba para ese modelo: hay que actualizarlo")

// referencia es una respuesta conocida que cualquier ordenador debe poder repetir.
type referencia struct {
	Entrada []int32 `json:"entrada"`
	TMil    int     `json:"t_mil"`
	MinPMil int     `json:"min_p_mil"`
	K       int     `json:"k"`
	Semilla string  `json:"semilla"` // en texto: los navegadores pierden cifras
	Max     int     `json:"max_fichas"`
	Fichas  []int32 `json:"fichas"`
	Fin     string  `json:"fin"`
}

type juego struct {
	Motor  string       `json:"motor"`
	Modelo string       `json:"modelo"` // sha256
	Parche string       `json:"parche"`
	Casos  []referencia `json:"casos"`
}

func juegos() ([]juego, error) {
	var j []juego
	if err := json.Unmarshal(autotestJSON, &j); err != nil {
		return nil, fmt.Errorf("respuestas de referencia dañadas: %w", err)
	}
	return j, nil
}

// ResultadoAutoprueba en milésimas, como todo lo que se compara.
type ResultadoAutoprueba struct {
	Bien     bool             `json:"bien"`
	R        int64            `json:"r"` // desviación total
	Casos    []tipos.Revision `json:"casos"`
	Segundos float64          `json:"segundos"`
}

// TieneReferencias dice si Autoprueba puede comprobar un modelo.
func TieneReferencias(man tipos.Manifiesto) bool {
	_, err := buscarJuego(man)
	return err == nil
}

func buscarJuego(man tipos.Manifiesto) (juego, error) {
	l, err := juegos()
	if err != nil {
		return juego{}, err
	}
	p := ""
	if man.Parche != nil {
		p = strings.ToLower(man.Parche.Sha256)
	}
	for _, j := range l {
		if j.Motor == VersionMotor && j.Modelo == strings.ToLower(man.Modelo.Sha256) && j.Parche == p && len(j.Casos) > 0 {
			return j, nil
		}
	}
	return juego{}, ErrSinReferencias
}

// Autoprueba repite respuestas conocidas con el motor de este ordenador. Si no salen iguales dentro
// de la tolerancia, el ordenador (o su tarjeta gráfica) no debe trabajar: sus cuentas no servirían y
// los demás las darían por malas.
func Autoprueba(ctx context.Context, m Motor, man tipos.Manifiesto) (ResultadoAutoprueba, error) {
	j, err := buscarJuego(man)
	if err != nil {
		return ResultadoAutoprueba{}, err
	}
	return j.probar(ctx, m)
}

func (j juego) probar(ctx context.Context, m Motor) (ResultadoAutoprueba, error) {
	ini := time.Now()
	res := ResultadoAutoprueba{Bien: true}
	var num, den int64
	for _, c := range j.Casos {
		s, err := strconv.ParseInt(c.Semilla, 10, 64)
		if err != nil {
			return res, fmt.Errorf("respuestas de referencia dañadas: %w", err)
		}
		v, err := m.Revisar(ctx, Peticion{Entrada: c.Entrada, MaxFichas: c.Max, Muestreo: Muestreo{TMil: c.TMil, MinPMil: c.MinPMil, K: c.K, Semilla: s}},
			Respuesta{Fichas: c.Fichas, Fin: c.Fin, W: tipos.SinDicha})
		if err != nil {
			res.Bien = false
			return res, err
		}
		res.Casos = append(res.Casos, v)
		t := escalaMil(c.TMil)
		num += v.SumaM * t / 1000 * t / 1000
		den += v.SumaW
		if v.Marca == "fin" || v.Marca == "prohibida" {
			res.Bien = false
		}
	}
	res.Segundos = time.Since(ini).Seconds()
	if den == 0 {
		res.Bien = false
		return res, errors.New("las respuestas de referencia no sirven para medir nada")
	}
	res.R = num * 1000 / den
	res.Bien = res.Bien && res.R <= RAutoprueba
	return res, nil
}

// AbrirProbado abre el motor y no lo entrega hasta que repite bien las respuestas de referencia. Si se
// pidió tarjeta gráfica y falla, lo intenta solo con el procesador. Es la forma normal de abrirlo
// para trabajar en la red.
func AbrirProbado(ctx context.Context, cfg CfgLlama) (*Llama, ResultadoAutoprueba, error) {
	if _, err := buscarJuego(cfg.Manifiesto); err != nil {
		return nil, ResultadoAutoprueba{}, err
	}
	for {
		m, err := AbrirLlamaCtx(ctx, cfg)
		var r ResultadoAutoprueba
		if err == nil {
			m.aviso("Comprobando que este ordenador hace bien las cuentas…")
			if r, err = Autoprueba(ctx, m, cfg.Manifiesto); err == nil && r.Bien {
				return m, r, nil
			}
			m.Cerrar()
		}
		if ctx.Err() != nil {
			return nil, r, ctx.Err()
		}
		if cfg.Dispositivo == "" {
			if err == nil {
				err = fmt.Errorf("este ordenador no obtiene los mismos resultados que los demás (desviación %d, máximo %d): por ahora no puede ayudar", r.R, RAutoprueba)
			}
			return nil, r, err
		}
		cfg.Dispositivo = ""
		if cfg.Aviso != nil {
			cfg.Aviso("La tarjeta gráfica no da resultados fiables: se usa solo el procesador.")
		}
	}
}

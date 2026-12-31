package ensenar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Las carreras de una aspirante no las abren los servidores con puesto: las lleva cualquiera. Una mesa suya abre la de cada semana, que sigue desde donde acabó la anterior, hasta que la paran. Si quien la
// abría se va, la siguiente la abre otra de las que la copiaban: así una aspirante no depende de quien la presentó.

// unaSemana lleva la carrera de esta semana: la que se dejó a medias, la que ya esté en marcha o, si no hay ninguna, una nueva.
func (c ConfigMesa) unaSemana(ctx context.Context, python, codigo string) error {
	if por := c.disco(discoParaEmpezar); por != "" {
		return errors.New(por)
	}
	if err := c.puertoLibre(); err != nil {
		return err
	}
	empieza := time.Unix(c.Serie.Semana.Genesis, 0)
	if falta := time.Until(empieza); falta > 0 {
		c.Dice("La red empieza el " + empieza.UTC().Format("02-01-2006 a las 15:04 UTC") + ". Espero hasta entonces.")
		if !dormir(ctx, falta) {
			return nil
		}
	}
	propia := filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)
	hay, aqui, err := c.enMarcha(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if err == nil {
		if hay[0].Carrera == aqui.Carrera {
			return c.llevar(ctx, python, codigo, propia, []string{"servir"}, c.hastaOtra(ctx))
		}
		if !c.SoloSigue {
			c.Dice("Esta semana ya hay una carrera de esta IA, y solo cuenta una: la sigo, y guardo una copia.")
		}
		c.hacerSitio(hay[0].Carrera)
		return c.seguir(ctx, python, codigo, hay, c.hastaOtra(ctx))
	}
	if c.YaEsLaDeLaRed != nil && c.YaEsLaDeLaRed() {
		c.Dice("Esta IA ya es la que contesta en la red: sus carreras las abren los nueve puestos. Copio la que haya.")
		return ErrNinguna
	}
	antes, desde := c.laDeAntes()
	if antes.Carrera == "" { // si aquí no hay ninguna de otra semana, puede que la tenga otra mesa
		if l := c.acabadas(ctx); len(l) > 0 {
			c.Dice("Copio la carrera anterior de esta IA, para que la siguiente parta de donde acabó.")
			empezo := time.Now()
			return c.seguir(ctx, python, codigo, l, func(_ Mesa, acabada time.Duration) string {
				if acabada < 0 && time.Since(empezo) < 20*time.Minute {
					return ""
				}
				return "Ya tengo la carrera anterior."
			})
		}
	}
	if c.SoloSigue {
		if antes.Carrera == "" {
			return ErrNinguna
		}
		if !strings.EqualFold(antes.Primera, c.Firmante.Cuenta()) { // se le da tiempo a quien abrió la de antes. Y las demás esperan cada una lo suyo, para no abrir varias a la vez
			plazo := min(20*time.Minute, time.Duration(c.Serie.Semana.Dura/7)*time.Second)
			espera := plazo + rand.N(plazo)
			c.Dice(fmt.Sprintf("Nadie ha abierto todavía la carrera de esta semana. Si en %s no la abre nadie, la abro yo.", enLetra(espera)))
			for hasta := time.Now().Add(espera); time.Now().Before(hasta); {
				if !dormir(ctx, min(cadaBusqueda, espera/8)) {
					return nil
				}
				if _, _, err := c.enMarcha(ctx); err == nil || ctx.Err() != nil {
					return nil
				}
			}
		}
	}
	c.archivar()
	c.Serie.Sigue = desde
	err = c.abrir(ctx, python, codigo, propia)
	if errors.Is(err, errSinLista) { // desde donde empezó la primera, sí se puede
		c.Dice(mayuscula(err.Error()) + ". Abro una que no la sigue.")
		c.Serie.Sigue = nil
		err = c.abrir(ctx, python, codigo, propia)
	}
	if err != nil {
		return err
	}
	if x, err := leerCarpeta(propia); err == nil {
		c.hacerSitio(x.Carrera)
	}
	return c.llevar(ctx, python, codigo, propia, []string{"servir"}, c.hastaOtra(ctx))
}

// enMarcha da las mesas de la carrera de esta semana que conviene, y la que abrió este ordenador, si sigue. Cuenta también aquella de la que solo quede la copia de aquí: sus equipos volverán en cuanto la vean.
func (c ConfigMesa) enMarcha(ctx context.Context) (l []Mesa, mia Mesa, err error) {
	var aqui []Mesa
	for _, d := range Carreras(c.Datos) {
		x, err := leerCarpeta(d)
		if err != nil || x.Fin || !c.Serie.Semana.Vive(x.Desde/1000, time.Now().Unix()) || c.Buscador.Paga != nil && c.Buscador.Paga(x) != "" {
			continue
		}
		if aqui = append(aqui, x); filepath.Base(d) == carpetaPropia {
			mia = x
		}
	}
	l, _, err = c.Buscador.buscar(ctx, aqui...)
	if err == nil && l[0].NoPaga != "" {
		err = ErrNinguna
	}
	return l, mia, err
}

// hastaOtra dice cuándo hay que dejar una carrera de una aspirante: cuando acaba su semana, y los puestos han tenido tiempo de copiar el final, que sin él no la pagan; o si hay otra mejor.
func (c ConfigMesa) hastaOtra(ctx context.Context) func(Mesa, time.Duration) string {
	mirado, s := time.Now(), c.Serie.Semana
	return func(m Mesa, acabada time.Duration) string {
		switch {
		case !s.Vive(m.Desde/1000, time.Now().Unix()) && (acabada < 0 || acabada >= min(20*time.Minute, time.Duration(s.Dura/20)*time.Second)):
			return "Ha acabado la semana de esta carrera: paso a la de esta."
		case m.Perdida:
			c.Buscador.Descartar(m.Carrera)
			return "La mesa que llevaba esta carrera se ha ido en los primeros pasos y nadie puede seguirla: la dejo."
		case acabada < 0 && time.Since(mirado) >= cadaBusqueda:
			if mirado = time.Now(); c.Buscador.Mejor(ctx, m) != nil {
				return "Hay otra carrera en la que conviene estar: paso a ella."
			}
		}
		return ""
	}
}

// laDeAntes es la última carrera de esta aspirante que hay guardada aquí, acabara o no, y el último paso del que puede partir la siguiente: nil si en ninguna se llegó a aprender nada.
func (c ConfigMesa) laDeAntes() (m Mesa, p *Paso) {
	var aprendio int64
	for _, d := range Carreras(c.Datos) {
		x, err := leerCarpeta(d)
		if err != nil || c.Buscador.Paga != nil && c.Buscador.Paga(x) != "" {
			continue
		}
		if x.Desde > m.Desde {
			m = x
		}
		if c.Buscador.mala(x.Carrera) { // se quedó sin nadie en los primeros pasos: la siguiente parte de otra
			continue
		}
		var e struct {
			Huella string `json:"huella"`
		}
		b, err := os.ReadFile(filepath.Join(d, "estado.json"))
		if l := copiasDe(d); err != nil || json.Unmarshal(b, &e) != nil || !reCarrera.MatchString(e.Huella) || x.Desde <= aprendio || len(l) == 0 || filepath.Base(l[len(l)-1]) == "paso-00000" {
			continue
		}
		aprendio, p = x.Desde, &Paso{Carrera: x.Carrera, Huella: e.Huella, Paso: x.Paso}
	}
	return m, p
}

// hacerSitio deja, de las carreras de esta aspirante de otras semanas, lo que hace falta para comprobarlas y para seguir desde ellas; y solo de las últimas. Las de otra IA no se tocan.
func (c ConfigMesa) hacerSitio(menos string) {
	quedan := carrerasQueQuedan
	for _, d := range Carreras(c.Datos) { // la más reciente, la primera
		x, err := leerCarpeta(d)
		if err != nil || x.Carrera == menos || x.Aspirante != c.Serie.Aspirante.ID() || c.Serie.Semana.Vive(x.Desde/1000, time.Now().Unix()) {
			continue
		}
		if quedan--; quedan < 0 {
			_ = os.RemoveAll(d)
		} else {
			aligerar(d)
		}
	}
}

// acabadas son las mesas que enseñan la última carrera de esta aspirante, cuando su semana ya ha pasado.
func (c ConfigMesa) acabadas(ctx context.Context) (l []Mesa) {
	todas, _ := c.Buscador.preguntar(ctx, 0, c.Buscador.Conocidas(ctx))
	var desde int64
	for _, m := range todas {
		if m.Aspirante != c.Serie.Aspirante.ID() || m.Paso == 0 || c.Buscador.Paga != nil && c.Buscador.Paga(m) != "" || m.Desde < desde || c.Buscador.mala(m.Carrera) {
			continue
		}
		if len(l) > 0 && m.Carrera != l[0].Carrera {
			l = nil
		}
		desde, l = m.Desde, append(l, m)
	}
	return l
}

// dormir es falso si se cancela antes.
func dormir(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

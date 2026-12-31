package ensenar

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"colmena/interno/tipos"
)

// A veces le toca a este ordenador examinar a la IA: una vez por semana, unos pocos de los que enseñan, por sorteo, contestan unas preguntas nuevas con lo de antes y con lo que se ha aprendido. De ahí
// sale la nota de la semana (interno/examenes). Ya tiene la tarjeta, el motor y el modelo: deja un rato la carrera, contesta, lo entrega y vuelve.

// Examen es el que hay que hacer.
type Examen struct {
	Semana    uint32
	Preguntas int
	Cabeza    []byte // la primera línea de lo que se entrega: qué se examina y quién
	Azar      string // de donde salen las preguntas, en hexadecimal
	// Los ficheros que deja Preparar:
	Ficha   string // la ficha del modelo: cómo se le pregunta
	Antes   string // lo aprendido que usa la red, en el formato del motor; vacío = el modelo tal como es
	Despues string // y lo que ha aprendido la carrera
}

// Examinador habla con los puestos.
type Examinador interface {
	// Toca dice si a esta cuenta le toca examinar ahora. nil si no, o si ya lo ha entregado.
	Toca(ctx context.Context) (*Examen, error)
	// Preparar deja en una carpeta lo que hay que sumarle al modelo.
	Preparar(ctx context.Context, e *Examen, m tipos.Manifiesto, carpeta string) error
	// Entregar firma lo contestado y se lo da a los puestos.
	Entregar(ctx context.Context, e *Examen, ruta string) error
	// Cada cuánto se pregunta.
	Cada() time.Duration
}

// intentosExamen de hacer uno: si falla más veces, ya le tocará a otro.
const intentosExamen = 3

// maxExamen es lo que se le da como mucho.
const maxExamen = 12 * time.Hour

// tocaExamen pregunta si le toca. Que no se consiga saber no es un fallo: se sigue enseñando.
func (x *Ensenador) tocaExamen(ctx context.Context) *Examen {
	if x.cfg.Examen == nil || time.Now().Before(x.noExamino) {
		return nil
	}
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	e, err := x.cfg.Examen.Toca(c)
	if err != nil || e == nil || x.examenes[e.Semana] >= intentosExamen {
		return nil
	}
	return e
}

// examinar hace el que toque. Dice si había alguno.
func (x *Ensenador) examinar(ctx context.Context) bool {
	e := x.tocaExamen(ctx)
	if e == nil {
		return false
	}
	if x.examenes == nil {
		x.examenes = map[uint32]int{}
	}
	x.noExamino = time.Now().Add(esperas[min(x.examenes[e.Semana], len(esperas)-1)]) // si falla, no se insiste enseguida
	x.examenes[e.Semana]++
	x.cfg.Registro.Printf("me toca examinar a la IA: semana %d, %d preguntas", e.Semana, e.Preguntas)
	ini := time.Now()
	if err := x.unExamen(ctx, e); err != nil && ctx.Err() == nil {
		x.cfg.Registro.Printf("no he podido hacer el examen: %v", err)
		x.cambiar(func(s *Estado) {
			s.Fase, s.Detalle, s.Error = Buscando, "", "No he podido hacer el examen de esta semana. Sigo enseñando; si hace falta, le tocará a otro."
		})
	} else if err == nil {
		x.noExamino = time.Time{}
		x.cfg.Registro.Printf("examen entregado, en %s", time.Since(ini).Round(time.Second))
	}
	return true
}

func (x *Ensenador) unExamen(ctx context.Context, e *Examen) error {
	x.cambiar(func(s *Estado) { s.Fase, s.Detalle, s.Error, s.Carrera = Examinando, "", "", nil })
	pre, err := x.preparar(ctx, x.cfg.Modelo)
	if err != nil {
		return err
	}
	if x.cfg.Antes != nil {
		if err := x.cfg.Antes(ctx); err != nil {
			return err
		}
	}
	if x.cfg.Prueba == nil {
		if err := sitioEnLaTarjeta(x.equipo, libreEn(ctx, x.equipo.Cual)); err != nil {
			return err
		}
	}
	d := filepath.Join(Carpeta(x.cfg.Datos), "examen")
	if err := os.RemoveAll(d); err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(d)
	x.fase(Examinando, "")
	if err := x.cfg.Examen.Preparar(ctx, e, x.cfg.Modelo, d); err != nil {
		return fmt.Errorf("no consigo lo que hay que examinar: %w", err)
	}
	cabeza, sale := filepath.Join(d, "cabeza.json"), filepath.Join(d, "examen.jsonl")
	if err := os.WriteFile(cabeza, e.Cabeza, 0o600); err != nil {
		return err
	}
	a := []string{"-m", "abierto.examen_semana", "--cabeza", cabeza, "--azar", e.Azar, "--salida", sale, "--estado-por", descriptorEstado, "--trabajo", filepath.Join(Carpeta(x.cfg.Datos), "trabajo")}
	for _, o := range [][2]string{{"--modelo", pre.Modelo}, {"--motor", pre.Motor}, {"--manifiesto", e.Ficha}, {"--antes", e.Antes}, {"--despues", e.Despues}} {
		if o[1] != "" {
			a = append(a, o[0], o[1])
		}
	}
	env := x.entorno(pre)
	if t := x.cfg.Prueba; t != nil {
		a, env = append(a, t.Examen...), append(env, t.Env...)
		if t.Corrige != "" {
			pre.Python = t.Corrige
		}
	}
	reg, err := abrirRegistroEn(filepath.Join(Carpeta(x.cfg.Datos), "registro.txt"))
	if err != nil {
		return err
	}
	defer reg.Close()
	fmt.Fprintf(reg, "\n=== %s: examen de la semana %d, %d preguntas\n", time.Now().UTC().Format(time.RFC3339), e.Semana, e.Preguntas)
	p, err := lanzar(orden{Python: pre.Python, Carpeta: pre.Codigo, Args: a, Entorno: env, Marca: x.marca(), Salida: reg, Firmante: x.cfg.Firmante, Suceso: x.oirSuceso})
	if err != nil {
		return fmt.Errorf("no arranca el Python que examina: %w", err)
	}
	defer p.matar()
	_, cambio := x.mirarPausa()
	tope := time.NewTimer(maxExamen)
	defer tope.Stop()
	select {
	case <-p.fin:
	case <-ctx.Done():
		return ctx.Err()
	case <-cambio:
		x.examenes[e.Semana]-- // la ha pausado la persona: al seguir se empieza otra vez
		return errors.New("se ha pausado")
	case <-tope.C:
		return errors.New("tarda demasiado")
	}
	if p.codigo != saleBien {
		return fmt.Errorf("el programa que examina ha salido con %d; lo que dijo está en registro.txt", p.codigo)
	}
	x.fase(Examinando, "la entrega")
	return x.cfg.Examen.Entregar(ctx, e, sale)
}

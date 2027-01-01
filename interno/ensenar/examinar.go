package ensenar

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/tipos"
)

// A veces le toca a este ordenador examinar a la IA: una vez por semana, unos pocos de los que enseñan, por sorteo, contestan unas preguntas nuevas con lo de antes y con lo que se ha aprendido. De ahí
// sale la nota de la semana (interno/examenes). Ya tiene la tarjeta, el motor y el modelo: deja un rato la carrera, contesta, lo entrega y vuelve.

// Examen es el que hay que hacer.
type Examen struct {
	Semana    uint32
	Aspirante string // de cuál es, si no es el de la IA de la red (interno/aspirantes)
	Preguntas int
	Cabeza    []byte // la primera línea de lo que se entrega: qué se examina y quién
	Azar      string // de donde salen las preguntas, en hexadecimal
	Hay       int    // GB de la tarjeta de este ordenador, para no bajar un modelo que no cabe; 0 = no se sabe
	// Lo sabe Listo cuando dice que sí:
	Modelo  *tipos.Manifiesto // el modelo de la IA de la red, si no es el de este programa
	Suyo    *tipos.Manifiesto // y el de la aspirante, si es otro
	Tarjeta int               // GB que hacen falta en la tarjeta, si alguno pide más de lo de siempre; 0 = no se sabe
	// Los ficheros que deja Preparar:
	Ficha   string // la ficha del modelo: cómo se le pregunta
	Antes   string // lo aprendido que usa la red, en el formato del motor; vacío = el modelo tal como es
	Despues string // y lo que ha aprendido la que se examina
	Ia      string // el fichero de la IA de la red, si no es la de siempre: dice qué practica
	Ella    string // el de la aspirante
	Carrera string // con una aspirante, lo que ha aprendido la carrera de la red
	Partida string // y lo ya aprendido de lo que partió ella; vacío = su modelo tal como es
}

// cualExamen es de qué semana y de cuál es uno.
type cualExamen struct {
	semana    uint32
	aspirante string
}

func (e *Examen) cual() cualExamen { return cualExamen{e.Semana, e.Aspirante} }

// que se examina, para la persona.
func (e *Examen) que() string {
	if e.Aspirante != "" {
		return fmt.Sprintf("a la aspirante %.8s…", e.Aspirante)
	}
	return "a la IA"
}

// Examinador habla con los puestos.
type Examinador interface {
	// Toca dice si a esta cuenta le toca examinar ahora. nil si no, o si ya lo ha entregado.
	Toca(ctx context.Context) (*Examen, error)
	// Listo dice si ya está en este ordenador lo que hay que examinar. Si no, lo va bajando por su cuenta: hay que volver a preguntar. va, por dónde va, para la persona.
	Listo(ctx context.Context, e *Examen) (ya bool, va string)
	// Preparar deja en una carpeta lo que hay que sumarle al modelo.
	Preparar(ctx context.Context, e *Examen, m tipos.Manifiesto, carpeta string) error
	// Entregar firma lo contestado y se lo da a los puestos.
	Entregar(ctx context.Context, e *Examen, ruta string) error
	// Cada cuánto se pregunta.
	Cada() time.Duration
}

// relegable lo cumple quien sabe dejar un examen para después de los demás, o para nunca. A una aspirante la presenta cualquiera: una que falla siempre no puede dejar sin examen a las otras.
type relegable interface {
	Relegar(e *Examen, paraSiempre bool)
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
	if err != nil || e == nil {
		return nil
	}
	if x.examenes[e.cual()] >= intentosExamen {
		x.relegar(e, true)
		return nil
	}
	e.Hay = int(x.equipo.Tarjeta.Total >> 30)
	return e
}

func (x *Ensenador) relegar(e *Examen, paraSiempre bool) {
	if y, ok := x.cfg.Examen.(relegable); ok {
		y.Relegar(e, paraSiempre)
	}
}

// Bajar lo que hay que examinar puede tardar, y mientras tanto la tarjeta puede enseñar. Variables para poder probarlo.
var (
	esperaParado = time.Minute      // lo que se espera sin hacer nada, si no se está enseñando: cargar el modelo cuesta dos minutos, y otros dos volver
	cadaDecir    = 30 * time.Second // cada cuánto se apunta por dónde va
)

// listo dice si ya se puede empezar un examen sin esperar a la red, y apunta de vez en cuando por dónde va.
func (x *Ensenador) listo(ctx context.Context, e *Examen) bool {
	c, fin := context.WithTimeout(ctx, 30*time.Second)
	defer fin()
	ya, va := x.cfg.Examen.Listo(c, e)
	if x.bajo == nil || x.bajo.cual != e.cual() {
		x.bajo = &bajandoExamen{cual: e.cual()}
		if !ya {
			x.cfg.Registro.Printf("me toca examinar %s: semana %d. Antes bajo lo que hay que examinar", e.que(), e.Semana)
		}
	}
	switch b := x.bajo; {
	case ya && !b.dicho.IsZero():
		x.cfg.Registro.Printf("ya está aquí lo que hay que examinar")
		b.dicho = time.Time{}
	case !ya && time.Since(b.dicho) >= cadaDecir:
		b.dicho = time.Now()
		x.cfg.Registro.Printf("bajo lo que hay que examinar: %s", va)
	}
	x.bajo.va = va
	return ya
}

type bajandoExamen struct {
	cual  cualExamen
	dicho time.Time // cuándo se apuntó por última vez
	va    string
}

// esperarLoDelExamen, diciéndolo en la pantalla, como mucho ese rato. 0 = lo que haga falta.
func (x *Ensenador) esperarLoDelExamen(ctx context.Context, e *Examen, max time.Duration) bool {
	_, cambio := x.mirarPausa()
	var puesto time.Time
	for ini := time.Now(); !x.listo(ctx, e); {
		if max > 0 && time.Since(ini) >= max {
			return false
		}
		if time.Since(puesto) >= cadaDecir/2 {
			puesto = time.Now()
			x.fase(Examinando, "bajo lo que hay que examinar ("+x.bajo.va+")")
		}
		select {
		case <-time.After(min(5*time.Second, cadaDecir)):
		case <-cambio:
			return false
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// examinar hace el que toque. Dice si había alguno. Si tarda en bajar lo que hay que examinar, mientras se enseña.
func (x *Ensenador) examinar(ctx context.Context) bool {
	e := x.tocaExamen(ctx)
	if e == nil || !x.esperarLoDelExamen(ctx, e, esperaParado) {
		return false
	}
	if x.examenes == nil {
		x.examenes = map[cualExamen]int{}
	}
	if x.cfg.Prueba == nil && x.equipo.Tarjeta.Total > 0 && x.equipo.Tarjeta.Total>>30 < int64(e.Tarjeta-1) { // las tarjetas dicen siempre algo menos de lo que pone en la caja
		x.examenes[e.cual()] = intentosExamen
		x.cfg.Registro.Printf("no puedo examinar %s: pide una tarjeta de %d GB. Lo hará otro", e.que(), e.Tarjeta)
		return true
	}
	x.noExamino = time.Now().Add(esperas[min(x.examenes[e.cual()], len(esperas)-1)]) // si falla, no se insiste enseguida
	x.examenes[e.cual()]++
	x.cfg.Registro.Printf("me toca examinar %s: semana %d, %d preguntas", e.que(), e.Semana, e.Preguntas)
	ini := time.Now()
	if err := x.unExamen(ctx, e); err != nil && ctx.Err() == nil {
		x.cfg.Registro.Printf("no he podido hacer el examen: %v", err)
		x.relegar(e, false)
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
	man, suyo := x.cfg.Modelo, ""
	if e.Modelo != nil {
		man = *e.Modelo
	}
	if t := x.cfg.Prueba; e.Suyo != nil && t != nil {
		suyo = t.Modelos[e.Suyo.Modelo.Sha256]
	} else if e.Suyo != nil {
		var err error
		if suyo, err = descarga.Modelo(ctx, x.cfg.Datos, *e.Suyo, nil); err != nil { // ya lo bajó Listo: aquí solo se repasa
			return fmt.Errorf("no consigo el modelo de la aspirante: %w", err)
		}
	}
	pre, err := x.preparar(ctx, man)
	if err != nil {
		return err
	}
	if x.cfg.Antes != nil {
		if err := x.cfg.Antes(ctx); err != nil {
			return err
		}
	}
	if x.cfg.Prueba == nil {
		if err := sitioEnLaTarjeta(x.equipo, libreEn(ctx, x.equipo.Cual), x.pide()); err != nil {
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
	if !x.esperarLoDelExamen(ctx, e, 0) { // ya estaba; por si se ha borrado
		return errors.New("se ha parado mientras bajaba lo que hay que examinar")
	}
	if err := x.cfg.Examen.Preparar(ctx, e, x.cfg.Modelo, d); err != nil {
		return fmt.Errorf("no consigo lo que hay que examinar: %w", err)
	}
	cabeza, sale := filepath.Join(d, "cabeza.json"), filepath.Join(d, "examen.jsonl")
	if err := os.WriteFile(cabeza, e.Cabeza, 0o600); err != nil {
		return err
	}
	a := []string{"-m", "abierto.examen_semana", "--cabeza", cabeza, "--azar", e.Azar, "--salida", sale, "--estado-por", descriptorEstado, "--trabajo", filepath.Join(Carpeta(x.cfg.Datos), "trabajo")}
	for _, o := range [][2]string{{"--modelo", pre.Modelo}, {"--motor", pre.Motor}, {"--manifiesto", e.Ficha}, {"--antes", e.Antes}, {"--despues", e.Despues}, {"--ia", e.Ia}, {"--aspirante", e.Ella}, {"--suyo", suyo},
		{"--carrera", e.Carrera}, {"--partida", e.Partida}} {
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
	a = append(a, "--conservar") // lo que ya ha contestado una IA vale para los demás exámenes de la semana
	reg, err := abrirRegistroEn(filepath.Join(Carpeta(x.cfg.Datos), "registro.txt"))
	if err != nil {
		return err
	}
	defer reg.Close()
	fmt.Fprintf(reg, "\n=== %s: examen de la semana %d, %s, %d preguntas\n", time.Now().UTC().Format(time.RFC3339), e.Semana, e.que(), e.Preguntas)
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
		x.examenes[e.cual()]-- // la ha pausado la persona: al seguir, el examen continúa por donde iba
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

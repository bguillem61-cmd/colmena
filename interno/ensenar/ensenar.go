// Paquete ensenar: que el ordenador de cualquiera enseñe a la IA de la red, y que cualquiera pueda llevar una mesa.
//
// El trabajo lo hace el Python de mejora/enjambre, que viaja dentro del programa (codigo.go). Aquí está lo de alrededor: si el ordenador puede
// (puede.go), bajar lo que hace falta (entorno.go), encontrar una carrera (mesas.go), firmar sin enseñar la clave (firma.go), arrancar el proceso,
// vigilarlo y pararlo sin dejar nada vivo (proceso.go), y contar cómo va (estado.go).
package ensenar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cerrojo"
	"colmena/interno/motor"
	"colmena/interno/tipos"
)

const ficheroCerrojo = "cerrojo"

// ErrYaEnsena: otra copia del programa ya está enseñando con esta carpeta de datos.
var ErrYaEnsena = errors.New("este ordenador ya está enseñando en otra ventana del programa")

// Config de quien enseña.
type Config struct {
	Datos    string
	Firmante Firmante // la cartera de la persona
	Buscador *Buscador
	Modelo   tipos.Manifiesto // el que se baja mientras no se sabe de ninguna carrera
	Pide     aspirantes.Pide  // lo que hace falta para enseñarle; vacío = lo de la IA de siempre
	Registro *log.Logger      // lo que pasa, en pocas líneas. Lo que dice el proceso va aparte, a registro.txt
	Descanso int              // segundos entre lote y lote; 0 = sin parar
	Una      bool             // al acabar una carrera, no esperar a la siguiente

	// Examen: si a este ordenador le toca examinar a la IA alguna semana, y a quién se lo entrega. nil = no se examina.
	Examen Examinador

	// Antes de poner la tarjeta a trabajar: cerrar la IA de contestar. nil = no hay nada que cerrar.
	Antes func(context.Context) error

	// Solo para pruebas en un ordenador sin tarjeta.
	Prueba *Prueba
}

// Prueba cambia lo que no se puede tener sin tarjeta: el Python y el modelo, que es uno minúsculo.
type Prueba struct {
	Python  string   // el ejecutable
	Codigo  string   // vacío = el que viaja en el programa
	Args    []string // más opciones para el equipo
	Env     []string
	Crear   []string          // y para la carrera, cuando la abre un servidor solo
	Examen  []string          // y para examinar a la IA, cuando toca
	Corrige string            // otro ejecutable para examinar, si el de enseñar no trae Reasoning Gym
	Turno   float64           // segundos que tiene cada puesto para abrirla
	Busca   float64           // segundos entre dos búsquedas, para quien enseña; 0 = lo normal
	Disco   int64             // bytes que tienen que quedar libres para llevar una mesa; 0 = no se mira
	Modelos map[string]string // los minúsculos, por el sha256 de su fichero: se le da al equipo el de la IA a la que se enseña. Sin esto, lo dicen sus Args
}

// Ensenador es quien enseña con este ordenador. Uno por carpeta de datos.
type Ensenador struct {
	cfg    Config
	equipo Equipo // lo mira Correr al empezar
	para   string // a qué IA se enseñaba en la vuelta anterior. Solo de Correr
	// Los exámenes que se han intentado y hasta cuándo no se intenta otro. Solo los toca Correr.
	examenes  map[cualExamen]int
	noExamino time.Time
	bajo      *bajandoExamen // lo que se está bajando para examinar. También solo de Correr
	noPudo    int            // cuántas veces seguidas ha dicho que no puede, sin entregar nada entre medias. También solo de Correr

	mu      sync.Mutex
	e       Estado
	muestra []muestra // para calcular lo que falta de una bajada
	hechas  map[string]Suma
	oyen    []func(Estado)
	pausado bool
	cambio  chan struct{} // se cierra al pausar o seguir
	proc    *proceso
}

type muestra struct {
	t time.Time
	n int64
}

// Nuevo prepara al que enseña. No arranca nada.
func Nuevo(cfg Config) (*Ensenador, error) {
	if cfg.Firmante == nil || cfg.Buscador == nil || cfg.Datos == "" {
		return nil, errors.New("faltan la cartera, dónde buscar una mesa o la carpeta de datos")
	}
	if cfg.Registro == nil {
		cfg.Registro = log.New(io.Discard, "", 0)
	}
	x := &Ensenador{cfg: cfg, hechas: map[string]Suma{}, cambio: make(chan struct{})}
	x.e = Estado{Fase: Parado, Desde: time.Now()}
	if b, err := os.ReadFile(x.ficheroHechas()); err == nil {
		_ = json.Unmarshal(b, &x.hechas) // es solo para enseñarlo: si está estropeado, se empieza a contar otra vez
	}
	if x.hechas == nil {
		x.hechas = map[string]Suma{}
	}
	x.e.Total = x.suma()
	return x, nil
}

// ficheroHechas: lo que consta en cada carrera de esta cuenta. Con otra cartera se cuenta aparte.
func (x *Ensenador) ficheroHechas() string {
	return filepath.Join(Carpeta(x.cfg.Datos), "hecho-"+x.cfg.Firmante.Cuenta()+".json")
}

// marca de todo lo que abre quien enseña con esta carpeta de datos. Con el cerrojo tomado, lo que la lleve y no sea de ahora se quedó de otra vez.
func (x *Ensenador) marca() string { return "RED_ENSENA_EN=" + Carpeta(x.cfg.Datos) }

func (x *Ensenador) suma() (s Suma) {
	for _, h := range x.hechas {
		s.Carreras++
		s.Dentro += h.Dentro
		s.Repasos += h.Repasos
		s.Fichas += h.Fichas
	}
	return s
}

// Estado de ahora mismo.
func (x *Ensenador) Estado() Estado {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.copia()
}

func (x *Ensenador) copia() Estado {
	e := x.e
	if e.Progreso != nil {
		p := *e.Progreso
		e.Progreso = &p
	}
	if e.Carrera != nil {
		c := *e.Carrera
		e.Carrera = &c
	}
	e.DesdeMs = e.Desde.UnixMilli()
	return e
}

// Oir llama a f cada vez que cambia el estado. Tiene que volver enseguida.
func (x *Ensenador) Oir(f func(Estado)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.oyen = append(x.oyen, f)
}

func (x *Ensenador) cambiar(f func(e *Estado)) {
	x.mu.Lock()
	antes := x.e.Fase
	f(&x.e)
	if x.e.Fase != antes {
		x.e.Desde = time.Now()
	}
	if x.e.Fase != Bajando && x.e.Fase != Comprobando {
		x.e.Progreso, x.muestra = nil, nil
	}
	e, l := x.copia(), x.oyen
	x.mu.Unlock()
	for _, o := range l {
		o(e)
	}
}

func (x *Ensenador) fase(f, detalle string) {
	x.cambiar(func(e *Estado) { e.Fase, e.Detalle = f, detalle })
}

// avance de las bajadas, con lo que falta según los últimos 20 segundos.
func (x *Ensenador) avance(hechos, total int64) {
	x.cambiar(func(e *Estado) {
		ahora := time.Now()
		if n := len(x.muestra); n == 0 || ahora.Sub(x.muestra[n-1].t) >= time.Second {
			x.muestra = append(x.muestra, muestra{ahora, hechos})
		}
		for len(x.muestra) > 2 && ahora.Sub(x.muestra[0].t) > 20*time.Second {
			x.muestra = x.muestra[1:]
		}
		p := &Progreso{Hechos: hechos, Total: total}
		if v := x.muestra[0]; ahora.Sub(v.t) >= 3*time.Second && hechos > v.n {
			s := int64(float64(total-hechos) / (float64(hechos-v.n) / ahora.Sub(v.t).Seconds()))
			p.QuedanS = &s
		}
		if e.Fase != Preparando || hechos < total { // mientras se instala un entorno, otra bajada puede seguir
			e.Fase, e.Progreso = Bajando, p
			if hechos >= total { // ya está todo: falta ver que es lo que tiene que ser
				e.Fase = Comprobando
			}
		}
	})
}

// Pausar para el proceso, que entrega lo que tenga, y no lo vuelve a arrancar hasta Seguir. Lo bajado se queda.
func (x *Ensenador) Pausar() { x.pausa(true) }

// Seguir después de Pausar.
func (x *Ensenador) Seguir() { x.pausa(false) }

func (x *Ensenador) pausa(si bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.pausado != si {
		x.pausado = si
		close(x.cambio)
		x.cambio = make(chan struct{})
	}
}

func (x *Ensenador) mirarPausa() (bool, <-chan struct{}) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.pausado, x.cambio
}

// esperas entre un fallo y el siguiente intento; la última se repite. No pasa de un minuto: lo normal es que las mesas no contesten porque se está cambiando de semana, y la carrera nueva se abre enseguida.
// Variable para poder probarlo.
var esperas = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute}

// cadaBusqueda es cada cuánto se mira si ya hay una carrera. Variable para poder probarlo.
var cadaBusqueda = time.Minute

// Correr enseña hasta que se cancele ctx o haya algo que no se arregla insistiendo. Al volver no queda ningún proceso vivo.
func (x *Ensenador) Correr(ctx context.Context) (err error) {
	if err := os.MkdirAll(Carpeta(x.cfg.Datos), 0o700); err != nil {
		return err
	}
	soltar, ocupado, err := cerrojo.Tomar(filepath.Join(Carpeta(x.cfg.Datos), ficheroCerrojo))
	if ocupado {
		return ErrYaEnsena
	}
	if err != nil {
		return err
	}
	defer soltar()
	matarMarcados(x.marca())
	quitarPeritos(filepath.Join(Carpeta(x.cfg.Datos), "trabajo"))
	defer func() {
		x.cambiar(func(e *Estado) {
			e.Fase, e.Detalle = Parado, ""
			var a *Averia
			if errors.As(err, &a) && ctx.Err() == nil {
				e.Fase, e.Error = ConFallo, a.Texto
			}
		})
	}()
	x.cambiar(func(e *Estado) { e.Fase, e.Detalle, e.Error = Mirando, "", "" })
	if x.cfg.Prueba == nil {
		x.equipo = esteEquipo(x.cfg.Datos)
		if r := x.equipo.Puede(x.pide()); !r.Puede {
			return &Averia{Texto: r.Motivo + " " + r.Otra, Fija: true}
		}
	}
	x.para = x.cualEs()
	fallos, ultima := 0, time.Time{}
	for ctx.Err() == nil {
		if si, cambio := x.mirarPausa(); si {
			x.fase(Pausado, "")
			select {
			case <-cambio:
			case <-ctx.Done():
			}
			continue
		}
		if x.examinar(ctx) {
			continue
		}
		empezo := time.Now()
		err := x.unaVuelta(ctx)
		if ctx.Err() != nil {
			break
		}
		espera := time.Duration(0)
		var a *Averia
		switch {
		case errors.Is(err, errAMedias):
			fallos, ultima = 0, time.Now()
		case err == nil: // la carrera ha acabado, o se ha pausado
			fallos, ultima = 0, time.Now()
			if si, _ := x.mirarPausa(); x.cfg.Una && !si {
				return nil
			}
		case errors.Is(err, ErrNinguna):
			x.cambiar(func(e *Estado) {
				e.Fase, e.Detalle, e.Error = Esperando, "Ahora no hay ninguna carrera en marcha. Empiezo en cuanto salga una.", ""
			})
			if espera = cadaBusqueda; time.Since(ultima) < 15*time.Minute { // acaba de acabar una: la siguiente sale enseguida
				espera /= 6
			}
			if p := x.cfg.Prueba; p != nil && p.Busca > 0 {
				espera = time.Duration(p.Busca * float64(time.Second))
			}
		case errors.As(err, &a) && a.Fija:
			x.cfg.Registro.Printf("no se puede enseñar: %v", err)
			return err
		default:
			if time.Since(empezo) > 10*time.Minute {
				fallos = 0
			}
			espera = esperas[min(fallos, len(esperas)-1)]
			fallos++
			t := "Algo ha fallado. Lo vuelvo a intentar solo."
			if a != nil {
				t = a.Texto
			}
			x.cfg.Registro.Printf("fallo: %v; se vuelve a intentar en %s", err, espera)
			x.cambiar(func(e *Estado) { e.Fase, e.Detalle, e.Error = ConFallo, "", t })
		}
		if espera > 0 {
			_, cambio := x.mirarPausa()
			select {
			case <-time.After(espera):
			case <-cambio:
			case <-ctx.Done():
			}
		}
	}
	return ctx.Err()
}

// quitarPeritos borra las copias de una carrera que se bajaron para comprobar un paso discutido (equipo_cuenta.py, Perito) y se quedaron porque el programa murió a mitad: son decenas de GB. Con el cerrojo tomado, y sin
// nada de otra vez en marcha, no las usa nadie.
func quitarPeritos(trabajo string) {
	l, _ := filepath.Glob(filepath.Join(trabajo, "perito-*"))
	for _, d := range l {
		_ = os.RemoveAll(d)
	}
}

// errAMedias: se deja la carrera sin que haya acabado, para examinar a la IA o para pasar a otra. Quien solo quiere enseñar en una, sigue.
var errAMedias = errors.New("dejo la carrera a medias")

// unaVuelta: preparar, buscar una carrera y enseñar en ella hasta que acabe. nil si acaba bien.
func (x *Ensenador) unaVuelta(ctx context.Context) error {
	x.cambiar(func(e *Estado) {
		if e.Fase != Esperando { // si se espera a que salga una, se sigue diciendo eso
			e.Fase, e.Detalle = Buscando, "Busco una carrera."
		}
	})
	if ahora := x.cualEs(); ahora != x.para { // la red ha pasado a otra IA, y puede que con este ordenador no se le pueda enseñar
		x.para = ahora
		x.cfg.Registro.Printf("la red enseña ahora a otra IA: %.12s", ahora)
		if x.cfg.Prueba == nil {
			x.equipo = esteEquipo(x.cfg.Datos)
			if r := x.equipo.Puede(x.pide()); !r.Puede {
				return &Averia{Texto: "La red ha pasado a otra IA, y con este ordenador no se le puede enseñar. " + r.Motivo + " Sí puedes seguir con la de antes, o con otra: «red aspirante ver».", Fija: true}
			}
		}
	}
	mesas, man, err := x.cfg.Buscador.Buscar(ctx)
	hay := err == nil
	if errors.Is(err, ErrNinguna) {
		if man, err = x.cfg.Modelo, nil; x.cfg.Buscador.Cual != nil { // mientras sale una, se va bajando lo que hará falta
			man = x.cfg.Buscador.cual().Modelo
		}
	}
	if err != nil {
		return err
	}
	pre, err := x.preparar(ctx, man)
	if err != nil {
		return x.traducir(ctx, err)
	}
	if !hay {
		return ErrNinguna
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
	// Bajar puede haber tardado una hora: se mira otra vez quién contesta.
	x.fase(Buscando, "Busco una carrera.")
	if mesas, _, err = x.cfg.Buscador.Buscar(ctx); err != nil {
		return err
	}
	return x.ensenar(ctx, pre, mesas)
}

// EsteEquipo es lo que tiene este ordenador: con él se mira a la vez para varias IA si se les puede enseñar.
func EsteEquipo(datos string) Equipo { return esteEquipo(datos) }

func (x *Ensenador) cualEs() string { return x.cfg.Buscador.cual().Aspirante }

// pide es lo que hace falta para enseñar a la IA de ahora.
func (x *Ensenador) pide() aspirantes.Pide {
	if x.cfg.Buscador.Cual != nil {
		return x.cfg.Buscador.cual().Pide
	}
	return x.cfg.Pide
}

func (x *Ensenador) preparar(ctx context.Context, man tipos.Manifiesto) (r Preparado, err error) {
	if t := x.cfg.Prueba; t != nil {
		r = Preparado{Python: t.Python, Codigo: t.Codigo}
		if r.Codigo == "" {
			r.Codigo, err = ponerCodigo(x.cfg.Datos)
		}
		r.Modelo = t.Modelos[man.Modelo.Sha256]
		return r, err
	}
	return nuevoPreparador(x.cfg.Datos, x.avance, func(fase, detalle string) { x.fase(fase, detalle) }).todo(ctx, man)
}

// traducir un fallo al preparar a una frase.
func (x *Ensenador) traducir(ctx context.Context, err error) error {
	var a *Averia
	if ctx.Err() != nil || errors.As(err, &a) {
		return err
	}
	return &Averia{Texto: mayuscula(err.Error()), Causa: err}
}

func mayuscula(s string) string {
	for i, c := range s {
		if i == 0 {
			s = strings.ToUpper(string(c)) + s[len(string(c)):]
		}
		break
	}
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?»)") {
		s += "."
	}
	return s
}

const maxRegistro = 8 << 20

// ensenar lanza el proceso y espera a que acabe.
func (x *Ensenador) ensenar(ctx context.Context, pre Preparado, mesas []Mesa) error {
	trabajo := filepath.Join(Carpeta(x.cfg.Datos), "trabajo")
	if err := os.MkdirAll(trabajo, 0o700); err != nil {
		return err
	}
	reg, err := abrirRegistroEn(filepath.Join(Carpeta(x.cfg.Datos), "registro.txt"))
	if err != nil {
		return err
	}
	defer reg.Close()
	fmt.Fprintf(reg, "\n=== %s: carrera %s, %d mesas\n", time.Now().UTC().Format(time.RFC3339), mesas[0].Carrera, len(mesas))
	a := []string{"-m", "enjambre.equipo", "--mesa", strings.Join(urlsDe(mesas), ","), "--firma-por", descriptorFirma, "--estado-por", descriptorEstado, "--trabajo", trabajo}
	if pre.Modelo != "" {
		a = append(a, "--modelo", pre.Modelo)
	}
	if pre.Motor != "" {
		a = append(a, "--motor", pre.Motor)
	}
	if x.cfg.Descanso > 0 {
		a = append(a, "--descanso", strconv.Itoa(x.cfg.Descanso))
	}
	switch ia := x.cfg.Buscador.cual(); {
	case ia.Fichero != nil:
		f := filepath.Join(trabajo, "aspirante.json")
		if err := os.WriteFile(f, ia.Fichero, 0o600); err != nil {
			return err
		}
		a = append(a, "--ejercicios-de", f)
	case x.cfg.Prueba == nil && mesas[0].NoPaga == "": // la de siempre. Una que no paga la red puede llevar los ejercicios que quiera quien la abre
		a = append(a, "--ejercicios-de", "")
	}
	env := x.entorno(pre)
	if t := x.cfg.Prueba; t != nil {
		a, env = append(a, t.Args...), append(env, t.Env...)
	}
	x.cambiar(func(e *Estado) {
		e.Fase, e.Detalle, e.Error = Preparando, "", ""
		e.Carrera = &Carrera{ID: mesas[0].Carrera, NoPaga: mesas[0].NoPaga}
	})
	x.cfg.Registro.Printf("entro en la carrera %s «%s», por %d mesas", mesas[0].Carrera[:12], mesas[0].Nombre, len(mesas))
	var fuera, grave string
	p, err := lanzar(orden{Python: pre.Python, Carpeta: pre.Codigo, Args: a, Entorno: env, Marca: x.marca(), Salida: reg, Firmante: x.cfg.Firmante, Suceso: func(s suceso) {
		switch s.T {
		case "fuera":
			fuera = s.Motivo
		case "error":
			if s.Grave {
				grave = s.Texto
			}
		}
		x.oirSuceso(s)
	}})
	if err != nil {
		return fmt.Errorf("no arranca el Python que enseña: %w", err)
	}
	defer p.matar()
	_, cambio := x.mirarPausa()
	cada, sinVer, sinEntrar, vueltas := cadaMesa, 0, 0, 0
	if t := x.cfg.Prueba; t != nil && t.Busca > 0 {
		cada = time.Duration(3 * t.Busca * float64(time.Second))
	}
	vigila := time.NewTicker(cada)
	defer vigila.Stop()
	// Una carrera con hora de acabar ha acabado a esa hora, lo diga alguien o no: lo que se esté haciendo ya no entra. Las mesas pueden estar ya en la siguiente, y quien
	// está a mitad de un lote largo, que dura hasta media hora, no se enteraría.
	var acaba <-chan time.Time
	if h := mesas[0].Hasta; h > 0 {
		gracia := 20 * time.Second
		if t := x.cfg.Prueba; t != nil && t.Busca > 0 {
			gracia = time.Duration(2 * t.Busca * float64(time.Second))
		}
		t := time.NewTimer(time.Until(time.UnixMilli(h)) + gracia)
		defer t.Stop()
		acaba = t.C
	}
	var examen <-chan time.Time
	if x.cfg.Examen != nil {
		t := time.NewTicker(x.cfg.Examen.Cada())
		defer t.Stop()
		examen = t.C
	}
	parado, medias := false, false
	for sigue := true; sigue; {
		select {
		case <-acaba:
			sigue = false
			x.fase(Buscando, "La carrera ha acabado. Busco la siguiente.")
			p.pararEn(10 * time.Second) // para que cuente lo último, si puede
			x.guardarHechas()
			x.cambiar(func(e *Estado) { e.Carrera = nil })
			x.cfg.Registro.Printf("la carrera %s ha acabado a su hora", mesas[0].Carrera[:12])
			return nil
		case <-p.fin:
			sigue = false
		case <-ctx.Done():
			parado, sigue = true, false
			x.fase(Parando, "Entrego lo que tengo hecho y paro.")
		case <-cambio:
			parado, sigue = true, false
			x.fase(Parando, "Entrego lo que tengo hecho y paro.")
		case <-examen:
			if e := x.tocaExamen(ctx); e != nil && x.listo(ctx, e) { // mientras se baja lo que hay que examinar, se sigue enseñando
				parado, medias, sigue = true, true, false
				x.fase(Parando, "Entrego lo que tengo hecho: toca ponerle nota a la IA.")
				x.cfg.Registro.Printf("dejo un rato la carrera %s: me toca examinar a la IA", mesas[0].Carrera[:12])
			}
		case <-vigila.C:
			vueltas++
			var deja bool
			if cada != cadaMesa || vueltas%int(cadaVigia/cadaMesa) == 0 {
				deja = x.hayOtraMejor(ctx, mesas, &sinVer)
			} else {
				_, deja = x.sinMesa(ctx, mesas, &sinVer)
			}
			espera, porque := 0, "hay otra en la que conviene estar"
			if sinVer > 0 { // no es que la otra sea mejor: de esta no queda nadie
				porque = "su mesa no contesta o ya no la lleva"
			}
			switch e := x.Estado(); { // a quien espera su turno la mesa sí le contesta: a los nuevos se les hace sitio poco a poco, y quien se va pierde el suyo
			case e.Fase == Buscando:
				espera = sinEntrarVaA
			case e.Fase == Esperando && e.Detalle == sinTrabajo:
				espera = sinTrabajoVaA
			}
			if sinEntrar++; espera == 0 {
				sinEntrar = 0
			} else if !deja && sinEntrar >= espera {
				x.cfg.Buscador.NoDeja(mesas[0].Carrera)
				l, _, err := x.cfg.Buscador.Buscar(ctx)
				if deja = err == nil && l[0].Carrera != mesas[0].Carrera && l[0].NoPaga == ""; deja {
					porque = "su mesa no me da trabajo"
				}
			}
			if deja {
				parado, medias, sigue = true, true, false
				x.fase(Parando, "Dejo esta carrera, porque "+porque+".")
				x.cfg.Registro.Printf("dejo la carrera %s: %s", mesas[0].Carrera[:12], porque)
			}
		}
	}
	if parado {
		p.parar()
	}
	x.guardarHechas()
	entrego := false
	x.cambiar(func(e *Estado) {
		entrego = e.Carrera != nil && e.Carrera.Aportes+e.Carrera.Repasos > 0
		e.Fase, e.Detalle, e.Carrera = Buscando, "", nil
	})
	if entrego {
		x.noPudo = 0
	}
	x.cfg.Registro.Printf("el proceso que enseña ha salido con %d", p.codigo)
	if medias {
		return errAMedias
	}
	if parado {
		return nil
	}
	switch p.codigo {
	case saleBien:
		return nil
	case saleSinFirma:
		return errors.New("el proceso que enseña se ha quedado sin quien firme")
	case saleNoPuede:
		if grave == "" {
			grave = "Este ordenador no puede enseñar."
		}
		// Si aquí ya se ha enseñado, sí puede: lo normal es que otro programa haya ocupado la tarjeta. Se insiste, pero no sin fin.
		if x.noPudo++; x.noPudo < maxNoPudo && (entrego || x.Estado().Total.Carreras > 0) {
			return &Averia{Texto: "La tarjeta ha fallado, o le falta memoria porque la usa otro programa. Lo vuelvo a intentar solo.", Causa: errors.New(grave)}
		}
		return &Averia{Texto: grave + " " + otraCosa, Fija: true}
	case saleNoVale:
		x.cfg.Buscador.Descartar(mesas[0].Carrera)
		return &Averia{Texto: "Dejo esta carrera, que no la pagaría la red: " + grave + ". Busco otra.", Causa: errors.New(grave)}
	case saleFuera:
		if fuera == "" {
			fuera = "un repaso no cuadra"
		}
		return &Averia{Texto: "La carrera ha dejado fuera a este ordenador: " + fuera + ". Puede ser un fallo de la tarjeta. No sigo, para no gastar luz para nada.", Fija: true}
	}
	if grave != "" {
		return &Averia{Texto: grave, Causa: p.err}
	}
	return fmt.Errorf("el proceso que enseña se ha cerrado (%v)", p.err)
}

// maxNoPudo son las veces seguidas que puede fallar una tarjeta que ya ha enseñado antes de darla por perdida.
const maxNoPudo = 5

// cadaVigia es cada cuánto se mira si conviene pasar a otra carrera, y cadaMesa, si a la de ahora le queda alguna mesa.
const cadaVigia, cadaMesa = 5 * time.Minute, time.Minute

// Veces seguidas que se mira (cadaMesa) antes de irse a otra carrera que se pague: si no se consigue ni entrar, cinco; si ya está dentro y la mesa no le da trabajo, diez, que un apagón suyo lo arreglan antes las demás.
const sinEntrarVaA, sinTrabajoVaA = 5, 10

// sinMesa dice si a la carrera en la que se está ya no le queda ninguna mesa y hay otra en marcha: enseguida si las suyas contestan que van por otra, y si no contestan, a la tercera vez seguida. Quien enseña
// insistiría un cuarto de hora él solo. aqui son las que siguen con ella.
func (x *Ensenador) sinMesa(ctx context.Context, mesas []Mesa, sinVer *int) (aqui []Mesa, deja bool) {
	b, esta := x.cfg.Buscador, mesas[0].Carrera
	hay, _ := b.preguntar(ctx, 0, urlsDe(mesas))
	seFueron := len(hay) > 0
	if aqui = slices.DeleteFunc(hay, func(m Mesa) bool { return m.Carrera != esta }); len(aqui) > 0 {
		*sinVer = 0
		return aqui, false
	}
	l, _, err := b.Buscar(ctx)
	if err != nil {
		return nil, false
	}
	if l[0].Carrera == esta { // las conocen otras mesas
		*sinVer = 0
		return nil, false
	}
	*sinVer++
	return nil, seFueron || *sinVer >= 3
}

// hayOtraMejor dice si hay que dejar la carrera en la que se está: porque se paga otra y conviene más, que es a la que van los puestos (Buscador.Mejor), o porque de esta ya no queda nadie (sinMesa).
func (x *Ensenador) hayOtraMejor(ctx context.Context, mesas []Mesa, sinVer *int) bool {
	aqui, deja := x.sinMesa(ctx, mesas, sinVer)
	if len(aqui) == 0 || x.cfg.Buscador.Paga == nil {
		return deja // donde no se paga por enseñar no se cambia por gusto
	}
	for i := range aqui { // que está dentro lo sabe él, aunque todavía no haya entregado nada: desde fuera no se ve
		aqui[i].mia, aqui[i].dentro = true, []string{x.cfg.Firmante.Cuenta()}
	}
	l := x.cfg.Buscador.Mejor(ctx, aqui...)
	return len(l) > 0 && l[0].NoPaga == ""
}

func urlsDe(mesas []Mesa) (l []string) {
	for _, m := range mesas {
		l = append(l, m.URL)
	}
	return l
}

// entorno del proceso: lo justo del ordenador, sus temporales en nuestra carpeta y nada que llame a otros sitios. Las variables del taller salen de
// su ficha; las que hablan de carpetas o de este ordenador se ponen aquí.
func (x *Ensenador) entorno(pre Preparado) []string {
	d := Carpeta(x.cfg.Datos)
	tmp := filepath.Join(d, "tmp")
	_ = os.RemoveAll(tmp)
	_ = os.MkdirAll(tmp, 0o700)
	v := map[string]string{"PYTHONDONTWRITEBYTECODE": "1", "PYTHONNOUSERSITE": "1", "PYTHONUTF8": "1", "TMPDIR": tmp, "MPLCONFIGDIR": tmp}
	for n, s := range ficha().Entorno {
		if v[n] = s; esCarpeta(n) { // en la ficha solo se explica para qué es. Se conserva: preparar las cuentas para la tarjeta tarda minutos
			v[n] = filepath.Join(d, "cache", strings.ToLower(n))
		}
	}
	if _, ya := os.LookupEnv("CUDA_VISIBLE_DEVICES"); !ya && x.equipo.Tarjeta.Total > 0 { // con varias tarjetas, la de más memoria y solo esa
		v["CUDA_DEVICE_ORDER"], v["CUDA_VISIBLE_DEVICES"] = "PCI_BUS_ID", strconv.Itoa(x.equipo.Cual)
	}
	v["OMP_NUM_THREADS"] = strconv.Itoa(min(8, motor.NucleosFisicos()))
	if v["LLAMA_DIR"] = pre.Motor; pre.Motor == "" {
		delete(v, "LLAMA_DIR")
	}
	var l []string
	for _, n := range slices.Sorted(maps.Keys(v)) {
		l = append(l, n+"="+v[n])
	}
	return entornoLimpio(l)
}

func esCarpeta(variable string) bool {
	return strings.HasSuffix(variable, "_DIR") || strings.HasSuffix(variable, "_HOME") || strings.HasSuffix(variable, "_LOCATION")
}

func (x *Ensenador) oirSuceso(s suceso) {
	switch s.T {
	case "fase":
		if f := delProceso[s.Fase]; f != "" {
			x.cambiar(func(e *Estado) {
				if e.Fase != Parando { // mientras se para, se dice eso
					e.Fase, e.Detalle, e.Error = f, s.Detalle, ""
				}
			})
		}
	case "cuenta":
		x.cambiar(func(e *Estado) {
			c := Carrera{ID: s.Carrera, Paso: s.Paso, Aportes: s.Aportes, Dentro: s.Dentro, Repasos: s.Repasos, Fichas: s.Fichas, Huella: s.Huella}
			if e.Carrera != nil {
				c.NoPaga = e.Carrera.NoPaga
			}
			if e.Carrera == nil || !reCarrera.MatchString(c.ID) {
				return
			}
			e.Carrera = &c
			x.hechas[c.ID] = Suma{Carreras: 1, Dentro: c.Dentro, Repasos: c.Repasos, Fichas: c.Fichas}
			e.Total = x.suma()
		})
	case "error":
		x.cfg.Registro.Printf("dice el que enseña: %s", s.Texto)
		if s.Texto != "" {
			x.cambiar(func(e *Estado) {
				if e.Fase != Parando { // lo que falle mientras se para no quiere decir nada
					e.Error = s.Texto
				}
			})
		}
	case "fuera":
		x.cfg.Registro.Printf("fuera de la carrera: %s", s.Motivo)
	}
}

func (x *Ensenador) guardarHechas() {
	x.mu.Lock()
	b, err := json.Marshal(x.hechas)
	x.mu.Unlock()
	if err != nil {
		return
	}
	f := x.ficheroHechas()
	if os.WriteFile(f+".nuevo", b, 0o600) == nil {
		_ = os.Rename(f+".nuevo", f)
	}
}

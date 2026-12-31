package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/app"
	"colmena/interno/descarga"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// Los puestos pueden cambiar el modelo y los ejercicios de la red (spec/PROTOCOLO.md, «Vigencias»). Aquí está lo que hace falta para
// que cada programa abra la IA que toca en cada momento, sin tener nunca dos en la memoria.

// seguirModelos mira en la cadena con qué modelo se trabaja, y lo sigue mirando.
func seguirModelos(ctx context.Context, red perfil.Red, datos string, reg *slog.Logger) *vigencias.Seguidor {
	s := nuevoSeguidorDe(red, datos, reg)
	mirarModelos(ctx, s, reg)
	go s.Correr(ctx)
	return s
}

// nuevoSeguidorDe es para quien no tiene ya otra conexión con la cadena. Todavía no llama a nadie.
func nuevoSeguidorDe(red perfil.Red, datos string, reg *slog.Logger) *vigencias.Seguidor {
	return nuevoSeguidorCon(red, datos, reg, traerDe(red, datos, reg))
}

func nuevoSeguidorCon(red perfil.Red, datos string, reg *slog.Logger, traer vigencias.Traer) *vigencias.Seguidor {
	var lee vigencias.Registro
	if c := vivas.AbrirPerezosa(red); c != nil {
		lee = c.(vigencias.Registro)
	}
	return vigencias.NuevoSeguidor(red, lee, traer, carpetaVigencias(datos, red), reg)
}

// puertasSabidas son las de red.json y las que ya se conocían de otro día.
func puertasSabidas(red perfil.Red, datos string, reg *slog.Logger) func() []string {
	return func() []string { return slices.Concat(guiaDe(red, datos, reg).Puertas(), red.Puertas) }
}

func traerDe(red perfil.Red, datos string, reg *slog.Logger) vigencias.Traer {
	return vigencias.DePuertas(enlace.NuevoHTTP(red.Perfil.Nombre == "local"), puertasSabidas(red, datos, reg))
}

func carpetaVigencias(datos string, red perfil.Red) string {
	return filepath.Join(filepath.Dir(deCartera(datos, red.Contratos.Liquidador)), "vigencias")
}

// mirarModelos lo mira una primera vez, para no abrir la IA de antes si la red ya usa otra.
func mirarModelos(ctx context.Context, s *vigencias.Seguidor, reg *slog.Logger) {
	c, fin := context.WithTimeout(ctx, 30*time.Second)
	defer fin()
	if err := s.Refrescar(c); err != nil && ctx.Err() == nil {
		reg.Warn("todavía no puedo mirar si ha cambiado el modelo de la red; sigo con el que sé", "error", err)
	}
}

// modeloDe da el sha256 del manifiesto de una vigencia, y modeloDeAhora, el de la que vale en este momento: con él se trabaja y se contesta.
func modeloDe(v vigencias.Vigencia) string       { return strings.ToLower(v.Trabajos[0].Manifiesto) }
func modeloDeAhora(s *vigencias.Seguidor) string { return modeloDe(s.DeAhora()) }

// redCon es red.json con el modelo y los ejercicios de otra vigencia: es lo único que mira quien abre la IA.
func redCon(red perfil.Red, v vigencias.Vigencia) perfil.Red {
	red.Campana, red.Manifiesto = v.Trabajos[0].Campana, v.Trabajos[0].Manifiesto
	return red
}

// noPuede dice por qué este ordenador no puede hacer el trabajo de una vigencia que no es la de red.json; vacío si puede. Es una frase
// para la persona.
func noPuede(ctx context.Context, s *vigencias.Seguidor, v vigencias.Vigencia, red perfil.Red, dir string) (string, error) {
	if v.N == 0 {
		return "", nil
	}
	desde := time.Unix(s.Lista().Inicio(v.Desde), 0)
	falta, dia := time.Until(desde) > 0, "Desde el "+desde.Format("02-01-2006")
	if q := s.NoSe(v.Desde); q != "" {
		if falta {
			return dia + " la red hará un trabajo que este programa no conoce: " + q + ". Actualiza el programa antes.", nil
		}
		return "La red hace ahora un trabajo que este programa no conoce: " + q + ". Actualiza el programa. Lo que ya has ganado no se pierde.", nil
	}
	man, err := manifiestoCrudo(ctx, dir, redCon(red, v), nil)
	if err != nil {
		return "", err
	}
	e := motor.EsteEquipo()
	e.Libre = 0 // la de ahora no importa: la IA de antes se cierra primero
	if err := e.Apto(man); err != nil {
		if falta {
			return fmt.Sprintf("%s la red usará otra IA, %s, y no cabe aquí: %s. Ese día dejaré de trabajar. Lo que ya has ganado no se pierde.", dia, man.Modelo.Nombre, err), nil
		}
		return fmt.Sprintf("La red usa ahora otra IA, %s, y no cabe aquí: %s. No sigo trabajando. Lo que ya has ganado no se pierde.", man.Modelo.Nombre, err), nil
	}
	return "", nil
}

// adelantar baja cada modelo antes de que empiece a usarse y borra los que ya no hacen falta. guarda es cuánto se conserva uno
// después de su último turno: a quien arbitra le hace falta hasta que se cierran las cuentas. ia es para servidores: en vez de
// calcular si el nuevo cabe, lo abre un momento y se sabe a tiempo si funciona; y no se borra el de antes mientras siga contestando con él.
func adelantar(ctx context.Context, s *vigencias.Seguidor, red perfil.Red, dir string, guarda time.Duration, ia *iaDeTodos, reg *slog.Logger) {
	dia := time.Duration(red.Perfil.Dia) * time.Second
	guarda += time.Duration(red.Perfil.RondasTurno) * 3 * time.Second // en el primer turno con otra aún se repasa lo último de la de antes
	hechos, dicho := map[int]bool{}, ""
	for ctx.Err() == nil {
		l, usa := s.Lista(), s.DeAhora()
		valen := l.Valen()
		for i, v := range valen {
			empieza := time.Unix(l.Inicio(v.Desde), 0)
			var err error
			switch {
			case hechos[v.N]:
			case v.N > usa.N:
				if !dormir(ctx, rand.N(min(max(time.Until(empieza)/4, 1), time.Hour))) { // no todos a la vez
					return
				}
				reg.Info("la red va a usar otra IA: la bajo ya", "desde", empieza.UTC().Format("02-01-2006 15:04 UTC"))
				q := ""
				if ia == nil {
					if q, err = noPuede(ctx, s, v, red, dir); q != "" {
						reg.Warn(q)
					}
				}
				if err == nil && q == "" {
					err = bajarModelo(ctx, v, red, dir, reg)
				}
				if hechos[v.N] = err == nil; err == nil && ia != nil {
					if e := ia.ensayar(ctx, v.Trabajos[0].Manifiesto); e != nil && ctx.Err() == nil {
						reg.Error("la IA que va a usar la red no funciona en este servidor: hay que arreglarlo antes de esa fecha", "desde", empieza.UTC().Format("02-01-2006 15:04 UTC"), "error", e)
					}
				}
			case v.N < usa.N && time.Since(time.Unix(l.Inicio(valen[i+1].Desde), 0)) > guarda && !ia.hace(v.Trabajos[0].Manifiesto):
				err = quitarModelo(ctx, v, valen[i+1:], red, dir)
				hechos[v.N] = err == nil
			}
			if err != nil && ctx.Err() == nil && err.Error() != dicho {
				dicho = err.Error()
				reg.Warn("no puedo preparar el cambio de IA; lo vuelvo a intentar", "error", err)
			}
		}
		if !dormir(ctx, min(max(dia/24, time.Second), time.Hour)) {
			return
		}
	}
}

// guardaArbitro es cuánto conserva un árbitro la IA de antes: hasta que se cierran las cuentas del último turno que se hizo con ella.
func guardaArbitro(red perfil.Red) time.Duration {
	return time.Duration((libro.DiasEpoca+libro.DiasMadurez+libro.DiasVentana)*red.Perfil.Dia) * time.Second
}

func dormir(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func bajarModelo(ctx context.Context, v vigencias.Vigencia, red perfil.Red, dir string, reg *slog.Logger) error {
	r := redCon(red, v)
	if man, err := manifiestoCrudo(ctx, dir, r, nil); err != nil || man.Motor == "falso" {
		return err
	}
	ia, err := iaLocal(dir, "", &r, func(t string) { reg.Info(t) })
	if err != nil {
		return err
	}
	return ia.Bajar(ctx, func(string, int64, int64) {})
}

// quitarModelo borra los ficheros del modelo de una vigencia que no usa ninguna de las que siguen, y solo si los de estas ya están.
func quitarModelo(ctx context.Context, v vigencias.Vigencia, siguen []vigencias.Vigencia, red perfil.Red, dir string) error {
	ficheros := func(v vigencias.Vigencia) (l []string, err error) {
		m, err := manifiestoCrudo(ctx, dir, redCon(red, v), nil)
		if err != nil || m.Motor == "falso" {
			return nil, err
		}
		if l = append(l, m.Modelo.Archivo); m.Parche != nil {
			l = append(l, m.Parche.Archivo)
		}
		return l, nil
	}
	sobran, err := ficheros(v)
	if err != nil || len(sobran) == 0 {
		return err
	}
	for _, x := range siguen {
		usan, err := ficheros(x)
		if err != nil {
			return err
		}
		r := redCon(red, x)
		if ia, err := iaLocal(dir, "", &r, nil); err != nil || !ia.Listo() {
			return errors.Join(err, errors.New("no borro la IA de antes: todavía no está aquí la que la sustituye"))
		}
		sobran = slices.DeleteFunc(sobran, func(f string) bool { return slices.Contains(usan, f) })
	}
	return descarga.Quitar(dir, sobran...)
}

// --- La IA de un servidor ---

// iaDeTodos es la IA que comparten en un servidor el árbitro y quien contesta. Las personas van primero. Cada uno pide la suya por el
// sha256 de su manifiesto y solo hay una en memoria: si está abierta otra, se cierra y se abre la que toca.
type iaDeTodos struct {
	red          perfil.Red
	dir, fichero string
	dentro       func(sha string) [][]byte // manifiestos que ya se tienen
	reg          *slog.Logger
	r            *app.Reparto

	uso  sync.Mutex // mientras se cierra una y se abre otra
	m    motor.Motor
	cual string
	fin  bool

	mu     sync.Mutex
	listas map[string]func(context.Context) (motor.Motor, error) // las que ya están en el disco
	info   map[string]motor.Info
	charla string // con cuál se ha contestado la última vez, y cuándo
	hablo  time.Time
	suple  string // la de antes, si se contesta con ella porque la que toca no se puede abrir

	empieza time.Duration // la primera espera al insistir; cero, la normal. Se cambia en las pruebas
}

func nuevaIADeTodos(red perfil.Red, dir, fichero string, dentro func(string) [][]byte, reg *slog.Logger) *iaDeTodos {
	x := &iaDeTodos{red: red, dir: dir, fichero: fichero, dentro: dentro, reg: reg, listas: map[string]func(context.Context) (motor.Motor, error){}, info: map[string]motor.Info{}}
	x.r = app.NuevoReparto(laQueToca{x})
	return x
}

// tareas da la IA de un manifiesto para arbitrar, y personas, para contestar.
func (x *iaDeTodos) tareas(sha string) motor.Motor { return iaPrestada{x, strings.ToLower(sha), false} }
func (x *iaDeTodos) personas(sha string) motor.Motor {
	return iaPrestada{x, strings.ToLower(sha), true}
}

// abrirYa deja abierta una IA, tarde lo que tarde.
func (x *iaDeTodos) abrirYa(ctx context.Context, m motor.Motor) error {
	return x.insistir(ctx, func() error { _, err := m.Fichas(ctx, "hola"); return err })
}

// errNoAbre: la IA no arranca, o no se puede bajar. Quien la pedía no tiene la culpa.
var errNoAbre = errors.New("la IA no arranca")

// insistir repite f mientras la IA no arranque. El resto del servidor sigue funcionando.
func (x *iaDeTodos) insistir(ctx context.Context, f func() error) error {
	for espera := cmp.Or(x.empieza, 10*time.Second); ; espera = min(2*espera, 10*time.Minute) {
		err := f()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, errNoAbre) {
			return err
		}
		x.reg.Error("la IA no arranca; el resto del servidor sigue funcionando", "error", err, "reintento", espera.String())
		if !dormir(ctx, espera) {
			return ctx.Err()
		}
	}
}

// ensayar abre otra IA un momento, cuando nadie pregunta, y vuelve a la que se usa ahora.
func (x *iaDeTodos) ensayar(ctx context.Context, sha string) error {
	c, fin := context.WithTimeout(ctx, 15*time.Minute)
	defer fin()
	_, err := x.tareas(sha).Fichas(c, "hola")
	x.mu.Lock()
	charla := x.charla // la de ahora puede haber cambiado mientras tanto
	x.mu.Unlock()
	if charla != "" { // si no, el árbitro abrirá la que le haga falta
		_, vuelta := x.personas(charla).Fichas(ctx, "hola")
		err = errors.Join(err, vuelta)
	}
	return err
}

func (x *iaDeTodos) Cerrar() {
	x.uso.Lock()
	defer x.uso.Unlock()
	if x.m != nil {
		x.m.Cerrar()
	}
	x.m, x.fin = nil, true
}

// traer deja una IA en el disco, sin estorbar a quien use otra mientras.
func (x *iaDeTodos) traer(ctx context.Context, sha string) (func(context.Context) (motor.Motor, error), error) {
	x.mu.Lock()
	abrir := x.listas[sha]
	x.mu.Unlock()
	if abrir != nil {
		return abrir, nil
	}
	r := x.red
	r.Manifiesto = sha
	abrir, _, err := prepararIA(ctx, x.dir, x.fichero, r, func(t string) { x.reg.Info(t) }, x.dentro(sha))
	if err != nil {
		return nil, errors.Join(errNoAbre, err)
	}
	x.mu.Lock()
	x.listas[sha] = abrir
	x.mu.Unlock()
	return abrir, nil
}

// abierta da el modelo que pide ctx. La llama quien ya tiene el turno de Reparto: nadie más está usando la IA.
func (x *iaDeTodos) abierta(ctx context.Context) (motor.Motor, error) {
	p := ctx.Value(claveIA{}).(iaPrestada)
	x.uso.Lock()
	defer x.uso.Unlock()
	switch {
	case x.fin:
		return nil, errors.New("la IA ya está cerrada")
	case x.m != nil && x.cual == p.sha:
		return x.m, nil
	case x.m != nil && !p.persona: // cambiar de IA tarda: si alguien está preguntando, se espera a que lleve un rato callado
		for {
			x.mu.Lock()
			falta := min(2*time.Minute, time.Duration(x.red.Perfil.RondasTurno)*3*time.Second/10) - time.Since(x.hablo)
			estorba := x.charla == x.cual && falta > 0
			x.mu.Unlock()
			if !estorba {
				break
			}
			if !dormir(ctx, min(falta, 5*time.Second)) { // y si preguntan mientras, se empieza a contar otra vez
				return nil, ctx.Err()
			}
		}
	}
	abrir, err := x.traer(ctx, p.sha)
	if err != nil {
		return nil, err
	}
	if x.m != nil {
		x.reg.Info("cierro una IA para abrir otra")
		x.m.Cerrar()
		x.m = nil
	}
	m, err := abrir(ctx)
	if err != nil {
		x.mu.Lock()
		delete(x.listas, p.sha) // quizá falte algún fichero
		x.mu.Unlock()
		return nil, errors.Join(errNoAbre, err)
	}
	i := m.Info()
	x.m, x.cual = m, p.sha
	x.mu.Lock()
	x.info[p.sha] = i
	x.mu.Unlock()
	x.reg.Info("la IA está en marcha", "motor", i.Motor, "clase", i.Clase, "manifiesto", p.sha[:12])
	return m, nil
}

type claveIA struct{}

// laQueToca es el motor que ve Reparto.
type laQueToca struct{ x *iaDeTodos }

func (l laQueToca) Info() motor.Info { return motor.Info{} }
func (l laQueToca) Cerrar() error    { l.x.Cerrar(); return nil }
func (l laQueToca) Fichas(ctx context.Context, t string) ([]int32, error) {
	m, err := l.x.abierta(ctx)
	if err != nil {
		return nil, err
	}
	return m.Fichas(ctx, t)
}
func (l laQueToca) Texto(ctx context.Context, f []int32) (string, error) {
	m, err := l.x.abierta(ctx)
	if err != nil {
		return "", err
	}
	return m.Texto(ctx, f)
}
func (l laQueToca) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (r motor.Respuesta, err error) {
	m, err := l.x.abierta(ctx)
	if err != nil {
		return r, err
	}
	return m.Generar(ctx, p, cada)
}
func (l laQueToca) Revisar(ctx context.Context, p motor.Peticion, q motor.Respuesta) (r tipos.Revision, err error) {
	m, err := l.x.abierta(ctx)
	if err != nil {
		return r, err
	}
	return m.Revisar(ctx, p, q)
}

// iaPrestada es la IA de un manifiesto, vista por quien la usa.
type iaPrestada struct {
	x       *iaDeTodos
	sha     string
	persona bool
}

func (p iaPrestada) con(ctx context.Context, f func(context.Context, motor.Motor) error) error {
	ctx = context.WithValue(ctx, claveIA{}, p)
	if !p.persona {
		return p.x.insistir(ctx, func() error { // si no, el árbitro daría por imposible un trabajo que no lo es
			if _, err := p.x.traer(ctx, p.sha); err != nil {
				return err
			}
			return f(ctx, p.x.r.Tareas())
		})
	}
	if _, err := p.x.traer(ctx, p.sha); err != nil { // antes de pedir turno: puede tardar
		return err
	}
	m, soltar, err := p.x.r.Persona(ctx)
	if err != nil {
		return err
	}
	defer func() {
		p.x.mu.Lock()
		p.x.charla, p.x.hablo = p.sha, time.Now()
		p.x.mu.Unlock()
		soltar()
	}()
	return f(ctx, m)
}

func (p iaPrestada) Info() motor.Info { p.x.mu.Lock(); defer p.x.mu.Unlock(); return p.x.info[p.sha] }
func (p iaPrestada) Fichas(ctx context.Context, t string) (r []int32, err error) {
	err = p.con(ctx, func(c context.Context, m motor.Motor) error { r, err = m.Fichas(c, t); return err })
	return r, err
}
func (p iaPrestada) Texto(ctx context.Context, f []int32) (r string, err error) {
	err = p.con(ctx, func(c context.Context, m motor.Motor) error { r, err = m.Texto(c, f); return err })
	return r, err
}
func (p iaPrestada) Generar(ctx context.Context, q motor.Peticion, cada func(int32, string)) (r motor.Respuesta, err error) {
	err = p.con(ctx, func(c context.Context, m motor.Motor) error { r, err = m.Generar(c, q, cada); return err })
	return r, err
}
func (p iaPrestada) Revisar(ctx context.Context, q motor.Peticion, s motor.Respuesta) (r tipos.Revision, err error) {
	err = p.con(ctx, func(c context.Context, m motor.Motor) error { r, err = m.Revisar(c, q, s); return err })
	return r, err
}
func (iaPrestada) Cerrar() error { return nil } // la cierra el servidor

// hace dice si se está contestando con esa IA en lugar de la que toca.
func (x *iaDeTodos) hace(sha string) bool {
	if x == nil {
		return false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.suple != "" && x.suple == strings.ToLower(sha)
}

func (x *iaDeTodos) suplir(sha string) { x.mu.Lock(); x.suple = sha; x.mu.Unlock() }

// esta dice si la IA de un manifiesto está entera en el disco.
func (x *iaDeTodos) esta(sha string) bool {
	x.mu.Lock()
	lista := x.listas[sha] != nil
	x.mu.Unlock()
	if lista {
		return true
	}
	r := x.red
	r.Manifiesto = sha
	ia, err := iaLocal(x.dir, x.fichero, &r, nil)
	return err == nil && ia.Listo()
}

// abrirSiEsta intenta una vez abrir una IA que ya está entera en el disco. No espera a que se baje.
func (x *iaDeTodos) abrirSiEsta(ctx context.Context, sha string) error {
	if !x.esta(sha) {
		return fmt.Errorf("%w: todavía no está aquí", errNoAbre)
	}
	_, err := x.personas(sha).Fichas(ctx, "hola")
	return err
}

// deAntes da la IA con la que se contestaba antes de la que toca, si sus ficheros siguen aquí: al volver a encenderse con un cambio a medias, es la que sirve.
func (x *iaDeTodos) deAntes(s enUso) string {
	usa := s.ahora()
	for _, v := range slices.Backward(s.todas()) {
		if v.N < usa.N && x.esta(modeloDe(v)) {
			return modeloDe(v)
		}
	}
	return ""
}

// hastaQue trae una IA sin estorbar a la que contesta, y dice cuándo se puede intentar abrirla: cuando está aquí y ha pasado la espera. También basta con que la red pase a usar otra.
func (x *iaDeTodos) hastaQue(ctx context.Context, s enUso, sha string, espera time.Duration) func() bool {
	var ya atomic.Bool
	go func() {
		if dormir(ctx, espera) && x.insistir(ctx, func() error { _, err := x.traer(ctx, sha); return err }) == nil {
			ya.Store(true)
		}
	}()
	return func() bool { return ya.Load() || modeloDe(s.ahora()) != sha }
}

// contestarSiempre mantiene en marcha el equipo que responde a personas, con el modelo que usa la red en cada momento. Si ese no se puede abrir todavía aquí (no se ha podido bajar, o no arranca), se sigue
// contestando con el de antes: cada respuesta dice con cuál se ha hecho.
func contestarSiempre(ctx context.Context, c nodo.Config, x *iaDeTodos, reg *slog.Logger) {
	s := enUso{c.Vigencias.DeAhora, func() []vigencias.Vigencia { return c.Vigencias.Lista().Valen() }}
	x.contestar(ctx, c, s, func(ctx context.Context, c nodo.Config) error {
		n, err := nodo.Nuevo(c)
		if err != nil {
			return err
		}
		reg.Info("contesto preguntas de personas", "equipo", n.Dir())
		return n.Correr(ctx)
	}, reg)
}

// enUso es lo que hace falta saber de las vigencias para contestar: la de ahora, y todas las que valen, por orden.
type enUso struct {
	ahora func() vigencias.Vigencia
	todas func() []vigencias.Vigencia
}

func (x *iaDeTodos) contestar(ctx context.Context, c nodo.Config, s enUso, correr func(context.Context, nodo.Config) error, reg *slog.Logger) {
	antes, fallos, otraVez := "", 0, time.Duration(0) // con cuál se ha contestado hasta ahora; y lo que se espera para intentar otra vez abrir una que está aquí y no arranca
	type abierta struct {
		sha string
		err error
	}
	var ya abierta // la que se ha abierto en el relevo, y cómo ha ido
	un := max(time.Duration(x.red.Perfil.Dia)*time.Second/144, time.Second)
	for f := (freno{}); ctx.Err() == nil; {
		toca := modeloDe(s.ahora())
		if antes == "" {
			antes = x.deAntes(s)
		}
		c.Motor, c.Con, c.Basta = x.personas(toca), "", nil
		este, soltar := context.WithCancel(ctx)
		if antes != "" && antes != toca {
			if ya.sha != toca {
				ya.err = x.abrirSiEsta(ctx, toca)
			}
			if err := ya.err; err != nil && ctx.Err() == nil && x.abrirSiEsta(ctx, antes) == nil {
				reg.Warn("la red usa ya otra IA y aquí no se puede abrir todavía: mientras, contesto con la de antes", "error", err)
				if otraVez = 0; x.esta(toca) { // está aquí y no arranca: cada intento deja un rato sin contestar
					fallos++
					otraVez = min(time.Duration(fallos)*un, 12*un)
				}
				x.suplir(antes)
				c.Motor, c.Con, c.Basta = x.personas(antes), antes, x.hastaQue(este, s, toca, otraVez)
			}
		}
		if c.Con == "" {
			if x.abrirYa(ctx, c.Motor) != nil {
				soltar()
				return
			}
			x.suplir("")
			antes, fallos = toca, 0
		}
		var otra abierta
		c.Relevo = func(ctx context.Context) { // mientras se abre la otra, el equipo de ahora sigue en línea
			if otra.sha = modeloDe(s.ahora()); otra.sha == antes {
				return
			}
			if otra.err = x.abrirSiEsta(ctx, otra.sha); otra.err != nil && ctx.Err() == nil {
				_ = x.abrirSiEsta(ctx, antes)
			}
		}
		err := correr(ctx, c)
		soltar()
		ya = abierta{}
		switch {
		case ctx.Err() != nil:
		case errors.Is(err, nodo.ErrOtroModelo):
			ya = otra // si ha acabado por otra cosa, el relevo puede seguir a medias
			reg.Info("la red usa ya otra IA: desde ahora contesto con ella")
			f.esperar(ctx)
		default:
			reg.Error("el equipo que contesta se ha parado; lo vuelvo a poner en marcha", "error", err)
			dormir(ctx, 10*time.Second)
		}
	}
}

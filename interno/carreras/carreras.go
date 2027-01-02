// Paquete carreras: los registros de las carreras en las que se enseña al modelo. Cada puesto los baja de las mesas y de los demás puestos, los
// comprueba, los guarda y los enseña por su puerta: así pagar a quien enseña no depende de ninguna mesa, ni de nosotros.
//
// De quien los da no se cree nada. Una carrera va atada a su identificador, cada apunte al anterior y lo que escribió cada equipo a su apunte,
// todo por su sha256. Y todo tiene tope: lo que ocupa, lo que tarda y cuántas carreras a la vez.
package carreras

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// Config de quien guarda registros. Son obligatorios Dir, Interesa, Cobra y Comprobar.
type Config struct {
	Dir       string
	Local     bool                                  // pruebas en una sola máquina: valen las direcciones de aquí
	Mesas     func(context.Context) []string        // direcciones de mesas a las que preguntar
	Puestos   func() []string                       // direcciones de los demás puestos, que también los guardan
	Puertas   func() []string                       // otras puertas a las que preguntar lo mismo: las lleva cualquiera
	SinMesa   func() bool                           // si este servidor no lleva ninguna mesa: se les dice a los demás, que así no esperan a que abra una carrera
	Interesa  func(premios.Conf) bool               // si una carrera se podría pagar en esta red. Las demás ni se bajan
	Reservada func(*premios.Registros) bool         // si hay que guardarle sitio pase lo que pase, según quién cerró su primer paso (sitio.go); nil = a todas
	Aspirante func(*premios.Registros) (Peso, bool) // si no es de la IA de la red, sino de una aspirante, y cuánto trabajo dice que lleva (sitio.go); nil = no hay
	Dia       time.Duration                         // lo que dura un DIA de la red; 0 = 24 horas
	Cobra     func(common.Address) bool             // si una cuenta puede ganar algo
	HTTP      *http.Client                          // para los demás puestos; por defecto, uno propio
	Limites   *Limites                              // por defecto, los normales
	Prestado  int64                                 // Limites.Prestado; si es negativo, una parte de lo que haya libre al empezar: -2, la mitad; -4, la cuarta parte
	Memoria   int64                                 // la que tiene este ordenador; de ahí sale Limites.Cadenas. 0 = no se sabe
	Ahora     func() time.Time                      // solo para pruebas
	Registro  *slog.Logger                          //
	Cada      time.Duration                         // entre dos vueltas
	Mejor     Mejor                                 // cuál de dos ramas es la buena; nil = la primera que se conoció
	// Cumple dice si una cadena cumple las reglas de la carrera, sin lo que escribieron los equipos: se pregunta de cada relevo antes de guardarlo (llega.go). nil = no se mira.
	Cumple func(ctx context.Context, ajustes, cadena string) (bool, error)
	Pagado func(context.Context, string) string // el último apunte con el que se ha pagado una carrera, según la cadena; vacío si no se le ha pagado nada, o no se consigue saber. nil = no se sabe
	// Examinado es el apunte que se examinó de una carrera, si la nota aprobada de su semana es de ella: entre dos cadenas suyas, la buena es la que pasa por ahí. Vacío si no la hay, o no se consigue saber. nil = no se sabe.
	Examinado func(context.Context, string) string
	Comprobar func(ctx context.Context, carpeta string, desde, hasta int64) (Comprobada, error)
	// Llevarse recibe la carpeta de paso con la que se acaba de comprobar entera una semana de una carrera: sus registros, enlazados. Puede mudarla a otro sitio del mismo disco; si no, se borra. nil = no la quiere nadie.
	Llevarse func(carpeta string, conf premios.Conf, desde int64)
}

// Limites que protegen al puesto.
type Limites struct {
	Total    int64 // bytes de todos los registros juntos, tal como se guardan
	Prestado int64 // lo mismo mientras nadie de este servidor firme cuentas con ellos y solo se guarden por si hacen falta; 0 = Total
	Cadenas  int64 // y entonces, bytes de las cadenas de todas: se tienen también en la memoria, donde ocupan algo más de la mitad; 0 = sin tope
	Libre    int64 // bytes que se dejan siempre libres en el disco, para lo demás que hace un puesto
	Carreras int   // las que se guardan a la vez, con todo
	Seguidas int   // de las que abre una misma cuenta; 0 = sin tope
	Sueltas  int   // las que no tienen sitio reservado: de esas solo se guarda la cadena
	Suelta   int64 // bytes de la cadena de una suelta
	Cadena   int64 // y de la de una que tiene su sitio; 0 = sin tope. Si se sabe la memoria que hay, puede ser menos (topeDeCadena). Todas las de la cuenta que la abrió, entre las que se guardan, no pasan de tres veces eso
	Ajenas   int   // las de aspirantes que se guardan con todo, por semana; las demás, como las sueltas, y tres veces más. 0 = ninguna
	Ajeno    int64 // bytes de todas las de aspirantes juntas; 0 = sin tope
	// ParteAjeno: si al arrancar hay más disco libre, esa parte de él para las aspirantes: 4, la cuarta parte. 0 = lo que diga Ajeno. A los registros de la IA de la red no les quita nada: si les hace falta, lo de
	// ellas se va. A la mesa de este mismo servidor sí se lo quitaría, que usa el mismo disco: por eso no es más. Con esto, antes se llena el tope de las cadenas.
	ParteAjeno int64
	// CadenasAjenas son los bytes de las cadenas de todas las de aspirantes, que están también en la memoria; 0 = sin tope. Si se sabe cuánta hay, no pasan de la dieciseisava parte.
	CadenasAjenas int64
	EnBalde       int64         // bytes que se le aguantan en un DIA a una misma red sin que sirvan para nada; 0 = sin tope
	Peticion      time.Duration // lo que se espera a que alguien conteste entero
	Vuelta        time.Duration // lo que se le dedica a cada uno en una vuelta
	Tanteo        time.Duration // y a quien todavía no ha enseñado ninguna que valga; 0 = lo mismo que a los demás
	Python        time.Duration // lo que se espera a que acabe la comprobación, además de un segundo por cada 50 KB guardados
}

// LimitesNormales. Con las respuestas de los cuatro equipos del 30 de diciembre, comprimidas, cada mil millones de fichas son 0,44 GB; cada equipo que no pare
// en toda la semana escribe unos 800 millones. Manda el disco libre, y el tope es por si a alguien le da por llenarlo.
var LimitesNormales = Limites{Total: 100 << 30, Libre: 8 << 30, Carreras: 48, Seguidas: 12, Sueltas: 4, Suelta: 32 << 20, Cadena: 512 << 20, Ajenas: 10, Ajeno: 25 << 30, ParteAjeno: 4, CadenasAjenas: 256 << 20, EnBalde: 64 << 20,
	Peticion: time.Minute, Vuelta: 5 * time.Minute, Tanteo: 20 * time.Second, Python: 2 * time.Hour}

// Comprobada es lo que dice «enjambre.cadena comprobar» de unos registros: que cuadran, hasta qué apunte, y qué notas no son las del corrector.
type Comprobada struct {
	Carrera string `json:"carrera"`
	Ultimo  string `json:"ultimo"`
	Malas   []Mala `json:"malas"`
	Tomada
}

// Tomada dice cuándo tomó el mando de una carrera por primera vez, en milésimas, otra mesa a la que no consta que siguiera la gente. 0 = nunca. En una de la que se han ido todos basta para eso con el voto de una cuenta que hubiera trabajado algo, y
// quien la toma así la puede alargar y llenar a solas. Si a la mesa la votó más de la mitad del trabajo, no se dice: es la misma carrera.
type Tomada struct {
	Pocos  int64 `json:"pocos,omitempty"`  // la votó la mitad del trabajo, o menos: hasta ahí llega lo que duró (libro.Reglas.TurnoDe)
	Pronto int64 `json:"pronto,omitempty"` // la votó más, pero en los primeros pasos, cuando la mitad la junta cualquiera con unas cuentas
}

// Mala es un aporte con alguna nota falsa.
type Mala struct {
	Nombre string `json:"nombre"`
	Cuenta string `json:"cuenta"`
}

// ErrNoCuadra: el programa de la carrera dice que esos registros no cumplen sus reglas.
var ErrNoCuadra = errors.New("los registros de la carrera no cuadran")

// Semana es lo que se enseñó en una carrera durante una semana, ya comprobado.
type Semana struct {
	Carrera  string                   `json:"carrera"`
	Ultimo   string                   `json:"ultimo"`
	Desde    int64                    `json:"desde"`
	Hasta    int64                    `json:"hasta"`
	Visto    int64                    `json:"visto"` // cuándo se tuvo todo, en milésimas
	Malas    []Mala                   `json:"malas,omitempty"`
	Unidades map[common.Address]int64 `json:"unidades"`
	T        int64                    `json:"t"`
	Tomada                            // hasta ese último apunte
}

type carrera struct {
	mu     sync.Mutex // un cambio a la vez, en la memoria y en el disco
	conf   premios.Conf
	dir    string
	visto  time.Time    // desde cuándo se guarda
	ojo    sync.RWMutex // protege lo que sigue
	reg    *premios.Registros
	hitos  []hito             // cuándo se supo de cada trozo
	hechas map[string]*Semana // por lo que se pidió. Lo de las de al lado también se apunta aquí, en la que se sigue
	malas  map[string]error   // semanas que no cuadran: no se comprueban otra vez

	otras   []*carrera   // otras cadenas de la misma, al lado de la que se sigue (otras.go); se cambia entera
	apartan sync.Mutex   // para poner una al lado
	usan    atomic.Int32 // si se está comprobando ahora
	propio  int64        // de una de al lado, los bytes de su cadena que no son de la que se sigue: lo demás no ocupa otra vez la memoria

	deAntes bool            // se guardó con un programa que no miraba los relevos al llegar (mirarLoDeAntes); con mu
	cortada string          // el último apunte, si detrás hay más que no se guardan (errLarga); con mu
	duda    *duda           // lo que se le está preguntando al programa de la carrera; con Guarda.mu
	dichas  map[string]bool // y lo que ya ha contestado: los relevos, si valen, y las otras ramas, si son mejores; con Guarda.mu
	tiene   tenido          // con Guarda.mu
	fallo   error           // lo que pasó la última vez que se pidió lo que faltaba; con Guarda.mu
	lleva   time.Time       // la última vez que una mesa la daba como la suya; con Guarda.mu
}

// tenido recuerda hasta dónde se miró que no falte nada de lo que escribieron los equipos. Son decenas de miles de ficheros: en un servidor pequeño no se pueden repasar todos a cada vuelta y con cada sitio.
type tenido struct {
	reg    *premios.Registros // la cadena que había: si crece se mira solo lo nuevo, y si cambia de rama, todo
	cuando int                // Guarda.pide de entonces: si cambia lo que hay que guardar, se mira todo
}

type hito struct {
	n  int
	ms int64
}

// Guarda tiene los registros de un ordenador. Los puestos de un mismo servidor comparten la misma.
type Guarda struct {
	c    Config
	l    Limites
	log  *slog.Logger
	mesa *http.Client

	mu     sync.Mutex
	mirado int64 // cuándo empezó la última vuelta en la que se preguntó a todos, en milésimas
	por    map[string]*carrera
	hacen  map[int]Necesidad // quiénes las necesitan, y para qué
	turno  int
	ajeno  int64 // lo que ocupan las de aspirantes; va dentro de ocupa
	pide   int   // sube cada vez que puede hacer falta algo que antes no: alguien más usa los registros, o vuelve a haber sitio
	ocupa  int64
	ultima time.Time // cuándo empezó la última vuelta
	previa time.Time // y la de antes
	vuelta sync.Mutex

	pesa    sync.Mutex // de pesadas
	pesadas map[string]pesada
	estrena sync.Mutex           // para guardar una carrera nueva
	hueco   sync.Mutex           // para quitar algo y que quepa otra cosa
	fijan   map[string]string    // de una carrera, por qué apunte pasa la que interesa (Fija)
	sujetas map[string]bool      // los apuntes con los que alguien de aquí haría las cuentas (Sujeta)
	pedidas []string             // las que hacen falta aunque no las abriera un puesto: la de una nota, la de una propuesta
	buenas  map[string]time.Time // direcciones que han traído algo nuevo de alguna con sitio reservado, y cuándo
	gastos  map[string]*gasto    // de cada red, lo que se ha bajado en balde
	redes   map[string]string    // desde qué red contestó la última vez cada dirección
	python  chan struct{}        // comprobar una semana es pesado: una a la vez
	prisa   prisa                // y las de la IA de la red, antes que las de las aspirantes
	apurada bool                 // queda poco sitio
	// ajenasLlenas: lo mismo del que tienen las aspirantes.
	ajenasLlenas bool
	crece        sync.Mutex       // desde que se mira si una cadena cabe hasta que se apunta que está: si dos crecen a la vez, cada una vería el sitio sin la otra
	noCaben      map[string]error // de qué carreras no se ha podido guardar algo por falta de sitio, y por qué (NoCabe)
	sobran       map[string]bool  // carreras ya pagadas que se quitaron: no se vuelven a bajar
	techo        int64            // sin sitio para todo, lo que escribieron los equipos desde este momento, en milésimas, no se guarda; 0 = sin techo
	lleno        time.Time        // cuándo se dijo que ya no cabe más
}

var reID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Nueva abre la carpeta y lee lo que ya había. Lo que esté estropeado se deja fuera: se volverá a bajar.
func Nueva(c Config) (*Guarda, error) {
	if c.Dir == "" || c.Interesa == nil || c.Cobra == nil || c.Comprobar == nil {
		return nil, errors.New("a quien guarda carreras le falta su carpeta o con qué comprobarlas")
	}
	if c.Ahora == nil {
		c.Ahora = time.Now
	}
	if c.Registro == nil {
		c.Registro = slog.New(slog.DiscardHandler)
	}
	if c.Cada <= 0 {
		c.Cada = 10 * time.Minute
	}
	g := &Guarda{c: c, l: LimitesNormales, log: c.Registro, por: map[string]*carrera{}, hacen: map[int]Necesidad{}, python: make(chan struct{}, 1), mesa: clienteDeMesas(c.Local),
		buenas: map[string]time.Time{}, gastos: map[string]*gasto{}, redes: map[string]string{}, sobran: map[string]bool{}, pesadas: map[string]pesada{}}
	if g.c.Dia <= 0 {
		g.c.Dia = 24 * time.Hour
	}
	if c.Limites != nil {
		g.l = *c.Limites
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return nil, err
	}
	if c.Limites == nil {
		if g.l.Libre = descarga.Reserva(c.Dir); c.Local {
			g.l.Libre = 1 << 30 // una prueba en una sola máquina no tiene que fallar porque a esa máquina le quede poco disco
		}
	}
	ds, err := os.ReadDir(c.Dir)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if !d.IsDir() || !reID.MatchString(d.Name()) {
			de, _, esRama := strings.Cut(d.Name(), alLado)
			if strings.Contains(d.Name(), echada) || esRama && !hayFichero(filepath.Join(c.Dir, de)) { // se cortó mientras se borraba
				os.RemoveAll(filepath.Join(c.Dir, d.Name()))
			}
			continue
		}
		k := &carrera{dir: filepath.Join(c.Dir, d.Name()), hechas: map[string]*Semana{}, malas: map[string]error{}}
		cortes, _ := filepath.Glob(filepath.Join(k.dir, "corte-*")) // de una comprobación que se quedó a medias
		for _, x := range cortes {
			os.RemoveAll(x)
		}
		if err = k.leerCadena(); err != nil {
			g.log.Warn("la cadena de una carrera no vale entera: lo que falta se baja otra vez", "carrera", d.Name(), "apuntes_buenos", len(k.reg.Cadena), "error", err)
		}
		if k.reg.Conf.ID != d.Name() || len(k.reg.Cadena) == 0 { // sin un paso firmado por quien la abre no es nada: cualquiera la fabrica
			os.RemoveAll(k.dir)
			continue
		}
		k.conf, k.visto = k.reg.Conf, c.Ahora()
		k.leerHechas()
		k.deAntes = !k.leerHitos(c.Ahora().UnixMilli())
		k.leerOtras(c.Ahora().UnixMilli())
		g.por[k.conf.ID] = k
	}
	g.medir()
	if c.Prestado != 0 {
		g.l.Prestado = c.Prestado
	}
	if c.Memoria > 0 {
		g.l.Cadenas, g.l.Cadena = c.Memoria/8, topeDeCadena(c.Memoria)
		if g.l.CadenasAjenas > 0 {
			g.l.CadenasAjenas = min(g.l.CadenasAjenas, c.Memoria/16)
		}
	}
	libre, err := descarga.Libre(c.Dir)
	if err == nil {
		g.l.Ajeno = g.l.ajenoCon(int64(min(libre, 1<<60)) + g.ocupa)
	}
	if g.l.Prestado < 0 {
		if g.l.Prestado = (int64(min(libre, 1<<60)) + g.ocupa) / -g.l.Prestado; err != nil || g.l.Total > 0 && g.l.Prestado > g.l.Total {
			g.l.Prestado = g.l.Total
		}
	}
	return g, nil
}

// ajenoCon son los bytes que se guardan de las aspirantes con ese disco.
func (l Limites) ajenoCon(disco int64) int64 {
	if l.Ajeno <= 0 || l.ParteAjeno <= 0 {
		return l.Ajeno
	}
	n := max(l.Ajeno, disco/l.ParteAjeno)
	if l.Total > 0 {
		n = min(n, max(l.Ajeno, l.Total/10*9)) // y con todo lo demás, nunca pasan de Total
	}
	return n
}

// topeDeCadena son los bytes que se guardan de la cadena de una carrera que abrió un puesto, con esa memoria. Cien equipos sin parar escriben unos 200 MB en una semana, que en la memoria son algo más de la mitad. Va a saltos, y de 512 MB no pasa, para que sea el mismo en casi todos
// los servidores: cada uno la corta donde no le cabe más (conCopia), y los que la cortaran en sitios distintos no pagarían lo mismo.
func topeDeCadena(memoria int64) int64 {
	n := LimitesNormales.Cadena
	for n > LimitesNormales.Suelta && n > memoria/7 { // y no la octava parte: a una máquina de 4 GB siempre le falta algo para los cuatro
		n /= 2
	}
	return n
}

// leerCadena lee del disco la cadena que se sigue. Si desde un apunte no vale, porque el disco lo ha estropeado o porque se guardó antes de que se mirase quién lo firma, se queda con lo de antes: lo demás se baja otra vez.
func (k *carrera) leerCadena() error {
	k.reg = &premios.Registros{Carpeta: k.dir}
	b, err := os.ReadFile(filepath.Join(k.dir, premios.FAjustes))
	if err == nil {
		k.reg.Conf, err = premios.LeerConf(b)
	}
	if err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(k.dir, premios.FApuntes))
	if err != nil {
		return err
	}
	err = leerSinLineas(k.reg, f)
	f.Close()
	if err != nil {
		err = errors.Join(err, k.anadir(len(k.reg.Cadena), nil))
		k.soloLoSuyo()
	}
	return err
}

// soloLoSuyo quita lo que escribieron los equipos en lo que se ha quitado de la cadena: la de verdad puede llamar igual a otro fichero, y parecería que no falta.
func (k *carrera) soloLoSuyo() {
	d, suyos := filepath.Join(k.dir, premios.DRespuestas), map[string]bool{}
	for _, x := range k.reg.Escritos(0, math.MaxInt64) {
		suyos[x.Fichero+premios.Comprimido] = true
	}
	l, _ := os.ReadDir(d)
	for _, x := range l {
		if !suyos[x.Name()] {
			os.Remove(filepath.Join(d, x.Name()))
		}
	}
}

// fHitos dice cuándo se supo aquí de cada trozo de una cadena: [[apuntes, milésimas], …]. Sin él, al volver a encender todo parecería recién llegado, y un servidor que arranca justo después de la hora a la que se fija qué se examina daría la semana por vacía.
const fHitos = "conocidos.json"

func (k *carrera) guardarHitos() error {
	l := make([][2]int64, len(k.hitos))
	for i, h := range k.hitos {
		l[i] = [2]int64{int64(h.n), h.ms}
	}
	b, _ := json.Marshal(l)
	return escribir(filepath.Join(k.dir, fHitos), b)
}

// leerHitos los recupera, y dice si estaban. De lo que no digan se sabe que ya estaba la última vez que se escribió en la cadena.
func (k *carrera) leerHitos(ahora int64) bool {
	var l [][2]int64
	b, err := os.ReadFile(filepath.Join(k.dir, fHitos))
	si := err == nil && json.Unmarshal(b, &l) == nil
	n, van := len(k.reg.Cadena), 0
	k.hitos = nil
	for _, x := range l {
		if x[0] > int64(van) && x[0] <= int64(n) {
			van = int(x[0])
			k.hitos = append(k.hitos, hito{van, min(x[1], ahora)})
		}
	}
	if van < n {
		if i, err := os.Stat(filepath.Join(k.dir, premios.FApuntes)); err == nil {
			ahora = min(ahora, i.ModTime().UnixMilli())
		}
		k.hitos = append(k.hitos, hito{n, ahora})
	}
	return si
}

func (k *carrera) soltarLineas() {
	for _, e := range k.reg.Cadena {
		e.Linea = nil // están en el disco
	}
}

// medir cuánto ocupa todo.
func (g *Guarda) medir() {
	var n, ajeno int64
	de := map[string]bool{}
	for _, u := range g.Todas() {
		_, de[u.Conf.ID] = g.deAspirante(u.Registros)
	}
	filepath.WalkDir(g.c.Dir, func(ruta string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				if n += i.Size(); len(ruta) > len(g.c.Dir)+65 && de[ruta[len(g.c.Dir)+1:len(g.c.Dir)+65]] {
					ajeno += i.Size()
				}
			}
		}
		return nil
	})
	g.mu.Lock()
	g.ocupa, g.ajeno = n, ajeno
	g.mu.Unlock()
}

// Necesidad es lo que dice de un momento, en milésimas, alguien que usa los registros.
type Necesidad struct {
	Viva   func(ms int64) bool  // está todavía por pagar o se pagó hace poco: lo que no necesite nadie se borra
	Pagada func(ms int64) bool  // ya se pagó: solo se guarda por si alguien quiere repetir las cuentas. nil, nunca
	Corte  func(ms int64) int64 // desde cuándo no entra nada más en las cuentas de su semana. nil, no se sabe
	// Prestado: quien lo dice no firma cuentas. Los guarda por si a quien las firme le faltan, y mientras no haya otro, sin pasar de Limites.Prestado: primero las cadenas, y de lo que escribieron los
	// equipos, lo más viejo. De lo ya pagado, solo la cadena.
	Prestado bool
}

// Necesita apunta que alguien usa estos registros. Hay que llamar a quitar al dejar de usarlos.
func (g *Guarda) Necesita(x Necesidad) (quitar func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.turno++
	n := g.turno
	g.hacen[n] = x
	g.pide++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.hacen, n)
	}
}

// viva dice si alguien necesita lo de ese momento. Si aún no ha dicho nada nadie, por si acaso, sí.
func (g *Guarda) viva(ms int64) bool {
	l, _ := g.necesidades()
	return len(l) == 0 || slices.ContainsFunc(l, func(n Necesidad) bool { return n.Viva(ms) })
}

// guarda dice si hay que tener lo que escribieron los equipos en ese momento de una carrera. Es lo que más ocupa. Cuando queda poco disco se va lo de las semanas ya pagadas y lo de las que este servidor ya ha
// comprobado con todo lo que entra en sus cuentas: lo que sale de ahí se queda apuntado, y para firmar no hace falta volver a mirarlo. Quien quiera repetirlo lo tiene en los puestos con más sitio.
func (g *Guarda) guarda(k *carrera, ms int64) bool {
	l, apurada := g.necesidades()
	g.mu.Lock()
	techo, llenas := g.techo, g.ajenasLlenas
	g.mu.Unlock()
	_, ajena := g.deAspirante(k.registros())
	apurada = apurada || llenas && ajena
	firma := slices.ContainsFunc(l, func(n Necesidad) bool { return !n.Prestado })
	return len(l) == 0 || slices.ContainsFunc(l, func(n Necesidad) bool {
		pagada := n.Pagada != nil && n.Pagada(ms)
		if n.Prestado { // si queda poco disco y aquí hay puestos, el sitio es para lo que ellos tienen que firmar
			return n.Viva(ms) && !pagada && (techo == 0 || ms < techo) && !(apurada && firma)
		}
		return n.Viva(ms) && !(apurada && (pagada || n.Corte != nil && k.cerrada(ms, n.Corte(ms), g.c.Ahora(), ajena)))
	})
}

// prestado dice si aquí nadie firma cuentas con estos registros.
func (g *Guarda) prestado() bool {
	l, _ := g.necesidades()
	return len(l) > 0 && !slices.ContainsFunc(l, func(n Necesidad) bool { return !n.Prestado })
}

// tope de lo que se guarda aquí ahora mismo. 0 = sin tope.
func (g *Guarda) tope() int64 {
	if g.l.Prestado > 0 && g.prestado() {
		return g.l.Prestado
	}
	return g.l.Total
}

// cerrada dice si lo de ese momento está ya comprobado aquí, contando todo lo que llegó hasta el corte. De una aspirante solo se paga hasta lo que se examinó, que es un paso.
func (k *carrera) cerrada(ms, corte int64, ahora time.Time, ajena bool) bool {
	if ahora.UnixMilli() < corte {
		return false
	}
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	r := k.reg.Antes(corte)
	if ajena {
		for n := len(r.Cadena); n > 0 && !r.Cadena[n-1].Paso; n-- {
			r.Cadena = r.Cadena[:n-1]
		}
	}
	ultimo := r.Ultimo()
	for _, s := range k.hechas {
		if s.Ultimo == ultimo && s.Desde <= ms && ms < s.Hasta {
			return true
		}
	}
	return false
}

func (g *Guarda) necesidades() ([]Necesidad, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Collect(maps.Values(g.hacen)), g.apurada
}

// verSitio mira si queda poco. Una vez que falta, así se queda hasta que se vuelva a encender: si no, se bajaría otra vez lo que se acaba de borrar.
func (g *Guarda) verSitio() {
	if g.prestado() { // aquí no hay prisa: hacerHueco va quitando lo más nuevo, y cuando se paga lo más viejo vuelve a haber sitio
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.techo != 0 && g.ocupa < g.l.Prestado/10*7 {
			g.techo = 0
			g.pide++
		}
		return
	}
	libre, err := descarga.Libre(g.c.Dir)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.techo != 0 {
		g.techo = 0
		g.pide++
	}
	if g.l.Ajeno > 0 && g.ajeno > g.l.Ajeno/10*9 && !g.ajenasLlenas { // lo mismo con el sitio de las aspirantes: si lo de cada semana se guardara hasta que se paga, con unos quince equipos no cabría la siguiente
		g.ajenasLlenas = true
		g.log.Warn("se llena el sitio de las aspirantes: dejo de guardar lo que escribieron sus equipos en semanas ya comprobadas o pagadas", "ocupan_mb", g.ajeno>>20)
	}
	poco := g.l.Total > 0 && g.ocupa > g.l.Total/10*9 || err == nil && g.l.Libre > 0 && int64(min(libre, 1<<62)) < g.l.Libre/2*3
	if poco && !g.apurada {
		g.apurada = true
		g.log.Warn("queda poco disco para los registros de lo que se enseña: dejo de guardar lo que escribieron los equipos en semanas ya comprobadas o pagadas", "ocupan_mb", g.ocupa>>20, "libres_mb", libre>>20)
	}
}

// avisarLleno dice, como mucho una vez por hora, que ya no se puede guardar más.
func (g *Guarda) avisarLleno(err error) {
	g.mu.Lock()
	toca := g.c.Ahora().Sub(g.lleno) >= time.Hour
	if toca {
		g.lleno = g.c.Ahora()
	}
	g.mu.Unlock()
	if toca && g.prestado() {
		g.log.Info("no cabe todo lo que se enseña en lo que presta este servidor: guardo lo más viejo sin pagar, que es lo primero que se paga. Para prestar más disco, --registros", "motivo", err)
	} else if toca {
		g.log.Error("SIN SITIO: este servidor no puede guardar más registros de lo que se enseña, y sin ellos sus puestos no pueden hacer esas cuentas. Hace falta más disco", "motivo", err)
	}
}

func (g *Guarda) carrera(id string) *carrera {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.por[id]
}

// registros da la cadena que hay ahora de una carrera. No se modifica: al crecer se cambia por otra.
func (k *carrera) registros() *premios.Registros {
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	return k.reg
}

// Una es una carrera guardada, para elegir cuál se paga.
type Una struct {
	Conf      premios.Conf
	Registros *premios.Registros // hasta donde se conocen
	desde     []hito
}

// VistoHasta dice cuándo se supo aquí de los primeros n apuntes. Cero si aún no se saben.
func (u Una) VistoHasta(n int) int64 {
	for _, h := range u.desde {
		if h.n >= n {
			return h.ms
		}
	}
	return 0
}

// Mirado dice cuándo se empezó a preguntar, por última vez, a todos los sitios que se conocen, en milésimas. Antes de eso no se puede decir que no
// haya ninguna carrera.
func (g *Guarda) Mirado() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mirado
}

// Todas las carreras guardadas, por orden de identificador.
func (g *Guarda) Todas() (l []Una) {
	g.mu.Lock()
	ks := make([]*carrera, 0, len(g.por))
	for _, k := range g.por {
		ks = append(ks, k)
	}
	g.mu.Unlock()
	for _, k := range ks {
		l = append(l, k.una())
	}
	slices.SortFunc(l, func(a, b Una) int {
		if a.Conf.ID < b.Conf.ID {
			return -1
		}
		return 1
	})
	return l
}

// Ensenando dice quién enseña ahora a la IA de la red: las cuentas con algo dentro de lo cerrado en la última hora de la carrera que va por delante, por qué paso va y cuándo lo cerró.
// Un paso dura un cuarto de hora: quien no sale en cuatro seguidos ya no está. Nada si no hay ninguna en marcha.
func (g *Guarda) Ensenando(ahora time.Time) (cuentas []common.Address, paso int, ms int64) {
	x := g.comoVa(ahora, func(u Una) bool { _, ajena := g.deAspirante(u.Registros); return !ajena })
	return x.Cuentas, x.Paso, x.Ms
}

// ComoVa la carrera de una IA que va por delante.
type ComoVa struct {
	Cuentas []common.Address
	Paso    int
	Ms      int64  // cuándo cerró ese paso; 0 si no hay ninguna en marcha
	Tareas  string // lo que practica, si no es lo de siempre de esa IA
}

// EnsenandoA es lo mismo de una IA cualquiera, por su nombre.
func (g *Guarda) EnsenandoA(ia string, ahora time.Time) ComoVa {
	return g.comoVa(ahora, func(u Una) bool { return u.Conf.Aspirante == ia })
}

func (g *Guarda) comoVa(ahora time.Time, vale func(Una) bool) (x ComoVa) {
	desde := ahora.Add(-time.Hour).UnixMilli()
	var r *premios.Registros
	for _, u := range g.Todas() {
		if n := len(u.Registros.Cadena); n > 0 && !u.Registros.Cadena[n-1].Fin && u.Registros.Cadena[n-1].Ms >= max(desde, x.Ms+1) && vale(u) {
			r, x.Ms, x.Tareas = u.Registros, u.Registros.Cadena[n-1].Ms, u.Conf.Tareas
		}
	}
	if r == nil {
		return x
	}
	for _, e := range r.Cadena {
		if e.Paso {
			x.Paso++
		}
	}
	x.Cuentas = slices.SortedFunc(maps.Keys(r.Trabajan(desde)), common.Address.Cmp)
	return x
}

func (k *carrera) una() Una {
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	return Una{k.conf, k.reg, slices.Clone(k.hitos)}
}

// La da una carrera guardada.
func (g *Guarda) La(id string) (Una, bool) {
	k := g.carrera(id)
	if k == nil {
		return Una{}, false
	}
	return k.una(), true
}

// --- Comprobar una semana ---

// porque dice qué pasó la última vez que se pidió lo que le falta a una carrera. Que falten registros es lo que se ve; la causa puede estar en este mismo ordenador.
func (g *Guarda) porque(k *carrera) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if k.fallo == nil {
		return ""
	}
	t := []rune(strings.ReplaceAll(k.fallo.Error(), "\n", "; "))
	return " (la última vez que los pedí: " + string(t[:min(len(t), 300)]) + ")"
}

func claveDe(ultimo string, desde, hasta int64) string {
	return fmt.Sprintf("%s-%d-%d", ultimo, desde, hasta)
}

// ErrSinComprobar: esa semana de esa carrera todavía no se ha comprobado aquí.
var ErrSinComprobar = errors.New("todavía no se han comprobado los registros de esa carrera")

// Hecha es Semana si ya se ha comprobado, sin esperar a nada.
func (g *Guarda) Hecha(id, ultimo string, desde, hasta int64) (*Semana, error) {
	k := g.carrera(id)
	if k == nil {
		return nil, fmt.Errorf("%w: no conozco esa carrera", premios.ErrFaltan)
	}
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	clave := claveDe(ultimo, desde, hasta)
	if s, err := k.hechas[clave], k.malas[clave]; s != nil || err != nil {
		return s, err
	}
	return nil, ErrSinComprobar
}

// prisa lleva la cuenta de quién espera a comprobar algo. Comprobar una semana puede tardar horas: lo de la IA de la red no espera a las aspirantes, ni ellas a lo que solo se comprueba para decirlo (Detras).
type prisa struct {
	mu      sync.Mutex
	esperan [2]int             // de la IA de la red, y de las aspirantes; también la que se está comprobando
	va      int                // la que se está comprobando, si se puede cortar: 1, de una aspirante; 2, detrás de todas
	corta   context.CancelFunc // para ella
}

// errCede: se ha dejado a medias, o no se ha empezado, porque había que comprobar algo que va antes. Se hará después.
var errCede = fmt.Errorf("%w: primero va la de la IA de la red, o la de una aspirante", ErrSinComprobar)

// turnoDePython espera a que no se esté comprobando otra. va: 0, de la IA de la red; 1, de una aspirante; 2, detrás de todas. Si lo que se comprueba va después, se corta. Y al revés no se hace cola: cuando acaba la que va antes, que tarda, puede que ya haga falta
// antes la de otra semana.
func (g *Guarda) turnoDePython(ctx context.Context, va int) (context.Context, func(), error) {
	p := &g.prisa
	antes := func() bool { return p.esperan[0] > 0 && va > 0 || p.esperan[1] > 0 && va > 1 }
	cuenta := func(n int) {
		if va < len(p.esperan) {
			p.esperan[va] += n
		}
	}
	p.mu.Lock()
	if antes() {
		p.mu.Unlock()
		return ctx, nil, errCede
	}
	cuenta(1)
	if p.corta != nil && p.va > va {
		p.corta()
	}
	p.mu.Unlock()
	select {
	case g.python <- struct{}{}:
	case <-ctx.Done():
		p.mu.Lock()
		defer p.mu.Unlock()
		cuenta(-1)
		return ctx, nil, ctx.Err()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if antes() {
		<-g.python
		cuenta(-1)
		return ctx, nil, errCede
	}
	corta := func() {}
	if va > 0 {
		ctx, corta = context.WithCancel(ctx)
		p.va, p.corta = va, corta
	}
	return ctx, func() {
		p.mu.Lock()
		if cuenta(-1); va > 0 {
			p.corta = nil
		}
		p.mu.Unlock()
		corta()
		<-g.python
	}, nil
}

// Semana da lo que enseñó cada cuenta en los pasos cerrados entre dos momentos, con la cadena cortada en un apunte. La primera vez comprueba los
// registros enteros, que puede tardar. premios.ErrFaltan si aún no está todo.
func (g *Guarda) Semana(ctx context.Context, id, ultimo string, desde, hasta int64) (*Semana, error) {
	k := g.carrera(id)
	if k == nil {
		return nil, fmt.Errorf("%w: no conozco esa carrera", premios.ErrFaltan)
	}
	apunta := k
	if x := k.con(cual{apunte: ultimo}); x != nil {
		k = x
	}
	k.usan.Add(1)
	defer k.usan.Add(-1)
	clave := claveDe(ultimo, desde, hasta)
	sabida := func() (*Semana, error) {
		apunta.ojo.RLock()
		defer apunta.ojo.RUnlock()
		return apunta.hechas[clave], apunta.malas[clave]
	}
	if s, err := sabida(); s != nil || err != nil {
		return s, err
	}
	r, ok := k.registros().Hasta(ultimo)
	if !ok {
		return nil, fmt.Errorf("%w: %w", premios.ErrFaltan, premios.ErrOtraCadena)
	}
	if !k.completa() {
		return nil, fmt.Errorf("%w: no están la ficha del modelo o los ejercicios%s", premios.ErrFaltan, g.porque(k))
	}
	if f := k.faltan(r.Escritos(desde, hasta)); len(f) > 0 {
		g.mu.Lock()
		k.tiene = tenido{} // aunque se creyera que estaba todo: que se vuelva a buscar
		g.mu.Unlock()
		return nil, fmt.Errorf("%w: de lo que escribieron los equipos faltan %d ficheros%s", premios.ErrFaltan, len(f), g.porque(k))
	}
	va := 0
	if _, ajena := g.deAspirante(k.registros()); ajena {
		va = 1
	}
	if ctx.Value(detras{}) != nil {
		va = 2
	}
	ctx, soltar, err := g.turnoDePython(ctx, va)
	if err != nil {
		return nil, err
	}
	defer soltar()
	if s, err := sabida(); s != nil || err != nil { // puede que la haya comprobado otro mientras se esperaba
		return s, err
	}
	s, err := g.comprobar(ctx, k, r, desde, hasta)
	if va > 0 && errors.Is(err, context.Canceled) {
		err = errCede
	}
	apunta.ojo.Lock()
	defer apunta.ojo.Unlock()
	if errors.Is(err, ErrNoCuadra) {
		apunta.malas[clave] = err
		g.log.Error("los registros de una carrera no cuadran", "carrera", id, "hasta", ultimo, "motivo", err)
	} else if err != nil && ctx.Err() == nil { // no se sabe si cuadran: es cosa de este servidor, y mientras no se arregle no firma esa semana
		g.log.Error("ESTE SERVIDOR NO PUEDE COMPROBAR UNA CARRERA: no es culpa de ella", "carrera", id, "hasta", ultimo, "motivo", err)
	}
	if err != nil {
		return nil, err
	}
	apunta.hechas[clave] = s
	b, _ := json.Marshal(s)
	if err := escribir(filepath.Join(apunta.dir, "semana-"+clave[:12]+fmt.Sprintf("-%d.json", desde)), b); err != nil {
		return nil, err
	}
	if k.esAlLado() {
		k.soltarEscritos()
	}
	g.log.Info("registros de una carrera comprobados", "carrera", id, "apuntes", len(r.Cadena), "cuentas", len(s.Unidades), "unidades", s.T, "notas_falsas", len(s.Malas))
	return s, nil
}

// comprobar prepara una carpeta con la cadena cortada justo donde toca y se la da al programa de la carrera: lo que llegue mientras tanto no estorba.
func (g *Guarda) comprobar(ctx context.Context, k *carrera, r *premios.Registros, desde, hasta int64) (*Semana, error) {
	d, err := os.MkdirTemp(k.dir, "corte-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(d)
	for _, f := range []string{premios.FAjustes, premios.FManifiesto, premios.FBanco} {
		b, err := os.ReadFile(filepath.Join(k.dir, f))
		if err == nil {
			err = os.WriteFile(filepath.Join(d, f), b, 0o644)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := k.cortar(filepath.Join(d, premios.FApuntes), len(r.Cadena)); err != nil {
		return nil, err
	}
	escritos := filepath.Join(d, premios.DRespuestas)
	if err := os.Mkdir(escritos, 0o755); err != nil {
		return nil, err
	}
	var ocupan int64
	for _, x := range r.Escritos(desde, hasta) {
		de := filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido)
		if err := enlazar(de, filepath.Join(escritos, x.Fichero+premios.Comprimido)); err != nil {
			return nil, err
		}
		if i, err := os.Stat(de); err == nil {
			ocupan += i.Size()
		}
	}
	c, fin := context.WithTimeout(ctx, g.l.Python+time.Duration(ocupan/lento)*time.Second)
	defer fin()
	dice, err := g.c.Comprobar(c, d, desde, hasta)
	if err != nil {
		return nil, err
	}
	if dice.Carrera != k.conf.ID || dice.Ultimo != r.Ultimo() {
		return nil, fmt.Errorf("quien comprueba ha mirado otra cosa: carrera %.12s…, hasta el apunte %.12s…", dice.Carrera, dice.Ultimo)
	}
	s := &Semana{Carrera: k.conf.ID, Ultimo: r.Ultimo(), Desde: desde, Hasta: hasta, Malas: dice.Malas, Tomada: dice.Tomada}
	falsas := map[string]bool{}
	for _, m := range dice.Malas {
		falsas[m.Nombre] = true
	}
	en := *r
	en.Carpeta = d
	if s.Unidades, err = en.Unidades(desde, hasta, func(n string) bool { return falsas[n] }, g.c.Cobra); err != nil {
		return nil, err
	}
	for _, n := range s.Unidades {
		s.T += n
	}
	s.Visto = g.c.Ahora().UnixMilli()
	if g.c.Llevarse != nil && ocupan > 0 && !k.esAlLado() && (r.Cadena[len(r.Cadena)-1].Fin || s.Visto >= hasta) { // si no enseñó nadie no hay nada que llevarse, y antes de que acabe todavía puede crecer
		g.c.Llevarse(d, k.conf, desde)
	}
	return s, nil
}

// Tomada dice si otra mesa tomó esa carrera sin que conste que la siguiera la gente, por lo que se haya comprobado ya de ella aquí. false: nunca, o no se sabe todavía.
func (g *Guarda) Tomada(id string) (t Tomada, si bool) {
	k := g.carrera(id)
	if k == nil {
		return t, false
	}
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	for _, s := range k.hechas { // la primera vez es la misma en todas las que llegan hasta ella. Una de otra rama, que ya no está aquí, no dice nada de esta
		if _, esta := k.reg.Hasta(s.Ultimo); esta {
			t.Pocos, t.Pronto = max(t.Pocos, s.Pocos), max(t.Pronto, s.Pronto)
		}
	}
	return t, t != Tomada{}
}

func (k *carrera) leerHechas() {
	l, _ := filepath.Glob(filepath.Join(k.dir, "semana-*.json"))
	for _, f := range l {
		var s Semana
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &s) == nil && s.Carrera == k.conf.ID {
			k.hechas[claveDe(s.Ultimo, s.Desde, s.Hasta)] = &s
		}
	}
}

// faltan dice cuáles de esos ficheros no están aquí. Que sean los que dice la cadena se mira al guardarlos y otra vez al contar.
func (k *carrera) faltan(l []premios.Escrito) (r []premios.Escrito) {
	for _, x := range l {
		if _, err := os.Stat(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido)); err != nil {
			r = append(r, x)
		}
	}
	return r
}

package ensenar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Buscador encuentra por dónde se entra en una carrera. Que alguien enseñe una mesa no la hace de fiar: el proceso que enseña comprueba después
// las firmas y la cadena de pasos, y solo se baja el modelo que ya conoce este programa.
type Buscador struct {
	Fijas    []string                                              // las que dice la persona: si hay, solo esas
	DeRed    []string                                              // «mesas» de red.json
	Puertas  func() []string                                       // a las que se pregunta por más; nil = no se pregunta
	Otras    func(context.Context) []string                        // si de esas no contesta ninguna: las que se anuncian en el contrato
	Registro func(context.Context) ([]cadena.AnuncioPuerta, error) // las apuntadas en el contrato; nil = no se mira
	Local    bool                                                  // pruebas en una sola máquina: valen las direcciones de aquí
	Conocido func(sha string) (tipos.Manifiesto, bool)             // los modelos que trae este programa, por el sha256 de su manifiesto
	Modelos  []tipos.Manifiesto                                    // los mismos
	Todas    bool                                                  // vale una carrera de cualquier modelo: quien lleva una mesa no lo usa
	Paga     func(Mesa) string                                     // por qué no se cobraría por enseñar en esa carrera; vacío = se paga. nil = no se sabe
	SoloPaga bool                                                  // las que no se pagan, como si no estuvieran
	EsPuesto func(cuenta string) bool                              // si una cuenta ocupa uno de los nueve puestos: a sus mesas se les pregunta antes. nil = no se sabe
	Vive     func(Mesa) bool                                       // si a la semana de una carrera le queda tiempo; nil = no se sabe
	Cual     func() Ensenada                                       // a qué IA se enseña ahora; nil = a la de siempre. Las carreras de las demás, como si no estuvieran
	// Presento dice si se enseña a una aspirante, y qué cuenta la presentó, si se sabe. Las carreras de la IA de la red las abren los puestos; las de una aspirante, cualquiera. nil = no se mira.
	Presento  func(context.Context) (quien string, aspira bool)
	Conocidos func() map[common.Address]int64 // la gente conocida de esta semana, con lo que enseñaba (libro.Conocida); nil = no se sabe de nadie
	Orden     *Orden                          // el de los puestos en cada semana: entre varias de la IA de la red, manda él. nil = no se sabe
	Red       string                          // la de este ordenador, por su contrato liquidador: en una carrera abierta para otra no se entra. Vacío = no se mira

	http     *http.Client
	unaVez   sync.Once
	ojo      sync.Mutex
	leyendo  sync.Mutex
	conGente map[string]*conGente // lo leído de las carreras que compiten, para ver quién enseña en cada una
	primeros map[string]primero   // quién abrió cada carrera, ya comprobado
	malas    map[string]bool      // carreras que no eran lo que decían: no se vuelve a ellas
	cerradas map[string]time.Time // en las que no se consigue entrar, y desde cuándo
	registro struct {
		mu     sync.Mutex
		cuando time.Time
		l      []string
	}
}

// Ensenada es la IA a la que se enseña: la de la red, que puede cambiar de una semana a otra, o una aspirante que ha elegido la persona.
type Ensenada struct {
	Aspirante string           // su nombre (interno/aspirantes); vacío = la de siempre, que no lo lleva en sus carreras
	Fichero   []byte           // el de la aspirante: con él mira quien entra en una carrera que sus ejercicios sean los que tocan
	Modelo    tipos.Manifiesto // el modelo que hay que bajar
	Pide      aspirantes.Pide
}

func (b *Buscador) cual() (e Ensenada) {
	if b.Cual != nil {
		e = b.Cual()
	}
	return e
}

// Descartar una carrera que no es lo que dice ser.
func (b *Buscador) Descartar(carrera string) {
	b.ojo.Lock()
	defer b.ojo.Unlock()
	if b.malas == nil {
		b.malas = map[string]bool{}
	}
	b.malas[carrera] = true
}

// NoDeja apunta que en una carrera no se consigue entrar. Su mesa contesta a quien mira y no da trabajo, como la que abre alguien que no enseña nada: en media hora solo se vuelve a ella si no hay otra que se pague.
func (b *Buscador) NoDeja(carrera string) {
	b.ojo.Lock()
	defer b.ojo.Unlock()
	if b.cerradas == nil {
		b.cerradas = map[string]time.Time{}
	}
	b.cerradas[carrera] = time.Now()
}

// sinCerradas quita las carreras en las que no se consigue entrar, si queda otra que se pague.
func (b *Buscador) sinCerradas(por map[string][]Mesa) map[string][]Mesa {
	b.ojo.Lock()
	defer b.ojo.Unlock()
	l, hay := map[string][]Mesa{}, false
	for id, x := range por {
		if t, no := b.cerradas[id]; !no || time.Since(t) > 30*time.Minute {
			l[id], hay = x, hay || x[0].NoPaga == ""
		}
	}
	if hay {
		return l
	}
	return por
}

func (b *Buscador) mala(carrera string) bool {
	b.ojo.Lock()
	defer b.ojo.Unlock()
	return b.malas[carrera]
}

// Mesa que ha contestado.
type Mesa struct {
	URL        string
	Carrera    string
	Aspirante  string // a cuál se enseña en ella; vacío = la IA de siempre
	Red        string // para cuál se abrió; vacío = no lo dice
	Nombre     string
	Manifiesto string // sha256
	Formato    string // q4 o fp8
	Receta     string // sha256 de sus ajustes, sin lo que cambia de una semana a otra
	Reglas     string // y de los que tienen que ser iguales para cualquier IA (premios.Conf)
	ParteDe    string // sha256 de lo ya aprendido de lo que partió; vacío, de cero
	SigueA     string // la carrera a la que sigue, si no parte de lo que usa la red
	Huella     string // la de los números con los que empezó
	Primera    string // la cuenta que la abrió, según sus ajustes, que los escribe cualquiera
	Desde      int64  // y cuándo, en milésimas
	Abre       string // la cuenta que la abrió, si lo prueba su firma; vacío si no
	Abrio      int64  // cuándo cerró su primer paso; 0 si aún no ha dado ninguno
	Cuenta     string // la de esta mesa: ha firmado lo que contesta, para esta pregunta y con esta dirección
	Hasta      int64  // cuándo tiene que haber acabado, en milésimas; 0 = no lo dice
	Paso       int
	Dados      int // los pasos que lleva la carrera según las mesas de los puestos, que son las que no ganan nada mintiendo, o según la copia comprobada de aquí
	Fin        bool
	Perdida    bool // lo dice ella: la que mandaba se ha ido en los primeros pasos y nadie puede tomar el mando
	Equipos    int
	NoPaga     string // por qué no se cobraría en ella; vacío = se paga, o no se sabe
	conf       premios.Conf
	carpeta    string   // donde está esa copia
	dentro     []string // las cuentas que dice que han entrado
	mia        bool     // la lleva este ordenador, que es quien la abrió, o está enseñando en ella: de quién está dentro sabe él
	va         vez      // cuándo le toca, si se ha mirado (Orden)
	orden      int      // de dónde se conoce: 0 lo dice la persona, 1 red.json, 2 una puerta, 3 el Registro
	copia      bool     // es la que guarda este ordenador, que ha comprobado cada paso
}

type primero struct {
	abre  string
	abrio int64
}

// errOtraRed: la carrera de esa mesa se abrió para otra red. Quien la conoce de antes no tiene por qué saberlo.
var errOtraRed = errors.New("esa carrera es de otra red: lo que hagas en ella no se cobra en la tuya")

// ErrNinguna: nadie contesta, o no hay ninguna carrera en marcha.
var ErrNinguna = errors.New("ahora no encuentro ninguna carrera en marcha")

const (
	maxMesas     = 200 // a cuántas se pregunta en cada búsqueda
	bastanMesas  = 12  // de una carrera; el equipo encuentra solo las demás
	esperaMesa   = 6 * time.Second
	esperaTodas  = 30 * time.Second
	cadaRegistro = 10 * time.Minute
)

// Buscar devuelve las mesas que contestan de la carrera que conviene, y el modelo que se enseña en ella.
func (b *Buscador) Buscar(ctx context.Context) ([]Mesa, tipos.Manifiesto, error) {
	return b.buscar(ctx)
}

// Mejor busca otra carrera por la que haya que dejar la que ya se lleva. aqui es lo que se sabe de esta: la copia de este ordenador o lo que acaban de contestar sus
// mesas. Vacío si hay que quedarse.
func (b *Buscador) Mejor(ctx context.Context, aqui ...Mesa) []Mesa {
	l, _, err := b.buscar(ctx, aqui...)
	if err != nil || l[0].Carrera == aqui[0].Carrera {
		return nil
	}
	return l
}

func (b *Buscador) buscar(ctx context.Context, aqui ...Mesa) ([]Mesa, tipos.Manifiesto, error) {
	var hay []Mesa
	var fallos []error
	if len(b.Fijas) > 0 {
		hay, fallos = b.preguntar(ctx, 0, b.Fijas)
	} else {
		// Por orden de confianza, y solo se sigue buscando si no ha salido ninguna que sirva.
		for i, f := range []func(context.Context) []string{func(context.Context) []string { return b.DeRed }, b.dePuertas, b.delRegistro} {
			l := f(ctx)
			if len(l) == 0 {
				continue
			}
			ms, fs := b.preguntar(ctx, i+1, l)
			hay, fallos = append(hay, ms...), append(fallos, fs...)
			if _, _, err := b.elegir(ctx, hay); err == nil && (i > 0 || !b.conOrden()) { // las de red.json pueden no conocer la del puesto que va antes: entonces se pregunta también a las puertas
				break
			}
		}
	}
	if ctx.Err() != nil {
		return nil, tipos.Manifiesto{}, ctx.Err()
	}
	l, man, err := b.elegir(ctx, slices.Concat(hay, aqui))
	if errors.Is(err, ErrNinguna) && len(hay) == 0 && len(fallos) > 0 { // no es que no haya: no contestan
		if len(b.Fijas) > 0 && errors.Is(fallos[0], errOtraRed) {
			return nil, man, &Averia{Texto: "La mesa que has dicho lleva una carrera de otra red: lo que hagas en ella no se cobra en la tuya.", Causa: fallos[0]}
		}
		if len(b.Fijas) > 0 {
			return nil, man, &Averia{Texto: "La mesa que has dicho no contesta. Lo vuelvo a intentar.", Causa: fallos[0]}
		}
		return nil, man, &Averia{Texto: "Las mesas que conozco no contestan ahora mismo. Lo vuelvo a intentar.", Causa: fallos[0]}
	}
	return l, man, err
}

// EnMarcha son las mesas que contestan ahora con una carrera sin acabar, enseñen a la IA que enseñen.
func (b *Buscador) EnMarcha(ctx context.Context) []Mesa {
	l, _ := b.preguntar(ctx, 0, b.Conocidas(ctx))
	return slices.DeleteFunc(l, func(m Mesa) bool { return m.Fin || m.Perdida || m.Hasta > 0 && time.Now().UnixMilli() > m.Hasta })
}

// Conocidas son todas las direcciones de mesas de las que se sabe algo, estén o no en marcha.
func (b *Buscador) Conocidas(ctx context.Context) []string {
	l := unicas(b.Fijas, b.DeRed, b.dePuertas(ctx), b.delRegistro(ctx))
	return l[:min(len(l), maxMesas)]
}

// elegir se queda con una carrera abierta, en marcha y del modelo que conoce este programa. Si hay varias que se pagarían, la del puesto que va antes esa semana (Orden) o, si es de una aspirante, la que tiene más apoyo. De las que no se
// pagan, la de más confianza y, después, la que tiene más equipos: lo que se hace en una carrera sin nadie más no lo comprueba nadie.
func (b *Buscador) elegir(ctx context.Context, hay []Mesa) ([]Mesa, tipos.Manifiesto, error) {
	todas := map[string][]Mesa{}
	for _, m := range hay {
		todas[m.Carrera] = append(todas[m.Carrera], m)
	}
	por, cual := map[string][]Mesa{}, b.cual().Aspirante
	otroModelo, otroFormato, otraIA := false, false, ""
	mans := map[string]tipos.Manifiesto{}
	puesto := func(cuenta string) bool { return cuenta != "" && b.EsPuesto != nil && b.EsPuesto(cuenta) }
	for id, l := range todas {
		abre, abrio, dados := "", int64(0), 0 // que la abrió quien dice lo prueba una firma suya, la dé la mesa que la dé
		for _, m := range l {
			if m.Abre != "" {
				abre, abrio = m.Abre, max(m.Abrio, abrio)
			}
			if m.copia || puesto(m.Cuenta) {
				dados = max(dados, m.Paso)
			}
		}
		for _, m := range l {
			m.Abre, m.Abrio, m.Dados, m.va = abre, abrio, dados, vez{}
			if m.Fin || m.Perdida || !m.copia && m.Hasta > 0 && time.Now().UnixMilli() > m.Hasta { // acabó a su hora, lo diga o no
				continue
			}
			if b.mala(m.Carrera) {
				continue
			}
			if m.Aspirante != cual {
				otraIA = cmp.Or(m.Aspirante, "la de siempre")
				continue
			}
			if b.Paga != nil {
				if m.NoPaga = b.Paga(m); m.NoPaga == "" && b.Vive != nil && !b.Vive(m) {
					m.NoPaga = "su semana ya ha acabado"
				}
				if m.NoPaga != "" && b.SoloPaga {
					continue
				}
			}
			man, ok := mans[m.Manifiesto]
			if !ok && !b.Todas {
				if man, ok = b.modeloDe(ctx, m); ok {
					mans[m.Manifiesto] = man
				}
			}
			switch {
			case !ok && !b.Todas:
				otroModelo = true
			case m.Formato != "q4" && !b.Local && !b.Todas:
				otroFormato = true
			default:
				por[id] = append(por[id], m)
			}
		}
	}
	for _, l := range por {
		slices.SortFunc(l, func(a, b Mesa) int {
			return cmp.Or(antesSi(puesto(a.Cuenta), puesto(b.Cuenta)), antesSi(a.Cuenta != "", b.Cuenta != ""), cmp.Compare(a.orden, b.orden), cmp.Compare(b.Paso, a.Paso), cmp.Compare(a.URL, b.URL))
		})
	}
	por = b.sinCerradas(por)
	if !b.porOrden(ctx, por) {
		b.lasDeMasApoyo(ctx, por)
		b.sinAtrasadas(por)
	}
	var mejor []Mesa
	for _, c := range slices.Sorted(maps.Keys(por)) {
		if l := por[c]; mejor == nil || b.antes(l, mejor) {
			mejor = l
		}
	}
	switch {
	case mejor != nil:
		return mejor[:min(len(mejor), bastanMesas)], mans[mejor[0].Manifiesto], nil
	case otroModelo:
		return nil, tipos.Manifiesto{}, &Averia{Texto: "La carrera que hay enseña a un modelo que esta versión del programa no conoce. Actualiza el programa."}
	case otroFormato:
		return nil, tipos.Manifiesto{}, &Averia{Texto: "La carrera que hay ahora es solo para máquinas grandes. Espero a la siguiente."}
	case otraIA != "" && len(b.Fijas) > 0:
		return nil, tipos.Manifiesto{}, &Averia{Texto: fmt.Sprintf("En la mesa que has dicho se enseña a otra IA (%.12s). Para enseñar a esa, dila con --a.", otraIA)}
	}
	return nil, tipos.Manifiesto{}, ErrNinguna
}

// conOrden dice si entre las carreras a las que se enseña ahora manda el orden de los puestos: son las de la IA de la red, y no las de una aspirante.
func (b *Buscador) conOrden() bool {
	return b.Orden != nil && (b.Orden.Aspira == nil || !b.Orden.Aspira())
}

// porOrden apunta en cada carrera que se pagaría cuándo le toca. Es falso si no manda el orden o no se consigue el azar del que sale: entonces se elige por el apoyo, como en las de una aspirante. Con una sola no hay nada que mirar.
func (b *Buscador) porOrden(ctx context.Context, por map[string][]Mesa) bool {
	n := 0
	for _, l := range por {
		if l[0].NoPaga == "" {
			n++
		}
	}
	if b.Paga == nil || n < 2 || !b.conOrden() {
		return false
	}
	for _, l := range por {
		if l[0].NoPaga == "" {
			var err error
			if l[0].va, err = b.Orden.vez(ctx, l[0]); err != nil {
				for _, l := range por {
					l[0].va = vez{}
				}
				return false
			}
		}
	}
	return true
}

// sinAtrasadas quita, de las que se pagarían, las que llevan menos de la mitad de pasos que otra. Los pasos los dice su mesa: cuando manda el orden no se mira, que con decir que lleva muchos un puesto malo echaría a la buena.
func (b *Buscador) sinAtrasadas(por map[string][]Mesa) {
	tope := 0
	for _, l := range por {
		if b.Paga != nil && l[0].NoPaga == "" {
			tope = max(tope, l[0].Dados)
		}
	}
	maps.DeleteFunc(por, func(_ string, l []Mesa) bool { return b.Paga != nil && l[0].NoPaga == "" && tope > 2*l[0].Dados+4 })
}

// lasDeMasApoyo deja, de las carreras que se pagarían, las que tienen más apoyo de la gente conocida (libro.Conocida): lo que enseñaba la que está en cada una. Si empatan, las que abrió quien presentó a la aspirante. Entre las que
// quedan se elige como siempre. La de una aspirante la abre cualquiera: con cinco cuentas suyas y sin tarjeta, un desconocido cierra su primer paso antes que nadie, y se llevaba a todos a una en la que no se enseñaba nada. Con la IA de la
// red solo se usa si no se sabe el orden de los puestos: quien tuviera más de la mitad del peso se los llevaría a todos, siempre.
// Contra la de quien la presentó, que puede tener solo gente nueva, no basta con alguna cuenta conocida. De la otra no se cuenta a la que más pesa, que con una sola que ya hubiera cobrado se los llevaba; y las demás tienen que pesar más que lo que
// hay en la de quien la presentó, y la décima parte de toda la gente conocida, que dos cuentas que enseñaran lo mínimo las tiene cualquiera.
func (b *Buscador) lasDeMasApoyo(ctx context.Context, por map[string][]Mesa) {
	pagan := map[string][]Mesa{}
	for id, l := range por {
		if l[0].NoPaga == "" {
			pagan[id] = l
		}
	}
	if b.Paga == nil || len(pagan) < 2 {
		return
	}
	presento, conocidos, apoyo := "", map[common.Address]int64(nil), map[string]libro.Apoyo{}
	if b.Presento != nil {
		if q, aspira := b.Presento(ctx); aspira {
			presento = q
		}
	}
	if b.Conocidos != nil {
		conocidos = b.Conocidos()
	}
	if len(conocidos) > 0 {
		apoyo = b.apoyos(ctx, pagan, conocidos)
	}
	suya := func(l []Mesa) bool { return presento != "" && l[0].Abre == presento }
	hay := false
	for _, l := range pagan {
		hay = hay || suya(l)
	}
	van, mas, todos := map[string][3]int64{}, [3]int64{}, libro.ApoyoDe(conocidos, maps.Keys(conocidos)).Peso
	for id, l := range pagan {
		x := [3]int64{apoyo[id].Peso, 0, apoyo[id].Peso}
		if suya(l) {
			x[1] = 1
		} else if hay {
			if x[0] -= apoyo[id].Mayor; x[0] < todos/10 {
				x[0] = 0
			}
		}
		if van[id] = x; slices.Compare(x[:], mas[:]) > 0 {
			mas = x
		}
	}
	maps.DeleteFunc(por, func(id string, l []Mesa) bool { return l[0].NoPaga == "" && van[id] != mas })
}

// maxCadena es lo que se lee de la cadena de una carrera para ver quién enseña en ella; maxCadenas, de las de todas las que compiten; y esperaCadenas, lo que se espera a todas: a una mesa que da la suya a cuentagotas, o a
// doscientas, no se le puede dejar parar a quien busca. Variable para poder probarlo.
const maxCadena, maxCadenas = 4 << 20, 32 << 20

var esperaCadenas = 15 * time.Second

// conGente es lo leído de la cadena de una carrera. Cada vez se sigue desde donde se dejó.
type conGente struct {
	r      *premios.Registros
	leido  int64
	mirado time.Time
}

// apoyos da el de cada carrera: la gente conocida que está en ella. Cada persona está en una sola: en la que más entregas ha firmado y, si son las mismas, en la de la última. Quien se pasó un rato por otra no la apoya toda la semana. No vale lo que
// diga la mesa que ha hecho, que se lo puede inventar, ni solo la última, que la hora también la pone ella. De quien no ha entregado nada en ninguna cuenta dónde lo ve entrar este ordenador, si es en la que lleva o en la que enseña él; y si no,
// la que abrió.
func (b *Buscador) apoyos(ctx context.Context, por map[string][]Mesa, conocidos map[common.Address]int64) map[string]libro.Apoyo {
	b.leyendo.Lock()
	defer b.leyendo.Unlock()
	ctx, fin := context.WithTimeout(ctx, esperaCadenas)
	defer fin()
	antes, tope := b.conGente, int64(min(maxCadena, maxCadenas/max(1, len(por))))
	b.conGente = map[string]*conGente{} // de las que ya no compiten no se guarda nada
	var g sync.WaitGroup
	for id, l := range por {
		x := antes[id]
		if x == nil {
			x = &conGente{r: &premios.Registros{Conf: l[0].conf}}
		}
		b.conGente[id] = x
		if time.Since(x.mirado) < 2*time.Minute {
			continue
		}
		g.Go(func() {
			for _, m := range l[:min(len(l), 3)] {
				b.leerCadena(ctx, m, x, tope)
			}
			x.mirado = time.Now()
		})
	}
	g.Wait()
	type sitio struct {
		id          string
		van, cuando int64 // entregas firmadas, y cuándo la última; sin ninguna, 0 y por qué se sabe que está
	}
	donde, ahora := map[common.Address]sitio{}, time.Now().Add(5*time.Minute).UnixMilli()
	pon := func(d common.Address, x sitio) {
		if ya, hay := donde[d]; conocidos[d] > 0 && (!hay || cmp.Or(cmp.Compare(x.van, ya.van), cmp.Compare(x.cuando, ya.cuando), cmp.Compare(ya.id, x.id)) > 0) {
			donde[d] = x
		}
	}
	for id, l := range por {
		for d, n := range b.conGente[id].r.Firmadas(func(d common.Address) bool { return conocidos[d] > 0 }) {
			if n[1] > ahora { // esa hora no ha llegado
				n[1] = 0
			}
			pon(d, sitio{id, n[0], n[1]})
		}
		for _, m := range l {
			if m.Abre != "" {
				pon(common.HexToAddress(m.Abre), sitio{id, 0, 0})
			}
			for _, d := range m.dentro {
				if m.mia && common.IsHexAddress(d) {
					pon(common.HexToAddress(d), sitio{id, 0, 1})
				}
			}
		}
	}
	estan := map[string][]common.Address{}
	for d, x := range donde {
		estan[x.id] = append(estan[x.id], d)
	}
	sale := map[string]libro.Apoyo{}
	for id := range por {
		sale[id] = libro.ApoyoDe(conocidos, slices.Values(estan[id]))
	}
	return sale
}

// leerCadena sigue leyendo, de una mesa o de la copia de aquí, los apuntes que vayan seguidos y bien firmados, hasta tope.
func (b *Buscador) leerCadena(ctx context.Context, m Mesa, x *conGente, tope int64) {
	sigue := func(d *json.Decoder) bool {
		e, err := premios.LeerSuelto(d)
		return err == nil && x.r.Seguir(e) == nil
	}
	if m.carpeta != "" {
		if f, err := os.Open(filepath.Join(m.carpeta, premios.FApuntes)); err == nil {
			defer f.Close()
			x.r = &premios.Registros{Conf: m.conf}
			for d := json.NewDecoder(io.LimitReader(f, maxCadena)); sigue(d); {
			}
		}
		return
	}
	for antes := -1; antes < len(x.r.Cadena) && x.leido < tope; { // las mesas los dan por partes
		antes = len(x.r.Cadena)
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/apuntes?desde=%d&c=%s", m.URL, antes, m.Carrera), nil)
		if err != nil {
			return
		}
		y, err := b.cliente().Do(q)
		if err != nil {
			return
		}
		queda := &io.LimitedReader{R: y.Body, N: tope - x.leido}
		d := json.NewDecoder(queda)
		for range 3 { // {"apuntes":[
			d.Token()
		}
		for d.More() && sigue(d) {
		}
		x.leido = tope - queda.N
		y.Body.Close()
	}
}

// antes dice si conviene más la primera de dos carreras.
func (b *Buscador) antes(l, m []Mesa) bool {
	if b.Paga != nil && l[0].NoPaga == "" && m[0].NoPaga == "" { // de cada semana se paga una: todos tienen que ir a la misma, y esto lo ven todos igual
		if l[0].va != (vez{}) {
			return l[0].va.antes(m[0].va)
		}
		return l[0].abiertaAntes(m[0])
	}
	return cmp.Or(cmp.Compare(min(1, len(l[0].NoPaga)), min(1, len(m[0].NoPaga))), cmp.Compare(l[0].orden, m[0].orden), cmp.Compare(m[0].Equipos, l[0].Equipos),
		cmp.Compare(len(m), len(l)), cmp.Compare(m[0].Paso, l[0].Paso)) < 0
}

// abiertaAntes ordena las carreras: primero las que ya avanzan, por cuándo cerró su primer paso quien las abrió, que va firmado; después las que no han dado
// ninguno.
func (m Mesa) abiertaAntes(otra Mesa) bool {
	cuando := func(x Mesa) int64 {
		if x.Abrio > 0 {
			return x.Abrio
		}
		return x.Desde
	}
	return cmp.Or(antesSi(m.Abrio > 0, otra.Abrio > 0), cmp.Compare(cuando(m), cuando(otra)), cmp.Compare(m.Carrera, otra.Carrera)) < 0
}

// antesSi ordena delante lo que cumple algo.
func antesSi(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// modeloDe dice qué modelo se enseña en una carrera, si lo conoce este programa. El fichero que se baja sale siempre de la ficha que trae el
// programa: una mesa no puede hacer que nadie se baje otra cosa.
func (b *Buscador) modeloDe(ctx context.Context, m Mesa) (tipos.Manifiesto, bool) {
	if man, ok := b.Conocido(m.Manifiesto); ok {
		return man, true
	}
	x, err := b.traer(ctx, m.URL+"/manifiesto.json", 4<<20) // otra ficha del mismo modelo, por ejemplo con otro ajuste
	var suyo tipos.Manifiesto
	if err != nil || sobre.ID(x) != m.Manifiesto || json.Unmarshal(x, &suyo) != nil {
		return suyo, false
	}
	for _, man := range b.Modelos {
		if man.Modelo.Sha256 != "" && strings.EqualFold(man.Modelo.Sha256, suyo.Modelo.Sha256) {
			return man, true
		}
	}
	return suyo, false
}

// preguntar a la vez a varias mesas.
func (b *Buscador) preguntar(ctx context.Context, orden int, urls []string) (l []Mesa, fallos []error) {
	urls = unicas(urls)
	ctx, fin := context.WithTimeout(ctx, esperaTodas) // las que no contestan nunca no retrasan a las demás: se pregunta por orden, y las de los puestos van delante
	defer fin()
	var mu sync.Mutex
	var g sync.WaitGroup
	turno := make(chan struct{}, 24)
	for _, u := range urls[:min(len(urls), maxMesas)] {
		if u == "" {
			continue
		}
		g.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			m, err := b.mirar(ctx, u)
			if err != nil && ctx.Err() == nil {
				m, err = b.mirar(ctx, u) // un corte suelto no es que no esté
			}
			m.orden = orden
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
			} else {
				l = append(l, m)
			}
		})
	}
	g.Wait()
	return l, fallos
}

var reCarrera = regexp.MustCompile(`^[0-9a-f]{64}$`)

// mirar qué carrera enseña una mesa, cómo va y quién la abrió de verdad.
func (b *Buscador) mirar(ctx context.Context, u string) (Mesa, error) {
	m, err := b.comoVa(ctx, u)
	if err == nil {
		b.probar(ctx, &m)
	}
	return m, err
}

// comoVa lo que dice una mesa, sin comprobar nada.
func (b *Buscador) comoVa(ctx context.Context, u string) (Mesa, error) {
	m := Mesa{URL: u}
	x, err := b.traer(ctx, u+"/config", 8<<20)
	if err != nil {
		return m, err
	}
	if err := m.leer(x); err != nil {
		return m, err
	}
	if b.Red != "" && (premios.Conf{Red: m.Red}).DeOtra(b.Red) {
		return m, errOtraRed
	}
	if x, err = b.traer(ctx, u+"/estado?c="+m.Carrera, 16<<20); err != nil {
		return m, err
	}
	var e struct {
		Paso    int                        `json:"paso"`
		Perdida bool                       `json:"perdida"`
		Fin     bool                       `json:"fin"`
		Equipos map[string]json.RawMessage `json:"equipos"`
	}
	if err := json.Unmarshal(x, &e); err != nil {
		return m, errors.New("no se entiende cómo va")
	}
	m.Paso, m.Fin, m.Perdida, m.Equipos, m.dentro = e.Paso, e.Fin, e.Perdida, len(e.Equipos), slices.Collect(maps.Keys(e.Equipos))
	return m, nil
}

// probar mira quién es esa mesa y quién abrió de verdad la carrera. Los ajustes los escribe cualquiera, y puede poner ahí el nombre de un puesto: solo lo prueba
// una firma suya. Si la carrera ya avanza, la de su primer paso. Si no, la de su propia mesa, que contesta firmando el número que se le acaba de mandar.
func (b *Buscador) probar(ctx context.Context, m *Mesa) {
	reto := fmt.Sprintf("%016x%016x", rand.Uint64(), rand.Uint64())
	var x struct {
		Firmada tipos.Sobre `json:"firmada"`
	}
	var c struct {
		Carrera string       `json:"carrera"`
		Reto    string       `json:"reto"`
		Apuntes int          `json:"apuntes"`
		Paso    int          `json:"paso"`
		Fin     bool         `json:"fin"`
		Anuncio *tipos.Sobre `json:"anuncio"`
	}
	y, err := b.traer(ctx, m.URL+"/cabeza?reto="+reto+"&c="+m.Carrera, 1<<20)
	if err != nil || json.Unmarshal(y, &x) != nil {
		return
	}
	s, err := sobre.Abrir(x.Firmada, "enjambre/cabeza")
	if err != nil || json.Unmarshal(s.Cuerpo, &c) != nil || c.Carrera != m.Carrera || c.Reto != reto {
		return
	}
	cuenta := strings.ToLower(sobre.Dir(s.Quien))
	m.Paso, m.Fin = max(0, c.Paso), c.Fin
	// Que sea suya esa dirección también lo dice ella: si no, otro podría ponerse en medio y pasar por la mesa de un puesto.
	if c.Anuncio != nil {
		var suya struct {
			Carrera string `json:"carrera"`
			URL     string `json:"url"`
		}
		if a, err := sobre.Abrir(*c.Anuncio, "enjambre/mesa"); err == nil && a.Quien == s.Quien && json.Unmarshal(a.Cuerpo, &suya) == nil && suya.Carrera == m.Carrera && strings.TrimRight(suya.URL, "/") == m.URL {
			m.Cuenta = cuenta
		}
	}
	if c.Apuntes == 0 {
		if cuenta == m.Primera {
			m.Abre = cuenta
		}
		return
	}
	b.ojo.Lock()
	p, ya := b.primeros[m.Carrera]
	b.ojo.Unlock()
	if !ya {
		e, err := b.primerApunte(ctx, *m)
		if err != nil || !e.Paso || e.Anterior != m.Carrera || !strings.EqualFold(sobre.Dir(e.Quien), m.Primera) {
			return
		}
		p = primero{m.Primera, e.Ms}
		b.ojo.Lock()
		if b.primeros == nil || len(b.primeros) > 1000 {
			b.primeros = map[string]primero{}
		}
		b.primeros[m.Carrera] = p
		b.ojo.Unlock()
	}
	m.Abre, m.Abrio = p.abre, p.abrio
}

// primerApunte de la cadena de una carrera, con su firma comprobada. Los demás ni se leen.
func (b *Buscador) primerApunte(ctx context.Context, m Mesa) (*premios.Apunte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL+"/apuntes?desde=0&c="+m.Carrera, nil)
	if err != nil {
		return nil, err
	}
	q, err := b.cliente().Do(r)
	if err != nil {
		return nil, err
	}
	defer q.Body.Close()
	if q.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("contesta %d", q.StatusCode)
	}
	return premios.LeerPrimero(io.LimitReader(q.Body, 4<<20))
}

// leer los ajustes de una carrera. Su identificador sale de ellos: una mesa no puede enseñar otros con el mismo.
func (m *Mesa) leer(x []byte) error {
	var c struct {
		ID     string `json:"id"`
		Relevo struct {
			Primera string `json:"primera"`
			Desde   int64  `json:"desde"`
			Hasta   int64  `json:"hasta"`
		} `json:"relevo"`
		Ajustes struct {
			Formato string `json:"formato"`
		} `json:"ajustes"`
	}
	if err := json.Unmarshal(x, &c); err != nil || !reCarrera.MatchString(c.ID) {
		return errors.New("eso no es una mesa")
	}
	conf, err := premios.LeerConf(x)
	if err != nil {
		return err
	}
	m.Carrera, m.Nombre, m.Manifiesto, m.Formato, m.Receta, m.ParteDe = conf.ID, frase(conf.Nombre), conf.Manifiesto, c.Ajustes.Formato, conf.Receta, conf.ParteDe
	m.SigueA, m.Huella, m.Aspirante, m.Reglas, m.Red, m.conf = conf.SigueA, conf.Huella, conf.Aspirante, conf.Reglas, conf.Red, conf
	m.Primera, m.Desde, m.Hasta = strings.ToLower(c.Relevo.Primera), c.Relevo.Desde, c.Relevo.Hasta
	return nil
}

// cliente: una mesa va por http y con su número, así que no vale el de las puertas. Fuera de las pruebas no se conecta con direcciones internas,
// salvo con las que escriba la propia persona: puede tener la mesa en su casa.
func (b *Buscador) cliente() *http.Client {
	b.unaVez.Do(func() {
		d := &net.Dialer{Timeout: 5 * time.Second}
		if !b.Local && len(b.Fijas) == 0 {
			d.Control = func(_, dir string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(dir)
				if err != nil || enlace.EsInterna(ap.Addr()) {
					return enlace.ErrInterna
				}
				return nil
			}
		}
		b.http = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, MaxIdleConnsPerHost: 2, IdleConnTimeout: 20 * time.Second, ResponseHeaderTimeout: esperaMesa},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	})
	return b.http
}

func (b *Buscador) traer(ctx context.Context, u string, max int64) ([]byte, error) {
	if x, err := url.Parse(u); err != nil || x.Host == "" || x.User != nil || x.Scheme != "http" && x.Scheme != "https" {
		return nil, errors.New("esa dirección no vale: tiene que ser como http://1.2.3.4:8080")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	q, err := b.cliente().Do(r)
	if err != nil {
		return nil, err
	}
	defer q.Body.Close()
	if q.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("contesta %d", q.StatusCode)
	}
	x, err := io.ReadAll(io.LimitReader(q.Body, max+1))
	if err == nil && int64(len(x)) > max {
		err = errors.New("contesta demasiado largo")
	}
	return x, err
}

// dePuertas pregunta a unas cuantas puertas qué mesas conocen.
func (b *Buscador) dePuertas(ctx context.Context) []string {
	if b.Puertas == nil {
		return nil
	}
	l, contestan := b.preguntarPuertas(ctx, b.Puertas())
	if !contestan && b.Otras != nil && ctx.Err() == nil {
		l, _ = b.preguntarPuertas(ctx, b.Otras(ctx))
	}
	return l
}

func (b *Buscador) preguntarPuertas(ctx context.Context, ps []string) (l []string, contestan bool) {
	h := enlace.NuevoHTTP(b.Local)
	defer h.CloseIdleConnections()
	ctx, fin := context.WithTimeout(ctx, 10*time.Second)
	defer fin()
	var primero []string
	var mu sync.Mutex
	var g sync.WaitGroup
	for _, p := range ps[:min(len(ps), 6)] {
		g.Go(func() {
			var r struct {
				Mesas  []string      `json:"mesas"`
				Sobres []tipos.Sobre `json:"sobres"`
			}
			if _, err := enlace.Pedir(ctx, h, http.MethodGet, strings.TrimRight(p, "/")+"/v1/mesas", nil, &r, 1<<20); err != nil {
				return
			}
			suyas := b.dePuestos(r.Sobres)
			rand.Shuffle(len(r.Mesas), func(i, j int) { r.Mesas[i], r.Mesas[j] = r.Mesas[j], r.Mesas[i] })
			mu.Lock()
			defer mu.Unlock()
			contestan = true
			primero = append(primero, suyas...)
			l = append(l, r.Mesas[:min(len(r.Mesas), 50)]...) // ninguna puerta puede llenar la lista ella sola
		})
	}
	g.Wait()
	return unicas(primero, l), contestan
}

// dePuestos son las direcciones que anuncian, con su firma, las cuentas de los nueve puestos. Van delante: así nadie las tapa con cientos de mesas inventadas.
func (b *Buscador) dePuestos(l []tipos.Sobre) (r []string) {
	if b.EsPuesto == nil {
		return nil
	}
	for _, s := range l[:min(len(l), 500)] {
		var c struct {
			URL string `json:"url"`
		}
		if a, err := sobre.Abrir(s, "mesa"); err == nil && json.Unmarshal(a.Cuerpo, &c) == nil && c.URL != "" && b.EsPuesto(strings.ToLower(sobre.Dir(a.Quien))) {
			r = append(r, c.URL)
		}
	}
	return r
}

// unicas junta unas listas sin repetir nada y sin cambiar el orden.
func unicas(ls ...[]string) (r []string) {
	ya := map[string]bool{}
	for _, l := range ls {
		for _, x := range l {
			if x = strings.TrimRight(strings.TrimSpace(x), "/"); x != "" && !ya[x] {
				ya[x], r = true, append(r, x)
			}
		}
	}
	return r
}

// delRegistro lee las mesas apuntadas en el contrato. Es lo que queda cuando no contesta nadie conocido: no depende de ningún servidor nuestro.
func (b *Buscador) delRegistro(ctx context.Context) []string {
	if b.Registro == nil {
		return nil
	}
	r := &b.registro
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.cuando) < cadaRegistro {
		return r.l
	}
	ctx, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	as, _ := b.Registro(ctx) // si falla alguna página, sirve lo que se haya leído
	if len(as) == 0 {
		return r.l
	}
	r.l, r.cuando = nil, time.Now()
	for _, a := range as {
		if u := DireccionAnunciada(a); u != "" {
			r.l = append(r.l, u)
		}
	}
	return r.l
}

var reNumero = regexp.MustCompile(`^p([0-9]{1,5})\.([0-9]{1,3}(?:-[0-9]{1,3}){3})\.[a-z.]+$`)

// DireccionAnunciada traduce un anuncio del Registro a la dirección de una mesa, o vacío si no es de una mesa. En la misma lista están las puertas:
// su clave es una dirección de Ethereum y empieza por doce ceros; la de una mesa es el identificador de su carrera. El contrato solo admite nombres:
// «p8080.1-2-3-4.sslip.io» es http://1.2.3.4:8080, y para entenderlo no se pregunta a nadie. Igual que mejora/enjambre/encontrar.py.
func DireccionAnunciada(a cadena.AnuncioPuerta) string {
	if a.Clave == [32]byte{} || [12]byte(a.Clave[:12]) == [12]byte{} {
		return ""
	}
	if x := reNumero.FindStringSubmatch(a.Dominio); x != nil {
		return "http://" + strings.ReplaceAll(x[2], "-", ".") + ":" + x[1]
	}
	return "https://" + a.Dominio
}

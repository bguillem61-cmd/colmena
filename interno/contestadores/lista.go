package contestadores

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"golang.org/x/time/rate"
)

// Topes de la lista de una puerta. Quien aparece de nuevas tiene menos sitio, no la puerta cerrada: si están ocupados los suyos, entra igual
// en lugar de alguien que no esté conectado o de quien más sitio ocupe. Valen al entrar y también al cambiar de cuenta o empezar a contar como
// alguien con trabajo pagado: si no, un equipo dejaría libre su sitio y ocuparía otro sin que nadie los contara.
type Topes struct {
	Nuevos     int // equipos sin trabajo pagado
	Todos      int
	Reserva    int // de todos los sitios, los que nunca ocupa quien ya tiene trabajo pagado: así siempre cabe alguien que acaba de llegar
	PorRed     int // nuevos que se apuntan desde una misma red de origen
	PorRedPago int // los mismos, pero con trabajo pagado
	PorPuerta  int // nuevos copiados de un mismo servidor
	PorCuenta  int // equipos de una misma cuenta
}

var TopesNormales = Topes{Nuevos: 256, Todos: 512, Reserva: 128, PorRed: 8, PorRedPago: 32, PorPuerta: 64, PorCuenta: 16}

const (
	copiasALaVez   = 8                      // a cuántas puertas se pregunta en cada vuelta: basta para que todas acaben sabiendo lo mismo
	maxPuertas     = 300                    // las que se recuerdan porque alguien las ha dicho
	porServidor    = 3                      // y de un mismo servidor
	maxDecir       = 100                    // las que se dicen de una vez a quien pregunta
	entreSaludos   = 200 * time.Millisecond // cada cuánto se visita, como mucho, a una puerta desconocida que dice serlo
	fallosDicha    = 3                      // seguidos, y se olvida
	malosPorCopia  = 8                      // anuncios que no valen antes de dejar de escuchar a una puerta
	guardaSemanas  = time.Hour              // cuánto sirve lo leído en la cadena sobre una cuenta
	tregua         = 20 * time.Second       // recién apuntado: tiempo para conectarse antes de contar como ausente
	MaxRespuesta   = 2 << 20                // de GET /v1/contestadores
	maxPorPuerta   = 600                    // los que se miran de una sola puerta: una honrada no guarda más de 512, y los de red.json
	origenDePuerta = "puerta "
)

// Lecturas de la cadena para saber si una cuenta tiene trabajo pagado: un tope para todos y, antes, otro para cada sitio del que vienen los
// anuncios. Así quien los manda con cuentas inventadas gasta los suyos, no los de los demás.
const (
	lecturasSeguidas   = 40
	entreLecturas      = 2 * time.Second
	lecturasPorRed     = 8 // seguidas, y otra cada cinco minutos
	entrePorRed        = 5 * time.Minute
	lecturasPorPuerta  = 32
	entrePorPuerta     = time.Minute
	pendientesPorVez   = 20
	visitasPorRed      = 3 // puertas desconocidas que se visitan seguidas porque lo dice un mismo sitio, y otra cada diez segundos
	entreVisitasPorRed = 10 * time.Second
)

// Config de una lista. Solo Red es obligatoria.
type Config struct {
	Red      perfil.Red
	HTTP     *http.Client
	Puertas  func() []string // de cuáles se copian anuncios
	Topes    *Topes
	EnLinea  func(nodo string) bool // si espera preguntas aquí ahora; nil = no se sabe
	Semanas  func(ctx context.Context, cuenta common.Address) (uint32, error)
	Cada     time.Duration // entre copias; 0 = un minuto, o 2 s en la red de pruebas local
	Registro *slog.Logger
	Ahora    func() time.Time
}

type ficha struct {
	a       Anuncio
	origen  string // la red de quien lo apuntó, o el servidor del que se copió
	probado bool   // la cuenta que lo avala ya ha cobrado por trabajar
	desde   time.Time
}

// grupo con el que comparte sitio: los que han venido del mismo lado o, si tienen trabajo pagado, los de la misma cuenta.
func (f *ficha) grupo() string {
	if f.probado {
		return f.a.Cuenta
	}
	return f.origen
}

type leidas struct {
	n   uint32
	cua time.Time
}

// conocida es una puerta que se conoce porque ella u otra lo ha dicho.
type conocida struct {
	servidor string // el nombre y la carpeta no cuentan: con un solo servidor se tienen los que se quiera
	fallos   int    // seguidos
}

type viva struct {
	servidor string
	cuando   time.Time
}

// Lista son los anuncios que conoce una puerta. Solo está en memoria: si se apaga, los equipos y las demás puertas se los vuelven a dar.
// Pregunta a EnLinea con su cerrojo echado: quien la use no debe llamarla con el que EnLinea necesite.
type Lista struct {
	c     Config
	t     Topes
	cada  time.Duration
	reg   *slog.Logger
	deRed map[string]bool // los de red.json no ocupan sitio de nadie

	mu       sync.Mutex
	m        map[string]*ficha
	semanas  map[string]leidas
	lecturas *rate.Limiter            // de la cadena, entre todos
	cupos    map[string]*rate.Limiter // lecturas y visitas de cada sitio
	vivas    map[string]viva          // puertas que han contestado
	dichas   map[string]*conocida
	soy      string    // dirección de esta puerta
	saludo   time.Time // el próximo saludo a una desconocida que se permite
}

func NuevaLista(c Config) *Lista {
	l := &Lista{c: c, t: TopesNormales, cada: c.Cada, reg: c.Registro, deRed: map[string]bool{}, m: map[string]*ficha{}, semanas: map[string]leidas{}, vivas: map[string]viva{},
		dichas: map[string]*conocida{}, cupos: map[string]*rate.Limiter{}, lecturas: rate.NewLimiter(rate.Every(entreLecturas), lecturasSeguidas)}
	if c.Topes != nil {
		l.t = *c.Topes
	}
	if l.cada == 0 {
		if l.cada = time.Minute; c.Red.Perfil.Nombre == "local" {
			l.cada = 2 * time.Second
		}
	}
	if l.reg == nil {
		l.reg = slog.New(slog.DiscardHandler)
	}
	if l.c.HTTP == nil {
		l.c.HTTP = enlace.NuevoHTTP(c.Red.Perfil.Nombre == "local")
	}
	if l.c.Ahora == nil {
		l.c.Ahora = time.Now
	}
	for _, x := range c.Red.Contestadores {
		l.deRed[strings.ToLower(x.Nodo)] = true
	}
	return l
}

// Esta dice si un equipo puede contestar por aquí: está en red.json o tiene un anuncio vigente.
func (l *Lista) Esta(nodo string) bool {
	if l.deRed[nodo] {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.m[nodo]
	return f != nil && f.a.Vigente(l.c.Ahora())
}

// EsperaEn dice en qué puertas espera preguntas un equipo, según su anuncio, y cuál es esta. De uno de red.json que no se anuncia, las de red.json.
func (l *Lista) EsperaEn(nodo string) (puertas []string, soy string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.m[nodo]; f != nil && f.a.Vigente(l.c.Ahora()) {
		return slices.Clone(f.a.Puertas), l.soy
	}
	if l.deRed[nodo] {
		return slices.Clone(l.c.Red.Puertas), l.soy
	}
	return nil, l.soy
}

// DeRed dice si un equipo está escrito en red.json.
func (l *Lista) DeRed(nodo string) bool { return l.deRed[nodo] }

// DeFiar dice si un equipo tiene trabajo pagado o está en red.json. A los demás se les da menos sitio.
func (l *Lista) DeFiar(nodo string) bool {
	if l.deRed[nodo] {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.m[nodo]
	return f != nil && f.probado
}

func esCopia(origen string) bool { return strings.HasPrefix(origen, origenDePuerta) }

// Poner apunta un anuncio. origen es la red desde la que llega. Dice si ha cambiado algo.
func (l *Lista) Poner(ctx context.Context, s tipos.Sobre, origen string) (bool, error) {
	if a, ya, mira := l.tiene(s, origen); ya {
		if mira && l.haCobrado(ctx, a.Cuenta, origen) {
			l.ascender(a)
		}
		return false, nil
	}
	a, err := Revisar(l.c.Red, s, l.c.Ahora())
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	v := l.m[a.Nodo]
	probado := l.deRed[a.Nodo] || v != nil && v.a.Cuenta == a.Cuenta && v.probado
	// La cadena solo se lee si puede servir de algo: que no sea viejo ni pase del tope de su cuenta. De los copiados, solo si falta sitio: ya lo
	// miran las puertas en las que espera, y aquí se mira después sin prisa.
	mira := !probado && a.Cuenta != "" && (v == nil || v.a.Ms < a.Ms) && l.deCuenta(a.Cuenta, a.Nodo) < l.t.PorCuenta && (!esCopia(origen) || l.nuevos() >= l.t.Nuevos*3/4)
	l.mu.Unlock()
	if mira {
		probado = l.haCobrado(ctx, a.Cuenta, origen)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.poner(a, origen, probado)
}

// tiene dice si ese mismo anuncio ya está. Si se había copiado de otra puerta y ahora lo trae alguien, cuenta como suyo; y mira dice que toca
// comprobar en la cadena la cuenta que avala a ese equipo, porque aún cuenta como nuevo.
func (l *Lista) tiene(s tipos.Sobre, origen string) (a Anuncio, ya, mira bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.m {
		if f.a.Sobre == s {
			if esCopia(f.origen) && !esCopia(origen) {
				l.mudar(f, origen)
			}
			return f.a, true, !esCopia(origen) && !f.probado && f.a.Cuenta != ""
		}
	}
	return a, false, false
}

func (l *Lista) nuevos() (n int) {
	for _, f := range l.m {
		if !f.probado {
			n++
		}
	}
	return n
}

// de cuenta los que han llegado de un sitio, con trabajo pagado o sin él.
func (l *Lista) de(origen string, probado bool) (n int) {
	for _, f := range l.m {
		if f.probado == probado && f.origen == origen {
			n++
		}
	}
	return n
}

// deCuenta son los equipos de una misma cuenta, sin contar uno.
func (l *Lista) deCuenta(cuenta, menos string) (n int) {
	for x, f := range l.m {
		if f.a.Cuenta == cuenta && x != menos {
			n++
		}
	}
	return n
}

// tope de los que pueden venir de un sitio. De un servidor se copian todos los que tengan trabajo pagado: para ellos está el de cada cuenta.
func (l *Lista) tope(origen string, probado bool) int {
	switch {
	case esCopia(origen) && probado:
		return l.t.Todos
	case esCopia(origen):
		return l.t.PorPuerta
	case probado:
		return l.t.PorRedPago
	}
	return l.t.PorRed
}

// mudar hace que un equipo cuente como llegado de otro sitio, si allí le cabe.
func (l *Lista) mudar(f *ficha, origen string) {
	if f.origen != origen && l.de(origen, f.probado) < l.tope(origen, f.probado) {
		f.origen = origen
	}
}

// poner apunta un anuncio comprobado. Con mu tomado.
func (l *Lista) poner(a Anuncio, origen string, probado bool) (bool, error) {
	v := l.m[a.Nodo]
	if v == nil {
		n := &ficha{a: a, origen: origen, probado: probado, desde: l.c.Ahora()}
		if err := l.hacerHueco(n); err != nil {
			return false, err
		}
		l.m[a.Nodo] = n
		return true, nil
	}
	if v.a.Ms >= a.Ms {
		if v.a.Sobre == a.Sobre {
			return false, nil
		}
		return false, no(http.StatusConflict, "viejo", "Ya hay un anuncio más nuevo de ese equipo.")
	}
	n := *v
	n.a, n.probado = a, probado
	if n.a.Cuenta != v.a.Cuenta || n.probado != v.probado {
		err := l.cambiar(v, &n)
		if err != nil && n.a.Cuenta != v.a.Cuenta {
			return false, err
		}
		if err == nil {
			v = &n
		}
	}
	if v.a = a; !esCopia(origen) { // lo ha traído él: ya no cuenta como cosa de la puerta que lo contó
		l.mudar(v, origen)
	}
	return true, nil
}

// cambiar pone una ficha en lugar de otra del mismo equipo, con los topes que tendría si llegara ahora. Si no cabe, se queda la que había.
func (l *Lista) cambiar(v, n *ficha) error {
	delete(l.m, v.a.Nodo)
	err := l.hacerHueco(n)
	if err != nil {
		n = v
	}
	l.m[n.a.Nodo] = n
	return err
}

// ascender apunta que un equipo de la lista tiene trabajo pagado.
func (l *Lista) ascender(a Anuncio) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if v := l.m[a.Nodo]; v != nil && !v.probado && v.a.Cuenta == a.Cuenta {
		n := *v
		n.probado = true
		l.cambiar(v, &n)
	}
}

// hacerHueco comprueba los topes para uno que llega, y quita a otro si hace falta.
func (l *Lista) hacerHueco(n *ficha) error {
	if l.deRed[n.a.Nodo] {
		return nil
	}
	if n.a.Cuenta != "" && l.deCuenta(n.a.Cuenta, "") >= l.t.PorCuenta {
		return no(http.StatusTooManyRequests, "por_cuenta", "Esa cuenta ya tiene apuntados todos los equipos que se admiten a una sola.")
	}
	ahora := l.c.Ahora()
	if l.de(n.origen, n.probado) >= l.tope(n.origen, n.probado) && !l.cambiarUno(n, ahora) {
		return no(http.StatusTooManyRequests, "por_red", "Desde ahí ya hay apuntados todos los equipos que se admiten.")
	}
	cabe, nuevos := true, l.nuevos()
	switch {
	case n.probado && len(l.m)-nuevos >= l.t.Todos-l.t.Reserva:
		cabe = l.hacerSitio(n, true, ahora)
	case len(l.m) >= l.t.Todos, !n.probado && nuevos >= l.t.Nuevos:
		cabe = l.hacerSitio(n, false, ahora)
	}
	if !cabe {
		return no(http.StatusTooManyRequests, "lista_llena", "Esta puerta ya tiene apuntados todos los equipos que le caben. Prueba en otra o más tarde.")
	}
	return nil
}

func (l *Lista) ausente(f *ficha, ahora time.Time) bool {
	return ahora.Sub(f.desde) > tregua && (l.c.EnLinea == nil || !l.c.EnLinea(f.a.Nodo))
}

// cambiarUno quita, de los que han venido del mismo sitio que n, el que lleve más tiempo sin estar conectado aquí.
func (l *Lista) cambiarUno(n *ficha, ahora time.Time) bool {
	var peor *ficha
	for _, f := range l.m {
		if f.probado == n.probado && f.origen == n.origen && !l.deRed[f.a.Nodo] && l.ausente(f, ahora) && (peor == nil || f.a.Ms < peor.a.Ms) {
			peor = f
		}
	}
	if peor == nil {
		return false
	}
	delete(l.m, peor.a.Nodo)
	return true
}

// hacerSitio quita a un equipo, de los que tienen trabajo pagado o de los nuevos: antes a los que no están conectados y, entre iguales, uno del
// grupo que más tenga. Si todos están conectados, solo pierde sitio quien tiene más que el que llega: así mil anuncios de una persona no cierran
// la puerta a otra.
func (l *Lista) hacerSitio(n *ficha, probados bool, ahora time.Time) bool {
	cuantos := map[string]int{}
	for _, f := range l.m {
		if f.probado == probados {
			cuantos[f.grupo()]++
		}
	}
	var peor *ficha
	va := false
	for _, f := range l.m {
		if f.probado != probados || l.deRed[f.a.Nodo] {
			continue
		}
		au := l.ausente(f, ahora)
		x, y := cuantos[f.grupo()], 0
		if peor != nil {
			y = cuantos[peor.grupo()]
		}
		if peor == nil || au && !va || au == va && (x > y || x == y && f.desde.After(peor.desde)) {
			peor, va = f, au
		}
	}
	if peor == nil || !va && n.probado == probados && cuantos[peor.grupo()] <= cuantos[n.grupo()]+1 {
		return false
	}
	delete(l.m, peor.a.Nodo)
	return true
}

// cupo dice si a un sitio le queda alguna de esas cosas por hacer. Con mu tomado.
func (l *Lista) cupo(que, origen string, cada time.Duration, seguidas int, ahora time.Time) bool {
	k := que + origen
	x := l.cupos[k]
	if x == nil {
		if len(l.cupos) >= 5000 {
			for k, x := range l.cupos {
				if x.TokensAt(ahora) >= float64(x.Burst()) {
					delete(l.cupos, k)
				}
			}
		}
		x = rate.NewLimiter(rate.Every(cada), seguidas)
		l.cupos[k] = x
	}
	return x.AllowN(ahora, 1)
}

// haCobrado mira en la cadena si una cuenta ha cobrado alguna semana por trabajar. Se guarda una hora, y hay un tope de lecturas para todos y
// otro, que se mira antes, para cada sitio: con cuentas inventadas no se puede obligar a una puerta a leer la cadena sin parar, ni dejar sin
// lecturas a los demás. origen vacío: lo mira la propia puerta.
func (l *Lista) haCobrado(ctx context.Context, cuenta, origen string) bool {
	if l.c.Semanas == nil {
		return false
	}
	ahora := l.c.Ahora()
	l.mu.Lock()
	v, hay := l.semanas[cuenta]
	if hay && ahora.Sub(v.cua) < guardaSemanas {
		l.mu.Unlock()
		return v.n > 0
	}
	toca := true
	switch {
	case origen == "":
	case esCopia(origen):
		toca = l.cupo("lee ", origen, entrePorPuerta, lecturasPorPuerta, ahora)
	default:
		toca = l.cupo("lee ", origen, entrePorRed, lecturasPorRed, ahora)
	}
	if !toca || !l.lecturas.AllowN(ahora, 1) {
		l.mu.Unlock()
		return false
	}
	if len(l.semanas) > 5000 {
		clear(l.semanas)
	}
	l.mu.Unlock()
	c, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	n, err := l.c.Semanas(c, common.HexToAddress(cuenta))
	if err != nil {
		l.reg.Debug("no puedo mirar si una cuenta tiene trabajo pagado", "error", err)
		return false
	}
	l.mu.Lock()
	l.semanas[cuenta] = leidas{n, ahora}
	l.mu.Unlock()
	return n > 0
}

// mirarPendientes comprueba sin prisa las cuentas que no se pudieron mirar al llegar: las de quien vino copiado de otra puerta o cuando no
// quedaban lecturas. Antes, las de quien está conectado aquí. Deja la mitad de las lecturas para quien llegue.
func (l *Lista) mirarPendientes(ctx context.Context) {
	if l.c.Semanas == nil {
		return
	}
	ahora := l.c.Ahora()
	l.mu.Lock()
	var aqui, fuera []Anuncio
	for _, f := range l.m {
		if v, hay := l.semanas[f.a.Cuenta]; f.probado || f.a.Cuenta == "" || hay && ahora.Sub(v.cua) < guardaSemanas {
			continue
		}
		if l.ausente(f, ahora) {
			fuera = append(fuera, f.a)
		} else {
			aqui = append(aqui, f.a)
		}
	}
	l.mu.Unlock()
	for i, a := range append(aqui, fuera...) {
		if i >= pendientesPorVez || l.lecturas.TokensAt(ahora) < lecturasSeguidas/2 || ctx.Err() != nil {
			return
		}
		if l.haCobrado(ctx, a.Cuenta, "") {
			l.ascender(a)
		}
	}
}

// Vista es una línea de GET /v1/contestadores. Solo está firmado el sobre: lo demás lo dice la puerta.
type Vista struct {
	Nodo    string       `json:"nodo"`
	Sobre   *tipos.Sobre `json:"sobre"`              // null: está en red.json y no se ha anunciado
	Desde   int64        `json:"desde_ms,omitempty"` // desde cuándo lo conoce esta puerta
	EnLinea bool         `json:"en_linea"`
	Espera  *int         `json:"espera_s"`
}

// Respuesta de GET /v1/contestadores. Puertas son otras entradas que esta conoce y le contestan.
type Respuesta struct {
	Contestadores []Vista  `json:"contestadores"`
	Puertas       []string `json:"puertas"`
}

// Ver da los anuncios vigentes: primero los que ya tienen trabajo pagado y, después, los que lleven más tiempo. estado dice si un equipo
// espera preguntas aquí y cuánta cola tiene.
func (l *Lista) Ver(estado func(nodo string) (bool, *int)) Respuesta {
	ahora := l.c.Ahora()
	l.mu.Lock()
	var fs []ficha
	for _, f := range l.m {
		if f.a.Vigente(ahora) {
			fs = append(fs, *f)
		}
	}
	l.mu.Unlock()
	slices.SortFunc(fs, func(a, b ficha) int {
		if a.probado != b.probado {
			if a.probado {
				return -1
			}
			return 1
		}
		if c := a.desde.Compare(b.desde); c != 0 {
			return c
		}
		return strings.Compare(a.a.Nodo, b.a.Nodo)
	})
	r := Respuesta{Contestadores: []Vista{}, Puertas: l.Puertas()}
	dichos := map[string]bool{}
	poner := func(v Vista) {
		v.EnLinea, v.Espera = estado(v.Nodo)
		r.Contestadores = append(r.Contestadores, v)
		dichos[v.Nodo] = true
	}
	for _, f := range fs {
		poner(Vista{Nodo: f.a.Nodo, Sobre: &f.a.Sobre, Desde: f.desde.UnixMilli()})
	}
	for _, x := range l.c.Red.Contestadores {
		if n := strings.ToLower(x.Nodo); !dichos[n] {
			poner(Vista{Nodo: n})
		}
	}
	return r
}

// Numero de anuncios vigentes.
func (l *Lista) Numero() (n int) {
	ahora := l.c.Ahora()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.m {
		if f.a.Vigente(ahora) {
			n++
		}
	}
	return n
}

// Correr copia anuncios de otras puertas y olvida los caducados hasta que se cancele ctx.
func (l *Lista) Correr(ctx context.Context) {
	for ctx.Err() == nil {
		l.Copiar(ctx)
		l.limpiar()
		l.mirarPendientes(ctx)
		t := time.NewTimer(l.cada*3/4 + rand.N(l.cada/2))
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

func (l *Lista) limpiar() {
	ahora := l.c.Ahora()
	l.mu.Lock()
	defer l.mu.Unlock()
	for n, f := range l.m {
		if !f.a.Vigente(ahora) {
			delete(l.m, n)
		}
	}
	for u, v := range l.vivas {
		if ahora.Sub(v.cuando) > time.Hour {
			delete(l.vivas, u)
		}
	}
}

// Puertas que han contestado en la última hora: es lo que se dice a quien pregunta por otras entradas. Cada vez en otro orden y pocas de un mismo
// servidor, para que nadie tape a los demás.
func (l *Lista) Puertas() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := []string{}
	for u := range l.vivas {
		r = append(r, u)
	}
	rand.Shuffle(len(r), func(i, j int) { r[i], r[j] = r[j], r[i] })
	n := map[string]int{}
	r = slices.DeleteFunc(r, func(u string) bool { s := l.vivas[u].servidor; n[s]++; return n[s] > porServidor })
	return r[:min(len(r), maxDecir)]
}

// Soy dice en qué dirección está esta puerta. Se la cuenta a las demás al copiar de ellas: así una puerta nueva se da a conocer sin pagar
// el apunte en el contrato Registro.
func (l *Lista) Soy(u string) { l.mu.Lock(); l.soy = strings.TrimRight(u, "/"); l.mu.Unlock() }

// Presentada: alguien, desde origen, dice que en esa dirección hay una puerta. Se la visita una vez, por detrás, y solo se recuerda si saluda con
// su firma y con ese mismo nombre.
func (l *Lista) Presentada(u, origen string) {
	local := l.c.Red.Perfil.Nombre == "local"
	u, err := enlace.LimpiarPuerta(u, local)
	if err != nil {
		return
	}
	ahora := l.c.Ahora()
	l.mu.Lock()
	_, viva := l.vivas[u]
	if l.dichas[u] != nil || viva || u == l.soy || ahora.Before(l.saludo) || !local && !l.cupo("visita ", origen, entreVisitasPorRed, visitasPorRed, ahora) {
		l.mu.Unlock()
		return
	}
	if l.saludo = ahora.Add(entreSaludos); local {
		l.saludo = ahora.Add(entreSaludos / 4)
	}
	l.mu.Unlock()
	go func() {
		ctx, fin := context.WithTimeout(context.Background(), 8*time.Second)
		defer fin()
		s, err := enlace.Hola(ctx, l.c.HTTP, u, strings.ToLower(l.c.Red.Contratos.Liquidador), l.c.Ahora)
		if err != nil || !s.SuNombre {
			return
		}
		l.mu.Lock()
		cabe := l.recordar(u, s.Servidor)
		l.mu.Unlock()
		if cabe {
			l.reg.Info("conozco otra puerta de entrada", "puerta", u)
		}
	}()
}

// recordar apunta una puerta que acaba de saludar. De un mismo servidor, pocas. Si no caben más, sale una del servidor que más tenga; entre
// iguales, antes una que falle y, si no, la que toque al azar: así una lista llena no deja fuera a las que llegan después. Con mu tomado.
func (l *Lista) recordar(u, servidor string) bool {
	n := map[string]int{}
	for _, x := range l.dichas {
		n[x.servidor]++
	}
	if l.dichas[u] == nil && n[servidor] >= porServidor {
		return false
	}
	if len(l.dichas) >= maxPuertas {
		sale := ""
		for v, x := range l.dichas { // en cada vuelta, Go los da en otro orden
			if y := l.dichas[sale]; y == nil || n[x.servidor] > n[y.servidor] || n[x.servidor] == n[y.servidor] && x.fallos > y.fallos {
				sale = v
			}
		}
		delete(l.dichas, sale)
		delete(l.vivas, sale)
	}
	l.dichas[u], l.vivas[u] = &conocida{servidor: servidor}, viva{servidor, l.c.Ahora()}
	return true
}

// Copiar pide sus anuncios a unas cuantas puertas al azar, de servidores distintos si los hay. Cada uno se comprueba como si llegara de fuera.
func (l *Lista) Copiar(ctx context.Context) {
	if l.c.Puertas == nil {
		return
	}
	us := slices.Clone(l.c.Puertas())
	l.mu.Lock()
	de := map[string]string{}
	for u, x := range l.dichas {
		us = append(us, u)
		de[u] = x.servidor
	}
	soy := l.soy
	l.mu.Unlock()
	slices.Sort(us)
	us = slices.DeleteFunc(slices.Compact(us), func(u string) bool { return u == soy })
	us = enlace.Variadas(us, func(u string) string { return de[u] })
	var g sync.WaitGroup
	for _, u := range us[:min(len(us), copiasALaVez)] {
		g.Go(func() {
			c, fin := context.WithTimeout(ctx, 12*time.Second)
			defer fin()
			if err := l.copiarDe(c, u, soy); err != nil && ctx.Err() == nil {
				l.reg.Debug("no puedo copiar los equipos que contestan", "de", u, "error", err)
			}
		})
	}
	g.Wait()
}

func (l *Lista) copiarDe(ctx context.Context, u, soy string) error {
	var r Respuesta
	ruta := "/v1/contestadores"
	if soy != "" {
		ruta += "?soy=" + url.QueryEscape(soy)
	}
	con, dir := enlace.VerDireccion(ctx, u)
	_, err := enlace.Pedir(con, l.c.HTTP, http.MethodGet, u+ruta, nil, &r, MaxRespuesta)
	servidor := enlace.Servidor(u, dir())
	l.mu.Lock()
	x := l.dichas[u]
	if err == nil {
		l.vivas[u] = viva{servidor, l.c.Ahora()}
		if x != nil {
			x.fallos, x.servidor = 0, servidor
		}
	} else {
		delete(l.vivas, u)
		if x != nil {
			if x.fallos++; x.fallos >= fallosDicha {
				delete(l.dichas, u)
			}
		}
	}
	l.mu.Unlock()
	if err != nil {
		return err
	}
	origen := origenDePuerta + servidor
	if len(r.Puertas) > 0 { // una al azar en cada vuelta: con el tiempo, todas
		l.Presentada(r.Puertas[rand.IntN(len(r.Puertas))], origen)
	}
	malos := 0
	for _, v := range r.Contestadores[:min(len(r.Contestadores), maxPorPuerta)] {
		if v.Sobre == nil {
			continue
		}
		_, err := l.Poner(ctx, *v.Sobre, origen)
		var e *Error
		if errors.As(err, &e) && e.Estado != http.StatusTooManyRequests && e.Codigo != "viejo" && e.Codigo != "caducado" {
			if malos++; malos >= malosPorCopia {
				return err // enseña anuncios que no valen
			}
		}
	}
	return ctx.Err()
}

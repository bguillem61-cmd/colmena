package ensenar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Buscador encuentra por dónde se entra en una carrera. Que alguien enseñe una mesa no la hace de fiar: el proceso que enseña comprueba después
// las firmas y la cadena de pasos, y solo se baja el modelo que ya conoce este programa.
type Buscador struct {
	Fijas    []string                                              // las que dice la persona: si hay, solo esas
	DeRed    []string                                              // «mesas» de red.json
	Puertas  func() []string                                       // a las que se pregunta por más; nil = no se pregunta
	Registro func(context.Context) ([]cadena.AnuncioPuerta, error) // las apuntadas en el contrato; nil = no se mira
	Local    bool                                                  // pruebas en una sola máquina: valen las direcciones de aquí
	Conocido func(sha string) (tipos.Manifiesto, bool)             // los modelos que trae este programa, por el sha256 de su manifiesto
	Modelos  []tipos.Manifiesto                                    // los mismos
	Todas    bool                                                  // vale una carrera de cualquier modelo: quien lleva una mesa no lo usa
	Paga     func(Mesa) string                                     // por qué no se cobraría por enseñar en esa carrera; vacío = se paga. nil = no se sabe
	SoloPaga bool                                                  // las que no se pagan, como si no estuvieran

	http     *http.Client
	unaVez   sync.Once
	registro struct {
		mu     sync.Mutex
		cuando time.Time
		l      []string
	}
}

// Mesa que ha contestado.
type Mesa struct {
	URL        string
	Carrera    string
	Nombre     string
	Manifiesto string // sha256
	Formato    string // q4 o fp8
	Receta     string // sha256 de sus ajustes, sin lo que cambia de una semana a otra
	ParteDe    string // sha256 de lo ya aprendido de lo que partió; vacío, de cero
	SigueA     string // la carrera a la que sigue, si no parte de lo que usa la red
	Huella     string // la de los números con los que empezó
	Primera    string // la cuenta que la abrió
	Desde      int64  // cuándo la abrió, en milésimas, según ella
	Paso       int
	Fin        bool
	Equipos    int
	NoPaga     string // por qué no se cobraría en ella; vacío = se paga, o no se sabe
	orden      int    // de dónde se conoce: 0 lo dice la persona, 1 red.json, 2 una puerta, 3 el Registro
}

// ErrNinguna: nadie contesta, o no hay ninguna carrera en marcha.
var ErrNinguna = errors.New("ahora no encuentro ninguna carrera en marcha")

const (
	maxMesas     = 200 // a cuántas se pregunta en cada búsqueda
	bastanMesas  = 12  // de una carrera; el equipo encuentra solo las demás
	esperaMesa   = 6 * time.Second
	cadaRegistro = 10 * time.Minute
)

// Buscar devuelve las mesas que contestan de la carrera que conviene, y el modelo que se enseña en ella.
func (b *Buscador) Buscar(ctx context.Context) ([]Mesa, tipos.Manifiesto, error) {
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
			if _, _, err := b.elegir(ctx, hay); err == nil {
				break
			}
		}
	}
	if ctx.Err() != nil {
		return nil, tipos.Manifiesto{}, ctx.Err()
	}
	l, man, err := b.elegir(ctx, hay)
	if errors.Is(err, ErrNinguna) && len(hay) == 0 && len(fallos) > 0 { // no es que no haya: no contestan
		if len(b.Fijas) > 0 {
			return nil, man, &Averia{Texto: "La mesa que has dicho no contesta. Lo vuelvo a intentar.", Causa: fallos[0]}
		}
		return nil, man, &Averia{Texto: "Las mesas que conozco no contestan ahora mismo. Lo vuelvo a intentar.", Causa: fallos[0]}
	}
	return l, man, err
}

// Conocidas son todas las direcciones de mesas de las que se sabe algo, estén o no en marcha.
func (b *Buscador) Conocidas(ctx context.Context) []string {
	l := slices.Concat(b.Fijas, b.DeRed, b.dePuertas(ctx), b.delRegistro(ctx))
	slices.Sort(l)
	l = slices.Compact(l)
	return l[:min(len(l), maxMesas)]
}

// elegir se queda con una carrera abierta, en marcha y del modelo que conoce este programa. Si hay varias, una que se pague, la de más confianza y,
// después, la que tiene más equipos: lo que se hace en una carrera sin nadie más no lo comprueba nadie.
func (b *Buscador) elegir(ctx context.Context, hay []Mesa) ([]Mesa, tipos.Manifiesto, error) {
	por := map[string][]Mesa{}
	otroModelo, otroFormato := false, false
	mans := map[string]tipos.Manifiesto{}
	for _, m := range hay {
		if m.Fin {
			continue
		}
		if b.Paga != nil {
			if m.NoPaga = b.Paga(m); m.NoPaga != "" && b.SoloPaga {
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
			por[m.Carrera] = append(por[m.Carrera], m)
		}
	}
	var mejor []Mesa
	for _, c := range slices.Sorted(maps.Keys(por)) {
		l := por[c]
		slices.SortFunc(l, func(a, b Mesa) int {
			return cmp.Or(cmp.Compare(a.orden, b.orden), cmp.Compare(b.Paso, a.Paso), cmp.Compare(a.URL, b.URL))
		})
		if mejor == nil || b.antes(l, mejor) {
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
	}
	return nil, tipos.Manifiesto{}, ErrNinguna
}

// antes dice si conviene más la primera de dos carreras.
func (b *Buscador) antes(l, m []Mesa) bool {
	if b.Paga != nil && l[0].NoPaga == "" && m[0].NoPaga == "" { // de cada semana se paga una: todos tienen que ir a la misma, y esto lo ven todos igual
		return l[0].abiertaAntes(m[0])
	}
	return cmp.Or(cmp.Compare(min(1, len(l[0].NoPaga)), min(1, len(m[0].NoPaga))), cmp.Compare(l[0].orden, m[0].orden), cmp.Compare(m[0].Equipos, l[0].Equipos),
		cmp.Compare(len(m), len(l)), cmp.Compare(m[0].Paso, l[0].Paso)) < 0
}

// abiertaAntes ordena las carreras por cuándo se abrieron. Eso no cambia mientras duran.
func (m Mesa) abiertaAntes(otra Mesa) bool {
	return cmp.Or(cmp.Compare(m.Desde, otra.Desde), cmp.Compare(m.Carrera, otra.Carrera)) < 0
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
	urls = slices.Clone(urls)
	for i := range urls {
		urls[i] = strings.TrimRight(strings.TrimSpace(urls[i]), "/")
	}
	urls = slices.Compact(urls)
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

// mirar qué carrera enseña una mesa y cómo va.
func (b *Buscador) mirar(ctx context.Context, u string) (Mesa, error) {
	m := Mesa{URL: u}
	x, err := b.traer(ctx, u+"/config", 8<<20)
	if err != nil {
		return m, err
	}
	if err := m.leer(x); err != nil {
		return m, err
	}
	if x, err = b.traer(ctx, u+"/estado?c="+m.Carrera, 16<<20); err != nil {
		return m, err
	}
	var e struct {
		Paso    int                        `json:"paso"`
		Fin     bool                       `json:"fin"`
		Equipos map[string]json.RawMessage `json:"equipos"`
	}
	if err := json.Unmarshal(x, &e); err != nil {
		return m, errors.New("no se entiende cómo va")
	}
	m.Paso, m.Fin, m.Equipos = e.Paso, e.Fin, len(e.Equipos)
	return m, nil
}

// leer los ajustes de una carrera. Su identificador sale de ellos: una mesa no puede enseñar otros con el mismo.
func (m *Mesa) leer(x []byte) error {
	var c struct {
		ID     string `json:"id"`
		Relevo struct {
			Primera string `json:"primera"`
			Desde   int64  `json:"desde"`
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
	m.SigueA, m.Huella = conf.SigueA, conf.Huella
	m.Primera, m.Desde = strings.ToLower(c.Relevo.Primera), c.Relevo.Desde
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
func (b *Buscador) dePuertas(ctx context.Context) (l []string) {
	if b.Puertas == nil {
		return nil
	}
	ps := b.Puertas()
	h := enlace.NuevoHTTP(b.Local)
	defer h.CloseIdleConnections()
	ctx, fin := context.WithTimeout(ctx, 10*time.Second)
	defer fin()
	var mu sync.Mutex
	var g sync.WaitGroup
	for _, p := range ps[:min(len(ps), 6)] {
		g.Go(func() {
			var r struct {
				Mesas []string `json:"mesas"`
			}
			if _, err := enlace.Pedir(ctx, h, http.MethodGet, strings.TrimRight(p, "/")+"/v1/mesas", nil, &r, 1<<20); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			l = append(l, r.Mesas[:min(len(r.Mesas), 50)]...) // ninguna puerta puede llenar la lista ella sola
		})
	}
	g.Wait()
	slices.Sort(l)
	return slices.Compact(l)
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

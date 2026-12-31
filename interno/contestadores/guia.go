package contestadores

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/cerrojo"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// ConfigGuia de quien pregunta. Solo Red es obligatoria.
type ConfigGuia struct {
	Red        perfil.Red
	Datos      string // carpeta donde recuerda las puertas que le han servido y a quién ha elegido; vacío = solo en memoria
	HTTP       *http.Client
	Anunciadas func(context.Context) ([]string, error) // puertas del contrato Registro; nil = no se mira
	Registro   *slog.Logger
	Ahora      func() time.Time
	Max        int // equipos que recuerda; 0 = maxEquipos
}

// De dónde se conoce una puerta. Se prueban por este orden.
const (
	sirvio   = iota // por ella ha llegado ya alguna respuesta
	deRed           // de red.json
	aMano           // la ha apuntado la persona
	enCadena        // del contrato Registro
	dicha           // la nombra otra puerta
	deEquipo        // solo la nombra un equipo que contesta: no se entra por ella si hay otras (ParaEntrar)
)

// Caben es cuántos se enseñan de una vez, además de los de red.json.
const Caben = 30

const (
	preguntadas   = 10 // puertas a las que se pregunta a la vez
	deRedALaVez   = 6  // de esas, cuántas pueden ser de red.json si se conocen otras
	bastantes     = 3  // con las que contesten estas, de servidores distintos, no se buscan más
	rondas        = 5
	maxConocidas  = 1000
	maxGuardadas  = 40
	maxDichas     = 100 // las que se creen a una sola puerta, y otras tantas a los equipos que enseña
	maxEquipos    = 4 * 512
	paraUna       = 12 // puertas por las que se busca a un equipo
	frescura      = 3 * time.Minute
	esperaMirar   = 3 * time.Second  // a que una puerta empiece a contestar
	esperaLista   = 10 * time.Second // a que acabe de llegar lo que dice, si va llegando deprisa: con una conexión lenta, una lista larga tarda
	bajaDeprisa   = 16 << 10         // bytes por segundo
	esperaCadena  = 5 * time.Second
	graciaMirar   = 300 * time.Millisecond
	cadaAnunciada = time.Hour
)

type puertaVista struct {
	clase    int
	servidor string // en cuál está: varias del mismo cuentan como una sola
	sirvio   int64  // ms de la última respuesta que llegó por ella
	visto    time.Time
	fallos   int
}

type presencia struct {
	en     bool
	espera int
	cuando time.Time
}

type equipo struct {
	a     *Anuncio             // nil = solo se conoce por red.json
	de    string               // de los servidores que lo enseñan, el que menos ha traído: ocupa sitio a su cuenta. Vacío: no se olvida
	desde map[string]int64     // por servidor
	en    map[string]presencia // por puerta
}

// Elegido es quien la persona ha aceptado que lea sus preguntas. Se guarda con las palabras que aceptó: si cambian, se vuelve a preguntar.
type Elegido struct {
	ID       string `json:"id"`
	Nombre   string `json:"nombre"`
	Contacto string `json:"contacto"`
	Pais     string `json:"pais"`
	Ms       int64  `json:"ms"`
}

// Responsable responde de uno o varios equipos que contestan.
type Responsable struct {
	ID       string `json:"id"` // el nombre, si viene en red.json; si no, la dirección que lo identifica y su país
	Nombre   string `json:"nombre"`
	Contacto string `json:"contacto"`
	Pais     string `json:"pais"`
	DeRed    bool   `json:"de_red"`    // viene escrito en red.json
	Desde    int64  `json:"desde_ms"`  // desde cuándo lo conocen la mayoría de las puertas; 0 = no se sabe
	EnLinea  bool   `json:"en_linea"`  // alguna puerta dice que ahora espera preguntas
	Espera   int    `json:"espera_s"`  // aproximada
	Parecido bool   `json:"parecido"`  // hay otro con un nombre que se confunde con el suyo, y no se sabe cuál es el bueno
	Elegido  bool   `json:"elegido"`   // es el que ha elegido la persona
	Equipos  int    `json:"n_equipos"` // cuántos ordenadores tiene

	quien   string // la dirección que lo identifica; vacía si es de red.json
	de      string // el servidor por el que se cuenta
	equipos []perfil.Contestador
}

// Codigo es el principio y el final de su dirección: lo único suyo que no se puede copiar. Son veinte cifras: con diez, una tarjeta gráfica
// encuentra otra dirección con las mismas en media hora. Vacío si viene en red.json.
func (r Responsable) Codigo() string {
	if len(r.quien) < 42 {
		return ""
	}
	return r.quien[:12] + "…" + r.quien[32:]
}

// EsCodigo dice si s es su código, tal como se enseña, o su dirección entera. Con la misma puede haber equipos en varios países: entonces se
// distinguen añadiendo el suyo, como en 0x5a8e24c1b2…93d17da0e5-FR.
func (r Responsable) EsCodigo(s string) bool {
	s = strings.ReplaceAll(s, "...", "…")
	if n := len(s) - 3; n > 0 && strings.EqualFold(s[n:], "-"+r.Pais) {
		s = s[:n]
	}
	return r.quien != "" && (strings.EqualFold(s, r.Codigo()) || strings.EqualFold(s, r.quien))
}

// Guia es lo que sabe quien pregunta: por qué puertas se entra y quién contesta. Empieza con lo de red.json y desde ahí sigue sola: las
// puertas que ya le han servido, las que apunta la persona, las del contrato Registro y las que nombran otras puertas y los propios equipos.
// Nada de eso hace falta que sea de fiar: las preguntas van cerradas para un equipo cuya firma se comprueba aquí.
type Guia struct {
	c   ConfigGuia
	reg *slog.Logger

	una     sync.Mutex // una sola vuelta a la vez
	fichero sync.Mutex // se toma antes que mu

	mu         sync.Mutex
	puertas    map[string]*puertaVista
	equipos    map[string]*equipo
	trae       map[string]int       // cuántos equipos ocupan sitio por cuenta de cada servidor
	leidos     map[string][2]string // huellas de los nombres
	elegido    *Elegido
	mirada     time.Time
	anunciadas time.Time
}

func NuevaGuia(c ConfigGuia) *Guia {
	g := &Guia{c: c, reg: c.Registro, puertas: map[string]*puertaVista{}, equipos: map[string]*equipo{}, trae: map[string]int{}, leidos: map[string][2]string{}}
	if g.reg == nil {
		g.reg = slog.New(slog.DiscardHandler)
	}
	if g.c.HTTP == nil {
		g.c.HTTP = enlace.NuevoHTTP(g.local())
	}
	if g.c.Ahora == nil {
		g.c.Ahora = time.Now
	}
	if g.c.Max == 0 {
		g.c.Max = maxEquipos
	}
	for _, u := range c.Red.Puertas {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
			g.puertas[u] = &puertaVista{clase: deRed, servidor: enlace.Servidor(u, netip.Addr{})}
		}
	}
	for _, x := range c.Red.Contestadores {
		g.equipos[strings.ToLower(x.Nodo)] = &equipo{desde: map[string]int64{}, en: map[string]presencia{}}
	}
	g.conElDisco(false, func() error { g.recuperar(); return nil })
	g.aMano()
	return g
}

func (g *Guia) local() bool { return g.c.Red.Perfil.Nombre == "local" }

// Busca dice si, además de las puertas que ya conoce, puede encontrar otras en la cadena.
func (g *Guia) Busca() bool { return g.c.Anunciadas != nil }

// HTTP con el que se habla con las puertas.
func (g *Guia) HTTP() *http.Client { return g.c.HTTP }

// ConHTTP cambia el cliente HTTP. Solo antes de empezar a usarla.
func (g *Guia) ConHTTP(h *http.Client) { g.c.HTTP = h }

func (g *Guia) aMano() {
	if g.c.Datos == "" {
		return
	}
	l, err := enlace.LeerPuertas(g.c.Datos)
	if err != nil {
		g.reg.Warn("no puedo leer las puertas apuntadas a mano", "error", err)
	}
	g.conocer(aMano, l)
}

func (g *Guia) conocer(clase int, l []string) (nuevas int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cuantas := map[string]int{}
	for _, v := range g.puertas {
		cuantas[v.servidor]++
	}
	for _, u := range l {
		u, err := enlace.LimpiarPuerta(u, g.local())
		if err != nil {
			continue
		}
		if v := g.puertas[u]; v != nil {
			v.clase = min(v.clase, clase)
			continue
		}
		s := enlace.Servidor(u, netip.Addr{})
		if clase >= enCadena && cuantas[s] >= porServidor {
			continue
		}
		if len(g.puertas) < maxConocidas || g.olvidarUna(clase) {
			g.puertas[u] = &puertaVista{clase: clase, servidor: s}
			cuantas[s]++
			nuevas++
		}
	}
	return nuevas
}

// olvidarUna hace sitio a otra puerta quitando una que alguien nombró y no ha contestado nunca: si la nueva también es de esas, solo si a la
// otra ya se la ha probado. Con mu tomado.
func (g *Guia) olvidarUna(clase int) bool {
	for u, v := range g.puertas {
		if v.clase >= dicha && v.visto.IsZero() && (clase < dicha || v.fallos > 0) {
			delete(g.puertas, u)
			return true
		}
	}
	return clase < enCadena
}

// Apuntar añade puertas que ha dicho la persona.
func (g *Guia) Apuntar(l []string) { g.conocer(aMano, l) }

// Puertas conocidas, por el orden en que conviene probarlas: antes las que contestan. No sale a la red.
func (g *Guia) Puertas() []string {
	g.aMano()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.enOrden()
}

func (g *Guia) enOrden() []string {
	us := make([]string, 0, len(g.puertas))
	for u := range g.puertas {
		us = append(us, u)
	}
	rand.Shuffle(len(us), func(i, j int) { us[i], us[j] = us[j], us[i] })
	slices.SortStableFunc(us, func(a, b string) int {
		x, y := g.puertas[a], g.puertas[b]
		if (x.fallos > 0) != (y.fallos > 0) {
			return x.fallos - y.fallos
		}
		return x.clase - y.clase
	})
	return us
}

// Mirar pregunta a unas cuantas puertas quién contesta y qué otras puertas conocen, y lee el contrato Registro: si todas las de red.json se
// callaran a alguien, o a las demás puertas, ahí se encuentran otras. Falla si no llega a ninguna.
func (g *Guia) Mirar(ctx context.Context) error {
	g.una.Lock()
	defer g.una.Unlock()
	c, fin := context.WithTimeout(ctx, esperaCadena)
	g.buscar(c, false)
	fin()
	return g.mirar(ctx, esperaLista)
}

// mirar es una vuelta por las puertas que se conocen. paciencia es lo que se espera a las que van contestando. Con una tomado.
func (g *Guia) mirar(ctx context.Context, paciencia time.Duration) error {
	g.aMano()
	probadas, buscado, desde := map[string]bool{}, false, g.c.Ahora()
	bien := 0
	for r := 0; r < rondas && bien < bastantes && ctx.Err() == nil; r++ {
		if r > 0 && bien == 0 && !buscado { // de las primeras no contesta ninguna: puede que las demás que se recuerdan tampoco
			buscado = true
			g.buscar(ctx, true)
		}
		toca := g.tocan(probadas)
		if len(toca) == 0 { // con pocas puertas, una sola podría estar escondiendo a alguien: se buscan más
			if !g.buscar(ctx, bien == 0) {
				break
			}
			continue
		}
		g.preguntar(ctx, toca, paciencia)
		bien = g.contestan(probadas, desde)
	}
	if bien == 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("no contesta ninguna puerta de las que conozco")
	}
	ahora := g.c.Ahora()
	g.mu.Lock()
	g.mirada = ahora
	for n, e := range g.equipos {
		if e.a != nil && !e.a.Vigente(ahora) {
			if e.a = nil; !slices.ContainsFunc(g.c.Red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, n) }) {
				g.trae[e.de]--
				delete(g.equipos, n)
			}
		}
	}
	g.mu.Unlock()
	g.guardar()
	return nil
}

// tocan son las puertas a las que se pregunta ahora, sin repetir. No todas de red.json: si se pusieran de acuerdo en callarse a alguien, basta
// con que otra lo enseñe.
func (g *Guia) tocan(probadas map[string]bool) (toca []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	us := g.enOrden()
	deRed, de := 0, map[string]int{}
	for _, tope := range []int{deRedALaVez, preguntadas} { // si no hay otras, su sitio también es de las de red.json
		for _, u := range us {
			es := g.suya(u)
			if probadas[u] || len(toca) >= preguntadas || es && deRed >= tope || de[g.puertas[u].servidor] > 0 && tope == deRedALaVez {
				continue // y de cada servidor, primero una sola
			}
			de[g.puertas[u].servidor]++
			if es {
				deRed++
			}
			toca = append(toca, u)
			probadas[u] = true
		}
	}
	return toca
}

// suya dice si una puerta es de red.json.
func (g *Guia) suya(u string) bool {
	return slices.ContainsFunc(g.c.Red.Puertas, func(x string) bool { return strings.TrimRight(strings.TrimSpace(x), "/") == u })
}

// buscar lee las puertas del contrato Registro. Dice si ha encontrado alguna que no conocía.
func (g *Guia) buscar(ctx context.Context, ya bool) bool {
	g.mu.Lock()
	cada := cadaAnunciada
	if g.local() {
		cada = 10 * time.Second
	}
	toca := g.c.Anunciadas != nil && (ya || g.c.Ahora().Sub(g.anunciadas) > cada)
	if toca {
		g.anunciadas = g.c.Ahora()
	}
	g.mu.Unlock()
	if !toca {
		return false
	}
	c, fin := context.WithTimeout(ctx, 15*time.Second)
	defer fin()
	l, err := g.c.Anunciadas(c)
	if err != nil {
		g.reg.Debug("no puedo leer las puertas anunciadas en la cadena", "error", err)
		return false
	}
	return g.conocer(enCadena, l) > 0
}

// contestan cuenta los servidores distintos, de esas puertas, que han contestado desde un momento.
func (g *Guia) contestan(probadas map[string]bool, desde time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	son := map[string]bool{}
	for u := range probadas {
		if p := g.puertas[u]; p != nil && p.fallos == 0 && !p.visto.IsZero() && !p.visto.Before(desde) {
			son[p.servidor] = true
		}
	}
	return len(son)
}

// preguntar a varias puertas a la vez. Si ya han contestado la mitad no espera a las que callan. A las que están contestando, sí: si no, quien
// tiene una conexión lenta solo oiría a las que dicen poco, y callar sería una forma de esconder a los demás.
func (g *Guia) preguntar(ctx context.Context, us []string, paciencia time.Duration) {
	ctx, fin := context.WithTimeout(ctx, max(paciencia, esperaMirar))
	defer fin()
	type res struct {
		i        int
		r        Respuesta
		servidor string
		err      error
	}
	c := make(chan res, len(us))
	ini := time.Now()
	llegado := make([]atomic.Int64, len(us)) // bytes de cada una
	for i, u := range us {
		go func() {
			x := res{i: i}
			x.r, x.servidor, x.err = g.pedir(enlace.AlLlegar(ctx, func(n int) { llegado[i].Add(int64(n)) }), u)
			c <- x
		}()
	}
	hechas, bien := map[int]bool{}, 0
	var mitad time.Time // desde cuándo ha contestado la mitad
	mira := time.NewTicker(50 * time.Millisecond)
	defer mira.Stop()
	for len(hechas) < len(us) {
		select {
		case x := <-c:
			if ctx.Err() != nil && x.err != nil {
				return
			}
			g.apuntar(us[x.i], x.r, x.servidor, x.err)
			if hechas[x.i] = true; x.err == nil {
				bien++
			}
			if mitad.IsZero() && bien > 0 && len(hechas) >= (len(us)+1)/2 {
				mitad = time.Now()
			}
		case <-mira.C:
			if len(c) > 0 {
				continue // han llegado mientras se comprobaban las firmas de otra
			}
			bajando := slices.ContainsFunc(us, func(u string) bool {
				i := slices.Index(us, u)
				n := llegado[i].Load()
				return !hechas[i] && n > 0 && float64(n) > bajaDeprisa*(time.Since(ini)-time.Second).Seconds()
			})
			if !bajando && (time.Since(ini) > esperaMirar || !mitad.IsZero() && time.Since(mitad) > graciaMirar) {
				return
			}
		}
	}
}

// pedir lo que sabe una puerta. Las que llevan un programa anterior solo hablan de los de red.json, en la página Estado.
func (g *Guia) pedir(ctx context.Context, u string) (r Respuesta, servidor string, err error) {
	ctx, dir := enlace.VerDireccion(ctx, u)
	_, err = enlace.Pedir(ctx, g.c.HTTP, http.MethodGet, u+"/v1/contestadores", nil, &r, MaxRespuesta)
	var f *enlace.Fallo
	if errors.As(err, &f) && f.Estado == http.StatusNotFound {
		_, err = enlace.Pedir(ctx, g.c.HTTP, http.MethodGet, u+"/v1/estado", nil, &r, 1<<20)
	}
	return r, enlace.Servidor(u, dir()), err
}

func (g *Guia) apuntar(u string, r Respuesta, servidor string, err error) {
	ahora := g.c.Ahora()
	g.mu.Lock()
	p := g.puertas[u]
	if p == nil {
		g.mu.Unlock()
		return
	}
	if err != nil {
		p.fallos++
		g.mu.Unlock()
		return
	}
	p.fallos, p.visto, p.servidor = 0, ahora, servidor
	g.mu.Unlock()
	dichas := enlace.Variadas(r.Puertas[:min(len(r.Puertas), 10*maxDichas)], nil)
	dichas = dichas[:min(len(dichas), maxDichas)]
	var deEquipos []string
	for _, v := range r.Contestadores[:min(len(r.Contestadores), maxPorPuerta)] {
		n := strings.ToLower(v.Nodo)
		if v.Sobre != nil {
			a, err := g.creer(*v.Sobre, servidor, ahora)
			if err != nil {
				continue
			}
			n = a.Nodo
			deEquipos = append(deEquipos, a.Puertas...)
		}
		g.mu.Lock()
		if e := g.equipos[n]; e != nil {
			w := presencia{en: v.EnLinea, cuando: ahora}
			if v.Espera != nil {
				w.espera = min(max(*v.Espera, 0), 3600)
			}
			e.en[u] = w
			if v.Desde > 0 && v.Desde <= ahora.UnixMilli() {
				e.desde[servidor] = v.Desde
			}
		}
		g.mu.Unlock()
	}
	g.conocer(dicha, dichas)
	g.conocer(deEquipo, deEquipos[:min(len(deEquipos), maxDichas)])
}

// creer comprueba un anuncio que enseña un servidor y, si es el más nuevo de ese equipo, lo apunta.
func (g *Guia) creer(s tipos.Sobre, u string, ahora time.Time) (Anuncio, error) {
	g.mu.Lock()
	for _, e := range g.equipos {
		if e.a != nil && e.a.Sobre == s && e.a.Vigente(ahora) {
			defer g.mu.Unlock()
			if e.de != "" && g.trae[u]+1 < g.trae[e.de] {
				g.contar(e, u)
			}
			return *e.a, nil
		}
	}
	g.mu.Unlock()
	a, err := Revisar(g.c.Red, s, ahora)
	if err != nil {
		return a, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.equipos[a.Nodo]
	if e == nil {
		if len(g.equipos) >= g.c.Max && !g.hacerSitio(u) {
			return a, errors.New("ya conozco demasiados equipos")
		}
		e = &equipo{de: u, desde: map[string]int64{}, en: map[string]presencia{}}
		g.equipos[a.Nodo] = e
		g.trae[u]++
	}
	if e.a == nil || e.a.Ms < a.Ms {
		e.a = &a
	}
	return *e.a, nil
}

// contar pasa un equipo a la cuenta de otro servidor. Con mu tomado.
func (g *Guia) contar(e *equipo, u string) {
	g.trae[e.de]--
	e.de = u
	g.trae[u]++
}

// hacerSitio olvida un equipo del servidor que más ha traído, si no es el que ahora trae otro: el que enseñe miles de falsos solo se quita el
// sitio a sí mismo. Sale antes el que menos puertas enseñan. Con mu tomado.
func (g *Guia) hacerSitio(u string) bool {
	peor := ""
	for x, n := range g.trae {
		if x != "" && (peor == "" || n > g.trae[peor]) {
			peor = x
		}
	}
	if peor == "" || g.trae[peor] <= g.trae[u]+1 {
		return false
	}
	sale := ""
	for n, e := range g.equipos {
		if e.de == peor && (sale == "" || len(e.en) < len(g.equipos[sale].en)) {
			sale = n
		}
	}
	g.trae[peor]--
	delete(g.equipos, sale)
	return true
}

// AlDia mira otra vez si lo que se sabe es viejo. Un fallo no importa si ya se sabía algo.
func (g *Guia) AlDia(ctx context.Context) error {
	cada := frescura / 3
	if g.local() {
		cada = 3 * time.Second
	}
	vieja := func() (si, nunca bool) {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.c.Ahora().Sub(g.mirada) > cada, g.mirada.IsZero()
	}
	if si, _ := vieja(); !si {
		return nil
	}
	g.una.Lock()
	defer g.una.Unlock()
	si, nunca := vieja()
	if !si { // lo ha mirado otro mientras se esperaba
		return nil
	}
	paciencia := esperaMirar // hay una persona esperando y ya se sabe algo
	if nunca {
		paciencia = esperaLista
	}
	err := g.mirar(ctx, paciencia)
	if err == nil { // la cadena puede tardar, y hay una persona esperando: lo que diga vale para la próxima vez
		go func() {
			c, fin := context.WithTimeout(context.WithoutCancel(ctx), 3*esperaCadena)
			defer fin()
			g.buscar(c, false)
		}()
	}
	if nunca {
		return err
	}
	return ctx.Err()
}

// --- Quién contesta ---

// Responsables conocidos: primero los de red.json; después, los que están conectados y los que se conocen desde hace más tiempo.
func (g *Guia) Responsables() []Responsable {
	ahora := g.c.Ahora()
	g.mu.Lock()
	defer g.mu.Unlock()
	por := map[string]*Responsable{}
	var orden []string
	han := map[string]bool{} // servidores que han dicho a quién conocen
	for _, p := range g.puertas {
		if !p.visto.IsZero() {
			han[p.servidor] = true
		}
	}
	sumar := func(id string, r Responsable, c perfil.Contestador, e *equipo) {
		x := por[id]
		if x == nil {
			x = &r
			x.ID = id
			por[id] = x
			orden = append(orden, id)
		}
		c.Nodo = strings.ToLower(c.Nodo)
		x.equipos = append(x.equipos, c)
		x.Equipos++
		if en, espera := e.presente(ahora); en {
			if !x.EnLinea || espera < x.Espera {
				x.Espera = espera
			}
			x.EnLinea = true
		}
		if d := e.conocido(len(han)); d > 0 && (x.Desde == 0 || d < x.Desde) {
			x.Desde = d
		}
	}
	fijos := map[string]bool{}
	for _, c := range g.c.Red.Contestadores {
		n := strings.ToLower(c.Nodo)
		fijos[n] = true
		sumar(c.Responsable, Responsable{Nombre: c.Responsable, Contacto: c.Contacto, Pais: c.Pais, DeRed: true}, c, g.equipos[n])
	}
	var ns []string
	for n, e := range g.equipos {
		if !fijos[n] && e.a != nil && e.a.Vigente(ahora) {
			ns = append(ns, n)
		}
	}
	slices.SortFunc(ns, func(a, b string) int { // el anuncio más nuevo de cada uno dice cómo se llama
		if x, y := g.equipos[a].a.Ms, g.equipos[b].a.Ms; x != y {
			return int(max(min(y-x, 1), -1))
		}
		return strings.Compare(a, b)
	})
	for _, n := range ns {
		a := g.equipos[n].a
		id := a.Quien() + "-" + a.Pais
		if x := por[id]; x != nil && (x.Nombre != a.Responsable || x.Contacto != a.Contacto) {
			continue // la misma cuenta se presenta de dos maneras: solo cuenta la última
		}
		sumar(id, Responsable{Nombre: a.Responsable, Contacto: a.Contacto, Pais: a.Pais, quien: a.Quien(), de: g.equipos[n].de}, a.Contestador, g.equipos[n])
	}
	r := make([]Responsable, 0, len(orden))
	for _, id := range orden {
		x := *por[id]
		x.Elegido = g.elegido.es(x)
		r = append(r, x)
	}
	slices.SortStableFunc(r, func(a, b Responsable) int {
		return primero(a.DeRed, b.DeRed, primero(a.EnLinea, b.EnLinea, primero(a.Desde != 0, b.Desde != 0, int(max(min(a.Desde-b.Desde, 1), -1)))))
	})
	// Si dos nombres se confunden se marcan los dos: desde aquí no se sabe cuál es el bueno, y lo que digan las puertas no lo demuestra. Menos el que
	// viene en red.json y el que ya eligió la persona, que sí se sabe quiénes son.
	llevan := map[string]map[string]bool{}
	for _, x := range r {
		for _, h := range g.huellas(x.Nombre) {
			if llevan[h] == nil {
				llevan[h] = map[string]bool{}
			}
			llevan[h][x.quien] = true // los de red.json no se confunden entre ellos: los distingue quien escribió la lista
		}
	}
	confunde := func(x Responsable) bool {
		h := g.huellas(x.Nombre)
		return !x.DeRed && !x.Elegido && (len(llevan[h[0]]) > 1 || len(llevan[h[1]]) > 1)
	}
	// Si no caben todos los conectados, salen por turnos de los servidores que los enseñan: uno solo no llena lo primero que se ve.
	vez, van, cuantos := map[string]int{}, map[string]int{}, 0
	for i, x := range r {
		r[i].Parecido = confunde(x)
		if !x.DeRed && x.EnLinea {
			vez[x.ID] = van[x.de]
			van[x.de]++
			cuantos++
		}
	}
	if cuantos > Caben {
		slices.SortStableFunc(r, func(a, b Responsable) int {
			return primero(a.DeRed, b.DeRed, primero(a.EnLinea, b.EnLinea, vez[a.ID]-vez[b.ID]))
		})
	}
	return r
}

// huellas de un nombre, sin repetir la cuenta. Con mu tomado.
func (g *Guia) huellas(nombre string) [2]string {
	h, ya := g.leidos[nombre]
	if !ya {
		if h = Huellas(nombre); len(g.leidos) > 2*maxEquipos {
			clear(g.leidos)
		}
		g.leidos[nombre] = h
	}
	return h
}

func primero(a, b bool, si int) int {
	switch {
	case a == b:
		return si
	case a:
		return -1
	}
	return 1
}

func (e *Elegido) es(r Responsable) bool {
	return e != nil && e.ID == r.ID && e.Nombre == r.Nombre && e.Contacto == r.Contacto
}

func (e *equipo) presente(ahora time.Time) (en bool, espera int) {
	if e == nil {
		return false, 0
	}
	for _, p := range e.en {
		if p.en && ahora.Sub(p.cuando) < frescura && (!en || p.espera < espera) {
			en, espera = true, p.espera
		}
	}
	return en, espera
}

// conocido es desde cuándo lo conocen, como poco, más de la mitad de los n servidores que han contestado, y nunca menos de dos: cada uno lo dice
// sin firmarlo, y a uno solo que mienta no se le hace caso. 0 = no se sabe.
func (e *equipo) conocido(n int) int64 {
	if e == nil {
		return 0
	}
	l := slices.Sorted(maps.Values(e.desde))
	if i := max(n/2, 1); i < len(l) {
		return l[i]
	}
	return 0
}

// Vista de la guía para otros programas y para la página: quién hay, por dónde se entra y con qué clave se cierra una pregunta para cada
// equipo. Todo lo de aquí está ya comprobado.
type VistaGuia struct {
	Responsables []VistaResponsable `json:"responsables"`
	Elegido      *Elegido           `json:"elegido"` // lo que aceptó la persona, aunque ahora no se sepa nada de él; null = no ha elegido
	Puertas      []string           `json:"puertas"`
}

type VistaResponsable struct {
	Responsable
	Codigo string        `json:"codigo"`
	Son    []VistaEquipo `json:"equipos"`
}

type VistaEquipo struct {
	Nodo    string   `json:"nodo"`
	ClaveX  string   `json:"clave_x"`
	Puertas []string `json:"puertas"` // por dónde buscarlo
	// Por dónde preguntarle (ParaEntrar): las que no son suyas y las que sí.
	Entradas []string     `json:"entradas"`
	Suyas    []string     `json:"suyas"`
	Sobre    *tipos.Sobre `json:"sobre,omitempty"` // su anuncio, para la puerta que no lo conozca
}

func (g *Guia) Vista() VistaGuia {
	v := VistaGuia{Responsables: []VistaResponsable{}, Elegido: g.HaElegido(), Puertas: g.Puertas()}
	for _, r := range g.Responsables() {
		x := VistaResponsable{Responsable: r, Codigo: r.Codigo()}
		for _, c := range g.Suyos(r) {
			e := VistaEquipo{Nodo: c.Nodo, ClaveX: c.ClaveX, Puertas: g.PuertasDe(c.Nodo)}
			e.Entradas, e.Suyas = g.ParaEntrar(c.Nodo)
			if s, hay := g.Anuncio(c.Nodo); hay {
				e.Sobre = &s
			}
			x.Son = append(x.Son, e)
		}
		v.Responsables = append(v.Responsables, x)
	}
	return v
}

// Elegido por la persona, si se sabe algo de él; ok es falso si no ha elegido o si a quien eligió ya no se le conoce con ese nombre.
func (g *Guia) Elegido() (r Responsable, ok bool) {
	for _, x := range g.Responsables() {
		if x.Elegido {
			return x, true
		}
	}
	return r, false
}

// HaElegido dice a quién eligió la persona, aunque ahora no se sepa nada de él. nil = a nadie. Lo mira en el disco: puede haberlo cambiado en
// otro programa abierto con la misma carpeta, y manda lo último que dijo.
func (g *Guia) HaElegido() *Elegido {
	g.conElDisco(false, g.releer)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.elegido
}

// Elegir guarda a quién acepta la persona que se envíen sus preguntas. Con el texto vacío, a nadie: vuelve a valer el primero de red.json.
// Nadie más cambia esto.
func (g *Guia) Elegir(id string) (r Responsable, err error) {
	var e *Elegido
	if id != "" {
		var ok bool
		if r, ok = g.Buscar(id); !ok {
			return r, errors.New("no conozco a ese responsable: puede que haya dejado de contestar")
		}
		e = &Elegido{ID: r.ID, Nombre: r.Nombre, Contacto: r.Contacto, Pais: r.Pais, Ms: g.c.Ahora().UnixMilli()}
		r.Elegido = true
	}
	return r, g.conElDisco(true, func() error {
		g.elige(e)
		return g.escribir()
	})
}

// elige apunta a quién ha elegido la persona. A sus equipos no se les olvida por falta de sitio.
func (g *Guia) elige(e *Elegido) {
	g.mu.Lock()
	g.elegido = e
	g.mu.Unlock()
	r, _ := g.Elegido()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, c := range r.equipos {
		if x := g.equipos[c.Nodo]; x != nil {
			g.contar(x, "")
		}
	}
}

// Buscar da un responsable por su identificador.
func (g *Guia) Buscar(id string) (r Responsable, ok bool) {
	for _, x := range g.Responsables() {
		if x.ID == id {
			return x, true
		}
	}
	return r, false
}

// Suyos son los equipos de un responsable, antes los que tienen menos cola.
func (g *Guia) Suyos(r Responsable) []perfil.Contestador {
	l := slices.Clone(r.equipos)
	rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
	ahora := g.c.Ahora()
	g.mu.Lock()
	defer g.mu.Unlock()
	peso := func(c perfil.Contestador) int {
		if en, espera := g.equipos[c.Nodo].presente(ahora); en {
			return espera
		}
		return 1 << 30
	}
	slices.SortStableFunc(l, func(a, b perfil.Contestador) int { return peso(a) - peso(b) })
	return l
}

// Anuncio firmado de un equipo, si se tiene y sigue valiendo. Con él, una puerta que aún no lo conoce le puede llevar preguntas.
func (g *Guia) Anuncio(nodo string) (tipos.Sobre, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.equipos[strings.ToLower(nodo)]; e != nil && e.a != nil && e.a.Vigente(g.c.Ahora()) {
		return e.a.Sobre, true
	}
	return tipos.Sobre{}, false
}

// Contesta dice si un equipo es de red.json o tiene un anuncio vigente.
func (g *Guia) Contesta(nodo string) bool {
	nodo = strings.ToLower(nodo)
	if slices.ContainsFunc(g.c.Red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, nodo) }) {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.equipos[nodo]
	return e != nil && e.a != nil && e.a.Vigente(g.c.Ahora())
}

// ParaEntrar da por qué puertas mandarle una pregunta a un equipo, por orden. La elige quien pregunta, no quien contesta: si él no espera en ella, se la lleva cerrada a una en la que sí. ajenas no son de quien
// contesta. suyas son las que dice que lleva él: por esas sabría, además de qué se pregunta, desde dónde.
//
//   - La primera vez sale al azar, una de cada servidor. Después se sigue por la misma mientras conteste: con una distinta cada vez, tarde o temprano tocaría una que él lleve sin decirlo.
//   - No cuenta en cuáles dice que espera. Si se evitaran, le bastaría con decirlas todas menos la suya para que todo el mundo entrara por ella.
//   - Las que solo nombra un equipo que contesta no se usan: podría nombrar doce suyas.
func (g *Guia) ParaEntrar(nodo string) (ajenas, suyas []string) {
	ahora := g.c.Ahora()
	g.mu.Lock()
	defer g.mu.Unlock()
	de := map[string]bool{}
	e := g.equipos[strings.ToLower(nodo)]
	if e != nil && e.a != nil && e.a.Vigente(ahora) {
		for _, u := range e.a.Suyas {
			de[enlace.Servidor(u, netip.Addr{})] = true
		}
	}
	servidor := func(u string) string {
		if p := g.puertas[u]; p != nil && p.servidor != "" {
			return p.servidor
		}
		return enlace.Servidor(u, netip.Addr{})
	}
	for _, u := range enlace.Variadas(g.enOrden(), servidor) {
		switch {
		case de[servidor(u)] || de[enlace.Servidor(u, netip.Addr{})]:
			suyas = append(suyas, u)
		case g.puertas[u].clase != deEquipo:
			ajenas = append(ajenas, u)
		case e != nil && e.a != nil && contiene(e.a.Puertas, u): // solo lo dice él: a falta de otras, como si fuera suya
			suyas = append(suyas, u)
		}
	}
	slices.SortStableFunc(ajenas, func(a, b string) int {
		x, y := g.puertas[a], g.puertas[b]
		return cmp.Or(min(x.fallos, 1)-min(y.fallos, 1), cmp.Compare(y.sirvio, x.sirvio))
	})
	return ajenas[:min(len(ajenas), paraUna)], suyas[:min(len(suyas), MaxSuyas)]
}

// PuertasDe dice por dónde buscar a un equipo. Manda lo que dice él con su firma. Si no dice nada, o ninguna de esas contesta, las que cuentan
// que está conectado y, si es de red.json, las suyas; y si tampoco, las que se conozcan.
func (g *Guia) PuertasDe(nodo string) []string {
	ahora := g.c.Ahora()
	nodo = strings.ToLower(nodo)
	g.mu.Lock()
	defer g.mu.Unlock()
	var l []string
	poner := func(u string) {
		if !contiene(l, u) && len(l) < paraUna {
			l = append(l, u)
		}
	}
	e, vale := g.equipos[nodo], false
	if e != nil && e.a != nil && e.a.Vigente(ahora) {
		for _, u := range e.a.Puertas {
			poner(u)
			vale = vale || g.puertas[u] == nil || g.puertas[u].fallos == 0
		}
	}
	if e != nil && !vale {
		for _, u := range g.enOrden() {
			if p := e.en[u]; p.en && ahora.Sub(p.cuando) < frescura {
				poner(u)
			}
		}
		if slices.ContainsFunc(g.c.Red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, nodo) }) {
			for _, u := range g.c.Red.Puertas {
				if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
					poner(u)
				}
			}
		}
	}
	if len(l) == 0 {
		for _, u := range g.enOrden() {
			poner(u)
		}
	}
	return l
}

// Sirvieron apunta por qué puertas ha llegado una respuesta: son las primeras que se probarán otro día.
func (g *Guia) Sirvieron(us []string) {
	if len(us) == 0 {
		return
	}
	g.conocer(sirvio, us)
	g.mu.Lock()
	for _, u := range us {
		if p := g.puertas[u]; p != nil {
			p.sirvio, p.visto, p.fallos = g.c.Ahora().UnixMilli(), g.c.Ahora(), 0
		}
	}
	g.mu.Unlock()
	g.guardar()
}

// --- Disco ---

type puertaGuardada struct {
	URL    string `json:"url"`
	Sirvio int64  `json:"sirvio_ms,omitempty"`
}

type guiaGuardada struct {
	V        int              `json:"v"`
	Red      string           `json:"red"`
	Elegido  *Elegido         `json:"elegido,omitempty"`
	Puertas  []puertaGuardada `json:"puertas"`
	Anuncios []tipos.Sobre    `json:"anuncios"` // los del elegido: así se le encuentra aunque hoy no lo nombre nadie
}

func (g *Guia) ruta() string {
	return filepath.Join(g.c.Datos, "guia-"+strings.TrimPrefix(strings.ToLower(g.c.Red.Contratos.Liquidador), "0x")[:10]+".json")
}

func (g *Guia) guardable() bool {
	return g.c.Datos != "" && enlace.EsDir(strings.ToLower(g.c.Red.Contratos.Liquidador))
}

// conElDisco hace algo con el fichero sin que otro programa lo toque a la vez. Si solo es leer y todavía no hay fichero, no deja nada en la carpeta.
func (g *Guia) conElDisco(escribe bool, hacer func() error) error {
	if !g.guardable() {
		return hacer()
	}
	g.fichero.Lock()
	defer g.fichero.Unlock()
	if _, err := os.Stat(g.ruta()); !escribe && errors.Is(err, os.ErrNotExist) {
		return hacer()
	}
	if os.MkdirAll(g.c.Datos, 0o700) == nil { // si no se puede, lo dirá quien escriba
		if soltar, err := cerrojo.Esperar(g.ruta()+".cerrojo", 2*time.Second); err == nil {
			defer soltar()
		} else {
			g.reg.Debug("sigo sin cerrojo", "error", err)
		}
	}
	return hacer()
}

// guardar apunta por dónde se entra. A quién eligió la persona, no: se queda lo que haya en el disco.
func (g *Guia) guardar() error {
	return g.conElDisco(true, func() error {
		_ = g.releer()
		return g.escribir()
	})
}

func (g *Guia) escribir() error {
	if !g.guardable() {
		return nil
	}
	el, hay := g.Elegido()
	g.mu.Lock()
	x := guiaGuardada{V: 1, Red: strings.ToLower(g.c.Red.Contratos.Liquidador), Elegido: g.elegido, Puertas: []puertaGuardada{}, Anuncios: []tipos.Sobre{}}
	us := g.enOrden()
	slices.SortStableFunc(us, func(a, b string) int { return int(max(min(g.puertas[b].sirvio-g.puertas[a].sirvio, 1), -1)) })
	for _, u := range us {
		if p := g.puertas[u]; len(x.Puertas) < maxGuardadas && (p.sirvio > 0 || !p.visto.IsZero()) {
			x.Puertas = append(x.Puertas, puertaGuardada{u, p.sirvio})
		}
	}
	if hay {
		for _, c := range el.equipos {
			if e := g.equipos[c.Nodo]; e != nil && e.a != nil {
				x.Anuncios = append(x.Anuncios, e.a.Sobre)
			}
		}
	}
	g.mu.Unlock()
	b, err := json.MarshalIndent(x, "", " ")
	if err == nil {
		err = escribir(g.ruta(), b)
	}
	if err != nil {
		g.reg.Warn("no puedo recordar por dónde se entra en la red", "error", err)
		return fmt.Errorf("no puedo guardarlo: %w", err)
	}
	return nil
}

func escribir(ruta string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(ruta), ".guia-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err = errors.Join(err, t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

// leerla del disco. Sin fichero, o si no se entiende, falla.
func (g *Guia) leerla() (x guiaGuardada, err error) {
	if !g.guardable() {
		return x, os.ErrNotExist
	}
	b, err := os.ReadFile(g.ruta())
	if err == nil {
		err = json.Unmarshal(b, &x)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		g.reg.Warn("no puedo leer lo que recordaba de la red", "error", err)
	}
	return x, err
}

// releer pone al día a quién eligió la persona, y lo que haga falta para encontrarlo. Si no se puede leer, vale lo que ya se sabía.
func (g *Guia) releer() error {
	x, err := g.leerla()
	if err != nil {
		return err
	}
	g.mu.Lock()
	igual := g.elegido == x.Elegido || g.elegido != nil && x.Elegido != nil && *g.elegido == *x.Elegido
	g.mu.Unlock()
	if igual {
		return nil
	}
	g.conAnuncios(x.Anuncios)
	g.elige(x.Elegido)
	return nil
}

// conAnuncios apunta los que había guardados. Se comprueban otra vez: el fichero puede estar tocado.
func (g *Guia) conAnuncios(l []tipos.Sobre) {
	for _, s := range l {
		g.creer(s, "", g.c.Ahora())
	}
}

func (g *Guia) recuperar() {
	x, err := g.leerla()
	if err != nil {
		return // se empieza con red.json
	}
	for _, p := range x.Puertas {
		clase := dicha
		if p.Sirvio > 0 {
			clase = sirvio
		}
		g.conocer(clase, []string{p.URL})
		if v := g.puertas[p.URL]; v != nil {
			v.sirvio = p.Sirvio
		}
	}
	g.elegido = x.Elegido
	g.conAnuncios(x.Anuncios)
}

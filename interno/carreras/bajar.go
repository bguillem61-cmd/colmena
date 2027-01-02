package carreras

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
)

const (
	maxAjustes   = 1 << 20
	maxPrimero   = 4 << 20   // el primer apunte de una carrera, con todo lo que haya delante
	maxMirar     = 1 << 20   // de la cadena de una que no cabe, para saber si es de las primeras
	maxFicha     = 4 << 20   // el manifiesto
	maxBanco     = 256 << 20 // los ejercicios
	maxRespuesta = 32 << 20  // una lista de apuntes
	porVez       = 200       // apuntes que se piden de una vez
	aLaVez       = 6         // sitios a los que se pregunta a la vez
	lento        = 50_000    // bytes por segundo: a quien va más despacio no se le espera
)

var errMuchas = errors.New("este puesto ya guarda todas las carreras que puede")

// errLleno: no queda sitio para más registros.
var errLleno = errors.New("no hay sitio")

// NoCabe dice si no se ha guardado algo porque aquí falta sitio, y no porque no lo den.
func NoCabe(err error) bool { return errors.Is(err, errLleno) }

// errNoLoTiene: contesta, pero eso no lo guarda.
var errNoLoTiene = errors.New("contesta 404")

var errNoInteresa = errors.New("esa carrera no se paga en esta red")

// clienteDeMesas: una mesa va por http y con su número, así que no vale el cliente de las puertas. Fuera de las pruebas no se conecta con direcciones
// internas: las de las mesas las apunta cualquiera.
func clienteDeMesas(local bool) *http.Client {
	d := &net.Dialer{Timeout: 6 * time.Second}
	if !local {
		d.Control = func(_, dir string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(dir)
			if err != nil || enlace.EsInterna(ap.Addr()) {
				return enlace.ErrInterna
			}
			return nil
		}
	}
	return &http.Client{Transport: &http.Transport{DialContext: d.DialContext, MaxIdleConnsPerHost: 2, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// fuente es quien enseña una carrera: una mesa, o la puerta de otro puesto, que contesta a lo mismo.
type fuente struct {
	g     *Guarda
	http  *http.Client
	base  string
	sitio string  // la dirección de quien la da: de una puerta, sin la carrera; vacío, base
	va    *bajado // lo que se ha bajado de aquí; nil = no se cuenta
	ajena bool    // lo que se baja es de una aspirante
	con   bool    // y en ella enseña quien ya enseñaba a la IA de la red: si no cabe, se van los ficheros de las que no tienen a nadie así
	dicho bool    // y quien la da dice que es de las primeras de su semana
	// aparte: la da un puesto, y avisa de que la abrió cualquiera. Lo que se baja de ella se cuenta aparte: si contara como lo demás, con unas cuantas largas los puestos dejarían de copiarse también la de la red.
	aparte bool
	puesto string // dirección del puesto que la da, si es uno: lo suyo se cuenta por ella, y no por su red, en la que puede haber una mesa de cualquiera
	cual   cual   // de las cadenas que tenga, cuál se le pide; vacío, la que siga
}

// hueco busca sitio para n bytes de lo que se baja, que es de ese momento (hacerHueco).
func (f fuente) hueco(n, ms int64) error {
	if !f.ajena {
		return f.g.hacerHueco(n, ms)
	}
	err := f.g.cabeAjeno(n)
	if errors.Is(err, errLleno) && f.con && f.g.quitarAjenas(max(n, f.g.l.Ajeno/20), func(x ajena) bool { return x.con == 0 && !x.p.SinSaber && !f.g.pedida(x.id) }) {
		err = f.g.cabeAjeno(n)
	}
	return err
}

// guardado apunta que ocupa n bytes más.
func (f fuente) guardado(n int64) {
	f.g.mu.Lock()
	defer f.g.mu.Unlock()
	if f.g.ocupa += n; f.ajena {
		f.g.ajeno += n
	}
	if f.va != nil {
		f.va.nuevo += n
	}
}

func (f fuente) pedir(ctx context.Context, ruta string, max int64) (b []byte, err error) {
	err = f.abrir(ctx, ruta, max, func(ctx context.Context, r io.Reader) error {
		b, err = leerARitmo(ctx, r, max, f.g.l.Peticion)
		return err
	})
	return b, err
}

// abrir hace una petición y da lo que contesten, contando lo que se lee.
func (f fuente) abrir(ctx context.Context, ruta string, max int64, leer func(context.Context, io.Reader) error) error {
	if u, err := url.Parse(f.base); err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("esa dirección no vale")
	}
	ctx, fin := context.WithTimeout(ctx, f.g.l.Peticion+time.Duration(max/lento)*time.Second)
	defer fin()
	r, err := http.NewRequestWithContext(f.va.oir(ctx), http.MethodGet, strings.TrimRight(f.base, "/")+ruta, nil)
	if err != nil {
		return err
	}
	x, err := f.http.Do(r)
	if err != nil {
		return err
	}
	defer x.Body.Close()
	if x.StatusCode == http.StatusNotFound {
		return errNoLoTiene
	}
	if x.StatusCode != http.StatusOK {
		return fmt.Errorf("contesta %d", x.StatusCode)
	}
	if err := f.g.aguanta(f.va); err != nil {
		return err
	}
	return leer(ctx, f.va.contar(x.Body))
}

// leerARitmo no espera a quien manda a gotas: además del plazo, tiene que llegar a un ritmo.
func leerARitmo(ctx context.Context, r io.Reader, max int64, plazo time.Duration) ([]byte, error) {
	var b []byte
	t0, trozo := time.Now(), make([]byte, 64<<10)
	for {
		n, err := r.Read(trozo)
		if b = append(b, trozo[:n]...); int64(len(b)) > max {
			return nil, errors.New("contesta con demasiado")
		}
		if err == io.EOF {
			return b, nil
		}
		if err != nil {
			return nil, err
		}
		if time.Since(t0) > plazo+time.Duration(len(b)/lento)*time.Second {
			return nil, errors.New("contesta demasiado despacio")
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
}

// Correr da vueltas hasta que se cancele ctx.
func (g *Guarda) Correr(ctx context.Context) {
	for ctx.Err() == nil {
		g.Paso(ctx)
		t := time.NewTimer(g.c.Cada)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// Paso pregunta una vez a todos los sitios que se conocen y baja lo que falte. Uno que falle, o que calle, no estorba a los demás.
func (g *Guarda) Paso(ctx context.Context) {
	g.vuelta.Lock()
	defer g.vuelta.Unlock()
	if t := g.c.Ahora(); t.Sub(g.ultima) < g.c.Cada && !g.ultima.IsZero() {
		return // los puestos de un mismo servidor la comparten: con una vuelta basta
	}
	g.mu.Lock()
	g.previa, g.ultima = g.ultima, g.c.Ahora()
	g.mu.Unlock()
	// Primero los demás puestos, que son nueve como mucho. Después, quien en la vuelta de antes trajo algo nuevo de una carrera de las que se pagan. A los demás, los conozca o no, solo se les pregunta qué tienen, y con prisa: así, por muchos que haya y por despacio que contesten, la
	// carrera de verdad no se queda sin copiar. Al que con esa prisa traiga algo se le da después el tiempo que le haga falta.
	var puestos, buenos, otros []sitio
	pon := func(s sitio) {
		if g.esBuena(s.url) {
			buenos = append(buenos, s)
		} else {
			otros = append(otros, s)
		}
	}
	if g.c.Puestos != nil {
		for _, u := range limpias(g.c.Puestos()) {
			puestos = append(puestos, sitio{url: u, pedir: func(ctx context.Context) error { return g.dePuesto(ctx, u, "", true) }})
		}
	}
	if g.c.Mesas != nil {
		for _, u := range limpias(g.c.Mesas(ctx)) {
			pon(sitio{u, func(ctx context.Context) error { return g.copiar(ctx, fuente{g: g, http: g.mesa, base: u}, "") }, true})
		}
	}
	if g.c.Puertas != nil {
		for _, u := range limpias(g.c.Puertas()) {
			pon(sitio{url: u, pedir: func(ctx context.Context) error { return g.dePuesto(ctx, u, "", false) }})
		}
	}
	mesas := slices.Concat(buenos, otros)
	g.preguntar(ctx, puestos, aLaVez, g.l.Vuelta)
	g.preguntar(ctx, buenos, aLaVez, g.l.Vuelta)
	plazo := g.l.Tanteo
	if plazo <= 0 {
		plazo = g.l.Vuelta
	}
	if len(otros) > 0 {
		rand.Shuffle(len(otros), func(i, j int) { otros[i], otros[j] = otros[j], otros[i] })
		c, fin := context.WithTimeout(ctx, g.l.Vuelta) // a los que no dé tiempo, en la próxima
		g.preguntar(c, otros, 2*aLaVez, plazo)
		fin()
		g.preguntar(ctx, slices.DeleteFunc(otros, func(s sitio) bool { return !g.esBuena(s.url) }), aLaVez, g.l.Vuelta) // con tiempo, lo que les falte
	}
	if l := g.sinFinal(mesas); len(l) > 0 { // también con prisa: lo que baje cada vez se queda
		c, fin := context.WithTimeout(ctx, g.l.Vuelta)
		g.preguntar(c, l, 2*aLaVez, plazo)
		fin()
	}
	if ctx.Err() == nil {
		g.mu.Lock()
		g.mirado = g.ultima.UnixMilli()
		g.mu.Unlock()
	}
	g.verSitio()
	g.limpiar()
	g.medir()
}

// sitio es alguien a quien se le puede pedir una carrera.
type sitio struct {
	url   string
	pedir func(context.Context) error
	mesa  bool // y no un puesto
}

// diasSinFinal son los DIA que se busca el final de una carrera desde el último paso que se conoce: después ya no se examina.
const diasSinFinal = 22

// sinFinal son las peticiones de lo que falta de las carreras que ya no lleva ninguna mesa y de las que aquí no se tiene el final: acabaron, y sus mesas van por la siguiente. Si los servidores se reinician justo al
// acabar la semana, el último paso solo está allí, y de los de antes ya no hay copia de lo aprendido: sin él, esa semana no tendría examen.
func (g *Guarda) sinFinal(mesas []sitio) (l []sitio) {
	g.mu.Lock()
	var ks []*carrera
	for _, k := range g.por {
		if g.c.Ahora().Sub(k.lleva) >= g.c.Cada {
			ks = append(ks, k)
		}
	}
	g.mu.Unlock()
	for _, k := range ks {
		r := k.registros()
		if u := r.Cadena[len(r.Cadena)-1]; u.Fin || g.c.Ahora().Sub(time.UnixMilli(u.Ms)) > diasSinFinal*cmp.Or(g.c.Dia, 24*time.Hour) || !g.reservada(r) {
			continue
		}
		for _, s := range mesas {
			if s.mesa {
				l = append(l, sitio{url: s.url, pedir: func(ctx context.Context) error {
					return g.copiar(ctx, fuente{g: g, http: g.mesa, base: s.url}, r.Conf.ID)
				}})
			}
		}
	}
	return l
}

func (g *Guarda) preguntar(ctx context.Context, l []sitio, aLaVez int, plazo time.Duration) {
	turno := make(chan struct{}, aLaVez)
	var w sync.WaitGroup
	for _, s := range l {
		w.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			if ctx.Err() != nil {
				return
			}
			c, fin := context.WithTimeout(ctx, plazo)
			defer fin()
			if err := s.pedir(c); errors.Is(err, errLleno) {
				g.avisarLleno(err)
			} else if err != nil && !errors.Is(err, errNoInteresa) {
				g.log.Debug("un sitio no da una carrera", "error", err)
			}
		})
	}
	w.Wait()
}

func limpias(us []string) (l []string) {
	for _, u := range us {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" && !slices.Contains(l, u) {
			l = append(l, u)
		}
	}
	return l
}

// DeAqui baja ahora mismo lo que falte de una carrera de la mesa que lleva este mismo servidor, en ese puerto. Así, cuando acaba, sus registros no
// dependen de que nadie más los dé.
func (g *Guarda) DeAqui(ctx context.Context, puerto int, id string) error {
	return g.copiar(ctx, fuente{g: g, http: clienteDeMesas(true), base: fmt.Sprintf("http://127.0.0.1:%d", puerto)}, id)
}

// DePuesto baja ahora mismo una carrera de otro puesto: cuando dice que a unas cuentas les falta algo que él tiene.
func (g *Guarda) DePuesto(ctx context.Context, base, id string) error {
	c, fin := context.WithTimeout(ctx, g.l.Vuelta)
	defer fin()
	g.Pide(id)
	return g.dePuesto(c, base, id, true)
}

// EnteroDePuestos es DePuesto a varios las veces que hagan falta, para quien solo pregunta una vez: cada visita dura unos minutos como mucho, y lo de una semana con mucha gente son decenas de miles de ficheros. Se
// deja cuando ya han dado lo que tienen, o en cuanto una ronda entera no trae nada nuevo, y se dice por qué no lo dio entero cada uno. Va por turnos: si se esperase a que acabara uno para preguntar al siguiente,
// bastaría con un puesto que los diera a gotas para que nadie de fuera pudiera comprobar unas cuentas. sigue se llama antes de cada ronda más, con los bytes que van; puede faltar.
func (g *Guarda) EnteroDePuestos(ctx context.Context, us []string, id string, sigue func(van int64)) map[string]error {
	ocupan := func() int64 {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.ocupa
	}
	fallan := map[string]error{}
	for {
		var quedan []string
		antes := ocupan()
		for _, u := range us {
			habia, err := ocupan(), g.DePuesto(ctx, u, id)
			if fallan[u] = err; err == nil {
				delete(fallan, u)
			}
			if err != nil || ocupan() > habia { // aunque no se queje puede quedarle algo: se acabó el tiempo con el último fichero, o falló uno suelto
				quedan = append(quedan, u)
			}
		}
		van := ocupan()
		if len(quedan) == 0 || van <= antes || ctx.Err() != nil {
			return fallan
		}
		if us = quedan; sigue != nil {
			sigue(van)
		}
	}
}

// Lista es lo que contesta un puesto a «GET /v1/carreras».
type Lista struct {
	Carreras []EnLista `json:"carreras"`
	SinMesa  bool      `json:"sin_mesa,omitempty"` // no lleva mesa: ni abre carreras ni tiene copia de los gradientes
}

// NoLlevaMesa dice si el servidor de otro puesto contesta que no lleva ninguna mesa. Si no contesta no se sabe, y se da por que sí.
func (g *Guarda) NoLlevaMesa(ctx context.Context, base string) bool {
	h := g.c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	b, err := fuente{g: g, http: h, base: base}.pedir(ctx, "/v1/carreras", 1<<20)
	var l Lista
	return err == nil && json.Unmarshal(b, &l) == nil && l.SinMesa
}

type EnLista struct {
	ID      string `json:"id"`
	Nombre  string `json:"nombre"`
	Apuntes int    `json:"apuntes"`
	Ultimo  string `json:"ultimo"`
	Fin     bool   `json:"fin"`
	Primera bool   `json:"primera,omitempty"` // es de una aspirante, y de las primeras de su semana
	// DeCualquiera: es de una aspirante, o no la abrió un puesto. Quien la enseña no responde de lo que lleva.
	DeCualquiera bool `json:"de_cualquiera,omitempty"`
	// Hechas es lo que este puesto ya ha comprobado de ella: el último apunte de cada semana.
	Hechas []string `json:"hechas,omitempty"`
}

// turno por el que se pide: primero las de la IA de la red, y las que están de paso, al final.
func (x EnLista) turno() int { return btoi(x.DeCualquiera) + btoi(x.DeCualquiera && !x.Primera) }

// dePuesto baja de otro puesto, o de otra puerta, lo que tiene y aquí falta: todas sus carreras, o solo una.
func (g *Guarda) dePuesto(ctx context.Context, base, solo string, esPuesto bool) error {
	h := g.c.HTTP
	if h == nil {
		h = g.mesa
	}
	b, err := fuente{g: g, http: h, base: base}.pedir(ctx, "/v1/carreras", 1<<20)
	if err != nil {
		return err
	}
	var l Lista
	if bytes.Count(b, []byte{','}) > 5000 { // con cuarenta y tantas carreras son unos cientos
		return errNoSeEntiende
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	var fallos []error
	slices.SortStableFunc(l.Carreras, func(a, b EnLista) int { return cmp.Compare(a.turno(), b.turno()) })
	for _, x := range l.Carreras[:min(len(l.Carreras), 4*max(g.l.Carreras, 1))] {
		if !reID.MatchString(x.ID) || solo != "" && x.ID != solo || solo == "" && g.sobraPedir(x) {
			continue
		}
		if x.DeCualquiera && g.soloComprueba() && !g.pedida(x.ID) { // de esas, la que se pida
			continue
		}
		f := fuente{g: g, http: h, base: base + "/v1/carrera/" + x.ID, sitio: base, dicho: x.Primera, aparte: x.DeCualquiera}
		if esPuesto {
			f.puesto = base
		}
		if err := g.copiar(ctx, f, x.ID); err != nil && !errors.Is(err, errNoInteresa) {
			fallos = append(fallos, err)
		}
	}
	return errors.Join(fallos...)
}

// sobraPedir dice si de una carrera ya está aquí todo lo que otro dice que tiene: su cadena, hasta ese apunte, y lo que escribieron los equipos. En cada vuelta se pregunta a muchos, y casi siempre es así.
func (g *Guarda) sobraPedir(x EnLista) bool {
	k := g.carrera(x.ID)
	if k == nil {
		return false
	}
	k.mu.Lock() // si la está copiando otro, se espera a ver qué ha traído: puede ser poco, y a propósito
	defer k.mu.Unlock()
	r := k.registros()
	_, esta := r.Hasta(x.Ultimo)
	return esta && k.completa() && g.revisado(k, r) == len(r.Cadena)
}

// revisado dice de cuántos apuntes de esa cadena ya se sabe que no falta nada.
func (g *Guarda) revisado(k *carrera, r *premios.Registros) int {
	g.mu.Lock()
	v, igual := k.tiene.reg, k.tiene.cuando == g.pide
	g.mu.Unlock()
	if v == nil || !igual || len(v.Cadena) > len(r.Cadena) || r.Cadena[len(v.Cadena)-1] != v.Cadena[len(v.Cadena)-1] {
		return 0
	}
	return len(v.Cadena)
}

// copiar trae de un sitio lo que falta de una carrera: la que tenga, o la que se diga. De una que no se conoce se mira antes su primer apunte: de quién sea
// depende si se le hace sitio y cuánto se baja de ella (sitio.go).
func (g *Guarda) copiar(ctx context.Context, f fuente, id string) (err error) {
	reservada := false
	f.va = &bajado{red: cmp.Or(f.puesto, g.redDe(f.base)), fija: f.puesto != "", aparte: f.aparte && !g.tieneSitio(id)}
	if err := g.aguanta(f.va); err != nil { // se sabe desde dónde contesta: ni se le llama
		return err
	}
	defer func() {
		g.cargar(f.base, f.va, reservada)
		if f.va.nuevo > 0 && reservada && !f.ajena {
			g.apuntarBuena(cmp.Or(f.sitio, f.base))
		}
	}()
	ruta := "/config"
	if id != "" { // una mesa puede ir ya por otra y guardar todavía esta
		ruta += "?c=" + id
	}
	b, err := f.pedir(ctx, ruta, maxAjustes)
	if err != nil {
		return err
	}
	conf, err := premios.LeerConf(b)
	if err != nil || id != "" && conf.ID != id {
		return errors.Join(errors.New("eso no es la carrera que dice"), err)
	}
	if !g.c.Interesa(conf) {
		return errNoInteresa
	}
	defer func() { g.apuntarSitio(conf.ID, err) }()
	k := g.carrera(conf.ID)
	if k == nil {
		g.mu.Lock()
		sobra := g.sobran[conf.ID] && !slices.Contains(g.pedidas, conf.ID)
		g.mu.Unlock()
		if sobra {
			return errNoInteresa
		}
		e, err := f.primero(ctx, conf)
		if err != nil {
			return err
		}
		k, err = g.estrenar(f, b, &premios.Registros{Conf: conf, Cadena: []*premios.Apunte{e}})
		if (errors.Is(err, errMuchas) || errors.Is(err, errLleno)) && (id == "" || f.dicho) { // quizá lo que la hace de las primeras vino después
			if r := f.mirar(ctx, conf); len(r.Cadena) > 1 {
				k, err = g.estrenar(f, b, r)
			}
		}
		if err != nil {
			return err
		}
	}
	reservada = g.reservada(k.registros())
	_, f.ajena = g.deAspirante(k.registros())
	f.con = g.conHistoria(k.registros())
	if id == "" {
		g.mu.Lock()
		k.lleva = g.c.Ahora()
		g.mu.Unlock()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	err = g.alargar(ctx, f, k)
	if !reservada || f.ajena && g.yaNoSePaga(k.registros()) {
		return err
	}
	falta := errors.Join(g.completar(ctx, f, k), g.escritos(ctx, f, k)) // aunque su cadena no valga, puede tener lo que aquí falta
	if falta == nil && errors.Is(err, errLarga) {
		g.apuntarSitio(conf.ID, nil) // de su cadena no se guarda más en ningún puesto, y lo demás ya está: aquí sí cabe
	}
	err = errors.Join(err, falta)
	g.mu.Lock()
	k.fallo = err
	g.mu.Unlock()
	return err
}

// apuntarSitio recuerda si en una visita ha faltado sitio para una carrera.
func (g *Guarda) apuntarSitio(id string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case errors.Is(err, errLleno):
		if g.noCaben == nil || len(g.noCaben) > 500 {
			g.noCaben = map[string]error{}
		}
		g.noCaben[id] = err
	case err == nil:
		delete(g.noCaben, id)
	}
}

// NoCabe dice por qué aquí no se guarda entera una carrera, si es porque no hay sitio. nil: no es por eso.
func (g *Guarda) NoCabe(id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.noCaben[id]
}

// primero da el primer apunte de una carrera, ya comprobado: su firma, y que va detrás de esos ajustes. Los demás ni se leen.
func (f fuente) primero(ctx context.Context, conf premios.Conf) (e *premios.Apunte, err error) {
	err = f.abrir(ctx, "/apuntes?desde=0&c="+conf.ID, maxPrimero, func(_ context.Context, r io.Reader) error {
		e, err = premios.LeerPrimero(io.LimitReader(r, maxPrimero))
		return err
	})
	if err != nil {
		return nil, err
	}
	return e, (&premios.Registros{Conf: conf}).Seguir(e)
}

// mirar lee el principio de la cadena de una carrera, lo que quepa en maxMirar: con eso se sabe quién enseña en ella.
func (f fuente) mirar(ctx context.Context, conf premios.Conf) *premios.Registros {
	r := &premios.Registros{Conf: conf}
	_ = f.abrir(ctx, "/apuntes?desde=0&c="+conf.ID, maxMirar, func(_ context.Context, b io.Reader) error {
		d := json.NewDecoder(io.LimitReader(b, maxMirar))
		for range 3 { // {"apuntes":[
			if _, err := d.Token(); err != nil {
				return err
			}
		}
		for d.More() {
			if e, err := premios.LeerSuelto(d); err != nil || !e.Paso || r.Seguir(e) != nil { // de un relevo hay que ver si vale: lo que va detrás, después (alargar)
				return err
			}
		}
		return nil
	})
	return r
}

// estrenar prepara la carpeta de una carrera nueva, si hay sitio para ella, con lo que se ha leído de su cadena.
func (g *Guarda) estrenar(f fuente, ajustes []byte, r *premios.Registros) (*carrera, error) {
	conf := r.Conf
	g.estrena.Lock() // de una en una: si no, dos a la vez cogerían el mismo sitio
	defer g.estrena.Unlock()
	if k := g.carrera(conf.ID); k != nil { // mientras tanto la ha traído otro
		return k, nil
	}
	_, f.ajena = g.deAspirante(r)
	f.con = g.conHistoria(r)
	var lineas [][]byte
	ocupan := int64(len(ajustes))
	for _, e := range r.Cadena {
		if err := g.yaEsHora(e); err != nil {
			return nil, err
		}
		lineas, ocupan = append(lineas, e.Linea), ocupan+int64(len(e.Linea))+1
	}
	if err := f.hueco(ocupan, 0); err != nil {
		return nil, err
	}
	fuera, err := g.haySitio(r)
	if err != nil {
		return nil, err
	}
	k := &carrera{conf: conf, dir: filepath.Join(g.c.Dir, conf.ID), visto: g.c.Ahora(), hechas: map[string]*Semana{}, malas: map[string]error{}}
	r.Carpeta, k.reg = k.dir, r
	k.hitos = []hito{{len(r.Cadena), g.c.Ahora().UnixMilli()}}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range fuera {
		g.echar(x, "hacía falta su sitio")
	}
	if g.l.Carreras > 0 && len(g.por) >= g.l.Carreras+semanasAjenas*g.l.Ajenas {
		return nil, errMuchas
	}
	if err := os.MkdirAll(filepath.Join(k.dir, premios.DRespuestas), 0o755); err != nil {
		return nil, err
	}
	if err := errors.Join(k.anadir(0, lineas), k.guardarHitos(), escribir(filepath.Join(k.dir, premios.FAjustes), ajustes)); err != nil { // los ajustes, lo último: sin ellos no hay carrera
		return nil, err
	}
	k.soltarLineas()
	g.por[conf.ID] = k
	if g.ocupa += ocupan; f.ajena {
		g.ajeno += ocupan
	}
	if f.va != nil {
		f.va.nuevo += ocupan
	}
	g.log.Info("carrera nueva", "carrera", conf.ID, "nombre", conf.Nombre, "de", f.base)
	return k, nil
}

// completar baja la ficha del modelo y los ejercicios, si aún no están.
func (g *Guarda) completar(ctx context.Context, f fuente, k *carrera) error {
	for _, x := range []struct {
		fichero, sha string
		max          int64
	}{{premios.FManifiesto, k.conf.Manifiesto, maxFicha}, {premios.FBanco, k.conf.Banco, maxBanco}} {
		if _, err := os.Stat(filepath.Join(k.dir, x.fichero)); err == nil {
			continue
		}
		if err := f.traer(ctx, "/"+x.fichero+"?c="+k.conf.ID, filepath.Join(k.dir, x.fichero), x.sha, x.max); err != nil {
			return err
		}
	}
	return nil
}

// parado es lo que se espera a que sigan llegando bytes de un fichero grande. Variable para probarlo.
var parado = 30 * time.Second

// traer baja un fichero entero al disco. Lo que se lleva se guarda, y si se corta se sigue por ahí la vez siguiente: los ejercicios son unos megas, y por una línea mala no llegan de una vez. Lo de cada sitio va
// aparte: si no, bastaría con que uno diera un trozo malo y se callara para que lo que dan los demás no valiera, y encima pareciera culpa suya.
func (f fuente) traer(ctx context.Context, ruta, destino, sha string, max int64) error {
	mitad := filepath.Join(filepath.Dir(destino), ".mitad-"+sobre.ID([]byte(f.base))[:12]+"-"+filepath.Base(destino))
	otras, _ := filepath.Glob(filepath.Join(filepath.Dir(destino), ".mitad-*-"+filepath.Base(destino)))
	if otras = slices.DeleteFunc(otras, func(x string) bool { return x == mitad }); len(otras) >= maxMitades {
		_ = os.Remove(otras[rand.IntN(len(otras))])
	}
	van, tiene, err := f.aMedias(ctx, ruta, mitad, max)
	switch { // con el fichero ya cerrado: en Windows, si no, ni se puede borrar ni cambiar de nombre
	case errors.Is(err, errDemasiado):
		return errors.Join(err, os.Remove(mitad))
	case err != nil:
		return err // lo que ha llegado se queda para la próxima vez
	case tiene != sha:
		if f.va != nil {
			f.va.enVano += van
		}
		return errors.Join(errors.New("el manifiesto o los ejercicios no son los de la carrera"), os.Remove(mitad))
	}
	if err := os.Rename(mitad, destino); err != nil {
		return err
	}
	for _, x := range otras {
		_ = os.Remove(x)
	}
	f.guardado(van)
	return nil
}

// maxMitades son los trozos de un mismo fichero que se guardan, uno por sitio.
const maxMitades = 3

var errDemasiado = errors.New("contesta con demasiado")

// aMedias sigue bajando un fichero por donde iba, y dice cuánto ocupa y cuál es cuando ha llegado entero.
func (f fuente) aMedias(ctx context.Context, ruta, mitad string, max int64) (van int64, sha string, err error) {
	w, err := os.OpenFile(mitad, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return 0, "", err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	if van, err = w.Seek(0, io.SeekEnd); err != nil {
		return 0, "", err
	}
	ctx, corta := context.WithCancel(ctx)
	defer corta()
	calla := time.AfterFunc(parado, corta)
	defer calla.Stop()
	r, err := http.NewRequestWithContext(f.va.oir(ctx), http.MethodGet, strings.TrimRight(f.base, "/")+ruta, nil)
	if err != nil {
		return 0, "", err
	}
	r.Header.Set("Accept-Encoding", "identity") // comprimido, no se sabría por dónde seguir
	if van > 0 {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", van))
	}
	x, err := f.http.Do(r)
	if err != nil {
		return 0, "", err
	}
	defer x.Body.Close()
	if err := f.g.aguanta(f.va); err != nil {
		return 0, "", err
	}
	switch {
	case x.StatusCode == http.StatusPartialContent && van > 0:
	case x.StatusCode == http.StatusOK: // lo da desde el principio
		if van, err = 0, errors.Join(w.Truncate(0), rebobinar(w)); err != nil {
			return 0, "", err
		}
	case x.StatusCode == http.StatusRequestedRangeNotSatisfiable: // ya estaba todo, o lo que había no era
	default:
		return 0, "", fmt.Errorf("contesta %d", x.StatusCode)
	}
	if x.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t0, bajados, trozo := time.Now(), 0, make([]byte, 64<<10)
		for cuerpo := f.va.contar(x.Body); ; {
			n, err := cuerpo.Read(trozo)
			if bajados += n; time.Since(t0) > f.g.l.Peticion+time.Duration(bajados/lento)*time.Second { // mientras gotea, los demás esperan su turno. Lo que ha dado se queda, y se sigue en la próxima vuelta
				return 0, "", errors.New("contesta demasiado despacio")
			}
			if n > 0 {
				calla.Reset(parado)
				if van += int64(n); van > max {
					return 0, "", errDemasiado
				}
				if err := f.hueco(int64(n), 0); err != nil {
					return 0, "", err
				}
				if _, err := w.Write(trozo[:n]); err != nil {
					return 0, "", err
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return 0, "", err
			}
		}
	}
	h := sha256.New()
	if err := errors.Join(w.Sync(), rebobinar(w)); err != nil {
		return 0, "", err
	}
	if _, err := io.Copy(h, w); err != nil {
		return 0, "", err
	}
	return van, hex.EncodeToString(h.Sum(nil)), nil
}

func rebobinar(f *os.File) error { _, err := f.Seek(0, io.SeekStart); return err }

// completa dice si están la ficha del modelo y los ejercicios. De las que no tienen sitio reservado no se bajan.
func (k *carrera) completa() bool {
	_, a := os.Stat(filepath.Join(k.dir, premios.FManifiesto))
	_, b := os.Stat(filepath.Join(k.dir, premios.FBanco))
	return a == nil && b == nil
}

// SinSitio dice por qué ya no se guarda nada más, si es por falta de disco. nil = se puede.
func (g *Guarda) SinSitio() error { return g.cabe(0, false) }

// cabe dice si hay sitio para n bytes más, o para otra carrera.
func (g *Guarda) cabe(n int64, otra bool) error {
	tope := g.tope()
	g.mu.Lock()
	defer g.mu.Unlock()
	if tope > 0 && g.ocupa+n > tope {
		return fmt.Errorf("%w: los registros de las carreras ya ocupan %d MB, que es el tope de este servidor", errLleno, g.ocupa>>20)
	}
	if n, err := descarga.Libre(g.c.Dir); err == nil && g.l.Libre > 0 && int64(min(n, 1<<62)) < g.l.Libre {
		return fmt.Errorf("%w: al disco de este puesto le quedan %d GB libres y hacen falta %d: no guarda más registros de carreras", errLleno, n>>30, g.l.Libre>>30)
	}
	if otra && g.l.Carreras > 0 && len(g.por) >= g.l.Carreras {
		return errMuchas
	}
	return nil
}

// apuntes pide los que van desde uno. Llegan como están firmados; se guardan siempre escritos igual.
func (f fuente) apuntes(ctx context.Context, id string, desde int) ([]*premios.Apunte, error) {
	b, err := f.pedir(ctx, fmt.Sprintf("/apuntes?desde=%d&c=%s%s", desde, id, f.cual.consulta()), maxRespuesta)
	if err != nil {
		return nil, err
	}
	var l []*premios.Apunte
	ys, err := primeros(b, porVez)
	for _, y := range ys {
		var e *premios.Apunte
		if e, err = premios.LeerSuelto(json.NewDecoder(bytes.NewReader(y))); err != nil {
			break
		}
		l = append(l, e)
	}
	if err != nil {
		if f.va != nil {
			f.va.enVano += int64(len(b)) // ha llegado entero, y no vale
		}
		return nil, err
	}
	return l, nil
}

var errNoSeEntiende = errors.New("la cadena no se entiende")

// primeros saca de {"apuntes":[…]} los que se han pedido. El resto ni se mira: contesta quien quiera decir que tiene una mesa, y una lista de ceros de 32 MB, que comprimida son 32 KB, pedía al leerla entera más de medio giga.
func primeros(b []byte, n int) (l []json.RawMessage, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, errNoSeEntiende
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, errNoSeEntiende
		}
		if k != "apuntes" {
			var otro json.RawMessage
			if d.Decode(&otro) != nil {
				return nil, errNoSeEntiende
			}
			continue
		}
		if t, err := d.Token(); err != nil || t != json.Delim('[') {
			return nil, errNoSeEntiende
		}
		for len(l) < n && d.More() {
			var y json.RawMessage
			if d.Decode(&y) != nil {
				return nil, errNoSeEntiende
			}
			l = append(l, y)
		}
		return l, nil
	}
	return nil, nil
}

// alargar pone detrás de la cadena los apuntes que falten. Si la del otro se separa de esta, se queda con la buena (rama). Con k.mu tomado, que se suelta mientras se mira un relevo.
func (g *Guarda) alargar(ctx context.Context, f fuente, k *carrera) error {
	if err := g.mirarLoDeAntes(ctx, k); err != nil {
		return err
	}
	for {
		r := k.registros()
		n, antes := len(r.Cadena), f.va.total
		if k.cortada == r.Ultimo() && g.topeSuelta(r) < math.MaxInt64 { // lo que venga detrás no se guarda: que no se baje en cada vuelta. Pero puede que la buena sea otra
			if _, ajena := g.deAspirante(r); ajena || !g.reservada(r) {
				return errLarga
			}
			ids, err := f.ids(ctx, k.conf.ID, n-1)
			if err != nil || len(ids) == 0 || ids[0] == r.Ultimo() {
				return errors.Join(errLarga, err)
			}
			return g.rama(ctx, f, k)
		}
		l, err := f.apuntes(ctx, k.conf.ID, max(n-1, 0))
		if err != nil {
			return err
		}
		if n > 0 {
			if len(l) == 0 || l[0].ID != r.Ultimo() { // va por detrás, o es otra rama
				if !g.reservada(r) { // decidir cuál es la buena cuesta: solo entre las que tienen su sitio
					return errOtraRama
				}
				return g.rama(ctx, f, k)
			}
			l = l[1:]
		}
		if len(l) == 0 {
			return nil
		}
		if i := slices.IndexFunc(l, func(e *premios.Apunte) bool { return !e.Paso }); i > 0 {
			l = l[:i] // primero, lo de antes del relevo; lo demás se vuelve a pedir
		} else if i == 0 {
			l = l[:1]
			if err = g.yaEsHora(l[0]); err == nil {
				err = g.relevoVale(ctx, f, k, &k.mu, l[0], func(a string) error { return errors.Join(k.cortarDe(a, r, n), anadirEn(a, n, [][]byte{l[0].Linea})) })
			}
			if err != nil {
				return err
			}
			if k.registros() != r { // mientras se miraba, otro la ha cambiado
				continue
			}
		}
		if err := g.crecer(f, k, l); err != nil {
			if !errors.Is(err, errLleno) && !errors.Is(err, errLarga) && !errors.Is(err, errPronto) {
				f.va.enVano += f.va.total - antes // lo que ha dado no vale
			}
			return err
		}
	}
}

// mirarLoDeAntes pregunta por los relevos de una cadena que se guardó cuando no se miraban al llegar, y quita lo que haya desde el primero que no valga. Con k.mu tomado.
func (g *Guarda) mirarLoDeAntes(ctx context.Context, k *carrera) error {
	if !k.deAntes || g.c.Cumple == nil {
		return nil
	}
	r := k.registros()
	for i, e := range r.Cadena {
		if e.Paso {
			continue
		}
		vale, err := g.pregunta(ctx, k, &k.mu, "relevo "+e.ID, func(d string) error { return k.cortarDe(filepath.Join(d, premios.FApuntes), r, i+1) }, func(ctx context.Context, d string) (bool, error) {
			return g.c.Cumple(ctx, filepath.Join(k.dir, premios.FAjustes), filepath.Join(d, premios.FApuntes))
		})
		switch {
		case err != nil:
			return err
		case k.registros() != r:
			return errMirando
		case !vale:
			g.log.Warn("quito de una carrera lo que le añadió una mesa que no mandaba", "carrera", k.conf.ID, "tenia", len(r.Cadena), "quedan", i)
			k.ojo.Lock()
			defer k.ojo.Unlock()
			if err := k.anadir(i, nil); err != nil {
				return err
			}
			ms := k.hitos[0].ms // de lo que queda no se sabe más
			k.reg = &premios.Registros{Conf: r.Conf, Carpeta: r.Carpeta, Cadena: slices.Clip(r.Cadena[:i])}
			k.hitos, k.deAntes = []hito{{i, ms}}, false
			k.soloLoSuyo()
			return k.guardarHitos()
		}
	}
	k.ojo.Lock()
	defer k.ojo.Unlock()
	k.deAntes = false
	return k.guardarHitos()
}

// crecer añade unos apuntes a la cadena, primero al disco. Quien tenía la de antes la sigue teniendo entera. De las que tienen tope entran los que quepan, y ahí se acaba (conCopia). Si uno no vale, entran los de antes.
func (g *Guarda) crecer(f fuente, k *carrera, l []*premios.Apunte) error {
	antes := k.registros()
	r := &premios.Registros{Conf: antes.Conf, Carpeta: antes.Carpeta, Cadena: slices.Clip(antes.Cadena)}
	queda, larga := g.topeSuelta(antes), false
	if queda < math.MaxInt64 {
		if i, err := os.Stat(filepath.Join(k.dir, premios.FApuntes)); err == nil {
			queda -= i.Size()
		}
	}
	var ls [][]byte
	ocupan := func() (n int64) {
		for _, x := range ls {
			n += int64(len(x)) + 1
		}
		return n
	}
	var falla error
	for _, e := range l {
		if queda -= int64(len(e.Linea)) + 1; queda < 0 {
			larga = true
			break
		}
		if err := errors.Join(g.yaEsHora(e), r.Seguir(e)); err != nil {
			falla = fmt.Errorf("la cadena de una carrera no encaja: %w", err)
			break
		}
		ls = append(ls, e.Linea)
	}
	if falla != nil && len(ls) == 0 {
		return falla
	}
	r.Cadena = r.Cadena[:len(antes.Cadena)+len(ls)] // sin el que es de dentro de un rato
	quedan := len(antes.Cadena)                     // de los que había
	if larga {
		r.Cadena = r.Cadena[:k.conCopia(sonPasos(r))]
		quedan = min(quedan, len(r.Cadena))
		ls = ls[:len(r.Cadena)-quedan]
	}
	f.con = f.con || g.conHistoria(r)
	g.crece.Lock()
	defer g.crece.Unlock()
	if len(ls) > 0 {
		if err := errors.Join(f.hueco(ocupan(), 0), g.cabeCadena(k, r, ocupan())); err != nil {
			return err
		}
	}
	k.ojo.Lock()
	defer k.ojo.Unlock()
	if err := k.anadir(quedan, ls); err != nil {
		return err
	}
	for _, e := range l {
		e.Linea = nil
	}
	k.reg = r
	f.guardado(ocupan())
	if len(ls) > 0 {
		k.hitos = append(k.hitos, hito{len(r.Cadena), g.c.Ahora().UnixMilli()})
	} else if i := slices.IndexFunc(k.hitos, func(h hito) bool { return h.n >= quedan }); i >= 0 {
		k.hitos = append(slices.Clone(k.hitos[:i]), hito{quedan, k.hitos[i].ms})
	}
	if err := k.guardarHitos(); err != nil {
		return err
	}
	if larga {
		k.cortada = r.Ultimo()
		return errLarga
	}
	return falla
}

// escritos baja lo que escribieron los equipos: primero lo que está por pagar, de lo más viejo a lo más nuevo, y después lo demás.
func (g *Guarda) escritos(ctx context.Context, f fuente, k *carrera) error {
	var quiero, pagados []premios.Escrito
	cuando := map[string]int64{}
	r := k.registros()
	g.mu.Lock()
	pide := g.pide
	g.mu.Unlock()
	l, _ := g.necesidades()
	pagado := func(ms int64) bool {
		return len(l) > 0 && !slices.ContainsFunc(l, func(n Necesidad) bool { return n.Pagada == nil || !n.Pagada(ms) })
	}
	desde := g.revisado(k, r)
	for i, e := range r.Cadena {
		if i < desde || !g.guarda(k, e.Ms) {
			continue
		}
		va := &quiero
		if pagado(e.Ms) {
			va = &pagados
		}
		for _, x := range (&premios.Registros{Conf: r.Conf, Cadena: r.Cadena[i : i+1]}).Escritos(e.Ms, e.Ms+1) {
			*va, cuando[x.Fichero] = append(*va, x), e.Ms
		}
	}
	quiero, pagados = k.faltan(quiero), k.faltan(pagados)
	// Lo más que cabe en un aporte: 256 ejercicios. Cada ficha son menos de ocho letras.
	tope := 1<<20 + 256*k.conf.Respuestas*(8*k.conf.MaxFichas+64)
	fallos, faltan := 0, 0
	// uno baja uno. Si no lo tiene, quizá lo tenga otro sitio.
	uno := func(x premios.Escrito) (hay bool, err error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		b, err := f.deBalde(func() ([]byte, error) {
			b, err := f.pedir(ctx, "/fichero?ruta="+premios.DRespuestas+"/"+x.Fichero+"&c="+k.conf.ID+f.cual.consulta(), tope)
			if err == nil && sobre.ID(b) != x.Sha256 {
				err = errors.New("no es lo que dice la cadena")
			}
			return b, err
		})
		if err != nil {
			if faltan++; errors.Is(err, errNoLoTiene) && faltan < maxFaltan {
				return false, nil
			}
			if fallos++; fallos >= 5 || faltan >= maxFaltan {
				return false, fmt.Errorf("lo que escribió %s: %w", x.Aporte, err)
			}
			return false, nil
		}
		if b, err = comprimir(b); err != nil {
			return false, err
		}
		if err := f.hueco(int64(len(b)), cuando[x.Fichero]); err != nil {
			return false, err
		}
		if err := escribir(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido), b); err != nil {
			return false, err
		}
		f.guardado(int64(len(b)))
		return true, nil
	}
	if err := cadaUno(quiero, uno); err != nil {
		return err
	}
	if err := cadaUno(pagados, uno); err != nil {
		return err
	}
	if faltan == 0 {
		g.mu.Lock()
		k.tiene = tenido{r, pide}
		g.mu.Unlock()
	}
	return nil
}

// maxFaltan es a cuántas cosas que no tiene se le aguanta a un sitio en una visita.
const maxFaltan = 200

// cadaUno pide una lista, por orden, a quien puede que no la tenga entera: una puerta quita lo que ya se ha pagado, y quien empezó tarde no tiene lo primero. No se le pregunta por todo lo que le falta: tras tres
// seguidos se salta hacia delante, cada vez más lejos, y cuando aparece uno que sí tiene se vuelve hacia atrás hasta donde deje de tener.
func cadaUno[T any](l []T, uno func(T) (bool, error)) error {
	seguidos := 0
	for i := 0; i < len(l); i++ {
		hay, err := uno(l[i])
		if err != nil {
			return err
		}
		if hay {
			seguidos = 0
			continue
		}
		if seguidos++; seguidos < 3 {
			continue
		}
		j := i
		for salto := 1; !hay; salto *= 2 {
			if j == len(l)-1 {
				return nil
			}
			j = min(j+salto, len(l)-1)
			if hay, err = uno(l[j]); err != nil {
				return err
			}
		}
		for v := j - 1; v > i && hay; v-- {
			if hay, err = uno(l[v]); err != nil {
				return err
			}
		}
		i, seguidos = j, 0
	}
	return nil
}

// hacerHueco busca sitio para n bytes. En un servidor que solo los guarda por si hacen falta, lo que no cabe es lo más nuevo que escribieron los equipos: lo más viejo es lo primero que se va a pagar.
// ms: de cuándo es lo que se quiere guardar; 0, si es de lo que va antes que nada, como una cadena.
func (g *Guarda) hacerHueco(n, ms int64) error {
	err := g.cabe(n, false)
	if errors.Is(err, errLleno) && g.quitarAjenas(max(n, g.tope()/20), nil) {
		err = g.cabe(n, false)
	}
	if !errors.Is(err, errLleno) || !g.prestado() {
		return err
	}
	g.hueco.Lock()
	defer g.hueco.Unlock()
	if err = g.cabe(n, false); err == nil { // lo ha hecho otro mientras tanto
		return nil
	}
	type trozo struct {
		ms    int64
		rutas []string
	}
	var l []trozo
	for _, u := range g.Todas() {
		k := g.carrera(u.Conf.ID)
		if k == nil {
			continue
		}
		for i, e := range u.Registros.Cadena {
			t := trozo{ms: e.Ms}
			for _, x := range (&premios.Registros{Cadena: u.Registros.Cadena[i : i+1]}).Escritos(e.Ms, e.Ms+1) {
				t.rutas = append(t.rutas, filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido))
			}
			if e.Ms > ms && len(t.rutas) > 0 {
				l = append(l, t)
			}
		}
	}
	slices.SortFunc(l, func(a, b trozo) int { return cmp.Compare(b.ms, a.ms) })
	quita, lleno, quitado := max(n, g.tope()/20), err, false // de una vez, para no estar borrando a cada fichero
	for _, t := range l {
		for _, f := range t.rutas {
			if i, e := os.Stat(f); e == nil && os.Remove(f) == nil {
				quitado = true
				quita -= i.Size()
				g.mu.Lock()
				g.ocupa -= i.Size()
				g.techo = t.ms
				g.mu.Unlock()
			}
		}
		if quita <= 0 {
			break
		}
	}
	if quitado { // aunque ahora quepa: lo que se ha quitado no vuelve hasta que se pague lo más viejo, y quien presta el disco tiene que saberlo
		g.avisarLleno(lleno)
	}
	if err = g.cabe(n, false); err == nil {
		return nil
	}
	if ms > 0 { // es de lo más nuevo que hay: de ahí en adelante no cabe
		g.mu.Lock()
		if g.techo == 0 || ms < g.techo {
			g.techo = ms
		}
		g.mu.Unlock()
	}
	return err
}

// cabeCadena mira que las cadenas quepan en la memoria, para que un servidor pequeño no se caiga por hacer un favor. Si no caben se van primero las que puede abrir cualquiera y después las más viejas de las que
// ya están pagadas enteras; y si no queda ninguna de esas, lo que no se guarda es lo nuevo: lo más viejo es lo primero que se va a pagar. Las que puede abrir cualquiera no pasan entre todas de la cuarta parte. Donde hay un puesto hace falta todo lo que haya que pagar, y el tope es de cada
// cuenta que abre (cabeDeLaCuenta).
func (g *Guarda) cabeCadena(k *carrera, r *premios.Registros, n int64) error {
	if _, ajena := g.deAspirante(r); ajena {
		return g.cabeCadenaAjena(k, r, n)
	}
	if !g.prestado() {
		return g.cabeDeLaCuenta(k, r, n)
	}
	if g.l.Cadenas <= 0 {
		return nil
	}
	g.hueco.Lock()
	defer g.hueco.Unlock()
	pagada := func(r *premios.Registros) bool {
		l, _ := g.necesidades()
		return !slices.ContainsFunc(l, func(x Necesidad) bool { return x.Pagada == nil || !x.Pagada(r.Cadena[len(r.Cadena)-1].Ms) })
	}
	type vieja struct {
		k         *carrera
		ms, ocupa int64
		suelta    bool
	}
	var l []vieja
	suelta, sueltas := !g.reservada(r), n
	for _, u := range g.Todas() {
		x := g.carrera(u.Conf.ID)
		if _, ajena := g.deAspirante(u.Registros); x == nil || ajena {
			continue
		}
		i, err := os.Stat(filepath.Join(x.dir, premios.FApuntes))
		if err != nil {
			continue
		}
		n += i.Size()
		de := !g.reservada(u.Registros)
		if de {
			sueltas += i.Size()
		}
		if x != k && (de || pagada(u.Registros)) {
			l = append(l, vieja{x, u.Registros.Cadena[len(u.Registros.Cadena)-1].Ms, i.Size(), de})
		}
	}
	if suelta && sueltas > g.l.Cadenas/4 {
		return errLleno
	}
	if n <= g.l.Cadenas {
		return nil
	}
	if suelta || pagada(r) { // no se quita una vieja para poner otra
		return errLleno
	}
	slices.SortFunc(l, func(a, b vieja) int {
		if a.suelta != b.suelta {
			return cmp.Compare(btoi(b.suelta), btoi(a.suelta))
		}
		return cmp.Compare(a.ms, b.ms)
	})
	for _, x := range l {
		g.mu.Lock()
		g.echar(x.k, "hace falta su memoria")
		g.sobran[x.k.conf.ID] = true
		g.mu.Unlock()
		if n -= x.ocupa; n <= g.l.Cadenas {
			return nil
		}
	}
	return errLleno
}

// cabeDeLaCuenta mira lo que ocupan entre todas las cadenas que abrió la misma cuenta: cada una tiene su tope, pero quien tiene un puesto puede abrir doce. Si no caben se van primero las suyas que ya están pagadas, de la más vieja a la más nueva, y si no basta, no crece ninguna. Siete
// semanas sin pagar de cien equipos, abiertas todas por el mismo, sí caben.
func (g *Guarda) cabeDeLaCuenta(k *carrera, r *premios.Registros, n int64) error {
	quien, _, ok := r.Abrio()
	tope := 3 * g.l.Cadena
	if tope <= 0 || !ok || !g.reservada(r) {
		return nil
	}
	g.hueco.Lock()
	defer g.hueco.Unlock()
	var pagadas []*carrera
	for _, u := range g.Todas() {
		x := g.carrera(u.Conf.ID)
		if q, _, _ := u.Registros.Abrio(); x == nil || q != quien {
			continue
		}
		n += x.ocupaCadena()
		if x != k && g.semanaCerrada(u.Registros) {
			pagadas = append(pagadas, x)
		}
	}
	slices.SortFunc(pagadas, func(a, b *carrera) int { return cmp.Compare(ultimoMs(a.registros()), ultimoMs(b.registros())) })
	for _, x := range pagadas {
		if n <= tope {
			break
		}
		n -= x.ocupaCadena()
		g.mu.Lock()
		g.echar(x, "hace falta su memoria para otra de la misma cuenta")
		g.sobran[x.conf.ID] = true
		g.mu.Unlock()
	}
	if n > tope {
		return fmt.Errorf("%w: las cadenas que ha abierto esa cuenta ya ocupan %d MB", errLleno, tope>>20)
	}
	return nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// yaNoSePaga dice si las cuentas de la semana de una carrera ya se cerraron sin pagarla. De las de la IA de la red se guarda un tiempo todo, por si alguien quiere repetirlas; de las aspirantes, solo las que cobraron.
func (g *Guarda) yaNoSePaga(r *premios.Registros) bool {
	l, _ := g.necesidades()
	ms := r.Cadena[len(r.Cadena)-1].Ms
	if len(l) == 0 || slices.ContainsFunc(l, func(n Necesidad) bool { return n.Pagada == nil || !n.Pagada(ms) }) {
		return false
	}
	c, fin := context.WithTimeout(context.Background(), time.Minute)
	defer fin()
	return g.c.Pagado != nil && g.c.Pagado(c, r.Conf.ID) == ""
}

// limpiar quita lo que ya no hace falta: lo escrito en semanas ya pagadas y las carreras enteras en las que no queda nada por pagar.
func (g *Guarda) limpiar() {
	for _, u := range g.Todas() {
		k := g.carrera(u.Conf.ID)
		cadena := u.Registros.Cadena
		if len(cadena) == 0 || k == nil {
			continue // no puede ser: ninguna se guarda sin su primer apunte
		}
		g.limpiarOtras(k)
		viva := slices.ContainsFunc(cadena, func(e *premios.Apunte) bool { return g.viva(e.Ms) }) || g.viva(cadena[len(cadena)-1].Ms+1)
		if !viva {
			g.mu.Lock()
			g.echar(k, "ya está pagada")
			g.sobran[u.Conf.ID] = true // que no se vuelva a bajar de otro que aún la tenga: se la pasarían unos a otros
			g.pedidas = slices.DeleteFunc(g.pedidas, func(x string) bool { return x == u.Conf.ID })
			g.mu.Unlock()
			continue
		}
		if p, ajena := g.deAspirante(u.Registros); ajena && (!p.SinSaber && !g.reservada(u.Registros) || g.yaNoSePaga(u.Registros)) {
			g.vaciar(k)
			continue
		}
		for i, e := range cadena {
			if g.guarda(k, e.Ms) {
				break // van por orden
			}
			for _, x := range (&premios.Registros{Cadena: cadena[i : i+1]}).Escritos(e.Ms, e.Ms+1) {
				os.Remove(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido))
			}
		}
	}
}

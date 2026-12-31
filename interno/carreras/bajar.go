package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	g    *Guarda
	http *http.Client
	base string
	va   *bajado // lo que se ha bajado de aquí; nil = no se cuenta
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
	g.ultima = g.c.Ahora()
	// Primero, quien ya ha enseñado alguna de las que se pagan, y los demás puestos. Después, los que no se conocen, a los que solo se les pregunta qué
	// tienen y con prisa: así, por muchos que haya y por despacio que contesten, la carrera de verdad no se queda sin copiar.
	var fijos, nuevos []sitio
	if g.c.Mesas != nil {
		for _, u := range limpias(g.c.Mesas(ctx)) {
			if s := (sitio{u, func(ctx context.Context) error { return g.copiar(ctx, fuente{g: g, http: g.mesa, base: u}, "") }}); g.esBuena(u) {
				fijos = append(fijos, s)
			} else {
				nuevos = append(nuevos, s)
			}
		}
	}
	if g.c.Puestos != nil {
		for _, u := range limpias(g.c.Puestos()) {
			fijos = append(fijos, sitio{u, func(ctx context.Context) error { return g.dePuesto(ctx, u, "") }})
		}
	}
	g.preguntar(ctx, fijos, aLaVez, g.l.Vuelta)
	if len(nuevos) > 0 {
		rand.Shuffle(len(nuevos), func(i, j int) { nuevos[i], nuevos[j] = nuevos[j], nuevos[i] })
		plazo := g.l.Tanteo
		if plazo <= 0 {
			plazo = g.l.Vuelta
		}
		c, fin := context.WithTimeout(ctx, g.l.Vuelta) // a los que no dé tiempo, en la próxima
		g.preguntar(c, nuevos, 2*aLaVez, plazo)
		fin()
		g.preguntar(ctx, slices.DeleteFunc(nuevos, func(s sitio) bool { return !g.esBuena(s.url) }), aLaVez, g.l.Vuelta) // con tiempo, lo que les falte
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
	return g.dePuesto(c, base, id)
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
}

// dePuesto baja de otro puesto lo que él tiene y aquí falta: todas sus carreras, o solo una.
func (g *Guarda) dePuesto(ctx context.Context, base, solo string) error {
	h := g.c.HTTP
	if h == nil {
		h = g.mesa
	}
	b, err := fuente{g: g, http: h, base: base}.pedir(ctx, "/v1/carreras", 1<<20)
	if err != nil {
		return err
	}
	var l Lista
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	var fallos []error
	for _, x := range l.Carreras[:min(len(l.Carreras), 4*max(g.l.Carreras, 1))] {
		if !reID.MatchString(x.ID) || solo != "" && x.ID != solo {
			continue
		}
		if err := g.copiar(ctx, fuente{g: g, http: h, base: base + "/v1/carrera/" + x.ID}, x.ID); err != nil && !errors.Is(err, errNoInteresa) {
			fallos = append(fallos, err)
		}
	}
	return errors.Join(fallos...)
}

// copiar trae de un sitio lo que falta de una carrera: la que tenga, o la que se diga. De una que no se conoce se mira antes su primer apunte: de quién sea
// depende si se le hace sitio y cuánto se baja de ella (sitio.go).
func (g *Guarda) copiar(ctx context.Context, f fuente, id string) (err error) {
	reservada := false
	f.va = &bajado{red: g.redDe(f.base)}
	if err := g.aguanta(f.va); err != nil { // se sabe desde dónde contesta: ni se le llama
		return err
	}
	defer func() { g.cargar(f.base, f.va, reservada) }()
	b, err := f.pedir(ctx, "/config", maxAjustes)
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
	k := g.carrera(conf.ID)
	if k == nil {
		e, err := f.primero(ctx, conf)
		if err != nil {
			return err
		}
		if k, err = g.estrenar(f, conf, b, e); err != nil {
			return err
		}
	}
	reservada = g.reservada(k.registros())
	if reservada && id == "" {
		g.apuntarBuena(f.base)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	err = g.alargar(ctx, f, k)
	if !reservada {
		return err
	}
	return errors.Join(err, g.completar(ctx, f, k), g.escritos(ctx, f, k)) // aunque su cadena no valga, puede tener lo que aquí falta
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

// estrenar prepara la carpeta de una carrera nueva, si hay sitio para ella.
func (g *Guarda) estrenar(f fuente, conf premios.Conf, ajustes []byte, primero *premios.Apunte) (*carrera, error) {
	g.estrena.Lock() // de una en una: si no, dos a la vez cogerían el mismo sitio
	defer g.estrena.Unlock()
	if k := g.carrera(conf.ID); k != nil { // mientras tanto la ha traído otro
		return k, nil
	}
	linea := primero.Linea
	r := &premios.Registros{Conf: conf, Cadena: []*premios.Apunte{primero}}
	if err := g.cabe(int64(len(ajustes)+len(linea)), false); err != nil {
		return nil, err
	}
	fuera, err := g.haySitio(r)
	if err != nil {
		return nil, err
	}
	k := &carrera{conf: conf, dir: filepath.Join(g.c.Dir, conf.ID), visto: g.c.Ahora(), hechas: map[string]*Semana{}, malas: map[string]error{}}
	r.Carpeta, k.reg = k.dir, r
	k.hitos = []hito{{1, g.c.Ahora().UnixMilli()}}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range fuera {
		g.echar(x, "hacía falta su sitio")
	}
	if g.l.Carreras > 0 && len(g.por) >= g.l.Carreras {
		return nil, errMuchas
	}
	if err := os.MkdirAll(filepath.Join(k.dir, premios.DRespuestas), 0o755); err != nil {
		return nil, err
	}
	if err := errors.Join(k.anadir(0, [][]byte{linea}), escribir(filepath.Join(k.dir, premios.FAjustes), ajustes)); err != nil { // los ajustes, lo último: sin ellos no hay carrera
		return nil, err
	}
	primero.Linea = nil // está en el disco
	g.por[conf.ID] = k
	g.ocupa += int64(len(ajustes) + len(linea) + 1)
	g.log.Info("carrera nueva", "carrera", conf.ID, "nombre", conf.Nombre, "de", f.base)
	return k, nil
}

// completar baja la ficha del modelo y los ejercicios, si aún no están.
func (g *Guarda) completar(ctx context.Context, f fuente, k *carrera) error {
	for _, x := range []struct {
		fichero, sha string
		max          int64
	}{{premios.FManifiesto, k.conf.Manifiesto, maxFicha}, {premios.FBanco, k.conf.Banco, maxBanco}} {
		ruta := filepath.Join(k.dir, x.fichero)
		if _, err := os.Stat(ruta); err == nil {
			continue
		}
		b, err := f.deBalde(func() ([]byte, error) {
			b, err := f.pedir(ctx, "/"+x.fichero+"?c="+k.conf.ID, x.max)
			if err == nil && sobre.ID(b) != x.sha {
				err = errors.New("el manifiesto o los ejercicios no son los de la carrera")
			}
			return b, err
		})
		if err != nil {
			return err
		}
		if err := g.cabe(int64(len(b)), false); err != nil {
			return err
		}
		if err := escribir(ruta, b); err != nil {
			return err
		}
		g.mu.Lock()
		g.ocupa += int64(len(b))
		g.mu.Unlock()
	}
	return nil
}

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
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.l.Total > 0 && g.ocupa+n > g.l.Total {
		return fmt.Errorf("%w: los registros de las carreras ya ocupan %d MB, que es el tope de este puesto", errLleno, g.ocupa>>20)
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
	b, err := f.pedir(ctx, fmt.Sprintf("/apuntes?desde=%d&c=%s", desde, id), maxRespuesta)
	if err != nil {
		return nil, err
	}
	var x struct {
		Apuntes []json.RawMessage `json:"apuntes"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return nil, errors.New("la cadena no se entiende")
	}
	var l []*premios.Apunte
	for _, y := range x.Apuntes[:min(len(x.Apuntes), porVez)] {
		e, err := premios.LeerSuelto(json.NewDecoder(bytes.NewReader(y)))
		if err != nil {
			return nil, err
		}
		l = append(l, e)
	}
	return l, nil
}

// alargar pone detrás de la cadena los apuntes que falten. Si la del otro se separa de esta, se queda con la buena (rama).
func (g *Guarda) alargar(ctx context.Context, f fuente, k *carrera) error {
	for {
		r := k.registros()
		n := len(r.Cadena)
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
		if err := g.crecer(k, l); err != nil {
			return err
		}
	}
}

// crecer añade unos apuntes a la cadena, primero al disco. Quien tenía la de antes la sigue teniendo entera.
func (g *Guarda) crecer(k *carrera, l []*premios.Apunte) error {
	antes := k.registros()
	r := &premios.Registros{Conf: antes.Conf, Carpeta: antes.Carpeta, Cadena: slices.Clip(antes.Cadena)}
	var ls [][]byte
	var ocupan int64
	for _, e := range l {
		if err := r.Seguir(e); err != nil {
			return fmt.Errorf("la cadena de una carrera no encaja: %w", err)
		}
		ls = append(ls, e.Linea)
		ocupan += int64(len(e.Linea)) + 1
	}
	if err := errors.Join(g.cabe(ocupan, false), g.cabeSuelta(k, r, ocupan)); err != nil {
		return err
	}
	k.ojo.Lock()
	defer k.ojo.Unlock()
	if err := k.anadir(len(antes.Cadena), ls); err != nil {
		return err
	}
	for _, e := range l {
		e.Linea = nil
	}
	k.reg = r
	k.hitos = append(k.hitos, hito{len(r.Cadena), g.c.Ahora().UnixMilli()})
	g.mu.Lock()
	g.ocupa += ocupan
	g.mu.Unlock()
	return nil
}

// escritos baja lo que escribieron los equipos en los pasos que están por pagar.
func (g *Guarda) escritos(ctx context.Context, f fuente, k *carrera) error {
	var quiero []premios.Escrito
	r := k.registros()
	for i, e := range r.Cadena {
		if g.guarda(k, e.Ms) {
			quiero = append(quiero, (&premios.Registros{Conf: r.Conf, Cadena: r.Cadena[i : i+1]}).Escritos(e.Ms, e.Ms+1)...)
		}
	}
	quiero = k.faltan(quiero)
	// Lo más que cabe en un aporte: 256 ejercicios. Cada ficha son menos de ocho letras.
	tope := 1<<20 + 256*k.conf.Respuestas*(8*k.conf.MaxFichas+64)
	fallos := 0
	for _, x := range quiero {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := f.deBalde(func() ([]byte, error) {
			b, err := f.pedir(ctx, "/fichero?ruta="+premios.DRespuestas+"/"+x.Fichero, tope)
			if err == nil && sobre.ID(b) != x.Sha256 {
				err = errors.New("no es lo que dice la cadena")
			}
			return b, err
		})
		if err != nil { // quizá otro sitio sí lo tenga
			if fallos++; fallos >= 5 {
				return fmt.Errorf("lo que escribió %s: %w", x.Aporte, err)
			}
			continue
		}
		if b, err = comprimir(b); err != nil {
			return err
		}
		if err := g.cabe(int64(len(b)), false); err != nil {
			return err
		}
		if err := escribir(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido), b); err != nil {
			return err
		}
		g.mu.Lock()
		g.ocupa += int64(len(b))
		g.mu.Unlock()
	}
	return nil
}

// limpiar quita lo que ya no hace falta: lo escrito en semanas ya pagadas y las carreras enteras en las que no queda nada por pagar.
func (g *Guarda) limpiar() {
	for _, u := range g.Todas() {
		k := g.carrera(u.Conf.ID)
		cadena := u.Registros.Cadena
		if len(cadena) == 0 {
			continue // no puede ser: ninguna se guarda sin su primer apunte
		}
		viva := slices.ContainsFunc(cadena, func(e *premios.Apunte) bool { return g.viva(e.Ms) }) || g.viva(cadena[len(cadena)-1].Ms+1)
		if !viva {
			g.mu.Lock()
			g.echar(k, "ya está pagada")
			g.mu.Unlock()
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

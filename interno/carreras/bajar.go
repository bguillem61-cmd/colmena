package carreras

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	maxAjustes   = 8 << 20
	maxFicha     = 4 << 20   // el manifiesto
	maxBanco     = 256 << 20 // los ejercicios
	maxRespuesta = 32 << 20  // una lista de apuntes
	porVez       = 200       // apuntes que se piden de una vez
	aLaVez       = 6         // sitios a los que se pregunta a la vez
	lento        = 50_000    // bytes por segundo: a quien va más despacio no se le espera
)

var errMuchas = errors.New("este puesto ya guarda todas las carreras que puede")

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
}

func (f fuente) pedir(ctx context.Context, ruta string, max int64) ([]byte, error) {
	if u, err := url.Parse(f.base); err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("esa dirección no vale")
	}
	ctx, fin := context.WithTimeout(ctx, f.g.l.Peticion+time.Duration(max/lento)*time.Second)
	defer fin()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(f.base, "/")+ruta, nil)
	if err != nil {
		return nil, err
	}
	x, err := f.http.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	if x.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("contesta %d", x.StatusCode)
	}
	return leerARitmo(ctx, x.Body, max, f.g.l.Peticion)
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
	var sitios []func(context.Context) error
	if g.c.Mesas != nil {
		for _, u := range limpias(g.c.Mesas(ctx)) {
			sitios = append(sitios, func(ctx context.Context) error { return g.copiar(ctx, fuente{g, g.mesa, u}, "") })
		}
	}
	if g.c.Puestos != nil {
		for _, u := range limpias(g.c.Puestos()) {
			sitios = append(sitios, func(ctx context.Context) error { return g.dePuesto(ctx, u, "") })
		}
	}
	turno := make(chan struct{}, aLaVez)
	var w sync.WaitGroup
	for _, f := range sitios {
		w.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			c, fin := context.WithTimeout(ctx, g.l.Vuelta)
			defer fin()
			if err := f(c); err != nil && !errors.Is(err, errNoInteresa) {
				g.log.Debug("un sitio no da una carrera", "error", err)
			}
		})
	}
	w.Wait()
	if ctx.Err() == nil {
		g.mu.Lock()
		g.mirado = g.ultima.UnixMilli()
		g.mu.Unlock()
	}
	g.limpiar()
	g.medir()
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
	return g.copiar(ctx, fuente{g, clienteDeMesas(true), fmt.Sprintf("http://127.0.0.1:%d", puerto)}, id)
}

// DePuesto baja ahora mismo una carrera de otro puesto: cuando dice que a unas cuentas les falta algo que él tiene.
func (g *Guarda) DePuesto(ctx context.Context, base, id string) error {
	c, fin := context.WithTimeout(ctx, g.l.Vuelta)
	defer fin()
	return g.dePuesto(c, base, id)
}

// Lista es lo que contesta un puesto a «GET /v1/carreras».
type Lista struct {
	Carreras []EnLista `json:"carreras"`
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
	b, err := fuente{g, h, base}.pedir(ctx, "/v1/carreras", 1<<20)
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
		if err := g.copiar(ctx, fuente{g, h, base + "/v1/carrera/" + x.ID}, x.ID); err != nil && !errors.Is(err, errNoInteresa) {
			fallos = append(fallos, err)
		}
	}
	return errors.Join(fallos...)
}

// copiar trae de un sitio lo que falta de una carrera: la que tenga, o la que se diga.
func (g *Guarda) copiar(ctx context.Context, f fuente, id string) error {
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
	k, err := g.estrenar(ctx, f, conf, b)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return errors.Join(g.alargar(ctx, f, k), g.escritos(ctx, f, k)) // aunque su cadena no valga, puede tener lo que aquí falta
}

// estrenar prepara la carpeta de una carrera nueva, con sus ejercicios, si cabe.
func (g *Guarda) estrenar(ctx context.Context, f fuente, conf premios.Conf, ajustes []byte) (*carrera, error) {
	if k := g.carrera(conf.ID); k != nil {
		return k, nil
	}
	if err := g.cabe(int64(len(ajustes)), true); err != nil {
		return nil, err
	}
	man, err := f.pedir(ctx, "/"+premios.FManifiesto+"?c="+conf.ID, maxFicha)
	if err != nil {
		return nil, err
	}
	banco, err := f.pedir(ctx, "/"+premios.FBanco+"?c="+conf.ID, maxBanco)
	if err != nil {
		return nil, err
	}
	if sobre.ID(man) != conf.Manifiesto || sobre.ID(banco) != conf.Banco {
		return nil, errors.New("el manifiesto o los ejercicios no son los de la carrera")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if k := g.por[conf.ID]; k != nil { // mientras tanto la ha traído otro
		return k, nil
	}
	if g.l.Carreras > 0 && len(g.por) >= g.l.Carreras {
		return nil, errMuchas
	}
	k := &carrera{conf: conf, dir: filepath.Join(g.c.Dir, conf.ID), hechas: map[string]*Semana{}, malas: map[string]error{}}
	k.reg = &premios.Registros{Conf: conf, Carpeta: k.dir}
	if err := os.MkdirAll(filepath.Join(k.dir, premios.DRespuestas), 0o755); err != nil {
		return nil, err
	}
	for n, b := range map[string][]byte{premios.FManifiesto: man, premios.FBanco: banco} {
		if err := escribir(filepath.Join(k.dir, n), b); err != nil {
			return nil, err
		}
	}
	if err := escribir(filepath.Join(k.dir, premios.FAjustes), ajustes); err != nil { // el último: sin él no hay carrera
		return nil, err
	}
	g.por[conf.ID] = k
	g.ocupa += int64(len(man) + len(banco) + len(ajustes))
	g.log.Info("carrera nueva", "carrera", conf.ID, "nombre", conf.Nombre, "de", f.base)
	return k, nil
}

// cabe dice si hay sitio para n bytes más, o para otra carrera.
func (g *Guarda) cabe(n int64, otra bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.l.Total > 0 && g.ocupa+n > g.l.Total {
		return fmt.Errorf("los registros de las carreras ya ocupan %d MB, que es el tope de este puesto", g.ocupa>>20)
	}
	if n, err := descarga.Libre(g.c.Dir); err == nil && g.l.Libre > 0 && int64(min(n, 1<<62)) < g.l.Libre {
		return fmt.Errorf("al disco de este puesto le quedan %d MB: no guarda más registros de carreras", n>>20)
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
		Apuntes []struct {
			C string `json:"c"`
			F string `json:"f"`
			T string `json:"t"`
		} `json:"apuntes"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return nil, errors.New("la cadena no se entiende")
	}
	var l []*premios.Apunte
	for _, y := range x.Apuntes[:min(len(x.Apuntes), porVez)] {
		n, _ := json.Marshal(y) // por orden de nombre, como los escribe la mesa
		e, err := premios.LeerApunte(n)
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
	if err := g.cabe(ocupan, false); err != nil {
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
		if g.viva(e.Ms) {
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
		b, err := f.pedir(ctx, "/fichero?ruta="+premios.DRespuestas+"/"+x.Fichero, tope)
		if err == nil && sobre.ID(b) != x.Sha256 {
			err = errors.New("no es lo que dice la cadena")
		}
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
		viva := len(cadena) == 0 || slices.ContainsFunc(cadena, func(e *premios.Apunte) bool { return g.viva(e.Ms) }) || g.viva(cadena[len(cadena)-1].Ms+1)
		if !viva {
			g.mu.Lock()
			delete(g.por, u.Conf.ID)
			g.mu.Unlock()
			k.mu.Lock()
			os.RemoveAll(k.dir)
			k.mu.Unlock()
			g.log.Info("carrera ya pagada: quito sus registros", "carrera", u.Conf.ID)
			continue
		}
		for i, e := range cadena {
			if g.viva(e.Ms) {
				break // van por orden
			}
			for _, x := range (&premios.Registros{Cadena: cadena[i : i+1]}).Escritos(e.Ms, e.Ms+1) {
				os.Remove(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido))
			}
		}
	}
}

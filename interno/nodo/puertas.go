package nodo

import (
	"context"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
)

// Cada nodo mantiene tres puertas: la que mejor ha funcionado, otra al azar y una tercera que cambia
// cada media hora. Un equipo que contesta usa todas, porque una pregunta puede entrar por cualquiera.
const (
	puertasNormales = 3
	puertasMaximas  = 8
	cadaCambio      = 30 * time.Minute
	cadaSaludo      = 5 * time.Minute
)

type vistaPuerta struct {
	url      string
	dir      string // quién firma sus saludos
	activa   bool
	fallos   int
	descansa time.Time // no se vuelve a probar antes
	desde    time.Time // activa desde
	saludada time.Time
	desfase  time.Duration
	conHora  bool
}

type puertas struct {
	n       *Nodo
	max     int
	mu      sync.Mutex
	v       []*vistaPuerta
	cambio  time.Time
	mediana time.Duration
	hora    chan struct{} // cerrado cuando alguna puerta ha dicho la hora
	unaHora sync.Once
	fecha   bool // los certificados de las puertas parecen caducados: lo normal es que la fecha de aquí esté mal
	// última vez que se miró el Registro
	anunciadas time.Time
	avisar     chan struct{}
}

func nuevasPuertas(n *Nodo) *puertas {
	p := &puertas{n: n, max: puertasNormales, avisar: make(chan struct{}, 1), hora: make(chan struct{})}
	if n.c.Contesta {
		p.max = puertasMaximas
	}
	vistas := map[string]bool{}
	for _, u := range n.c.Red.Puertas {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u != "" && !vistas[u] {
			vistas[u] = true
			p.v = append(p.v, &vistaPuerta{url: u})
		}
	}
	return p
}

func (p *puertas) desfase() time.Duration { p.mu.Lock(); defer p.mu.Unlock(); return p.mediana }

func (p *puertas) fechaMala() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.fecha }

// sabeHora dice si alguna puerta ha dicho ya la hora. Hasta entonces solo hay la de este ordenador.
func (p *puertas) sabeHora() bool {
	select {
	case <-p.hora:
		return true
	default:
		return false
	}
}

// mejor da la puerta principal y cuántas funcionan.
func (p *puertas) mejor() (string, int) {
	l := p.lista()
	if len(l) == 0 {
		return "", 0
	}
	return l[0], len(l)
}

// lista de puertas activas, la más probada primero.
func (p *puertas) lista() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var a []*vistaPuerta
	for _, x := range p.v {
		if x.activa {
			a = append(a, x)
		}
	}
	slices.SortStableFunc(a, func(x, y *vistaPuerta) int {
		if x.fallos != y.fallos {
			return x.fallos - y.fallos
		}
		return x.desde.Compare(y.desde)
	})
	r := make([]string, len(a))
	for i, x := range a {
		r[i] = x.url
	}
	return r
}

// todas las que se pueden probar: primero las activas y después el resto.
func (p *puertas) todas() []string {
	r := p.lista()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.v {
		if !x.activa {
			r = append(r, x.url)
		}
	}
	return r
}

func (p *puertas) de(url string) *vistaPuerta {
	for _, x := range p.v {
		if x.url == url {
			return x
		}
	}
	return nil
}

func (p *puertas) bien(url string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x := p.de(url); x != nil {
		x.fallos = 0
	}
}

// mal apunta un fallo de conexión. Con dos seguidos se deja descansar y se busca otra.
func (p *puertas) mal(url string) {
	p.mu.Lock()
	x := p.de(url)
	if x == nil {
		p.mu.Unlock()
		return
	}
	x.fallos++
	if x.fallos >= 2 {
		if x.activa {
			p.n.reg.Info("una puerta no contesta; uso otras", "puerta", url)
		}
		x.activa = false
		x.descansa = p.n.rel.Ahora().Add(p.retraso(x.fallos))
	}
	p.mu.Unlock()
	select {
	case p.avisar <- struct{}{}:
	default:
	}
}

// retraso al azar que se dobla hasta 5 minutos: así no vuelven todos los nodos a la vez.
func (p *puertas) retraso(fallos int) time.Duration {
	base, tope := 15*time.Second, 5*time.Minute
	switch {
	case p.n.c.Red.Perfil.Nombre == "local":
		base, tope = time.Second, 3*time.Second
	case p.n.c.Contesta: // son pocos y hay personas esperando: vuelven enseguida
		base, tope = 2*time.Second, 10*time.Second
	}
	d := min(base<<min(max(fallos-2, 0), 6), tope)
	return d/2 + rand.N(d)
}

// cuidar mantiene el número de puertas, sus saludos firmados y la hora.
func (p *puertas) cuidar(ctx context.Context) {
	for ctx.Err() == nil {
		p.revisar(ctx)
		d := 10 * time.Second
		if len(p.lista()) == 0 || p.n.c.Contesta || p.n.c.Red.Perfil.Nombre == "local" {
			d = 2 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-p.avisar:
			p.n.dormir(ctx, 200*time.Millisecond)
		case <-p.n.rel.Espera(d):
		}
	}
}

func (p *puertas) revisar(ctx context.Context) {
	p.buscarMas(ctx)
	ahora := p.n.rel.Ahora()
	p.mu.Lock()
	var saludar []*vistaPuerta
	activas := 0
	dirs := map[string]bool{}
	for _, x := range p.v {
		if x.activa {
			activas++
			dirs[x.dir] = true
			// Con la hora que enseña el ordenador: si alguien la cambia, se vuelve a preguntar enseguida.
			if d := ahora.Round(0).Sub(x.saludada); d < 0 || d > cadaSaludo {
				saludar = append(saludar, x)
			}
		}
	}
	// La tercera cambia cada media hora si hay de sobra.
	if activas >= p.max && len(p.v) > p.max && ahora.Sub(p.cambio) > cadaCambio {
		if !p.cambio.IsZero() {
			ult := (*vistaPuerta)(nil)
			for _, x := range p.v {
				if x.activa && (ult == nil || x.desde.After(ult.desde)) {
					ult = x
				}
			}
			ult.activa, ult.descansa = false, ahora.Add(cadaCambio)
			activas--
		}
		p.cambio = ahora
	}
	var candidatas []*vistaPuerta
	if activas < p.max {
		for _, i := range rand.Perm(len(p.v)) {
			if x := p.v[i]; !x.activa && ahora.After(x.descansa) {
				candidatas = append(candidatas, x)
			}
		}
		if activas == 0 && len(candidatas) == 0 { // sin nadie más, se insiste con todas
			candidatas = append(candidatas, p.v...)
		}
	}
	p.mu.Unlock()

	type res struct {
		x   *vistaPuerta
		s   enlace.Saludo
		err error
	}
	c := make(chan res)
	uno := func(x *vistaPuerta) {
		cx, fin := context.WithTimeout(ctx, 8*time.Second)
		defer fin()
		s, err := enlace.Hola(cx, p.n.http, x.url, p.n.red, p.n.rel.Ahora)
		if !s.SuNombre { // si repite el saludo de otra puerta, no cuenta como ella: dejaríamos de usar la buena
			s.Dir = x.url
		}
		c <- res{x, s, err}
	}
	falta := p.max - activas
	juntas := append(slices.Clone(saludar), candidatas...)
	for _, x := range juntas {
		go uno(x)
	}
	for range juntas {
		r := <-c
		ahora = p.n.rel.Ahora()
		p.mu.Lock()
		if r.err != nil {
			var c x509.CertificateInvalidError
			p.fecha = p.fecha || errors.As(r.err, &c) && c.Reason == x509.Expired
			r.x.fallos++
			if r.x.fallos >= 2 || !r.x.activa {
				r.x.activa = false
				r.x.descansa = ahora.Add(p.retraso(r.x.fallos))
			}
			p.mu.Unlock()
			if ctx.Err() == nil {
				p.n.reg.Debug("saludo fallido", "puerta", r.x.url, "error", r.err)
			}
			continue
		}
		r.x.saludada, r.x.desfase, r.x.conHora, r.x.fallos, r.x.dir = ahora.Round(0), r.s.Desfase, true, 0, r.s.Dir
		switch {
		case r.x.activa:
		case falta > 0 && !dirs[r.s.Dir]: // dos direcciones de la misma puerta cuentan como una
			r.x.activa, r.x.desde = true, ahora
			dirs[r.s.Dir] = true
			falta--
		default: // funciona, pero no hace falta ahora
			r.x.descansa = ahora.Add(cadaSaludo)
		}
		p.mu.Unlock()
	}
	p.ponerHora()
}

// ponerHora usa la mediana de lo que dicen las puertas: una sola que mienta no cambia nada.
func (p *puertas) ponerHora() {
	p.mu.Lock()
	defer p.mu.Unlock()
	var d []time.Duration
	for _, x := range p.v {
		if x.activa && x.conHora {
			d = append(d, x.desfase)
		}
	}
	if len(d) == 0 {
		return
	}
	slices.Sort(d)
	m := d[(len(d)-1)/2]
	if m.Abs() < time.Second { // la propia medida tiene ese error
		m = 0
	}
	p.mediana, p.fecha = m, false
	p.unaHora.Do(func() { close(p.hora) })
}

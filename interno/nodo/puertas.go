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
// cada media hora. Un equipo que contesta usa más, porque una pregunta puede entrar por cualquiera.
//
// Cualquiera puede anunciar cientos de puertas. Para que no ocupen todos los sitios de un equipo que contesta, las de red.json y las que
// apunta la persona tienen los suyos, y las demás unos pocos más: ahí se queda la que trae preguntas y las otras van rotando. Si las de
// siempre desaparecen, su sitio pasa a las demás.
const (
	puertasNormales  = 3
	puertasMaximas   = 8 // de un equipo que contesta: las fijas, o las demás si faltan
	puertasDeOtros   = 4 // las que siempre quedan para las demás
	candidatasALaVez = 30
	cadaCambio       = 30 * time.Minute
	cadaSaludo       = 5 * time.Minute
)

type vistaPuerta struct {
	fija     bool      // de red.json o apuntada por la persona
	sirvio   time.Time // última pregunta que trajo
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
	probadas   bool // ya se ha intentado con las que se sabían al empezar
	buscando   bool
	avisar     chan struct{}
}

func nuevasPuertas(n *Nodo) *puertas {
	p := &puertas{n: n, max: puertasNormales, avisar: make(chan struct{}, 1), hora: make(chan struct{})}
	if n.c.Contesta {
		p.max = puertasMaximas
	}
	vistas := map[string]bool{}
	for _, u := range slices.Concat(n.c.Red.Puertas, n.c.OtrasPuertas) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u != "" && !vistas[u] {
			vistas[u] = true
			p.v = append(p.v, &vistaPuerta{url: u, fija: true})
		}
	}
	if !n.c.Contesta {
		for _, u := range enlace.PuertasVistas(n.c.Datos, n.c.Red.Perfil.Nombre == "local") { // las que ya le contestaron otro día
			if !vistas[u] {
				vistas[u] = true
				p.v = append(p.v, &vistaPuerta{url: u})
			}
		}
	}
	return p
}

// fija dice si una puerta es de red.json o la ha apuntado la persona.
func (p *puertas) fija(url string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	x := p.de(url)
	return x != nil && x.fija
}

// sirve apunta que una puerta ha traído una pregunta: mientras las traiga, conserva su sitio.
func (p *puertas) sirve(url string) {
	p.bien(url)
	p.mu.Lock()
	defer p.mu.Unlock()
	if x := p.de(url); x != nil {
		x.sirvio = p.n.rel.Ahora()
	}
}

// sitios que quedan para las fijas y para las demás en un equipo que contesta. Si las demás tienen de más, porque ha vuelto alguna fija, se
// sueltan las que menos sirven. Con mu tomado.
func (p *puertas) sitios(ahora time.Time) (fijas, otras int) {
	f, o := 0, 0
	for _, x := range p.v {
		if x.activa && x.fija {
			f++
		} else if x.activa {
			o++
		}
	}
	tope := max(puertasDeOtros, puertasMaximas-f)
	for ; o > tope; o-- {
		p.soltarPeor(ahora)
	}
	return puertasMaximas - f, tope - o
}

// soltarPeor deja descansar, de las que no son fijas, la que hace más que no trae preguntas; entre las que nunca han traído, la más vieja.
func (p *puertas) soltarPeor(ahora time.Time) {
	var peor *vistaPuerta
	for _, x := range p.v {
		if x.activa && !x.fija && (peor == nil || x.sirvio.Before(peor.sirvio) || x.sirvio.Equal(peor.sirvio) && x.desde.Before(peor.desde)) {
			peor = x
		}
	}
	if peor != nil {
		peor.activa, peor.descansa = false, ahora.Add(cadaCambio)
	}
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
	contesta := p.n.c.Contesta
	falta := map[bool]int{} // por clase de puerta; quien no contesta a personas no distingue
	clase := func(x *vistaPuerta) bool { return !contesta || x.fija }
	if contesta {
		falta[true], falta[false] = p.sitios(ahora)
		esperan := slices.ContainsFunc(p.v, func(x *vistaPuerta) bool { return !x.activa && !x.fija && ahora.After(x.descansa) })
		if falta[false] <= 0 && esperan && ahora.Sub(p.cambio) > cadaCambio {
			if !p.cambio.IsZero() {
				p.soltarPeor(ahora)
				falta[false]++
			}
			p.cambio = ahora
		}
	}
	// La tercera cambia cada media hora si hay de sobra.
	if !contesta && activas >= p.max && len(p.v) > p.max && ahora.Sub(p.cambio) > cadaCambio {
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
	if !contesta {
		falta[true] = p.max - activas
	}
	var candidatas []*vistaPuerta
	for _, i := range rand.Perm(len(p.v)) {
		if x := p.v[i]; !x.activa && ahora.After(x.descansa) && falta[clase(x)] > 0 {
			candidatas = append(candidatas, x)
		}
	}
	if activas == 0 && len(candidatas) == 0 { // sin nadie más, se insiste con todas
		candidatas = append(candidatas, p.v...)
	}
	slices.SortStableFunc(candidatas, func(a, b *vistaPuerta) int {
		switch {
		case a.fija == b.fija:
			return a.fallos - b.fallos // antes las que no se han probado: las que no contestan vuelven a estar disponibles enseguida
		case a.fija:
			return -1
		}
		return 1
	})
	candidatas = candidatas[:min(len(candidatas), candidatasALaVez)]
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
	juntas := append(slices.Clone(saludar), candidatas...)
	for _, x := range juntas {
		go uno(x)
	}
	var bien []string
	for range juntas {
		r := <-c
		ahora = p.n.rel.Ahora()
		if r.err == nil {
			bien = append(bien, r.x.url)
		}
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
		case falta[clase(r.x)] > 0 && !dirs[r.s.Dir]: // dos direcciones de la misma puerta cuentan como una
			r.x.activa, r.x.desde = true, ahora
			dirs[r.s.Dir] = true
			falta[clase(r.x)]--
		default: // funciona, pero no hace falta ahora
			r.x.descansa = ahora.Add(cadaSaludo)
		}
		p.mu.Unlock()
	}
	if err := enlace.ApuntarVistas(p.n.c.Datos, ahora.Unix(), bien...); err != nil {
		p.n.reg.Debug("no puedo recordar las puertas que contestan", "error", err)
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

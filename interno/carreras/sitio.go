package carreras

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http/httptrace"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"colmena/interno/premios"
)

// Quién tiene sitio. Cualquiera puede inventarse carreras y enseñarlas: sus ajustes no cuestan nada, y un paso firmado por él mismo, tampoco. Si todas
// valieran lo mismo, ocho vacías llenarían un puesto y la de verdad no cabría: nadie cobraría por enseñar. Lo que no se puede inventar es que el primer
// paso lo cerrara uno de los nueve puestos. Esas tienen sitio reservado y pueden echar a las otras. También la de una nota aprobada, y la que nombre una
// propuesta de cuentas. Que una siga a otra ya pagada no basta: eso lo puede decir cualquiera, porque la huella de la otra es pública.
//
// De las demás solo se guarda la cadena, por si después se examina lo que enseñaron, y pocas; pasada una hora dejan el sitio a otra que lo quiera. Los
// ejercicios y lo que escribieron los equipos, que es lo que ocupa, solo se bajan de las que tienen su sitio.

const (
	echada     = ".echada-" // en el nombre de una carpeta que se está borrando
	maxPedidas = 8
	maxBuenas  = 200
	maxGastos  = 5000
)

// Pide reserva el sitio de una carrera aunque no la abriera un puesto: porque una nota aprobada habla de ella, o porque la nombra una propuesta de cuentas.
func (g *Guarda) Pide(id string) {
	if !reID.MatchString(id) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pedidas = append(slices.DeleteFunc(g.pedidas, func(x string) bool { return x == id }), id)
	g.pedidas = g.pedidas[max(0, len(g.pedidas)-maxPedidas):]
}

// reservada dice si una carrera tiene su sitio, con la cadena que se conoce.
func (g *Guarda) reservada(r *premios.Registros) bool {
	if len(r.Cadena) == 0 {
		return false
	}
	g.mu.Lock()
	pedida := slices.Contains(g.pedidas, r.Conf.ID)
	g.mu.Unlock()
	return pedida || g.c.Reservada == nil || g.c.Reservada(r)
}

// haySitio dice si cabe una carrera nueva y a cuáles hay que echar para que quepa.
func (g *Guarda) haySitio(r *premios.Registros) (fuera []*carrera, err error) {
	g.mu.Lock()
	l := make([]*carrera, 0, len(g.por))
	for _, k := range g.por {
		l = append(l, k)
	}
	g.mu.Unlock()
	var sueltas []*carrera
	suyas := 0
	quien, _, _ := r.Abrio()
	for _, k := range l {
		x := k.registros()
		if !g.reservada(x) {
			sueltas = append(sueltas, k)
		} else if q, _, ok := x.Abrio(); ok && q == quien {
			suyas++
		}
	}
	slices.SortFunc(sueltas, func(a, b *carrera) int { return a.visto.Compare(b.visto) })
	llena := g.l.Carreras > 0 && len(l) >= g.l.Carreras
	switch {
	case g.reservada(r):
		if g.l.Seguidas > 0 && suyas >= g.l.Seguidas {
			return nil, fmt.Errorf("%w: la misma cuenta ha abierto ya %d", errMuchas, suyas)
		}
		if llena && len(sueltas) == 0 {
			return nil, errMuchas
		}
		if llena {
			return sueltas[:1], nil
		}
	case llena || len(sueltas) >= g.l.Sueltas:
		if len(sueltas) == 0 || g.c.Ahora().Sub(sueltas[0].visto) < g.c.Dia/24 {
			return nil, errMuchas
		}
		return sueltas[:1], nil
	}
	return nil, nil
}

// echar quita una carrera. Con g.mu tomado. Quien estuviera copiándola ve que su carpeta ya no está y lo deja: no se le espera.
func (g *Guarda) echar(k *carrera, por string) {
	if g.por[k.conf.ID] != k {
		return
	}
	delete(g.por, k.conf.ID)
	g.log.Info("quito los registros de una carrera", "carrera", k.conf.ID, "motivo", por)
	fuera := fmt.Sprintf("%s%s%08x", k.dir, echada, rand.Uint32())
	if os.Rename(k.dir, fuera) != nil {
		fuera = k.dir
	}
	os.RemoveAll(fuera)
}

// cabeSuelta: de una carrera sin sitio reservado se guarda la cadena, y hasta un tope.
func (g *Guarda) cabeSuelta(k *carrera, r *premios.Registros, n int64) error {
	if g.l.Suelta <= 0 || g.reservada(r) {
		return nil
	}
	if i, err := os.Stat(filepath.Join(k.dir, premios.FApuntes)); err == nil && i.Size()+n > g.l.Suelta {
		return errors.New("la cadena de esa carrera es demasiado larga para guardarla sin que la haya abierto un puesto")
	}
	return nil
}

// --- Con quién se pierde el tiempo ---

// esBuena dice si esa dirección ha enseñado hace poco alguna carrera de las que tienen su sitio.
func (g *Guarda) esBuena(u string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.buenas[u]
	return ok && g.c.Ahora().Sub(t) < g.c.Dia
}

func (g *Guarda) apuntarBuena(u string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.buenas) >= maxBuenas {
		for k, t := range g.buenas {
			if g.c.Ahora().Sub(t) >= g.c.Dia || len(g.buenas) >= maxBuenas {
				delete(g.buenas, k)
			}
		}
	}
	g.buenas[u] = g.c.Ahora()
}

// bajado es lo que se lleva leído de un sitio en una visita, y cuánto de eso no era lo que tenía que ser.
type bajado struct {
	red           string // desde qué red contesta: se sabe al conectar, y no se le puede mentir con otro nombre
	total, enVano int64
}

func (b *bajado) oir(ctx context.Context) context.Context {
	if b == nil {
		return ctx
	}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		s := i.Conn.RemoteAddr().String()
		if ap, err := netip.ParseAddrPort(s); err == nil && !ap.Addr().IsLoopback() { // en las pruebas, cada puerto de esta máquina es un sitio distinto
			a := ap.Addr().Unmap()
			n := 48
			if a.Is4() {
				n = 24
			}
			p, _ := a.Prefix(n)
			s = p.String()
		}
		b.red = s
	}})
}

type contado struct {
	r io.Reader
	n *int64
}

func (c contado) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

func (b *bajado) contar(r io.Reader) io.Reader {
	if b == nil {
		return r
	}
	return contado{r, &b.total}
}

// deBalde hace una petición y, si sale mal o no es lo que tenía que ser, apunta lo bajado como tiempo perdido.
func (f fuente) deBalde(pedir func() ([]byte, error)) ([]byte, error) {
	if f.va == nil {
		return pedir()
	}
	antes := f.va.total
	b, err := pedir()
	if err != nil {
		f.va.enVano += f.va.total - antes
	}
	return b, err
}

type gasto struct {
	desde time.Time
	bytes int64
}

var errBasta = errors.New("de esa red ya se ha bajado hoy demasiado que no servía")

func (g *Guarda) redDe(base string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.redes[base]
}

// aguanta dice si todavía se puede bajar algo de ahí.
func (g *Guarda) aguanta(b *bajado) error {
	if b == nil || g.l.EnBalde <= 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if x := g.gastos[b.red]; x != nil && g.c.Ahora().Sub(x.desde) < g.c.Dia && x.bytes >= g.l.EnBalde {
		return errBasta
	}
	return nil
}

// cargar apunta a esa red lo que se ha bajado en balde: todo, si la carrera no tiene su sitio; si lo tiene, solo lo que no era lo que decía.
func (g *Guarda) cargar(base string, b *bajado, reservada bool) {
	if b.red != "" && g.l.EnBalde > 0 {
		g.mu.Lock()
		if len(g.redes) >= maxGastos {
			clear(g.redes)
		}
		g.redes[base] = b.red
		g.mu.Unlock()
	}
	n := b.total
	if reservada {
		n = b.enVano
	}
	if n == 0 || b.red == "" || g.l.EnBalde <= 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.gastos[b.red]
	if x == nil || g.c.Ahora().Sub(x.desde) >= g.c.Dia {
		if len(g.gastos) >= maxGastos {
			clear(g.gastos)
		}
		x = &gasto{desde: g.c.Ahora()}
		g.gastos[b.red] = x
	}
	x.bytes += n
}

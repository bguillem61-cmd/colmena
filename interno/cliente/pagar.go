package cliente

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cartera"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

// Pagador gasta las monedas de una cuenta en ir antes en la cola. Firma cada pregunta antes de enviarla
// y, cuando acaba la respuesta, un vale por las fichas que de verdad tuvo. Lo gastado no compra otra
// cosa: la respuesta y la IA son las mismas que sin pagar.
type Pagador struct {
	red     perfil.Red
	liq     string
	clave   *ecdsa.PrivateKey
	cuenta  string
	puertas func() []string  // las que se conocen ahora, por el orden en que conviene probarlas
	sil     *sillas.Seguidor // quién ocupa cada puesto: con él se comprueban los acuses de los vales
	http    *http.Client
	Ahora   func() time.Time // reloj de este ordenador
	Avisar  func(string)     // cómo ha ido cada vale, sin textos de nadie; puede ser nil

	mu      sync.Mutex
	desfase time.Duration // hora de la red menos la de este ordenador
	medido  time.Time
	envios  sync.WaitGroup
}

// NuevoPagador parte solo de las puertas de red.json. ConPuertas le da otras.
func NuevoPagador(red perfil.Red, clave *ecdsa.PrivateKey) (*Pagador, error) {
	if clave == nil {
		return nil, errors.New("falta la clave de la cuenta que paga")
	}
	p := &Pagador{red: red, liq: strings.ToLower(red.Contratos.Liquidador), clave: clave, cuenta: sobre.Dir(crypto.PubkeyToAddress(clave.PublicKey)),
		http: enlace.NuevoHTTP(red.Perfil.Nombre == "local"), Ahora: time.Now}
	var l []string
	for _, u := range red.Puertas {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" && !slices.Contains(l, u) {
			l = append(l, u)
		}
	}
	p.puertas = func() []string {
		r := slices.Clone(l)
		rand.Shuffle(len(r), func(i, j int) { r[i], r[j] = r[j], r[i] })
		return r
	}
	var err error
	if p.sil, err = sillas.Nuevo(sillas.Config{Red: red, Cadena: sillas.AbrirPerezosa(red), SoloHistoria: true}); err != nil {
		return nil, err
	}
	return p, nil
}

// ConPuertas dice de dónde salen las puertas: contestadores.Guia.Puertas sigue sabiendo alguna aunque falten las de red.json.
func (p *Pagador) ConPuertas(f func() []string) *Pagador { p.puertas = f; return p }

// ConHTTP cambia el cliente HTTP.
func (p *Pagador) ConHTTP(h *http.Client) *Pagador { p.http = h; return p }

// Cuenta que paga, en minúsculas.
func (p *Pagador) Cuenta() string { return p.cuenta }

// hora de la red: la mediana de lo que dicen tres puertas. El reloj de una persona puede ir mal, y con un
// turno equivocado el vale no se admitiría.
func (p *Pagador) hora(ctx context.Context) time.Time {
	p.mu.Lock()
	medido := p.medido
	p.mu.Unlock()
	if medido.IsZero() || p.Ahora().Sub(medido).Abs() > 10*time.Minute {
		ctx, fin := context.WithTimeout(ctx, 3*time.Second)
		defer fin()
		var mu sync.Mutex
		var g sync.WaitGroup
		var l []time.Duration
		us := p.unas()
		for _, u := range us[:min(3, len(us))] {
			g.Go(func() {
				if s, err := enlace.Hola(ctx, p.http, u, p.liq, p.Ahora); err == nil {
					mu.Lock()
					l = append(l, s.Desfase)
					mu.Unlock()
				}
			})
		}
		g.Wait()
		if len(l) > 0 {
			slices.Sort(l)
			d := l[(len(l)-1)/2]
			if d.Abs() < time.Second { // la propia medida tiene ese error
				d = 0
			}
			p.mu.Lock()
			p.desfase, p.medido = d, p.Ahora()
			p.mu.Unlock()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Ahora().Add(p.desfase)
}

// unas pocas puertas: con cientos conocidas, insistir por todas no llegaría a tiempo de nada.
func (p *Pagador) unas() []string {
	l := p.puertas()
	return l[:min(len(l), 12)]
}

// Firmar acepta pagar una pregunta. Devuelve también el turno en el que se hace: irá en su vale.
func (p *Pagador) Firmar(ctx context.Context, id, nodo string) (enlace.Paga, uint64, error) {
	if !enlace.EsID(id) || !enlace.EsDir(strings.ToLower(nodo)) {
		return enlace.Paga{}, 0, errors.New("pregunta o equipo mal escritos")
	}
	f, err := sobre.FirmarTexto(p.clave, enlace.TextoPaga(p.liq, id, nodo))
	if err != nil {
		return enlace.Paga{}, 0, err
	}
	t := sorteo.TurnoDe(azar.Ronda(p.hora(ctx).Unix()), p.red.Perfil.RondasTurno)
	return enlace.Paga{Cuenta: p.cuenta, Firma: f}, t, nil
}

// Vale reconoce las fichas de una respuesta.
func (p *Pagador) Vale(id, nodo string, turno uint64, fichas int) (tipos.Sobre, error) {
	if fichas < 1 || fichas > tipos.MaxFichas {
		return tipos.Sobre{}, fmt.Errorf("una respuesta tiene entre 1 y %d fichas, no %d", tipos.MaxFichas, fichas)
	}
	if !enlace.EsID(id) || !enlace.EsDir(strings.ToLower(nodo)) || turno == 0 {
		return tipos.Sobre{}, errors.New("vale con datos imposibles")
	}
	return sobre.Cerrar(p.clave, tipos.TVale, tipos.Vale{V: 1, Red: p.liq, Turno: turno, Cuenta: p.cuenta, Nodo: strings.ToLower(nodo), Pregunta: id, Fichas: int64(fichas)})
}

// Entregar lleva un vale a los puestos por cualquier puerta e insiste hasta que lo guardan seis. Se rinde
// cuando pasa su plazo: tres turnos desde la pregunta.
func (p *Pagador) Entregar(ctx context.Context, s tipos.Sobre) error {
	var v tipos.Vale
	a, err := sobre.AbrirEn(s, tipos.TVale, &v)
	if err != nil {
		return err
	}
	p.sil.Reciente(ctx, time.Minute)
	ac := &enlace.Acuses{Red: p.liq, T: tipos.TVale, ID: a.ID, Puestos: p.sil}
	limite := time.Unix(sorteo.InicioTurno(v.Turno+1+libro.TurnosVale, p.red.Perfil.RondasTurno)+libro.MargenEntrega, 0)
	puertas := p.unas()
	ultimo := errors.New("ninguna puerta contesta")
	if len(puertas) == 0 {
		return ultimo
	}
	pausa := 300 * time.Millisecond
	for i := 0; ; i++ {
		u := puertas[i%len(puertas)]
		var r enlace.RespuestaObjeto
		c, fin := context.WithTimeout(ctx, 12*time.Second)
		_, err := enlace.Pedir(c, p.http, http.MethodPost, u+"/v1/objetos", enlace.ConSobre{Sobre: s}, &r, 1<<20)
		fin()
		if err != nil {
			ultimo = err
		}
		if ac.Suma(r.Acuses) >= tipos.Quorum {
			p.llevarFinal(ctx, puertas, ac.Final())
			return nil
		}
		if len(r.Rechazos) > 0 {
			ultimo = errors.New(r.Rechazos[0].Detalle)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.mu.Lock()
		ahora := p.Ahora().Add(p.desfase)
		p.mu.Unlock()
		if ahora.After(limite) {
			return fmt.Errorf("el vale no ha llegado a seis puestos a tiempo (tiene %d): %w", ac.Numero(), ultimo)
		}
		if i%len(puertas) == len(puertas)-1 {
			dormir(ctx, pausa)
			pausa = min(2*pausa, 15*time.Second)
		}
	}
}

// llevarFinal entrega la prueba a los puestos. Si no se puede no pasa nada: se la copian entre ellos.
func (p *Pagador) llevarFinal(ctx context.Context, puertas []string, f tipos.Final) {
	for _, u := range puertas {
		c, fin := context.WithTimeout(ctx, 12*time.Second)
		_, err := enlace.Pedir(c, p.http, http.MethodPost, u+"/v1/finales", f, nil, enlace.MaxCuerpo)
		fin()
		if err == nil || ctx.Err() != nil {
			return
		}
	}
}

// EntregarDetras lleva un vale a los puestos sin hacer esperar a nadie. Esperar() aguarda a los que falten.
func (p *Pagador) EntregarDetras(s tipos.Sobre) {
	p.envios.Go(func() {
		ctx, fin := context.WithTimeout(context.Background(), time.Hour)
		defer fin()
		di := func(f string, a ...any) {
			if p.Avisar != nil {
				p.Avisar(fmt.Sprintf(f, a...))
			}
		}
		if err := p.Entregar(ctx, s); err != nil {
			di("un vale no se ha podido entregar: %v", err)
			return
		}
		di("vale entregado")
	})
}

// Esperar aguarda como mucho d a que terminen los vales en camino.
func (p *Pagador) Esperar(d time.Duration) {
	hecho := make(chan struct{})
	go func() { p.envios.Wait(); close(hecho) }()
	select {
	case <-hecho:
	case <-time.After(d):
	}
}

// Credito es lo que la red reconoce que aún se puede gastar, en unidades mínimas.
func (p *Pagador) Credito(ctx context.Context) (*big.Int, error) {
	return CreditoDe(ctx, p.http, p.unas(), p.cuenta)
}

// CreditoDe pregunta el crédito de una cuenta a la primera puerta que lo sepa.
func CreditoDe(ctx context.Context, h *http.Client, puertas []string, cuenta string) (*big.Int, error) {
	err := errors.New("ninguna puerta contesta")
	for _, u := range puertas {
		var v struct {
			Credito *string `json:"credito"`
		}
		c, fin := context.WithTimeout(ctx, 12*time.Second)
		_, e := enlace.Pedir(c, h, http.MethodGet, strings.TrimRight(u, "/")+"/v1/cuentas/"+strings.ToLower(cuenta), nil, &v, 8<<20)
		fin()
		if e != nil {
			err = e
			continue
		}
		if v.Credito != nil {
			if n, ok := new(big.Int).SetString(*v.Credito, 10); ok && n.Sign() >= 0 {
				return n, nil
			}
		}
		err = errors.New("la red no sabe ahora cuánto crédito queda")
	}
	return nil, err
}

// EntregarRecarga lleva una recarga firmada a una puerta, que paga la comisión. Prueba con otra si esa no
// puede. Devuelve la transacción, o "" si ya estaba hecha. Repetirla no hace daño.
// A una puerta no se le cree que ya está hecha: consta lo mira en la cadena, y si no lo está se prueba con otra. nil = no hay dónde mirarlo.
func EntregarRecarga(ctx context.Context, h *http.Client, puertas []string, e cartera.Envio, consta func(context.Context) bool) (string, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	var q enlace.Recarga // los mismos campos; el destino lo pone la puerta
	if err := json.Unmarshal(b, &q); err != nil {
		return "", err
	}
	l := slices.Clone(puertas)
	rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
	err = errors.New("red.json no trae ninguna puerta")
	for _, u := range l {
		for vez := 0; vez < 6; vez++ {
			var r enlace.RespuestaRecarga
			c, fin := context.WithTimeout(ctx, 110*time.Second)
			_, err = enlace.Pedir(c, h, http.MethodPost, strings.TrimRight(u, "/")+"/v1/recargas", q, &r, enlace.MaxCuerpo)
			fin()
			if err == nil && r.SinConfirmar { // la misma petición dice luego cómo ha quedado
				err = fmt.Errorf("la recarga se ha enviado (%s) pero todavía no consta en la cadena; mira tu crédito dentro de un rato", r.Tx)
				dormir(ctx, 5*time.Second)
				if ctx.Err() == nil {
					continue
				}
			}
			if err == nil && (consta == nil || consta(ctx)) {
				return r.Tx, nil
			}
			if err == nil {
				err = errors.New("una puerta dice que la recarga está hecha, y en la cadena no consta; antes de hacer otra, mira tu crédito dentro de un rato")
			}
			break
		}
		var f *enlace.Fallo
		if errors.As(err, &f) && f.Estado < 500 && f.Estado != http.StatusTooManyRequests && f.Estado != http.StatusNotFound {
			return "", err // la recarga no vale: con otra puerta pasaría lo mismo
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", err
}

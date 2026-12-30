package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"sync"
	"time"

	"colmena/interno/libro"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/time/rate"
)

// Lo que preguntan las puertas sobre quien paga sus preguntas: cuánto crédito le queda y si ya ha llegado
// el vale de una respuesta. Es barato a propósito: se pregunta antes de cada pregunta pagada.

// frescoCargado es lo viejo que puede ser lo recargado que se enseña. Para dar un acuse se lee siempre.
const frescoCargado = time.Second

var errLecturas = errors.New("demasiadas lecturas de la cadena seguidas")

// sabido es lo más que este puesto sabía recargado por una cuenta antes de que una época madurara.
func (a *Asiento) sabido(d common.Address, e uint32) *big.Int {
	return a.alm.cargadoVisto(d, a.r.Madura(e)*1000-a.t.Gracia.Milliseconds())
}

// conLoSabido rehace mis cuentas de una época con lo recargado que ya sabía entonces, en vez de lo que dice hoy
// la cadena: si alguien ha recargado después, son estas las que dan la raíz publicada.
func (a *Asiento) conLoSabido(ctx context.Context, e uint32) (*libro.Cuentas, error) {
	l, _, err := a.misCerrados(e)
	if err != nil {
		return nil, err
	}
	g, err := a.leerCargados(ctx, e, l)
	if err != nil {
		return nil, err
	}
	for i := range g {
		if n := a.sabido(common.HexToAddress(g[i].Cuenta), e); n.Sign() > 0 {
			g[i].Cargado = n.String()
		}
	}
	x, err := a.miEnsenado(ctx, e)
	if err != nil {
		return nil, err
	}
	return a.calcular(ctx, e, l, g, x.ensenanza())
}

// porCuenta deja pasar de una en una las cosas de una misma cuenta. Las demás cuentas no esperan nunca: con
// candados compartidos, cualquiera podría elegir una dirección que hiciera esperar a otra persona.
type porCuenta struct {
	mu sync.Mutex
	m  map[common.Address]*enFila
}

type enFila struct {
	mu sync.Mutex
	n  int // cuántas lo tienen o lo esperan
}

func (p *porCuenta) tomar(c common.Address) (soltar func()) {
	p.mu.Lock()
	x := p.m[c]
	if x == nil {
		if x = new(enFila); p.m == nil {
			p.m = map[common.Address]*enFila{}
		}
		p.m[c] = x
	}
	x.n++
	p.mu.Unlock()
	x.mu.Lock()
	return func() {
		x.mu.Unlock()
		p.mu.Lock()
		if x.n--; x.n == 0 {
			delete(p.m, c)
		}
		p.mu.Unlock()
	}
}

// cargadoReciente evita que preguntar por cuentas al azar gaste las lecturas de la cadena que este puesto
// necesita para cerrar y vigilar las cuentas.
type cargadoReciente struct {
	mu   sync.Mutex
	m    map[common.Address]lecturaCargado
	cupo *rate.Limiter
}

type lecturaCargado struct {
	n      *big.Int
	cuando time.Time
}

func (c *cargadoReciente) leer(ctx context.Context, d common.Address, cadena func(context.Context, common.Address) (*big.Int, error)) (*big.Int, error) {
	c.mu.Lock()
	if c.cupo == nil {
		c.m, c.cupo = map[common.Address]lecturaCargado{}, rate.NewLimiter(30, 300)
	}
	ahora := time.Now()
	v, ok := c.m[d]
	if ok && ahora.Sub(v.cuando) < frescoCargado {
		c.mu.Unlock()
		return v.n, nil
	}
	deja := c.cupo.AllowN(ahora, 1)
	c.mu.Unlock()
	if !deja {
		return nil, errLecturas
	}
	n, err := cadena(ctx, d)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) > 5000 {
		clear(c.m)
	}
	c.m[d] = lecturaCargado{n, ahora}
	return n, nil
}

// Credito es lo que una cuenta todavía puede gastar según este puesto: lo recargado menos lo gastado en
// épocas ya pagadas y menos los vales de las que siguen abiertas.
func (a *Asiento) Credito(ctx context.Context, d common.Address) (*big.Int, error) {
	if a.c.Cadena == nil {
		return nil, errors.New("este puesto no tiene conexión con la cadena")
	}
	ctx, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	cargado, err := a.recientes.leer(ctx, d, a.c.Cadena.Cargado)
	if err != nil {
		return nil, err
	}
	n := new(big.Int).Sub(cargado, a.alm.usadoAntes(d, 1<<32-1))
	if n.Sub(n, a.alm.valesPendientes(d)); n.Sign() < 0 {
		n.SetInt64(0)
	}
	return n, nil
}

func (a *Asiento) getCredito(w http.ResponseWriter, r *http.Request) {
	d := r.PathValue("dir")
	if !common.IsHexAddress(d) {
		a.negar(w, r, no(http.StatusBadRequest, "direccion", "Esa dirección no es válida."))
		return
	}
	v := struct {
		Credito *string `json:"credito"` // null = ahora no se puede leer
	}{}
	if n, err := a.Credito(r.Context(), common.HexToAddress(d)); err == nil {
		s := n.String()
		v.Credito = &s
	}
	escribir(w, r, http.StatusOK, v)
}

// getVale dice qué vale tiene este puesto de una pregunta: así una puerta sabe si está pagada aunque el
// vale entrara por otra.
func (a *Asiento) getVale(w http.ResponseWriter, r *http.Request) {
	d, p := r.PathValue("cuenta"), r.PathValue("pregunta")
	if !common.IsHexAddress(d) || !libro.EsID(p) {
		a.negar(w, r, no(http.StatusBadRequest, "vale", "La cuenta o el número de la pregunta no son válidos."))
		return
	}
	id, hay := a.alm.deClave(libro.ClaveVale(common.HexToAddress(d), p))
	if !hay {
		a.negar(w, r, no(http.StatusNotFound, "no_esta", "Este puesto no tiene el vale de esa pregunta."))
		return
	}
	g, err := a.alm.registro(id)
	if err != nil {
		a.negar(w, r, a.falta(err))
		return
	}
	escribir(w, r, http.StatusOK, map[string]any{"id": id, "final": g.Final, "turno": g.O.Turno, "fichas": g.O.Vale.Fichas})
}

// deClave da el objeto que ocupa una clave única.
func (m *almacen) deClave(clave string) (id string, hay bool) {
	m.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bClaves).Get([]byte(clave)); v != nil {
			id, hay = hex.EncodeToString(v), true
		}
		return nil
	})
	return id, hay
}

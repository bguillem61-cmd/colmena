package asiento

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"sort"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// viva son las cuentas provisionales de una época que aún no se ha cerrado.
type viva struct {
	huella   [2]uint64
	puntos   map[common.Address]int64
	estimado map[common.Address]*big.Int
	tareas   int
	mirado   *int
	total    int64
	cuentas  int
}

type vivas struct {
	mu  sync.Mutex
	ult time.Time
	m   map[uint32]*viva
}

// rehacerVivas calcula de vez en cuando qué saldría si las épocas abiertas se cerraran ahora. Son
// estimaciones para enseñar: nada se firma con ellas.
func (a *Asiento) rehacerVivas(ctx context.Context) error {
	a.vivas.mu.Lock()
	if a.ahora().Sub(a.vivas.ult) < a.t.Cuentas {
		a.vivas.mu.Unlock()
		return nil
	}
	a.vivas.ult = a.ahora()
	a.vivas.mu.Unlock()
	abiertas := a.abiertas()
	sigue := map[uint32]bool{}
	for i := len(abiertas) - 1; i >= 0; i-- { // de la más vieja a la más nueva: cada una usa la anterior
		e := abiertas[i]
		sigue[e] = true
		if err := a.rehacerViva(ctx, e); err != nil {
			return err
		}
	}
	a.vivas.mu.Lock()
	defer a.vivas.mu.Unlock()
	for e := range a.vivas.m {
		if !sigue[e] {
			delete(a.vivas.m, e)
		}
	}
	return nil
}

func (a *Asiento) rehacerViva(ctx context.Context, e uint32) error {
	h := [2]uint64{a.alm.ultimoFinal(e), a.altasV.Load()}
	a.vivas.mu.Lock()
	v, antes := a.vivas.m[e], a.vivas.m[e-1]
	a.vivas.mu.Unlock()
	if v != nil && v.huella == h || h[0] == 0 {
		return nil
	}
	l, _, err := a.misCerrados(e)
	if err != nil {
		return err
	}
	h2, err := a.historiaEstimada(ctx, e)
	if err != nil {
		return err
	}
	en := libro.Entrada{Epoca: e, Finales: l, Referencia: h2, Presupuesto: new(big.Int)}
	if e > 0 && antes != nil {
		en.UAnterior = antes.total
	} else if s, hay, err := a.alm.epoca(e - 1); e > 0 && err == nil && hay {
		en.UAnterior = s.Puntos
	}
	if a.c.Cadena != nil {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		p, err := a.c.Cadena.Presupuesto(c, e)
		fin()
		if err != nil {
			return err
		}
		en.Presupuesto = p
	}
	k, err := a.cuentas(ctx, en)
	if err != nil {
		return err
	}
	v = &viva{huella: h, puntos: map[common.Address]int64{}, estimado: map[common.Address]*big.Int{}, total: k.Puntos, cuentas: k.Nodos, mirado: k.Comprobado}
	for _, f := range k.Filas {
		if f.Puntos > 0 {
			v.puntos[f.Cuenta] += f.Puntos
		}
		if f.Tipo == tipos.TRecibo && f.PorQueCero == "" {
			v.tareas += f.Tareas
		}
	}
	for _, p := range k.Pagos {
		v.estimado[p.Cuenta] = p.Nuevas
	}
	a.vivas.mu.Lock()
	defer a.vivas.mu.Unlock()
	if a.vivas.m == nil {
		a.vivas.m = map[uint32]*viva{}
	}
	a.vivas.m[e] = v
	return nil
}

// cuantosFinales hay de una época, sin contarlos uno a uno: van numerados según llegan, así que puede dar alguno de más si a la vez llegaba lo de otra.
func (m *almacen) cuantosFinales(e uint32) (n int64) {
	ultimo := m.ultimoFinal(e)
	if ultimo == 0 {
		return 0
	}
	m.db.View(func(tx *bolt.Tx) error {
		if k, _ := tx.Bucket(bFinales).Cursor().Seek(n32(e)); len(k) == 12 {
			n = int64(ultimo-binary.BigEndian.Uint64(k[4:])) + 1
		}
		return nil
	})
	return n
}

func (m *almacen) ultimoFinal(e uint32) (n uint64) {
	m.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bFinales).Cursor()
		k, _ := c.Seek(n32(e + 1))
		if k == nil {
			k, _ = c.Last()
		} else {
			k, _ = c.Prev()
		}
		if len(k) == 12 && [4]byte(k[:4]) == [4]byte(n32(e)) {
			for _, b := range k[4:] {
				n = n<<8 | uint64(b)
			}
		}
		return nil
	})
	return n
}

// PagoCuenta es lo que le tocó a una cuenta en una época ya pagada, con la prueba para cobrarlo.
type PagoCuenta struct {
	Epoca   uint32   `json:"epoca"`
	Puntos  int64    `json:"puntos"`
	Nuevas  string   `json:"nuevas"`
	Ensenar string   `json:"ensenar,omitempty"` // de las nuevas, las que son por enseñar al modelo
	Uso     string   `json:"uso"`
	Cobrada bool     `json:"cobrada"`
	Prueba  []string `json:"prueba"`
}

// CuentaVista es lo que se enseña a una persona sobre su cuenta. Cantidades en wei, como texto.
type CuentaVista struct {
	PendienteFichas int64        `json:"pendiente_fichas"` // trabajo que aún no se ha pagado
	Estimado        string       `json:"estimado"`         // lo que saldría si se cerrara ahora; puede cambiar
	Listo           string       `json:"listo"`            // pagado y todavía sin entregar
	Cobrado         string       `json:"cobrado"`
	Pagos           []PagoCuenta `json:"pagos"`
}

const (
	maxPagosVista = 60
	maxDudas      = 120  // pagos de una cuenta por los que se pregunta a la cadena de una vez
	maxMirados    = 1200 // y los de todas en cada rato
)

// mirados recuerda por qué pagos se acaba de preguntar a la cadena. Lo pequeño se queda pendiente mucho tiempo y la
// página de una cuenta la puede pedir cualquiera sin parar: sin esto, cada visita serían decenas de lecturas y los
// accesos públicos a la cadena dejarían de contestar a este servidor. Lo que no se pregunta se enseña como pendiente.
type mirados struct {
	mu    sync.Mutex
	desde time.Time
	m     map[string]bool // cuenta y época
}

// toca dice si hay que preguntar por ese pago, y lo apunta. Cada rato se empieza de cero.
func (x *mirados) toca(k string, ahora time.Time, rato time.Duration) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil || ahora.Sub(x.desde) >= rato {
		x.desde, x.m = ahora, map[string]bool{}
	}
	if x.m[k] || len(x.m) >= maxMirados {
		return false
	}
	x.m[k] = true
	return true
}

// olvidar deja que se vuelva a preguntar enseguida: la cadena no contestó.
func (x *mirados) olvidar(k string) { x.mu.Lock(); delete(x.m, k); x.mu.Unlock() }

// Cuenta reúne lo pendiente y lo pagado de una cuenta de cobro.
func (a *Asiento) Cuenta(ctx context.Context, d common.Address) (CuentaVista, error) {
	v := CuentaVista{Pagos: []PagoCuenta{}}
	est, listo, cobrado := new(big.Int), new(big.Int), new(big.Int)
	a.vivas.mu.Lock()
	for _, x := range a.vivas.m {
		v.PendienteFichas += x.puntos[d]
		if n := x.estimado[d]; n != nil {
			est.Add(est, n)
		}
	}
	a.vivas.mu.Unlock()
	l, err := a.alm.pagosDe(d)
	if err != nil {
		return v, a.averiado(err)
	}
	datos, dudas := make([]string, len(l)), []int(nil)
	clave := func(i int) string { return string(junta(d[:], n32(l[i].Epoca))) }
	for i := len(l) - 1; i >= 0; i-- {
		s, _, err := a.alm.epoca(l[i].Epoca)
		if err != nil {
			return v, a.averiado(err)
		}
		datos[i], l[i].Cobrada = s.Datos, l[i].Cobrada || s.Cobrada
		if !l[i].Cobrada && a.c.Cadena != nil && len(dudas) < maxDudas && a.mirados.toca(clave(i), a.ahora(), entre(a.t.Paso*6, time.Second, time.Minute)) {
			dudas = append(dudas, i)
		}
	}
	if len(dudas) > 0 {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		err := enParalelo(c, 8, len(dudas), func(k int) (err error) {
			p := &l[dudas[k]]
			if p.Cobrada, err = a.c.Cadena.Cobrada(c, p.Epoca, d); p.Cobrada {
				a.alm.marcarCobradas(p.Epoca, []libro.Pago{{Cuenta: d}})
			}
			return err
		})
		fin()
		if err != nil {
			for _, i := range dudas {
				a.mirados.olvidar(clave(i))
			}
			return v, no(http.StatusServiceUnavailable, "sin_cadena", "Ahora no se puede leer la cadena.").en(10 * time.Second)
		}
	}
	// De lo pendiente se enseña todo lo que quepa, con su prueba: es con lo que cada uno puede cobrar por su cuenta.
	pendientes := 0
	for _, p := range l {
		if !p.Cobrada {
			pendientes++
		}
	}
	sitio := maxPagosVista - min(pendientes, maxPagosVista) // el que queda para lo ya cobrado
	for i := len(l) - 1; i >= 0; i-- {
		p := l[i]
		x := new(big.Int)
		for _, n := range []string{p.Nuevas, p.Uso} {
			y, _ := new(big.Int).SetString(n, 10)
			x.Add(x, y)
		}
		if p.Cobrada {
			cobrado.Add(cobrado, x)
			if sitio--; sitio < 0 {
				continue
			}
		} else {
			listo.Add(listo, x)
			if len(v.Pagos) >= maxPagosVista {
				continue
			}
		}
		p.Prueba = []string{}
		if r, err := a.resumenPagado(p.Epoca, datos[i]); err == nil {
			if n := r.PorEnsenar(d); n.Sign() > 0 {
				p.Ensenar = n.String()
			}
			if _, h, ok := r.Prueba(d); ok {
				for _, y := range h {
					p.Prueba = append(p.Prueba, "0x"+hex.EncodeToString(y[:]))
				}
			}
		}
		v.Pagos = append(v.Pagos, p)
	}
	v.Estimado, v.Listo, v.Cobrado = est.String(), listo.String(), cobrado.String()
	return v, nil
}

// Cuentas tiene la forma que espera puerta.Config.Cuentas.
func (a *Asiento) Cuentas(ctx context.Context, dir string) (any, error) {
	if !common.IsHexAddress(dir) {
		return nil, no(http.StatusBadRequest, "direccion", "Esa dirección no es válida.")
	}
	return a.Cuenta(ctx, common.HexToAddress(dir))
}

// leidos guarda los últimos resúmenes interpretados: sacar una prueba de cobro necesita el árbol entero.
type leidos struct {
	mu sync.Mutex
	l  []*libro.Resumen
}

// colaDe da el final de unas cuentas pagadas, que es lo único que hace falta después: quién cobró y cuánto. Las de una semana con cien ordenadores son 63 MB y tardan un cuarto de segundo en leerse; su final, 5 KB. Se recuerda,
// porque recortarlas también cuesta y ocupa muy poco.
func (a *Asiento) colaDe(e uint32, datos string) ([]byte, error) {
	d, err := hex.DecodeString(datos)
	if err != nil {
		return nil, err
	}
	if t, hay := a.colas.Load(datos); hay && a.alm.tieneTexto(e, d) {
		return t.([]byte), nil
	}
	b, err := a.Resumen(e, datos)
	if err != nil {
		return nil, err
	}
	t := libro.Cola(b)
	a.colas.Store(datos, t)
	return t, nil
}

// resumenPagado lee unas cuentas pagadas, solo su final. Quien lleva un año ayudando tiene cincuenta semanas cobradas, y al mirar su cuenta se leen todas: enteras, cada mirada eran doce segundos, y los demás esperaban.
func (a *Asiento) resumenPagado(e uint32, datos string) (*libro.Resumen, error) {
	a.leidos.mu.Lock()
	defer a.leidos.mu.Unlock()
	for _, r := range a.leidos.l {
		if r.Epoca == e && hex.EncodeToString(r.Datos[:]) == datos {
			return r, nil
		}
	}
	t, err := a.colaDe(e, datos)
	if err != nil {
		return nil, errNoEsta
	}
	r, err := libro.LeerResumen(t)
	if err != nil {
		return nil, err
	}
	if a.leidos.l = append(a.leidos.l, r); len(a.leidos.l) > 12 {
		a.leidos.l = a.leidos.l[1:]
	}
	return r, nil
}

// EpocaVista es una fila de la página Estado.
type EpocaVista struct {
	Epoca   uint32 `json:"epoca"`
	Estado  string `json:"estado"` // abierta, espera, ventana, pagada, sin_informe
	U       string `json:"u,omitempty"`
	Cuentas int    `json:"cuentas"`
	Tareas  int    `json:"tareas"`
	Ms      int64  `json:"ms"`
	Motivo  string `json:"motivo,omitempty"`
	Datos   string `json:"datos,omitempty"`
	// Comprobado: de cada 100 puntos que se podían cobrar, cuántos son de trabajos que alguien repitió. Falta si no se sabe.
	Comprobado *int `json:"comprobado,omitempty"`
	// Ensenar: lo que se paga por enseñar al modelo. Falta si nadie enseñó, o si en esta red no se paga.
	Ensenar *EnsenarVista `json:"ensenar,omitempty"`
}

// EnsenarVista es la parte de enseñar de una semana.
type EnsenarVista struct {
	U       string `json:"u"` // de las unidades de la semana, las que se crean por esto
	Cuentas int    `json:"cuentas"`
	Fichas  int64  `json:"fichas"`
	Mejora  *int64 `json:"mejora,omitempty"` // la mejora que se paga con su nota, sin lo que ya dijeron las anteriores, en milésimas de punto. Falta si no la hubo
	// Aspirante es la que cobró esa semana por superar a la IA de la red. Falta si ninguna.
	Aspirante *AspiranteVista `json:"aspirante,omitempty"`
}

// AspiranteVista es lo mismo de una aspirante, con su nombre.
type AspiranteVista struct {
	ID      string `json:"id"`
	U       string `json:"u"`
	Cuentas int    `json:"cuentas"`
	Fichas  int64  `json:"fichas"`
	Mejora  int64  `json:"mejora"`
}

func deEnsenar(x *libro.Ensenado, y *libro.PagoAspirante) *EnsenarVista {
	if x == nil || x.Carrera == "" && y == nil {
		return nil
	}
	v := &EnsenarVista{U: x.U.String(), Cuentas: len(x.Cuentas), Fichas: x.T}
	if x.Nota != "" {
		v.Mejora = &x.Mejora
	}
	if y != nil {
		v.Aspirante = &AspiranteVista{y.Aspirante, y.U.String(), len(y.Cuentas), y.T, y.Mejora}
	}
	return v
}

// Epocas da las últimas veinte, de la más nueva a la más vieja. Tiene la forma de puerta.Config.Epocas.
func (a *Asiento) Epocas(context.Context) (any, error) {
	l := []EpocaVista{}
	actual, ok := a.r.EpocaEn(a.ahora().Unix())
	if !ok {
		return l, nil
	}
	a.vivas.mu.Lock()
	defer a.vivas.mu.Unlock()
	for e := int64(actual); e >= 0 && len(l) < 20; e-- {
		s, _, err := a.alm.epoca(uint32(e))
		if err != nil {
			return nil, err
		}
		v := EpocaVista{Epoca: uint32(e), U: s.U, Cuentas: s.Cuentas, Tareas: s.Tareas, Ms: s.Ms, Motivo: s.Motivo, Datos: s.Datos, Comprobado: s.Comprobado, Ensenar: s.Ensenar}
		switch {
		case s.Minimo || s.Estado == eSinInforme || s.Estado == eSaltada: // no cobra nadie
			v.Estado, v.U = "sin_informe", ""
		case s.Estado == ePagada:
			v.Estado = "pagada"
		case s.Estado == ePublicada:
			v.Estado = "ventana"
		default:
			v.Estado, v.Ms = "espera", a.r.InicioEpoca(uint32(e))*1000
			if e == int64(actual) {
				v.Estado = "abierta"
			}
			if x := a.vivas.m[uint32(e)]; x != nil {
				v.Cuentas, v.Tareas, v.Comprobado = x.cuentas, x.tareas, x.mirado
			}
		}
		l = append(l, v)
	}
	return l, nil
}

// Estado del puesto, para diagnóstico. No contiene direcciones de internet ni secretos.
type Estado struct {
	Puesto      int            `json:"puesto"` // 1..9
	Dir         string         `json:"dir"`
	AhoraMs     int64          `json:"ahora_ms"`
	Turno       uint64         `json:"turno"`
	Epoca       uint32         `json:"epoca"`
	Ordenadores int            `json:"ordenadores"`
	Altas       int            `json:"altas"`
	Arbitro     *EstadoArbitro `json:"arbitro,omitempty"`
	Otros       []OtroPuesto   `json:"otros"`
	Problemas   []Problema     `json:"problemas"`
	Apartados   int            `json:"apartados"`
	DiscoBytes  int64          `json:"disco_bytes"`
	Comision    *EstadoFondos  `json:"comision,omitempty"`
}

// EstadoFondos dice si llega el dinero de las comisiones. Cantidades en wei, como texto.
type EstadoFondos struct {
	Cartera string `json:"cartera"`
	Saldo   string `json:"saldo"`
	Reserva string `json:"reserva"` // lo que hace falta para publicar y pagar las épocas que quedan
	Epocas  int64  `json:"epocas"`  // que quedan
	Alcanza bool   `json:"alcanza"`
	Cobros  int    `json:"cobros"` // a cuántas cuentas por época puede entregar lo suyo con lo que sobra
	Ms      int64  `json:"ms"`     // cuándo se miró
}

type OtroPuesto struct {
	Puesto  int    `json:"puesto"`
	VistoMs int64  `json:"visto_ms,omitempty"`
	Fallo   string `json:"fallo,omitempty"`
}

type Problema struct {
	Asunto string `json:"asunto"`
	Texto  string `json:"texto"`
	Ms     int64  `json:"ms"`
	Veces  int    `json:"veces"`
}

func (a *Asiento) Estado() Estado {
	ahora := a.ahora()
	s := Estado{Puesto: a.yo + 1, Dir: texto(a.dir), AhoraMs: ahora.UnixMilli(), Turno: a.r.TurnoEn(ahora.Unix()), Otros: []OtroPuesto{}, Problemas: []Problema{}, Apartados: a.cuar.cuantos()}
	s.Epoca, _ = a.r.EpocaEn(ahora.Unix())
	a.altasMu.RLock()
	s.Ordenadores, s.Altas = len(a.altas.Activos(s.Turno)), len(a.altas.Nodos())
	a.altasMu.RUnlock()
	if a.arb != nil {
		x := a.arb.estado()
		s.Arbitro = &x
	}
	if f, p, t := a.dinero.leer(); !t.IsZero() {
		s.Comision = &EstadoFondos{Cartera: texto(f.Cuenta), Saldo: f.Saldo.String(), Reserva: p.Reserva.String(), Epocas: p.Epocas,
			Alcanza: f.Saldo.Cmp(p.Reserva) >= 0, Cobros: p.Cobros(f.Saldo), Ms: t.UnixMilli()}
	}
	a.marcha.mu.Lock()
	for i := range tipos.NumPuestos {
		if i != a.yo {
			o := OtroPuesto{Puesto: i + 1, Fallo: a.marcha.fallo[i]}
			if !a.marcha.bien[i].IsZero() {
				o.VistoMs = a.marcha.bien[i].UnixMilli()
			}
			s.Otros = append(s.Otros, o)
		}
	}
	a.marcha.mu.Unlock()
	a.avisos.mu.Lock()
	for k, v := range a.avisos.m {
		s.Problemas = append(s.Problemas, Problema{k, v.Texto, v.Ms, v.Veces})
	}
	a.avisos.mu.Unlock()
	sort.Slice(s.Problemas, func(i, j int) bool { return s.Problemas[i].Asunto < s.Problemas[j].Asunto })
	a.alm.db.View(func(tx *bolt.Tx) error { s.DiscoBytes = tx.Size(); return nil })
	return s
}

// Resumen devuelve el texto de las cuentas de una época: el publicado o, si no hubo informe, el que lo
// explica. datos, si no está vacío, pide uno concreto.
func (a *Asiento) Resumen(e uint32, datos string) ([]byte, error) {
	if datos == "" {
		s, _, err := a.alm.epoca(e)
		if err != nil {
			return nil, a.averiado(err)
		}
		datos = s.Datos
	}
	if d, err := hex.DecodeString(datos); err == nil && len(d) == 32 {
		if t, hay := a.alm.texto(e, d); hay {
			return t, nil
		}
	}
	return nil, no(http.StatusNotFound, "sin_cuentas", "Las cuentas de esa época todavía no están cerradas en este puesto.")
}

// --- Pagos por cuenta ---

func (m *almacen) pagosDe(c common.Address) (l []PagoCuenta, err error) {
	err = m.db.View(func(tx *bolt.Tx) error {
		k := tx.Bucket(bPagos).Cursor()
		for q, _ := k.Seek(c[:]); q != nil && len(q) == 24 && common.Address(q[:20]) == c; q, _ = k.Next() {
			var p PagoCuenta
			if _, err := leerJSON(tx, bPagos, q, &p); err != nil {
				return err
			}
			l = append(l, p)
		}
		return nil
	})
	return l, err
}

func (m *almacen) ponerPagos(e uint32, l []libro.Pago) error {
	for len(l) > 0 {
		n := min(len(l), 2000)
		err := m.db.Update(func(tx *bolt.Tx) error {
			for _, p := range l[:n] {
				k := junta(p.Cuenta[:], n32(e))
				if tx.Bucket(bPagos).Get(k) != nil {
					continue
				}
				if err := ponerJSON(tx, bPagos, k, PagoCuenta{Epoca: e, Puntos: p.Puntos, Nuevas: p.Nuevas.String(), Uso: p.Uso.String()}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		l = l[n:]
	}
	return nil
}

func (m *almacen) marcarCobradas(e uint32, l []libro.Pago) error {
	return m.db.Batch(func(tx *bolt.Tx) error {
		for _, x := range l {
			var p PagoCuenta
			k := junta(x.Cuenta[:], n32(e))
			if hay, err := leerJSON(tx, bPagos, k, &p); err != nil {
				return err
			} else if !hay {
				continue
			}
			p.Cobrada = true
			if err := ponerJSON(tx, bPagos, k, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// Pagos prepara los cobros pendientes de una cuenta para enviarlos a la cadena.
func (v CuentaVista) Cobros(d common.Address) ([]cadena.Cobro, error) {
	var l []cadena.Cobro
	for _, p := range v.Pagos {
		if p.Cobrada {
			continue
		}
		var c cadena.Cobro
		n, ok := new(big.Int).SetString(p.Nuevas, 10)
		u, ok2 := new(big.Int).SetString(p.Uso, 10)
		if !ok || !ok2 {
			return nil, errors.New("cantidad ilegible")
		}
		c.Pago.Epoca, c.Pago.Cuenta, c.Pago.Nuevas, c.Pago.Uso = p.Epoca, d, n, u
		for _, h := range p.Prueba {
			b, err := deHex(h)
			if err != nil || len(b) != 32 {
				return nil, errors.New("prueba ilegible")
			}
			c.Prueba = append(c.Prueba, [32]byte(b))
		}
		l = append(l, c)
	}
	return l, nil
}

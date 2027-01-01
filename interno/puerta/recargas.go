package puerta

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/puerta/enlace"

	"github.com/ethereum/go-ethereum/common"
)

// Recargas sin comisión. Una persona firma en su ordenador un envío de sus monedas a la Caja de la red y
// esta puerta lo entrega y paga la comisión. El destino lo pone la puerta: si la persona firmó otro, la
// firma no vale. Lo único que se puede perder aquí es la comisión, y por eso hay límites.

const (
	recargasPorHora  = 3   // de una misma cuenta
	recargasPorRed   = 30  // al día, de una misma red de origen
	recargasPorDia   = 300 // al día, de toda la puerta
	recuerdoRecargas = 24 * time.Hour
	margenRecarga    = 15 // s que deben quedarle a la firma: lo que tarda en entrar en la cadena
	plazoRecarga     = 90 * time.Second
)

var (
	moneda18      = big.NewInt(1e18)
	recargaMinima = moneda18
	recargaMaxima = new(big.Int).Mul(big.NewInt(1000), moneda18)
	// sueloComision: lo que tiene que sobrarle a la cartera de servicio, una vez apartado lo de publicar las cuentas, para entregar otra
	// recarga. Son unas diez entregas.
	sueloComision = big.NewInt(3e13) // 0,00003 ETH
)

// CadenaRecargas es lo que se usa de la cadena. TransferirConFirma ensaya antes la operación (también si
// esa autorización ya se usó) y solo gasta comisión si el contrato la acepta.
type CadenaRecargas interface {
	Ahora(ctx context.Context) (int64, error)
	Saldo(ctx context.Context, cuenta common.Address) (*big.Int, error)
	TransferirConFirma(ctx context.Context, de, a common.Address, v *big.Int, desde, hasta int64, numero [32]byte, firma []byte) (string, error)
}

// ConfigRecargas: con qué entrega esta puerta las recargas.
type ConfigRecargas struct {
	Cadena CadenaRecargas
	// Moneda dice con qué nombre y contrato se firma, y cuál es la Caja. Se lee de la cadena la primera vez.
	Moneda func(ctx context.Context) (m cartera.Moneda, caja common.Address, err error)
	// Comision es lo que le sobra a la cartera de servicio tras apartar lo de publicar las cuentas, en wei.
	Comision func(ctx context.Context) (*big.Int, error)
}

type claveRecarga struct {
	de     common.Address
	numero [32]byte
}

// recargaHecha guarda cómo acabó una recarga: repetir la petición da la misma respuesta.
type recargaHecha struct {
	lista chan struct{} // se cierra al terminar
	r     enlace.RespuestaRecarga
	mal   *enlace.Fallo
	hasta time.Time // cuándo se olvida; cero mientras está en marcha
	antes string    // transacción de un intento anterior que no llegó a constar
}

type recargas struct {
	p *Puerta
	c ConfigRecargas

	mu     sync.Mutex
	hechas map[claveRecarga]*recargaHecha
	activa map[common.Address]bool        // cuentas con una recarga en marcha
	cuenta map[common.Address][]time.Time // de la última hora
	dia    string
	redes  map[netip.Prefix]int // de hoy
	total  int                  // de hoy
}

func nuevasRecargas(p *Puerta, c ConfigRecargas) *recargas {
	return &recargas{p: p, c: c, hechas: map[claveRecarga]*recargaHecha{}, activa: map[common.Address]bool{},
		cuenta: map[common.Address][]time.Time{}, redes: map[netip.Prefix]int{}}
}

func (g *recargas) limpiar(ahora time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, x := range g.hechas {
		if !x.hasta.IsZero() && ahora.After(x.hasta) {
			delete(g.hechas, k)
		}
	}
	for d, l := range g.cuenta {
		if len(l) == 0 || ahora.Sub(l[len(l)-1]) > time.Hour {
			delete(g.cuenta, d)
		}
	}
	g.cambiarDeDia(ahora)
}

func (g *recargas) cambiarDeDia(ahora time.Time) {
	if d := ahora.UTC().Format(time.DateOnly); d != g.dia {
		g.dia, g.total = d, 0
		clear(g.redes)
	}
}

func malRecarga(estado int, codigo, detalle string) *enlace.Fallo {
	return &enlace.Fallo{Estado: estado, Codigo: codigo, Detalle: detalle}
}

// leerRecarga convierte la petición en un envío a la Caja. No mira la firma.
func leerRecarga(q enlace.Recarga, red, caja common.Address) (cartera.Envio, bool) {
	v, ok := new(big.Int).SetString(q.Valor, 10)
	num, e1 := hex.DecodeString(strings.TrimPrefix(q.Numero, "0x"))
	f, e2 := hex.DecodeString(strings.TrimPrefix(q.Firma, "0x"))
	de := strings.ToLower(q.De)
	if !ok || v.Sign() < 0 || v.BitLen() > 256 || e1 != nil || len(num) != 32 || e2 != nil || len(f) != 65 || !enlace.EsDir(de) || q.Desde < 0 || q.Hasta <= q.Desde {
		return cartera.Envio{}, false
	}
	return cartera.Envio{Autorizacion: cadena.Autorizacion{De: common.HexToAddress(de), A: caja, Valor: v, Desde: q.Desde, Hasta: q.Hasta, Numero: [32]byte(num)},
		Red: red, Firma: f}, true
}

// postRecargas entrega una recarga firmada. Repetirla no hace daño.
func (p *Puerta) postRecargas(w http.ResponseWriter, r *http.Request) {
	g := p.recargas
	if g == nil {
		p.falla(w, r, http.StatusNotImplemented, "sin_recargas", "Esta puerta no entrega recargas. Prueba con otra.")
		return
	}
	var q enlace.Recarga
	if !p.leerJSON(w, r, 4096, &q) {
		return
	}
	res, mal := g.pedir(r.Context(), enlace.Origen(r), q)
	if mal != nil {
		if mal.Estado == http.StatusTooManyRequests || mal.Estado == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "60")
		}
		p.falla(w, r, mal.Estado, mal.Codigo, mal.Detalle)
		return
	}
	estado := http.StatusOK
	if res.SinConfirmar {
		estado = http.StatusAccepted
	}
	escribirJSON(w, r, estado, res)
}

var errSinCadena = malRecarga(http.StatusBadGateway, "cadena", "Ahora no se consigue hablar con la cadena. Prueba otra vez en un momento: repetir la misma recarga no hace daño.")

func (g *recargas) pedir(ctx context.Context, de netip.Prefix, q enlace.Recarga) (enlace.RespuestaRecarga, *enlace.Fallo) {
	var nada enlace.RespuestaRecarga
	corto, fin := context.WithTimeout(ctx, 15*time.Second)
	defer fin()
	m, caja, err := g.c.Moneda(corto)
	if err != nil {
		g.p.reg.Warn("no se puede leer la moneda para recargar", "error", err)
		return nada, errSinCadena
	}
	e, ok := leerRecarga(q, m.Liquidador, caja)
	if !ok {
		return nada, malRecarga(http.StatusBadRequest, "recarga", "La recarga está mal escrita.")
	}
	// Antes que nada, la firma: lo falso no gasta ni una lectura de la cadena.
	if e.Revisar(m) != nil {
		return nada, malRecarga(http.StatusUnauthorized, "firma", "La firma no es de esa cuenta, o firma otra cantidad, otro destino o un plazo de más de 15 minutos.")
	}
	if e.Valor.Cmp(recargaMinima) < 0 || e.Valor.Cmp(recargaMaxima) > 0 {
		return nada, malRecarga(http.StatusUnprocessableEntity, "cantidad", "Se puede recargar entre 1 y 1.000 monedas de una vez.")
	}

	x, nueva, mal := g.apuntar(e, de)
	if mal != nil {
		return nada, mal
	}
	if nueva {
		// Una vez empezada se termina, aunque quien la pidió se vaya: puede volver a preguntar cómo quedó.
		go g.entregar(context.WithoutCancel(ctx), e, x, de)
	}
	select {
	case <-x.lista:
		return x.r, x.mal
	case <-ctx.Done():
		return nada, errSinCadena
	}
}

// apuntar reserva sitio para una recarga nueva o devuelve la que ya había con el mismo número.
func (g *recargas) apuntar(e cartera.Envio, de netip.Prefix) (*recargaHecha, bool, *enlace.Fallo) {
	ahora := g.p.ahora()
	g.mu.Lock()
	defer g.mu.Unlock()
	k := claveRecarga{e.De, e.Numero}
	x := g.hechas[k]
	if x != nil && (x.hasta.IsZero() || !x.r.SinConfirmar) {
		return x, false, nil
	}
	if g.activa[e.De] {
		return nil, false, malRecarga(http.StatusConflict, "en_marcha", "Ya hay otra recarga de esa cuenta en marcha. Espera a que termine.")
	}
	if x != nil { // se envió y no constaba: se vuelve a mirar, sin contarla otra vez
		x = &recargaHecha{lista: make(chan struct{}), antes: x.r.Tx}
		g.hechas[k], g.activa[e.De] = x, true
		return x, true, nil
	}
	g.cambiarDeDia(ahora)
	l := g.cuenta[e.De]
	for len(l) > 0 && ahora.Sub(l[0]) >= time.Hour {
		l = l[1:]
	}
	switch {
	case len(l) >= recargasPorHora:
		return nil, false, malRecarga(http.StatusTooManyRequests, "espera", "Esa cuenta ya ha hecho tres recargas en la última hora. Espera un rato.")
	case g.redes[de] >= recargasPorRed && g.p.c.Red.Perfil.Nombre != "local": // en local todo viene de la misma máquina
		return nil, false, malRecarga(http.StatusTooManyRequests, "espera", "Desde tu conexión ya se han hecho muchas recargas hoy. Prueba mañana o con otra puerta.")
	case g.total >= recargasPorDia:
		return nil, false, malRecarga(http.StatusTooManyRequests, "espera", "Esta puerta ya ha entregado hoy todas las recargas que puede. Prueba con otra.")
	}
	g.cuenta[e.De] = append(l, ahora)
	g.redes[de]++
	g.total++
	x = &recargaHecha{lista: make(chan struct{})}
	g.hechas[k], g.activa[e.De] = x, true
	return x, true, nil
}

// entregar habla con la cadena y apunta el resultado.
func (g *recargas) entregar(ctx context.Context, e cartera.Envio, x *recargaHecha, de netip.Prefix) {
	ctx, fin := context.WithTimeout(ctx, plazoRecarga)
	defer fin()
	r, mal, nuestra := g.enviar(ctx, e)
	ahora := g.p.ahora()
	g.mu.Lock()
	delete(g.activa, e.De)
	if mal != nil { // se puede volver a pedir
		delete(g.hechas, claveRecarga{e.De, e.Numero})
	}
	if mal == nil && r.Tx == "" {
		r.Tx = x.antes
	}
	if nuestra && x.antes == "" { // no ha sido culpa de quien recarga: no le cuenta
		if l := g.cuenta[e.De]; len(l) > 0 {
			g.cuenta[e.De] = l[:len(l)-1]
		}
		g.redes[de] = max(0, g.redes[de]-1)
	}
	if r.Tx == "" && x.antes == "" { // no se ha gastado ninguna comisión: si no, trescientas firmas de cuentas vacías dejaban sin recargar a todos hasta el día siguiente
		g.total = max(0, g.total-1)
	}
	x.r, x.mal, x.hasta = r, mal, ahora.Add(recuerdoRecargas)
	g.mu.Unlock()
	close(x.lista)
	if mal == nil {
		g.p.pagos.creditos.quitar(strings.ToLower(e.De.Hex())) // ahora tiene más
	}
}

// enviar mira la hora, el saldo y lo que queda para comisiones, y entrega el envío. TransferirConFirma lo
// ensaya antes de gastar nada: ahí se ve también si esa autorización ya se usó. nuestra dice si el fallo
// es de esta puerta o de la cadena, no de quien recarga.
func (g *recargas) enviar(ctx context.Context, e cartera.Envio) (r enlace.RespuestaRecarga, mal *enlace.Fallo, nuestra bool) {
	ahora, err := g.c.Cadena.Ahora(ctx)
	if err != nil {
		return r, errSinCadena, true
	}
	caducada := malRecarga(http.StatusUnprocessableEntity, "caducada", "La firma de esa recarga ha caducado. Si no llegó a hacerse, haz otra nueva.")
	if ahora+margenRecarga >= e.Hasta {
		return r, caducada, false
	}
	sinSaldo := malRecarga(http.StatusPaymentRequired, "sin_saldo", "Esa cuenta no tiene tantas monedas. Si ya habías hecho esta misma recarga, está hecha: mira tu crédito.")
	saldo, err := g.c.Cadena.Saldo(ctx, e.De)
	if err != nil {
		return r, errSinCadena, true
	}
	if saldo.Cmp(e.Valor) < 0 {
		return r, sinSaldo, false
	}
	sinComision := malRecarga(http.StatusServiceUnavailable, "sin_comision", "Esta puerta no tiene ahora con qué pagar la comisión de la red. Prueba con otra.")
	queda, err := g.c.Comision(ctx)
	if err != nil {
		return r, errSinCadena, true
	}
	if queda.Cmp(sueloComision) < 0 {
		g.p.reg.Warn("a la cartera de servicio solo le queda lo que se guarda para publicar las cuentas: no se entregan recargas")
		return r, sinComision, true
	}
	tx, err := g.c.Cadena.TransferirConFirma(ctx, e.De, e.A, e.Valor, e.Desde, e.Hasta, e.Numero, e.Firma)
	var sinConfirmar *cadena.ErrSinConfirmar
	var sinETH *cadena.ErrSinComision
	rechazo, es := cadena.EsRechazo(err)
	switch {
	case err == nil:
		g.p.reg.Info("recarga entregada", "tx", tx)
		return enlace.RespuestaRecarga{Tx: tx}, nil, false
	case errors.Is(err, cadena.ErrAutorizacionUsada): // la había entregado ya otra puerta, o esta antes de reiniciarse
		return r, nil, false
	case errors.As(err, &sinConfirmar) && len(sinConfirmar.Tx) > 0:
		return enlace.RespuestaRecarga{Tx: sinConfirmar.Tx[len(sinConfirmar.Tx)-1], SinConfirmar: true}, nil, false
	case errors.Is(err, cadena.ErrSinSaldo):
		return r, sinSaldo, false
	case errors.Is(err, cadena.ErrEnsayoTerminado):
		return r, malRecarga(http.StatusConflict, "terminado", "Este ensayo ya ha terminado: sus monedas no se mueven."), false
	case errors.As(err, &sinETH), errors.Is(err, cadena.ErrComisionAlta):
		return r, sinComision, true
	case es && rechazo.Nombre == "AutorizacionFueraDeHora":
		// Arriba no había caducado: es que ese acceso a la cadena va por detrás y para él la firma no ha empezado. La misma sirve en un momento.
		g.p.reg.Warn("una recarga firmada hace nada: el acceso a la cadena va por detrás", "ahora", ahora, "desde", e.Desde)
		return r, errSinCadena, true
	case es:
		return r, malRecarga(http.StatusUnprocessableEntity, "rechazada", "La cadena no acepta esa recarga."), false
	}
	g.p.reg.Warn("no se ha podido entregar una recarga", "error", err)
	return r, errSinCadena, true
}

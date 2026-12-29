package cadena

// Puntos de acceso: ordenadores ajenos que responden preguntas sobre la cadena. Ninguno es de fiar
// por sí solo. Se pregunta lo mismo a varios y solo vale lo que responde igual la mayoría.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

const (
	plazoLlamada    = 8 * time.Second         // cada pregunta a un punto
	relevoLectura   = 1200 * time.Millisecond // si alguien tarda más, se pregunta también a otro
	graciaCabeza    = 700 * time.Millisecond  // cuánto se espera a los lentos cuando ya hay mayoría
	rondasLectura   = 4                       // intentos completos antes de rendirse
	apartadoMentira = 10 * time.Minute        // para quien responde distinto que la mayoría
	apartadoMaximo  = 5 * time.Minute         // para quien falla muchas veces seguidas
	margenHora      = 120                     // segundos entre el último bloque de unos y de otros
	margenBloques   = 600                     // y en número de bloques (en Arbitrum, unos cuatro por segundo)
	maxRespuesta    = 8 << 20                 // bytes que se leen de una respuesta
)

const motivoOtraCadena = "es de otra cadena"

// Errores que otras piezas pueden distinguir con errors.Is.
var (
	ErrSinPuntos     = errors.New("red.json no trae ninguna dirección para consultar la cadena")
	ErrNadieResponde = errors.New("ningún punto de acceso a la cadena responde; comprueba la conexión a internet y vuelve a probar")
	ErrSinMayoria    = errors.New("los puntos de acceso a la cadena no dan la misma respuesta, así que no me fío de ninguno; vuelve a probar en un rato")
	ErrAtrasados     = errors.New("los puntos de acceso a la cadena van atrasados; vuelve a probar en un rato")
	ErrOtraCadena    = errors.New("los puntos de acceso de red.json son de otra cadena")
)

type punto struct {
	nombre string // solo el nombre del servidor: la dirección completa puede llevar una clave privada
	cli    *rpc.Client

	mu     sync.Mutex
	fallos int       // seguidos
	hasta  time.Time // hasta cuándo se le pregunta el último
	motivo string    // por qué está apartado
	cadena bool      // ya ha demostrado ser de la cadena correcta
	espera time.Duration
}

// EstadoPunto cuenta cómo va un punto de acceso, para enseñarlo o guardarlo en un registro.
type EstadoPunto struct {
	Nombre   string        `json:"nombre"`
	Fallos   int           `json:"fallos"`
	Apartado bool          `json:"apartado"`
	Motivo   string        `json:"motivo,omitempty"`
	Tarda    time.Duration `json:"tarda"`
}

type grupo struct {
	puntos   []*punto
	q        int // cuántos deben responder igual
	cadenaID uint64
	plazo    time.Duration
	relevo   time.Duration

	pidiendo chan struct{} // solo uno pregunta por el último bloque; los demás esperan su respuesta

	mu      sync.Mutex
	cabeza  bloque
	leida   time.Time
	frescor time.Duration // cuánto vale un «último bloque» ya consultado
	minimo  uint64        // no se acepta un estado anterior a este bloque
}

// bloque es el punto de la cadena al que se hacen todas las preguntas de una consulta.
type bloque struct {
	numero uint64
	hora   int64
	base   *big.Int // tarifa base
}

// limitado corta las respuestas enormes: un punto malicioso no puede llenar la memoria.
type limitado struct{ http.RoundTripper }

func (l limitado) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.RoundTripper.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = &cuerpoLimitado{ReadCloser: resp.Body, queda: maxRespuesta}
	return resp, nil
}

type cuerpoLimitado struct {
	io.ReadCloser
	queda int64
}

func (c *cuerpoLimitado) Read(b []byte) (int, error) {
	if c.queda <= 0 {
		return 0, errors.New("respuesta demasiado grande")
	}
	if int64(len(b)) > c.queda {
		b = b[:c.queda]
	}
	n, err := c.ReadCloser.Read(b)
	c.queda -= int64(n)
	return n, err
}

// EnvolverTransporte deja que el propio servidor estropee a propósito su acceso a la cadena durante un
// simulacro. nil = nada. Hay que ponerlo antes de llamar a Abrir. Se aplica por dentro del límite de
// tamaño y de la comparación entre puntos: un simulacro no puede saltarse ninguna comprobación.
var EnvolverTransporte func(http.RoundTripper) http.RoundTripper

// clienteHTTP prepara las conexiones. espera es lo que puede tardar el otro lado en empezar a contestar.
func clienteHTTP(espera time.Duration) *http.Client {
	var t http.RoundTripper = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: espera,
		MaxIdleConnsPerHost:   4,
		MaxConnsPerHost:       8,
		IdleConnTimeout:       60 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	if EnvolverTransporte != nil {
		t = EnvolverTransporte(t)
	}
	return &http.Client{
		Transport: limitado{t},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("el punto de acceso intenta mandar a otra dirección")
		},
	}
}

// nuevoGrupo prepara los puntos sin conectar todavía. Dos direcciones del mismo servidor cuentan
// como una: si no, un solo mentiroso podría valer por dos.
func nuevoGrupo(urls []string, cadenaID int64) (*grupo, error) {
	if cadenaID <= 0 {
		return nil, errors.New("red.json: falta el número de la cadena (cadena_id)")
	}
	g := &grupo{cadenaID: uint64(cadenaID), plazo: plazoLlamada, relevo: relevoLectura, frescor: time.Second, pidiendo: make(chan struct{}, 1)}
	vistos := map[string]bool{}
	h := clienteHTTP(plazoLlamada)
	for _, s := range urls {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errors.New("red.json: una de las direcciones de «rpc» no es una dirección https válida")
		}
		sitio := strings.ToLower(u.Host)
		if vistos[sitio] {
			continue
		}
		vistos[sitio] = true
		cli, err := rpc.DialOptions(context.Background(), s, rpc.WithHTTPClient(h))
		if err != nil {
			return nil, fmt.Errorf("no puedo usar el punto de acceso %s: %w", sitio, err)
		}
		g.puntos = append(g.puntos, &punto{nombre: sitio, cli: cli})
	}
	if len(g.puntos) == 0 {
		return nil, ErrSinPuntos
	}
	g.q = len(g.puntos)/2 + 1
	return g, nil
}

func (g *grupo) estado() []EstadoPunto {
	r := make([]EstadoPunto, len(g.puntos))
	for i, p := range g.puntos {
		p.mu.Lock()
		r[i] = EstadoPunto{Nombre: p.nombre, Fallos: p.fallos, Apartado: time.Now().Before(p.hasta), Tarda: p.espera}
		if r[i].Apartado || p.fallos > 0 {
			r[i].Motivo = p.motivo
		}
		p.mu.Unlock()
	}
	return r
}

// orden pone primero a los que funcionan y dice cuántos son. Los apartados quedan al final, pero nunca
// fuera: si no hay otros, se les vuelve a preguntar.
func (g *grupo) orden() ([]*punto, int) {
	type x struct {
		p     *punto
		hasta time.Time
		tarda time.Duration
	}
	ahora := time.Now()
	l := make([]x, len(g.puntos))
	for i, p := range g.puntos {
		p.mu.Lock()
		l[i] = x{p, p.hasta, p.espera}
		if !ahora.Before(p.hasta) {
			l[i].hasta = time.Time{}
		}
		p.mu.Unlock()
	}
	sort.SliceStable(l, func(i, j int) bool {
		if !l[i].hasta.Equal(l[j].hasta) {
			return l[i].hasta.Before(l[j].hasta)
		}
		return l[i].tarda < l[j].tarda
	})
	r, buenos := make([]*punto, len(l)), 0
	for i := range l {
		r[i] = l[i].p
		if l[i].hasta.IsZero() {
			buenos++
		}
	}
	return r, buenos
}

// reganar aparta un rato a quien se ha quedado callado mientras los demás contestaban. Sin esto, un
// punto colgado retrasaría todas las consultas. Si quien ha cortado es la persona, nadie tiene la culpa.
func reganar(ctx context.Context, callados map[*punto]time.Time, paciencia time.Duration) {
	if ctx.Err() != nil {
		return
	}
	for p, t := range callados {
		if time.Since(t) >= paciencia {
			p.mal(errors.New("tarda demasiado en responder"))
		}
	}
}

func (p *punto) bien(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fallos = 0
	if p.espera == 0 {
		p.espera = d
	} else {
		p.espera = (p.espera*7 + d) / 8
	}
}

func (p *punto) mal(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fallos++
	d := time.Second << min(p.fallos-1, 9)
	p.hasta = time.Now().Add(min(d, apartadoMaximo))
	p.motivo = corto(err.Error())
}

func (p *punto) apartar(d time.Duration, motivo string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hasta = time.Now().Add(d)
	p.motivo = motivo
	p.fallos++
}

func corto(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// errBlando: el punto funciona pero todavía no tiene lo que se le pide (un bloque o un recibo nuevo).
type errBlando struct{ texto string }

func (e errBlando) Error() string { return e.texto }

// llamar hace una pregunta a un punto y traduce el resultado: datos, rechazo del contrato, «todavía
// no lo tengo» o fallo del punto.
func (p *punto) llamar(ctx context.Context, plazo time.Duration, cadenaID uint64, metodo string, args ...any) (json.RawMessage, error) {
	ctx, fin := context.WithTimeout(ctx, plazo)
	defer fin()
	if metodo != "eth_chainId" {
		if err := p.comprobarCadena(ctx, plazo, cadenaID); err != nil {
			return nil, err
		}
	}
	t := time.Now()
	var r json.RawMessage
	err := p.cli.CallContext(ctx, &r, metodo, args...)
	if err == nil {
		p.bien(time.Since(t))
		return r, nil
	}
	if rec, ok := comoRechazo(err); ok {
		p.bien(time.Since(t))
		return nil, rec
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, ctx.Err() // lo hemos cortado nosotros: no es culpa suya
	}
	err = sinDireccion(err)
	var re rpc.Error
	if errors.As(err, &re) && esBlando(metodo, re.Error()) {
		p.bien(time.Since(t))
		return nil, errBlando{corto(re.Error())}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("tarda demasiado en responder")
	}
	p.mal(err)
	return nil, err
}

func (p *punto) comprobarCadena(ctx context.Context, plazo time.Duration, cadenaID uint64) error {
	p.mu.Lock()
	ya := p.cadena
	p.mu.Unlock()
	if ya {
		return nil
	}
	b, err := p.llamar(ctx, plazo, cadenaID, "eth_chainId")
	if err != nil {
		return err
	}
	n, err := numeroHex(b)
	if err != nil || !n.IsUint64() || n.Uint64() != cadenaID {
		p.apartar(apartadoMentira, motivoOtraCadena)
		return ErrOtraCadena
	}
	p.mu.Lock()
	if p.motivo == motivoOtraCadena { // se había equivocado antes y ya contesta bien
		p.hasta, p.fallos, p.motivo = time.Time{}, 0, ""
	}
	p.cadena = true
	p.mu.Unlock()
	return nil
}

// sinDireccion quita la dirección completa de los errores de red: puede llevar una clave privada.
func sinDireccion(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func esBlando(metodo, m string) bool {
	m = strings.ToLower(m)
	for _, s := range []string{"header not found", "unsupported block number", "unknown block", "block not found", "missing trie node",
		"blockoutofrange", "out of range", "after last block", "transaction indexing"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	// Algunos puntos contestan así cuando se les pide un recibo que todavía no existe.
	return metodo == "eth_getTransactionReceipt" && strings.Contains(m, "archive")
}

// comoRechazo distingue «el contrato dice que no», que es una respuesta, de un fallo del punto.
func comoRechazo(err error) (*Rechazo, bool) {
	var re rpc.Error
	if !errors.As(err, &re) {
		return nil, false
	}
	var datos []byte
	hay := false
	var de rpc.DataError
	if errors.As(err, &de) {
		if s, ok := de.ErrorData().(string); ok {
			s = strings.TrimPrefix(strings.TrimPrefix(s, "Reverted "), "0x")
			if b, e := hex.DecodeString(s); e == nil {
				datos, hay = b, true
			}
		}
	}
	m := strings.ToLower(re.Error())
	if re.ErrorCode() == 3 || strings.Contains(m, "execution reverted") || strings.Contains(m, "vm execution error") ||
		hay && strings.Contains(m, "revert") {
		return nuevoRechazo(datos), true
	}
	return nil, false
}

func numeroHex(b json.RawMessage) (*big.Int, error) {
	var s string
	if err := json.Unmarshal(b, &s); err != nil || !strings.HasPrefix(s, "0x") || len(s) < 3 || len(s) > 66 {
		return nil, errors.New("respuesta sin número")
	}
	n, ok := new(big.Int).SetString(s[2:], 16)
	if !ok || n.Sign() < 0 {
		return nil, errors.New("respuesta con un número mal escrito")
	}
	return n, nil
}

type contestacion[T any] struct {
	p     *punto
	v     T
	clave string
	err   error
}

// mayoria pregunta lo mismo a varios puntos hasta que q de ellos dan la misma respuesta. La función
// pregunta devuelve el valor y una clave: dos respuestas son iguales si sus claves lo son.
func mayoria[T any](ctx context.Context, g *grupo, pregunta func(context.Context, *punto) (T, string, error)) (T, error) {
	var vacio T
	var ultimo error
	for i := range rondasLectura {
		if i > 0 {
			if err := dormir(ctx, 250*time.Millisecond<<(i-1)); err != nil {
				break
			}
		}
		v, err := unaRonda(ctx, g, pregunta)
		if err == nil {
			return v, nil
		}
		ultimo = err
		if _, si := EsRechazo(err); si || errors.Is(err, ErrOtraCadena) || ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() != nil {
		if ultimo == nil || errors.Is(ultimo, context.Canceled) || errors.Is(ultimo, context.DeadlineExceeded) {
			ultimo = ctx.Err()
		} else {
			ultimo = fmt.Errorf("%w (%w)", ultimo, ctx.Err())
		}
	}
	return vacio, ultimo
}

func unaRonda[T any](ctx context.Context, g *grupo, pregunta func(context.Context, *punto) (T, string, error)) (T, error) {
	var vacio T
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	cola, _ := g.orden()
	c := make(chan contestacion[T], len(cola))
	lanzados, vivos := 0, 0
	callados := map[*punto]time.Time{} // preguntados que todavía no han contestado
	defer func() { reganar(ctx, callados, g.relevo) }()
	lanzar := func() {
		if lanzados == len(cola) {
			return
		}
		p := cola[lanzados]
		lanzados++
		vivos++
		callados[p] = time.Now()
		go func() {
			v, k, err := pregunta(ctx, p)
			if r, si := EsRechazo(err); si { // que el contrato diga que no también es una respuesta
				k = "no:" + string(r.Datos)
			}
			c <- contestacion[T]{p, v, k, err}
		}()
	}
	for range g.q {
		lanzar()
	}
	reloj := time.NewTicker(g.relevo)
	defer reloj.Stop()
	votos := map[string][]contestacion[T]{}
	var fallos []string
	blandos, ajenos := 0, 0
	for vivos > 0 {
		select {
		case <-ctx.Done():
			return vacio, ctx.Err()
		case <-reloj.C:
			lanzar()
		case x := <-c:
			vivos--
			delete(callados, x.p)
			if _, si := EsRechazo(x.err); x.err != nil && !si {
				var b errBlando
				if errors.As(x.err, &b) {
					blandos++
				}
				if errors.Is(x.err, ErrOtraCadena) {
					ajenos++
				}
				fallos = append(fallos, x.p.nombre+": "+corto(x.err.Error()))
				lanzar()
				continue
			}
			votos[x.clave] = append(votos[x.clave], x)
			if len(votos[x.clave]) < g.q {
				if len(votos) > 1 {
					lanzar() // no coinciden: hace falta otro más
				}
				continue
			}
			for k, l := range votos {
				if k == x.clave {
					continue
				}
				for _, otro := range l {
					otro.p.apartar(apartadoMentira, "respondió algo distinto que la mayoría")
				}
			}
			return x.v, x.err
		}
	}
	switch {
	case len(votos) > 1:
		return vacio, ErrSinMayoria
	case len(votos) == 1:
		return vacio, fmt.Errorf("solo responden %d de los %d puntos de acceso y hacen falta %d iguales (%s)",
			uno(votos), len(g.puntos), g.q, strings.Join(fallos, "; "))
	case blandos > 0:
		return vacio, fmt.Errorf("%w (%s)", ErrAtrasados, strings.Join(fallos, "; "))
	case ajenos > 0 && ajenos == len(fallos):
		return vacio, ErrOtraCadena
	default:
		return vacio, fmt.Errorf("%w (%s)", ErrNadieResponde, strings.Join(fallos, "; "))
	}
}

func uno[T any](m map[string][]contestacion[T]) int {
	for _, l := range m {
		return len(l)
	}
	return 0
}

func dormir(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ordenados pregunta algo a todos los que funcionan y devuelve las respuestas buenas. Cuando ya hay
// mayoría solo espera un poco más a los lentos. Si faltan respuestas o las que hay no se parecen (lo
// dice lejos), pregunta también a los apartados y espera a todos.
func ordenados[T any](ctx context.Context, g *grupo, pregunta func(context.Context, *punto) (T, error), lejos func([]T) bool) ([]T, error) {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	type r struct {
		v   T
		err error
		p   *punto
	}
	cola, buenos := g.orden()
	c := make(chan r, len(cola))
	lanzados := 0
	callados := map[*punto]time.Time{}
	defer func() { reganar(ctx, callados, graciaCabeza) }()
	lanzar := func(hasta int) {
		for ; lanzados < min(hasta, len(cola)); lanzados++ {
			p := cola[lanzados]
			callados[p] = time.Now()
			go func() {
				v, err := pregunta(ctx, p)
				c <- r{v, err, p}
			}()
		}
	}
	lanzar(max(buenos, g.q))
	var l []T
	var fallos []string
	ajenos := 0
	var gracia <-chan time.Time
	for len(callados) > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-gracia:
			if !lejos(l) {
				return l, nil
			}
			gracia = nil
			lanzar(len(cola))
		case x := <-c:
			delete(callados, x.p)
			if x.err != nil {
				if errors.Is(x.err, ErrOtraCadena) {
					ajenos++
				}
				fallos = append(fallos, x.p.nombre+": "+corto(x.err.Error()))
				lanzar(lanzados + 1)
				continue
			}
			l = append(l, x.v)
			if len(l) == g.q {
				t := time.NewTimer(graciaCabeza)
				defer t.Stop()
				gracia = t.C
			}
			if len(callados) == 0 && len(l) >= g.q && lejos(l) {
				lanzar(len(cola))
			}
		}
	}
	if len(l) >= g.q {
		return l, nil
	}
	if ajenos > 0 && ajenos == len(fallos) && len(l) == 0 {
		return nil, ErrOtraCadena
	}
	if len(l) == 0 {
		return nil, fmt.Errorf("%w (%s)", ErrNadieResponde, strings.Join(fallos, "; "))
	}
	return nil, fmt.Errorf("solo responden %d de los %d puntos de acceso y hacen falta %d (%s)", len(l), len(g.puntos), g.q, strings.Join(fallos, "; "))
}

// numeroQ pregunta una cantidad y se queda con la q más alta: con todos los puntos respondiendo, un
// mentiroso no puede subirla ni bajarla más allá de lo que dicen los honrados.
func (g *grupo) numeroQ(ctx context.Context, metodo string, args ...any) (*big.Int, error) {
	var ultimo error
	for i := range rondasLectura {
		if i > 0 {
			if err := dormir(ctx, 250*time.Millisecond<<(i-1)); err != nil {
				return nil, err
			}
		}
		l, err := ordenados(ctx, g, func(ctx context.Context, p *punto) (*big.Int, error) {
			b, err := p.llamar(ctx, g.plazo, g.cadenaID, metodo, args...)
			if err != nil {
				return nil, err
			}
			return numeroHex(b)
		}, func([]*big.Int) bool { return false })
		if err == nil {
			sort.Slice(l, func(i, j int) bool { return l[i].Cmp(l[j]) > 0 })
			return l[g.q-1], nil
		}
		ultimo = err
	}
	return nil, ultimo
}

func (g *grupo) guardada() (bloque, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cabeza, time.Since(g.leida) < g.frescor && g.cabeza.numero >= g.minimo && g.cabeza.numero > 0
}

// ultimo devuelve el bloque más nuevo que tienen al menos q puntos. Para la hora se hace lo mismo.
func (g *grupo) ultimo(ctx context.Context) (bloque, error) {
	if b, ok := g.guardada(); ok {
		return b, nil
	}
	select {
	case g.pidiendo <- struct{}{}:
		defer func() { <-g.pidiendo }()
	case <-ctx.Done():
		return bloque{}, ctx.Err()
	}
	if b, ok := g.guardada(); ok { // mientras esperábamos, otro ya lo ha preguntado
		return b, nil
	}
	var err error
	limite := time.Now().Add(20 * time.Second)
	for i := 0; ; i++ {
		var b bloque
		b, err = g.pedirCabeza(ctx)
		if err == nil {
			g.mu.Lock()
			if b.numero >= g.minimo {
				g.cabeza, g.leida = b, time.Now()
				g.mu.Unlock()
				return b, nil
			}
			g.mu.Unlock()
			err = ErrAtrasados
		}
		if ctx.Err() != nil {
			return bloque{}, ctx.Err()
		}
		if time.Now().After(limite) || errors.Is(err, ErrOtraCadena) || i >= rondasLectura && !errors.Is(err, ErrAtrasados) {
			return bloque{}, err
		}
		if e := dormir(ctx, min(250*time.Millisecond<<min(i, 3), time.Second)); e != nil {
			return bloque{}, e
		}
	}
}

// racimo busca q respuestas que se parezcan (que no se separen más de margen) y devuelve la menor de
// ellas, empezando por las más altas. Entre q puntos siempre hay alguno honrado, así que el resultado
// está cerca de la verdad aunque otros mientan, vayan atrasados o no contesten.
func racimo(l []int64, q int, margen int64) (int64, bool) {
	l = append([]int64(nil), l...)
	sort.Slice(l, func(i, j int) bool { return l[i] > l[j] })
	for i := 0; i+q <= len(l); i++ {
		if l[i]-l[i+q-1] <= margen {
			return l[i+q-1], true
		}
	}
	return 0, false
}

func (g *grupo) pedirCabeza(ctx context.Context) (bloque, error) {
	juntos := func(l []bloque) (bloque, bool) {
		var ns, hs []int64
		for _, b := range l {
			ns, hs = append(ns, int64(b.numero)), append(hs, b.hora)
		}
		n, ok1 := racimo(ns, g.q, margenBloques)
		h, ok2 := racimo(hs, g.q, margenHora)
		return bloque{numero: uint64(n), hora: h}, ok1 && ok2
	}
	l, err := ordenados(ctx, g, func(ctx context.Context, p *punto) (bloque, error) {
		b, err := p.llamar(ctx, g.plazo, g.cadenaID, "eth_getBlockByNumber", "latest", false)
		if err != nil {
			return bloque{}, err
		}
		return leerBloque(b)
	}, func(l []bloque) bool { _, ok := juntos(l); return !ok })
	if err != nil {
		return bloque{}, err
	}
	r, ok := juntos(l)
	if !ok {
		return bloque{}, ErrSinMayoria
	}
	sort.Slice(l, func(i, j int) bool { return l[i].base.Cmp(l[j].base) > 0 })
	r.base = l[g.q-1].base
	return r, nil
}

func leerBloque(b json.RawMessage) (bloque, error) {
	var x struct {
		Numero *hexutil.Uint64 `json:"number"`
		Hora   *hexutil.Uint64 `json:"timestamp"`
		Base   *hexutil.Big    `json:"baseFeePerGas"`
	}
	if err := json.Unmarshal(b, &x); err != nil || x.Numero == nil || x.Hora == nil || uint64(*x.Hora) > 1<<40 || uint64(*x.Numero) > 1<<60 {
		return bloque{}, errors.New("respuesta sin bloque")
	}
	r := bloque{numero: uint64(*x.Numero), hora: int64(*x.Hora), base: new(big.Int)}
	if x.Base != nil {
		r.base = x.Base.ToInt()
	}
	return r, nil
}

// alMenos obliga a que las próximas lecturas vean ya lo que acabamos de escribir.
func (g *grupo) alMenos(n uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.minimo = max(g.minimo, n)
	g.leida = time.Time{}
}

// olvidar hace que la próxima lectura vuelva a preguntar cuál es el último bloque.
func (g *grupo) olvidar() {
	g.mu.Lock()
	g.leida = time.Time{}
	g.mu.Unlock()
}

// ver llama a una función de solo lectura de un contrato en un bloque concreto.
func (g *grupo) ver(ctx context.Context, n uint64, de, a common.Address, datos []byte) ([]byte, error) {
	m := map[string]any{"to": a, "input": hexutil.Bytes(datos)}
	if de != (common.Address{}) {
		m["from"] = de
	}
	return mayoria(ctx, g, func(ctx context.Context, p *punto) ([]byte, string, error) {
		b, err := p.llamar(ctx, g.plazo, g.cadenaID, "eth_call", m, hexutil.Uint64(n))
		if err != nil {
			return nil, "", err
		}
		var h hexutil.Bytes
		if err := json.Unmarshal(b, &h); err != nil {
			return nil, "", errors.New("respuesta mal escrita")
		}
		return h, "si:" + string(h), nil
	})
}

// codigo dice si en una dirección hay un contrato.
func (g *grupo) codigo(ctx context.Context, n uint64, a common.Address) ([]byte, error) {
	return mayoria(ctx, g, func(ctx context.Context, p *punto) ([]byte, string, error) {
		b, err := p.llamar(ctx, g.plazo, g.cadenaID, "eth_getCode", a, hexutil.Uint64(n))
		if err != nil {
			return nil, "", err
		}
		var h hexutil.Bytes
		if err := json.Unmarshal(b, &h); err != nil {
			return nil, "", errors.New("respuesta mal escrita")
		}
		return h, string(h), nil
	})
}

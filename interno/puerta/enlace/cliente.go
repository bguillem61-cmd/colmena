package enlace

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"colmena/interno/sobre"
)

// ErrInterna: una dirección que ningún programa de la red debe visitar por encargo de otro.
var ErrInterna = errors.New("dirección interna: no se visita")

// Redes que no son de internet, además de las que ya reconoce netip.
var reservadas = func() []netip.Prefix {
	var r []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"100::/64", "2001::/23", "2001:db8::/32", "3fff::/20", "5f00::/16", "fec0::/10",
	} {
		r = append(r, netip.MustParsePrefix(s))
	}
	return r
}()

// Prefijos IPv6 que llevan dentro una dirección IPv4.
var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96")
	nat64l = netip.MustParsePrefix("64:ff9b:1::/48")
	seis4  = netip.MustParsePrefix("2002::/16")
)

// EsInterna dice si una dirección es de la propia máquina, de una red privada, de enlace local (donde
// los proveedores guardan los datos de cada servidor) o reservada.
func EsInterna(a netip.Addr) bool {
	if !a.IsValid() {
		return true
	}
	a = a.WithZone("").Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || a.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range reservadas {
		if p.Contains(a) {
			return true
		}
	}
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64.Contains(a), b[0] == 0 && b[1] == 0 && b[2] == 0 && b[3] == 0 && b[4] == 0 && b[5] == 0 && b[6] == 0 && b[7] == 0:
			// NAT64 y las antiguas «compatibles con IPv4».
			return EsInterna(netip.AddrFrom4([4]byte(b[12:16])))
		case nat64l.Contains(a):
			return true
		case seis4.Contains(a):
			return EsInterna(netip.AddrFrom4([4]byte(b[2:6])))
		}
	}
	return false
}

// vigilado comprueba cada petición y cada redirección antes de salir, y otra vez al conectar.
type vigilado struct {
	base       *http.Transport
	local      bool
	intermedio sync.Map // host:puerto del intermediario (proxy) configurado en este ordenador
}

// NuevoHTTP crea el cliente HTTP de todos los programas. Con local = false solo admite https y nunca
// conecta con direcciones internas, tampoco tras resolver el nombre o seguir una redirección.
func NuevoHTTP(local bool) *http.Client {
	v := &vigilado{base: http.DefaultTransport.(*http.Transport).Clone(), local: local}
	v.base.MaxIdleConnsPerHost = 16
	v.base.Proxy = func(r *http.Request) (*url.URL, error) {
		u, err := http.ProxyFromEnvironment(r)
		if err == nil && u != nil {
			v.intermedio.Store(conPuerto(u), true)
		}
		return u, err
	}
	libre := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}
	preso := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second, Control: controlar}
	v.base.DialContext = func(ctx context.Context, red, dir string) (net.Conn, error) {
		if _, es := v.intermedio.Load(dir); es || v.local {
			return libre.DialContext(ctx, red, dir)
		}
		return preso.DialContext(ctx, red, sinPreguntar(dir))
	}
	return &http.Client{Transport: v, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 || r.Method != http.MethodGet {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

// controlar se llama con la dirección numérica final, justo antes de conectar.
func controlar(_, dir string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(dir)
	if err != nil || EsInterna(ap.Addr()) {
		return ErrInterna
	}
	return nil
}

func conPuerto(u *url.URL) string {
	p := u.Port()
	if p == "" {
		switch u.Scheme {
		case "https":
			p = "443"
		case "socks5", "socks5h":
			p = "1080"
		default:
			p = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), p)
}

func (v *vigilado) RoundTrip(r *http.Request) (*http.Response, error) {
	if !v.local {
		if err := ComprobarURL(r.URL); err != nil {
			return nil, err
		}
		// Con intermediario es él quien resuelve el nombre: aquí se mira también, si se puede.
		if u, err := http.ProxyFromEnvironment(r); err == nil && u != nil {
			if err := resolver(r.Context(), r.URL.Hostname()); err != nil {
				return nil, err
			}
		}
	}
	return v.base.RoundTrip(r)
}

func (v *vigilado) CloseIdleConnections() { v.base.CloseIdleConnections() }

// SinCertificado dice si vale una puerta sin https: solo en una red de prueba (interno/descarga lo pregunta).
func (v *vigilado) SinCertificado() bool { return v.local }

func resolver(ctx context.Context, nombre string) error {
	if _, err := netip.ParseAddr(nombre); err == nil {
		return nil // ya la ha mirado ComprobarURL
	}
	ctx, fin := context.WithTimeout(ctx, 2*time.Second)
	defer fin()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", nombre)
	if err != nil {
		return nil // este ordenador no resuelve nombres por sí mismo; decide el intermediario
	}
	for _, a := range ips {
		if EsInterna(a) {
			return ErrInterna
		}
	}
	return nil
}

// ComprobarURL rechaza lo que no sea https normal hacia un nombre o dirección de internet.
func ComprobarURL(u *url.URL) error {
	if u.Scheme != "https" {
		return errors.New("solo se admiten direcciones https")
	}
	if u.User != nil {
		return errors.New("dirección con usuario: no se admite")
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h == "" {
		return errors.New("dirección sin nombre de servidor")
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if EsInterna(a) {
			return ErrInterna
		}
		return nil
	}
	// Formas raras de escribir una dirección numérica: 127.1, 0x7f000001, 2130706433.
	ult := h[strings.LastIndexByte(h, '.')+1:]
	if _, err := strconv.ParseUint(ult, 0, 64); err == nil || strings.HasPrefix(ult, "0x") {
		return ErrInterna
	}
	if !strings.Contains(h, ".") {
		return ErrInterna
	}
	for _, s := range []string{".localhost", ".local", ".internal", ".intranet", ".lan", ".home.arpa", ".corp", ".private"} {
		if strings.HasSuffix(h, s) {
			return ErrInterna
		}
	}
	return nil
}

type alLlegar struct{}

// AlLlegar hace que, al leer una respuesta pedida con ese contexto, se llame a f con los bytes que van llegando.
func AlLlegar(ctx context.Context, f func(n int)) context.Context {
	return context.WithValue(ctx, alLlegar{}, f)
}

// Lo que tiene que llegar, como poco, en cada rato. Variables para probarlo sin esperar.
var (
	ratoParado   = 30 * time.Second
	minimoEnRato = int64(600_000) // 20 KB por segundo
)

// SinPararse da un contexto para pedir algo grande. En vez de un plazo fijo, que en una línea lenta no llega nunca, se corta si deja de llegar.
func SinPararse(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, corta := context.WithCancel(ctx)
	var van atomic.Int64
	go func() {
		t := time.NewTicker(ratoParado)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if van.Swap(0) < minimoEnRato {
					corta()
					return
				}
			}
		}
	}()
	return AlLlegar(ctx, func(n int) { van.Add(int64(n)) }), corta
}

type contado struct {
	io.Reader
	f func(int)
}

func (c contado) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.f(n)
	return n, err
}

// Pedir envía una petición JSON y lee la respuesta. Los errores del servidor llegan como *Fallo.
func Pedir(ctx context.Context, c *http.Client, metodo, dir string, cuerpo, destino any, max int64) (int, error) {
	var datos []byte
	if cuerpo != nil {
		var err error
		if datos, err = json.Marshal(cuerpo); err != nil {
			return 0, err
		}
	}
	return PedirBytes(ctx, c, metodo, dir, datos, destino, max)
}

// PedirBytes es como Pedir con el cuerpo ya escrito. Si destino es *[]byte recibe los bytes tal cual.
func PedirBytes(ctx context.Context, c *http.Client, metodo, dir string, datos []byte, destino any, max int64) (int, error) {
	var lector io.Reader
	gz := false
	if datos != nil {
		if len(datos) > 1024 {
			datos, gz = Comprimir(datos), true
		}
		lector = bytes.NewReader(datos)
	}
	r, err := http.NewRequestWithContext(ctx, metodo, dir, lector)
	if err != nil {
		return 0, err
	}
	if datos != nil {
		r.Header.Set("Content-Type", "application/json")
		if gz {
			r.Header.Set("Content-Encoding", "gzip")
		}
	}
	resp, err := c.Do(r)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	cuerpo := io.Reader(resp.Body)
	if f, si := ctx.Value(alLlegar{}).(func(int)); si {
		cuerpo = contado{cuerpo, f}
	}
	b, err := io.ReadAll(io.LimitReader(cuerpo, max+1))
	if err != nil {
		return resp.StatusCode, err
	}
	if int64(len(b)) > max {
		return resp.StatusCode, errors.New("respuesta demasiado grande")
	}
	return resp.StatusCode, Interpretar(resp.StatusCode, resp.Header, b, destino)
}

// Interpretar convierte una respuesta ya leída en datos o en *Fallo.
func Interpretar(estado int, cab http.Header, b []byte, destino any) error {
	if estado < 200 || estado > 299 {
		f := &Fallo{}
		if json.Unmarshal(b, f) != nil || f.Codigo == "" {
			f = &Fallo{Codigo: "http_" + strconv.Itoa(estado), Detalle: fmt.Sprintf("el servidor contestó con el código %d", estado)}
		}
		f.Estado = estado
		if s, err := strconv.Atoi(cab.Get("Retry-After")); err == nil && s >= 0 && s <= 3600 {
			f.Espera = time.Duration(s) * time.Second
		}
		return f
	}
	switch d := destino.(type) {
	case nil:
	case *[]byte:
		*d = b
	default:
		if estado == http.StatusNoContent {
			return nil
		}
		// Las puertas preguntan a otras que no conocen. Una que contestaba dos megas de ceros, cuatro KB por la línea, hacía ocupar 150 al leerlos.
		if sobre.DeMas(b) || json.Unmarshal(b, destino) != nil {
			return errors.New("respuesta ilegible del servidor")
		}
	}
	return nil
}

var compresores = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return w }}

func Comprimir(b []byte) []byte {
	var o bytes.Buffer
	w := compresores.Get().(*gzip.Writer)
	defer compresores.Put(w)
	w.Reset(&o)
	w.Write(b)
	w.Close()
	return o.Bytes()
}

// ErrGrande: el cuerpo pasa del límite, comprimido o no.
var ErrGrande = errors.New("cuerpo demasiado grande")

// Descomprimir nunca devuelve más de max bytes: una bomba comprimida se corta.
func Descomprimir(r io.Reader, max int64) ([]byte, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, ErrComprimido
	}
	b, err := io.ReadAll(io.LimitReader(z, max+1))
	if err != nil {
		return nil, ErrComprimido
	}
	if int64(len(b)) > max {
		return nil, ErrGrande
	}
	return b, nil
}

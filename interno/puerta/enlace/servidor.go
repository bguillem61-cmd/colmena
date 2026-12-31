package enlace

import (
	"context"
	"math/rand/v2"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"
)

var ipEnNombre = regexp.MustCompile(`(?:^|[.-])(\d{1,3})[.-](\d{1,3})[.-](\d{1,3})[.-](\d{1,3})[.]?$`)

// Servidor dice de quién es la dirección de una puerta, para contar servidores y no direcciones: con uno solo y un solo dominio se tienen todos los
// nombres y puertos que se quiera. Es su red de internet (/24 o /48), si se ha llegado a ella (a) o la dice el nombre; si no, su dominio. En la red
// de pruebas de una sola máquina, cada puerto hace de servidor.
func Servidor(u string, a netip.Addr) string {
	x, err := url.Parse(u)
	if err != nil {
		return u
	}
	h := strings.ToLower(strings.TrimSuffix(x.Hostname(), "."))
	if b, err := netip.ParseAddr(h); err == nil {
		a = b
	}
	for _, s := range []string{".sslip.io", ".nip.io"} { // el nombre lleva dentro la dirección, y vale cualquiera
		if n, es := strings.CutSuffix(h, s); es && !a.IsValid() {
			if m := ipEnNombre.FindStringSubmatch(n); m != nil {
				a, _ = netip.ParseAddr(strings.Join(m[1:], "."))
			}
		}
	}
	switch {
	case a.IsLoopback() || h == "localhost":
		return strings.ToLower(x.Host)
	case a.IsValid():
		return RedDe(a).String()
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return d
	}
	return h
}

// VerDireccion apunta a qué dirección de internet se conecta la petición que se haga a u con ese contexto. No vale si hay un intermediario por
// medio, o si no se ha llegado a conectar.
func VerDireccion(ctx context.Context, u string) (context.Context, func() netip.Addr) {
	var mu sync.Mutex
	var a netip.Addr
	directa := false
	x, err := url.Parse(u)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GetConn: func(a string) { mu.Lock(); directa = err == nil && strings.EqualFold(a, conPuerto(x)); mu.Unlock() },
			GotConn: func(i httptrace.GotConnInfo) {
				ap, err := netip.ParseAddrPort(i.Conn.RemoteAddr().String())
				mu.Lock()
				if a = (netip.Addr{}); err == nil && directa {
					a = ap.Addr().WithZone("").Unmap()
				}
				mu.Unlock()
			},
		}), func() netip.Addr {
			mu.Lock()
			defer mu.Unlock()
			return a
		}
}

// Variadas pone unas direcciones en un orden al azar, pero primero una de cada servidor, después otra de cada uno, y así: por muchas que tenga uno
// solo, no va delante de las de los demás. de dice en qué servidor está cada una; si da vacío, se mira por su nombre.
func Variadas(us []string, de func(string) string) []string {
	r := slices.Clone(us)
	rand.Shuffle(len(r), func(i, j int) { r[i], r[j] = r[j], r[i] })
	van, vez := map[string]int{}, map[string]int{}
	for _, u := range r {
		s := ""
		if de != nil {
			s = de(u)
		}
		if s == "" {
			s = Servidor(u, netip.Addr{})
		}
		vez[u] = van[s]
		van[s]++
	}
	slices.SortStableFunc(r, func(a, b string) int { return vez[a] - vez[b] })
	return r
}

package enlace

import (
	"net"
	"net/netip"
	"strings"
)

// sinPreguntar cambia «1-2-3-4.sslip.io:443» por «1.2.3.4:443»: el nombre ya dice la dirección. Los servidores del
// proyecto se llaman así, y ese servicio de nombres es gratuito y de otra gente: si falla o miente, los programas
// llegan igual a las puertas y a los puestos. El certificado se sigue comprobando con el nombre.
func sinPreguntar(dir string) string {
	h, puerto, err := net.SplitHostPort(dir)
	if err != nil {
		return dir
	}
	for _, s := range []string{".sslip.io", ".nip.io"} {
		if x, es := strings.CutSuffix(strings.ToLower(h), s); es {
			if a, err := netip.ParseAddr(strings.ReplaceAll(x, "-", ".")); err == nil && a.Is4() {
				return net.JoinHostPort(a.String(), puerto)
			}
		}
	}
	return dir
}

// Paquete simulacro: averías provocadas a propósito, reversibles y con fecha de fin, para demostrar en
// la red de verdad que todo aguanta. Solo las puede pedir una orden firmada (interno/cuidador).
package simulacro

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Averías que entiende el servicio. «parar» la hace el cuidador desde fuera.
const (
	SinAzar         = "sin-azar"         // ningún servidor de azar contesta
	AzarFalso       = "azar-falso"       // contestan con la firma cambiada
	AzarViejo       = "azar-viejo"       // contestan con una ronda antigua, auténtica
	SinCadena       = "sin-cadena"       // ningún acceso a la cadena contesta
	CadenaMentirosa = "cadena-mentirosa" // el primer acceso a la cadena miente
)

// Texto es lo que el cuidador deja escrito mientras dura una avería: cuál es y a qué hora (unix) termina.
func Texto(tipo string, fin int64) string { return fmt.Sprintf("%s %d\n", tipo, fin) }

// Vigente lee ese texto. Pasada su hora, o si no dice ninguna, no hay avería: termina sola aunque la máquina se
// haya apagado a mitad y nadie llegue a borrar el fichero.
func Vigente(texto string, ahora time.Time) string {
	var tipo string
	var fin int64
	if n, _ := fmt.Sscan(texto, &tipo, &fin); n < 2 || ahora.Unix() >= fin {
		return ""
	}
	return tipo
}

// Averia lee qué hay que romper ahora mismo. El fichero lo pone y lo quita el cuidador.
type Averia struct {
	Ruta string

	mu    sync.Mutex
	visto time.Time
	tipo  string
}

func Nueva(ruta string) *Averia { return &Averia{Ruta: ruta} }

func (a *Averia) Tipo() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.visto) > 500*time.Millisecond {
		b, _ := os.ReadFile(a.Ruta) // si no hay fichero no hay avería
		a.visto = time.Now()
		a.tipo = Vigente(string(b), a.visto)
	}
	return a.tipo
}

type transporte func(*http.Request) (*http.Response, error)

func (t transporte) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func base(rt http.RoundTripper) http.RoundTripper {
	if rt == nil {
		return http.DefaultTransport
	}
	return rt
}

var ronda = regexp.MustCompile(`/public/(\d+)$`)

// Azar envuelve las peticiones al servicio de azar público.
func (a *Averia) Azar(rt http.RoundTripper) http.RoundTripper {
	rt = base(rt)
	return transporte(func(r *http.Request) (*http.Response, error) {
		switch a.Tipo() {
		case SinAzar:
			return nil, errors.New("simulacro: sin azar público")
		case AzarFalso:
			return cambiar(rt, r, func(b []byte) []byte { return girar(b, `"signature":"`) })
		case AzarViejo:
			m := ronda.FindStringSubmatch(r.URL.Path)
			if m == nil {
				break
			}
			n, _ := strconv.ParseUint(m[1], 10, 64)
			if n < 2000 {
				break
			}
			q := r.Clone(r.Context())
			q.URL.Path = strings.TrimSuffix(q.URL.Path, m[1]) + strconv.FormatUint(n-1000, 10)
			// Se dice que es la ronda pedida: solo la firma delata el engaño.
			return cambiar(rt, q, func(b []byte) []byte {
				return bytes.Replace(b, []byte(strconv.FormatUint(n-1000, 10)), []byte(m[1]), 1)
			})
		}
		return rt.RoundTrip(r)
	})
}

// Cadena envuelve los accesos a la cadena. primero es el servidor que miente en «cadena-mentirosa».
func (a *Averia) Cadena(rt http.RoundTripper, primero string) http.RoundTripper {
	rt = base(rt)
	return transporte(func(r *http.Request) (*http.Response, error) {
		switch a.Tipo() {
		case SinCadena:
			return nil, errors.New("simulacro: sin acceso a la cadena")
		case CadenaMentirosa:
			if r.URL.Host == primero {
				return cambiar(rt, r, func(b []byte) []byte { return girar(b, `"result":"0x`) })
			}
		}
		return rt.RoundTrip(r)
	})
}

// girar cambia la última cifra hexadecimal del valor que sigue a la marca.
func girar(b []byte, marca string) []byte {
	i := bytes.Index(b, []byte(marca))
	if i < 0 {
		return b
	}
	i += len(marca)
	f := bytes.IndexByte(b[i:], '"')
	if f <= 0 {
		return b
	}
	b = append([]byte(nil), b...)
	if k := i + f - 1; b[k] == '1' {
		b[k] = '2'
	} else {
		b[k] = '1'
	}
	return b
}

func cambiar(rt http.RoundTripper, r *http.Request, f func([]byte) []byte) (*http.Response, error) {
	x, err := rt.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(x.Body, 4<<20))
	x.Body.Close()
	if err != nil {
		return nil, err
	}
	b = f(b)
	x.Body, x.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
	x.Header.Del("Content-Length")
	return x, nil
}

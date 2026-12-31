//go:build pruebas

package cliente

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"golang.org/x/time/rate"
)

// lenta es la conexión a internet de una persona: todo lo que baja comparte los mismos megabits.
type lenta struct {
	net.Conn
	l *rate.Limiter
}

func (c lenta) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b[:min(len(b), 16<<10)])
	if n > 0 {
		c.l.WaitN(context.Background(), n)
	}
	return n, err
}

func conMegabits(m float64) *http.Client {
	l := rate.NewLimiter(rate.Limit(m*1e6/8), 64<<10)
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, red, dir string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, red, dir)
		if x, si := c.(*net.TCPConn); si {
			x.SetReadBuffer(32 << 10) // que no se adelante al límite
		}
		return lenta{c, l}, err
	}}}
}

// Cuatro servidores tramposos llenan los sitios para equipos nuevos de tres puertas honradas con anuncios del tamaño máximo. Con 5 megabits, y con
// uno y medio, quien llega nuevo ve igual a un equipo de fuera. Y una puerta que da su lista con cuentagotas no le hace esperar más de unos segundos.
func TestConUnaConexionLenta(t *testing.T) {
	c := montar(t, 3, time.Millisecond)
	c.listo()
	ctx := context.Background()
	azar := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "abcdefghijklmnopqrstuvwxyz0123456789"[rand.IntN(36)]
		}
		return string(b)
	}
	kl := strings.ToLower(c.red.Red.Contratos.Liquidador)
	mala := func(da func(w http.ResponseWriter)) string {
		k := falsos.Clave()
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.URL.Path == "/v1/hola" {
				x, _ := enlace.FirmarHola(k, kl, q.Host, q.URL.Query().Get("reto"), "x", time.Now())
				json.NewEncoder(w).Encode(enlace.ConSobre{Sobre: x})
				return
			}
			da(w)
		}))
		t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
		return s.URL
	}
	for range 4 {
		var vs []contestadores.Vista
		for range 64 {
			k := falsos.Clave()
			x, _ := cifrado.NuevaClave()
			a := tipos.Contestador{ClaveX: sobre.B64.EncodeToString(x.PublicKey().Bytes()), Responsable: azar(80), Contacto: azar(160), Pais: "ES"}
			for range 12 {
				a.Puertas = append(a.Puertas, "https://"+azar(60)+".example")
			}
			s, err := contestadores.Firmar(k, c.red.Red, a, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			vs = append(vs, contestadores.Vista{Nodo: falsos.Dir(k), Sobre: &s, EnLinea: true})
		}
		u := mala(func(w http.ResponseWriter) {
			json.NewEncoder(w).Encode(contestadores.Respuesta{Contestadores: vs, Puertas: []string{}})
		})
		for _, x := range c.ss {
			http.Get(x.URL + "/v1/contestadores?soy=" + u)
		}
		time.Sleep(100 * time.Millisecond)
	}
	lista := func(u string) (r contestadores.Respuesta) {
		enlace.Pedir(ctx, http.DefaultClient, "GET", u+"/v1/contestadores", nil, &r, contestadores.MaxRespuesta)
		return r
	}
	c.espera("las listas están llenas", func() bool {
		for _, x := range c.ss {
			if len(lista(x.URL).Contestadores) < 257 {
				return false
			}
		}
		return true
	})
	n, _ := c.forastero("Taller de Ana")
	c.espera("Ana en las tres puertas", func() bool {
		en := 0
		for _, x := range c.ss {
			for _, y := range lista(x.URL).Contestadores {
				if y.Nodo == n.Dir() {
					en++
				}
			}
		}
		return en == 3
	})
	b, _ := json.Marshal(lista(c.ss[0].URL))
	t.Logf("cada lista: %.2f MB, %.2f comprimida", float64(len(b))/1e6, float64(len(enlace.Comprimir(b)))/1e6)
	for _, x := range []struct {
		megabits float64
		gotas    bool
	}{{5, false}, {5, true}, {1.5, false}} {
		red := c.red.Red
		if x.gotas {
			red.Puertas = append(red.Puertas[:3:3], mala(func(w http.ResponseWriter) {
				for range 150 {
					fmt.Fprint(w, " ")
					if http.NewResponseController(w).Flush() != nil {
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
			}))
		}
		g := contestadores.NuevaGuia(contestadores.ConfigGuia{Red: red, HTTP: conMegabits(x.megabits)})
		ini := time.Now()
		err := g.Mirar(ctx)
		ana := false
		for _, r := range g.Responsables() {
			ana = ana || r.Nombre == "Taller de Ana"
		}
		t.Logf("con %.1f megabits (una con cuentagotas: %v): %.1f s, conoce a %d", x.megabits, x.gotas, time.Since(ini).Seconds(), len(g.Responsables()))
		if err != nil || !ana || time.Since(ini) > 9*time.Second {
			t.Error("no ve a Ana, o tarda demasiado:", err)
		}
	}
}

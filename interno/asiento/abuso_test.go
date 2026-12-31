package asiento

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Escenarios de la revisión de seguridad: pocas conexiones de un desconocido contra un puesto con los límites
// del perfil público.

// conOrigen deja que una prueba haga como que llega de cualquier dirección.
func conOrigen(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d := r.Header.Get("X-Prueba-Origen"); d != "" {
			r.RemoteAddr = d + ":4000"
		}
		h.ServeHTTP(w, r)
	})
}

const puertaDeRed = "198.51.100.9" // la dirección de una puerta de red.json

func bancoPublico(t *testing.T, enVuelo int64) *banco {
	return nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			l := LimitesNormales(perfilNormal())
			l.MinLibre = 0
			if enVuelo > 0 {
				l.EnVuelo = enVuelo
			}
			c.Limites = &l
			c.Reglas.Red.Puertas = []string{"https://" + puertaDeRed}
		}
	})
}

// servir pone un puesto detrás de las mismas defensas que un servidor de verdad.
func (b *banco) servir(i int) *httptest.Server {
	d := puerta.NuevaDefensa(false, slog.New(slog.DiscardHandler))
	s := httptest.NewUnstartedServer(nil)
	s.Config = puerta.Servidor(conOrigen(d.Poner(b.as[i].Rutas())), nil)
	s.Start()
	b.t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s
}

// enviar manda un cuerpo como lo manda otro servidor de la red: comprimido.
func enviar(t *testing.T, s *httptest.Server, origen, ruta string, v any) (int, string, time.Duration) {
	t.Helper()
	r, _ := http.NewRequest("POST", s.URL+ruta, bytes.NewReader(enlace.Comprimir(js(v))))
	r.Header.Set("Content-Encoding", "gzip")
	r.Header.Set("X-Prueba-Origen", origen)
	ini := time.Now()
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var e cuerpoError
	json.Unmarshal(b, &e)
	return resp.StatusCode, e.Error, time.Since(ini)
}

func aMedias(t *testing.T, s *httptest.Server, origen, cabeceras string, principio []byte) {
	t.Helper()
	c, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	fmt.Fprintf(c, "POST /v1/objetos HTTP/1.1\r\nHost: x\r\nX-Prueba-Origen: %s\r\n%s\r\n\r\n", origen, cabeceras)
	c.Write(principio)
}

// insistir ocupa un sitio todo el tiempo que puede: manda mucho de golpe, después lo justo para que no la corten, y
// cuando la cortan vuelve a empezar.
func insistir(ctx context.Context, s *httptest.Server, origen string) {
	for ctx.Err() == nil {
		c, err := net.Dial("tcp", s.Listener.Addr().String())
		if err != nil {
			return
		}
		fmt.Fprintf(c, "POST /v1/objetos HTTP/1.1\r\nHost: x\r\nX-Prueba-Origen: %s\r\nContent-Length: 1000000\r\n\r\n", origen)
		_, err = c.Write(make([]byte, 230<<10))
		for err == nil && ctx.Err() == nil {
			time.Sleep(time.Second)
			_, err = c.Write(make([]byte, 4<<10))
		}
		c.Close()
	}
}

// Antes: diez envíos comprimidos que se callan tras un byte, y dos sin comprimir, cerraban el puesto 30 s,
// también a la puerta de su mismo servidor.
func TestDoceLentosNoCierranElPuesto(t *testing.T) {
	b := bancoPublico(t, 0)
	n := b.nodos(1)[0]
	desde, _ := b.r.Reglas.Turnos(0)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+5, 0)
	a := b.as[0]
	s := b.servir(0)
	for i := range 12 {
		cab := "Content-Encoding: gzip\r\nContent-Length: 1000"
		if i >= 10 {
			cab = "Content-Length: 2000000"
		}
		aMedias(t, s, "203.0.113.7", cab, []byte{0x1f})
	}
	for i := 0; a.entrada.Ocupado() == 0; i++ {
		if i > 400 {
			t.Fatal("no llegan")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := a.entrada.Ocupado(); n > 64<<10 {
		t.Errorf("cuatro envíos de un byte ocupan %d", n)
	}
	recibo := cuerpoSobre{n.Recibo(desde, 1)}
	for _, origen := range []string{"127.0.0.1", puertaDeRed, "192.0.2.44"} { // la puerta de casa, otra de la red y una desconocida
		if c, e, d := enviar(t, s, origen, "/v1/objetos", recibo); c != 200 || d > time.Second {
			t.Errorf("desde %s: %d %s en %s", origen, c, e, d)
		}
	}
	// La red que ataca ya tiene sus cuatro sitios ocupados: espera un poco y se le dice que vuelva.
	if c, e, _ := enviar(t, s, "203.0.113.200", "/v1/objetos", recibo); c != 503 || e != "ocupado" {
		t.Errorf("la misma red: %d %s", c, e)
	}
}

// Con toda la memoria de los desconocidos ocupada de verdad en los nueve puestos, los trabajos que traen las
// puertas de la red siguen entrando y las cuentas de la semana se firman y se pagan.
func TestAtaqueNoFrenaNiTrabajosNiPagos(t *testing.T) {
	b := bancoPublico(t, 16<<20)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	var servidores []*httptest.Server
	ctx, parar := context.WithCancel(context.Background())
	defer parar()
	for i, a := range b.as {
		s := b.servir(i)
		servidores = append(servidores, s)
		for red := range 4 {
			for range enviosPorRed {
				go insistir(ctx, s, fmt.Sprintf("203.0.%d.7", red))
			}
		}
		for k := 0; a.entrada.Ocupado() < 1<<20; k++ {
			if k > 1000 {
				t.Fatalf("puesto %d: solo hay %d bytes ocupados", i+1, a.entrada.Ocupado())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	desde, _ := b.r.Reglas.Turnos(1)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+5, 0)
	azar := make([]byte, 500<<10) // no se deja comprimir. La firma es falsa: solo importa que haya sitio para mirarla
	rand.Read(azar)
	grande := cuerpoSobre{tipos.Sobre{T: tipos.TRecibo, C: sobre.B64.EncodeToString(azar), F: "0x00"}}
	for i, s := range servidores {
		if c, e, _ := enviar(t, s, "192.0.2.44", "/v1/objetos", grande); c != 503 || e != "ocupado" {
			t.Errorf("puesto %d: los desconocidos aún tienen sitio: %d %s", i+1, c, e)
		}
		for _, origen := range []string{puertaDeRed, "127.0.0.1"} {
			if c, e, d := enviar(t, s, origen, "/v1/objetos", cuerpoSobre{nodos[0].Recibo(desde, 1)}); c != 200 || d > time.Second {
				t.Errorf("puesto %d: un trabajo desde %s: %d %s en %s", i+1, origen, c, e, d)
			}
			for _, ruta := range []string{"/v1/objetos", "/v1/propuestas"} {
				if c, e, d := enviar(t, s, origen, ruta, grande); c != 400 || e != "mensaje" || d > time.Second {
					t.Errorf("puesto %d: %s grande desde %s: %d %s en %s", i+1, ruta, origen, c, e, d)
				}
			}
		}
	}
	// Los puestos se mandan las propuestas entre ellos y pagan mientras dura el ataque.
	b.madurar(0)
	b.hastaPagada(0, 60)
	for i, a := range b.as {
		if n := a.entrada.Ocupado(); n < 512<<10 {
			t.Errorf("puesto %d: durante los pagos ya casi no había ataque: %d bytes", i+1, n)
		}
	}
	b.iguales(0)
}

// Una propuesta lleva el identificador de cada trabajo de la época. Antes, con unos 150.000 ningún puesto de otro
// servidor la dejaba entrar: nadie habría cobrado. A un desconocido no se le admite.
func TestPropuestaConMuchosTrabajos(t *testing.T) {
	s := bancoPublico(t, 0).servir(0)
	p := tipos.Propuesta{V: 1, Raiz: "0x"}
	for range 200000 {
		var id [32]byte
		rand.Read(id[:])
		p.Finales = append(p.Finales, hex.EncodeToString(id[:]))
	}
	c := cuerpoSobre{tipos.Sobre{T: tipos.TPropuesta, C: sobre.B64.EncodeToString(js(p)), F: "0x00"}} // la firma es falsa: solo importa que la lea
	if n, e, _ := enviar(t, s, puertaDeRed, "/v1/propuestas", c); n != 400 || e != "mensaje" {
		t.Errorf("de un servidor de la red: %d %s", n, e)
	}
	if n, e, _ := enviar(t, s, "203.0.113.7", "/v1/propuestas", c); n != 413 || e != "grande" {
		t.Errorf("de un desconocido: %d %s", n, e)
	}
}

// Quien ofrece un recibo para repasar demuestra con su acuse que lo tiene.
func TestRepasosConSuAcuse(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(3)
	desde, _ := b.r.Reglas.Turnos(e)
	b.turno(desde, nodos, 1)
	b.reloj.en(azar.Instante(b.r.Reglas.RondaRepaso(desde))+2, 0)
	red, vistos := b.r.Red.Contratos.Liquidador, 0
	for _, n := range nodos {
		de := map[string]*enlace.Acuses{}
		for i := range b.as {
			l, err := b.as[i].Repasos(context.Background(), desde, n.Dir())
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range l {
				c, _ := sobre.B64.DecodeString(x.Recibo.C)
				id := sobre.ID(c)
				if len(x.Acuses) != 1 {
					t.Fatalf("puesto %d: %d acuses", i+1, len(x.Acuses))
				}
				if k, _, err := enlace.RevisarAcuse(x.Acuses[0], red, tipos.TRecibo, id, b.r.Reglas.Sillas()); err != nil || k != i {
					t.Fatalf("puesto %d: el acuse es de %d: %v", i+1, k+1, err)
				}
				if de[id] == nil {
					de[id] = &enlace.Acuses{Red: red, T: tipos.TRecibo, ID: id, Puestos: b.r.Reglas.Sillas()}
				}
				de[id].Suma(x.Acuses)
			}
		}
		for id, ac := range de {
			if vistos++; ac.Numero() != 9 {
				t.Errorf("%s: %d puestos", id[:8], ac.Numero())
			}
		}
	}
	if vistos == 0 {
		t.Fatal("no se ofrece ningún repaso")
	}
	// A quien no está de alta en ese turno se le dice; a los demás, la respuesta de siempre.
	for quien, quiero := range map[string]bool{sobre.Dir(nodos[0].Dir()): false, "0x00000000000000000000000000000000000000aa": true} {
		if n, r := b.get(3, fmt.Sprintf("/v1/repasos/%d/%s", desde, quien)); n != 200 || strings.Contains(string(r), `"sin_alta":true`) != quiero || strings.Contains(string(r), "sin_alta") != quiero {
			t.Errorf("%s: %d %.200s", quien, n, r)
		}
	}
}

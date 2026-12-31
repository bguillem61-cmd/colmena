//go:build pruebas

package nodo

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"
)

// mandado es una IA que no acaba una respuesta hasta que se le dice. Apunta en qué orden empieza las preguntas.
type mandado struct {
	motor.Motor
	mu    sync.Mutex
	lee   string
	orden []string
	sigue chan struct{}
}

func (m *mandado) Fichas(ctx context.Context, s string) ([]int32, error) {
	if x := strings.Index(s, "pregunta "); x >= 0 {
		m.mu.Lock()
		m.lee = strings.TrimSpace(s[x+len("pregunta "):])
		m.mu.Unlock()
	}
	return m.Motor.Fichas(ctx, s)
}

func (m *mandado) Generar(ctx context.Context, p motor.Peticion, cada func(int32, string)) (motor.Respuesta, error) {
	m.mu.Lock()
	m.orden = append(m.orden, m.lee)
	m.mu.Unlock()
	select {
	case <-m.sigue:
	case <-ctx.Done():
		return motor.Respuesta{}, ctx.Err()
	}
	return m.Motor.Generar(ctx, p, cada)
}

func (m *mandado) empezadas() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.orden)
}

// lejos pone distancia entre el equipo y las puertas, cada una a la suya: lo que contestan tarda en llegar, y si mientras tanto se corta la petición, se pierde.
// Apunta cada pregunta que da una puerta, llegue o no.
type lejos struct {
	base  http.RoundTripper
	tarda map[string]time.Duration
	mu    sync.Mutex
	dadas map[string]int
}

func (l *lejos) RoundTrip(r *http.Request) (*http.Response, error) {
	x, err := l.base.RoundTrip(r)
	if err != nil {
		return x, err
	}
	if strings.HasSuffix(r.URL.Path, "/v1/sondeo") {
		b, err := io.ReadAll(x.Body)
		x.Body.Close()
		if err != nil {
			return nil, err
		}
		x.Body = io.NopCloser(bytes.NewReader(b))
		var q enlace.RespuestaSondeo
		if json.Unmarshal(b, &q) == nil && q.Pregunta != nil {
			l.mu.Lock()
			l.dadas[q.Pregunta.ID]++
			l.mu.Unlock()
		}
	}
	select {
	case <-time.After(l.tarda[r.URL.Host]):
		return x, nil
	case <-r.Context().Done():
		x.Body.Close()
		return nil, r.Context().Err()
	}
}

func (l *lejos) veces(id string) int { l.mu.Lock(); defer l.mu.Unlock(); return l.dadas[id] }

// aLoLejos es una red con varias puertas y un equipo que contesta, con su IA mandada. La primera puerta está a esa distancia, la segunda al doble…
func aLoLejos(t *testing.T, puertas int, tarda time.Duration) (c *campo, v *voluntario, m *mandado, l *lejos) {
	t.Helper()
	c = nuevoCampo(t, 1, 200, 1, 60, puertas)
	cf := c.config(c.red.Contestador, falsos.Clave(), t.TempDir(), 1, 0)
	cf.SoloContesta, cf.ClaveX, cf.Cuenta, cf.FirmaCuenta = true, c.red.X, "", ""
	m = &mandado{Motor: cf.Motor, sigue: make(chan struct{}, 100)}
	h := enlace.NuevoHTTP(true)
	l = &lejos{base: h.Transport, tarda: map[string]time.Duration{}, dadas: map[string]int{}}
	for i, p := range c.puertas {
		l.tarda[p.s.Listener.Addr().String()] = time.Duration(i+1) * tarda
	}
	h.Transport, cf.Motor, cf.HTTP = l, m, h
	v = c.poner(cf)
	for _, p := range c.puertas {
		hastaQue(t, "el equipo aparece en una puerta", 20*time.Second, func() bool {
			var e struct {
				C []struct {
					En bool `json:"en_linea"`
				} `json:"contestadores"`
			}
			enlace.Pedir(context.Background(), http.DefaultClient, "GET", p.s.URL+"/v1/estado", nil, &e, 1<<20)
			return len(e.C) == 1 && e.C[0].En
		})
	}
	return c, v, m, l
}

// pregunta deja una en una puerta, pagada si se da la clave de quien paga, y devuelve su número.
func (c *campo) pregunta(puerta int, texto string, paga *ecdsa.PrivateKey) string {
	c.t.Helper()
	id := falsos.Dir(falsos.Clave())[2:] + falsos.Dir(falsos.Clave())[18:]
	b, _ := json.Marshal(enlace.Conversacion{Mensajes: []enlace.MensajeClaro{{Rol: "usuario", Texto: "pregunta " + texto}}, MaxFichas: 5})
	enc, ct, _, err := cifrado.Cerrar(c.red.X.PublicKey().Bytes(), id, b)
	if err != nil {
		c.t.Fatal(err)
	}
	q := enlace.Pregunta{ID: id, Nodo: falsos.Dir(c.red.Contestador), Enc: sobre.B64.EncodeToString(enc), Ct: sobre.B64.EncodeToString(ct)}
	if paga != nil {
		f, err := sobre.FirmarTexto(paga, enlace.TextoPaga(c.red.Red.Contratos.Liquidador, id, q.Nodo))
		if err != nil {
			c.t.Fatal(err)
		}
		q.Paga = &enlace.Paga{Cuenta: falsos.Dir(paga), Firma: f}
	}
	if _, err := enlace.Pedir(context.Background(), http.DefaultClient, "POST", c.puertas[puerta].s.URL+"/v1/preguntas", q, nil, 1<<16); err != nil {
		c.t.Fatal(err)
	}
	return id
}

// Quien paga va antes que todas las que esperan, también las de otras puertas. Antes, al quedar libre, el equipo cogía la primera que le llegara: con tres puertas, la
// pagada pasaba la primera una vez de cada tres, y si no, aún se le adelantaban las demás mientras su puerta la daba por perdida.
func TestLaPagadaAdelantaEnTodasLasPuertas(t *testing.T) {
	c, v, m, l := aLoLejos(t, 3, 30*time.Millisecond)
	laTiene := func(id string) bool {
		v.n.resp.mu.Lock()
		defer v.n.resp.mu.Unlock()
		return v.n.resp.m[id] != nil
	}
	for vez := range 6 {
		n := len(m.empezadas())
		c.pregunta(vez%3, "primera", nil)
		hastaQue(t, "empieza la primera", 10*time.Second, func() bool { return len(m.empezadas()) == n+1 })
		var ids []string
		for i := range 3 {
			ids = append(ids, c.pregunta(i, fmt.Sprint("gratis ", i), nil))
		}
		k := falsos.Clave()
		c.red.Recargar(falsos.Dir(k), new(big.Int).Exp(big.NewInt(10), big.NewInt(19), nil))
		ids = append(ids, c.pregunta(vez%3, "pagada", k))
		for ini := time.Now(); !laTiene(ids[3]) && time.Since(ini) < 3*time.Second; { // lo que queda de la primera: de sobra para que la pagada llegue al equipo, si se la dan
			time.Sleep(10 * time.Millisecond)
		}
		for range 5 {
			m.sigue <- struct{}{}
		}
		hastaQue(t, "se contestan las cinco", 20*time.Second, func() bool { return len(m.empezadas()) == n+5 })
		if o := m.empezadas()[n:]; o[1] != "pagada" {
			t.Errorf("vez %d, pagada por la puerta %d: %v", vez, vez%3, o)
		}
		for _, id := range ids {
			if l.veces(id) != 1 {
				t.Errorf("vez %d: una pregunta se ha dado %d veces", vez, l.veces(id))
			}
		}
	}
}

// Tres puertas dan a la vez una pregunta al equipo que queda libre. Se queda con las tres, y las contesta una detrás de otra: antes cortaba las que venían en camino, y
// quien había preguntado por ahí esperaba a que su puerta la diera por perdida; a la tercera, le decía que el equipo no contesta.
func TestNoSePierdeLoQueVieneEnCamino(t *testing.T) {
	c, _, m, l := aLoLejos(t, 3, 40*time.Millisecond)
	c.pregunta(0, "primera", nil)
	hastaQue(t, "empieza la primera", 10*time.Second, func() bool { return len(m.empezadas()) == 1 })
	var ids []string
	for i := range 3 {
		ids = append(ids, c.pregunta(i, fmt.Sprint("gratis ", i), nil))
	}
	for range 4 {
		m.sigue <- struct{}{}
	}
	hastaQue(t, "se contestan todas", 20*time.Second, func() bool { return len(m.empezadas()) == 4 })
	for i, id := range ids {
		if l.veces(id) != 1 {
			t.Errorf("la de la puerta %d se ha dado %d veces", i, l.veces(id))
		}
	}
}

// Cuando la red pasa a usar otra IA, el equipo deja de coger preguntas. La que una puerta le estaba dando en ese momento se contesta antes de cerrar.
func TestAlCerrarSeContestaLoQueVenia(t *testing.T) {
	c, v, m, l := aLoLejos(t, 2, 200*time.Millisecond)
	id := c.pregunta(1, "justo", nil)
	hastaQue(t, "la puerta la da", 10*time.Second, func() bool { return l.veces(id) == 1 })
	m.sigue <- struct{}{}
	v.n.resp.terminar(t.Context())
	if o := m.empezadas(); len(o) != 1 || o[0] != "justo" || v.n.Estado().Hoy.Preguntas != 1 {
		t.Errorf("al cerrar se ha contestado %v", o)
	}
	if l.veces(id) != 1 {
		t.Errorf("se ha dado %d veces", l.veces(id))
	}
}

// Al pasar a otra IA sigue otro nodo, y empieza con la hora que sabía el de antes. Con el reloj del ordenador unos segundos atrasado creería que aún no ha llegado el
// cambio, y que la IA que acaba de abrir no es la que toca: estaba diez segundos sin contestar.
func TestEmpiezaConLaHoraDelDeAntes(t *testing.T) {
	c := nuevoCampo(t, 1, 200, 1, 60, 1)
	cf := c.config(c.red.Contestador, falsos.Clave(), t.TempDir(), 1, 0)
	cf.SoloContesta, cf.ClaveX, cf.Cuenta, cf.FirmaCuenta = true, c.red.X, "", ""
	cf.Vigencias = vigencias.NuevoSeguidor(c.red.Red, nil, nil, "", nil)
	cf.Vigencias.PonerHora(7 * time.Second)
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	if d := n.ahora().Sub(n.rel.Ahora()).Round(time.Second); d != 7*time.Second || n.puertas.sabeHora() {
		t.Errorf("empieza con %s, y dice que ya se la ha dicho una puerta: %v", d, n.puertas.sabeHora())
	}
}

// Las pagadas van antes, y tras tres seguidas, una sin pagar. A una puerta que no es fija no se le cree dos veces seguidas que su pregunta está pagada.
func TestElOrdenEnCasa(t *testing.T) {
	c := nuevoCampo(t, 1, 200, 1, 60, 1)
	cf := c.config(c.red.Contestador, falsos.Clave(), t.TempDir(), 1, 0)
	cf.SoloContesta, cf.ClaveX, cf.Cuenta, cf.FirmaCuenta = true, c.red.X, "", ""
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	r, fija, otra := n.resp, n.puertas.v[0].url, "http://otra.example"
	n.puertas.v = append(n.puertas.v, &vistaPuerta{url: otra, activa: true})
	cabe := func(f, o int) {
		t.Helper()
		x, y := r.sitio(fija), r.sitio(otra)
		if x.pagadas != f || y.pagadas != o || r.en > 0 && x.libres+y.libres > 0 {
			t.Errorf("con %d seguidas caben %+v y %+v", r.seguidas, x, y)
		}
	}
	if s := r.sitio(otra); s.libres != 1 || s.pagadas != 0 {
		t.Errorf("libre: %+v", s)
	}
	for _, id := range []string{"g1", "p1", "g2", "p2", "p3", "p4"} {
		r.cola = append(r.cola, &respuesta{id: id, pagada: id[0] == 'p'})
	}
	r.en = 6
	cabe(0, 0) // ya hay una pagada esperando
	var orden []string
	for x := r.siguiente(); x != nil; x = r.siguiente() {
		orden = append(orden, x.id)
	}
	if fmt.Sprint(orden) != "[p1 p2 p3 g1 p4 g2]" {
		t.Error(orden)
	}
	r.en, r.seguidas = 1, 0
	cabe(1, 1)
	r.seguidas = 1
	cabe(1, 0)
	r.seguidas = enlace.PagadasSeguidas
	cabe(0, 0)
	r.seguidas, r.ultima = 0, true
	cabe(0, 0)
	r.ultima = false

	// Una puerta que cuela una sin pagar a un equipo ocupado.
	id := strings.Repeat("ab", 32)
	enc, ct, _, _ := cifrado.Cerrar(c.red.X.PublicKey().Bytes(), id, []byte(`{"mensajes":[{"rol":"usuario","texto":"hola"}]}`))
	pagada := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(enlace.RespuestaSondeo{Pregunta: &enlace.Pregunta{ID: id, Enc: sobre.B64.EncodeToString(enc), Ct: sobre.B64.EncodeToString(ct)}, Pagada: pagada})
	}))
	defer s.Close()
	r.ctx = t.Context()
	m, _ := sobre.Cerrar(cf.Clave, "x", 1)
	if err := r.pedir(t.Context(), s.URL, m, r.sitio(fija)); !errors.Is(err, errSinSitio) || len(r.cola) != 0 {
		t.Error("la ha cogido: ", err)
	}
	if pagada = true; !errors.Is(r.pedir(t.Context(), s.URL, m, r.sitio(fija)), errOtraVez) || len(r.cola) != 1 || !r.cola[0].pagada || r.en != 2 {
		t.Error("no ha cogido la pagada")
	}
	// Tres pagadas de hace un rato, sin nadie esperando, no se han adelantado a nadie.
	id = strings.Repeat("cd", 32)
	enc, ct, _, _ = cifrado.Cerrar(c.red.X.PublicKey().Bytes(), id, []byte(`{"mensajes":[{"rol":"usuario","texto":"hola"}]}`))
	for _, libre := range []time.Duration{0, nadieEspera + time.Second} {
		r.m, r.cola, r.en, r.seguidas, r.libre = map[string]*respuesta{}, nil, 0, enlace.PagadasSeguidas, time.Now().Add(-libre)
		if r.pedir(t.Context(), s.URL, m, r.sitio(fija)); len(r.cola) != 1 || (r.seguidas == 0) != (libre > 0) {
			t.Errorf("libre desde hace %s: %d seguidas", libre, r.seguidas)
		}
	}
}

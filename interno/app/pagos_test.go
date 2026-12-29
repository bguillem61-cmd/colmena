package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/perfil"
)

const equipoDePrueba = "0x00000000000000000000000000000000000000e1"

// pagosDePrueba apunta lo que se firma.
type pagosDePrueba struct {
	mu       sync.Mutex
	pagas    []string
	vales    []string
	recargas []int
	enDuda   bool
	sigue    chan struct{} // si no es nil, una recarga espera a que se cierre
	mal      error
}

func (p *pagosDePrueba) Paga(_ context.Context, id, nodo string) (string, string, uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mal != nil {
		return "", "", 0, p.mal
	}
	p.pagas = append(p.pagas, id+nodo)
	return "0xc1", "0xf1", 77, nil
}

func (p *pagosDePrueba) Vale(id, nodo string, turno uint64, fichas int) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vales = append(p.vales, fmt.Sprintf("%s %s %d %d", id[:4], nodo, turno, fichas))
	return json.RawMessage(fmt.Sprintf(`{"t":"vale","c":"%d","f":""}`, len(p.vales))), nil
}

func (p *pagosDePrueba) Recargar(_ context.Context, n int) (string, error) {
	if p.sigue != nil {
		<-p.sigue
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mal != nil {
		return "", p.mal
	}
	p.recargas = append(p.recargas, n)
	return "0x7", nil
}

func (p *pagosDePrueba) AMedias() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.enDuda }

// orden devuelve "" si va bien, o el código HTTP y el del error.
func (m *montaje) orden(ruta, cuerpo string, destino any) string {
	m.t.Helper()
	err := m.pag.json(context.Background(), http.MethodPost, ruta, cuerpo, destino)
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestGastarMonedas(t *testing.T) {
	dir := t.TempDir()
	g := &pagosDePrueba{}
	ahora := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	var reloj sync.Mutex
	credito := "5"
	poner := func(c *Config, _ *montaje) {
		c.Red.Contestadores = []perfil.Contestador{{Nodo: equipoDePrueba}}
		c.Pagos = g
		c.Ahora = func() time.Time { reloj.Lock(); defer reloj.Unlock(); return ahora }
		c.Dinero = func(context.Context) (Dinero, error) {
			reloj.Lock()
			defer reloj.Unlock()
			x := credito
			return Dinero{Saldo: &x, Credito: &x}, nil
		}
	}
	m := montar(t, dir, poner)
	if !slices.Contains(m.estado().Funciones, "pagar") {
		t.Fatal("no lo anuncia")
	}
	id := func(n int) string { return fmt.Sprintf("%064x", n) }
	paga := func(n int, nodo string) string {
		return m.orden("/local/cartera/paga", fmt.Sprintf(`{"id":"%s","nodo":"%s"}`, id(n), nodo), nil)
	}
	vale := func(n int, nodo string, fichas int, d any) string {
		return m.orden("/local/cartera/vale", fmt.Sprintf(`{"id":"%s","nodo":"%s","fichas":%d}`, id(n), nodo, fichas), d)
	}
	espera := func(que, s, quiero string) {
		t.Helper()
		if quiero == "" && s != "" || quiero != "" && !strings.Contains(s, quiero) {
			t.Fatalf("%s: %q, se esperaba %q", que, s, quiero)
		}
	}
	// De fábrica está apagado y no se firma nada de nada.
	espera("pagar apagado", paga(1, equipoDePrueba), "409")
	espera("recargar apagado", m.orden("/local/cartera/recargar", `{"monedas":"5"}`, nil), "409")
	espera("vale sin pagar", vale(1, equipoDePrueba, 10, nil), "409")
	if len(g.pagas)+len(g.vales)+len(g.recargas) != 0 {
		t.Fatal("ha firmado apagado")
	}
	m.manda("/local/ajustes", `{"usar_monedas":true}`)

	// Recargar: monedas enteras de 1 a 1.000, y el «no» de la red llega con su frase.
	for _, x := range []string{`"0"`, `"-5"`, `"1.5"`, `"1001"`, `"5e3"`, `"05"`, `""`, `" 5"`} {
		espera("recargar "+x, m.orden("/local/cartera/recargar", `{"monedas":`+x+`}`, nil), "400")
	}
	var r struct{ Tx string }
	espera("recargar", m.orden("/local/cartera/recargar", `{"monedas":"20"}`, &r), "")
	if r.Tx != "0x7" || !slices.Equal(g.recargas, []int{20}) {
		t.Fatal(r, g.recargas)
	}
	g.mal = &ErrRecarga{"sin_saldo", "no tienes tantas monedas"}
	espera("sin saldo", m.orden("/local/cartera/recargar", `{"monedas":"20"}`, nil), "No tienes tantas monedas.")
	g.mal = errors.New("0xclave secreta en un error interno")
	if s := m.orden("/local/cartera/recargar", `{"monedas":"20"}`, nil); !strings.Contains(s, "502") || strings.Contains(s, "secreta") {
		t.Fatal(s)
	}
	espera("firma imposible", paga(50, equipoDePrueba), "500")
	g.mal = nil

	// Pagar: solo para un ordenador que contesta en esta red, y una vez cada pregunta.
	espera("otro ordenador", paga(1, "0x00000000000000000000000000000000000000e2"), "400")
	espera("número raro", m.orden("/local/cartera/paga", `{"id":"zz","nodo":"`+equipoDePrueba+`"}`, nil), "400")
	var f struct{ Cuenta, Firma string }
	espera("pagar", m.orden("/local/cartera/paga", fmt.Sprintf(`{"id":"%s","nodo":"%s"}`, id(1), equipoDePrueba), &f), "")
	if f.Cuenta != "0xc1" || f.Firma != "0xf1" {
		t.Fatal(f)
	}
	espera("la misma", paga(1, equipoDePrueba), "409")

	// Vale: solo de lo que aquí se aceptó pagar, por lo que cabe en una respuesta y sin cambiar de cantidad.
	espera("de otra pregunta", vale(2, equipoDePrueba, 10, nil), "409")
	espera("para otro ordenador", vale(1, "0x00000000000000000000000000000000000000e2", 10, nil), "409")
	for _, n := range []int{0, -1, 1025, 1 << 30} {
		espera("fichas", vale(1, equipoDePrueba, n, nil), "400")
	}
	m.manda("/local/ajustes", `{"usar_monedas":false}`) // se apaga a media respuesta: lo ya pedido se debe
	var a, b struct{ Sobre json.RawMessage }
	espera("vale", vale(1, equipoDePrueba, 300, &a), "")
	espera("repetirlo da el mismo", vale(1, equipoDePrueba, 300, &b), "")
	espera("otra cantidad", vale(1, equipoDePrueba, 200, nil), "409")
	if string(a.Sobre) != string(b.Sobre) || !slices.Equal(g.vales, []string{"0000 " + equipoDePrueba + " 77 300"}) {
		t.Fatal(string(a.Sobre), string(b.Sobre), g.vales)
	}
	espera("apagado otra vez", paga(3, equipoDePrueba), "409")
	m.manda("/local/ajustes", `{"usar_monedas":true}`)

	// Lo que hay se vuelve a leer enseguida después de gastar.
	reloj.Lock()
	credito = "4"
	reloj.Unlock()
	espera("otra", paga(4, equipoDePrueba), "")
	espera("su vale", vale(4, equipoDePrueba, 1, nil), "")
	for i := 0; ; i++ {
		var c EstadoCartera
		if err := m.pag.json(context.Background(), http.MethodGet, "/local/cartera", "", &c); err != nil {
			t.Fatal(err)
		}
		if c.Credito != nil && *c.Credito == "4" {
			break
		}
		if i > 200 {
			t.Fatalf("el crédito no se actualiza: %s", jsonDe(c))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Veinte al día, también después de cerrar y abrir el programa. Mañana, otras veinte.
	n := 0
	for i := 100; paga(i, equipoDePrueba) == ""; i++ {
		n++
	}
	if n != maxPagadasDia-3 { // la 1, la 4 y la que no se pudo firmar también cuentan
		t.Fatalf("han pasado %d más", n)
	}
	m.cerrar()
	m = montar(t, dir, poner)
	espera("tras reiniciar", paga(200, equipoDePrueba), "429")
	espera("un vale de antes de reiniciar no se puede firmar", vale(1, equipoDePrueba, 300, nil), "409")
	reloj.Lock()
	ahora = ahora.Add(24 * time.Hour)
	reloj.Unlock()
	espera("al día siguiente", paga(200, equipoDePrueba), "")
}

// Sin red que conteste, sin cartera o sin esta pieza no se anuncia ni se firma nada.
func TestSinPoderGastar(t *testing.T) {
	m := montar(t, t.TempDir(), nil)
	if slices.Contains(m.estado().Funciones, "pagar") {
		t.Fatal("lo anuncia sin poder")
	}
	for _, r := range []string{"recargar", "paga", "vale"} {
		if s := m.orden("/local/cartera/"+r, `{}`, nil); !strings.Contains(s, "501") {
			t.Fatal(r, s)
		}
	}
}

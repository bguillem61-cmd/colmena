//go:build pruebas

package cliente

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

func deFichas(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), libro.WeiPorFicha) }

// billetera es una cuenta con crédito para esas fichas y el programa que la gasta.
func (c *campo) billetera(fichas int64) (*Pagador, *ecdsa.PrivateKey) {
	c.t.Helper()
	k := falsos.Clave()
	c.red.Recargar(falsos.Dir(k), deFichas(fichas))
	p, err := NuevoPagador(c.red.Red, k)
	if err != nil {
		c.t.Fatal(err)
	}
	return p, k
}

// quedan dice, preguntando a la red, para cuántas fichas hay crédito todavía.
func quedan(t *testing.T, p *Pagador, quiero int64) {
	t.Helper()
	var n *big.Int
	var err error
	for range 60 { // el vale va por detrás
		ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
		n, err = p.Credito(ctx)
		fin()
		if err == nil && n.Cmp(deFichas(quiero)) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("crédito %s (%v), se esperaba para %d fichas", n, err, quiero)
}

type pasosVistos struct {
	mu sync.Mutex
	l  []Estado
}

func (v *pasosVistos) apunta(e Estado) { v.mu.Lock(); v.l = append(v.l, e); v.mu.Unlock() }
func (v *pasosVistos) sinPagar() (r []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, e := range v.l {
		if e.Paso == "sin_pagar" {
			r = append(r, e.Detalle)
		}
	}
	return r
}

// Se paga lo que tuvo la respuesta, el vale llega aunque se caiga la puerta por la que se preguntó, y sin
// crédito la misma pregunta se contesta igual sin pagar.
func TestPagarUnaPregunta(t *testing.T) {
	c := montar(t, 3, time.Millisecond)
	c.listo()
	pg, _ := c.billetera(2000)
	var v pasosVistos
	texto, r, err := c.preguntar(c.cliente(), Opciones{MaxFichas: 60, Pagar: pg, Avisar: v.apunta})
	if err != nil || texto == "" || r.Fichas == 0 {
		t.Fatal(err, r)
	}
	if r.Pagadas != r.Fichas || len(v.sinPagar()) != 0 {
		t.Fatalf("pagadas %d de %d fichas, avisos %v", r.Pagadas, r.Fichas, v.sinPagar())
	}
	pg.Esperar(20 * time.Second)
	quedan(t, pg, 2000-int64(r.Fichas))

	// Con dos puertas de tres apagadas el vale encuentra la que queda.
	c.parar[0]()
	c.parar[1]()
	ctx, fin := context.WithTimeout(context.Background(), 30*time.Second)
	defer fin()
	f, turno, err := pg.Firmar(ctx, strings.Repeat("ab", 32), falsos.Dir(c.red.Contestador))
	if err != nil || f.Cuenta != pg.Cuenta() {
		t.Fatal(err)
	}
	s, err := pg.Vale(strings.Repeat("ab", 32), falsos.Dir(c.red.Contestador), turno, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := pg.Entregar(ctx, s); err != nil {
		t.Fatal(err)
	}
	quedan(t, pg, 1900-int64(r.Fichas))

	pobre, _ := c.billetera(1023) // una ficha menos de lo que puede costar
	v = pasosVistos{}
	texto, r, err = c.preguntar(c.cliente(), Opciones{MaxFichas: 60, Pagar: pobre, Avisar: v.apunta})
	if err != nil || texto == "" || r.Pagadas != 0 {
		t.Fatal(err, r)
	}
	if l := v.sinPagar(); len(l) != 1 || !strings.Contains(l[0], "crédito") {
		t.Fatalf("avisos %q", l)
	}
	quedan(t, pobre, 1023)
}

// Si la persona para la respuesta paga lo que ha leído, no lo que faltaba.
func TestPararAMitadPagaLoLeido(t *testing.T) {
	c := montar(t, 1, 30*time.Millisecond)
	c.listo()
	pg, _ := c.billetera(3000)
	ctx, parar := context.WithCancel(context.Background())
	defer parar()
	var b strings.Builder
	r, err := c.cliente().Preguntar(ctx, hola, Opciones{MaxFichas: 300, Pagar: pg}, func(s string) {
		if b.WriteString(s); b.Len() > 60 {
			parar()
		}
	})
	if err == nil {
		t.Fatal("no se ha parado")
	}
	if r.Pagadas < 1 || r.Pagadas > b.Len()+margenFichas || r.Pagadas >= 200 {
		t.Fatalf("pagadas %d con %d letras leídas", r.Pagadas, b.Len())
	}
	pg.Esperar(20 * time.Second)
	quedan(t, pg, 3000-int64(r.Pagadas))
}

// No se firma por lo que diga el equipo: ni más fichas que letras, ni más de una respuesta, ni por nada leído.
func TestNoSePagaDeMas(t *testing.T) {
	c := montar(t, 1, time.Millisecond)
	pg, _ := c.billetera(5000)
	for i, x := range []struct {
		texto          string
		fichas, quiero int
		pagada         bool
	}{
		{"hola", 1024, 4 + margenFichas, true},
		{"hola", 2, 2, true},
		{strings.Repeat("a", 5000), 1 << 30, tipos.MaxFichas, true},
		{"", 500, 0, true},
		{"hola", 0, 0, true},
		{"hola", -7, 0, true},
		{"hola", 3, 0, false}, // ninguna puerta la aceptó pagada
	} {
		p := &pregunta{c: c.cliente(), o: Opciones{Pagar: pg}, id: fmt.Sprintf("%064x", i+1), fichas: x.fichas, pagada: x.pagada, turno: 5}
		p.cuerpo.Nodo = falsos.Dir(c.red.Contestador)
		p.texto.WriteString(x.texto)
		if n := p.pagar(); n != x.quiero {
			t.Errorf("%d letras y %d fichas: paga %d, se esperaba %d", len(x.texto), x.fichas, n, x.quiero)
		}
	}
	id, nodo := strings.Repeat("ab", 32), falsos.Dir(c.red.Contestador)
	for _, n := range []int{0, -1, tipos.MaxFichas + 1} {
		if _, err := pg.Vale(id, nodo, 5, n); err == nil {
			t.Errorf("ha firmado un vale por %d fichas", n)
		}
	}
	if _, err := pg.Vale("zz", nodo, 5, 1); err == nil {
		t.Error("ha firmado un vale para una pregunta mal escrita")
	}
	if _, err := pg.Vale(id, nodo, 0, 1); err == nil {
		t.Error("ha firmado un vale sin turno")
	}
}

// Lo que se firma dice exactamente quién paga, a quién, qué pregunta y en qué red: no sirve para otra cosa.
func TestFirmaDePago(t *testing.T) {
	c := montar(t, 1, time.Millisecond)
	pg, k := c.billetera(1)
	id, nodo := strings.Repeat("cd", 32), falsos.Dir(c.red.Contestador)
	f, turno, err := pg.Firmar(context.Background(), id, strings.ToUpper(nodo[:2])+nodo[2:])
	if err != nil {
		f, turno, err = pg.Firmar(context.Background(), id, nodo)
	}
	if err != nil {
		t.Fatal(err)
	}
	liq := c.red.Red.Contratos.Liquidador
	if d, err := sobre.QuienFirmoTexto(enlace.TextoPaga(liq, id, nodo), f.Firma); err != nil || sobre.Dir(d) != falsos.Dir(k) {
		t.Fatal(err, d)
	}
	if d, err := sobre.QuienFirmoTexto(enlace.TextoPaga(liq, strings.Repeat("ce", 32), nodo), f.Firma); err == nil && sobre.Dir(d) == falsos.Dir(k) {
		t.Fatal("la firma vale para otra pregunta")
	}
	s, err := pg.Vale(id, nodo, turno, 10)
	if err != nil {
		t.Fatal(err)
	}
	var v tipos.Vale
	a, err := sobre.AbrirEn(s, tipos.TVale, &v)
	if err != nil || sobre.Dir(a.Quien) != falsos.Dir(k) || v.Cuenta != falsos.Dir(k) || v.Nodo != nodo || v.Pregunta != id || v.Fichas != 10 || v.Turno != turno || v.Red != strings.ToLower(liq) {
		t.Fatal(err, v)
	}
	// Se rinde cuando ya no puede llegar a tiempo, y lo dice.
	viejo, _ := pg.Vale(id, nodo, 5, 10)
	ctx, fin := context.WithTimeout(context.Background(), 20*time.Second)
	defer fin()
	if err := pg.Entregar(ctx, viejo); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("un vale de hace mil turnos:", err)
	}
}

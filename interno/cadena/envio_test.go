package cadena

// Transacciones que tardan, que se pisan o que llegan tarde.

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestReenvioConMasComision(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	_, err := pedir(m.url, "evm_setAutomine", false)
	debe(t, err)
	m.c.em.espera = 700 * time.Millisecond
	type res struct {
		tx  string
		err error
	}
	c := make(chan res, 1)
	go func() {
		tx, err := m.c.mandar(context.Background(), cBoveda, "anotar")
		c <- res{tx, err}
	}()
	time.Sleep(1800 * time.Millisecond) // da tiempo a repetirla al menos dos veces
	_, err = pedir(m.url, "evm_mine")
	debe(t, err)
	r := <-c
	bien(t, r.tx, r.err)
	b, err := pedir(m.url, "eth_getTransactionByHash", r.tx)
	debe(t, err)
	var x struct {
		Propina *hexutil.Big   `json:"maxPriorityFeePerGas"`
		Nonce   hexutil.Uint64 `json:"nonce"`
	}
	debe(t, json.Unmarshal(b, &x))
	if x.Nonce != 0 || x.Propina.ToInt().Cmp(big.NewInt(1_300_000_000)) < 0 { // 1 gwei, más un 30 % al menos una vez
		t.Fatalf("no se ha repetido con más comisión: número %d, propina %s", x.Nonce, x.Propina)
	}
	n, err := m.c.em.numero(context.Background())
	debe(t, err)
	if n != 1 {
		t.Fatalf("se han hecho %d transacciones y solo debía entrar una", n)
	}
	// Si no entra nunca, se dice cuáles son para poder comprobarlo después.
	m.c.em.espera = 50 * time.Millisecond
	_, err = m.c.mandar(context.Background(), cBoveda, "anotar")
	var sin *ErrSinConfirmar
	if !errors.As(err, &sin) || len(sin.Tx) < 2 {
		t.Fatal(err)
	}
	t.Log(err)
	// Y si la persona corta la espera, también.
	ctx, fin := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer fin()
	if _, err = m.c.mandar(ctx, cBoveda, "anotar"); err == nil {
		t.Fatal("no puede haber terminado")
	}
}

// Dos servidores finalizan a la vez: los dos ven que se puede, pero solo una transacción vale. La otra
// falla dentro de la cadena y no debe parecer un fallo a quien la mandó.
func TestCarrera(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx := context.Background()
	_, p := clave(t)
	m.ir(m.red.Contratos.Genesis + 37*m.red.Perfil.Dia)
	u := PresupuestoDe(cero, 0)
	a, cobros := pagos(t, 0, u, cero, p)
	i := Informe{Epoca: 0, U: u, Uso: cero, Raiz: a.Raiz()}
	r, err := m.c.ResumenInforme(ctx, i)
	debe(t, err)
	f := firmas(t, m.sillas, r, seis...)
	otro := m.abrir(pagador(t, m.url))
	a2 := func(que string, orden func(c *Cliente) (string, error)) {
		t.Helper()
		_, err := pedir(m.url, "evm_setAutomine", false)
		debe(t, err)
		var tx [2]string
		var errs [2]error
		var wg sync.WaitGroup
		for k, c := range []*Cliente{m.c, otro} {
			wg.Go(func() { tx[k], errs[k] = orden(c) })
		}
		time.Sleep(900 * time.Millisecond)
		_, err = pedir(m.url, "evm_mine")
		debe(t, err)
		wg.Wait()
		_, err = pedir(m.url, "evm_setAutomine", true)
		debe(t, err)
		if errs[0] != nil || errs[1] != nil || (tx[0] == "") == (tx[1] == "") && que != "cobrar" {
			t.Fatalf("%s a la vez: %q %v, %q %v", que, tx[0], errs[0], tx[1], errs[1])
		}
		t.Logf("%s a la vez: %q y %q", que, tx[0], tx[1])
	}
	a2("publicar", func(c *Cliente) (string, error) { return c.Publicar(ctx, i, f) })
	m.pasar(3 * m.red.Perfil.Dia)
	a2("finalizar", func(c *Cliente) (string, error) { return c.Finalizar(ctx) })
	a2("cobrar", func(c *Cliente) (string, error) { return c.Cobrar(ctx, cobros) }) // el contrato salta las ya pagadas
	s, err := m.c.Saldo(ctx, p)
	debe(t, err)
	igual(t, "cobrado una sola vez", s, cobros[0].Pago.Nuevas)
}

// La misma cartera en dos programas a la vez: ninguna orden se pierde.
func TestMismaCarteraEnDosProgramas(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	k := pagador(t, m.url)
	uno, dos := m.abrir(k), m.abrir(k)
	var wg sync.WaitGroup
	var mu sync.Mutex
	hechas := map[string]bool{}
	for i := range 8 {
		c := uno
		if i%2 == 1 {
			c = dos
		}
		wg.Go(func() {
			// Órdenes distintas: dos iguales con el mismo número serían la misma transacción, y está bien. Nunca un permiso de
			// cero: volver a escribir después de borrar cuesta más gas del que se calculó, y la siguiente fallaría.
			tx, err := c.mandar(context.Background(), cMoneda, "approve", m.empresa, big.NewInt(int64(i+1)))
			mu.Lock()
			defer mu.Unlock()
			if err != nil || hechas[tx] {
				t.Errorf("%q %v", tx, err)
			}
			hechas[tx] = true
		})
	}
	wg.Wait()
	b, err := pedir(m.url, "eth_getTransactionCount", crypto.PubkeyToAddress(k.PublicKey), "latest")
	debe(t, err)
	if string(b) != `"0x8"` {
		t.Fatalf("transacciones: %s", b)
	}
}

func TestSeguirDespliegue(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	cfg := ConfigDespliegue{Perfil: perfilPrueba, RPC: []string{m.url}, Clave: pagador(t, m.url), Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO",
		Empresa: m.empresa, Liquidador: m.c.Direccion(cLiquidador)}
	for i, k := range m.sillas {
		cfg.Asientos[i] = crypto.PubkeyToAddress(k.PublicKey)
	}
	k, inf, err := Desplegar(context.Background(), cfg)
	debe(t, err)
	if k.Liquidador != m.red.Contratos.Liquidador || k.Registro == m.red.Contratos.Registro || k.Genesis != m.red.Contratos.Genesis || len(inf.Transacciones) != 1 {
		t.Fatalf("%+v", k)
	}
	// Con otros datos se descubre al volver a leer.
	otra := cfg
	otra.Asientos[3], otra.Asientos[4] = otra.Asientos[4], otra.Asientos[3]
	if _, _, err := Desplegar(context.Background(), otra); err == nil {
		t.Fatal("puestos cambiados de sitio")
	} else {
		t.Log(err)
	}
	otra = cfg
	otra.Perfil = perfil.Perfiles["ensayo-publico"]
	otra.Perfil.Dia = 3
	if _, _, err := Desplegar(context.Background(), otra); err == nil {
		t.Fatal("fecha final distinta")
	}
	// Datos que no se admiten antes de gastar nada.
	for nombre, cambia := range map[string]func(*ConfigDespliegue){
		"sin clave":       func(c *ConfigDespliegue) { c.Clave = nil },
		"sin empresa":     func(c *ConfigDespliegue) { c.Empresa = common.Address{} },
		"puesto repetido": func(c *ConfigDespliegue) { c.Asientos[0] = c.Asientos[1] },
		"puesto vacío":    func(c *ConfigDespliegue) { c.Asientos[0] = common.Address{} },
		"paga un puesto":  func(c *ConfigDespliegue) { c.Asientos[0] = crypto.PubkeyToAddress(c.Clave.PublicKey) },
		"paga la empresa": func(c *ConfigDespliegue) { c.Empresa = crypto.PubkeyToAddress(c.Clave.PublicKey) },
		"sin nombre":      func(c *ConfigDespliegue) { c.Nombre = " " },
		"inicio pasado":   func(c *ConfigDespliegue) { c.Genesis = 5 },
	} {
		c := cfg
		c.Liquidador = common.Address{}
		cambia(&c)
		if _, inf, err := Desplegar(context.Background(), c); err == nil || len(inf.Transacciones) > 0 {
			t.Errorf("se ha aceptado: %s", nombre)
		}
	}
}

func TestRacimo(t *testing.T) {
	for _, x := range []struct {
		l  []int64
		q  int
		v  int64
		ok bool
	}{
		{[]int64{100, 99, 98}, 2, 99, true},
		{[]int64{100, 99, 1}, 2, 99, true},        // uno atrasado o mentiroso hacia atrás
		{[]int64{999999, 99, 98}, 2, 98, true},    // uno mentiroso hacia delante
		{[]int64{100, 1}, 2, 0, false},            // falta uno y los otros no se parecen
		{[]int64{100, 99}, 2, 99, true},           // falta uno
		{[]int64{999999, 100, 1}, 2, 0, false},    // nadie se parece a nadie
		{[]int64{100, 99, 98, 1, 2}, 3, 98, true}, // dos mentirosos de cinco
		{[]int64{9000, 9001, 100, 99, 98}, 3, 98, true},
		{[]int64{100, 99, 1, 2}, 3, 0, false}, // de cinco falta uno y hay dos mentirosos: no se sabe
		{[]int64{100}, 1, 100, true},
		{nil, 1, 0, false},
	} {
		if v, ok := racimo(x.l, x.q, 20); v != x.v || ok != x.ok {
			t.Errorf("%v con %d: %d %t, debía ser %d %t", x.l, x.q, v, ok, x.v, x.ok)
		}
	}
}

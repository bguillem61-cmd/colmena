package cadena

// Pruebas contra una cadena local de verdad (anvil). Todas las claves se crean en el momento.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"colmena/interno/merkle"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func buscarAnvil(t testing.TB) string {
	for _, r := range []string{os.Getenv("ANVIL"), "/root/herr/foundry/anvil"} {
		if r != "" {
			if _, err := os.Stat(r); err == nil {
				return r
			}
		}
	}
	if r, err := exec.LookPath("anvil"); err == nil {
		return r
	}
	t.Skip("no hay anvil en este ordenador: pon su ruta en la variable ANVIL")
	return ""
}

// anvil arranca una cadena local en un puerto libre y la apaga al terminar la prueba.
func anvil(t testing.TB) string {
	t.Helper()
	bin := buscarAnvil(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	puerto := l.Addr().(*net.TCPAddr).Port
	l.Close()
	var salida bytes.Buffer
	cmd := exec.Command(bin, "--chain-id", "42161", "--port", fmt.Sprint(puerto), "--silent")
	cmd.Stdout, cmd.Stderr = &salida, &salida
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", puerto)
	for i := 0; ; i++ {
		if _, err := pedir(url, "eth_chainId"); err == nil {
			return url
		} else if i > 100 {
			t.Fatalf("anvil no arranca: %v %s", err, salida.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func pedir(url, metodo string, args ...any) (json.RawMessage, error) {
	if args == nil {
		args = []any{}
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": metodo, "params": args})
	r, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var x struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&x); err != nil {
		return nil, err
	}
	if x.Error != nil {
		return nil, fmt.Errorf("%s: %s", metodo, x.Error.Message)
	}
	return x.Result, nil
}

func debe(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func clave(t testing.TB) (*ecdsa.PrivateKey, common.Address) {
	t.Helper()
	k, err := crypto.GenerateKey()
	debe(t, err)
	return k, crypto.PubkeyToAddress(k.PublicKey)
}

// mundo es un despliegue completo de prueba.
type mundo struct {
	t        testing.TB
	url      string // anvil
	red      perfil.Red
	sillas   [9]*ecdsa.PrivateKey
	servicio *ecdsa.PrivateKey
	empresa  common.Address
	duena    *ecdsa.PrivateKey // la clave de la empresa
	c        *Cliente
	informe  InformeDespliegue
}

func dinero(t testing.TB, url string, a common.Address) {
	t.Helper()
	_, err := pedir(url, "anvil_setBalance", a, "0x56bc75e2d63100000") // 100
	debe(t, err)
}

func pagador(t testing.TB, url string) *ecdsa.PrivateKey {
	k, a := clave(t)
	dinero(t, url, a)
	return k
}

func nuevoMundo(t testing.TB, p perfil.Perfil) *mundo {
	t.Helper()
	m := &mundo{t: t, url: anvil(t)}
	m.preparar(p, []string{m.url})
	return m
}

func (m *mundo) preparar(p perfil.Perfil, rpc []string) {
	t := m.t
	t.Helper()
	m.duena, m.empresa = clave(t)
	cfg := ConfigDespliegue{Perfil: p, RPC: rpc, Clave: pagador(t, m.url), Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: m.empresa}
	m.red = perfil.Red{V: 1, Perfil: p, CadenaID: 42161, RPC: rpc}
	for i := range m.sillas {
		m.sillas[i], cfg.Asientos[i] = clave(t)
		m.red.Puestos = append(m.red.Puestos, perfil.Puesto{Dir: cfg.Asientos[i].Hex()})
	}
	var err error
	m.red.Contratos, m.informe, err = Desplegar(context.Background(), cfg)
	debe(t, err)
	m.servicio = pagador(t, m.url)
	m.c = m.abrir(m.servicio)
}

func (m *mundo) abrir(k *ecdsa.PrivateKey) *Cliente {
	m.t.Helper()
	c, err := abrir(context.Background(), m.red, k)
	debe(m.t, err)
	c.g.frescor = 0
	return c
}

// ir pone la hora de la cadena y crea un bloque con ella.
func (m *mundo) ir(t int64) {
	m.t.Helper()
	_, err := pedir(m.url, "evm_setNextBlockTimestamp", t)
	debe(m.t, err)
	_, err = pedir(m.url, "evm_mine")
	debe(m.t, err)
}

func (m *mundo) pasar(segundos int64) {
	m.t.Helper()
	_, err := pedir(m.url, "evm_increaseTime", segundos)
	debe(m.t, err)
	_, err = pedir(m.url, "evm_mine")
	debe(m.t, err)
}

func (m *mundo) hora() int64 {
	m.t.Helper()
	h, err := m.c.Ahora(context.Background())
	debe(m.t, err)
	return h
}

func firmas(t testing.TB, k [9]*ecdsa.PrivateKey, r [32]byte, quienes ...int) (f [9][]byte) {
	t.Helper()
	for _, i := range quienes {
		b, err := FirmarResumen(k[i], r)
		debe(t, err)
		f[i] = b
	}
	return f
}

// pagos hace un árbol de cobros con n cuentas nuevas que suman justo 17·u y uso.
func pagos(t testing.TB, e uint32, u, uso *big.Int, cuentas ...common.Address) (*merkle.Arbol, []Cobro) {
	t.Helper()
	n := big.NewInt(int64(len(cuentas)))
	parte := func(total *big.Int, i int) *big.Int {
		q, r := new(big.Int).QuoRem(total, n, new(big.Int))
		if int64(i) < r.Int64() {
			q.Add(q, big.NewInt(1))
		}
		return q
	}
	total := new(big.Int).Mul(u, big.NewInt(17))
	var l []merkle.Pago
	for i, c := range cuentas {
		l = append(l, merkle.Pago{Epoca: e, Cuenta: c, Nuevas: parte(total, i), Uso: parte(uso, i)})
	}
	a, err := merkle.Nuevo(l)
	debe(t, err)
	var r []Cobro
	for _, p := range l {
		x, err := a.Prueba(p.Cuenta)
		debe(t, err)
		r = append(r, Cobro{p, x})
	}
	return a, r
}

var perfilPrueba = perfil.Perfil{Nombre: "local", Dia: 3, RondasTurno: 2, DuracionDias: 0, MetaFichas: 2000, MinNodosPago: 2}

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/merkle"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func ok(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// ordenar ejecuta el programa como si se hubiera escrito en la ventana de texto.
func ordenar(t testing.TB, args ...string) (int, string, string) {
	t.Helper()
	nada, err := os.Open(os.DevNull)
	ok(t, err)
	defer nada.Close()
	return ordenarCon(t, nada, args...)
}

func ordenarCon(t testing.TB, entrada *os.File, args ...string) (int, string, string) {
	t.Helper()
	sal, err := os.CreateTemp(t.TempDir(), "sal")
	ok(t, err)
	mal, err := os.CreateTemp(t.TempDir(), "mal")
	ok(t, err)
	a, b, c := os.Stdout, os.Stderr, os.Stdin
	os.Stdout, os.Stderr, os.Stdin = sal, mal, entrada
	n := ejecutar(args)
	os.Stdout, os.Stderr, os.Stdin = a, b, c
	sal.Close() // en Windows un fichero abierto no se puede borrar
	mal.Close()
	x, err := os.ReadFile(sal.Name())
	ok(t, err)
	y, err := os.ReadFile(mal.Name())
	ok(t, err)
	return n, string(x), string(y)
}

func rpcA(t testing.TB, url, metodo string, args ...any) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": metodo, "params": args})
	r, err := http.Post(url, "application/json", bytes.NewReader(b))
	ok(t, err)
	defer r.Body.Close()
	s, _ := io.ReadAll(r.Body)
	if bytes.Contains(s, []byte(`"error"`)) {
		t.Fatalf("%s: %s", metodo, s)
	}
}

func arrancarAnvil(t testing.TB) string {
	bin := os.Getenv("ANVIL")
	if bin == "" {
		bin = "/root/herr/foundry/anvil"
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("no hay anvil en este ordenador: pon su ruta en la variable ANVIL")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	ok(t, err)
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	c := exec.Command(bin, "--chain-id", "42161", "--port", fmt.Sprint(p), "--silent")
	ok(t, c.Start())
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	url := fmt.Sprintf("http://127.0.0.1:%d", p)
	for i := 0; i < 100; i++ {
		if r, err := http.Post(url, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"eth_chainId","params":[]}`)); err == nil {
			r.Body.Close()
			return url
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("anvil no arranca")
	return ""
}

func guardarClave(t testing.TB, dir, nombre, url string) (string, *ecdsa.PrivateKey) {
	k, err := crypto.GenerateKey()
	ok(t, err)
	f := filepath.Join(dir, nombre)
	ok(t, os.WriteFile(f, []byte(hex.EncodeToString(crypto.FromECDSA(k))+"\n"), 0o600))
	rpcA(t, url, "anvil_setBalance", crypto.PubkeyToAddress(k.PublicKey), "0xde0b6b3a7640000")
	return f, k
}

// Todo el camino de una persona con las órdenes de verdad: se despliega, se le paga una época, cobra,
// recarga y, según la moneda, puede o no enviar a otra persona.
func TestCarteraDePuntaAPunta(t *testing.T) {
	ctx, dir, url := context.Background(), t.TempDir(), arrancarAnvil(t)
	paga, _ := guardarClave(t, dir, "clave", url)
	var sillas [9]*ecdsa.PrivateKey
	var dirs []string
	for i := range sillas {
		k, err := crypto.GenerateKey()
		ok(t, err)
		sillas[i] = k
		dirs = append(dirs, sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)))
	}
	emp, err := crypto.GenerateKey()
	ok(t, err)
	fred := filepath.Join(dir, "red.json")
	n, sal, mal := ordenar(t, "desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(dirs, ","),
		"--empresa", crypto.PubkeyToAddress(emp.PublicKey).Hex(), "--salida", fred)
	if n != 0 || !strings.Contains(sal, "Coste real") || !strings.Contains(sal, "comprobado: ") {
		t.Fatalf("%d %s %s", n, sal, mal)
	}
	red, err := perfil.Leer(fred)
	ok(t, err)

	datos := filepath.Join(dir, "yo")
	if n, _, mal = ordenar(t, "cartera", "crear", "--datos", datos, "--sin-contrasena"); n != 0 {
		t.Fatal(mal)
	}
	w, err := cartera.Abrir(filepath.Join(datos, cartera.Fichero), "")
	ok(t, err)
	otra, err := crypto.GenerateKey()
	ok(t, err)
	amiga := crypto.PubkeyToAddress(otra.PublicKey)

	// Una época pagada a dos cuentas, con las firmas de seis puestos.
	fserv, serv := guardarClave(t, dir, "servicio", url)
	c, err := cadena.Abrir(ctx, red, serv)
	ok(t, err)
	hora := func(t0 int64) {
		rpcA(t, url, "evm_setNextBlockTimestamp", t0)
		rpcA(t, url, "evm_mine")
		time.Sleep(200 * time.Millisecond) // lo que dura guardado el último bloque en el perfil local
	}
	hora(red.Contratos.Genesis + 37*red.Perfil.Dia)
	u, err := c.Presupuesto(ctx, 0)
	ok(t, err)
	mitad := new(big.Int).Quo(new(big.Int).Mul(u, big.NewInt(17)), big.NewInt(2))
	pagos := []merkle.Pago{{Epoca: 0, Cuenta: w.Cuenta(), Nuevas: mitad, Uso: new(big.Int)}, {Epoca: 0, Cuenta: amiga, Nuevas: mitad, Uso: new(big.Int)}}
	arbol, err := merkle.Nuevo(pagos)
	ok(t, err)
	inf := cadena.Informe{Epoca: 0, U: u, Uso: new(big.Int), Raiz: arbol.Raiz()}
	r, err := c.ResumenInforme(ctx, inf)
	ok(t, err)
	var f [9][]byte
	for i := range 6 {
		f[i], err = cadena.FirmarResumen(sillas[i], r)
		ok(t, err)
	}
	_, err = c.Publicar(ctx, inf, f)
	ok(t, err)
	p, err := c.Pendiente(ctx)
	ok(t, err)
	hora(p.FinVentana)
	_, err = c.Finalizar(ctx)
	ok(t, err)

	// Un servidor de mentira que contesta como dice el protocolo; primero con una cantidad cambiada.
	prueba, err := arbol.Prueba(w.Cuenta())
	ok(t, err)
	engano := true
	// Las del contrato Registro saludan con su firma, y una puede entregar recargas pagando ella la comisión.
	saluda := func(rw http.ResponseWriter, q *http.Request, k *ecdsa.PrivateKey) bool {
		if q.URL.Path != "/v1/hola" {
			return false
		}
		h, _ := enlace.FirmarHola(k, red.Contratos.Liquidador, q.Host, q.URL.Query().Get("reto"), "prueba", time.Now())
		json.NewEncoder(rw).Encode(enlace.ConSobre{Sobre: h})
		return true
	}
	recargas := 0
	puerta := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		if saluda(rw, q, serv) {
			return
		}
		if q.URL.Path == "/v1/recargas" {
			m := map[string]any{}
			json.NewDecoder(q.Body).Decode(&m)
			m["v"], m["red"], m["a"] = 1, red.Contratos.Liquidador, red.Contratos.Caja // el destino lo pone la puerta
			b, _ := json.Marshal(m)
			var e cartera.Envio
			err := json.Unmarshal(b, &e)
			tx := ""
			if err == nil {
				tx, err = e.Entregar(ctx, c)
			}
			if recargas++; err != nil {
				t.Error(err)
			}
			json.NewEncoder(rw).Encode(enlace.RespuestaRecarga{Tx: tx})
			return
		}
		if q.URL.Path != "/v1/cuentas/"+sobre.Dir(w.Cuenta()) {
			http.NotFound(rw, q)
			return
		}
		v := new(big.Int).Set(mitad)
		if engano {
			v.Add(v, big.NewInt(1))
		}
		var l []string
		for _, x := range prueba {
			l = append(l, "0x"+hex.EncodeToString(x[:]))
		}
		json.NewEncoder(rw).Encode(map[string]any{"pagos": []any{map[string]any{"epoca": 0, "nuevas": v.String(), "uso": "0", "prueba": l}}})
	}))
	defer puerta.Close()
	red.Puertas = []string{"http://127.0.0.1:1", puerta.URL} // la primera está apagada
	fotra, claveOtra := guardarClave(t, dir, "otra", url)
	mentirosa := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		if !saluda(rw, q, claveOtra) {
			rw.Write([]byte(`{"pagos":[{"epoca":0,"nuevas":5,"uso":"0","prueba":[]},{"epoca":7,"nuevas":"5","uso":"0","prueba":[]}]}`))
		}
	}))
	defer mentirosa.Close()
	fred2 := filepath.Join(dir, "red2.json")
	ok(t, escribirJSON(fred2, red))

	if n, _, mal = ordenar(t, "cartera", "cobrar", "--datos", datos, "--red", fred2); n != 1 || !strings.Contains(mal, "no coincide") {
		t.Fatalf("un cobro cambiado: %d %s", n, mal)
	}
	engano = false
	// Una puerta que miente no impide cobrar si otra dice la verdad.
	red.Puertas = append([]string{mentirosa.URL}, red.Puertas...)
	ok(t, os.Remove(fred2))
	ok(t, escribirJSON(fred2, red))
	// Sin ETH para la comisión se explica que no hace falta hacer nada.
	if n, _, mal = ordenar(t, "cartera", "cobrar", "--datos", datos, "--red", fred2); n != 1 || !strings.Contains(mal, "cobran por ti") {
		t.Fatalf("%d %s", n, mal)
	}
	// No queda ninguna de las puertas que trae el programa. En el contrato Registro hay dos, y una miente: se cobra con la otra, y de la mentira no se asusta a nadie.
	fred3 := filepath.Join(dir, "red3.json")
	sola := red
	sola.Puertas = []string{"http://127.0.0.1:1"}
	ok(t, escribirJSON(fred3, sola))
	if n, _, mal = ordenar(t, "cartera", "cobrar", "--datos", datos, "--red", fred3, "--paga", fserv); n != 1 || !strings.Contains(mal, "en el contrato Registro tampoco") {
		t.Fatalf("sin nadie en el Registro: %d %s", n, mal)
	}
	for _, x := range []struct{ paga, url string }{{fotra, mentirosa.URL}, {fserv, puerta.URL}} {
		k, err := leerClave(x.paga, false)
		ok(t, err)
		c, err := cadena.Abrir(ctx, red, k)
		ok(t, err)
		var clave [32]byte
		copy(clave[12:], crypto.PubkeyToAddress(k.PublicKey).Bytes())
		_, err = c.(*cadena.Cliente).AnunciarPuerta(ctx, clave, "p"+x.url[strings.LastIndex(x.url, ":")+1:]+".127-0-0-1.local")
		ok(t, err)
	}
	if n, sal, mal = ordenar(t, "cartera", "cobrar", "--datos", datos, "--red", fred3, "--paga", fserv); n != 0 || !strings.Contains(sal, "Cobrado. Transacción: 0x") || strings.Contains(mal, "no coincide") {
		t.Fatalf("%d %s %s", n, sal, mal)
	}
	if n, sal, _ = ordenar(t, "cartera", "cobrar", "--datos", datos, "--red", fred2, "--paga", fserv); n != 0 || !strings.Contains(sal, "nada pendiente") {
		t.Fatalf("%d %s", n, sal)
	}
	ver := func() vistaCartera {
		t.Helper()
		n, sal, mal := ordenar(t, "cartera", "ver", "--datos", datos, "--red", fred2, "--json")
		var v vistaCartera
		if n != 0 || json.Unmarshal([]byte(sal), &v) != nil {
			t.Fatalf("%d %s %s", n, sal, mal)
		}
		return v
	}
	if v := ver(); v.Saldo != mitad.String() || v.Cuenta != sobre.Dir(w.Cuenta()) || v.Recargado != "0" {
		t.Fatalf("%+v", v)
	}

	// Sin confirmar no se mueve nada.
	if n, _, _ = ordenar(t, "cartera", "recargar", "12,5", "--datos", datos, "--red", fred2, "--paga", fserv); n != 2 {
		t.Fatal("ha enviado sin preguntar", n)
	}
	if n, sal, mal = ordenar(t, "cartera", "recargar", "12,5", "--si", "--datos", datos, "--red", fred2, "--paga", fserv); n != 0 || !strings.Contains(sal, "Transacción: 0x") {
		t.Fatalf("%d %s %s", n, sal, mal)
	}
	doceymedio, _ := new(big.Int).SetString("12500000000000000000", 10)
	if v := ver(); v.Recargado != doceymedio.String() || v.Saldo != new(big.Int).Sub(mitad, doceymedio).String() {
		t.Fatalf("%+v", v)
	}
	// Sin con qué pagar la comisión, la entrega una puerta. Tampoco para esto hace falta que quede ninguna de las de red.json.
	if n, sal, mal = ordenar(t, "cartera", "recargar", "7,5", "--si", "--datos", datos, "--red", fred3); n != 0 || !strings.Contains(sal, "Transacción: 0x") || recargas != 1 {
		t.Fatalf("%d %s %s; ha entregado %d", n, sal, mal, recargas)
	}
	veinte, _ := new(big.Int).SetString("20000000000000000000", 10)
	if v := ver(); v.Recargado != veinte.String() || v.Saldo != new(big.Int).Sub(mitad, veinte).String() {
		t.Fatalf("%+v", v)
	}
	// Solo firmar: otra persona la entrega y el destino no se puede cambiar.
	if n, sal, mal = ordenar(t, "cartera", "enviar", "--datos", datos, "--red", fred2, "--si", "--solo-firmar", amiga.Hex(), "3"); n != 0 {
		t.Fatalf("%d %s", n, mal)
	}
	var e cartera.Envio
	ok(t, json.Unmarshal([]byte(sal), &e))
	_, err = e.Entregar(ctx, c)
	ok(t, err)
	if s, err := c.Saldo(ctx, amiga); err != nil || s.String() != "3000000000000000000" {
		t.Fatal(s, err)
	}
	for _, x := range [][]string{
		{red.Contratos.Moneda, "1"}, {red.Contratos.Caja, "1"}, {amiga.Hex(), "999999999999"}, {sobre.Dir(w.Cuenta()), "1"},
	} {
		if n, sal, mal = ordenar(t, append([]string{"cartera", "enviar", "--datos", datos, "--red", fred2, "--si", "--paga", fserv}, x...)...); n != 1 || sal != "" {
			t.Errorf("enviar %v: %d %s", x, n, sal)
		} else {
			t.Logf("enviar %v: %s", x, strings.TrimSpace(mal))
		}
	}
}

// Al cambiar de ordenador el programa ya ha creado otra cartera antes de que la persona saque el papel. Con la orden también
// se puede; desde la página está en TestRecuperarDesdeLaPagina.
func TestRecuperarConElProgramaYaAbierto(t *testing.T) {
	datos := filepath.Join(t.TempDir(), "datos")
	otra, err := abrirCartera(datos)
	ok(t, err)
	papel := filepath.Join(t.TempDir(), "papel")
	ok(t, os.WriteFile(papel, []byte(palabrasPublicas+"\n"), 0o600))
	recuperar := func(mas ...string) (int, string, string) {
		f, err := os.Open(papel)
		ok(t, err)
		defer f.Close()
		return ordenarCon(t, f, append([]string{"cartera", "crear", "--sin-contrasena", "--datos", datos}, mas...)...)
	}
	if n, _, mal := recuperar(); n != 1 || !strings.Contains(mal, "--recuperar") {
		t.Fatalf("sin pedirlo no se cambia la cartera, y se dice cómo pedirlo: %d %s", n, mal)
	}
	n, sal, mal := recuperar("--recuperar")
	if n != 0 || !strings.Contains(sal, common.HexToAddress(cuentaPublica).Hex()) || !strings.Contains(sal, "no se ha borrado") {
		t.Fatalf("%d %s %s", n, sal, mal)
	}
	_, resto, _ := strings.Cut(sal, "está en ")
	apartada, _, _ := strings.Cut(resto, "\n")
	if a, err := cartera.Abrir(apartada, ""); err != nil || a.Cuenta() != otra.Cuenta() {
		t.Fatal("la cartera que había no está donde dice:", apartada, err)
	}
	if k, err := abrirCartera(datos); err != nil || sobre.Dir(k.Cuenta()) != cuentaPublica {
		t.Fatal(err)
	}
}

func TestDesplegarSeNiega(t *testing.T) {
	d := t.TempDir()
	k, err := crypto.GenerateKey()
	ok(t, err)
	f := filepath.Join(d, "k")
	ok(t, os.WriteFile(f, []byte(hex.EncodeToString(crypto.FromECDSA(k))), 0o600))
	var a []string
	for i := range 9 {
		a = append(a, sobre.Dir(common.Address{19: byte(i + 1)}))
	}
	base := func(mas ...string) []string {
		return append([]string{"desplegar", "--clave-fichero", f, "--asientos", strings.Join(a, ","), "--empresa", sobre.Dir(common.Address{1}), "--salida", filepath.Join(d, "s.json")}, mas...)
	}
	for _, x := range []struct {
		args   []string
		codigo int
		texto  string
	}{
		{base("--perfil", "definitivo", "--rpc", "http://127.0.0.1:1"), 1, "Nadie, tampoco quien la crea"},
		{base("--perfil", "definitivo", "--rpc", "http://127.0.0.1:1", "--confirmo-definitivo", "sí"), 1, "Nadie, tampoco quien la crea"},
		{base("--perfil", "definitivo", "--rpc", "http://127.0.0.1:1", "--confirmo-definitivo", fraseDefinitivo), 2, "--nombre"},
		{base("--perfil", "definitivo", "--rpc", "http://127.0.0.1:1", "--confirmo-definitivo", fraseDefinitivo, "--nombre", "x", "--simbolo", "y"), 1, "tres puntos"},
		{base("--perfil", "ensayo-publico", "--nombre", "otro"), 2, "no se elige"},
		{base("--perfil", "local"), 2, "falta --rpc"},
		{base("--perfil", "local", "--rpc", "https://arb1.arbitrum.io/rpc"), 2, "simulación"},
		{base("--perfil", "nada"), 2, "elige un perfil"},
		{base("--perfil", "local", "--rpc", "http://127.0.0.1:1", "--asientos", a[0]), 2, "deben ser 9"},
		{base("--perfil", "local", "--rpc", "http://127.0.0.1:1"), 1, "ningún punto de acceso"},
	} {
		n, _, mal := ordenar(t, x.args...)
		if n != x.codigo || !strings.Contains(mal, x.texto) {
			t.Errorf("%v: %d %s", x.args[9:], n, mal)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(d, "s.json*")); len(l) != 0 {
		t.Errorf("ha dejado ficheros sin haber creado nada: %v", l)
	}
}

func TestCantidades(t *testing.T) {
	for s, v := range map[string]string{
		"12": "12000000000000000000", "12,5": "12500000000000000000", "0.0005": "500000000000000", "0,000000000000000001": "1", "1000": "1000000000000000000000",
		"0.005": "5000000000000000", "1.25": "1250000000000000000", "1234.567": "1234567000000000000000", "1,000": "1000000000000000000",
	} {
		if n, err := leerCantidad(s); err != nil || n.String() != v {
			t.Errorf("%s: %v %v", s, n, err)
		}
	}
	for _, s := range []string{"", "1.000", "12.345", "0", "0,0", "-1", "1e5", "1,2,3", "uno", "0,0000000000000000001", " ", "+3"} {
		if n, err := leerCantidad(s); err == nil {
			t.Errorf("%q se lee como %s", s, n)
		}
	}
}

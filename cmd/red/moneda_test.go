package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/merkle"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// La moneda definitiva de punta a punta, con las órdenes de verdad: nace cerrada, se gana y se usa pero no se envía, la empresa
// adelanta la apertura y en su segundo se puede enviar.
func TestMonedaCerradaDePuntaAPunta(t *testing.T) {
	ctx, dir, url := context.Background(), t.TempDir(), arrancarAnvil(t)
	paga, _ := guardarClave(t, dir, "paga", url)
	fserv, serv := guardarClave(t, dir, "servicio", url)
	femp, emp := guardarClave(t, dir, "empresa", url)
	empresa := crypto.PubkeyToAddress(emp.PublicKey)
	var sillas [9]*ecdsa.PrivateKey
	var dirs []string
	for i := range sillas {
		k, err := crypto.GenerateKey()
		ok(t, err)
		sillas[i], dirs = k, append(dirs, sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)))
	}
	fred, datos := filepath.Join(dir, "red.json"), filepath.Join(dir, "yo")
	orden := func(codigo int, dice string, args ...string) string {
		t.Helper()
		n, sal, mal := ordenar(t, args...)
		if n != codigo || !strings.Contains(sal+mal, dice) {
			t.Fatalf("red %s: sale con %d y se esperaba %d con «%s»:\n%s%s", strings.Join(args, " "), n, codigo, dice, sal, mal)
		}
		return sal + mal
	}
	orden(0, "como mucho 365", "desplegar", "--help") // la opción está explicada
	desplegar := []string{"desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(dirs, ","),
		"--empresa", empresa.Hex(), "--salida", fred}
	orden(2, "no vale con --dura-dias", append(desplegar, "--cerrada-dias", "365", "--dura-dias", "5")...)
	orden(2, "de 1 a 365", append(desplegar, "--cerrada-dias", "366")...)
	s := orden(0, "comprobado: nace cerrada", append(desplegar, "--cerrada-dias", "365")...)
	red, err := perfil.Leer(fred)
	ok(t, err)
	maxima := red.Contratos.Genesis + 365*red.Perfil.Dia
	if red.Contratos.AperturaMaxima != maxima || red.Contratos.Fin != 0 || !strings.Contains(s, "hasta el "+fechaCorta(maxima)) {
		t.Fatalf("%+v\n%s", red.Contratos, s)
	}

	// Una época pagada a esta cartera.
	orden(0, "", "cartera", "crear", "--datos", datos, "--sin-contrasena")
	w, err := cartera.Abrir(filepath.Join(datos, cartera.Fichero), "")
	ok(t, err)
	c, err := cadena.Abrir(ctx, red, serv)
	ok(t, err)
	hora := func(t0 int64) {
		t.Helper()
		rpcA(t, url, "evm_setNextBlockTimestamp", t0)
		rpcA(t, url, "evm_mine")
		time.Sleep(200 * time.Millisecond)
	}
	rpcA(t, url, "anvil_setBlockTimestampInterval", 0)
	hora(red.Contratos.Genesis + 37*red.Perfil.Dia)
	u, err := c.Presupuesto(ctx, 0)
	ok(t, err)
	pago := merkle.Pago{Epoca: 0, Cuenta: w.Cuenta(), Nuevas: new(big.Int).Mul(u, big.NewInt(17)), Uso: new(big.Int)}
	arbol, err := merkle.Nuevo([]merkle.Pago{pago})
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
	hora(red.Contratos.Genesis + 40*red.Perfil.Dia)
	_, err = c.Finalizar(ctx)
	ok(t, err)
	_, err = c.Cobrar(ctx, []cadena.Cobro{{Pago: pago}})
	ok(t, err)

	amiga := common.Address{19: 0x77}
	mia := func(args ...string) []string {
		return append([]string{"cartera", args[0], "--datos", datos, "--red", fred}, args[1:]...)
	}
	enviar := mia("enviar", "--paga", fserv, "--si", amiga.Hex(), "3")
	moneda := func(args ...string) []string {
		return append([]string{"moneda", args[0], "--red", fred}, args[1:]...)
	}

	// Cerrada: usarla sí; enviarla no, ni firmarlo para después. Y se dice por qué y desde cuándo.
	orden(0, "Transacción: 0x", mia("recargar", "--paga", fserv, "--si", "5")...)
	for _, x := range [][]string{enviar, append(enviar, "--solo-firmar")} {
		s = orden(1, "la moneda está cerrada", x...)
		if !strings.Contains(s, "desde el "+fechaCorta(maxima)+" como muy tarde") || !strings.Contains(s, "No se ha firmado ni enviado nada") || strings.Contains(s, "firma\":") {
			t.Fatal(s)
		}
	}
	t.Logf("enviar con la moneda cerrada:\n%s", s)
	orden(0, "está cerrada", moneda("ver")...)
	orden(0, "Se podrá enviar a otras personas desde el", mia("ver")...)
	var v vistaCartera
	if ok(t, json.Unmarshal([]byte(orden(0, "", mia("ver", "--json")...)), &v)); v.Abierta == nil || *v.Abierta || v.Apertura != maxima {
		t.Fatalf("%+v", v)
	}

	// Abrirla: sin clave solo se explica; con otra clave o sin la frase, no se hace.
	s = orden(0, "No se ha enviado nada", moneda("abrir")...)
	if !strings.Contains(s, common.HexToAddress(red.Contratos.Moneda).Hex()) || !strings.Contains(s, "0x"+hex.EncodeToString(crypto.Keccak256([]byte("abrir()"))[:4])) || !strings.Contains(s, empresa.Hex()) {
		t.Fatal(s)
	}
	t.Logf("abrir sin clave:\n%s", s)
	orden(1, "solo la puede abrir la de la empresa", moneda("abrir", "--clave-fichero", fserv, "--confirmo", fraseAbrir)...)
	orden(2, "--confirmo", moneda("abrir", "--clave-fichero", femp)...)
	orden(1, "no se ha hecho nada", moneda("abrir", "--clave-fichero", femp, "--confirmo", "sí")...)
	if m, err := c.Moneda(ctx); err != nil || m.Apertura != maxima {
		t.Fatalf("%+v %v", m, err)
	}
	h, err := c.Ahora(ctx)
	ok(t, err)
	apertura := h + 7*red.Perfil.Dia
	s = orden(0, "Hecho. Transacción: 0x", moneda("abrir", "--clave-fichero", femp, "--confirmo", fraseAbrir)...)
	if !strings.Contains(s, "desde el "+fechaCorta(apertura)+": la empresa ya lo ha anunciado") {
		t.Fatal(s)
	}
	orden(1, "ya no se puede adelantar", moneda("abrir", "--clave-fichero", femp, "--confirmo", fraseAbrir)...)

	// Al segundo.
	hora(apertura - 1)
	orden(1, "la empresa ya lo ha anunciado", enviar...)
	hora(apertura)
	orden(0, "Transacción: 0x", enviar...)
	if x, err := c.Saldo(ctx, amiga); err != nil || x.String() != "3000000000000000000" {
		t.Fatal(x, err)
	}
	orden(0, "está abierta", moneda("ver")...)
	orden(0, "No hay nada que abrir", moneda("abrir", "--clave-fichero", femp)...)
	if ok(t, json.Unmarshal([]byte(orden(0, "", mia("ver", "--json")...)), &v)); v.Abierta == nil || !*v.Abierta || v.Apertura != apertura {
		t.Fatalf("%+v", v)
	}
}

func TestMonedaMalUso(t *testing.T) {
	for _, x := range []struct {
		args   []string
		codigo int
		dice   string
	}{
		{[]string{"moneda"}, salidaUso, "falta decir"},
		{[]string{"moneda", "--help"}, 0, miOrden() + " moneda ORDEN"},
		{[]string{"moneda", "cerrar"}, salidaUso, "ver o abrir"},
		{[]string{"moneda", "ver", "algo"}, salidaUso, "sobra"},
		{[]string{"moneda", "abrir", "algo"}, salidaUso, "sobra"},
		{[]string{"moneda", "abrir", "--clave-fichero", os.DevNull}, salidaFallo, "clave"},
	} {
		if n, sal, mal := ordenar(t, x.args...); n != x.codigo || !strings.Contains(sal+mal, x.dice) {
			t.Errorf("%v: %d %s%s", x.args, n, sal, mal)
		}
	}
}

// Los perfiles que se despliegan de verdad nacen cerrados un año; el ensayo público no cambia y el local elige.
func TestPerfilesCerrados(t *testing.T) {
	for n, dias := range map[string]int64{"local": 0, "ensayo-cerrado": 365, "ensayo-publico": 0, "definitivo": 365} {
		p := perfil.Perfiles[n]
		if p.CerradaDia != dias {
			t.Errorf("%s: %d", n, p.CerradaDia)
		}
		debe := int64(0)
		if dias > 0 {
			debe = 1000 + dias*p.Dia
		}
		if p.AperturaMaxima(1000) != debe {
			t.Errorf("%s: %d", n, p.AperturaMaxima(1000))
		}
	}
	if s := sieteDias(perfil.Perfiles["definitivo"]); s != "7 días" {
		t.Error(s)
	}
	if s := sieteDias(perfil.Perfiles["ensayo-cerrado"]); !strings.Contains(s, "1m24s") {
		t.Error(s)
	}
}

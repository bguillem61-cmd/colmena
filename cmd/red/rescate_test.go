package main

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// El rescate de principio a fin, con las órdenes y los contratos de verdad en una cadena local. Lo ganado por cada persona se pone a
// mano en la Caja, para no simular un año de pagos: cobrarlo de verdad se prueba en interno/cadena.
func TestRescateDePuntaAPunta(t *testing.T) {
	dir, url := t.TempDir(), arrancarAnvil(t)
	paga, kpaga := guardarClave(t, dir, "paga", url)
	r := func(n string) string { return filepath.Join(dir, n) }
	orden := func(codigo int, dice string, args ...string) (string, string) {
		t.Helper()
		n, sal, mal := ordenar(t, args...)
		if n != codigo || !strings.Contains(sal+mal, dice) {
			t.Fatalf("red %s: sale con %d y se esperaba %d con «%s»:\n%s%s", strings.Join(args, " "), n, codigo, dice, sal, mal)
		}
		return sal, mal
	}
	cuenta := func(nombre string) string {
		t.Helper()
		orden(0, "", "cartera", "crear", "--datos", r(nombre), "--sin-contrasena")
		w, err := abrirCartera(r(nombre))
		ok(t, err)
		return strings.ToLower(w.Cuenta().Hex())
	}
	var sillas, gente []string
	for i := range 9 {
		sillas = append(sillas, cuenta(fmt.Sprint("p", i+1)))
	}
	for i := range 5 {
		gente = append(gente, cuenta(fmt.Sprint("g", i+1)))
	}
	nadie := cuenta("nadie")
	fred := r("red.json")
	orden(0, "", "desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(sillas, ","), "--empresa", "0x"+strings.Repeat("1", 40), "--salida", fred)
	red, err := perfil.Leer(fred)
	ok(t, err)
	palabra := func(n *big.Int) string { return fmt.Sprintf("0x%064x", n) }
	cada := new(big.Int).Mul(big.NewInt(170), big.NewInt(1e18))
	enCaja := func(quien string, mapa byte, v *big.Int) { // 2 = ganado, 3 = semanas
		hueco := crypto.Keccak256Hash(common.LeftPadBytes(common.FromHex(quien), 32), common.LeftPadBytes([]byte{mapa}, 32))
		rpcA(t, url, "anvil_setStorageAt", red.Contratos.Caja, hueco, palabra(v))
	}
	for i, g := range gente { // 5 · 170 = 850, que es el 85 % de 1.000
		enCaja(g, 2, cada)
		enCaja(g, 3, big.NewInt([]int64{6, 6, 6, 6, 5}[i])) // a la última le falta una semana
	}
	// Diez semanas pagadas: `_pagadas` está en el hueco 10 del Liquidador, detrás de dos fechas de 5 bytes. Piden seis.
	rpcA(t, url, "anvil_setStorageAt", red.Contratos.Liquidador, "0xa", palabra(new(big.Int).Lsh(big.NewInt(10), 80)))
	rpcA(t, url, "anvil_setStorageAt", red.Contratos.Moneda, "0x9", palabra(big.NewInt(73))) // la última, poco antes del día 548: la red no está parada
	rpcA(t, url, "anvil_setStorageAt", red.Contratos.Moneda, "0x8", palabra(new(big.Int).Mul(big.NewInt(1000), big.NewInt(1e18))))
	rpcA(t, url, "evm_mine")
	time.Sleep(200 * time.Millisecond)

	rescate := func(que, quien string, mas ...string) []string {
		return append([]string{"silla", "rescate", que, "--red", fred, "--datos", r(quien)}, mas...)
	}
	envia := func(mas ...string) []string {
		return rescate("enviar", "nadie", append([]string{"--paga", paga, "--si"}, mas...)...)
	}
	texto := func(sal string) string {
		t.Helper()
		for _, l := range strings.Split(sal, "\n") {
			if strings.HasPrefix(l, marcaRescate) {
				if len(l) > 300 {
					t.Fatalf("el texto para repartir tiene %d letras", len(l))
				}
				return l
			}
		}
		t.Fatalf("no hay ningún texto para repartir:\n%s", sal)
		return ""
	}

	// Redactar. Lo que no se dice sigue como está, y avisa de quién no ha dicho que sí.
	orden(2, "falta decir", "silla", "rescate")
	orden(2, "di quién ocupará", rescate("redactar", "nadie")...)
	orden(2, "de 1 a 9", rescate("redactar", "nadie", "--puesto", "0="+gente[0])...)
	orden(2, "dos veces", rescate("redactar", "nadie", "--puesto", "1="+gente[0], "--puesto", "1="+gente[1])...)
	orden(2, "nadie puede tener dos", rescate("redactar", "nadie", "--puesto", "1="+gente[0], "--puesto", "2="+gente[0])...)
	orden(2, "nadie puede tener dos", rescate("redactar", "nadie", "--puesto", "1="+sillas[8])...)
	orden(2, "--dias", rescate("redactar", "nadie", "--puesto", "1="+gente[0], "--dias", "61")...)
	orden(0, "deja puestos sin tocar", rescate("redactar", "nadie", "--puesto", "1="+gente[0], "--solo-esos")...)
	sal, _ := orden(0, "No se ha enviado nada", rescate("redactar", "nadie", "--puesto", "1="+gente[0], "--puesto", "2="+gente[1], "--puesto", "3="+nadie)...)
	for _, x := range []string{
		"puesto 1: sale " + sillas[0] + " y entra " + gente[0], "puesto 9: sigue " + sillas[8] + ", con un año más de plazo",
		"El contrato no admite relevos hasta el ", "AVISO: " + gente[0] + ", que entraría en el puesto 1, no ha dicho que sí", "más de 425 monedas", "Solo suma quien ha cobrado 6 semanas o más",
	} {
		if !strings.Contains(sal, x) {
			t.Fatalf("falta «%s»:\n%s", x, sal)
		}
	}
	t.Logf("redactar:\n%s", sal)
	propuesta := texto(sal)

	// Firmar: la línea sale sola por la salida normal, para poder guardarla en un fichero.
	orden(2, "--si", rescate("firmar", "g1", propuesta)...)
	orden(1, "todavía no ha cobrado nada", rescate("firmar", "nadie", "--si", propuesta)...)
	orden(2, "completa", rescate("firmar", "g1", "--si", propuesta[:len(propuesta)-4])...)
	mal := []byte(propuesta) // una letra cambiada por otra que también podría estar
	if n := len(marcaRescate) + 3; mal[n] == 'A' {
		mal[n] = 'B'
	} else {
		mal[n] = 'A'
	}
	orden(2, "de otra red", rescate("firmar", "g1", "--si", string(mal))...)
	linea := func(n int, p string) string {
		t.Helper()
		sal, mal := orden(0, "Firmada", rescate("firmar", fmt.Sprint("g", n), "--si", p)...)
		if strings.Count(sal, "\n") != 1 || !strings.HasPrefix(sal, gente[n-1]+" 0x") || !strings.Contains(mal, "ha cobrado 170 monedas por trabajar, en 6 semanas") || !strings.Contains(mal, "no cuenta hasta que lo cobres") {
			t.Fatalf("firmar escribe:\n%s---\n%s", sal, mal)
		}
		return sal
	}
	firmas := r("firmas.txt")
	guardar := func(l ...string) { t.Helper(); ok(t, os.WriteFile(firmas, []byte(strings.Join(l, "")), 0o600)) }
	uno, dos, tres := linea(1, propuesta), linea(2, propuesta), linea(3, propuesta[:80]+"\n  "+propuesta[80:]) // partida al pegarla
	ajena := gente[3] + " " + strings.Fields(uno)[1] + "\n"
	guardar(uno, "\n", dos, uno, "esto no es nada\n", ajena)
	sal, _ = orden(0, "Falta algo más de 85.", rescate("ver", "nadie", propuesta, firmas)...)
	for _, x := range []string{"línea 5: no es una cuenta y su firma", gente[3] + ": la firma no es suya", "2 firmas buenas, que suman 340 monedas"} {
		if !strings.Contains(sal, x) {
			t.Fatalf("falta «%s»:\n%s", x, sal)
		}
	}
	orden(0, "Hacen falta firmas de cuentas que sumen más de 425", rescate("ver", "nadie", propuesta)...)
	// Una línea falsa a nombre de alguien no tapa la buena, vaya delante o detrás.
	falsa := gente[0] + " 0x" + strings.Repeat("ab", 65) + "\n"
	for _, l := range [][]string{{falsa, uno, dos}, {uno, falsa, dos}, {falsa, falsa, dos, uno}} {
		guardar(l...)
		orden(0, "2 firmas buenas, que suman 340 monedas", rescate("ver", "nadie", propuesta, firmas)...)
	}
	// Quien no llega a las semanas puede firmar, y se le dice que no cuenta todavía. El contrato no la suma, y la orden tampoco.
	cinco, mas := orden(0, "Firmada", rescate("firmar", "g5", "--si", propuesta)...)
	if !strings.Contains(mas, "en 5 semanas") || !strings.Contains(mas, "OJO: solo suma quien ha cobrado 6 semanas o más") {
		t.Fatal(mas)
	}
	guardar(uno, dos, cinco)
	sal, _ = orden(0, "1 firmas son de cuentas que han cobrado menos de 6 semanas", rescate("ver", "nadie", propuesta, firmas)...)
	if !strings.Contains(sal, "2 firmas buenas, que suman 340 monedas") {
		t.Fatal(sal)
	}
	// No se firma nada que valga más de 60 días, y se avisa de lo que no cambia ningún puesto.
	liq := common.HexToAddress(red.Contratos.Liquidador)
	primero := red.Contratos.Genesis + cadena.DiasSinRelevo*red.Perfil.Dia
	nada := cadena.Relevo{Caduca: primero + cadena.DiasFirmaRelevo*red.Perfil.Dia}
	orden(0, "OJO: no cambia ningún puesto", rescate("firmar", "g1", "--si", escribirRescate(liq, nada))...)
	nada.Caduca++
	orden(1, "no se firma ninguna a más de 60 días", rescate("firmar", "g1", "--si", escribirRescate(liq, nada))...)

	// Entregar: ni antes del día 548, ni sin la mitad.
	guardar(uno, dos, tres)
	orden(0, "Bastan", rescate("ver", "nadie", propuesta, firmas)...)
	orden(1, "no admite relevos hasta el", envia(propuesta, firmas)...)
	rpcA(t, url, "anvil_setBlockTimestampInterval", 0) // desde aquí la hora solo cambia cuando se dice
	rpcA(t, url, "evm_setNextBlockTimestamp", red.Contratos.Genesis+cadena.DiasSinRelevo*red.Perfil.Dia)
	rpcA(t, url, "evm_mine")
	time.Sleep(200 * time.Millisecond)
	orden(1, "no hay ningunas cuentas publicadas", rescate("vetar", "p1", "--si")...)
	publicarFalsas(t, red, kpaga, func(i int) *ecdsa.PrivateKey { return claveDe(t, r(fmt.Sprint("p", i+1))) })
	guardar(uno, dos)
	orden(1, "todavía no bastan: falta algo más de 85", envia(propuesta, firmas)...)
	// Por tandas. La primera ya la entregó la misma cuenta antes de que se cortara: sigue donde se quedó.
	guardar(tres, dos, uno)
	defer func(n int) { cadena.FirmasPorEntrega = n }(cadena.FirmasPorEntrega)
	cadena.FirmasPorEntrega = 1
	entregarLaPrimera(t, red, kpaga, propuesta, uno, dos, tres)
	sal, _ = orden(0, "los puestos ya son de quien decía la propuesta", envia(propuesta, firmas)...)
	if strings.Contains(sal, "entrega 3 de") || !strings.Contains(sal, "Vas a entregar 1 firmas: entrega 2 de 2.") {
		t.Fatal(sal)
	}
	if !strings.Contains(sal, "puesto 1: "+gente[0]) || !strings.Contains(sal, "puesto 3: "+nadie) || !strings.Contains(sal, "puesto 4: "+sillas[3]) {
		t.Fatal(sal)
	}
	t.Logf("enviar:\n%s", sal)

	// Las cuentas falsas de los de antes siguen a punto de pagarse. Los que acaban de entrar las vetan a mano, con un fichero.
	orden(1, "no ocupa ninguno de los nueve puestos", rescate("vetar", "p1", "--si")...)
	veta := func(quien string) string {
		t.Helper()
		sal, _ := orden(0, "Vetadas por tu puesto", rescate("vetar", quien, "--si")...)
		return sal
	}
	vetos := []string{veta("g1"), veta("nadie"), veta("p9")}
	guardar(vetos[0], vetos[1], vetos[1], gente[1]+" 0x"+strings.Repeat("ab", 65)+"\n")
	orden(1, "vetan 2 puestos y hacen falta 3", rescate("vetar", "nadie", "--paga", paga, "--si", firmas)...)
	guardar(append([]string{falsa}, vetos...)...) // una línea falsa delante no tapa su veto
	sal, _ = orden(0, "Transacción: 0x", rescate("vetar", "nadie", "--paga", paga, "--si", firmas)...)
	if !strings.Contains(sal, "puesto 1: veta\n  puesto 3: veta\n  puesto 9: veta\n") {
		t.Fatal(sal)
	}
	orden(1, "no hay ningunas cuentas publicadas", rescate("vetar", "g1", "--si")...)
	orden(1, "ha habido otro relevo", envia(propuesta, firmas)...)
	orden(1, "ha habido otro relevo", rescate("firmar", "g4", "--si", propuesta)...)

	// Quien ya ha dicho que sí no sale en los avisos. Aquí el puesto 1 se ganó con el relevo y se mira en otro que no.
	sal, _ = orden(0, "AVISO: no puedo saber si", rescate("redactar", "nadie", "--puesto", "5="+gente[4])...)
	if texto(sal) == propuesta {
		t.Fatal("la propuesta nueva es la vieja")
	}
}

// entregarLaPrimera entrega solo la firma de la cuenta de dirección más baja, como si el envío se hubiera cortado ahí.
func entregarLaPrimera(t *testing.T, red perfil.Red, k *ecdsa.PrivateKey, propuesta string, lineas ...string) {
	t.Helper()
	x, err := cadena.Abrir(context.Background(), red, k)
	ok(t, err)
	c := x.(*cadena.Cliente)
	r, err := leerRescate(c.Direccion("Liquidador"), propuesta)
	ok(t, err)
	h, err := c.ResumenRelevo(context.Background(), r)
	ok(t, err)
	l, dudosas, malas := leerFirmas([]byte(strings.Join(lineas, "")), h)
	if len(l) != len(lineas) || len(dudosas)+len(malas) != 0 {
		t.Fatalf("%d firmas, %v %v", len(l), dudosas, malas)
	}
	slices.SortFunc(l, func(a, b cadena.Apoyo) int { return a.Cuenta.Cmp(b.Cuenta) })
	_, err = c.Relevar(context.Background(), r, l[:1])
	ok(t, err)
}

func claveDe(t *testing.T, dir string) *ecdsa.PrivateKey {
	t.Helper()
	w, err := abrirCartera(dir)
	ok(t, err)
	return w.ClaveCuenta()
}

// publicarFalsas publica unas cuentas de la semana 73 con las firmas de los seis primeros puestos.
func publicarFalsas(t *testing.T, red perfil.Red, k *ecdsa.PrivateKey, clave func(int) *ecdsa.PrivateKey) {
	t.Helper()
	ctx := context.Background()
	c, err := cadena.Abrir(ctx, red, k)
	ok(t, err)
	i := cadena.Informe{Epoca: 73, U: big.NewInt(1e18), Uso: new(big.Int), Raiz: [32]byte{1}}
	h, err := c.ResumenInforme(ctx, i)
	ok(t, err)
	var f [9][]byte
	for j := range tipos.Quorum {
		f[j], err = cadena.FirmarResumen(clave(j), h)
		ok(t, err)
	}
	_, err = c.Publicar(ctx, i, f)
	ok(t, err)
}

// Quien junta las firmas pega las líneas que le mandan. Una línea falsa a nombre de alguien no tapa la suya buena.
func TestUnaLineaFalsaNoTapaLaBuena(t *testing.T) {
	k, _ := crypto.GenerateKey()
	h := [32]byte{7}
	f, err := cadena.FirmarResumen(k, h)
	ok(t, err)
	a := strings.ToLower(crypto.PubkeyToAddress(k.PublicKey).Hex())
	buena, falsa := fmt.Sprintf("%s 0x%x\n", a, f), a+" 0x"+strings.Repeat("ab", 65)+"\n"
	for _, x := range []string{buena + falsa, falsa + buena, falsa + falsa + buena + buena} {
		if l, dudosas, malas := leerFirmas([]byte(x), h); len(l) != 1 || len(dudosas)+len(malas) != 0 {
			t.Fatalf("de «%s» salen %d buenas, %d dudosas y %v", x, len(l), len(dudosas), malas)
		}
	}
	// Las dudosas llegan todas: puede ser una cartera de contrato, y solo ella sabe cuál es la buena.
	if l, dudosas, _ := leerFirmas([]byte(falsa+strings.Replace(falsa, "ab", "cd", 1)), h); len(l) != 0 || len(dudosas) != 2 {
		t.Fatalf("%d buenas y %d dudosas", len(l), len(dudosas))
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/perfil"
)

// Lo que deciden los nueve puestos, con las órdenes de verdad y los contratos en una cadena local: nueve personas con su cartera, y
// una más que solo paga la comisión. Lo que hacen solos los servidores está en pruebas/decisiones.py.
func TestDecisionesDePuntaAPunta(t *testing.T) {
	dir, url := t.TempDir(), arrancarAnvil(t)
	paga, _ := guardarClave(t, dir, "paga", url)
	r := func(n string) string { return filepath.Join(dir, n) }
	orden := func(codigo int, dice string, args ...string) string {
		t.Helper()
		n, sal, mal := ordenar(t, args...)
		if n != codigo || !strings.Contains(sal+mal, dice) {
			t.Fatalf("red %s: sale con %d y se esperaba %d con «%s»:\n%s%s", strings.Join(args, " "), n, codigo, dice, sal, mal)
		}
		return sal + mal
	}
	cuenta := func(nombre string) string {
		t.Helper()
		orden(0, "", "cartera", "crear", "--datos", r(nombre), "--sin-contrasena")
		w, err := abrirCartera(r(nombre))
		ok(t, err)
		rpcA(t, url, "anvil_setBalance", w.Cuenta(), "0xde0b6b3a7640000")
		return strings.ToLower(w.Cuenta().Hex())
	}
	var dirs []string
	for i := range 9 {
		dirs = append(dirs, cuenta(fmt.Sprint("p", i+1)))
	}
	nueva := cuenta("nueva")
	orden(0, "", "desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(dirs, ","), "--empresa", "0x"+strings.Repeat("1", 40), "--salida", r("red0.json"))
	red, err := perfil.Leer(r("red0.json"))
	ok(t, err)

	// Cada puesto enseña lo que ha firmado en su dirección, menos los que estén apagados.
	apagados := map[string]bool{"9": true}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n, es := strings.CutSuffix(strings.TrimPrefix(q.URL.Path, "/a"), "/v1/acciones")
		if !es || apagados[n] {
			http.Error(w, "{}", http.StatusServiceUnavailable)
			return
		}
		l, err := acciones.LeerCarpeta(deCartera(r("p"+n), red.Contratos.Liquidador))
		if err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(acciones.Respuesta{Acciones: l})
	}))
	defer h.Close()
	for i := range red.Puestos {
		red.Puestos[i].URL = fmt.Sprintf("%s/a%d", h.URL, i+1)
	}
	red.Puertas = []string{h.URL}
	fred := r("red.json")
	ok(t, escribirJSON(fred, red))

	accion := func(que, quien string, mas ...string) []string {
		return append([]string{"silla", "accion", que, "--red", fred, "--datos", r(quien)}, mas...)
	}
	firman := func(f string, quienes ...int) {
		t.Helper()
		for _, n := range quienes {
			orden(0, "Firmada", accion("firmar", fmt.Sprint("p", n), "--si", f)...)
		}
	}
	envia := func(que string, mas ...string) []string {
		return accion(que, "nadie", append([]string{"--paga", paga, "--si"}, mas...)...)
	}
	ver := func(cual string) (x vistaAccion) {
		t.Helper()
		var y struct{ Acciones []vistaAccion }
		ok(t, json.Unmarshal([]byte(orden(0, "", accion("ver", "nadie", "--json", cual)...)), &y))
		if len(y.Acciones) != 1 {
			t.Fatalf("%+v", y)
		}
		return y.Acciones[0]
	}
	dia, reloj := red.Perfil.Dia, time.Now().Unix()+5
	pasan := func(dias int64) { // la hora de la cadena solo cambia aquí
		t.Helper()
		reloj += dias * dia
		rpcA(t, url, "evm_setNextBlockTimestamp", reloj)
		rpcA(t, url, "evm_mine")
		time.Sleep(200 * time.Millisecond)
	}
	rpcA(t, url, "anvil_setBlockTimestampInterval", 0)
	pasan(0)

	// 1. Cambiar quién ocupa el puesto 3.
	redactar := func(salida string, mas ...string) string {
		t.Helper()
		return orden(0, "No se ha enviado nada", append([]string{"silla", "accion", "redactar", mas[0], "--red", fred, "--datos", r("nadie"), "--salida", r(salida)}, mas[1:]...)...)
	}
	relevo := r("relevo.json")
	s := redactar("relevo.json", "puesto", "--numero", "3", "--entra", nueva, "--motivo", "Servidor nuevo")
	if !strings.Contains(s, "Cambia a quien ocupa el puesto 3: sale "+dirs[2]+" y entra "+nueva) || !strings.Contains(s, "todavía no lo ha aceptado") {
		t.Fatal(s)
	}
	t.Logf("redactar puesto:\n%s", s)
	orden(1, "no la firmo", accion("firmar", "p1", "--si", relevo)...) // quien entra no lo ha aceptado
	orden(0, "Transacción: 0x", "silla", "aceptar", "--red", fred, "--datos", r("nueva"), "--si")
	orden(2, "--si", accion("firmar", "p1", relevo)...) // sin decir que sí no se firma
	orden(1, "firman 0 puestos y hacen falta 6", envia("enviar", relevo)...)
	orden(1, "no ocupa ninguno de los nueve puestos", accion("firmar", "nueva", "--si", relevo)...)
	firman(relevo, 1, 2, 3, 4, 5, 9)
	s = orden(1, "firman 5 puestos y hacen falta 6", envia("enviar", relevo)...)
	if !strings.Contains(s, "puesto 9: no contesta") || !strings.Contains(s, "puesto 7: no sabe nada de ella") {
		t.Fatal(s)
	}
	t.Logf("enviar con cinco:\n%s", s)
	orden(1, "no está anunciada", envia("vetar", relevo)...)
	orden(1, "todavía no está anunciada", envia("ejecutar", relevo)...)
	// La firma de quien está apagado sirve si se tiene su carpeta aquí.
	orden(0, "Anunciada. Se podrá hacer desde el", accion("enviar", "p9", "--paga", paga, "--si", relevo)...)
	orden(0, "Anunciada", envia("enviar", relevo)...) // otra vez: ya está
	x := ver(relevo)
	if x.Estado != "espera" || x.Motivo != "Servidor nuevo" || x.Desde != reloj+7*dia {
		t.Fatalf("%+v", x)
	}
	// Otra cosa sobre ese mismo puesto no se firma mientras tanto.
	redactar("contraria.json", "puesto", "--numero", "3", "--entra", nueva, "--motivo", "Otro motivo", "--dias", "14")
	orden(1, "se pisarían", accion("firmar", "p7", "--si", r("contraria.json"))...)
	pasan(6)
	orden(1, "No se ha enviado nada", envia("ejecutar", x.ID)...)
	pasan(1)
	orden(0, "Ya está hecha", envia("ejecutar", x.ID)...)
	orden(0, "Ya está hecha", envia("ejecutar", relevo)...) // otra vez: ya está
	orden(0, nueva, "silla", "ver", "--red", fred, "--json")
	orden(1, "no ocupa ninguno de los nueve puestos", accion("firmar", "p3", "--si", r("contraria.json"))...)

	// 2. Pagar del fondo, que está vacío: se redacta, pero ningún puesto lo firma.
	if s = redactar("pago.json", "pago", "--a", nueva, "--monedas", "12,5", "--motivo", "Revisión de seguridad"); !strings.Contains(s, "OJO: ahora mismo los puestos no la firmarían") || !strings.Contains(s, "12,5") {
		t.Fatal(s)
	}
	t.Logf("redactar pago:\n%s", s)
	orden(1, "en el fondo común solo hay", accion("firmar", "p1", "--si", r("pago.json"))...)

	// 3. Firmas que caducan antes de enviarse, y un fichero que alguien cambia después de firmarlo.
	redactar("tarde.json", "puesto", "--numero", "5", "--entra", nueva, "--motivo", "Tarde", "--dias", "1")
	b, err := os.ReadFile(r("tarde.json"))
	ok(t, err)
	cambiada := strings.Replace(string(b), "Tarde", "Pronto", 1)
	ok(t, os.WriteFile(r("cambiada.json"), []byte(cambiada), 0o600))
	orden(1, "firman 0 puestos", envia("enviar", r("cambiada.json"))...)
	pasan(2)
	orden(1, "No se ha enviado nada", envia("enviar", r("tarde.json"))...)
	orden(1, "no la firmo", accion("firmar", "p1", "--si", r("tarde.json"))...)

	// 4. Una que se anuncia y se para, y la misma confirmada después con ocho.
	otra := cuenta("otra")
	orden(0, "Transacción: 0x", "silla", "aceptar", "--red", fred, "--datos", r("otra"), "--si")
	mala := r("mala.json")
	redactar("mala.json", "puesto", "--numero", "8", "--entra", otra, "--motivo", "Porque sí")
	firman(mala, 1, 2, 4, 5, 6, 7)
	orden(0, "Anunciada", envia("enviar", mala)...)
	id := ver(mala).ID
	orden(1, "los vetos de 3 puestos y ahora hay 0", envia("vetar", id)...) // quien no ocupa ningún puesto no suma
	orden(1, "los vetos de 3 puestos y ahora hay 1", accion("vetar", "p8", "--paga", paga, "--si", id)...)
	apagados["9"] = false
	orden(1, "los vetos de 3 puestos y ahora hay 2", accion("vetar", "p9", "--paga", paga, "--si", id)...)
	if x := ver(id); !slices.Equal(x.Vetan, []int{8, 9}) || x.Estado != "espera" {
		t.Fatalf("%+v", x)
	}
	orden(0, "La han vetado: no se hará", accion("vetar", "p1", "--paga", paga, "--si", id)...)
	orden(0, "La han vetado", envia("vetar", id)...)
	pasan(8)
	orden(1, "La han vetado", envia("ejecutar", id)...)

	if s = redactar("firme.json", "puesto", "--numero", "8", "--entra", otra, "--motivo", "Porque sí, de verdad", "--tras-veto"); !strings.Contains(s, "8 de los nueve") {
		t.Fatal(s)
	}
	t.Logf("redactar tras un veto:\n%s", s)
	firman(r("firme.json"), 1, 2, 4, 5, 6, 7, 9)
	orden(1, "firman 7 puestos y hacen falta 8", envia("enviar", r("firme.json"))...)
	firman(r("firme.json"), 8)
	orden(0, "Anunciada", envia("enviar", r("firme.json"))...)
	orden(1, "ya no se puede parar", accion("vetar", "p2", "--paga", paga, "--si", r("firme.json"))...)
	pasan(7)
	orden(0, "Ya está hecha", envia("ejecutar", r("firme.json"))...)
	s = orden(0, "La han vetado", accion("ver", "nadie")...)
	t.Logf("ver:\n%s", s)
}

func TestDecisionesMalUso(t *testing.T) {
	d := t.TempDir()
	for _, x := range []struct {
		args   []string
		codigo int
		dice   string
	}{
		{nil, 2, "falta decir qué quieres hacer"},
		{[]string{"ayuda"}, 0, "Hacen falta 6 firmas"},
		{[]string{"bailar"}, 2, "no conozco «silla accion bailar»"},
		{[]string{"redactar"}, 2, "vigencia, mejora, version, puesto, pago o nota"},
		{[]string{"redactar", "moneda"}, 2, "vigencia, mejora, version, puesto, pago o nota"},
		{[]string{"redactar", "pago", "--a", "x", "--monedas", "1"}, 2, "falta --motivo"},
		{[]string{"redactar", "pago", "--motivo", "x", "--dias", "15"}, 2, "--dias va de 1 a 14"},
		{[]string{"redactar", "pago", "--motivo", "x", "sobra"}, 2, "sobra «sobra»"},
		{[]string{"firmar"}, 2, "el fichero de la acción"},
		{[]string{"firmar", filepath.Join(d, "nada.json")}, 1, "nada.json"},
		{[]string{"ver", "uno", "dos"}, 2, "sobra «dos»"},
	} {
		n, sal, mal := ordenar(t, append([]string{"silla", "accion"}, x.args...)...)
		if n != x.codigo || !strings.Contains(sal+mal, x.dice) {
			t.Errorf("%v: %d %s%s", x.args, n, sal, mal)
		}
	}
}

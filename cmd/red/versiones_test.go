package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/versiones"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Publicar una versión del programa sin nosotros: nueve personas con su cartera, los contratos de verdad en una cadena local y una puerta
// de alguien de fuera. Quien la propone no tiene ningún puesto ni ninguna clave especial. El programa instalándose de verdad está en
// pruebas/version_sin_nosotros.py.
func TestVersionDePuntaAPunta(t *testing.T) {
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
	var dirs []string
	for i := range 9 {
		n := r(fmt.Sprint("p", i+1))
		orden(0, "", "cartera", "crear", "--datos", n, "--sin-contrasena")
		w, err := abrirCartera(n)
		ok(t, err)
		dirs = append(dirs, strings.ToLower(w.Cuenta().Hex()))
	}
	orden(0, "", "desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(dirs, ","), "--empresa", "0x"+strings.Repeat("1", 40), "--salida", r("red0.json"))
	red, err := perfil.Leer(r("red0.json"))
	ok(t, err)

	// El sitio de quien propone, que después se apagará, y donde cada puesto enseña lo que ha firmado.
	ok(t, os.MkdirAll(r("web/1"), 0o755))
	web := httptest.NewServer(http.FileServer(http.Dir(r("web"))))
	defer web.Close()
	puestos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n, _, _ := strings.Cut(strings.TrimPrefix(q.URL.Path, "/a"), "/")
		l, err := acciones.LeerCarpeta(deCartera(r("p"+n), red.Contratos.Liquidador))
		if err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(acciones.Respuesta{Acciones: l})
	}))
	defer puestos.Close()
	for i := range red.Puestos {
		red.Puestos[i].URL = fmt.Sprintf("%s/a%d", puestos.URL, i+1)
	}

	// La puerta de alguien de fuera: nadie le ha dado permiso ni le avisa de nada.
	ctx, parar := context.WithCancel(context.Background())
	s, err := nuevoServidor(ctx, opcionesServidor{red: red, datos: r("puerta"), escucha: "127.0.0.1:0", ficheros: []string{t.TempDir()}, sinRecargas: true})
	ok(t, err)
	puerta := httptest.NewServer(s.mux)
	acabado := make(chan error, 1)
	go func() { acabado <- s.guardarVersiones(ctx) }()
	defer func() { parar(); ok(t, <-acabado); puerta.Close(); s.cerrar() }()
	red.Puertas = []string{puerta.URL}
	fred := r("red.json")
	ok(t, escribirJSON(fred, red))

	dia, reloj := red.Perfil.Dia, time.Now().Unix()+5
	pasan := func(dias int64) {
		t.Helper()
		reloj += dias * dia
		rpcA(t, url, "evm_setNextBlockTimestamp", reloj)
		rpcA(t, url, "evm_mine")
		time.Sleep(200 * time.Millisecond)
	}
	rpcA(t, url, "anvil_setBlockTimestampInterval", 0)
	pasan(0)
	da := func(ruta string) (int, []byte) {
		t.Helper()
		x, err := http.Get(puerta.URL + ruta)
		ok(t, err)
		defer x.Body.Close()
		b := new(strings.Builder)
		x.Write(b)
		_, cuerpo, _ := strings.Cut(b.String(), "\r\n\r\n")
		return x.StatusCode, []byte(cuerpo)
	}
	hasta := func(que string, f func() bool) {
		t.Helper()
		for i := 0; !f(); i++ {
			if i > 100 {
				t.Fatalf("no llega: %s\n%s", que, strings.Join(s.diario.lineas(), "\n"))
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	publicar := func(n int, version string) (f versiones.Ficha, ficha, direccion string) {
		t.Helper()
		f = versiones.Ficha{V: 1, Version: version, Notas: "Arregla un fallo"}
		ok(t, os.MkdirAll(r(fmt.Sprintf("web/%d", n)), 0o755))
		for _, so := range [][3]string{{"linux-amd64", "tgz", "\x1f\x8b"}, {"windows-amd64", "zip", "PK\x03\x04"}, {"codigo", "codigo", "\x1f\x8b"}, {"linux-amd64", "deb", "!<arch>\n"}} {
			x := versiones.Fichero{Sistema: so[0], Clase: so[1], Nombre: versiones.Rotulo(version, so[0], so[1])}
			b := []byte(so[2] + strings.Repeat(x.Nombre, 1000))
			x.Bytes, x.Sha256, x.Fuentes = int64(len(b)), sobre.ID(b), []string{fmt.Sprintf("%s/%d/%s", web.URL, n, x.Nombre)}
			f.Ficheros = append(f.Ficheros, x)
			ok(t, os.WriteFile(r(fmt.Sprintf("web/%d/%s", n, x.Nombre)), b, 0o644))
		}
		ficha = r(fmt.Sprintf("web/%d/version.json", n))
		ok(t, os.WriteFile(ficha, f.Escrita(), 0o644))
		return f, ficha, fmt.Sprintf("%s/%d/version.json", web.URL, n)
	}
	accion := func(que, quien string, mas ...string) []string {
		return append([]string{"silla", "accion", que, "--red", fred, "--datos", r(quien)}, mas...)
	}
	envia := func(que string, mas ...string) []string {
		return accion(que, "nadie", append([]string{"--paga", paga, "--si"}, mas...)...)
	}
	redactar := func(salida, ficha, direccion string) string {
		t.Helper()
		return orden(0, "No se ha enviado nada", "silla", "accion", "redactar", "version", "--red", fred, "--datos", r("nadie"), "--ficha", ficha, "--direccion", direccion, "--motivo", "Arregla un fallo", "--salida", r(salida))
	}

	// 1. Se propone y se firma. Quien firma ve las huellas y puede compararlas con lo que ha construido él.
	orden(0, "no han aprobado ninguna otra", "versiones", "--red", fred, "--datos", r("nadie"))
	f, ficha, direccion := publicar(1, "0.2.0")
	x := redactar("uno.json", ficha, direccion)
	for _, dice := range []string{"Versión 0.2.0", f.Ficheros[0].Sha256, "Aprueba la versión nº 1 del programa", "La firman 6 de los nueve", "3 puestos pueden pararla", "red silla accion firmar"} {
		if !strings.Contains(x, dice) {
			t.Fatalf("no dice «%s»:\n%s", dice, x)
		}
	}
	if strings.Contains(x, "OJO") {
		t.Fatal(x)
	}
	t.Logf("redactar version:\n%s", x)
	uno := r("uno.json")
	mia := r("construida")
	ok(t, os.Mkdir(mia, 0o755))
	construyo := func(i int, b []byte) { // el paquete i, tal como está publicado o como se diga
		t.Helper()
		if b == nil {
			var err error
			b, err = os.ReadFile(r("web/1/" + f.Ficheros[i].Nombre))
			ok(t, err)
		}
		ok(t, os.WriteFile(filepath.Join(mia, f.Ficheros[i].Nombre), b, 0o644))
	}
	firmo := func(codigo int, dice, quien string, mas ...string) string {
		t.Helper()
		return orden(codigo, dice, append(accion("firmar", quien, "--si", uno), mas...)...)
	}
	firmo(1, "no hay ningún paquete de esa versión", "p1", "--construida", mia)
	construyo(2, nil)
	firmo(1, "no hay ningún paquete de esa versión", "p1", "--construida", mia) // tener el código no es construirlo
	construyo(0, []byte("otra cosa"))
	firmo(1, "no sale igual que el tuyo", "p1", "--construida", mia)
	// Construido para Linux, pero queda sin comparar el otro paquete de Linux: no se firma sin decirlo expresamente.
	construyo(0, nil)
	x = firmo(1, "falta comparar "+f.Ficheros[3].Nombre, "p1", "--construida", mia)
	if !strings.Contains(x, "OJO, SIN COMPARAR") || !strings.Contains(x, f.Ficheros[1].Nombre+", para windows-amd64, zip") || strings.Contains(x, "Firmada") {
		t.Fatal(x)
	}
	firmo(2, "--sin-comparar va con --construida", "p1", "--sin-comparar", f.Ficheros[3].Nombre)
	firmo(2, "no trae «red.deb»", "p1", "--construida", mia, "--sin-comparar", "red.deb")
	// El de Windows no lo ha construido nadie aquí: se avisa en grande, y firma quien quiera.
	construyo(3, nil)
	x = firmo(0, "Firmada", "p1", "--construida", mia)
	if strings.Count(x, "igual que el tuyo") != 3 || !strings.Contains(x, "OJO, SIN COMPARAR") || strings.Count(x, "Compruebo que lo publicado") != 4 {
		t.Fatal(x)
	}
	t.Logf("firmar --construida:\n%s", x)
	construyo(3, []byte("no sale igual"))
	if x = firmo(0, "Firmada", "p2", "--construida", mia, "--sin-comparar", f.Ficheros[3].Nombre); !strings.Contains(x, "  "+f.Ficheros[3].Nombre+", para linux-amd64, deb") {
		t.Fatal(x)
	}
	if l, _ := filepath.Glob(r("p2/comprobar-*")); len(l) != 0 {
		t.Fatal("deja en el disco lo que ha bajado para comprobarlo:", l)
	}
	// Se vuelve a subir otra construcción, igual de larga. Lo mío es igual que la ficha, pero lo publicado ya no: nadie podría instalarla.
	publicado := r("web/1/" + f.Ficheros[0].Nombre)
	bueno, err := os.ReadFile(publicado)
	ok(t, err)
	ok(t, os.WriteFile(publicado, append(bueno[:len(bueno)-1:len(bueno)-1], 'x'), 0o644))
	construyo(3, nil)
	firmo(1, "el contenido no es el esperado", "p3", "--construida", mia)
	ok(t, os.WriteFile(publicado, bueno, 0o644))
	if x = firmo(0, "Firmada", "p3"); !strings.Contains(x, "no qué hace") || !strings.Contains(x, f.Ficheros[1].Sha256) {
		t.Fatal(x)
	}
	orden(1, "firman 3 puestos y hacen falta 6", envia("enviar", uno)...)
	for _, n := range []string{"p4", "p5", "p6"} {
		orden(0, "Firmada", accion("firmar", n, "--si", uno)...)
	}
	orden(0, "Anunciada. Se podrá hacer desde el", envia("enviar", uno)...)

	// 2. En los 7 días de aviso ya la tiene la puerta, por su cuenta. Después desaparece el sitio donde se publicó.
	sha := sobre.ID(f.Escrita())
	hasta("la puerta la guarda sola", func() bool { n, _ := da("/v1/ficheros/" + sha); return n == 200 })
	if n, b := da("/descargas.json"); n != 200 || strings.Contains(string(b), "0.2.0") {
		t.Fatalf("la página la ofrece antes de aprobarse: %s", b)
	}
	web.Close()
	pasan(6)
	orden(1, "No se ha enviado nada", envia("ejecutar", uno)...)
	orden(0, "no han aprobado ninguna otra", "versiones", "--red", fred, "--datos", r("nadie"))
	pasan(1)
	orden(0, "Ya está hecha", envia("ejecutar", uno)...)

	// 3. Cualquiera la ve y la baja, de la puerta.
	var v struct {
		Esta      string
		Versiones []vistaVersion
	}
	ok(t, json.Unmarshal([]byte(orden(0, "", "versiones", "--red", fred, "--datos", r("nadie"), "--json")), &v))
	if len(v.Versiones) != 1 || v.Versiones[0].Version != "0.2.0" || !v.Versiones[0].Nueva || fmt.Sprint(v.Versiones[0].Aprueban) != "[puestos]" || v.Versiones[0].Aprobada.N != 1 || v.Versiones[0].Aprobada.Sha256 != sha {
		t.Fatalf("%+v", v)
	}
	x = orden(0, "9 de los nueve eran todavía los que puso quien hizo este programa", "versiones", "--red", fred, "--datos", r("nadie"))
	if !strings.Contains(x, "La aprobaron los nueve puestos el") {
		t.Fatal(x)
	}
	t.Logf("versiones:\n%s", x)
	x = orden(0, "No se ha instalado nada", "versiones", "--red", fred, "--datos", r("nadie"), "--bajar", r("bajada"), "--sistema", "linux-amd64", "--clase", "tgz")
	if b, err := os.ReadFile(r("bajada/" + f.Ficheros[0].Nombre)); err != nil || sobre.ID(b) != f.Ficheros[0].Sha256 || !strings.Contains(x, "los nueve puestos de la red") {
		t.Fatal(err, x)
	}
	orden(1, "no trae ningún paquete «app» para darwin-arm64", "versiones", "--red", fred, "--datos", r("nadie"), "--bajar", r("bajada"), "--sistema", "darwin-arm64")
	hasta("la página de esa puerta ya la da", func() bool {
		n, b := da("/descargas.json")
		return n == 200 && strings.Contains(string(b), `"version": "0.2.0"`) && strings.Contains(string(b), "v1/ficheros/"+f.Ficheros[1].Sha256)
	})
	if !dijo(s, "red versiones --bajar") {
		t.Fatal("el dueño del servidor no se entera de que hay otra más nueva")
	}
	// Quien ya la tiene, o tiene una posterior, no baja una más vieja.
	antes := version
	defer func() { version = antes }()
	for _, version = range []string{"0.2.0", "0.2.1"} {
		orden(0, f.Ficheros[2].Nombre, "versiones", "--red", fred, "--datos", r("nadie"), "--bajar", r("codigo"), "--codigo") // el código, siempre
		orden(1, "no hay ninguna versión más nueva que esta", "versiones", "--red", fred, "--datos", r("nadie"), "--bajar", r("bajada"))
		orden(0, "no es más nueva que esta", "versiones", "--red", fred, "--datos", r("nadie"))
	}
	version = antes

	// 4. Lo que los puestos no firman, y una que se para a tiempo.
	web2 := httptest.NewServer(http.FileServer(http.Dir(r("web"))))
	defer web2.Close()
	vieja := func(n int, version string) string { // la misma, publicada en el sitio nuevo
		t.Helper()
		_, ficha, direccion := publicar(n, version)
		b, err := os.ReadFile(ficha)
		ok(t, err)
		ok(t, os.WriteFile(ficha, []byte(strings.ReplaceAll(string(b), web.URL, web2.URL)), 0o644))
		salida := fmt.Sprintf("propuesta-%d.json", n)
		return r(salida) + "\n" + redactar(salida, ficha, strings.Replace(direccion, web.URL, web2.URL, 1))
	}
	ruta, x, _ := strings.Cut(vieja(2, "0.1.9"), "\n")
	if !strings.Contains(x, "OJO: ahora mismo los puestos no la firmarían") || !strings.Contains(x, "un número más alto") || !strings.Contains(x, "nº 2") {
		t.Fatal(x)
	}
	orden(1, "un número más alto", accion("firmar", "p1", "--si", ruta)...)
	// Quien no llega a ninguna puerta no sabe cuál era la anterior: se le dice, y no firma salvo que lo pida.
	sola := red
	sola.Puertas = []string{"http://127.0.0.1:9"}
	ok(t, escribirJSON(r("sola.json"), sola))
	aCiegas := []string{"silla", "accion", "firmar", "--red", r("sola.json"), "--datos", r("p9"), "--si", ruta}
	if x = orden(1, "no puedo comprobar que esta no vuelva a una más vieja", aCiegas...); !strings.Contains(x, "--sin-anterior") || strings.Contains(x, "Compruebo que lo publicado") {
		t.Fatal(x)
	}
	orden(0, "Firmada", append(aCiegas[:len(aCiegas)-1:len(aCiegas)-1], "--sin-anterior", ruta)...)
	// El troyano: un paquete para Linux con el nombre del de Windows, puesto el primero.
	_, ficha, _ = publicar(4, "0.4.0")
	b, err := os.ReadFile(ficha)
	ok(t, err)
	ok(t, os.WriteFile(ficha, []byte(strings.Replace(string(b), `"red-0.4.0-linux-x64.tar.gz"`, `"red-0.4.0-windows-x64.zip"`, 1)), 0o644))
	orden(1, "el paquete para linux-amd64, tgz se llama \"red-0.4.0-windows-x64.zip\"", "silla", "accion", "redactar", "version", "--red", fred, "--datos", r("nadie"), "--ficha", ficha, "--direccion", web2.URL+"/4/version.json", "--motivo", "x", "--salida", r("troyano.json"))
	ruta, x, _ = strings.Cut(vieja(3, "0.3.0"), "\n")
	if strings.Contains(x, "OJO") {
		t.Fatal(x)
	}
	for i := range 6 {
		orden(0, "Firmada", accion("firmar", fmt.Sprint("p", i+1), "--si", ruta)...)
	}
	orden(0, "Anunciada", envia("enviar", ruta)...)
	for i, dice := range []string{"ahora hay 1", "ahora hay 2", "La han vetado: no se hará"} {
		n := 1
		if i == 2 {
			n = 0
		}
		orden(n, dice, accion("vetar", fmt.Sprint("p", 7+i), "--paga", paga, "--si", ruta)...)
	}
	pasan(8)
	orden(1, "La han vetado", envia("ejecutar", ruta)...)
	ok(t, json.Unmarshal([]byte(orden(0, "", "versiones", "--red", fred, "--datos", r("nadie"), "--json")), &v))
	if v.Versiones[0].Aprobada.N != 1 {
		t.Fatalf("%+v", v)
	}
	x = orden(0, "La han vetado", accion("ver", "nadie")...)
	if strings.Count(x, "del programa") != 2 {
		t.Fatal(x)
	}
}

func TestVersionesMalUso(t *testing.T) {
	for _, x := range []struct {
		args []string
		dice string
	}{
		{[]string{"versiones", "--json", "sobra"}, "sobra «sobra»"},
		{[]string{"versiones", "--de", "la empresa"}, "--de es «puestos» o «claves»"},
		{[]string{"silla", "accion", "redactar", "version", "--red", "no-hay.json"}, "falta --motivo"},
	} {
		if n, sal, mal := ordenar(t, x.args...); n != 2 || !strings.Contains(sal+mal, x.dice) {
			t.Errorf("%v: %d %s%s", x.args, n, sal, mal)
		}
	}
}

// Qué se puede bajar lo dice el dueño de la puerta; si no dice nada, lo que han aprobado los puestos; y si no hay nada, la página misma.
func TestQuienDiceQueSePuedeBajar(t *testing.T) {
	suyo, puestos := t.TempDir(), t.TempDir()
	l := enOrden{soloEstos{suyo, ficherosPublicos}, soloEstos{puestos, []string{"/" + versiones.Descargas}}}
	lee := func(n string) string {
		f, err := l.Open(n)
		if err != nil {
			return "no hay"
		}
		defer f.Close()
		b := make([]byte, 99)
		c, _ := f.Read(b)
		return string(b[:c])
	}
	pon := func(dir, n, s string) { ok(t, os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600)) }
	pon(puestos, "red.tgz", "secreto")
	if a, b := lee("/descargas.json"), lee("/red.tgz"); a != "no hay" || b != "no hay" {
		t.Fatal(a, b)
	}
	pon(puestos, "descargas.json", "puestos")
	if x := lee("/descargas.json"); x != "puestos" {
		t.Fatal(x)
	}
	pon(suyo, "descargas.json", "suyo")
	if x := lee("/descargas.json"); x != "suyo" {
		t.Fatal(x)
	}
}

// Quien propone una versión puede publicarla en su propia puerta: la carpeta de --web se da tal cual, y lo demás sigue saliendo de dentro.
func TestPublicarEnLaPropiaPuerta(t *testing.T) {
	x := nuevaRedDePrueba(t, "propia", nil)
	dir := t.TempDir()
	grande := "\x1f\x8b" + strings.Repeat("0123456789abcdef", 5<<16) // 5 MB: sale del disco, por partes
	ok(t, os.MkdirAll(filepath.Join(dir, "0.3.0"), 0o755))
	ok(t, os.WriteFile(filepath.Join(dir, "0.3.0", "red-0.3.0-linux-x64.tar.gz"), []byte(grande), 0o644))
	ok(t, os.WriteFile(filepath.Join(dir, "0.3.0", "version.json"), []byte("{}\n"), 0o644))
	s, err := nuevoServidor(t.Context(), opcionesServidor{red: x.red, datos: t.TempDir(), escucha: "127.0.0.1:0", ficheros: []string{x.ficheros}, sinRecargas: true, web: dir})
	ok(t, err)
	s.cadena.c = x.mem
	h := httptest.NewServer(s.mux)
	defer func() { h.Close(); s.cerrar() }()
	for ruta, quiero := range map[string]string{"/0.3.0/red-0.3.0-linux-x64.tar.gz": grande, "/0.3.0/version.json": "{}\n"} {
		b := new(strings.Builder)
		r, err := http.Get(h.URL + ruta)
		ok(t, err)
		_, err = io.Copy(b, r.Body)
		r.Body.Close()
		if ok(t, err); r.StatusCode != 200 || b.String() != quiero {
			t.Fatal(ruta, r.StatusCode, b.Len())
		}
	}
	if err := versiones.EnInternet(func() []string { return nil }, true)(t.Context(), versiones.Fichero{Nombre: "red-0.3.0-linux-x64.tar.gz", Bytes: int64(len(grande)), Sha256: sobre.ID([]byte(grande)), Fuentes: []string{h.URL + "/0.3.0/red-0.3.0-linux-x64.tar.gz"}}, ""); err != nil {
		t.Fatal(err)
	}
	r, err := http.Get(h.URL + "/")
	ok(t, err)
	b := make([]byte, 200)
	n, _ := io.ReadFull(r.Body, b)
	if r.Body.Close(); !strings.Contains(string(b[:n]), "<!doctype html>") {
		t.Fatal("ha perdido la página")
	}
}

// Un servidor no hace la aprobación de una versión que su propia puerta no ha conseguido en los 7 días de aviso, y se lo dice a su dueño. Si
// la hiciera, dejaría de ofrecerse la anterior y nadie podría instalar la nueva.
func TestUnServidorNoApruebaLoQueNoTiene(t *testing.T) {
	x := nuevaRedDePrueba(t, "aprueba", nil)
	x.red.Contratos.Registro = "0x" + strings.Repeat("a6", 20)
	ctx, datos := t.Context(), t.TempDir()
	dir, cuenta := carteraDePrueba(t)
	ok(t, x.mem.Sentar(ctx, 4, cuenta))
	sitios := map[string][]byte{}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, hay := sitios[q.URL.Path]; hay {
			http.ServeContent(w, q, "", time.Time{}, strings.NewReader(string(b)))
			return
		}
		http.NotFound(w, q)
	}))
	defer web.Close()
	f := versiones.Ficha{V: 1, Version: "0.2.0"}
	for _, so := range [][2]string{{"linux-amd64", "tgz"}, {versiones.Codigo, versiones.Codigo}} {
		b := []byte("\x1f\x8b" + strings.Repeat(so[0], 100))
		p := versiones.Fichero{Sistema: so[0], Clase: so[1], Nombre: versiones.Rotulo("0.2.0", so[0], so[1]), Bytes: int64(len(b)), Sha256: sobre.ID(b)}
		p.Fuentes = []string{web.URL + "/" + p.Nombre}
		f.Ficheros = append(f.Ficheros, p)
		sitios["/"+p.Nombre] = b
	}
	perdido := sitios["/"+f.Ficheros[0].Nombre]
	delete(sitios, "/"+f.Ficheros[0].Nombre)
	sitios["/version.json"] = f.Escrita()
	ahora, err := x.mem.Ahora(ctx)
	ok(t, err)
	a := acciones.Accion{V: 1, Red: strings.ToLower(x.red.Contratos.Liquidador), Motivo: "la nueva", Caduca: time.Unix(ahora+3*x.red.Perfil.Dia, 0).UTC(),
		Version: &acciones.Version{Numero: 1, Sha256: sobre.ID(f.Escrita()), Direccion: web.URL + "/version.json"}}
	ok(t, escribirJSON(filepath.Join(datos, "decisiones.json"), acciones.Decisiones{Permitidas: []json.RawMessage{a.Fichero()}}))
	s, _ := x.servidor(datos, nil, dir)
	if !s.lleva(4) {
		t.Fatal("no lleva el puesto")
	}
	c, _, err := a.ParaElContrato(x.red)
	ok(t, err)
	ok(t, x.mem.Anunciar(ctx, c))
	x.adelanto.Add(7*x.red.Perfil.Dia + 1)
	s.custodia.Vuelta(ctx)
	err = s.gestor.vueltaDecisiones(ctx)
	if err == nil || !strings.Contains(err.Error(), "no hago la aprobación de la versión nº 1") || !strings.Contains(err.Error(), "red silla accion vetar 0x") || strings.Contains(err.Error(), "ya está lista: conexión") {
		t.Fatal(err)
	}
	sitios["/"+f.Ficheros[0].Nombre] = perdido // aparece: entonces sí la hace
	ok(t, s.custodia.Vuelta(ctx))
	if err := s.gestor.vueltaDecisiones(ctx); err == nil || strings.Contains(err.Error(), "no hago la aprobación") || !strings.Contains(err.Error(), "no puedo hacer una acción que ya está lista") { // la cadena de memoria no sabe hacerlas
		t.Fatal(err)
	}
}

// Quien apunte cientos de nombres en el Registro, antes y después, no esconde a la puerta honrada: se leen páginas al azar.
func TestRegistroLleno(t *testing.T) {
	dir, url := t.TempDir(), arrancarAnvil(t)
	paga, _ := guardarClave(t, dir, "paga", url)
	var dirs []string
	for i := range 9 {
		dirs = append(dirs, fmt.Sprintf("0x%040x", 0xa000+i))
	}
	fred := filepath.Join(dir, "red.json")
	if n, sal, mal := ordenar(t, "desplegar", "--perfil", "local", "--rpc", url, "--clave-fichero", paga, "--asientos", strings.Join(dirs, ","), "--empresa", "0x"+strings.Repeat("1", 40), "--salida", fred); n != 0 {
		t.Fatal(sal, mal)
	}
	red, err := perfil.Leer(fred)
	ok(t, err)
	rpcA(t, url, "anvil_setBlockTimestampInterval", 0) // si no, cada anuncio adelanta el reloj un segundo y aquí 90 DIA son 270 s
	anunciar := func(quien int, dominio string) {
		de := fmt.Sprintf("0x%040x", 0xbeef0000+quien)
		rpcA(t, url, "anvil_impersonateAccount", de)
		rpcA(t, url, "anvil_setBalance", de, "0xde0b6b3a7640000")
		d := append(crypto.Keccak256([]byte("anunciar(bytes32,string)"))[:4], make([]byte, 96)...)
		d[4+31], d[4+63], d[4+95] = 1, 0x40, byte(len(dominio))
		x := make([]byte, (len(dominio)+31)/32*32)
		copy(x, dominio)
		rpcA(t, url, "eth_sendTransaction", map[string]any{"from": de, "to": red.Contratos.Registro, "data": "0x" + hex.EncodeToString(append(d, x...)), "gas": "0x7a120"})
	}
	const honrada = "https://puerta-honrada.ejemplo.org"
	k, err := cadena.Abrir(t.Context(), red, nil)
	ok(t, err)
	for i := range 1500 {
		if i == 700 {
			anunciar(9999, strings.TrimPrefix(honrada, "https://"))
		}
		anunciar(i, fmt.Sprintf("n%d.gracioso.ejemplo.org", i))
	}
	veces := 0
	for ; veces < 40; veces++ {
		l, err := k.(*cadena.Cliente).Puertas(t.Context(), 500)
		ok(t, err)
		if len(l) < 500 || len(l) > 1300 {
			t.Fatal("ni pocas ni todas:", len(l))
		}
		if slices.ContainsFunc(l, func(a cadena.AnuncioPuerta) bool { return "https://"+a.Dominio == honrada }) {
			break
		}
	}
	if veces == 40 {
		t.Fatal("con cientos delante y detrás no la encuentra nadie")
	}
	// Con las que ya contestaron otras veces no depende del azar.
	datos := t.TempDir()
	ok(t, enlace.ApuntarVistas(datos, time.Now().Unix(), honrada))
	red.Puertas, red.RPC = nil, nil
	f, err := puertasDe(t.Context(), red, datos, nil, enlace.NuevoHTTP(false))
	ok(t, err)
	if l := f(); len(l) == 0 || l[0] != honrada {
		t.Fatal("no se acuerda de la que ya contestó:", l)
	}
}

type cadenaDeUna struct {
	cambios []cadena.CambioSilla
	hecha   int64
}

func (c cadenaDeUna) Aprobado(_ context.Context, q [32]byte) (cadena.Aprobacion, error) {
	if q == versiones.Clave(1) {
		return cadena.Aprobacion{Cuando: c.hecha, URI: "https://x.ejemplo.org/v"}, nil
	}
	return cadena.Aprobacion{}, nil
}
func (cadenaDeUna) Ahora(context.Context) (int64, error) { return 1 << 40, nil }
func (c cadenaDeUna) Cambios(context.Context) ([]cadena.CambioSilla, error) {
	return c.cambios, nil
}

// Nueve puestos nuestros firman y anuncian una versión. Se puede hacer del día 7 al 35 y, mientras, entran cuatro de fuera que no han firmado
// nada: no se puede decir que solo la firmaron cinco de los nuestros.
func TestCuantosEranDeCasa(t *testing.T) {
	const dia, anuncio = 86400, 100 * 86400
	red := perfil.Red{Perfil: perfil.Perfil{Dia: dia}, Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("a1", 20), Registro: "0x" + strings.Repeat("a6", 20)}}
	c := cadenaDeUna{}
	sentar := func(silla int, cuando int64, quien common.Address) {
		c.cambios = append(c.cambios, cadena.CambioSilla{Silla: silla, Desde: cuando, Quien: quien})
	}
	for i := range 9 {
		d := common.BigToAddress(big.NewInt(int64(i + 1)))
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: d.Hex()})
		red.CuentasEmpresa = append(red.CuentasEmpresa, d.Hex())
		sentar(i, 0, d)
	}
	sentar(8, 50*dia, common.HexToAddress("0x98")) // este ya no era nuestro mucho antes
	for i := range 4 {                             // uno cada 7 días
		sentar(i, anuncio+int64(i*7+1)*dia, common.HexToAddress("0x99"))
	}
	for retraso, quiero := range map[int64]int{7: 8, 35: 8, 80: 4} {
		c.hecha = anuncio + retraso*dia
		b := &buscadorVersiones{red: red, dir: t.TempDir(), c: c, h: enlace.NuevoHTTP(true), puertas: func() []string { return nil }}
		ctx, fin := context.WithTimeout(t.Context(), 100*time.Millisecond)
		v, _ := b.ultima(ctx, 0)
		if fin(); v.DeCasa != quiero {
			t.Errorf("hecha %d días después: dice %d y eran %d", retraso, v.DeCasa, quiero)
		}
	}
}

// Un programa sin red dentro y sin claves de nadie, como los de prueba, no dice que no hay otra versión: no puede saberlo.
func TestVersionesSinRedNiClaves(t *testing.T) {
	n, sal, mal := ordenar(t, "versiones", "--datos", t.TempDir())
	if n != 0 || !strings.Contains(sal, "No puedo saber si hay otra") || strings.Contains(sal, "nueve puestos") {
		t.Fatalf("%d\n%s\n%s", n, sal, mal)
	}
}

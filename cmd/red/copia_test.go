package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/copia"
	"colmena/interno/cuidador"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

const (
	palabrasDuena = "legal winner thank year wave sausage worth useful legal winner thank yellow" // públicas, de ejemplo
	palabrasOtra  = "test test test test test test test test test test test junk"
)

// escribiendo ejecuta una orden con alguien que escribe eso cuando se lo piden.
func escribiendo(t testing.TB, texto string, args ...string) (int, string) {
	t.Helper()
	papel := filepath.Join(t.TempDir(), "papel")
	ok(t, os.WriteFile(papel, []byte(texto+"\n"), 0o600))
	f, err := os.Open(papel)
	ok(t, err)
	defer f.Close()
	n, sal, mal := ordenarCon(t, f, args...)
	return n, sal + mal
}

// enEspera enciende de verdad un servidor recién creado, y dice cómo se llega a él.
func enEspera(t testing.TB, id, datos, puestos, codigo string) (string, func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	ok(t, err)
	dir := l.Addr().String()
	l.Close()
	secreto := filepath.Join(t.TempDir(), "codigo")
	ok(t, os.WriteFile(secreto, []byte("secreto-"+id), 0o600))
	ctx, parar := context.WithCancel(context.Background())
	hecho := make(chan error, 1)
	go func() {
		hecho <- correrEspera(ctx, []string{"--id", id, "--datos", datos, "--codigo", secreto, "--puestos", puestos, "--codigo-copia", codigo, "--nombres", "ninguno", "--local", dir})
	}()
	apagar := func() {
		parar()
		if err := <-hecho; err != nil {
			t.Error(err)
		}
		hecho <- nil
	}
	t.Cleanup(apagar)
	for range 200 {
		if r, err := http.Get("http://" + dir + "/v1/salud"); err == nil {
			r.Body.Close()
			return "http://" + dir, apagar
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no arranca")
	return "", nil
}

func copiaDeServidor(t testing.TB, url, id string) (p copia.Paquete) {
	t.Helper()
	ms := fmt.Sprint(time.Now().UnixMilli())
	m := hmac.New(sha256.New, []byte("secreto-"+id))
	m.Write([]byte("pide la copia|" + ms))
	r, err := http.Get(url + "/copia-llaves.json?ms=" + ms + "&sello=" + hex.EncodeToString(m.Sum(nil)))
	ok(t, err)
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK || json.Unmarshal(b, &p) != nil {
		t.Fatalf("%s: %d %s", id, r.StatusCode, b)
	}
	return p
}

// redDe escribe el red.json de esos puestos, con las direcciones donde contestarían.
func redDe(t testing.TB, puestos map[int]string, base string) string {
	t.Helper()
	red := perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], CadenaID: 42161, Azar: "falso:x", Puertas: []string{base}}
	red.Contratos.Liquidador = "0x" + strings.Repeat("a", 40)
	for n := range 9 {
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: puestos[n], URL: fmt.Sprintf("%s/a%d", base, n+1)})
	}
	ruta := filepath.Join(t.TempDir(), "red.json")
	ok(t, escribirJSON(ruta, red))
	return ruta
}

// Tres servidores de verdad nacen y dan su copia. Se pierde uno entero, y con el fichero y las 12 palabras otra máquina vuelve
// a firmar con las mismas direcciones.
func TestPerderUnServidorYRecuperarSusLlaves(t *testing.T) {
	d := t.TempDir()
	r := func(n string) string { return filepath.Join(d, n) }
	if n, s := escribiendo(t, palabrasDuena, "cartera", "crear", "--recuperar", "--sin-contrasena", "--datos", r("duena")); n != 0 {
		t.Fatal(s)
	}
	n, codigo, mal := ordenar(t, "cartera", "codigo-copia", "--datos", r("duena"))
	if codigo = strings.TrimSpace(codigo); n != 0 || len(codigo) != 69 {
		t.Fatal(n, codigo, mal)
	}
	f := copia.Fichero{V: 1, Creada: "hoy", Codigo: codigo}
	antes := map[string]*claves.Claves{}
	for id, ns := range map[string]string{"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"} {
		url, apagar := enEspera(t, id, r(id), ns, codigo)
		p := copiaDeServidor(t, url, id)
		if p.Servidor != id || p.Codigo != codigo || len(p.Puestos) != 3 {
			t.Fatalf("%+v", p)
		}
		f.Paquetes = append(f.Paquetes, p)
		k, err := claves.Leer(r(id))
		ok(t, err)
		antes[id] = k
		if resp, err := http.Get(url + "/copia-llaves.json"); err != nil || resp.StatusCode != http.StatusForbidden {
			t.Error("la copia no la baja cualquiera:", resp, err)
		}
		apagar()
	}
	ok(t, escribirJSON(r("copia.json"), f))

	// Ver y probar, sin que salga ninguna llave.
	todo := ""
	n, s, mal := ordenar(t, "silla", "copia", "ver", r("copia.json"))
	if todo += s; n != 0 || !strings.Contains(s, "los nueve puestos") || !strings.Contains(s, codigo) || !strings.Contains(s, "puesto 5  servidor b  "+f.Puestos()[4][0]) {
		t.Fatal(n, s, mal)
	}
	n, s = escribiendo(t, palabrasDuena, "silla", "copia", "probar", r("copia.json"))
	if todo += s; n != 0 || strings.Count(s, "  bien\n") != 9 || !strings.Contains(s, "abren las llaves de los nueve puestos") {
		t.Fatal(n, s)
	}
	if n, s = escribiendo(t, palabrasOtra, "silla", "copia", "probar", r("copia.json")); n != 1 || !strings.Contains(s, "son de otra cartera") {
		t.Fatal("otras palabras:", n, s)
	}
	if n, s = escribiendo(t, "hola", "silla", "copia", "probar", r("copia.json")); n != 1 || !strings.Contains(s, "no forman una cartera") {
		t.Fatal("palabras mal escritas:", n, s)
	}
	corta := f
	corta.Paquetes = f.Paquetes[:2]
	ok(t, escribirJSON(r("corta.json"), corta))
	if n, s, mal = ordenar(t, "silla", "copia", "ver", r("corta.json")); n != 1 || !strings.Contains(mal, "le faltan los puestos") {
		t.Fatal("una copia a medias:", n, s, mal)
	}
	// Alguien cambia lo cerrado por el camino: por fuera parece buena, y por eso hay que probarla con las palabras.
	mala := f
	mala.Paquetes = append([]copia.Paquete{}, f.Paquetes...)
	mala.Paquetes[1].Ct = mala.Paquetes[2].Ct
	ok(t, escribirJSON(r("mala.json"), mala))
	if n, s = escribiendo(t, palabrasDuena, "silla", "copia", "probar", r("mala.json")); n != 1 || !strings.Contains(s, "alguien lo ha cambiado") {
		t.Fatal("una copia cambiada:", n, s)
	}

	// Se pierde el servidor b con todo lo que tenía. Los otros dos siguen en la red.
	ok(t, os.RemoveAll(r("b")))
	viejo := "" // qué puesto contesta todavía
	red := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/v1/sillas":
			io.WriteString(w, `{"sillas":[]}`)
		case viejo:
			io.WriteString(w, `{"dir":"`+f.Puestos()[4][0]+`"}`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"error":"no_aqui"}`)
		}
	}))
	defer red.Close()
	de := map[int]string{}
	for n, l := range f.Puestos() {
		de[n] = l[0]
	}
	fred := redDe(t, de, red.URL)
	recuperar := func(palabras string, mas ...string) (int, string) {
		n, s := escribiendo(t, palabras, append([]string{"silla", "recuperar", "--red", fred, "--copia", r("copia.json"), "--puestos", "2,5,8"}, mas...)...)
		todo += s
		return n, s
	}

	// a) El servidor nuevo es este ordenador.
	if n, s = recuperar(palabrasOtra, "--datos", r("aqui")); n != 1 || !strings.Contains(s, "son de otra cartera") {
		t.Fatal(n, s)
	}
	viejo = "/a5/v1/estado"
	if n, s = recuperar(palabrasDuena, "--datos", r("aqui")); n != 1 || !strings.Contains(s, "el puesto 5 contesta en "+red.URL+"/a5") || !strings.Contains(s, fraseViejoApagado) {
		t.Fatal("el viejo contesta:", n, s)
	}
	if n, s = recuperar(palabrasDuena, "--datos", r("aqui"), "--confirmo", "sí"); n != 1 {
		t.Fatal("cualquier frase no vale:", n, s)
	}
	if _, err := os.Stat(r("aqui")); err == nil {
		t.Fatal("si se niega, no deja nada")
	}
	if n, s = recuperar(palabrasDuena, "--datos", r("aqui"), "--confirmo", fraseViejoApagado); n != 0 || !strings.Contains(s, "IMPORTANTE: dos servidores") {
		t.Fatal(n, s)
	}
	viejo = ""
	firma := func(dir string) {
		t.Helper()
		k, err := claves.Leer(dir)
		ok(t, err)
		if len(k.Puestos) != 3 {
			t.Fatal("solo tiene que tener las tres suyas:", k.NumerosDePuesto())
		}
		for _, n := range []int{1, 4, 7} {
			resumen := sha256.Sum256([]byte("un pago"))
			x, err := cadena.FirmarResumen(k.Puestos[n], resumen)
			ok(t, err)
			x = append([]byte{}, x...)
			if x[64] >= 27 {
				x[64] -= 27
			}
			pub, err := crypto.SigToPub(resumen[:], x)
			ok(t, err)
			if dir := crypto.PubkeyToAddress(*pub); !strings.EqualFold(dir.Hex(), de[n]) || !k.Puestos[n].Equal(antes["b"].Puestos[n]) {
				t.Errorf("el puesto %d firma con otra dirección", n+1)
			}
		}
		if i, err := os.Stat(filepath.Join(dir, "claves.json")); err != nil || runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 { // allí los permisos van de otra forma
			t.Error("cualquiera puede leer las llaves recuperadas:", i.Mode(), err)
		}
	}
	firma(r("aqui"))

	// b) El servidor nuevo es otra máquina: nace sin llaves y se le mandan cerradas para él.
	url, apagar := enEspera(t, "b", r("b2"), "", codigo)
	var alta cuidador.Alta
	leerAlta := func() {
		resp, err := http.Get(url + "/v1/alta")
		ok(t, err)
		defer resp.Body.Close()
		ok(t, json.NewDecoder(resp.Body).Decode(&alta))
	}
	leerAlta()
	nuevo, err := claves.Leer(r("b2"))
	ok(t, err)
	if len(alta.Publicas.Puestos) != 0 {
		t.Fatal("ha nacido con llaves:", alta)
	}
	para := copia.Codigo(nuevo.X.PublicKey())
	if n, s = recuperar(palabrasDuena, "--para", para, "--salida", r("llaves-b.json")); n != 0 {
		t.Fatal(n, s)
	}
	apagar()
	b, err := os.ReadFile(r("llaves-b.json"))
	ok(t, err)
	ok(t, os.WriteFile(filepath.Join(r("b2"), "llaves-b.json"), b, 0o644))
	url, _ = enEspera(t, "b", r("b2"), "", codigo)
	leerAlta()
	for _, n := range []int{1, 4, 7} {
		if alta.Publicas.Puestos[n] != de[n] {
			t.Errorf("el puesto %d no ha vuelto con su dirección", n+1)
		}
	}
	firma(r("b2"))
	if p := copiaDeServidor(t, url, "b"); p.Puestos[4] != de[4] {
		t.Error("la copia que da ahora no es la de las llaves que tiene")
	}
	// Nada de lo escrito por pantalla ni de lo que viaja lleva una llave.
	todo += string(b)
	for _, k := range antes {
		for _, x := range k.Puestos {
			if strings.Contains(todo, hex.EncodeToString(crypto.FromECDSA(x))) {
				t.Fatal("se ha visto una llave")
			}
		}
	}
	if strings.Contains(todo, "winner") {
		t.Fatal("se han visto las palabras")
	}
}

// La página del programa dice qué copia es y si las 12 palabras la abren. De las llaves y de las palabras no sale nada.
func TestProbarLaCopiaDesdeLaPagina(t *testing.T) {
	w, err := cartera.DePalabras(palabrasDuena)
	ok(t, err)
	codigo, err := codigoDe(w)
	ok(t, err)
	k, err := claves.AbrirOCrear(filepath.Join(t.TempDir(), "a"), []int{0, 1, 2, 3, 4, 5, 6, 7, 8})
	ok(t, err)
	p, err := copia.Cerrar(codigo, "a", k.Puestos)
	ok(t, err)
	hacer := func(p copia.Paquete) []byte {
		b, err := json.Marshal(copia.Fichero{V: 1, Creada: "2026-12-30T15:04:05Z", Codigo: codigo, Paquetes: []copia.Paquete{p}})
		ok(t, err)
		return b
	}
	b, buenas := hacer(p), strings.Fields(palabrasDuena)
	if r, err := probarCopia(b, nil); err != nil || r.Puestos != 9 || len(r.Huella) != 16 || r.Codigo != codigo || r.Creada == "" || r.Abre || r.Ninguna || r.Otra {
		t.Fatalf("sin palabras: %+v %v", r, err)
	}
	if r, err := probarCopia(b, buenas); err != nil || !r.Abre || r.Otra || r.Ninguna || len(r.Malas) != 0 {
		t.Fatalf("con las buenas: %+v %v", r, err)
	}
	if r, err := probarCopia(b, strings.Fields(palabrasOtra)); err != nil || r.Abre || !r.Otra {
		t.Fatalf("las de otra cartera: %+v %v", r, err)
	}
	mal := append([]string{"zzz"}, buenas[1:]...)
	if r, err := probarCopia(b, mal); err != nil || r.Abre || r.Ninguna || len(r.Malas) != 1 || r.Malas[0] != 1 {
		t.Fatalf("una que no existe: %+v %v", r, err)
	}
	mal[0] = buenas[1] // existen, pero juntas no son de nadie
	if r, err := probarCopia(b, mal); err != nil || r.Abre || !r.Ninguna {
		t.Fatalf("en otro orden: %+v %v", r, err)
	}
	rota := p
	rota.Ct = p.Ct[:len(p.Ct)-8] + "AAAAAAAA"
	if r, err := probarCopia(hacer(rota), buenas); err == nil || r.Abre {
		t.Fatalf("una estropeada parece buena: %+v", r)
	}
	for _, x := range []string{"", "{}", "hola", `{"v":1,"paquetes":[]}`} {
		if _, err := probarCopia([]byte(x), nil); err == nil {
			t.Errorf("«%s» parece una copia", x)
		}
	}
}

func TestRecuperarSeNiega(t *testing.T) {
	w, err := cartera.DePalabras(palabrasDuena)
	ok(t, err)
	codigo, err := codigoDe(w)
	ok(t, err)
	d := t.TempDir()
	k, err := claves.AbrirOCrear(filepath.Join(d, "a"), []int{0, 1, 2, 3, 4, 5, 6, 7, 8})
	ok(t, err)
	p, err := copia.Cerrar(codigo, "a", k.Puestos)
	ok(t, err)
	fcopia := filepath.Join(d, "copia.json")
	ok(t, escribirJSON(fcopia, copia.Fichero{V: 1, Codigo: codigo, Paquetes: []copia.Paquete{p}}))
	vivo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { io.WriteString(w, `{"sillas":[]}`) }))
	defer vivo.Close()
	fred, sinRed := redDe(t, p.Puestos, vivo.URL), redDe(t, p.Puestos, "http://127.0.0.1:1")
	otros := map[int]string{}
	for n, d := range p.Puestos {
		otros[(n+1)%9] = d
	}
	deOtra := redDe(t, otros, vivo.URL)
	nuevo := filepath.Join(d, "nuevo")
	otra, err := claves.AbrirOCrear(filepath.Join(d, "ocupada"), []int{3})
	ok(t, err)
	for _, x := range []struct {
		args   []string
		codigo int
		dice   string
	}{
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4"}, 2, "hacen falta"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4", "--datos", nuevo, "--para", codigo}, 2, "hacen falta"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "0", "--datos", nuevo}, 2, "de 1 a 9"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4,4", "--datos", nuevo}, 2, "distintos"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4", "--para", codigo[:68] + "8"}, 2, "mal copiado"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4", "--para", codigo}, 2, "ese es el tuyo"},
		{[]string{"--red", fred, "--copia", filepath.Join(d, "nada"), "--puestos", "4", "--datos", nuevo}, 1, "no puedo leer la copia"},
		{[]string{"--red", deOtra, "--copia", fcopia, "--puestos", "4", "--datos", nuevo}, 1, "no es de esta red"},
		{[]string{"--red", sinRed, "--copia", fcopia, "--puestos", "4", "--datos", nuevo}, 1, "no sé si el viejo sigue"},
		{[]string{"--red", fred, "--copia", fcopia, "--puestos", "4", "--datos", filepath.Join(d, "ocupada")}, 1, "ya hay otra llave para el puesto 4"},
	} {
		if n, s := escribiendo(t, palabrasDuena, append([]string{"silla", "recuperar"}, x.args...)...); n != x.codigo || !strings.Contains(s, x.dice) {
			t.Errorf("%v: %d %s", x.args[4:], n, s)
		}
	}
	if _, err := os.Stat(nuevo); err == nil {
		t.Error("al negarse ha dejado una carpeta")
	}
	if y, err := claves.Leer(filepath.Join(d, "ocupada")); err != nil || !y.Puestos[3].Equal(otra.Puestos[3]) {
		t.Error("ha pisado una llave", err)
	}
	// Un código mal copiado se descubre también al arrancar el servidor.
	ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	err = correrEspera(ctx, []string{"--id", "a", "--codigo", fcopia, "--datos", nuevo, "--codigo-copia", codigo[1:], "--nombres", "ninguno", "--local", "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "--codigo-copia") {
		t.Error(err)
	}
}

// El definitivo no se puede deshacer: el propio programa se niega si no se guarda la copia de las llaves que van a ir dentro.
func TestDesplegarPideLaCopia(t *testing.T) {
	d := t.TempDir()
	k, err := claves.AbrirOCrear(d, []int{0, 1, 2, 3, 4, 5, 6, 7, 8})
	ok(t, err)
	w, err := cartera.DePalabras(palabrasDuena)
	ok(t, err)
	codigo, err := codigoDe(w)
	ok(t, err)
	p, err := copia.Cerrar(codigo, "a", k.Puestos)
	ok(t, err)
	r := func(n string) string { return filepath.Join(d, n) }
	ok(t, escribirJSON(r("copia.json"), copia.Fichero{V: 1, Codigo: codigo, Paquetes: []copia.Paquete{p}}))
	ok(t, os.WriteFile(r("clave"), []byte(strings.Repeat("11", 32)), 0o600))
	var l []string
	for n := range 9 {
		l = append(l, p.Puestos[n])
	}
	desplegar := func(asientos []string, mas ...string) string {
		n, sal, mal := ordenar(t, append([]string{"desplegar", "--perfil", "definitivo", "--confirmo-definitivo", fraseDefinitivo, "--nombre", "x", "--simbolo", "y",
			"--rpc", "http://127.0.0.1:1,http://127.0.0.2:1,http://127.0.0.3:1", "--clave-fichero", r("clave"), "--asientos", strings.Join(asientos, ","),
			"--empresa", "0x" + strings.Repeat("1", 40), "--salida", r("s.json")}, mas...)...)
		if n != 1 {
			t.Error(n, sal, mal)
		}
		return mal
	}
	if s := desplegar(l); !strings.Contains(s, "falta --copia") {
		t.Error(s)
	}
	l[0], l[1] = l[1], l[0]
	if s := desplegar(l, "--copia", r("copia.json")); !strings.Contains(s, "no es la de estos puestos") {
		t.Error(s)
	}
	l[0], l[1] = l[1], l[0]
	// Con la copia buena pide ver con qué ejercicios se va a abrir. Si los puestos no se abrirían con ellos, no crea nada: los contratos no se pueden corregir.
	if s := desplegar(l, "--copia", r("copia.json")); !strings.Contains(s, "--trabajo") {
		t.Error(s)
	}
	banco := []byte(`{"id":"uno","enunciado":"¿2+2?","corrector":"numero","parametros":{}}` + "\n")
	trabajo := func(fichas int) string {
		man := []byte(`{"v":1}`)
		camp := fmt.Appendf(nil, `{"v":1,"tipo":"intentos","banco":"%s","n":1,"intentos":2,"max_fichas":%d,"manifiesto":"%s"}`, sobre.ID(banco), fichas, sobre.ID(man))
		for n, b := range map[string][]byte{"m.json": man, "c.json": camp, "b.jsonl": banco} {
			ok(t, os.WriteFile(r(n), b, 0o600))
		}
		return r("m.json") + "," + r("c.json") + "," + r("b.jsonl")
	}
	if s := desplegar(l, "--copia", r("copia.json"), "--trabajo", trabajo(2*tipos.MaxFichas)); !strings.Contains(s, "no se abriría ninguno de los nueve puestos") || !strings.Contains(s, "máximo de fichas") {
		t.Error(s)
	}
	if s := desplegar(l, "--copia", r("copia.json"), "--trabajo", trabajo(tipos.MaxFichas)); strings.Contains(s, "copia") || strings.Contains(s, "puestos") { // pasa de ahí y se para porque no hay cadena
		t.Error(s)
	}
}

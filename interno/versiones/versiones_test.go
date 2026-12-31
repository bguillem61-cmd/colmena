package versiones

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func falla(t *testing.T, err error, dice string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), dice) {
		t.Fatalf("se esperaba «%s» y dice: %v", dice, err)
	}
}

func init() { otraVez = 5 * time.Millisecond }

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func buena() Ficha {
	return Ficha{V: 1, Version: "0.2.0", Notas: "Contesta «mejor» & <antes>", Ficheros: []Fichero{
		{"linux-amd64", "tgz", "red-0.2.0-linux-x64.tar.gz", 10, strings.Repeat("ab", 32), []string{"https://ejemplo.invalid/a"}}}}
}

// Quien firma lee un fichero y quien instala, otro programa: los dos tienen que entender lo mismo.
func TestLaFichaSeEscribeDeUnaSolaForma(t *testing.T) {
	b := buena().Escrita()
	if f, err := Leer(b); err != nil || string(f.Escrita()) != string(b) {
		t.Fatal(f, err)
	}
	if _, err := Leer([]byte(strings.ReplaceAll(string(b), "\n", " "))); err != nil {
		t.Fatal("los espacios dan igual:", err)
	}
	cambia := func(a, c string) string { return strings.Replace(string(b), a, c, 1) }
	for nombre, s := range map[string]string{
		"un campo de más":        cambia(`"v": 1,`, `"v": 1, "nota": "x",`),
		"la versión dos veces":   cambia(`"version": "0.2.0"`, `"version": "9.0.0", "version": "0.2.0"`),
		"otro orden":             cambia(`"v": 1,`+"\n"+`  "version": "0.2.0"`, `"version": "0.2.0", "v": 1`),
		"mayúsculas en un campo": cambia(`"notas"`, `"Notas"`),
		"letras disfrazadas":     cambia("&", `\u0026`),
		"sin paquetes":           cambia(`"ficheros": [`, `"ficheros": null, "x": [`),
		"otra huella":            cambia("abab", "ABab"),
		"una mínima imposible":   cambia(`"ficheros"`, `"minima": "0.3.0", "ficheros"`),
		"dos fichas":             string(b) + string(b),
		"nada":                   "",
		"un nombre que engaña":   cambia("linux-x64.tar.gz", "windows-x64.zip"),
		"un sistema que engaña":  cambia("linux-amd64", "windows-amd64"),
		"el nombre de otra":      cambia("red-0.2.0-", "red-0.1.9-"),
	} {
		if s == string(b) {
			t.Fatal("la prueba no cambia nada:", nombre)
		}
		if f, err := Leer([]byte(s)); err == nil {
			t.Errorf("%s: se ha admitido %+v", nombre, f)
		}
	}
	f := buena()
	for _, so := range []string{"linux-arm64", "darwin-arm64"} {
		x := f.Ficheros[0]
		x.Sistema, x.Nombre = so, Rotulo(f.Version, so, x.Clase)
		f.Ficheros = append(f.Ficheros, x)
	}
	ok(t, f.Comprobar())
	for i := range f.Ficheros {
		f.Ficheros[i].Bytes = 500 << 20
	}
	falla(t, f.Comprobar(), "demasiados ficheros")
}

// Cada ordenador elige su paquete por el sistema y la clase; quien firma lee nombres. Tienen que decir lo mismo, y de cada uno solo hay uno.
func TestElNombreDiceParaQuienEs(t *testing.T) {
	for _, x := range [][3]string{
		{"windows-amd64", "instalador", "red-0.2.0-windows-x64.exe"}, {"windows-amd64", "zip", "red-0.2.0-windows-x64.zip"}, {"darwin-arm64", "app", "red-0.2.0-mac-arm64.zip"},
		{"linux-amd64", "deb", "red-0.2.0-linux-x64.deb"}, {"linux-arm64", "tgz", "red-0.2.0-linux-arm64.tar.gz"}, {Codigo, Codigo, "red-0.2.0-codigo.tar.gz"},
		{"linux-riscv64", "rpm", "red-0.2.0-linux-riscv64.rpm"}, // uno que todavía no existe: los programas de hoy entenderán su ficha
		{"mac-arm64", "app", ""}, {"linux-x64", "tgz", ""}, {"linux", "tgz", ""}, {Codigo, "tgz", ""}, {"linux-amd64", Codigo, ""}, {"linux-amd64", "../tgz", ""}, {"Linux-amd64", "tgz", ""},
	} {
		if n := Rotulo("v0.2.0", x[0], x[1]); n != x[2] {
			t.Errorf("%s %s: «%s» y se esperaba «%s»", x[0], x[1], n, x[2])
		}
	}
	// El troyano: uno con el nombre de Windows, para Linux y el primero de la lista. A quien firma en un Linux le parecería normal no haberlo construido.
	f := buena()
	malo := f.Ficheros[0]
	malo.Nombre, malo.Sha256 = "red-0.2.0-windows-x64.zip", strings.Repeat("66", 32)
	f.Ficheros = []Fichero{malo, f.Ficheros[0]}
	_, err := Leer(f.Escrita())
	falla(t, err, "tiene que llamarse red-0.2.0-linux-x64.tar.gz")
	f.Ficheros[0].Nombre = f.Ficheros[1].Nombre
	_, err = Leer(f.Escrita())
	falla(t, err, "dos paquetes para linux-amd64, tgz")
	// El .zip de un Mac se llama igual que su .app: tampoco puede haber dos.
	f.Ficheros[0].Sistema, f.Ficheros[0].Clase, f.Ficheros[0].Nombre = "darwin-arm64", "zip", "red-0.2.0-mac-arm64.zip"
	f.Ficheros[1].Sistema, f.Ficheros[1].Clase, f.Ficheros[1].Nombre = "darwin-arm64", "app", "red-0.2.0-mac-arm64.zip"
	falla(t, f.Comprobar(), "solo puede haber uno")
}

func TestComparar(t *testing.T) {
	orden := []string{"0.0.9", "0.1.0-prueba", "0.1.0-rc.1", "0.1.0", "0.1.1", "0.2.0", "0.10.0", "1.0.0", "v1.2.3"}
	for i, a := range orden {
		for j, b := range orden {
			c, err := Comparar(a, b)
			if q := map[bool]int{true: 1, false: -1}[i > j]; err != nil || i == j && c != 0 || i != j && c != q || MasAlta(a, b) != (i > j) {
				t.Errorf("%s y %s: %d %v", a, b, c, err)
			}
		}
	}
	for _, m := range []string{"", "1", "1.2", "1.2.3.4", "1.2.x", "-1.0.0", "1.2.3-", "999999.0.0"} {
		if _, err := Comparar(m, "1.0.0"); err == nil || MasAlta(m, "0.0.1") || MasAlta("9.0.0", m) {
			t.Errorf("%q aceptada", m)
		}
	}
}

// red es una cadena de mentira y unos sitios de internet en la memoria.
type red struct {
	t *testing.T
	perfil.Red
	hora      int64
	aprobadas map[[32]byte]cadena.Aprobacion
	acciones  []cadena.Anuncio
	muda      bool
	leidas    int
	sitios    map[string][]byte // ruta → fichero, en web
	web       *httptest.Server
}

func (r *red) Ahora(context.Context) (int64, error) { return r.hora, r.fallo() }
func (r *red) Acciones(_ context.Context, desde int) ([]cadena.Anuncio, error) {
	return append([]cadena.Anuncio(nil), r.acciones[desde:]...), r.fallo()
}
func (r *red) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	r.leidas++
	return r.aprobadas[que], r.fallo()
}
func (r *red) fallo() error {
	if r.muda {
		return errors.New("la cadena no contesta")
	}
	return nil
}

func nuevaRed(t *testing.T) *red {
	r := &red{t: t, hora: 1_800_000_000, aprobadas: map[[32]byte]cadena.Aprobacion{}, sitios: map[string][]byte{}}
	r.Red = perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], CadenaID: 42161}
	r.Perfil.Dia = 1
	d := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	r.Contratos = perfil.Contratos{Liquidador: d(0xa1), Registro: d(0xa6), Fondo: d(0xa5), Genesis: r.hora}
	for i := range 9 {
		r.Puestos = append(r.Puestos, perfil.Puesto{Dir: d(i + 1)})
	}
	r.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, hay := r.sitios[q.URL.Path]; hay {
			http.ServeContent(w, q, "", time.Time{}, strings.NewReader(string(b)))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(r.web.Close)
	return r
}

// publicar pone en internet una versión con dos paquetes y su código, y da cómo la aprobarían los puestos.
func (r *red) publicar(n int, version string) (Aprobada, Ficha) {
	f := Ficha{V: 1, Version: version, Notas: "La " + version}
	for _, so := range [][2]string{{"linux-amd64", "tgz"}, {"darwin-arm64", "app"}, {Codigo, Codigo}} {
		f.Ficheros = append(f.Ficheros, r.paquete(n, version, so[0], so[1]))
	}
	return r.ficha(n, "version.json", f), f
}

// paquete pone uno en internet, con el principio que le toca a los de su clase.
func (r *red) paquete(n int, version, sistema, clase string) Fichero {
	x := Fichero{Sistema: sistema, Clase: clase, Nombre: Rotulo(version, sistema, clase)}
	b := []byte(principios[strings.TrimPrefix(filepath.Ext(x.Nombre), ".")] + strings.Repeat(sistema+" "+version+"\n", 5000))
	ruta := fmt.Sprintf("/%d/%s", n, x.Nombre)
	r.sitios[ruta] = b
	x.Bytes, x.Sha256, x.Fuentes = int64(len(b)), sobre.ID(b), []string{r.web.URL + ruta}
	return x
}

// ficha pone una en internet y da cómo la aprobarían los puestos.
func (r *red) ficha(n int, nombre string, f Ficha) Aprobada {
	ruta := fmt.Sprintf("/%d/%s", n, nombre)
	r.sitios[ruta] = f.Escrita()
	return Aprobada{N: n, Sha256: sobre.ID(f.Escrita()), Direccion: r.web.URL + ruta}
}

func huella32(s string) [32]byte { b, _ := hex.DecodeString(s); return [32]byte(b) }

func (r *red) aprobar(a Aprobada) {
	r.aprobadas[Clave(a.N)] = cadena.Aprobacion{SHA256: huella32(a.Sha256), Cuando: r.hora, URI: a.Direccion}
}

func (r *red) anunciar(a Aprobada) int {
	r.acciones = append(r.acciones, cadena.Anuncio{Accion: cadena.Accion{Destino: common.HexToAddress(r.Contratos.Registro),
		Datos: cadena.DatosDeAprobar(Clave(a.N), huella32(a.Sha256), a.Direccion)}, Cuando: r.hora + 7*r.Perfil.Dia})
	return len(r.acciones) - 1
}

// dePuertas trae ficheros solo de esas puertas, o de donde se diga.
func dePuertas(l ...string) vigencias.Traer {
	return vigencias.DePuertas(enlace.NuevoHTTP(true), func() []string { return l })
}

// siempreSi es una cadena que miente.
type siempreSi struct{}

func (siempreSi) Aprobado(context.Context, [32]byte) (cadena.Aprobacion, error) {
	return cadena.Aprobacion{Cuando: 5}, nil
}

func TestValeLaUltimaSinSaltos(t *testing.T) {
	r, ctx := nuevaRed(t), t.Context()
	if u, err := Ultima(ctx, r, 0); err != nil || u.N != 0 {
		t.Fatal(u, err)
	}
	for _, n := range []int{1, 2, 4} {
		a, _ := r.publicar(n, fmt.Sprintf("0.%d.0", n))
		r.aprobar(a)
	}
	u, err := Ultima(ctx, r, 0)
	if ok(t, err); u.N != 2 || u.Direccion != r.web.URL+"/2/version.json" || u.Cuando != r.hora {
		t.Fatalf("%+v", u)
	}
	r.leidas = 0
	if v, err := Ultima(ctx, r, 2); err != nil || v != u || r.leidas != 2 {
		t.Fatal("no vuelve a leer lo que ya sabe:", v, err, r.leidas)
	}
	if v, _ := Ultima(ctx, r, 3); v.N != 0 {
		t.Fatal("si la cadena no llega a lo que ya se sabía, no se inventa nada:", v)
	}
	if _, err := Ultima(ctx, siempreSi{}, 0); err == nil {
		t.Fatal("se cree cualquier cosa")
	}
	// La ficha la dan las puertas o, si no, donde se publicó. Lo que no tenga su huella no vale.
	if f, _, err := u.Ficha(ctx, dePuertas()); err != nil || f.Version != "0.2.0" {
		t.Fatal(f, err)
	}
	r.sitios["/2/version.json"] = buena().Escrita()
	_, _, err = u.Ficha(ctx, dePuertas())
	falla(t, err, "su sha256 es otro")
}

func TestLoQueMiraUnPuesto(t *testing.T) {
	r, ctx := nuevaRed(t), t.Context()
	hay := EnInternet(func() []string { return nil }, true)
	revisar := func(a Aprobada) error { _, err := Revisar(ctx, r, dePuertas(), hay, a); return err }
	uno, f := r.publicar(1, "0.2.0")
	ok(t, revisar(uno))
	falla(t, revisar(Aprobada{N: 2, Sha256: uno.Sha256, Direccion: uno.Direccion}), "antes de la versión nº 2 hay que aprobar la 1")
	falla(t, revisar(Aprobada{N: 1, Sha256: strings.Repeat("0", 64), Direccion: uno.Direccion}), "no se puede bajar de su dirección")
	r.aprobar(uno)
	falla(t, revisar(uno), "ya está aprobada: la siguiente es la 2")
	igual, _ := r.publicar(2, "0.2.0")
	falla(t, revisar(igual), "tiene que llevar un número más alto")
	vieja, _ := r.publicar(2, "0.1.9")
	falla(t, revisar(vieja), "tiene que llevar un número más alto")
	dos, g := r.publicar(2, "0.3.0")
	ok(t, revisar(dos))
	// Un paquete que falta o que no mide lo que dice.
	ruta := "/2/" + g.Ficheros[1].Nombre
	bueno := r.sitios[ruta]
	r.sitios[ruta] = bueno[1:]
	falla(t, revisar(dos), "tiene uno de 95003 bytes y debería ser de 95004")
	delete(r.sitios, ruta)
	falla(t, revisar(dos), "no puedo dar por bueno el paquete red-0.3.0-mac-arm64.zip: no se ha podido bajar")
	// Se ha vuelto a subir otra construcción igual de larga: nadie podría instalar lo que se aprobara.
	otra := []byte(string(bueno))
	otra[len(otra)/2] ^= 1
	r.sitios[ruta] = otra
	falla(t, revisar(dos), "el contenido no es el esperado")
	r.sitios[ruta] = bueno
	ok(t, revisar(dos))
	// Un fichero que no es un programa, por ejemplo el banco de ejercicios de la red.
	banco := []byte(strings.Repeat(`{"id":"p-1","enunciado":"1 + 1"}`+"\n", 50))
	r.sitios["/2/banco"] = banco
	g.Ficheros = append(g.Ficheros, Fichero{"windows-amd64", "zip", Rotulo(g.Version, "windows-amd64", "zip"), int64(len(banco)), sobre.ID(banco), []string{r.web.URL + "/2/banco"}})
	falla(t, revisar(r.ficha(2, "banco.json", g)), "no es un .zip")
	// Si la ficha de la anterior no aparece, no se sabe si se vuelve atrás: se dice y no se firma. Si se ha perdido para siempre, una persona
	// puede pedir seguir: si no, nadie podría aprobar nunca otra.
	delete(r.sitios, "/1/version.json")
	if err := revisar(dos); !errors.Is(err, ErrSinAnterior) {
		t.Fatal(err)
	}
	_, err := Examen{Registro: r, Traer: dePuertas(), Hay: hay, SinAnterior: true}.Revisar(ctx, dos)
	ok(t, err)
	r.sitios["/1/version.json"] = f.Escrita()
	sin := Ficha{V: 1, Version: "0.4.0", Ficheros: []Fichero{}}
	falla(t, revisar(r.ficha(2, "sin.json", sin)), "algún paquete y el código")
	sin.Ficheros = g.Ficheros[:2]
	sin.Version = g.Version
	falla(t, revisar(r.ficha(2, "sin.json", sin)), "nadie podría comprobarla")
}

// Ni un número que no deje ninguno más alto para la siguiente, ni una mínima que deje a alguien sin trabajar y sin salida.
func TestNumerosYMinimasQueNoSeFirman(t *testing.T) {
	r, ctx := nuevaRed(t), t.Context()
	revisar := func(a Aprobada) error { _, err := Revisar(ctx, r, dePuertas(), nil, a); return err }
	con := func(n int, version, minima string, mas ...[2]string) Aprobada {
		_, f := r.publicar(n, version)
		f.Minima = minima
		for _, x := range mas {
			f.Ficheros = append(f.Ficheros, r.paquete(n, version, x[0], x[1]))
		}
		return r.ficha(n, "version.json", f)
	}
	todos := [][2]string{{"windows-amd64", "instalador"}, {"windows-amd64", "zip"}, {"linux-amd64", "deb"}, {"linux-arm64", "deb"}, {"linux-arm64", "tgz"}}
	falla(t, revisar(con(1, "99999.99999.99999", "")), "no se podría aprobar ninguna más")
	// La primera se compara con los paquetes de siempre: no se sabe qué tiene la gente.
	falla(t, revisar(con(1, "0.2.0", "0.2.0")), "no trae paquete para windows-amd64, instalador ni para windows-amd64, zip ni para linux-amd64, deb")
	ok(t, revisar(con(1, "0.2.0", "0.2.0", todos...)))
	uno := con(1, "0.2.0", "", todos[:2]...)
	ok(t, revisar(uno)) // sin mínima, quien no tenga el suyo sigue trabajando con el de antes
	r.aprobar(uno)
	falla(t, revisar(con(2, "2.0.0", "")), "como mucho puede ser una 1")
	ok(t, revisar(con(2, "1.0.0", "")))
	ok(t, revisar(con(2, "0.99999.0", ""))) // detrás siempre cabe la 1.0.0
	falla(t, revisar(con(2, "0.3.0", "0.2.5")), "no trae paquete para windows-amd64, instalador ni para windows-amd64, zip")
	ok(t, revisar(con(2, "0.3.0", "0.2.5", todos[:2]...))) // Linux ARM tampoco estaba en la anterior
	ok(t, revisar(con(2, "0.3.0", "")))
}

func TestDeDondeSeBaja(t *testing.T) {
	x := Fichero{Nombre: "red.tgz", Sha256: "ab", Fuentes: []string{"https://uno.ejemplo.org/red.tgz", "http://127.0.0.1:9/red.tgz"}}
	l := Fuentes(x, "https://uno.ejemplo.org/version.json?x=1", []string{"https://p.ejemplo.org/", "https://10.0.0.1"}, false)
	if s := strings.Join(l, " "); s != "https://uno.ejemplo.org/red.tgz https://p.ejemplo.org/v1/ficheros/ab" {
		t.Fatal("un servidor no visita direcciones internas, ni dos veces la misma:", s)
	}
	if l := Fuentes(x, "", []string{"http://127.0.0.1:8"}, true); len(l) != 3 {
		t.Fatal(l)
	}
	x.Fuentes = []string{"https://uno.ejemplo.org/a|https://10.0.0.1/b"}
	if l := Fuentes(x, "", nil, false); len(l) != 0 {
		t.Fatal("la segunda parte es una dirección interna:", l)
	}
	// Las que ya se conocían no quedan detrás de cientos que alguien haya apuntado en el Registro.
	var puertas []string
	for i := range 500 {
		puertas = append(puertas, fmt.Sprintf("https://p%d.ejemplo.org", i))
	}
	primeras := 0
	for _, u := range Fuentes(Fichero{Sha256: "ab"}, "", puertas, false)[:2*conocidas] {
		if i := 0; true {
			fmt.Sscanf(u, "https://p%d.", &i)
			if i < conocidas {
				primeras++
			}
		}
	}
	if primeras != conocidas {
		t.Fatal("de las conocidas, entre las primeras solo hay", primeras)
	}
}

// Aunque alguien llene el Registro de puertas que no contestan se encuentra la buena, y va la primera.
func TestPrimeroLasFuentesVivas(t *testing.T) {
	r := nuevaRed(t)
	_, f := r.publicar(1, "0.2.0")
	x := f.Ficheros[0]
	r.sitios["/corto"] = []byte("x")
	var l []string
	for i := range 40 {
		l = append(l, fmt.Sprintf("http://127.0.0.1:9/%d", i))
	}
	l = append(append(l, r.web.URL+"/corto"), x.Fuentes[0])
	antes := time.Now()
	v, err := Vivas(t.Context(), enlace.NuevoHTTP(true), x, l)
	if err != nil || len(v) != 1 || v[0] != x.Fuentes[0] || time.Since(antes) > 5*time.Second {
		t.Fatal(v, err, time.Since(antes))
	}
	if v, err := Vivas(t.Context(), enlace.NuevoHTTP(true), x, append([]string{x.Fuentes[0]}, l...)); err != nil || len(v) != len(l) || v[0] != x.Fuentes[0] {
		t.Fatal("si contesta una de las dos primeras no se pregunta a las demás, que quedan detrás:", len(v), err)
	}
	_, err = Vivas(t.Context(), enlace.NuevoHTTP(true), x, l[:41])
	falla(t, err, "debería ser de")
	// Un paquete publicado en varias partes también vale.
	b := r.sitios["/1/"+x.Nombre]
	r.sitios["/a"], r.sitios["/b"] = b[:500], b[500:]
	delete(r.sitios, "/1/"+x.Nombre)
	x.Fuentes = []string{r.web.URL + "/a|" + r.web.URL + "/b"}
	if ruta, err := x.Bajar(t.Context(), t.TempDir(), "x", "", nil, true); err != nil {
		t.Fatal(err, ruta)
	}
}

// montarPuerta pone en marcha una puerta de verdad con su custodia.
func (r *red) montarPuerta(dir string, otras ...string) (*Custodia, string) {
	r.t.Helper()
	k, err := crypto.GenerateKey()
	ok(r.t, err)
	p, err := puerta.Nuevo(puerta.Config{Red: r.Red, Clave: k})
	ok(r.t, err)
	s := httptest.NewServer(p.Rutas())
	r.t.Cleanup(s.Close)
	return NuevaCustodia(ConfigCustodia{Red: r.Red, Dir: dir, Cadena: r, Puerta: p, HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return otras }, Version: "0.1.0"}), s.URL
}

func pedir(t *testing.T, u, rango string) (int, string, http.Header) {
	t.Helper()
	q, _ := http.NewRequest("GET", u, nil)
	if rango != "" {
		q.Header.Set("Range", rango)
	}
	x, err := http.DefaultClient.Do(q)
	ok(t, err)
	defer x.Body.Close()
	b, err := io.ReadAll(x.Body)
	ok(t, err)
	return x.StatusCode, string(b), x.Header
}

// Las puertas se quedan con la última versión aprobada, y la siguen dando aunque desaparezca el sitio donde se publicó.
func TestLasPuertasGuardanLaVersion(t *testing.T) {
	r, ctx := nuevaRed(t), t.Context()
	hasta := func(que string, f func() bool) {
		t.Helper()
		for i := 0; !f(); i++ {
			if i > 300 {
				t.Fatal("no llega:", que)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	carpeta := t.TempDir()
	a, uA := r.montarPuerta(carpeta)
	ok(t, a.Vuelta(ctx)) // no hay nada que guardar

	uno, f := r.publicar(1, "0.2.0")
	da := func(u, sha string) bool {
		n, b, _ := pedir(t, u+"/v1/ficheros/"+sha, "")
		return n == 200 && sobre.ID([]byte(b)) == sha
	}
	todo := func(u string, x Aprobada, f Ficha) bool {
		return da(u, x.Sha256) && da(u, f.Ficheros[0].Sha256) && da(u, f.Ficheros[1].Sha256) && da(u, f.Ficheros[2].Sha256)
	}

	// En sus días de aviso ya la tienen las puertas: quien quiera puede mirarla antes de que se apruebe. No van todas a la vez.
	i := r.anunciar(uno)
	hasta("la guarda durante el aviso", func() bool { ok(t, a.Vuelta(ctx)); return todo(uA, uno, f) })
	if _, err := os.Stat(filepath.Join(carpeta, Descargas)); err == nil {
		t.Fatal("la página todavía no la ofrece")
	}
	r.aprobar(uno)
	r.acciones[i].Cuando = 1 // hecha
	ok(t, a.Vuelta(ctx))
	b, err := os.ReadFile(filepath.Join(carpeta, Descargas))
	ok(t, err)
	var d struct {
		Version  string
		Codigo   string
		Aprueban []string
		Archivos []struct{ Sistema, Arquitectura, Tipo, Nombre, URL, Sha256 string }
	}
	ok(t, json.Unmarshal(b, &d))
	if x := d.Archivos; d.Version != "0.2.0" || fmt.Sprint(d.Aprueban) != "[puestos]" || len(x) != 2 || x[0].Sistema+x[0].Arquitectura+x[0].Tipo != "linuxx64tar" || x[1].Sistema+x[1].Tipo != "maczip" || x[0].URL != "v1/ficheros/"+f.Ficheros[0].Sha256 || d.Codigo != "v1/ficheros/"+f.Ficheros[2].Sha256 {
		t.Fatalf("%s", b)
	}

	// Se puede seguir una bajada cortada, y se guarda con su nombre.
	n, s, h := pedir(t, uA+"/v1/ficheros/"+f.Ficheros[0].Sha256, "bytes=100-")
	if n != 206 || len(s) != int(f.Ficheros[0].Bytes)-100 || !strings.Contains(h.Get("Content-Disposition"), f.Ficheros[0].Nombre) || h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(n, len(s), h)
	}

	// Desaparece el sitio donde se publicó. Una puerta nueva, de otra gente, la copia entera de la que queda.
	r.sitios = map[string][]byte{}
	otra, uB := r.montarPuerta(t.TempDir(), uA)
	ok(t, otra.Vuelta(ctx))
	if !todo(uB, uno, f) {
		t.Fatal("la segunda puerta no la tiene entera")
	}

	// Si se reinicia sin cadena, sigue dando lo que tenía. Un paquete estropeado en el disco no se da, y se vuelve a traer.
	r.muda = true
	vuelve, uC := r.montarPuerta(carpeta, uB)
	vuelve.recordar(ctx)
	if falla(t, vuelve.Vuelta(ctx), "no contesta"); !todo(uC, uno, f) {
		t.Fatal("ha olvidado lo que tenía en el disco")
	}
	malo := filepath.Join(carpeta, f.Ficheros[1].Sha256)
	ok(t, os.WriteFile(malo, []byte("otra cosa"), 0o600))
	sano, uD := r.montarPuerta(carpeta, uB)
	if sano.recordar(ctx); da(uD, uno.Sha256) || da(uD, f.Ficheros[1].Sha256) {
		t.Fatal("da una versión con un paquete estropeado")
	}
	r.muda = false
	if ok(t, sano.Vuelta(ctx)); !todo(uD, uno, f) {
		t.Fatal("no la ha arreglado")
	}

	// Con la siguiente, la anterior se borra. La que está anunciada y nadie puede bajar no estorba a la que vale.
	dos, g := r.publicar(2, "0.3.0")
	r.aprobar(dos)
	rota, _ := r.publicar(3, "0.4.0")
	delete(r.sitios, "/3/version.json")
	j := r.anunciar(rota)
	hasta("la siguiente", func() bool { sano.Vuelta(ctx); return todo(uD, dos, g) })
	r.acciones[j].Cuando = 0 // vetada
	ok(t, sano.Vuelta(ctx))
	if da(uD, uno.Sha256) || da(uD, f.Ficheros[0].Sha256) || !todo(uD, dos, g) {
		t.Fatal("tenía que quedar solo la segunda")
	}
	l, err := os.ReadDir(carpeta)
	if ok(t, err); len(l) != 5 { // dos paquetes, el código, su ficha y descargas.json
		t.Fatal(l)
	}
	if sano.pasadas != 2 {
		t.Fatal("lo terminado no se vuelve a leer:", sano.pasadas)
	}
}

// Lo que permite el dueño del servidor se guarda antes de que nadie lo anuncie, y un paquete que no es el de la ficha no se da nunca.
func TestGuardarLoPermitido(t *testing.T) {
	r, ctx := nuevaRed(t), t.Context()
	uno, f := r.publicar(1, "0.2.0")
	r.sitios["/1/"+f.Ficheros[1].Nombre][7] ^= 1
	c, u := r.montarPuerta(t.TempDir())
	c.c.Permitidas = func() []Aprobada { return []Aprobada{uno} }
	falla(t, c.Vuelta(ctx), "versión nº 1")
	if n, _, _ := pedir(t, u+"/v1/ficheros/"+uno.Sha256, ""); n != 404 {
		t.Fatal("da la ficha de una versión que no tiene entera")
	}
	r.sitios["/1/"+f.Ficheros[1].Nombre][7] ^= 1
	ok(t, c.Vuelta(ctx))
	if n, _, _ := pedir(t, u+"/v1/ficheros/"+uno.Sha256, ""); n != 200 {
		t.Fatal(n)
	}
}

// guardada espera a que una puerta tenga entera una versión que está en su aviso: no van todas a la vez, así que tarda un poco.
func (r *red) guardada(c *Custodia, a Aprobada) {
	r.t.Helper()
	for i := 0; !c.Entera(a.Sha256); i++ {
		if i > 400 {
			r.t.Fatal("no la guarda:", a.N, c.Vuelta(r.t.Context()))
		}
		c.Vuelta(r.t.Context())
		time.Sleep(5 * time.Millisecond)
	}
}

func daFicha(t *testing.T, u string, a Aprobada) bool {
	t.Helper()
	n, _, _ := pedir(t, u+"/v1/ficheros/"+a.Sha256, "")
	return n == 200
}

// Lo que paran los puestos deja de darse y de ocupar sitio, también si todavía no han aprobado ninguna y aunque haya otra que nadie da.
func TestLoVetadoSeBorra(t *testing.T) {
	r, ctx, dir := nuevaRed(t), t.Context(), t.TempDir()
	c, u := r.montarPuerta(dir)
	perdida, _ := r.publicar(1, "0.9.0")
	delete(r.sitios, "/1/version.json")
	r.anunciar(perdida)
	for i := range 3 {
		a, _ := r.publicar(1, fmt.Sprintf("0.2.%d", i))
		j := r.anunciar(a)
		if r.guardada(c, a); !daFicha(t, u, a) {
			t.Fatal("no la da durante su aviso")
		}
		r.acciones[j].Cuando = 0 // vetada
		c.Vuelta(ctx)
		if daFicha(t, u, a) {
			t.Fatal("sigue dando una vetada")
		}
	}
	if l, err := os.ReadDir(dir); err != nil || len(l) != 0 {
		t.Fatal("y sigue ocupando sitio:", l, err)
	}
	// Una cadena que de pronto dice que no hay ninguna aprobada va atrasada: no se borra la buena, tampoco después de reiniciar.
	uno, _ := r.publicar(1, "0.3.0")
	r.aprobar(uno)
	r.guardada(c, uno)
	delete(r.aprobadas, Clave(1))
	otra, uO := r.montarPuerta(dir)
	otra.recordar(ctx)
	otra.Vuelta(ctx)
	if !daFicha(t, uO, uno) {
		t.Fatal("ha borrado la aprobada porque un punto de acceso a la cadena va atrasado")
	}
}

// Entre todas no ocupan más de lo que dice la guía. La que vale y la siguiente caben siempre.
func TestLoQueOcupanLasVersiones(t *testing.T) {
	r := nuevaRed(t)
	c, _ := r.montarPuerta(t.TempDir())
	grande := func(n, partes int) Aprobada {
		a := Aprobada{N: n, Sha256: strings.Repeat(fmt.Sprint(n), 64)}
		f := Ficha{}
		for i := range partes {
			f.Ficheros = append(f.Ficheros, Fichero{Bytes: maxTotal / 4, Sha256: fmt.Sprintf("%d-%d", n, i)})
		}
		c.completas[a.Sha256] = f
		return a
	}
	l, fallos := c.caben(t.Context(), []Aprobada{grande(1, 4), grande(2, 4), grande(3, 1), grande(4, 2)})
	if len(l) != 2 || l[1].N != 2 || len(fallos) != 2 {
		t.Fatal(len(l), fallos)
	}
	falla(t, fallos[0], "como mucho 2,1 GB entre todas")
	l, _ = c.caben(t.Context(), []Aprobada{grande(1, 1), grande(2, 1), grande(3, 1), grande(4, 1)})
	if len(l) != 4 {
		t.Fatal("cabían las cuatro:", len(l))
	}
}

// Aunque seis puestos aprueben una más vieja, la página de una puerta no vuelve atrás ni pierde la que daba. Tampoco después de reiniciarse.
func TestLaPaginaNoVuelveAtras(t *testing.T) {
	r, ctx, dir := nuevaRed(t), t.Context(), t.TempDir()
	c, u := r.montarPuerta(dir)
	ofrece := func() string {
		t.Helper()
		var d struct{ Version string }
		b, err := os.ReadFile(filepath.Join(dir, Descargas))
		ok(t, err)
		ok(t, json.Unmarshal(b, &d))
		return d.Version
	}
	uno, _ := r.publicar(1, "0.2.0")
	r.aprobar(uno)
	ok(t, c.Vuelta(ctx))
	vieja, _ := r.publicar(2, "0.1.9")
	r.aprobar(vieja)
	ok(t, c.Vuelta(ctx))
	if v := ofrece(); v != "0.2.0" || !daFicha(t, u, uno) || !daFicha(t, u, vieja) {
		t.Fatal("la página ofrece la", v)
	}
	r.sitios = map[string][]byte{} // ya nadie más las tiene
	otra, uO := r.montarPuerta(dir)
	otra.recordar(ctx)
	ok(t, otra.Vuelta(ctx))
	if v := ofrece(); v != "0.2.0" || !daFicha(t, uO, uno) {
		t.Fatal("al reiniciarse ofrece la", v)
	}
	tres, _ := r.publicar(3, "0.3.0")
	r.aprobar(tres)
	ok(t, otra.Vuelta(ctx))
	if v := ofrece(); v != "0.3.0" || daFicha(t, uO, uno) || daFicha(t, uO, vieja) {
		t.Fatal("con una más alta, vuelve a ser la última:", v)
	}
}

// Una versión que nombra como paquete un fichero de la propia red no puede llevárselo cuando se borra.
func TestLaPuertaNoPierdeFicherosDeLaRed(t *testing.T) {
	r, ctx, dir := nuevaRed(t), t.Context(), t.TempDir()
	banco := []byte(strings.Repeat(`{"id":"p-1","enunciado":"1 + 1"}`+"\n", 50))
	campana := []byte(fmt.Sprintf(`{"v":1,"nombre":"x","tipo":"intentos","banco":"%s","n":50,"intentos":2,"max_fichas":96,"manifiesto":"%s","desde":0}`, sobre.ID(banco), strings.Repeat("a", 64)))
	ok(t, os.WriteFile(filepath.Join(dir, "banco.jsonl"), banco, 0o600))
	ok(t, os.WriteFile(filepath.Join(dir, "campana.json"), campana, 0o600))
	r.Campana = sobre.ID(campana)
	k, err := crypto.GenerateKey()
	ok(t, err)
	p, err := puerta.Nuevo(puerta.Config{Red: r.Red, Clave: k, Ficheros: []string{dir}})
	ok(t, err)
	s := httptest.NewServer(p.Rutas())
	defer s.Close()
	c := NuevaCustodia(ConfigCustodia{Red: r.Red, Dir: t.TempDir(), Cadena: r, Puerta: p, HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return nil }})
	_, f := r.publicar(1, "0.2.0")
	r.sitios["/1/banco"] = banco
	f.Ficheros = append(f.Ficheros, Fichero{"windows-amd64", "zip", Rotulo(f.Version, "windows-amd64", "zip"), int64(len(banco)), sobre.ID(banco), []string{r.web.URL + "/1/banco"}})
	uno := r.ficha(1, "version.json", f) // seis puestos se empeñan en aprobarla
	r.aprobar(uno)
	ok(t, c.Vuelta(ctx))
	dos, _ := r.publicar(2, "0.3.0")
	r.aprobar(dos)
	ok(t, c.Vuelta(ctx))
	if daFicha(t, s.URL, uno) {
		t.Fatal("no ha borrado la anterior")
	}
	if n, b, _ := pedir(t, s.URL+"/v1/ficheros/"+sobre.ID(banco), ""); n != 200 || b != string(banco) {
		t.Fatal("la puerta ha dejado de dar un fichero de la red:", n)
	}
}

// Un nombre de internet puede apuntar a este mismo ordenador, y eso no se ve en la dirección. Tampoco se visita: ni el programa de una persona,
// ni un puesto antes de firmar.
func TestUnNombreQueApuntaHaciaDentro(t *testing.T) {
	dns, err := net.ListenPacket("udp", "127.0.0.1:0")
	ok(t, err)
	defer dns.Close()
	go func() { // cualquier nombre es esta máquina
		b := make([]byte, 1500)
		for {
			_, quien, err := dns.ReadFrom(b)
			if err != nil {
				return
			}
			i := 12
			for b[i] != 0 {
				i += int(b[i]) + 1
			}
			r := append([]byte{b[0], b[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, b[12:i+5]...)
			if b[i+2] == 1 { // pregunta por IPv4
				r[7] = 1
				r = append(r, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 127, 0, 0, 1)
			}
			dns.WriteTo(r, quien)
		}
	}()
	antes, espera := net.DefaultResolver, otraVez
	net.DefaultResolver, otraVez = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return net.Dial("udp", dns.LocalAddr().String())
	}}, time.Millisecond
	defer func() { net.DefaultResolver, otraVez = antes, espera }()
	var golpes atomic.Int64
	dentro := httptest.NewUnstartedServer(http.NotFoundHandler())
	dentro.Config.ConnState = func(_ net.Conn, e http.ConnState) {
		if e == http.StateNew {
			golpes.Add(1)
		}
	}
	dentro.StartTLS()
	defer dentro.Close()
	_, puerto, _ := net.SplitHostPort(dentro.Listener.Addr().String())
	x := Fichero{Nombre: "red.tgz", Bytes: 9, Sha256: strings.Repeat("a", 64), Fuentes: []string{"https://trampa.example.com:" + puerto + "/borrar"}}
	_, err = x.Bajar(t.Context(), t.TempDir(), x.Nombre, "", nil, false)
	if !errors.Is(err, enlace.ErrInterna) || golpes.Load() != 0 {
		t.Fatal("se ha intentado visitar una dirección interna:", golpes.Load(), err)
	}
	if err := EnInternet(func() []string { return nil }, false)(t.Context(), x, ""); !errors.Is(err, enlace.ErrInterna) || golpes.Load() != 0 {
		t.Fatal("al comprobar antes de firmar se ha intentado visitar una dirección interna:", golpes.Load(), err)
	}
}

type viaje func(*http.Request) (*http.Response, error)

func (f viaje) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Una puerta cualquiera del Registro no puede hacer que el servidor de otro visite direcciones suyas de dentro: ni contestando bien a la
// primera pregunta y redirigiendo después, ni poniendo una dirección interna como segunda parte.
func TestNadieMandaVisitarDireccionesInternas(t *testing.T) {
	var golpes, desviadas atomic.Int64
	dentro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { golpes.Add(1); w.WriteHeader(404) }))
	defer dentro.Close()
	r, ctx := nuevaRed(t), t.Context()
	uno, f := r.publicar(1, "0.2.0")
	for i := range f.Ficheros {
		f.Ficheros[i].Fuentes = []string{"https://ya-no-existe.ejemplo.org/a|" + dentro.URL + "/interno/borrar", "https://ya-no-existe.ejemplo.org/b"}
	}
	uno = r.ficha(1, "version.json", f)
	r.aprobar(Aprobada{N: 1, Sha256: uno.Sha256, Direccion: "https://ya-no-existe.ejemplo.org/version.json"})
	r.Perfil.Nombre = "definitivo" // en la red de pruebas de una sola máquina todo son direcciones internas
	bueno := enlace.NuevoHTTP(false)
	mala := &http.Client{CheckRedirect: bueno.CheckRedirect, Transport: viaje(func(q *http.Request) (*http.Response, error) {
		da := func(codigo int, cab map[string]string, cuerpo string) (*http.Response, error) {
			x := &http.Response{StatusCode: codigo, Status: http.StatusText(codigo), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(cuerpo)), ContentLength: int64(len(cuerpo)), Request: q}
			for k, v := range cab {
				x.Header.Set(k, v)
			}
			return x, nil
		}
		switch {
		case q.URL.Host == "ya-no-existe.ejemplo.org":
			return nil, errors.New("no existe")
		case q.URL.Host != "mala.ejemplo.org":
			return bueno.Transport.RoundTrip(q)
		case strings.HasSuffix(q.URL.Path, uno.Sha256):
			return da(200, nil, string(f.Escrita()))
		case q.Header.Get("Range") == "bytes=0-0":
			for _, x := range f.Ficheros {
				if strings.HasSuffix(q.URL.Path, x.Sha256) {
					return da(206, map[string]string{"Content-Range": fmt.Sprintf("bytes 0-0/%d", x.Bytes)}, "p")
				}
			}
		}
		desviadas.Add(1)
		return da(302, map[string]string{"Location": dentro.URL + "/interno/borrar?todo=1"}, "")
	})}
	k, err := crypto.GenerateKey()
	ok(t, err)
	p, err := puerta.Nuevo(puerta.Config{Red: r.Red, Clave: k})
	ok(t, err)
	c := NuevaCustodia(ConfigCustodia{Red: r.Red, Dir: t.TempDir(), Cadena: r, Puerta: p, HTTP: mala, Puertas: func() []string { return []string{"https://mala.ejemplo.org"} }})
	ctx, fin := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer fin()
	if err := c.Vuelta(ctx); err == nil || golpes.Load() != 0 {
		t.Fatal("el servicio interno ha recibido peticiones:", golpes.Load(), err)
	}
	if desviadas.Load() == 0 {
		t.Fatal("los paquetes no se bajan con el cliente que no visita direcciones internas")
	}
}

package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/versiones"
)

type firmante struct {
	pub  []ed25519.PublicKey
	priv []ed25519.PrivateKey
}

func nuevoFirmante(t *testing.T) firmante {
	var f firmante
	for range 4 { // la cuarta no está dentro del programa
		p, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		f.pub, f.priv = append(f.pub, p), append(f.priv, k)
	}
	return f
}

func (f firmante) firmar(v any, quien ...int) []byte {
	c := jsonDe(v)
	var s Firmado
	for _, q := range quien {
		s = FirmarVersion(s, fmt.Sprint("K", q), f.priv[q], c)
	}
	s.Cuerpo = FirmarVersion(Firmado{}, "", f.priv[0], c).Cuerpo
	return jsonDe(s)
}

func (f firmante) claves() string {
	var l []string
	for _, p := range f.pub[:3] {
		l = append(l, hex.EncodeToString(p))
	}
	return strings.Join(l, ",")
}

func versionBuena() versiones.Ficha {
	return versiones.Ficha{V: 1, Version: "0.2.0", Caduca: 2000, Notas: "n", Ficheros: []versiones.Fichero{
		{Sistema: "linux-amd64", Clase: "tgz", Nombre: "red-0.2.0-linux-x64.tar.gz", Bytes: 10, Sha256: strings.Repeat("ab", 32), Fuentes: []string{"https://ejemplo.invalid/a"}}}}
}

// paraMi es el paquete de esa versión para el ordenador que hace la prueba.
func paraMi(version, clase, fuente string) []versiones.Fichero {
	return []versiones.Fichero{{Sistema: sistemaPaquete(), Clase: clase, Nombre: versiones.Rotulo(version, sistemaPaquete(), clase), Bytes: 10, Sha256: strings.Repeat("ab", 32), Fuentes: []string{fuente}}}
}

// Los avisos falsos posibles: ninguno puede pasar.
func TestVersionesFalsas(t *testing.T) {
	f := nuevoFirmante(t)
	ahora := time.Unix(1000, 0)
	pasa := func(b []byte, vista string) error {
		_, err := ComprobarVersion(b, f.pub[:3], vista, ahora)
		return err
	}
	for _, q := range [][]int{{0, 1}, {1, 2}, {2, 0}, {0, 1, 2}, {3, 0, 1}} {
		if err := pasa(f.firmar(versionBuena(), q...), "0.1.0"); err != nil {
			t.Errorf("firmas %v: %v", q, err)
		}
	}
	for _, q := range [][]int{{}, {0}, {2}, {0, 0}, {1, 1, 1}, {0, 3}, {3, 3}} {
		if err := pasa(f.firmar(versionBuena(), q...), ""); err == nil || !strings.Contains(err.Error(), "firmas") {
			t.Errorf("firmas %v: debía rechazarse: %v", q, err)
		}
	}
	malos := map[string]func(*versiones.Ficha){
		"caducada":              func(v *versiones.Ficha) { v.Caduca = 1000 },
		"sin caducidad":         func(v *versiones.Ficha) { v.Caduca = 0 },
		"versión más vieja":     func(v *versiones.Ficha) { v.Version = "0.0.9" },
		"versión rara":          func(v *versiones.Ficha) { v.Version = "la última" },
		"otro formato":          func(v *versiones.Ficha) { v.V = 2 },
		"nombre con carpeta":    func(v *versiones.Ficha) { v.Ficheros[0].Nombre = "../../bin/sh" },
		"nombre con barra":      func(v *versiones.Ficha) { v.Ficheros[0].Nombre = `a\b` },
		"nombre oculto":         func(v *versiones.Ficha) { v.Ficheros[0].Nombre = ".bashrc" },
		"sha corto":             func(v *versiones.Ficha) { v.Ficheros[0].Sha256 = "ab" },
		"sin tamaño":            func(v *versiones.Ficha) { v.Ficheros[0].Bytes = 0 },
		"enorme":                func(v *versiones.Ficha) { v.Ficheros[0].Bytes = 1 << 40 },
		"sin fuentes":           func(v *versiones.Ficha) { v.Ficheros[0].Fuentes = nil },
		"http sin cifrar":       func(v *versiones.Ficha) { v.Ficheros[0].Fuentes = []string{"http://ejemplo.invalid/a"} },
		"fichero de este disco": func(v *versiones.Ficha) { v.Ficheros[0].Fuentes = []string{"file:///etc/passwd"} },
		"mínima rara":           func(v *versiones.Ficha) { v.Minima = "x" },
		"mínima de otra":        func(v *versiones.Ficha) { v.Minima = "0.2.1" },
		"notas de dos líneas":   func(v *versiones.Ficha) { v.Notas = "a\nb" },
	}
	for n, c := range malos {
		v := versionBuena()
		c(&v)
		if err := pasa(f.firmar(v, 0, 1), "0.1.0"); err == nil {
			t.Errorf("%s: debía rechazarse", n)
		}
	}
	// Cambiar una letra del cuerpo o traer firmas hechas para otra cosa.
	var s Firmado
	if err := json.Unmarshal(f.firmar(versionBuena(), 0, 1), &s); err != nil {
		t.Fatal(err)
	}
	s.Cuerpo = FirmarVersion(Firmado{}, "", f.priv[0], []byte(strings.Replace(string(jsonDe(versionBuena())), "0.2.0", "0.9.0", 1))).Cuerpo
	if pasa(jsonDe(s), "") == nil {
		t.Error("cuerpo cambiado aceptado")
	}
	c := jsonDe(versionBuena())
	h := sha256.Sum256(c)
	otra := FirmarVersion(Firmado{}, "", f.priv[0], c)
	otra.Firmas = nil
	for i := range 2 {
		otra.Firmas = append(otra.Firmas, FirmaVersion{"K", hex.EncodeToString(ed25519.Sign(f.priv[i], []byte("rv1/orden\n"+hex.EncodeToString(h[:]))))})
	}
	if pasa(jsonDe(otra), "") == nil {
		t.Error("vale una firma hecha para una orden de servidor")
	}
	for _, b := range []string{"", "{}", "[]", `{"cuerpo":"%"}`, `{"cuerpo":"e30"}`} {
		if pasa([]byte(b), "") == nil {
			t.Errorf("%q aceptado", b)
		}
	}
}

func TestLeerClaves(t *testing.T) {
	f := nuevoFirmante(t)
	c := f.claves()
	if k, err := LeerClaves(c); err != nil || len(k) != 3 {
		t.Fatal(err)
	}
	una, _, _ := strings.Cut(c, ",")
	for _, m := range []string{"", una, una + "," + una + "," + una, c + "," + hex.EncodeToString(f.pub[3]), "x,y,z"} {
		if _, err := LeerClaves(m); err == nil {
			t.Errorf("%.20s…: aceptada", m)
		}
	}
}

// Varias fuentes: una muerta, una falsa y una parada en el pasado no tapan a la buena; y lo ya visto no baja.
func TestBuscarVersion(t *testing.T) {
	f := nuevoFirmante(t)
	s0 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("otra cosa!")) }))
	defer s0.Close()
	nueva := versionBuena()
	nueva.Version, nueva.Caduca = "0.3.0", time.Now().Add(time.Hour).Unix()
	nueva.Minima = "0.2.5"
	nueva.Ficheros = paraMi("0.3.0", "tgz", s0.URL)
	vieja := nueva
	vieja.Version, vieja.Minima, vieja.Ficheros = "0.2.0", "", paraMi("0.2.0", "tgz", s0.URL)
	resp := map[string][]byte{"/vieja": f.firmar(vieja, 0, 1), "/buena": f.firmar(nueva, 1, 2), "/falsa": f.firmar(nueva, 0, 3)}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := resp[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer s.Close()
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.Clase = "tgz" })
	avisos := func(rutas ...string) {
		var l []string
		for _, r := range rutas {
			l = append(l, s.URL+r)
		}
		m.a.mu.Lock()
		m.a.avisos = avisosVersion{f.claves(), strings.Join(l, ","), 3 * time.Second, true}
		m.a.mu.Unlock()
	}
	avisos("/nada", "/falsa", "/vieja", "/buena")
	if err := m.a.mirarVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := m.estado()
	if e.Actualizacion == nil || e.Actualizacion.Version != "0.3.0" || e.Actualizacion.Estado != "disponible" || e.Actualizacion.Bytes != 10 ||
		!slices.Equal(e.Actualizacion.Aprueban, []string{"claves"}) || e.OtraVersion != nil {
		t.Fatalf("%s", jsonDe(e.Actualizacion))
	}
	if puedeInstalar("tgz") && !strings.Contains(strings.Join(e.Funciones, ","), "actualizar") {
		t.Fatal("no anuncia que sabe actualizar")
	}
	// Con las claves del programa no se puede parar a nadie: solo se avisa de que hay una mínima.
	m.manda("/local/empezar", `{"acepta":"1"}`)
	if e = m.hasta("trabajando", faseEs("trabajando", "examinando")); !slices.ContainsFunc(e.Avisos, func(x Aviso) bool { return x.Codigo == "version_antigua" && strings.Contains(x.Texto, "0.2.5") }) {
		t.Fatalf("%s", jsonDe(e.Avisos))
	}
	// Ahora todas las fuentes ofrecen una más vieja, bien firmada: se rechaza por ir hacia atrás.
	avisos("/vieja")
	if err := m.a.mirarVersion(context.Background()); err == nil || !strings.Contains(err.Error(), "más vieja") {
		t.Fatalf("aceptada una versión hacia atrás: %v", err)
	}
	// Lo que hay en la dirección no es lo firmado: no se instala nada y se dice.
	if puedeInstalar("tgz") {
		m.manda("/local/actualizar", "{}")
		e = m.hasta("error al actualizar", func(e Estado) bool { return e.Actualizacion.Estado == "error" })
		if e.Actualizacion.Detalle == "" {
			t.Fatal("sin explicación")
		}
	}
}

func TestSinClavesNoHayActualizaciones(t *testing.T) {
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.Clase = "tgz" })
	if strings.Contains(strings.Join(m.estado().Funciones, ","), "actualizar") {
		t.Fatal("anuncia algo que no puede hacer")
	}
	if err := m.pag.json(context.Background(), "POST", "/local/actualizar", "{}", nil); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatal(err)
	}
}

// El instalador de Windows vuelve a abrir el programa sin opciones. Quien tiene sus datos en otra carpeta debe
// encontrarlos: con la de siempre vería una cartera nueva, sin sus monedas.
func TestActualizarConOtraCarpeta(t *testing.T) {
	t.Setenv("RED_DATOS", "")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("un paquete")) }))
	defer s.Close()
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.OtroDir = true })
	m.a.mu.Lock()
	m.a.avisos.local = true
	m.a.mu.Unlock()
	h := sha256.Sum256([]byte("un paquete"))
	v := versiones.Ficha{Version: "0.2.0", Caduca: time.Now().Add(time.Hour).Unix()}
	err := m.a.instalarVersion(&oferta{hallada: hallada{Ficha: v}, fich: versiones.Fichero{Nombre: "red.exe", Bytes: 10, Sha256: hex.EncodeToString(h[:]), Fuentes: []string{s.URL}}})
	if err == nil || !strings.Contains(err.Error(), "no se puede actualizar sola") { // aquí no hay instalador que abrir
		t.Fatal(err)
	}
	if d := os.Getenv("RED_DATOS"); d != m.dir {
		t.Fatalf("el instalador no sabe dónde están los datos: %q", d)
	}
}

func TestParaReabrir(t *testing.T) {
	g := strings.Join(paraReabrir([]string{"--datos", "/mis datos", "--oculto", "-puerto=9", "--esperar=true", "-oculto=true"}), "|")
	if g != "app|--datos|/mis datos|-puerto=9|--esperar" {
		t.Fatal(g)
	}
}

// dePuestos hace de cadena y de puertas: lo que han aprobado los nueve puestos.
type dePuestos struct {
	u    versiones.Aprobada
	f    versiones.Ficha
	casa int
	err  error
}

func (d *dePuestos) ultima(context.Context, int) (VersionAprobada, error) {
	return VersionAprobada{d.u, d.f, d.casa}, d.err
}

// Los dos caminos: ninguno tapa al otro, cada versión dice quién responde de ella y se instala justo la que se pulsa.
func TestVersionesDeLosPuestos(t *testing.T) {
	f := nuevoFirmante(t)
	pedidos := make(chan string, 9)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { pedidos <- r.URL.Path; http.NotFound(w, r) }))
	defer s.Close()
	version := func(n string, sha byte) versiones.Ficha {
		l := paraMi(n, "tgz", s.URL+"/fuente")
		l[0].Sha256 = strings.Repeat(string(sha), 64)
		return versiones.Ficha{V: 1, Version: n, Notas: "La " + n, Ficheros: l}
	}
	var firmada []byte
	claves := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(firmada) }))
	defer claves.Close()
	firma := func(v versiones.Ficha) {
		v.Caduca = time.Now().Add(time.Hour).Unix()
		firmada = f.firmar(v, 0, 1)
	}
	d := &dePuestos{}
	dir := t.TempDir()
	poner := func(c *Config, _ *montaje) {
		c.Clase, c.VersionDePuestos = "tgz", d.ultima
		c.Puertas = func(context.Context) []string { return []string{s.URL + "/puerta"} }
		c.Red.Contratos.Registro = "0xA6"
	}
	m := montar(t, dir, poner)
	mira := func(dice string) (e Estado) {
		t.Helper()
		if err := m.a.mirarVersion(context.Background()); dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Fatalf("se esperaba «%s»: %v", dice, err)
		}
		return m.estado()
	}
	es := func(e *EstadoVersion, version string, aprueban ...string) {
		t.Helper()
		if version == "" && e == nil {
			return
		}
		if e == nil || e.Version != version || !slices.Equal(e.Aprueban, aprueban) || e.Estado != "disponible" {
			t.Fatalf("se esperaba la %s de %v: %s", version, aprueban, jsonDe(e))
		}
	}

	// Sin ninguna clave dentro, el programa sabe actualizarse: le basta con los puestos.
	e := mira("")
	if es(e.Actualizacion, ""); puedeInstalar("tgz") && !slices.Contains(e.Funciones, "actualizar") {
		t.Fatal(e.Funciones)
	}
	d.u, d.f, d.casa = versiones.Aprobada{N: 1, Direccion: s.URL + "/ficha/version.json"}, version("0.2.0", 'a'), 9
	e = mira("")
	if es(e.Actualizacion, "0.2.0", "puestos"); *e.Actualizacion.DeCasa != 9 {
		t.Fatal("los nueve son todavía de quien hizo el programa, y no lo dice")
	}
	d.casa = -1
	if e = mira(""); e.Actualizacion.DeCasa != nil {
		t.Fatal("no se sabe, y se inventa un número")
	}
	es(e.OtraVersion, "")

	// Las claves firman el mismo paquete: es una sola versión y responden los dos.
	m.a.mu.Lock()
	m.a.avisos = avisosVersion{f.claves(), claves.URL, 3 * time.Second, true}
	m.a.mu.Unlock()
	firma(version("0.2.0", 'a'))
	e = mira("")
	es(e.Actualizacion, "0.2.0", "puestos", "claves")
	es(e.OtraVersion, "")
	// El mismo número con otro paquete no es la misma, y se enseñan las dos.
	firma(version("0.2.0", 'b'))
	e = mira("")
	es(e.Actualizacion, "0.2.0", "puestos")
	es(e.OtraVersion, "0.2.0", "claves")

	// Quien robara las claves anunciaría la más alta posible y mandaría parar a todas las demás. Ni tapa lo que aprueben después los
	// puestos ni para a nadie.
	robada := version("99999.0.0", 'c')
	robada.Minima = "99999.0.0"
	firma(robada)
	mira("")
	d.u.N, d.f = 2, version("0.3.0", 'd')
	e = mira("")
	es(e.Actualizacion, "0.3.0", "puestos")
	es(e.OtraVersion, "99999.0.0", "claves")
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("trabaja aunque las claves digan que no", faseEs("trabajando", "examinando"))

	// Se instala la que se pulsa, y ninguna otra. La dan la dirección de la ficha y cualquier puerta.
	if puedeInstalar("tgz") {
		m.manda("/local/actualizar", `{"sha256":"`+strings.Repeat("d", 64)+`"}`)
		e = m.hasta("error al bajar", func(e Estado) bool { return e.Actualizacion.Estado == "error" })
		if e.OtraVersion.Estado != "disponible" {
			t.Fatalf("%s", jsonDe(e.OtraVersion))
		}
		close(pedidos)
		vistos := map[string]bool{}
		for p := range pedidos {
			vistos[p] = true
		}
		if len(vistos) != 3 || !vistos["/fuente"] || !vistos["/ficha/"+versiones.Rotulo("0.3.0", sistemaPaquete(), "tgz")] || !vistos["/puerta/v1/ficheros/"+strings.Repeat("d", 64)] {
			t.Fatal(vistos)
		}
		if err := m.pag.json(context.Background(), "POST", "/local/actualizar", `{"sha256":"`+strings.Repeat("e", 64)+`"}`, nil); err == nil || !strings.Contains(err.Error(), "409") {
			t.Fatal("instala algo que no se había enseñado:", err)
		}
	}

	// Que falle un camino no estorba al otro, y lo que ya se sabía sigue ahí.
	firmada = nil
	e = mira("no se entiende")
	es(e.Actualizacion, "0.3.0", "puestos")
	d.err = errors.New("la cadena no contesta")
	es(mira("la cadena no contesta").Actualizacion, "0.3.0", "puestos")
	d.err = nil

	// Hacia atrás, nunca: ni un punto de acceso atrasado ni una aprobada con un número más bajo. Tampoco después de cerrarlo.
	m.cerrar()
	m = montar(t, dir, poner)
	d.u, d.f = versiones.Aprobada{}, versiones.Ficha{}
	es(mira("va atrasado").Actualizacion, "")
	d.u, d.f = versiones.Aprobada{N: 3}, version("0.2.5", 'f')
	es(mira("más vieja que la 0.3.0").Actualizacion, "")

	// Solo los puestos pueden decir que una versión ya no sirve para trabajar.
	d.u.N, d.f = 4, version("0.4.0", 'a')
	d.f.Minima = "0.4.0"
	mira("")
	m.hasta("versión vieja", faseEs("error", "version"))
	time.Sleep(2500 * time.Millisecond)
	n := m.ia.m.fichas.Load()
	time.Sleep(300 * time.Millisecond)
	if g := m.ia.m.fichas.Load(); g != n {
		t.Fatalf("dice que la versión no vale y sigue gastando: %d fichas", g-n)
	}
	d.u.N, d.f = 5, version("0.4.1", 'b') // la siguiente ya no lo pide
	mira("")
	m.hasta("vuelve a trabajar", faseEs("trabajando", "examinando"))

	// Con otra red, la cuenta empieza de cero.
	m.cerrar()
	d.u, d.f = versiones.Aprobada{N: 1}, version("0.2.0", 'a')
	m = montar(t, dir, func(c *Config, x *montaje) { poner(c, x); c.Red.Contratos.Registro = "0xB7" })
	es(mira("").Actualizacion, "0.2.0", "puestos")
}

// Una versión sin paquete para este ordenador se enseña y lo dice. Si las de los dos caminos no traen ninguno, no por eso son la misma.
func TestVersionSinPaqueteParaEsteOrdenador(t *testing.T) {
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.Clase = "tgz" })
	otra := func(sha string) hallada {
		return hallada{Ficha: versiones.Ficha{V: 1, Version: "0.9.0", Notas: sha, Ficheros: []versiones.Fichero{{Sistema: "otro-sistema", Clase: "tgz", Nombre: "red-0.9.0-otro-sistema.tar.gz", Bytes: 1, Sha256: strings.Repeat(sha, 64), Fuentes: []string{"https://x.ejemplo.org/a"}}}}}
	}
	nada := func(*guardado) {}
	for quien, sha := range map[string]string{versiones.Puestos: "a", versiones.Claves: "b"} {
		if err := m.a.hallar(quien, otra(sha), nada); err != nil {
			t.Fatal(err)
		}
	}
	e := m.estado()
	if e.Actualizacion == nil || e.OtraVersion == nil || !slices.Equal(e.Actualizacion.Aprueban, []string{versiones.Puestos}) || !slices.Equal(e.OtraVersion.Aprueban, []string{versiones.Claves}) {
		t.Fatalf("son dos distintas: %s %s", jsonDe(e.Actualizacion), jsonDe(e.OtraVersion))
	}
	if !strings.Contains(e.Actualizacion.Detalle, "no trae ningún paquete para un ordenador como este") {
		t.Fatal(e.Actualizacion.Detalle)
	}
}

// Las fuentes de una versión las puede poner cualquiera: con ellas nadie hace que el programa visite este ordenador ni su red.
func TestActualizarNoVisitaDireccionesDeCasa(t *testing.T) {
	golpes := make(chan string, 9)
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { golpes <- r.URL.Path }))
	defer s.Close()
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.Puertas = func(context.Context) []string { return []string{s.URL} } })
	v := versiones.Ficha{Version: "0.2.0", Caduca: time.Now().Add(time.Hour).Unix()}
	err := m.a.instalarVersion(&oferta{hallada: hallada{Ficha: v, direccion: s.URL + "/version.json"}, fich: versiones.Fichero{Nombre: "red.exe", Bytes: 10, Sha256: strings.Repeat("a", 64), Fuentes: []string{s.URL + "/borrar?todo=1"}}})
	if err == nil || len(golpes) != 0 {
		t.Fatal("ha visitado este ordenador:", err, len(golpes))
	}
}

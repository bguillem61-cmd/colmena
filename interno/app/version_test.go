package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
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

func versionBuena() VersionNueva {
	return VersionNueva{V: 1, Version: "0.2.0", Caduca: 2000, Notas: "n", Ficheros: []FicheroVersion{
		{Sistema: "linux-amd64", Clase: "tgz", Nombre: "red-0.2.0-linux-x64.tar.gz", Bytes: 10, Sha256: strings.Repeat("ab", 32), Fuentes: []string{"https://ejemplo.invalid/a"}}}}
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
	malos := map[string]func(*VersionNueva){
		"caducada":              func(v *VersionNueva) { v.Caduca = 1000 },
		"sin caducidad":         func(v *VersionNueva) { v.Caduca = 0 },
		"versión más vieja":     func(v *VersionNueva) { v.Version = "0.0.9" },
		"versión rara":          func(v *VersionNueva) { v.Version = "la última" },
		"otro formato":          func(v *VersionNueva) { v.V = 2 },
		"nombre con carpeta":    func(v *VersionNueva) { v.Ficheros[0].Nombre = "../../bin/sh" },
		"nombre con barra":      func(v *VersionNueva) { v.Ficheros[0].Nombre = `a\b` },
		"nombre oculto":         func(v *VersionNueva) { v.Ficheros[0].Nombre = ".bashrc" },
		"sha corto":             func(v *VersionNueva) { v.Ficheros[0].Sha256 = "ab" },
		"sin tamaño":            func(v *VersionNueva) { v.Ficheros[0].Bytes = 0 },
		"enorme":                func(v *VersionNueva) { v.Ficheros[0].Bytes = 1 << 40 },
		"sin fuentes":           func(v *VersionNueva) { v.Ficheros[0].Fuentes = nil },
		"http sin cifrar":       func(v *VersionNueva) { v.Ficheros[0].Fuentes = []string{"http://ejemplo.invalid/a"} },
		"fichero de este disco": func(v *VersionNueva) { v.Ficheros[0].Fuentes = []string{"file:///etc/passwd"} },
		"mínima rara":           func(v *VersionNueva) { v.Minima = "x" },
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

func TestCompararVersiones(t *testing.T) {
	orden := []string{"0.0.9", "0.1.0-prueba", "0.1.0-rc.1", "0.1.0", "0.1.1", "0.2.0", "0.10.0", "1.0.0", "v1.2.3"}
	for i, a := range orden {
		for j, b := range orden {
			c, err := CompararVersiones(a, b)
			if q := map[bool]int{true: 1, false: -1}[i > j]; err != nil || i == j && c != 0 || i != j && c != q {
				t.Errorf("%s y %s: %d %v", a, b, c, err)
			}
		}
	}
	for _, m := range []string{"", "1", "1.2", "1.2.3.4", "1.2.x", "-1.0.0", "1.2.3-", "999999.0.0"} {
		if _, err := CompararVersiones(m, "1.0.0"); err == nil {
			t.Errorf("%q aceptada", m)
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
	nueva.Ficheros[0].Sistema = sistemaPaquete()
	nueva.Ficheros[0].Fuentes = []string{s0.URL}
	vieja := nueva
	vieja.Version, vieja.Minima = "0.2.0", ""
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
		m.a.avisos = avisosVersion{f.claves(), strings.Join(l, ","), 3 * time.Second}
		m.a.mu.Unlock()
	}
	avisos("/nada", "/falsa", "/vieja", "/buena")
	if err := m.a.mirarVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := m.estado()
	if e.Actualizacion == nil || e.Actualizacion.Version != "0.3.0" || e.Actualizacion.Estado != "disponible" || e.Actualizacion.Bytes != 10 {
		t.Fatalf("%s", jsonDe(e.Actualizacion))
	}
	if puedeInstalar("tgz") && !strings.Contains(strings.Join(e.Funciones, ","), "actualizar") {
		t.Fatal("no anuncia que sabe actualizar")
	}
	// Con una versión por debajo de la mínima no se trabaja, y se dice.
	m.manda("/local/empezar", `{"acepta":"1"}`)
	m.hasta("versión vieja", faseEs("error", "version"))
	time.Sleep(2500 * time.Millisecond)
	n := m.ia.m.fichas.Load()
	time.Sleep(300 * time.Millisecond)
	if g := m.ia.m.fichas.Load(); g != n {
		t.Fatalf("dice que la versión no vale y sigue gastando: %d fichas", g-n)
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
	h := sha256.Sum256([]byte("un paquete"))
	v := VersionNueva{Version: "0.2.0", Caduca: time.Now().Add(time.Hour).Unix()}
	m.a.estVer = &EstadoVersion{Version: v.Version}
	err := m.a.instalarVersion(v, FicheroVersion{Nombre: "red.exe", Bytes: 10, Sha256: hex.EncodeToString(h[:]), Fuentes: []string{s.URL}})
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

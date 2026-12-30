package sillas

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// cadenaFalsa es una lista de cambios que la prueba mueve a mano.
type cadenaFalsa struct {
	mu    sync.Mutex
	hora  int64
	l     []cadena.CambioSilla
	fallo error
	veces int
}

func (c *cadenaFalsa) Ahora(context.Context) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hora, c.fallo
}
func (c *cadenaFalsa) Cambios(context.Context) ([]cadena.CambioSilla, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.veces++
	return append([]cadena.CambioSilla(nil), c.l...), c.fallo
}
func (c *cadenaFalsa) sentar(i int, k *ecdsa.PrivateKey, t int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hora = max(c.hora, t)
	c.l = append(c.l, cadena.CambioSilla{Silla: i, Desde: t, Quien: redfalsa.Dir(k)})
}
func (c *cadenaFalsa) fallar(err error) { c.mu.Lock(); c.fallo = err; c.mu.Unlock() }

const t0 = int64(1_800_000_000)

type mundo struct {
	t     *testing.T
	r     *redfalsa.Red
	c     *cadenaFalsa
	ahora time.Time
}

func nuevoMundo(t *testing.T, perfilNombre string) *mundo {
	m := &mundo{t: t, r: redfalsa.Nueva(redfalsa.Opciones{Semilla: "sillas-vivas"}), c: &cadenaFalsa{hora: t0}, ahora: time.Unix(t0, 0)}
	m.r.Red.Perfil.Nombre = perfilNombre
	for i, k := range m.r.Puestos {
		m.r.Red.Puestos[i].URL = "https://empresa.example.org/a" + string(rune('1'+i))
		m.c.l = append(m.c.l, cadena.CambioSilla{Silla: i, Desde: t0 - 1000, Quien: redfalsa.Dir(k)})
	}
	return m
}

func (m *mundo) seguidor(f func(*Config)) *Seguidor {
	m.t.Helper()
	c := Config{Red: m.r.Red, Cadena: m.c, Cada: time.Nanosecond, Ahora: func() time.Time { return m.ahora }}
	if f != nil {
		f(&c)
	}
	s, err := Nuevo(c)
	if err != nil {
		m.t.Fatal(err)
	}
	return s
}

func (m *mundo) anuncio(k *ecdsa.PrivateKey, i int, url string, ms int64) tipos.Sobre {
	return redfalsa.Cerrar(k, tipos.TSilla, tipos.Silla{V: 1, Red: m.r.Red.Contratos.Liquidador, Silla: i, URL: url, Ms: ms})
}

func codigo(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Codigo
	}
	if err != nil {
		return "otro: " + err.Error()
	}
	return ""
}

func TestAnunciosFalsosYRepetidos(t *testing.T) {
	m := nuevoMundo(t, "ensayo-publico")
	ctx := context.Background()
	nuevo, ajeno := redfalsa.Clave("nuevo"), redfalsa.Clave("ajeno")
	s := m.seguidor(nil)
	if err := s.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	if u := s.URL(4); u != m.r.Red.Puestos[4].URL {
		t.Fatalf("sin anuncio, la de red.json: %q", u)
	}
	m.c.sentar(4, nuevo, t0+10)
	m.ahora = time.Unix(t0+20, 0)
	if err := s.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	if u := s.URL(4); u != "" {
		t.Fatalf("la dirección de red.json era del dueño anterior: %q", u)
	}
	ms := (t0 + 15) * 1000
	bueno := m.anuncio(nuevo, 4, "https://fuera.example.org/a5", ms)
	otraRed := redfalsa.Cerrar(nuevo, tipos.TSilla, tipos.Silla{V: 1, Red: "0x" + strings.Repeat("1", 40), Silla: 4, URL: "https://fuera.example.org/a5", Ms: ms})
	raro, _ := sobre.CerrarBytes(nuevo, tipos.TSilla, []byte(`{"v":1,"red":"`+m.r.Red.Contratos.Liquidador+`","silla":4, "url":"https://fuera.example.org/a5","ms":1800000015000}`))
	tocado := bueno
	tocado.C = sobre.B64.EncodeToString([]byte(strings.Replace(string(cuerpo(t, bueno)), "fuera", "malos", 1)))
	for _, c := range []struct {
		nombre string
		s      tipos.Sobre
		codigo string
	}{
		{"lo firma quien no ocupa nada", m.anuncio(ajeno, 4, "https://malos.example.org/a5", ms), "titular"},
		{"lo firma el dueño anterior", m.anuncio(m.r.Puestos[4], 4, "https://empresa.example.org/a5", ms), "titular"},
		{"de una silla ajena", m.anuncio(nuevo, 3, "https://fuera.example.org/a4", ms), "titular"},
		{"de otra red", otraRed, "otra_red"},
		{"silla que no existe", m.anuncio(nuevo, 9, "https://fuera.example.org/a10", ms), "silla"},
		{"con espacios de relleno", raro, "forma"},
		{"cambiado después de firmar", tocado, "titular"},
		{"de antes de sentarse", m.anuncio(nuevo, 4, "https://fuera.example.org/a5", (t0+9)*1000), "viejo"},
		{"con una hora futura", m.anuncio(nuevo, 4, "https://fuera.example.org/a5", (t0+20+500)*1000), "hora"},
		{"otro tipo de mensaje", redfalsa.Cerrar(nuevo, tipos.TAcuse, tipos.Acuse{V: 1}), "mensaje"},
		{"bueno", bueno, ""},
		{"repetido", bueno, ""},
		{"más viejo que el que hay", m.anuncio(nuevo, 4, "https://otro.example.org/a5", ms-1), "viejo"},
		{"otro distinto a la misma hora", m.anuncio(nuevo, 4, "https://otro.example.org/a5", ms), "viejo"},
	} {
		if _, err := s.Poner(ctx, c.s); codigo(err) != c.codigo {
			t.Errorf("%s: %q, se esperaba %q", c.nombre, codigo(err), c.codigo)
		}
	}
	if u := s.URL(4); u != "https://fuera.example.org/a5" {
		t.Fatal(u)
	}
	if v := s.Lista().Sillas; len(v) != 9 || v[4].Sobre == nil || *v[4].Sobre != bueno || v[4].Desde != t0+10 || v[3].Sobre != nil || v[3].URL != m.r.Red.Puestos[3].URL {
		t.Fatalf("%+v", v)
	}
	// Pierde la silla y la recupera: su anuncio viejo no vuelve a valer.
	m.c.sentar(4, ajeno, t0+30)
	s.Refrescar(ctx)
	if s.URL(4) != "" || s.Lista().Sillas[4].Sobre != nil {
		t.Fatal("al cambiar de dueño se olvida el anuncio")
	}
	m.c.sentar(4, nuevo, t0+40)
	m.ahora = time.Unix(t0+50, 0)
	s.Refrescar(ctx)
	if _, err := s.Poner(ctx, bueno); codigo(err) != "viejo" || s.URL(4) != "" {
		t.Fatal("un anuncio de la vez anterior no puede repetirse", codigo(err))
	}
}

func cuerpo(t *testing.T, s tipos.Sobre) []byte {
	b, err := sobre.B64.DecodeString(s.C)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Quien ocupa un puesto no puede hacer que los demás visiten direcciones internas.
func TestAnuncioDeDireccionInterna(t *testing.T) {
	m := nuevoMundo(t, "ensayo-publico")
	s := m.seguidor(nil)
	k := m.r.Puestos[2]
	for _, u := range []string{"https://127.0.0.1/a3", "http://empresa.example.org/a3", "https://localhost/a3", "https://169.254.169.254/latest", "https://10.0.0.5:8443/a3", "https://[::1]/a3",
		"https://metadata.google.internal/a3", "https://yo:clave@example.org/a3", "https://2130706433/a3", "https://example.org/a3/", "https://example.org/a3?x=1", "https://example.org/a3#x", "file:///etc/passwd",
		"", "javascript:alert(1)", "https://example.org/" + strings.Repeat("a", 300)} {
		if _, err := s.Poner(context.Background(), m.anuncio(k, 2, u, t0*1000)); codigo(err) != "url" {
			t.Errorf("%q: %q", u, codigo(err))
		}
	}
	// Un nombre de internet que por detrás apunta a dentro se para al conectar.
	if _, err := s.http.Get("https://127.0.0.1/"); !errors.Is(err, enlace.ErrInterna) {
		t.Fatal(err)
	}
	if _, _, err := s.Anunciar(context.Background(), k, 2, "https://192.168.1.4/a3"); err == nil {
		t.Fatal("tampoco se anuncia a sí mismo una dirección interna")
	}
}

// Una puerta que esconde los anuncios o los inventa no cambia nada: hay otras, y cada anuncio va firmado.
func TestPuertaQueMiente(t *testing.T) {
	m := nuevoMundo(t, "local")
	nuevo, ajeno := redfalsa.Clave("nuevo"), redfalsa.Clave("ajeno")
	m.c.sentar(6, nuevo, t0+10)
	m.ahora = time.Unix(t0+20, 0)
	honrada := m.seguidor(nil)
	honrada.Refrescar(context.Background())
	bueno := m.anuncio(nuevo, 6, "http://127.0.0.1:1/a7", (t0+15)*1000)
	if _, err := honrada.Poner(context.Background(), bueno); err != nil {
		t.Fatal(err)
	}
	servir := func(f func() Respuesta) string {
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/sillas" {
				w.WriteHeader(404)
				return
			}
			if r.Method == http.MethodPost {
				var c cuerpoSobre
				json.NewDecoder(r.Body).Decode(&c)
				if _, err := honrada.Poner(r.Context(), c.Sobre); err != nil {
					w.WriteHeader(409)
				}
				return
			}
			json.NewEncoder(w).Encode(f())
		}))
		t.Cleanup(h.Close)
		return h.URL
	}
	esconde := servir(func() Respuesta { r := honrada.Lista(); r.Sillas[6].Sobre, r.Sillas[6].URL = nil, ""; return r })
	inventa := servir(func() Respuesta {
		r := honrada.Lista()
		x := m.anuncio(ajeno, 6, "http://127.0.0.1:2/a7", (t0+16)*1000)
		r.Sillas[6] = Vista{Silla: 6, Quien: sobre.Dir(redfalsa.Dir(ajeno)), URL: "http://127.0.0.1:2/a7", Sobre: &x}
		r.Sillas[2].Quien, r.Sillas[2].URL = r.Sillas[6].Quien, "http://127.0.0.1:2/a3" // sin firma
		return r
	})
	de := func(l ...string) *Seguidor {
		s := m.seguidor(func(c *Config) { c.Red.Puertas = l })
		s.Vuelta(context.Background())
		return s
	}
	for i := range m.r.Red.Puestos {
		m.r.Red.Puestos[i].URL = "http://127.0.0.1:9/a1" // nadie contesta ahí
	}
	if u := de(esconde).URL(6); u != "" {
		t.Fatalf("quien solo conoce a la que esconde no sabe dónde está, y nada más: %q", u)
	}
	for _, l := range [][]string{{inventa}, {esconde, inventa}} {
		s := de(l...)
		if u := s.URL(6); u != "" {
			t.Fatalf("un anuncio inventado no se cree: %q", u)
		}
		if s.URL(2) != "http://127.0.0.1:9/a1" || s.Lista().Sillas[2].Quien != m.r.Red.Puestos[2].Dir {
			t.Fatal("lo que no va firmado no se mira")
		}
	}
	buena := servir(honrada.Lista)
	if u := de(esconde, inventa, buena).URL(6); u != "http://127.0.0.1:1/a7" {
		t.Fatalf("con una sola puerta honrada basta: %q", u)
	}
	// Y sabe cuáles contestan ahora y cuáles ya no.
	s1 := de("http://127.0.0.1:9", buena)
	if l := s1.Contestan(); len(l) != 1 || l[0] != buena {
		t.Fatal(l)
	}
	m.ahora = m.ahora.Add(time.Hour)
	if l := s1.Contestan(); len(l) != 0 {
		t.Fatal("hace una hora que no contesta:", l)
	}
	m.ahora = m.ahora.Add(-time.Hour)
	// Y el titular lo reparte él mismo: no hace falta que nadie se lo pida.
	s := m.seguidor(func(c *Config) { c.Red.Puertas = []string{buena} })
	s.Refrescar(context.Background())
	m.ahora = time.Unix(t0+60, 0)
	if ms, n, err := s.Anunciar(context.Background(), nuevo, 6, "http://127.0.0.1:3/a7"); err != nil || n < 1 || ms < (t0+60)*1000 {
		t.Fatal(ms, n, err)
	}
	if honrada.URL(6) != "http://127.0.0.1:3/a7" {
		t.Fatal("no ha llegado")
	}
}

// La cadena no contesta justo cuando cambia una silla: se sigue con lo último que se sabía, se dice, y al
// volver se pone al día. Lo sabido queda en el disco.
func TestSinCadenaMientrasCambia(t *testing.T) {
	m := nuevoMundo(t, "ensayo-publico")
	ctx := context.Background()
	ruta := filepath.Join(t.TempDir(), "x", "sillas.json")
	a, b := redfalsa.Clave("a"), redfalsa.Clave("b")
	s := m.seguidor(func(c *Config) { c.Ruta = ruta })
	if s.Aviso() == "" {
		t.Fatal("antes de leer nada se avisa de que solo se conoce red.json")
	}
	m.c.sentar(1, a, t0+10)
	m.ahora = time.Unix(t0+20, 0)
	if err := s.Refrescar(ctx); err != nil || s.Aviso() != "" {
		t.Fatal(err, s.Aviso())
	}
	if _, err := s.Poner(ctx, m.anuncio(a, 1, "https://a.example.org/a2", (t0+12)*1000)); err != nil {
		t.Fatal(err)
	}
	m.c.fallar(errors.New("sin conexión (simulado)"))
	m.c.sentar(1, b, t0+30)
	if err := s.Refrescar(ctx); err == nil {
		t.Fatal("debía fallar")
	}
	if _, ok := s.De(redfalsa.Dir(a), t0+40); !ok || !strings.Contains(s.Aviso(), "No puedo leer la cadena") {
		t.Fatal("sin cadena se sigue con lo que se sabía, y se dice")
	}
	if err := s.AlMenos(ctx, t0+25); err == nil {
		t.Fatal("para cerrar cuentas no basta con una historia vieja")
	}
	if err := s.AlMenos(ctx, t0+5); err != nil {
		t.Fatal("para lo de antes sí basta", err)
	}
	// Otro programa, sin cadena, empieza donde lo dejó el primero.
	x := m.seguidor(func(c *Config) { c.Ruta, c.Cadena = ruta, nil })
	if x.Historia().Numero() != 10 || x.URL(1) != "https://a.example.org/a2" || x.Aviso() == "" || x.Refrescar(ctx) != ErrSinCadena {
		t.Fatalf("%d %q %q", x.Historia().Numero(), x.URL(1), x.Aviso())
	}
	// De otra red no se aprovecha nada.
	otra := m.r.Red
	otra.Contratos.Liquidador = "0x" + strings.Repeat("2", 40)
	if y := m.seguidor(func(c *Config) { c.Red, c.Ruta, c.Cadena = otra, ruta, nil }); y.Historia().Numero() != 9 {
		t.Fatal("ha leído la historia de otra red")
	}
	m.c.fallar(nil)
	var aviso *libro.Sillas
	s.AlCambiar(func(h *libro.Sillas) { aviso = h })
	if err := s.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.De(redfalsa.Dir(a), t0+40); ok || aviso == nil || aviso.Numero() != 11 || s.URL(1) != "" {
		t.Fatal("al volver la cadena se sabe quién la ocupa desde entonces")
	}
	// Un punto de acceso atrasado no hace olvidar lo que ya se sabía.
	m.c.mu.Lock()
	m.c.l = m.c.l[:10]
	m.c.mu.Unlock()
	if s.Refrescar(ctx); s.Historia().Numero() != 11 {
		t.Fatal("se ha olvidado un cambio")
	}
}

// Acuses de alguien desconocido piden mirar la cadena, pero no más de una vez por tanda.
func TestMirarSinInundar(t *testing.T) {
	m := nuevoMundo(t, "ensayo-publico")
	s := m.seguidor(func(c *Config) { c.Cada = 300 * time.Millisecond; c.SoloHistoria = true; c.Ahora = time.Now })
	ctx, fin := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer fin()
	go func() {
		for ctx.Err() == nil {
			s.De(redfalsa.Dir(redfalsa.Clave("nadie")), t0)
			time.Sleep(time.Millisecond)
		}
	}()
	s.Correr(ctx)
	if m.c.veces < 2 || m.c.veces > 20 {
		t.Fatalf("ha leído la cadena %d veces", m.c.veces)
	}
}

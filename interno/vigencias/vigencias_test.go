package vigencias

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// mundo es una red con su Registro y los ficheros que dan sus puertas, todo en la memoria.
type mundo struct {
	t         *testing.T
	red       perfil.Red
	ahora     int64
	aprobadas map[[32]byte]cadena.Aprobacion
	puertas   map[string][]byte // sha → fichero
	fuera     map[string][]byte // dirección → fichero
	man       tipos.Manifiesto  // uno que vale
}

func (m *mundo) Ahora(context.Context) (int64, error) { return m.ahora, nil }
func (m *mundo) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	return m.aprobadas[que], nil
}

func (m *mundo) traer(_ context.Context, sha, donde string) ([]byte, error) {
	b, hay := m.puertas[sha]
	if donde != "" {
		b, hay = m.fuera[donde]
	}
	if !hay {
		return nil, errors.New("no está")
	}
	return b, nil
}

func js(v any) []byte { b, _ := json.Marshal(v); return b }

func (m *mundo) poner(b []byte) string { m.puertas[sobre.ID(b)] = b; return sobre.ID(b) }

func nuevoMundo(t *testing.T) *mundo {
	m := &mundo{t: t, aprobadas: map[[32]byte]cadena.Aprobacion{}, puertas: map[string][]byte{}, fuera: map[string][]byte{}}
	m.red = perfil.Red{V: 1, Perfil: perfil.Perfiles["definitivo"]}
	k := func(x string) string { return "0x" + strings.Repeat(x, 20) }
	m.red.Contratos = perfil.Contratos{Liquidador: k("ab"), Moneda: k("a2"), Caja: k("a3"), Boveda: k("a4"), Fondo: k("a5"), Registro: k("a6"), Genesis: 1_800_000_000}
	for i := range 9 {
		m.red.Puestos = append(m.red.Puestos, perfil.Puesto{Dir: fmt.Sprintf("0x%040x", i+1)})
	}
	m.ahora = m.red.Contratos.Genesis + 1000
	m.man = tipos.Manifiesto{V: 1, Fin: []int32{1, 106}, Prohibidas: []int32{0, 2, 105}, Motor: descarga.VersionMotor,
		Plantilla: tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}}
	m.man.Modelo.Licencia, m.man.Modelo.Sha256, m.man.Modelo.Fuentes, m.man.Modelo.Archivo = "MIT", strings.Repeat("0", 64), []string{"https://ejemplo.invalid/m.gguf"}, "m.gguf"
	c, man := m.campana(m.man, "la primera", nil)
	m.red.Campana, m.red.Manifiesto = c, man
	return m
}

// campana publica en las puertas un manifiesto, un banco y una campaña con ellos.
func (m *mundo) campana(man tipos.Manifiesto, nombre string, cambia func(*tipos.Campana)) (camp, manifiesto string) {
	manifiesto = m.poner(js(man))
	c := tipos.Campana{V: 1, Nombre: nombre, Tipo: "intentos", N: 2, Intentos: 4, MaxFichas: 512, Manifiesto: manifiesto,
		Banco: m.poner([]byte(`{"id":"a","enunciado":"1+1 ` + nombre + `"}` + "\n" + `{"id":"b","enunciado":"2+2"}` + "\n"))}
	if cambia != nil {
		cambia(&c)
	}
	return m.poner(js(c)), manifiesto
}

func (m *mundo) vigencia(n int, desde uint64) Vigencia {
	c, man := m.campana(m.man, fmt.Sprint("campaña de la ", n), nil)
	return Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: n, Desde: desde, Trabajos: []Trabajo{{Intentos, c, man, 1000, ""}}}
}

// aprobar apunta unos bytes en el Registro a la hora de ahora, valgan o no.
func (m *mundo) aprobar(n int, b []byte) {
	sha, _ := hex.DecodeString(m.poner(b))
	m.aprobadas[Clave(n)] = cadena.Aprobacion{SHA256: [32]byte(sha), Cuando: m.ahora, URI: fmt.Sprint("https://ejemplo.invalid/", n)}
}

func (m *mundo) cargar() Lista {
	m.t.Helper()
	l, err := Cargar(context.Background(), m.red, m, m.traer)
	if err != nil {
		m.t.Fatal(err)
	}
	return l
}

// en da el primer turno que empieza tantos DIA después de ahora.
func (m *mundo) en(dias int64) uint64 { return m.cargar().TurnoDesde(m.ahora + dias*m.red.Perfil.Dia) }

func TestLeerSoloAdmiteUnaForma(t *testing.T) {
	m := nuevoMundo(t)
	v := m.vigencia(3, 77)
	b := v.Fichero()
	if x, err := Leer(b); err != nil || string(x.Fichero()) != string(b) || x.N != 3 || x.Desde != 77 || x.Trabajos[0] != v.Trabajos[0] {
		t.Fatal(x, err)
	}
	if s := string(b); !strings.HasPrefix(s, `{"v":1,"red":"0xabab`) || !strings.Contains(s, `,"n":3,"desde":77,"trabajos":[{"tipo":"intentos","campana":"`) || !strings.HasSuffix(s, `","factor_mil":1000}]}`) {
		t.Fatal(s)
	}
	texto := func(a, b string) func(string) string {
		return func(s string) string { return strings.Replace(s, a, b, 1) }
	}
	for nombre, f := range map[string]func(string) string{
		"con un espacio":            texto(`,"n"`, `, "n"`),
		"con un salto al final":     func(s string) string { return s + "\n" },
		"con un campo de más":       texto(`{"v":1`, `{"v":1,"nota":"x"`),
		"con un campo repetido":     texto(`"n":3`, `"n":4,"n":3`),
		"en otro orden":             texto(`"n":3,"desde":77`, `"desde":77,"n":3`),
		"con decimales":             texto(`"factor_mil":1000`, `"factor_mil":1000.0`),
		"de otra versión":           texto(`"v":1`, `"v":2`),
		"la red en mayúsculas":      texto("0xabab", "0xABAB"),
		"la 0, que es la de la red": texto(`"n":3`, `"n":0`),
		"desde el turno 0":          texto(`"desde":77`, `"desde":0`),
		"en un turno imposible":     texto(`"desde":77`, fmt.Sprintf(`"desde":%d`, uint64(1)<<41)),
		"sin factor":                texto(`"factor_mil":1000`, `"factor_mil":0`),
		"con un factor enorme":      texto(`"factor_mil":1000`, `"factor_mil":1000001`),
		"con un tipo raro":          texto(`"intentos"`, `"<b>"`),
		"sin campaña":               texto(v.Trabajos[0].Campana, ""),
		"con otra cosa detrás":      func(s string) string { return s + "{}" },
		"sin trabajos":              func(s string) string { return s[:strings.Index(s, "[")] + "[]}" },
		"con trabajos nulos":        func(s string) string { return s[:strings.Index(s, "[")] + "null}" },
		"vacía":                     func(string) string { return "" },
		"con un trabajo repetido": func(string) string {
			v := v
			v.Trabajos = append(v.Trabajos, v.Trabajos[0])
			return string(v.Fichero())
		},
		"con demasiados trabajos": func(string) string {
			v := v
			v.Trabajos = nil
			for i := range maxTrabajos + 1 {
				v.Trabajos = append(v.Trabajos, Trabajo{Intentos, fmt.Sprintf("%064x", i), strings.Repeat("0", 64), 1, ""})
			}
			return string(v.Fichero())
		},
	} {
		s := f(string(b))
		if s == string(b) {
			t.Fatal("la prueba no cambia nada:", nombre)
		}
		if x, err := Leer([]byte(s)); err == nil {
			t.Errorf("%s: se ha admitido %+v", nombre, x)
		}
	}
	// Un tipo que este programa no conoce se lee: lo sabrán hacer otros.
	v.Trabajos = append(v.Trabajos, Trabajo{"aprender", strings.Repeat("c", 64), strings.Repeat("d", 64), 250, ""})
	if x, err := Leer(v.Fichero()); err != nil || len(x.Trabajos) != 2 {
		t.Fatal(x, err)
	}
}

func TestLaDe(t *testing.T) {
	m := nuevoMundo(t)
	dia := m.red.Perfil.Dia
	debe := func(l Lista, turno uint64, n int) {
		t.Helper()
		if v, _ := l.LaDe(turno); v.N != n {
			t.Errorf("turno %d: vale la %d y debía ser la %d", turno, v.N, n)
		}
	}
	l := m.cargar()
	if v, _ := l.LaDe(5); v.N != 0 || v.Trabajos[0].Campana != m.red.Campana || v.Trabajos[0].Manifiesto != m.red.Manifiesto || v.Trabajos[0].FactorMil != 1000 || l.Siguiente() != 1 {
		t.Fatalf("sin nada aprobado vale lo de red.json: %+v", v)
	}
	uno := m.en(3)
	m.aprobar(1, m.vigencia(1, uno).Fichero())
	m.ahora += dia
	dos := m.en(10)
	m.aprobar(2, m.vigencia(2, dos).Fichero())
	l = m.cargar()
	for turno, n := range map[uint64]int{0: 0, uno - 1: 0, uno: 1, uno + 1: 1, dos - 1: 1, dos: 2, dos + 1e6: 2} {
		debe(l, turno, n)
	}
	if l.Siguiente() != 3 || len(l.Valen()) != 3 {
		t.Fatalf("%+v", l)
	}

	// Lo que se aprueba y no vale se salta, y no cierra el paso a la siguiente.
	antes := dos
	n := 3
	for nombre, x := range map[string]func(n int) []byte{
		"llega tarde":                   func(n int) []byte { return m.vigencia(n, m.en(1)-1).Fichero() },
		"no empieza después de la otra": func(n int) []byte { return m.vigencia(n, antes).Fichero() },
		"es de otro número":             func(n int) []byte { return m.vigencia(n+1, m.en(40)).Fichero() },
		"es de otra red": func(n int) []byte {
			v := m.vigencia(n, m.en(40))
			v.Red = "0x" + strings.Repeat("cd", 20)
			return v.Fichero()
		},
		"no es una vigencia": func(int) []byte { return []byte("hola") },
	} {
		m.aprobar(n, x(n))
		n++
		if l := m.cargar(); len(l.Valen()) != 3 || l.Siguiente() != n {
			t.Errorf("%s: valen %d y la siguiente es la %d", nombre, len(l.Valen()), l.Siguiente())
		}
	}
	justa := m.en(20)
	m.aprobar(n, m.vigencia(n, justa).Fichero())
	if v, _ := m.cargar().LaDe(justa); v.N != n {
		t.Fatal("una buena después de varias malas sí vale", v.N)
	}
	// La antelación, al segundo.
	n++
	m.aprobar(n, m.vigencia(n, justa+50).Fichero())
	k := m.aprobadas[Clave(n)]
	k.Cuando = l.Inicio(justa+50) - dia
	m.aprobadas[Clave(n)] = k
	debe(m.cargar(), justa+50, n)
	k.Cuando++
	m.aprobadas[Clave(n)] = k
	debe(m.cargar(), justa+50, n-1)
	// Un hueco: hasta que no se apruebe la que falta, las de detrás no cuentan.
	m.aprobar(n+2, m.vigencia(n+2, justa+500).Fichero())
	if l := m.cargar(); l.Siguiente() != n+1 {
		t.Fatal(l.Siguiente())
	}
}

// Si no se consigue el fichero de una aprobada no hay lista: otro programa sí podría tenerlo y saldrían cuentas distintas.
func TestSinElFicheroNoHayLista(t *testing.T) {
	m := nuevoMundo(t)
	v := m.vigencia(1, m.en(3))
	m.aprobar(1, v.Fichero())
	sha := sobre.ID(v.Fichero())
	m.puertas[sha] = []byte("otra cosa")
	if _, err := Cargar(t.Context(), m.red, m, m.traer); err == nil {
		t.Fatal("ha admitido un fichero que no es")
	}
	delete(m.puertas, sha)
	if _, err := Cargar(t.Context(), m.red, m, m.traer); err == nil || !strings.Contains(err.Error(), "la vigencia 1 está aprobada") {
		t.Fatal(err)
	}
	m.fuera["https://ejemplo.invalid/1"] = v.Fichero() // la dirección escrita en la cadena
	if v, _ := m.cargar().LaDe(v.Desde); v.N != 1 {
		t.Fatal(v)
	}
}

// Lo que se responde como seguro no cambia nunca, se apruebe después lo que se apruebe.
func TestLoSeguroNoCambia(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seguras := 0
	for range 60 {
		m := nuevoMundo(t)
		m.red.Perfil = perfil.Perfiles["ensayo-publico"]
		type dicho struct {
			turno uint64
			n     int
		}
		var dichos []dicho
		for n := 1; n <= 6; n++ {
			l := m.cargar()
			for range 40 {
				turno := l.TurnoDesde(m.ahora + r.Int64N(6*m.red.Perfil.Dia) - 2*m.red.Perfil.Dia)
				if v, segura := l.LaDe(turno); segura {
					dichos = append(dichos, dicho{turno, v.N})
				}
			}
			for _, d := range dichos {
				if v, segura := l.LaDe(d.turno); v.N != d.n || !segura {
					t.Fatalf("del turno %d se dijo que seguro la %d y ahora es la %d (%v)", d.turno, d.n, v.N, segura)
				}
			}
			m.aprobar(n, m.vigencia(n, m.en(r.Int64N(5))+uint64(r.IntN(20))).Fichero()) // unas a tiempo y otras tarde
			m.ahora += r.Int64N(2 * m.red.Perfil.Dia)
		}
		seguras += len(dichos)
	}
	if seguras < 1000 {
		t.Fatal("la prueba apenas ha mirado nada:", seguras)
	}
	m := nuevoMundo(t)
	if _, segura := m.cargar().LaDe(m.en(2)); segura {
		t.Fatal("lo de dentro de dos DIA todavía puede cambiar")
	}
}

// En la moneda definitiva la IA puede cambiar: sumarle lo que aprende la red, quitárselo y pasar a otra. Y apagándolo, nada.
func TestEnLaDefinitivaPuedeCambiarLaIA(t *testing.T) {
	m := nuevoMundo(t)
	if m.red.Perfil.Nombre != "definitivo" {
		t.Fatal(m.red.Perfil.Nombre)
	}
	revisa := func(que string, man tipos.Manifiesto, dice string) {
		t.Helper()
		v := m.vigencia(1, m.en(30))
		v.Trabajos[0].Campana, v.Trabajos[0].Manifiesto = m.campana(man, que, nil)
		if _, err := m.cargar().Revisar(t.Context(), v, m.ahora, m.traer); dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Errorf("%s: %v", que, err)
		}
	}
	aprende, otro := m.man, m.man
	aprende.Parche = &tipos.Parche{Tipo: "lora", Archivo: "red-1.gguf", Bytes: 1, Sha256: strings.Repeat("3", 64), Escala: "1.0", Fuentes: []string{"https://ejemplo.invalid/p"}}
	otro.Modelo.Archivo, otro.Modelo.Sha256 = "otro.gguf", strings.Repeat("1", 64)
	revisa("con lo aprendido", aprende, "")
	revisa("otro modelo", otro, "")
	EnUso = false
	defer func() { EnUso = true }()
	revisa("apagado", aprende, "todavía no aprueban ningún cambio")
	revisa("otro modelo, apagado", otro, "todavía no aprueban ningún cambio")
	EnUso = true
	v := m.vigencia(1, m.en(9)) // y volver atrás: de tener algo aprendido, a no tener nada
	v.Trabajos[0].Campana, v.Trabajos[0].Manifiesto = m.campana(aprende, "la 1", nil)
	m.aprobar(1, v.Fichero())
	l := m.cargar()
	if _, err := l.Revisar(t.Context(), m.vigencia(2, l.TurnoDesde(m.ahora+30*m.red.Perfil.Dia)), m.ahora, m.traer); err != nil {
		t.Error("no deja quitar lo aprendido: ", err)
	}
}

func TestRevisarAntesDeFirmar(t *testing.T) {
	m := nuevoMundo(t)
	m.red.Perfil.Nombre = "ensayo-cerrado" // con su mismo reloj
	dia := m.red.Perfil.Dia
	m.aprobar(1, m.vigencia(1, m.en(3)).Fichero())
	m.ahora += 4 * dia
	l := m.cargar()
	caduca := m.ahora + 2*dia
	bueno := l.PrimerTurno(caduca)
	if a := l.Inicio(bueno); a < caduca+9*dia || l.Inicio(bueno-1) >= caduca+9*dia {
		t.Fatal("el primer turno posible empieza 7 DIA de aviso, uno de margen y otro de antelación después")
	}
	x, err := l.Revisar(t.Context(), m.vigencia(2, bueno), caduca, m.traer)
	if err != nil || len(x) != 1 || x[0].Campana.Nombre != "campaña de la 2" || x[0].Manifiesto.Modelo.Licencia != "MIT" {
		t.Fatal(x, err)
	}
	modelo := func(f func(*tipos.Manifiesto)) func(*Vigencia) {
		return func(v *Vigencia) {
			b := js(m.man)
			var man tipos.Manifiesto
			json.Unmarshal(b, &man) // una copia entera
			f(&man)
			v.Trabajos[0].Campana, v.Trabajos[0].Manifiesto = m.campana(man, "otra", nil)
		}
	}
	campana := func(f func(*tipos.Campana)) func(*Vigencia) {
		return func(v *Vigencia) { v.Trabajos[0].Campana, v.Trabajos[0].Manifiesto = m.campana(m.man, "rota", f) }
	}
	for nombre, c := range map[string]struct {
		dice   string
		cambia func(*Vigencia)
	}{
		"otra red":                {"otra red", func(v *Vigencia) { v.Red = "0x" + strings.Repeat("cd", 20) }},
		"ya aprobada":             {"ya está aprobada: la siguiente es la 2", func(v *Vigencia) { v.N = 1 }},
		"falta la anterior":       {"antes de la vigencia 3 hay que aprobar la 2", func(v *Vigencia) { v.N = 3 }},
		"pronto":                  {"demasiado pronto", func(v *Vigencia) { v.Desde = bueno - 1 }},
		"antes que la otra":       {"después de la anterior", func(v *Vigencia) { v.Desde = l.Ultima().Desde }},
		"tarde":                   {"demasiado tarde", func(v *Vigencia) { v.Desde = l.TurnoDesde(caduca+maxEspera*dia) + 1 }},
		"tipo desconocido":        {"no conoce el trabajo «aprender»", func(v *Vigencia) { v.Trabajos[0].Tipo = "aprender" }},
		"licencia cerrada":        {"solo se admiten", modelo(func(m *tipos.Manifiesto) { m.Modelo.Licencia = "Gemma" })},
		"licencia parecida":       {"solo se admiten", modelo(func(m *tipos.Manifiesto) { m.Modelo.Licencia = "MIT (no comercial)" })},
		"sin fuentes":             {"de dónde bajar", modelo(func(m *tipos.Manifiesto) { m.Modelo.Fuentes = nil })},
		"parche sin fuentes":      {"de dónde bajar", modelo(func(m *tipos.Manifiesto) { m.Parche = &tipos.Parche{Sha256: m.Modelo.Sha256} })},
		"otro motor":              {"hay que actualizarlo", modelo(func(m *tipos.Manifiesto) { m.Motor = "b99999" })},
		"motor de mentira":        {"hay que actualizarlo", modelo(func(m *tipos.Manifiesto) { m.Motor = "falso" })},
		"plantilla rara":          {"plantilla", modelo(func(m *tipos.Manifiesto) { m.Plantilla.Asistente = "bot\n" })},
		"plantilla sin cierre":    {"plantilla", modelo(func(m *tipos.Manifiesto) { m.Plantilla.CierraTurno = nil })},
		"turno que no termina":    {"plantilla", modelo(func(m *tipos.Manifiesto) { m.Fin = []int32{1} })},
		"turno que se abre solo":  {"plantilla", modelo(func(m *tipos.Manifiesto) { m.Prohibidas = []int32{0} })},
		"campaña de otro modelo":  {"otro modelo", campana(func(c *tipos.Campana) { c.Manifiesto = strings.Repeat("9", 64) })},
		"campaña de examen":       {"otro tipo", campana(func(c *tipos.Campana) { c.Tipo = "examen" })},
		"campaña que no cuadra":   {"3 ejercicios", campana(func(c *tipos.Campana) { c.N = 3 })},
		"campaña sin banco":       {"no se entiende", campana(func(c *tipos.Campana) { c.Banco = "" })},
		"banco que nadie tiene":   {"no consigo el fichero", campana(func(c *tipos.Campana) { c.Banco = strings.Repeat("8", 64) })},
		"campaña que nadie tiene": {"no consigo el fichero", func(v *Vigencia) { v.Trabajos[0].Campana = strings.Repeat("7", 64) }},
		"manifiesto que cambian":  {"su sha256 es otro", func(v *Vigencia) { m.puertas[v.Trabajos[0].Manifiesto] = []byte("{}") }},
		"mismo nombre que ahora":  {"se llama igual que el de ahora, «m.gguf»", modelo(func(m *tipos.Manifiesto) { m.Modelo.Archivo, m.Modelo.Sha256 = "m.gguf", strings.Repeat("1", 64) })},
		"dos modelos a la vez": {"tienen que usar el mismo modelo", func(v *Vigencia) {
			otro := m.man
			otro.Modelo.Sha256 = strings.Repeat("2", 64)
			c, man := m.campana(otro, "a la vez", nil)
			v.Trabajos = append(v.Trabajos, Trabajo{Intentos, c, man, 1000, ""})
		}},
	} {
		v := m.vigencia(2, bueno)
		c.cambia(&v)
		if _, err := l.Revisar(t.Context(), v, caduca, m.traer); err == nil || !strings.Contains(err.Error(), c.dice) {
			t.Errorf("%s: %v", nombre, err)
		}
		m.vigencia(2, bueno) // deja otra vez los ficheros buenos
	}
	// Los modelos de verdad que ya conoce el programa valen todos.
	for _, n := range []string{"qwen3.5-4b", "gemma-4-e2b", "prueba-qwen3-0.6b"} {
		b, err := os.ReadFile("../../spec/manifiestos/" + n + ".json")
		var man tipos.Manifiesto
		if err == nil {
			err = json.Unmarshal(b, &man)
		}
		if err == nil {
			err = revisarModelo(m.red.Perfil, man)
		}
		if err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	m.red.Perfil.Nombre = "local"
	if err := revisarModelo(m.red.Perfil, func() tipos.Manifiesto { x := m.man; x.Motor = "falso"; return x }()); err != nil {
		t.Fatal("en la red de pruebas local se admite el de mentira:", err)
	}
}

// Una puerta que miente o que no lo tiene no estorba: vale la siguiente. Y una dirección concreta se mira solo en esa.
func TestTraerDePuertas(t *testing.T) {
	bueno := []byte(`{"x":1}`)
	sirve := func(f func(ruta string) []byte) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if b := f(r.URL.Path); b != nil {
				w.Write(b)
			} else {
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	ruta := "/v1/ficheros/" + sobre.ID(bueno)
	vacia := sirve(func(string) []byte { return nil })
	miente := sirve(func(string) []byte { return []byte("mentira") })
	buena := sirve(func(r string) []byte {
		if r == ruta {
			return bueno
		}
		return nil
	})
	traer := func(l ...string) Traer { return DePuertas(enlace.NuevoHTTP(true), func() []string { return l }) }
	if b, err := traer(vacia, miente, buena+"/")(t.Context(), sobre.ID(bueno), ""); err != nil || string(b) != string(bueno) {
		t.Fatal(string(b), err)
	}
	for _, l := range [][]string{nil, {vacia}, {miente}} {
		if b, err := traer(l...)(t.Context(), sobre.ID(bueno), ""); err == nil || b != nil {
			t.Fatal(l, string(b), err)
		}
	}
	if b, err := traer(buena)(t.Context(), sobre.ID(bueno), miente+"/x"); err == nil || b != nil {
		t.Fatal("se pedía a otra dirección:", string(b))
	}
	if b, err := traer()(t.Context(), sobre.ID(bueno), buena+ruta); err != nil || string(b) != string(bueno) {
		t.Fatal(err)
	}
	// Alguien llena el Registro de puertas que cogen el teléfono y se quedan calladas: la buena, aunque sea la última, contesta enseguida.
	antes := impaciencia
	impaciencia = 5 * time.Millisecond
	defer func() { impaciencia = antes }()
	fin := make(chan struct{})
	callada := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-fin }))
	defer callada.Close()
	defer close(fin)
	var l []string
	for i := range 40 {
		l = append(l, fmt.Sprintf("%s/%d", callada.URL, i))
	}
	con := func(plazo time.Duration, aLaVez int) ([]byte, error) {
		return DePuertasCon(enlace.NuevoHTTP(true), func() []string { return append(l, buena) }, 1<<20, plazo, aLaVez)(t.Context(), sobre.ID(bueno), "")
	}
	for _, x := range []struct {
		plazo  time.Duration
		aLaVez int
	}{{time.Hour, 41}, {20 * time.Millisecond, 4}} {
		if b, err := con(x.plazo, x.aLaVez); err != nil || string(b) != string(bueno) {
			t.Fatal(x, err)
		}
	}
}

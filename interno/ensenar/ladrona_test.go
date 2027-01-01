package ensenar

import (
	"context"
	"crypto/ecdsa"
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

	"colmena/interno/premios/falsa"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// conMesa es una carrera firmada de verdad, con la mesa que la lleva.
type conMesa struct {
	*falsa.Carrera
	k       *ecdsa.PrivateKey
	pasos   int
	equipos int
	entran  []string
	lenta   bool // da su cadena de apunte en apunte, y cada uno tarda
}

func (m *conMesa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/estado":
		q := map[string]any{}
		for i := range m.equipos {
			q[fmt.Sprint(i)] = 1
		}
		for _, c := range m.entran {
			q[c] = map[string]any{"aportes": 0}
		}
		json.NewEncoder(w).Encode(map[string]any{"paso": m.pasos, "equipos": q})
	case "/cabeza":
		c := map[string]any{"carrera": m.ID, "reto": r.URL.Query().Get("reto"), "apuntes": m.pasos, "paso": m.pasos, "anuncio": firmado(m.k, "enjambre/mesa", map[string]any{"carrera": m.ID, "url": "http://" + r.Host})}
		json.NewEncoder(w).Encode(map[string]any{"firmada": firmado(m.k, "enjambre/cabeza", c)})
	case "/apuntes":
		if !m.lenta {
			m.Carrera.ServeHTTP(w, r)
			return
		}
		time.Sleep(100 * time.Millisecond)
		x, c := httptest.NewRecorder(), struct {
			Apuntes []json.RawMessage `json:"apuntes"`
		}{}
		m.Carrera.ServeHTTP(x, r)
		json.Unmarshal(x.Body.Bytes(), &c)
		json.NewEncoder(w).Encode(map[string]any{"apuntes": c.Apuntes[:min(1, len(c.Apuntes))]})
	default:
		m.Carrera.ServeHTTP(w, r)
	}
}

// conocidos es la gente conocida de una prueba: cada una enseñaba lo mismo.
func conocidos(quienes ...string) func() map[common.Address]int64 {
	l := map[string]int64{}
	for _, q := range quienes {
		l[q] = 1000
	}
	return pesan(l)
}

func pesan(quienes map[string]int64) func() map[common.Address]int64 {
	l := map[common.Address]int64{}
	for q, n := range quienes {
		l[common.HexToAddress(cuentaDe(q))] = n
	}
	return func() map[common.Address]int64 { return l }
}

// Visto en la red de prueba: mientras tres personas cargaban el modelo en la carrera de una aspirante, una desconocida abrió otra de la misma, cerró enseguida su primer paso con cinco cuentas suyas que no enseñaban
// nada, y la mesa de verdad dejó la suya para seguir esa. La semana entera se quedó sin clase.
func TestLaGenteNoSeVaConUnaDesconocida(t *testing.T) {
	ia := falsa.IA("la que aspira")
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo = strings.Repeat("7", 64), "el-modelo"
	ahora := time.Now().UnixMilli()
	abre := func(nombre, quien string, equipos int, pasos ...[]falsa.Aporte) *conMesa {
		c := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), nombre), nombre, claveDe(quien), ""), k: claveDe(quien), equipos: equipos, pasos: len(pasos)}
		for i, l := range pasos {
			c.Paso(ahora+int64(i), false, l)
		}
		return c
	}
	de := func(firma string, quienes ...string) (l []falsa.Aporte) {
		for _, q := range quienes {
			a := falsa.Aporte{Quien: claveDe(q), Fichas: 10}
			if firma != "" {
				a.Firma = func(string) string { return firma }
			}
			l = append(l, a)
		}
		return l
	}
	buena := abre("la buena", "ana", 3)
	ladrona := abre("la de la ladrona", "ladrona", 5, de("", "suya1", "suya2", "suya3", "suya4", "suya5"))
	conGente := abre("con gente de siempre", "nadie", 2, de("", "luis"), de("", "eva"))
	despues, primero := abre("la segunda de ana", "ana", 1, de("", "suya1")), abre("la primera de ana", "ana", 1)
	primero.Paso(ahora-60_000, false, de("", "suya2"))
	primero.pasos++
	lejos := abre("muy adelante", "otra", 5, slices.Repeat([][]falsa.Aporte{de("", "suya1", "suya2")}, 12)...)
	nombres := abre("con sus nombres", "ladrona", 9, de("0x"+strings.Repeat("11", 65), "luis", "eva", "ana"))
	yaCobro := abre("la de la ladrona, que ya cobró una vez", "ladrona", 5, de("", "sol", "suya1", "suya2"))
	tres, puestoMalo := abre("en la que están casi todos", "un puesto", 4, de("", "luis", "nuevo"), de("", "eva", "ana")), abre("la de un puesto malo", "sol", 9)
	for i := range 12 { // con fecha de antes, y con muchos más pasos
		puestoMalo.Paso(ahora-90_000+int64(i), false, de("", "sol", "suya1", "suya2"))
		puestoMalo.pasos++
	}
	minimas := abre("la de la ladrona, con dos que un día enseñaron algo", "ladrona", 5, de("", "sol", "luz", "suya1"))
	// Los tres se pasaron por la del puesto malo, entregaron una vez y han vuelto.
	todos, mentira := de("", "luis", "eva", "ana"), de("0x"+strings.Repeat("11", 65), "luis", "eva", "ana")
	visitada, vuelven, llevaDias := abre("la del malo, por la que pasaron", "el malo", 9, todos, de("", "suya1")), abre("la buena, y acaban de volver", "un puesto", 4), abre("la buena, con lo de toda la semana", "un puesto", 4, todos, todos, todos)
	vuelven.Paso(ahora+5_000, false, todos)
	vuelven.pasos++
	seInventa := abre("la del malo, que apunta que le siguen entregando", "el malo", 9, todos, mentira, mentira, mentira, mentira)
	presenta := func(quien string, aspira bool) func(context.Context) (string, bool) {
		return func(context.Context) (string, bool) { return quien, aspira }
	}
	cobraron := conocidos("luis", "eva", "ana")
	for _, x := range []struct {
		que      string
		presento func(context.Context) (string, bool)
		conocen  func() map[common.Address]int64
		hay      []*conMesa
		va       *conMesa
	}{
		{"así era: gana la que antes cierra un paso", nil, nil, []*conMesa{buena, ladrona}, ladrona},
		{"la que abrió quien la presentó", presenta(cuentaDe("ana"), true), nil, []*conMesa{buena, ladrona}, buena},
		{"en las primeras semanas no ha cobrado nadie todavía", presenta(cuentaDe("ana"), true), conocidos(), []*conMesa{ladrona, buena}, buena},
		{"no se sabe quién la presentó, pero en una enseña gente que ya ha cobrado", presenta("", true), cobraron, []*conMesa{ladrona, conGente}, conGente},
		{"quien la presentó no tiene a nadie, y en la otra está la gente", presenta(cuentaDe("ana"), true), conocidos("luis", "eva"), []*conMesa{buena, conGente}, conGente},
		{"si también se la conoce a ella, con dos no basta", presenta(cuentaDe("ana"), true), cobraron, []*conMesa{buena, conGente}, buena},
		{"dos cuentas que enseñaron lo mínimo no se llevan a su gente, que es nueva", presenta(cuentaDe("ana"), true), pesan(map[string]int64{"sol": 1, "luz": 1, "luis": 1000, "eva": 1000}), []*conMesa{buena, minimas}, buena},
		{"quien se pasó por la del puesto malo cuenta en la buena desde que vuelve y entrega", presenta("", false), pesan(map[string]int64{"luis": 1000, "eva": 1000, "ana": 1000, "el malo": 1}), []*conMesa{vuelven, visitada}, vuelven},
		{"y si lleva toda la semana en la buena, pasarse por la otra no lo mueve", presenta("", false), pesan(map[string]int64{"luis": 1000, "eva": 1000, "ana": 1000, "el malo": 1}), []*conMesa{llevaDias, visitada}, llevaDias},
		{"aunque la mesa mala apunte que le siguen entregando: sin su firma no vale", presenta("", false), pesan(map[string]int64{"luis": 1000, "eva": 1000, "ana": 1000, "el malo": 1}), []*conMesa{llevaDias, seInventa}, llevaDias},
		{"las dos las abrió quien la presentó", presenta(cuentaDe("ana"), true), nil, []*conMesa{despues, primero}, primero},
		{"y dichas al revés", presenta(cuentaDe("ana"), true), nil, []*conMesa{primero, despues}, primero},
		{"no se sabe nada de ninguna", presenta("", true), nil, []*conMesa{despues, primero, ladrona}, primero},
		{"la de quien la presentó acaba de empezar, y la otra, que ya se copia aquí, va muy por delante", presenta(cuentaDe("ana"), true), nil, []*conMesa{buena, lejos}, buena},
		{"apuntar sus nombres sin su firma no vale", presenta("", true), cobraron, []*conMesa{nombres, conGente}, conGente},
		{"ya es la IA de la red: quién la presentó no se mira", presenta(cuentaDe("ana"), false), nil, []*conMesa{buena, ladrona}, ladrona},
		{"ya es la IA de la red: la gente conocida sí se mira, también quien la abrió", presenta(cuentaDe("ana"), false), cobraron, []*conMesa{buena, ladrona}, buena},
		{"y quien ha entregado algo", presenta("", false), cobraron, []*conMesa{ladrona, conGente}, conGente},
		{"una sola cuenta que ya cobró no se lleva a la gente de quien la presentó", presenta(cuentaDe("ana"), true), conocidos("sol"), []*conMesa{buena, yaCobro}, buena},
		{"si no se sabe quién la presentó, sí: es lo único que se sabe", presenta("", true), conocidos("sol"), []*conMesa{buena, yaCobro}, yaCobro},
		{"un puesto malo, con su cuenta conocida, no se lleva a tres", presenta("", false), conocidos("luis", "eva", "ana", "sol"), []*conMesa{tres, puestoMalo}, tres},
		{"y si no se sabe de nadie, como siempre", presenta("", false), nil, []*conMesa{tres, puestoMalo}, puestoMalo},
	} {
		b := &Buscador{Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return bueno, true }, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, Paga: func(Mesa) string { return "" }, Presento: x.presento, Conocidos: x.conocen}
		for _, m := range x.hay {
			s := httptest.NewServer(m)
			t.Cleanup(s.Close)
			b.DeRed = append(b.DeRed, s.URL)
		}
		l, _, err := b.Buscar(t.Context())
		if err != nil || l[0].Carrera != x.va.ID {
			t.Errorf("%s: va a otra (%v)", x.que, err)
			continue
		}
		slices.Reverse(b.DeRed) // quien conoce las mismas mesas en otro orden va a la misma
		if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Carrera != x.va.ID {
			t.Errorf("%s: dicho al revés, va a otra (%v)", x.que, err)
		}
		// La mesa que la lleva en este ordenador no la deja, y la que lleva la otra, sí.
		for _, m := range x.hay {
			aqui, err := leerCarpeta(m.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if aqui.Paso = m.pasos; aqui.Abre == "" && m.pasos == 0 {
				aqui.Abre = aqui.Primera // la que abrió él, sin ningún paso todavía
			}
			if otra := b.Mejor(t.Context(), aqui); (len(otra) > 0) != (m != x.va) {
				t.Errorf("%s: la mesa de «%s» se cambia: %v", x.que, aqui.Nombre, len(otra) > 0)
			}
		}
	}
}

// Así pasó: los tres que iban a enseñar habían entrado hacía un minuto, y no habían entregado nada todavía. Desde fuera no se ve; la mesa que los ha dejado entrar sí lo sabe.
func TestLaMesaNoDejaALosQueAcabanDeEntrar(t *testing.T) {
	ia := falsa.IA("la que aspira")
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo = strings.Repeat("7", 64), "el-modelo"
	suya := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "suya"), "suya", claveDe("ana"), ""), k: claveDe("ana"), entran: []string{cuentaDe("luis"), cuentaDe("eva")}}
	otra := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "otra"), "otra", claveDe("ladrona"), ""), k: claveDe("ladrona"), pasos: 1, entran: []string{cuentaDe("luis"), cuentaDe("eva"), cuentaDe("sol")}}
	otra.Paso(time.Now().UnixMilli(), false, []falsa.Aporte{{Quien: claveDe("suya1"), Fichas: 10}})
	a, o := httptest.NewServer(suya), httptest.NewServer(otra)
	defer a.Close()
	defer o.Close()
	for _, x := range []struct {
		que  string
		mia  bool
		ya   []string
		deja bool
	}{
		{"dos de los que han entrado ya han cobrado", true, []string{"luis", "eva", "sol"}, false},
		{"de los que han entrado no ha cobrado ninguno", true, []string{"sol"}, true},
		{"es la copia de la de otro: que diga quién ha entrado no prueba nada", false, []string{"luis", "eva", "sol"}, true},
	} {
		b := &Buscador{Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return bueno, true }, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, Paga: func(Mesa) string { return "" }, DeRed: []string{o.URL},
			Presento: func(context.Context) (string, bool) { return "", true }, Conocidos: conocidos(x.ya...)}
		m, err := estaMesa(t.Context(), a.URL)
		if err != nil {
			t.Fatal(err)
		}
		m.copia, m.carpeta, m.mia = true, suya.Dir, x.mia
		if deja := b.Mejor(t.Context(), m) != nil; deja != x.deja {
			t.Errorf("%s: la deja %v", x.que, deja)
		}
	}
}

// Quien enseña y es de la gente conocida cuenta consigo mismo: sus compañeros y él acaban de entrar, todavía no han entregado nada, y desde fuera parece que en la suya no hay nadie.
func TestQuienEnsenaCuentaConsigoMismo(t *testing.T) {
	ia := falsa.IA("la que aspira")
	suya := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "suya"), "suya", claveDe("nadie"), ""), k: claveDe("nadie"), entran: []string{deMentira{}.Cuenta()}}
	otra := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "otra"), "otra", claveDe("ladrona"), ""), k: claveDe("ladrona"), pasos: 1}
	otra.Paso(time.Now().UnixMilli(), false, []falsa.Aporte{{Quien: claveDe("suya1"), Fichas: 10}})
	a, o := httptest.NewServer(suya), httptest.NewServer(otra)
	defer a.Close()
	defer o.Close()
	yo := common.HexToAddress(deMentira{}.Cuenta())
	for _, x := range []struct {
		que     string
		conocen map[common.Address]int64
		deja    bool
	}{
		{"es conocido", map[common.Address]int64{yo: 5}, false},
		{"no lo es", map[common.Address]int64{common.HexToAddress(cuentaDe("sol")): 5}, true},
	} {
		b := &Buscador{Local: true, Todas: true, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, Paga: func(Mesa) string { return "" }, DeRed: []string{a.URL, o.URL},
			Presento: func(context.Context) (string, bool) { return "", true }, Conocidos: func() map[common.Address]int64 { return x.conocen }}
		m, err := b.mirar(t.Context(), a.URL)
		if err != nil {
			t.Fatal(err)
		}
		e, sinVer := &Ensenador{cfg: Config{Buscador: b, Firmante: deMentira{}}}, 0
		if deja := e.hayOtraMejor(t.Context(), []Mesa{m}, &sinVer); deja != x.deja {
			t.Errorf("%s: la deja %v", x.que, deja)
		}
	}
}

// Con una sola carrera que se pague, que es lo normal, no se mira nada de esto: ni se pregunta quién la presentó, ni se lee la cadena de nadie, aunque haya otras que no se pagan.
func TestConUnaSolaCarreraNoSeMiraANadie(t *testing.T) {
	ia := falsa.IA("la que aspira")
	una := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "una"), "una", claveDe("ana"), ""), k: claveDe("ana")}
	noPaga := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), "no paga"), "no paga", claveDe("ladrona"), ""), k: claveDe("ladrona")}
	a, o := httptest.NewServer(una), httptest.NewServer(noPaga)
	defer a.Close()
	defer o.Close()
	b := &Buscador{Local: true, Todas: true, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, DeRed: []string{o.URL, a.URL},
		Paga: func(m Mesa) string {
			if m.Carrera == noPaga.ID {
				return "no se paga"
			}
			return ""
		},
		Presento:  func(context.Context) (string, bool) { t.Error("pregunta quién la presentó"); return "", true },
		Conocidos: func() map[common.Address]int64 { t.Error("pregunta por la gente conocida"); return nil }}
	if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Carrera != una.ID || b.conGente != nil {
		t.Errorf("%v %v", err, b.conGente)
	}
}

// Las mesas de la carrera en la que se enseña se han ido a otra. El equipo no se queda insistiendo un cuarto de hora: busca enseguida. Si no contestan, puede ser un corte: a la tercera vez.
func TestSiSuMesaSeVaElEquipoBuscaOtra(t *testing.T) {
	m := func(n string, desde int64) mesaDePega {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: 2, desde: desde}.abiertaPor("puesto")
	}
	esta, otra := m("esta", 1000), m("otra", 2000)
	for _, x := range []struct {
		que   string
		ahora string
		veces int
		deja  bool
	}{
		{"sigue con ella", esta.abrir(t), 5, false},
		{"va por otra", otra.abrir(t), 1, true},
		{"no contesta, una vez", "http://127.0.0.1:1", 1, false},
		{"no contesta, tres veces", "http://127.0.0.1:1", 3, true},
	} {
		b := &Buscador{Todas: true, Local: true, Paga: func(Mesa) string { return "" }, Fijas: []string{x.ahora, otra.abrir(t)}}
		var suya Mesa
		if err := suya.leer(esta.conf()); err != nil {
			t.Fatal(err)
		}
		suya.URL = x.ahora
		e, sinVer, deja := &Ensenador{cfg: Config{Buscador: b}}, 0, false
		for range x.veces {
			_, deja = e.sinMesa(t.Context(), []Mesa{suya}, &sinVer)
		}
		if deja != x.deja {
			t.Errorf("su mesa %s: la deja %v", x.que, deja)
		}
	}
}

// La mesa contesta a quien mira, pero no deja entrar a nadie: así es la de una desconocida que no enseña nada. El equipo insistiría un cuarto de hora, y después volvería a elegir la misma.
func TestSiNoLoDejanEntrarVaAOtra(t *testing.T) {
	m := func(n string, equipos int) mesaDePega {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos}
	}
	cerrada, buena := m("cerrada", 9), m("buena", 1)
	u, v := cerrada.abrir(t), buena.abrir(t)
	x, datos := ensenador(t, `
di(t="fase", fase="buscando", detalle="")
if os.environ["CERRADA"] in " ".join(sys.argv):
    time.sleep(60)
di(t="fase", fase="escribiendo", detalle="paso 1")
`)
	x.cfg.Prueba.Env, x.cfg.Prueba.Busca = []string{"CERRADA=" + u}, 0.03
	x.cfg.Buscador.Fijas = []string{u, v}
	empezo := time.Now()
	if err := x.Correr(t.Context()); err != nil || time.Since(empezo) > 30*time.Second {
		t.Fatalf("%v, en %s", err, time.Since(empezo))
	}
	cual := func(m mesaDePega) string {
		var y Mesa
		if err := y.leer(m.conf()); err != nil {
			t.Fatal(err)
		}
		return y.Carrera
	}
	reg, _ := os.ReadFile(filepath.Join(datos, "ensenar", "registro.txt"))
	if l := strings.Split(string(reg), "\n=== "); len(l) != 3 || !strings.Contains(l[1], cual(cerrada)) || !strings.Contains(l[2], cual(buena)) {
		t.Errorf("tenía que probar en la cerrada y pasar a la buena:\n%s", reg)
	}
	// Mientras no haya otra, se insiste en la que hay; y una que no se paga no cuenta.
	b := x.cfg.Buscador
	for _, c := range []struct {
		que  string
		hay  []string
		paga func(Mesa) string
		va   string
	}{
		{"hay otra", []string{u, v}, nil, "buena"},
		{"no hay otra", []string{u}, nil, "cerrada"},
		{"la otra no se paga", []string{u, v}, func(m Mesa) string {
			if m.Nombre == "buena" {
				return "no la paga la red"
			}
			return ""
		}, "cerrada"},
	} {
		b.Fijas, b.Paga = c.hay, c.paga
		if l, _, err := b.Buscar(t.Context()); err != nil || l[0].Nombre != c.va {
			t.Errorf("%s: %+v %v", c.que, l, err)
		}
	}
}

// Ya está dentro, con el modelo cargado, y la mesa no contesta cuando le pide trabajo: la pantalla le decía casi una hora «Pongo en marcha la IA en tu tarjeta». A los diez minutos se va a otra, y lo dice. Quien espera su turno, que es lo
// normal el primer día, no se mueve: la mesa le contesta, y si se fuera perdería el sitio.
func TestSiSuMesaNoLeDaTrabajoVaAOtra(t *testing.T) {
	for _, y := range []struct {
		detalle string
		va      bool
	}{{"mesa", true}, {"turno", false}, {"equipos", false}} {
		m := func(n string, equipos int) mesaDePega {
			return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos}
		}
		u, v := m("sin trabajo", 9).abrir(t), m("buena", 1).abrir(t)
		x, datos := ensenador(t, `
di(t="fase", fase="preparando", detalle="el modelo")
if os.environ["CERRADA"] in " ".join(sys.argv):
    di(t="fase", fase="esperando", detalle=os.environ["DETALLE"])
    time.sleep(3)
    sys.exit(0)
di(t="fase", fase="escribiendo", detalle="paso 1")
`)
		x.cfg.Prueba.Env, x.cfg.Prueba.Busca = []string{"CERRADA=" + u, "DETALLE=" + y.detalle}, 0.03
		x.cfg.Buscador.Fijas = []string{u, v}
		var dice []string
		x.Oir(func(e Estado) {
			if s := Frase(e); len(dice) == 0 || dice[len(dice)-1] != s {
				dice = append(dice, s)
			}
		})
		if err := x.Correr(t.Context()); err != nil {
			t.Fatal(err)
		}
		reg, _ := os.ReadFile(filepath.Join(datos, "ensenar", "registro.txt"))
		if n := strings.Count(string(reg), "\n=== "); (n == 2) != y.va {
			t.Errorf("%s: entra en %d carreras", y.detalle, n)
		}
		if l := strings.Join(dice, " "); y.va && (!strings.Contains(l, "Esta mesa no me da trabajo") || !strings.Contains(l, "Dejo esta carrera, porque su mesa no me da trabajo.")) {
			t.Errorf("no dice lo que pasa: %s", l)
		}
	}
}

// Una mesa que da su cadena a cuentagotas no puede tener parado a quien busca, ni hacer que no vea a la gente de la otra.
func TestUnaMesaLentaNoParaAQuienBusca(t *testing.T) {
	defer func(d time.Duration) { esperaCadenas = d }(esperaCadenas)
	esperaCadenas = 500 * time.Millisecond
	ia := falsa.IA("la que aspira")
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo = strings.Repeat("7", 64), "el-modelo"
	abre := func(nombre, quien, entrega string, pasos int, lenta bool) *conMesa {
		c := &conMesa{Carrera: falsa.De(ia, filepath.Join(t.TempDir(), nombre), nombre, claveDe(quien), ""), k: claveDe(quien), pasos: pasos, lenta: lenta}
		for i := range pasos {
			c.Paso(time.Now().UnixMilli()+int64(i), false, []falsa.Aporte{{Quien: claveDe(entrega), Fichas: 10}})
		}
		return c
	}
	lenta, buena := abre("lenta", "ladrona", "suya1", 100, true), abre("buena", "nadie", "luis", 1, false)
	b := &Buscador{Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return bueno, true }, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, Paga: func(Mesa) string { return "" },
		Presento: func(context.Context) (string, bool) { return "", true }, Conocidos: conocidos("luis")}
	for _, m := range []*conMesa{lenta, buena} {
		s := httptest.NewServer(m)
		t.Cleanup(s.Close)
		b.DeRed = append(b.DeRed, s.URL)
	}
	empezo := time.Now()
	l, _, err := b.Buscar(t.Context())
	if err != nil || l[0].Carrera != buena.ID {
		t.Errorf("no va a la que tiene gente: %v", err)
	}
	if tardo := time.Since(empezo); tardo > 4*time.Second {
		t.Errorf("la lenta lo tiene parado %s", tardo)
	}
}

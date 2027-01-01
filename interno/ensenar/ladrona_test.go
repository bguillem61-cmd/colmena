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
	presenta := func(quien string, aspira bool) func(context.Context) (string, bool) {
		return func(context.Context) (string, bool) { return quien, aspira }
	}
	cobraron := func() map[string]bool {
		return map[string]bool{cuentaDe("luis"): true, cuentaDe("eva"): true, cuentaDe("ana"): true}
	}
	for _, x := range []struct {
		que      string
		presento func(context.Context) (string, bool)
		cobraron func() map[string]bool
		hay      []*conMesa
		va       *conMesa
	}{
		{"así era: gana la que antes cierra un paso", nil, nil, []*conMesa{buena, ladrona}, ladrona},
		{"la que abrió quien la presentó", presenta(cuentaDe("ana"), true), nil, []*conMesa{buena, ladrona}, buena},
		{"en las primeras semanas no ha cobrado nadie todavía", presenta(cuentaDe("ana"), true), func() map[string]bool { return nil }, []*conMesa{ladrona, buena}, buena},
		{"no se sabe quién la presentó, pero en una enseña gente que ya ha cobrado", presenta("", true), cobraron, []*conMesa{ladrona, conGente}, conGente},
		{"quien la presentó no tiene a nadie, y en la otra está la gente", presenta(cuentaDe("ana"), true), cobraron, []*conMesa{buena, conGente}, conGente},
		{"las dos las abrió quien la presentó", presenta(cuentaDe("ana"), true), nil, []*conMesa{despues, primero}, primero},
		{"y dichas al revés", presenta(cuentaDe("ana"), true), nil, []*conMesa{primero, despues}, primero},
		{"no se sabe nada de ninguna", presenta("", true), nil, []*conMesa{despues, primero, ladrona}, primero},
		{"la de quien la presentó acaba de empezar, y la otra, que ya se copia aquí, va muy por delante", presenta(cuentaDe("ana"), true), nil, []*conMesa{buena, lejos}, buena},
		{"apuntar sus nombres sin su firma no vale", presenta("", true), cobraron, []*conMesa{nombres, conGente}, conGente},
		{"ya es la IA de la red: no se mira nada de esto", presenta(cuentaDe("ana"), false), cobraron, []*conMesa{buena, ladrona}, ladrona},
	} {
		b := &Buscador{Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return bueno, true }, Cual: func() Ensenada { return Ensenada{Aspirante: ia.ID()} }, Paga: func(Mesa) string { return "" }, Presento: x.presento, Cobraron: x.cobraron}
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
			Presento: func(context.Context) (string, bool) { return "", true }, Cobraron: func() map[string]bool {
				l := map[string]bool{}
				for _, q := range x.ya {
					l[cuentaDe(q)] = true
				}
				return l
			}}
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
		Presento: func(context.Context) (string, bool) { return "", true }, Cobraron: func() map[string]bool { return map[string]bool{cuentaDe("luis"): true} }}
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

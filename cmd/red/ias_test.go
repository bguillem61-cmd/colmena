package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"colmena/interno/acciones"
	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// La nota de una aspirante dice cuánto supera a la que contesta; la de esa, cuánto ha mejorado ella.
func TestLoQueSeDiceDeUnaNota(t *testing.T) {
	for _, c := range []struct {
		x    unaIA
		dice string
	}{
		{unaIA{}, "sin nota"},
		{unaIA{Nota: &notaDeIA{Semana: 3, Mejora: 4000}}, "en la semana 3 no superó a la que contestaba"},
		{unaIA{Nota: &notaDeIA{Semana: 3, Supera: 5250, Mejora: 900}}, "en la semana 3 superó a la que contestaba por 5,2 puntos"},
		{unaIA{Contesta: true, Nota: &notaDeIA{Semana: 0, Mejora: 2400}}, "en la semana 0 mejoró 2,4 puntos"},
		{unaIA{Examen: &examenDeIA{7, 2, false}}, "sin nota; faltan examinadores que puedan abrirla: en la semana 7 hay 2 y hacen falta 3"},
		{unaIA{Nota: &notaDeIA{Semana: 3}, Examen: &examenDeIA{7, 1, true}}, "en la semana 3 no superó a la que contestaba; en la semana 7 se quedó sin nota porque faltaron examinadores que pudieran abrirla: hubo 1 y hacen falta 3"},
	} {
		if s := c.x.frase(); s != c.dice {
			t.Errorf("%q en vez de %q", s, c.dice)
		}
	}
}

// La raya de la carrera que dibuja la página es la misma con la que los puestos cambian de IA: la manda la puerta y, si es una de antes, la página pone la suya, que tiene que ser igual.
func TestLaMetaEsLaDelRelevo(t *testing.T) {
	for _, contesta := range []bool{false, true} {
		x, err := deSuFichero("a", aspirantes.Dentro()[0], contesta, aspirantes.Presentada{})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(x)
		var y struct {
			Minimo *int64 `json:"minimo"`
		}
		if err := json.Unmarshal(b, &y); err != nil {
			t.Fatal(err)
		}
		if contesta != (y.Minimo == nil) || !contesta && *y.Minimo != acciones.MinimoRelevo {
			t.Errorf("contesta %v: manda %s", contesta, b)
		}
	}
	b, err := os.ReadFile("../../web/src/red/ias.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^export const META = ([\d_]+);`).FindSubmatch(b)
	if m == nil || strings.ReplaceAll(string(m[1]), "_", "") != strconv.Itoa(acciones.MinimoRelevo) {
		t.Errorf("la página pone %q y el relevo pide %d", m, acciones.MinimoRelevo)
	}
}

// Cuando la red se quedó con la IA de siempre, que no tiene fichero, lo que pide es lo de la aspirante que lleva su mismo modelo, y no lo de otra.
func TestMismoModelo(t *testing.T) {
	l := aspirantes.Dentro()
	if len(l) < 2 || mismoModelo(l[0], l[1]) || !mismoModelo(l[1], l[1]) {
		t.Fatal("no distingue los modelos de las que trae el programa")
	}
	for _, a := range l {
		if m, _ := a.Modelo(); strings.Contains(m.Modelo.Nombre, "35B") && a.Pide.Tarjeta != 24 || strings.Contains(m.Modelo.Nombre, "4B (") && a.Pide.Tarjeta != 16 {
			t.Errorf("%s pide %+v", m.Modelo.Nombre, a.Pide)
		}
	}
}

// nuevePuestos es una red con los nueve puestos dados, sin cadena a la que preguntar.
func nuevePuestos() (r perfil.Red) {
	for i := range tipos.NumPuestos {
		r.Puestos = append(r.Puestos, perfil.Puesto{Dir: fmt.Sprintf("0x%040x", 0xa0+i)})
	}
	return r
}

// Mientras una aspira, su carrera la abre cualquiera. En cuanto es la IA de la red, también para quien la eligió antes, solo se cobra en la que abren los puestos.
func TestDondeSeCobra(t *testing.T) {
	a := aspirantes.Dentro()[0]
	puestos, ana, puesto := nuevosPuestos(nuevePuestos()), "0x"+strings.Repeat("aa", 20), nuevePuestos().Puestos[3].Dir
	de := func(abre, aspirante, parte string) ensenar.Mesa {
		return ensenar.Mesa{Abre: abre, Aspirante: aspirante, Receta: a.Receta, ParteDe: parte}
	}
	aspira, ya, sinElegir := &iaDe{red: &perfil.Red{}, fija: &a}, &iaDe{red: &perfil.Red{Aspirante: a.ID()}, fija: &a}, &iaDe{red: &perfil.Red{Aspirante: a.ID()}}
	for _, c := range []struct {
		que string
		ia  *iaDe
		m   ensenar.Mesa
		si  bool
	}{
		{"aspira, y la abre cualquiera", aspira, de(ana, a.ID(), ""), true},
		{"aspira, y parte de otro sitio", aspira, de(ana, a.ID(), strings.Repeat("9", 64)), false},
		{"es de otra", aspira, de(ana, "", ""), false},
		{"ya es la de la red, y la abre cualquiera", ya, de(ana, a.ID(), ""), false},
		{"ya es la de la red, y la abre un puesto", ya, de(puesto, a.ID(), ""), true},
		{"la de la red, abierta por cualquiera", sinElegir, de(ana, a.ID(), ""), false},
		{"la de la red, de un puesto", sinElegir, de(puesto, a.ID(), ""), true},
	} {
		if por := seCobraria(c.ia, puestos)(c.m); (por == "") != c.si {
			t.Errorf("%s: %q", c.que, por)
		}
	}
}

// A una aspirante que casi nadie puede abrir le faltan examinadores. Se dice cuando ya se ha esperado a los primeros, y se deja de decir si hay nota.
func TestSeDiceQueFaltanExaminadores(t *testing.T) {
	red := perfil.Red{Perfil: perfil.Perfiles["local"], Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("a1", 20), Genesis: 1_800_000_000}}
	red.Perfil.Dia = 86400
	g := examenes.NuevaGuarda(t.TempDir(), red, slog.New(slog.DiscardHandler))
	x := func(c string) string { return strings.Repeat(c, 64) }
	e := examenes.Encargo{V: 1, Red: red.Contratos.Liquidador, Semana: 7, Carrera: x("c"), Apunte: x("d"), Huella: x("e"), Despues: x("2"), Ronda: 77, Preguntas: 40, Aspirante: x("5")}
	u := map[common.Address]int64{{1}: 10, {2}: 10, {3}: 10}
	if err := g.Para(e.Aspirante).Poner(e, [32]byte{1}, nil, u); err != nil {
		t.Fatal(err)
	}
	p := examenes.PlazosDe(red, 7)
	for _, c := range []struct {
		que    string
		ahora  int64
		nota   *notaDeIA
		quiero *examenDeIA
	}{
		{"todavía es pronto", p.Cuenta + p.Tanda - 1, nil, nil},
		{"se ha esperado a los primeros", p.Cuenta + p.Tanda, nil, &examenDeIA{7, 0, false}},
		{"y tiene la nota de otra semana", p.Cuenta + p.Tanda, &notaDeIA{Semana: 6}, &examenDeIA{7, 0, false}},
		{"ya tiene nota", p.Cuenta + p.Tanda, &notaDeIA{Semana: 7}, nil},
		{"se acabó el tiempo", p.Tope, nil, &examenDeIA{7, 0, true}},
	} {
		l := []unaIA{{ID: ""}, {ID: x("5"), Nota: c.nota}, {ID: x("6")}}
		if faltanExaminadores(red, g, l, c.ahora); l[0].Examen != nil || l[2].Examen != nil || (l[1].Examen == nil) != (c.quiero == nil) || c.quiero != nil && *l[1].Examen != *c.quiero {
			t.Errorf("%s: %+v", c.que, l[1].Examen)
		}
	}
}

// Quien presenta una puede escribir en su fichero la receta de unas carreras que no cumplen las reglas de todas. En ellas no cobraría nadie: a quien va a enseñar se le dice antes.
func TestSeAvisaDeUnaCarreraSinLasReglasDeTodas(t *testing.T) {
	a := aspirantes.Dentro()[0]
	m := ensenar.Mesa{Abre: "0xana", Aspirante: a.ID(), Receta: a.Receta, Manifiesto: sobre.ID([]byte(a.Manifiesto)), Reglas: "e5a2e6bd39fb1867a4bb961358d7ef37305e1a57c3dc6ce81afc2cada14e9f48"}
	cobraria := seCobraria(&iaDe{red: &perfil.Red{}, fija: &a}, &puestosDeLaRed{})
	if por := cobraria(m); por != "" {
		t.Errorf("una como las que abre el programa: %s", por)
	}
	if m.Reglas = strings.Repeat("0", 64); !strings.Contains(cobraria(m), "reglas") {
		t.Errorf("dice %q", cobraria(m))
	}
}

// A quien elige enseñar a una aspirante sin haber cobrado nunca por enseñar a la IA de la red se le dice que no cobrará. Si ninguna puerta lo sabe, no se dice ni una cosa ni la otra.
func TestSiYaHaCobradoPorEnsenar(t *testing.T) {
	cuentan := map[string]string{"0xnunca": `{"pagos":[]}`, "0xsolo-contesta": `{"pagos":[{"epoca":3,"nuevas":"9"}]}`, "0xensena": `{"pagos":[{"epoca":4,"nuevas":"9"},{"epoca":3,"nuevas":"9","ensenar":"5"}]}`}
	buena := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if x, hay := cuentan[strings.TrimPrefix(r.URL.Path, "/v1/cuentas/")]; hay {
			io.WriteString(w, x)
			return
		}
		http.Error(w, `{"error":"no"}`, http.StatusServiceUnavailable)
	}))
	defer buena.Close()
	rota := httptest.NewServer(http.NotFoundHandler())
	defer rota.Close()
	for cuenta, quiero := range map[string][2]bool{"0xnunca": {false, true}, "0xsolo-contesta": {false, true}, "0xensena": {true, true}, "0xno-se-sabe": {false, false}} {
		if si, sabe := haCobradoPorEnsenar(t.Context(), http.DefaultClient, []string{rota.URL, buena.URL}, cuenta); si != quiero[0] || sabe != quiero[1] {
			t.Errorf("%s: %v %v", cuenta, si, sabe)
		}
	}
}

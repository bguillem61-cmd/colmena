package asiento

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/tipos"
)

// Miles de peticiones estropeadas al azar, siempre las mismas. Un puesto contesta a todas con un «no»
// claro y nunca con un fallo interno, y después sigue funcionando.
func TestPeticionesEstropeadas(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	desde, _ := b.r.Reglas.Turnos(0)
	b.turno(desde, nodos, 1)
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)+5, 0)
	h := b.as[0].Rutas()
	g := rand.New(rand.NewSource(5))
	_, d := b.get(0, "/v1/finales?epoca=0")
	var l listaIDs
	if err := json.Unmarshal(d, &l); err != nil || len(l.IDs) < 6 {
		t.Fatalf("%v %s", err, d)
	}
	n := nodos[0]
	type peticion struct{ m, r, c string }
	modelos := []peticion{
		{"POST", "/v1/objetos", string(js(cuerpoSobre{n.Recibo(desde+1, 1)}))}, {"POST", "/v1/objetos", string(js(cuerpoSobre{n.Alta(desde+9, 2)}))},
		{"POST", "/v1/finales", string(js(b.r.Final(n.Alta(desde+9, 2), 5)))}, {"POST", "/v1/vetos", `{"id":"` + strings.Repeat("ab", 32) + `"}`},
		{"POST", "/v1/propuestas", string(js(cuerpoSobre{redfalsa.Cerrar(b.r.Puestos[1], tipos.TPropuesta, tipos.Propuesta{V: 1, Red: b.r.Red.Contratos.Liquidador, Finales: l.IDs})}))},
		{"GET", "/v1/finales?epoca=0&desde=3&tipo=recibo", ""}, {"GET", "/v1/finales/" + l.IDs[0], ""}, {"GET", "/v1/objetos/" + l.IDs[1], ""}, {"GET", "/v1/acuses?epoca=0&desde=1", ""},
		{"GET", "/v1/repasos/12500000/0x0000000000000000000000000000000000000001", ""}, {"GET", "/v1/altas?turno=12500001", ""}, {"GET", "/v1/epocas/0/resumen?datos=" + l.IDs[2], ""},
		{"GET", "/v1/epocas/0/propuesta?datos=" + l.IDs[3], ""}, {"GET", "/v1/epocas/0/paquete", ""}, {"GET", "/v1/cuentas/0x0000000000000000000000000000000000000001", ""},
	}
	raro := []string{"%", "/", "..", "-1", "99999999999999999999", "\x00", "ñ", "{}", "null", "\"", "[[[[", "e9", " "}
	mutar := func(s string) string {
		for range 1 + g.Intn(3) {
			if len(s) == 0 {
				return raro[g.Intn(len(raro))]
			}
			i, j := g.Intn(len(s)), g.Intn(len(s))
			if i > j {
				i, j = j, i
			}
			switch g.Intn(4) {
			case 0:
				s = s[:i] + s[j:]
			case 1:
				s = s[:i] + raro[g.Intn(len(raro))] + s[i:]
			case 2:
				s = s[:i] + string(rune(g.Intn(300))) + s[i+1:]
			case 3:
				s = s[:j] + s[i:j] + s[j:]
			}
		}
		return s
	}
	cuantas := map[int]int{}
	for i := range 6000 {
		p := modelos[i%len(modelos)]
		if p.c != "" && g.Intn(4) > 0 {
			p.c = mutar(p.c)
		} else {
			p.r = "/" + strings.TrimPrefix(mutar(p.r), "/")
		}
		if g.Intn(20) == 0 {
			p.m = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "HEAD"}[g.Intn(6)]
		}
		r, err := http.NewRequest(p.m, "http://x"+p.r, strings.NewReader(p.c))
		if err != nil {
			continue // ni siquiera es una dirección
		}
		r.RemoteAddr = "127.0.0.1:5"
		if g.Intn(30) == 0 {
			r.Header.Set("Content-Encoding", "gzip")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cuantas[w.Code]++
		if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %q %.300q: %d %s", p.m, p.r, p.c, w.Code, w.Body)
		}
		if w.Code >= 400 && p.m != "HEAD" {
			var e cuerpoError
			if json.Unmarshal(w.Body.Bytes(), &e) != nil || e.Error == "" || e.Detalle == "" {
				t.Fatalf("%s %q: %d sin explicación: %s", p.m, p.r, w.Code, w.Body)
			}
		}
	}
	t.Logf("respuestas: %v", cuantas)
	if a := b.as[0]; a.entrada.Ocupado() != 0 || a.cuar.cuantos() != 0 {
		t.Fatalf("%d bytes sin soltar, apartados %d", a.entrada.Ocupado(), a.cuar.cuantos())
	}
	if f := b.acuses(n.Recibo(desde+1, 1), todos()...); len(f.Acuses) != 9 {
		t.Fatal("tras el aluvión todo debe seguir igual")
	}
}

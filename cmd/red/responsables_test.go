//go:build pruebas

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

func redConPuertas(t *testing.T, puertas ...string) (string, perfil.Red) {
	t.Helper()
	r := perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], Puertas: puertas, Azar: "falso:prueba"}
	r.Contratos.Liquidador = "0x00000000000000000000000000000000000000aa"
	r.Contestadores = []perfil.Contestador{{Nodo: fmt.Sprintf("0x%040x", 0xe1), ClaveX: strings.Repeat("A", 43), Responsable: "Empresa, S.L.", Contacto: "hola@empresa.example", Pais: "ES"}}
	for i := range 9 {
		r.Puestos = append(r.Puestos, perfil.Puesto{Dir: fmt.Sprintf("0x%040x", i+1)})
	}
	b, err := json.Marshal(r)
	ok(t, err)
	f := filepath.Join(t.TempDir(), "red.json")
	ok(t, os.WriteFile(f, b, 0o600))
	return f, r
}

// Cualquiera puede contestar, pero tiene que decir quién responde. Sin eso no se arranca nada, ni la IA.
func TestContestaPideQuienResponde(t *testing.T) {
	red, _ := redConPuertas(t, "http://127.0.0.1:1")
	d := t.TempDir()
	for _, x := range [][]string{nil, {"--responsable", "Ana"}, {"--responsable", "Ana", "--contacto", "ana@example.org"}, {"--responsable", "Ana", "--contacto", "ana@example.org", "--pais", "España"},
		{"--responsable", " ", "--contacto", "ana@example.org", "--pais", "ES"}, {"--responsable", "Ana\u202e", "--contacto", "ana@example.org", "--pais", "ES"}} {
		if n, _, mal := ordenar(t, append([]string{"contesta", "--red", red, "--datos", d}, x...)...); n != salidaUso || !strings.Contains(mal, "--responsable") || !strings.Contains(mal, "--pais") {
			t.Errorf("%q: %d %s", x, n, mal)
		}
	}
	if n, sal, _ := ordenar(t, "contesta", "--clave", "--datos", d); n != 0 || !strings.Contains(sal, `"clave_x"`) {
		t.Fatal(n, sal)
	}
}

// Ver, elegir y olvidar. Sin haber elegido, una pregunta suelta enseña la lista y no sale de aquí.
func TestResponsables(t *testing.T) {
	var r contestadores.Respuesta
	preguntas := 0
	rutas := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/v1/preguntas" {
			preguntas++
		}
		if q.URL.Path != "/v1/contestadores" {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"error":"sin_equipos","detalle":"nadie"}`))
			return
		}
		json.NewEncoder(w).Encode(r)
	})
	puerta, otra := httptest.NewServer(rutas), httptest.NewServer(rutas) // desde cuándo se conoce a alguien no se cree si solo lo dice una
	defer puerta.Close()
	defer otra.Close()
	fred, red := redConPuertas(t, puerta.URL, otra.URL)
	uno := func(nombre string) contestadores.Vista {
		k, err := crypto.GenerateKey()
		ok(t, err)
		x, _ := cifrado.NuevaClave()
		s, err := contestadores.Firmar(k, red, tipos.Contestador{ClaveX: sobre.B64.EncodeToString(x.PublicKey().Bytes()), Responsable: nombre, Contacto: "hola@example.org", Pais: "FR"}, time.Now())
		ok(t, err)
		return contestadores.Vista{Sobre: &s, EnLinea: true, Desde: time.Now().Add(-5 * time.Hour).UnixMilli()}
	}
	r.Contestadores = []contestadores.Vista{uno("Taller de Ana"), uno("EMPRESA SL")}
	d := t.TempDir()
	con := func(x ...string) (int, string, string) {
		t.Helper()
		return ordenar(t, append(x, "--red", fred, "--datos", d)...)
	}
	n, sal, mal := con("responsables")
	if n != 0 || !strings.Contains(sal, "puede leer tus preguntas") || !strings.Contains(sal, "Taller de Ana · hola@example.org · FR · código 0x") || !strings.Contains(sal, "desde hace 5 horas · contesta ahora") ||
		!strings.Contains(sal, "Empresa, S.L. · hola@empresa.example · ES · viene escrito en el programa · ahora no contesta") || strings.Count(sal, "OJO") != 1 {
		t.Fatal(n, sal, mal)
	}
	if n, sal, mal := con("preguntar", "¿Hola?"); n == 0 || !strings.Contains(sal, "Taller de Ana") || !strings.Contains(mal, " responsables elegir NÚMERO") || preguntas != 0 { // delante, el programa tal como se llama aquí: red, o red.exe
		t.Fatal(n, sal, mal, preguntas)
	}
	if n, _, mal := con("responsables", "elegir", "Taller"); n == 0 || !strings.Contains(mal, "escribe su número") {
		t.Fatal(n, mal)
	}
	var v contestadores.VistaGuia
	_, sal, _ = con("responsables", "ver", "--json")
	ok(t, json.Unmarshal([]byte(sal), &v))
	ana, num := "", ""
	for i, x := range v.Responsables {
		if x.Nombre == "Taller de Ana" {
			ana, num = x.ID, fmt.Sprint(i+1)
		}
	}
	if n, _, mal := con("responsables", "elegir", num); n != salidaUso || !strings.Contains(mal, "--si") {
		t.Fatal("tiene que confirmarlo una persona:", n, mal)
	}
	// Sin nadie que confirme, ni un número ni un código a medias: el número pasa a ser de otro en cuanto alguien se apaga.
	cod := ana[:12] + "…" + ana[32:42]
	for _, x := range [][]string{{"preguntar", "--responsable", num, "¿Hola?"}, {"puente", "--puerto", "0", "--responsable", num}, {"responsables", "elegir", num, "--si"}, {"responsables", "elegir", ana[:12], "--si"}} {
		if n, _, mal := con(x...); n != salidaUso || !strings.Contains(mal, "Taller de Ana") || !strings.Contains(mal, cod) || preguntas != 0 {
			t.Errorf("%v: %d %s", x, n, mal)
		}
	}
	// El código vale tal como sale en la lista.
	if _, sal, _ := con("responsables"); !strings.Contains(sal, "código "+cod+" ") {
		t.Fatal(sal)
	}
	if n, _, mal := con("preguntar", "--responsable", cod, "¿Hola?"); n == 0 || preguntas == 0 || !strings.Contains(mal, "Taller de Ana") {
		t.Fatal(n, preguntas, mal)
	}
	preguntas = 0
	if n, sal, mal := con("responsables", "elegir", cod, "--si"); n != 0 || !strings.Contains(sal, "desde ahora contesta Taller de Ana") {
		t.Fatal(n, sal, mal)
	}
	if n, _, mal := con("preguntar", "¿Hola?"); n == 0 || preguntas == 0 || !strings.Contains(mal, "Taller de Ana") {
		t.Fatal("se le pregunta a ella, y si no puede se dice:", n, preguntas, mal)
	}
	// Con las puertas apagadas se recuerda a quién se eligió.
	puerta.Close()
	otra.Close()
	if n, sal, _ := con("responsables"); n != 0 || !strings.Contains(sal, "enseño lo último que supe") || !strings.Contains(sal, "← el que has elegido") {
		t.Fatal(n, sal)
	}
	if n, sal, _ := con("responsables", "olvidar"); n != 0 || !strings.Contains(sal, "Empresa, S.L.") {
		t.Fatal(n, sal)
	}
}

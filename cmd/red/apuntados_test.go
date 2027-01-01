package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/nacer"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
)

// reglaLocal deja escritas las reglas de un sorteo de prueba que se cierra a esa hora.
func reglaLocal(t *testing.T, corte int64) (nacer.Regla, string) {
	t.Helper()
	b, err := json.Marshal(nacer.Regla{V: 1, Perfil: "local", Desde: corte - 21, Corte: corte, Dia: 1, Semanas: 3, Azar: "falso:apuntados", Lista: "https://ejemplo.org/apuntados"})
	ok(t, err)
	f := filepath.Join(t.TempDir(), "regla.json")
	ok(t, os.WriteFile(f, b, 0o600))
	r, err := nacer.LeerRegla(b)
	ok(t, err)
	return r, f
}

// Quien se presenta se entera de lo que le falta: que la cartera sea la de siempre, apuntarse en la lista pública y que su servidor lo enseñe.
func TestPresentarseDiceLoQueFalta(t *testing.T) {
	_, regla := reglaLocal(t, time.Now().Unix()+1000)
	d := t.TempDir()
	s := httptest.NewServer(darPapeles([]string{d}))
	defer s.Close()
	apagado := "http://127.0.0.1:1"
	if n, _, mal := ordenar(t, "silla", "presentarse", "--regla", regla, "--url", apagado, "--datos", d); n != salidaFallo || !strings.Contains(mal, "cartera crear --recuperar") || !strings.Contains(mal, "la misma con la que has enseñado") {
		t.Errorf("en un servidor sin cartera: %d %s", n, mal)
	}
	w, err := cartera.Crear(filepath.Join(d, cartera.Fichero), "")
	ok(t, err)
	n, dice, mal := ordenar(t, "silla", "presentarse", "--regla", regla, "--url", apagado, "--datos", d)
	for _, x := range []string{sobre.Dir(w.Cuenta()), "la misma cuenta con la que has enseñado", "FALTA UN PASO", "https://ejemplo.org/apuntados", "todavía no la enseña", "servicio poner silla presentarse"} {
		if n != salidaBien || !strings.Contains(dice, x) {
			t.Fatalf("no dice «%s»: %d %s %s", x, n, dice, mal)
		}
	}
	if n, dice, mal = ordenar(t, "silla", "presentarse", "--regla", regla, "--url", s.URL, "--datos", d); n != salidaBien || !strings.Contains(dice, "ya la enseña") || strings.Contains(dice, "todavía no la enseña") {
		t.Errorf("con el servidor encendido: %d %s %s", n, dice, mal)
	}
}

// El que acepta su puesto sabe si se ve: si no se ve cuando se crea la red, entra otro en su sitio.
func TestAceptarDiceSiSeVe(t *testing.T) {
	corte := time.Now().Unix() - 100
	r, regla := reglaLocal(t, corte)
	if _, err := enlace.AbrirAzar(perfil.Red{Perfil: perfil.Perfil{Nombre: r.Perfil}, Azar: r.Azar}); err != nil {
		t.Skip("hace falta -tags pruebas: ", err)
	}
	sale := t.TempDir()
	trabajo, quienes, carpetas, servidores := nacer.Trabajo{V: 1, Semanas: []map[string]int64{{}, {}, {}}, Repasos: map[string]int64{}}, []string{}, []string{}, []*httptest.Server{}
	for range 9 {
		d := t.TempDir()
		w, err := cartera.Crear(filepath.Join(d, cartera.Fichero), "")
		ok(t, err)
		s := httptest.NewServer(darPapeles([]string{d}))
		defer s.Close()
		c, err := nacer.Presentarse(w, r, s.URL, 1000*corte-5000)
		ok(t, err)
		ok(t, escribirJSON(filepath.Join(d, nacer.Fichero), nacer.Papeles{Candidatura: c}))
		for _, m := range trabajo.Semanas {
			m[sobre.Dir(w.Cuenta())] = 1000
		}
		trabajo.Repasos[sobre.Dir(w.Cuenta())] = 1
		quienes, carpetas, servidores = append(quienes, s.URL), append(carpetas, d), append(servidores, s)
	}
	// La lista pública, copiada en un fichero. Uno de los que se apuntaron no contesta: no desaparece, queda fuera y se dice por qué.
	apuntados := filepath.Join(t.TempDir(), "apuntados.txt")
	ok(t, os.WriteFile(apuntados, []byte("# quién se ha apuntado\n"+strings.Join(quienes, "\n")+"\nhttp://127.0.0.1:1/\n"), 0o600))
	unidades := filepath.Join(t.TempDir(), "unidades.json")
	ok(t, os.WriteFile(unidades, trabajo.Bytes(), 0o600))
	n, dice, mal := ordenar(t, "silla", "sorteo", "--regla", regla, "--unidades", unidades, "--candidaturas", apuntados, "--salida", sale)
	if n != salidaBien {
		t.Fatal(n, dice, mal)
	}
	b, err := os.ReadFile(filepath.Join(sale, ficheroLista))
	ok(t, err)
	l, err := nacer.LeerLista(b)
	ok(t, err)
	if len(l.Candidatos) != 9 || len(l.Fuera) != 1 || l.Fuera[0].URL != "http://127.0.0.1:1" || !strings.Contains(l.Fuera[0].Por, "no enseña ninguna candidatura") {
		t.Errorf("entran %d; fuera: %+v", len(l.Candidatos), l.Fuera)
	}
	acepta := func(i int) string {
		n, dice, mal := ordenar(t, "silla", "aceptar", "--nacimiento", filepath.Join(sale, ficheroNacimiento), "--datos", carpetas[i], "--si")
		if n != salidaBien {
			t.Fatal(n, dice, mal)
		}
		return dice
	}
	if s := acepta(0); !strings.Contains(s, "ya lo enseña") {
		t.Error("con el servidor encendido:", s)
	}
	servidores[1].Close()
	if s := acepta(1); !strings.Contains(s, "todavía no se ve") || !strings.Contains(s, "entra otro en tu sitio") {
		t.Error("con el servidor apagado:", s)
	}
	if n, _, mal := ordenar(t, "silla", "aceptar", "--nacimiento", filepath.Join(sale, ficheroNacimiento), "--datos", t.TempDir(), "--si"); n != salidaFallo || !strings.Contains(mal, "--recuperar") {
		t.Error("en un ordenador sin esa cartera:", n, mal)
	}
}

// Quien se presenta con su servidor ya encendido, en la misma carpeta de datos, no tiene que reiniciarlo ni decirle nada.
func TestUnServidorEncendidoEnsenaLaCandidaturaDeSuCarpeta(t *testing.T) {
	d := t.TempDir()
	_, u := nuevaRedDePrueba(t, "apuntados", nil).servidor(d, nil)
	ver := func() int {
		r, err := http.Get(u + nacer.Ruta)
		ok(t, err)
		defer r.Body.Close()
		return r.StatusCode
	}
	if n := ver(); n != http.StatusNotFound {
		t.Fatal("antes de presentarse:", n)
	}
	_, err := cartera.Crear(filepath.Join(d, cartera.Fichero), "")
	ok(t, err)
	_, regla := reglaLocal(t, time.Now().Unix()+1000)
	if n, dice, mal := ordenar(t, "silla", "presentarse", "--regla", regla, "--url", u, "--datos", d); n != salidaBien || !strings.Contains(dice, "ya la enseña") || ver() != http.StatusOK {
		t.Error(n, dice, mal)
	}
}

// Las reglas pueden decir dónde se apunta la gente. Las de antes, sin ese dato, siguen siendo las mismas.
func TestLaListaPublicaVaEnLasReglas(t *testing.T) {
	de := func(s string) (nacer.Regla, error) {
		return nacer.LeerRegla([]byte(`{"v":1,"perfil":"local","desde":1000,"corte":2000,"dia":1,"semanas":3,"abren":[],"excluidas":[],"azar":"falso:x"` + s + `}`))
	}
	antes, err := de("")
	ok(t, err)
	if antes.ID() != "3dd7fb29c015c9751275993b6372e10ff221f591678f2b44d20dc32ed33532a7" { // calculado aparte, con lo que llevaban las reglas antes de tener lista
		t.Error("unas reglas sin lista ya no son las mismas:", antes.ID())
	}
	con, err := de(`,"lista":"https://ejemplo.org/apuntados"`)
	ok(t, err)
	if con.ID() == antes.ID() || con.Lista == "" {
		t.Error("la lista no cambia la huella de las reglas: se podría cambiar después")
	}
	if _, err := de(`,"lista":"preguntad a Ana"`); err == nil {
		t.Error("vale una lista que no es una página")
	}
}

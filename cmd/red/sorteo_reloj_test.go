package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/ensenar"
	"colmena/interno/nacer"
	"colmena/interno/sobre"
)

// Las carreras del sorteo se comprueban con las semanas que dicen las reglas, y no con las del perfil: de eso sale lo que tocaba practicar en cada una. Y lo que no trae el programa se pide a la red de prueba.
func TestElSorteoCompruebaConElRelojDeLasReglas(t *testing.T) {
	r := nacer.Regla{V: 1, Perfil: "ensayo-cerrado", Desde: 1_798_746_018, Corte: 1_798_755_150, Dia: 102, Semanas: 2, Azar: "drand"}
	x := conSuReloj(r)
	if y := (ensenar.Semana{Genesis: x.Contratos.Genesis, Dura: x.Perfil.Epoca()}).Reloj(); y != "1798746018:714:102" {
		t.Errorf("las comprueba con el reloj %s", y)
	}
	sin, err := deEsaRed("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sin(t.Context(), strings.Repeat("a", 64), ""); err == nil || !strings.Contains(err.Error(), "--ensayo") {
		t.Errorf("sin red de prueba: %v", err)
	}
	ella := []byte("una IA que no viene en el programa")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/v1/ficheros/"+sobre.ID(ella) {
			http.NotFound(w, q)
			return
		}
		w.Write(ella)
	}))
	defer s.Close()
	red := nuevaRedDePrueba(t, "reloj", nil).red
	red.Puertas = []string{s.URL}
	b, err := json.Marshal(red)
	ok(t, err)
	f := filepath.Join(t.TempDir(), "red.json")
	ok(t, os.WriteFile(f, b, 0o600))
	con, err := deEsaRed(f)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := con(t.Context(), sobre.ID(ella), ""); err != nil || string(b) != string(ella) {
		t.Errorf("no la consigue de la red de prueba: %v", err)
	}
}

package web

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// La página que va dentro del programa lleva la misma red que el programa. Sin ella se fiaría de la lista que le dé
// quien la sirva; con una vieja, no dejaría preguntar a nadie. «npm test» la quita: antes de construir una versión
// hay que ejecutar «npm run publicar».
func TestLaPaginaLlevaLaRedDelPrograma(t *testing.T) {
	b, err := os.ReadFile("../cmd/red/red.json")
	if err != nil {
		t.Fatal(err)
	}
	pagina, err := Dist.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if err := mismaRed(b, string(pagina)); err != "" {
		t.Fatal(err)
	}
	// La comprobación funciona: falta, sobra, vieja o la buena.
	poner := func(red string) string { return `<script id="red" type="application/json">` + red + `</script>` }
	publica := `{"perfil":{"nombre":"ensayo-publico"},"puertas":["https://a.ejemplo"]}`
	for _, c := range []struct {
		red, dentro string
		bien        bool
	}{
		{`{"sin_red":true}`, "null", true},
		{`{"perfil":{"nombre":"ensayo-cerrado"}}`, "null", true}, // las pruebas nuestras no se publican
		{publica, ` {"puertas":["https://a.ejemplo"],"perfil":{"nombre":"ensayo-publico"}}`, true},
		{publica, "null", false},
		{publica, strings.Replace(publica, "a.ejemplo", "b.ejemplo", 1), false},
		{`{"sin_red":true}`, publica, false},
	} {
		if err := mismaRed([]byte(c.red), poner(c.dentro)); (err == "") != c.bien {
			t.Errorf("programa %s, página %s: %q", c.red, c.dentro, err)
		}
	}
}

// mismaRed dice qué falla, o nada.
func mismaRed(red []byte, pagina string) string {
	var programa, dentro any
	var p struct {
		Perfil struct {
			Nombre string `json:"nombre"`
		} `json:"perfil"`
	}
	if json.Unmarshal(red, &programa) != nil || json.Unmarshal(red, &p) != nil {
		return "cmd/red/red.json no se entiende"
	}
	if p.Perfil.Nombre != "ensayo-publico" && p.Perfil.Nombre != "definitivo" {
		programa = nil
	}
	_, resto, hay := strings.Cut(pagina, `<script id="red" type="application/json">`)
	bloque, _, cierra := strings.Cut(resto, "</script>")
	if !hay || !cierra || json.Unmarshal([]byte(bloque), &dentro) != nil {
		return "web/dist/index.html ha perdido el hueco de la red"
	}
	if !reflect.DeepEqual(programa, dentro) {
		return "la página de web/dist no lleva la misma red que cmd/red/red.json: ejecuta «npm run publicar» en web/ (o «npm run build», si todavía no hay red pública)"
	}
	return ""
}

package mejoras

import (
	"strings"
	"testing"
)

// Quien contesta el examen de una aspirante que parte de algo ya aprendido necesita también eso, y solo está donde lo publicó quien la presentó. Las puertas de los puestos lo traen y lo dan mientras se examina, aunque él
// lo quite.
func TestLoQueYaSabiaUnaAspiranteLoDaLaPuerta(t *testing.T) {
	x := nuevoTaller(t)
	sha, perdida := x.origen.poner([]byte("lo que ya sabía al empezar")), strings.Repeat("ab", 32)
	partidas := map[string][]string{}
	x.q.c.Partidas = func() map[string][]string { return partidas }
	ok(t, x.q.Vuelta(t.Context()))
	if x.ofrece[sha] != "" {
		t.Error("lo trae sin que se examine a nadie")
	}
	partidas[perdida] = []string{x.origen.URL + "/" + perdida} // la de otra que no está en ningún sitio no para lo demás
	partidas[sha] = []string{x.origen.URL + "/no-esta", x.origen.URL + "/" + sha}
	ok(t, x.q.Vuelta(t.Context()))
	x.da("mientras se examina", sha)
	x.origen.quitar(sha)
	ok(t, x.q.Vuelta(t.Context()))
	x.da("aunque quien lo publicó lo haya quitado", sha)
	if x.ofrece[perdida] != "" {
		t.Error("da algo que no tiene")
	}
}

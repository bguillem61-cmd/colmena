package acciones

import (
	"strings"
	"testing"

	"colmena/interno/aprendido/mentira"
	"colmena/interno/sobre"
)

// Una semana en la que nadie de los de siempre enseña a la que ha ganado no la deja sin su sitio: ni otra carrera suya que abra cualquiera sin enseñarle nada, ni una copia de lo que aprendió. Si la que viene detrás
// sí trae apoyo, manda ella.
func TestUnaNotaSinApoyoNoQuitaLoGanado(t *testing.T) {
	sabe, _ := mentira.Uno(1)
	pesos := strings.Repeat("0", 64)
	for _, x := range []struct {
		que      string
		de       string
		supera   int64
		respaldo int64
		gana     string
	}{
		{"otra carrera suya, sin nadie", "una", 0, 0, "una"},
		{"otra suya, con algo menos de la mitad", "una", 0, 449, "una"},
		{"otra suya, con la mitad", "una", 0, 450, ""},
		{"otra suya, y sigue ganando", "una", 6000, 0, "una"},
		{"una copia sin nadie", "copia", 9000, 0, "una"},
		{"una copia con algo menos de la mitad", "copia", 30_000, 449, "una"},
		{"otra con la mitad", "copia", 5000, 450, "copia"},
	} {
		m := nuevoConAspirantes(t)
		ids := map[string]string{"una": m.ella("una", pesos, 24).ID(), "copia": m.ella("copia", pesos, 24).ID()}
		m.nota(ids["una"], 1, 0, 8000, sabe, 900)
		m.nota(ids[x.de], 2, 0, x.supera, sabe, x.respaldo)
		if g := m.gana(); g != x.gana {
			t.Errorf("%s: gana «%s» y tenía que ganar «%s»", x.que, g, x.gana)
		}
	}
}

// Las dos notas de la aspirante que ganó en la red de prueba del 31 de diciembre de 2026, con otro modelo: en la semana 9, 21,512 puntos y un respaldo de 6.131; en la 10, 26,745 y 53.610. Los puestos propusieron
// el relevo con la de la semana 10. Con el apoyo al revés saldría la de la 9 solo si la de la 8 también la superara.
func TestElRelevoDelFinDeAno(t *testing.T) {
	nueve, _ := mentira.Uno(1)
	diez, _ := mentira.Uno(2)
	ocho, _ := mentira.Uno(3)
	for _, x := range []struct {
		que     string
		r9, r10 int64
		con8    bool
		semana  uint32
		sabe    []byte
	}{
		{"como fue", 6131, 53_610, false, 10, diez},
		{"con el apoyo al revés, y sin la de la 8", 53_610, 6131, false, 10, diez},
		{"con el apoyo al revés, y la de la 8", 53_610, 6131, true, 9, nueve},
	} {
		m := nuevoConAspirantes(t)
		ok(t, m.PonerHora(m.red.Contratos.Genesis+11*m.red.Perfil.Epoca()+1))
		ella := m.ella("la grande", "", 24)
		if x.con8 {
			m.nota(ella.ID(), 8, 0, 9000, ocho, x.r9)
		}
		m.nota(ella.ID(), 9, 0, 21_512, nueve, x.r9)
		m.nota(ella.ID(), 10, 1620, 26_745, diez, x.r10)
		r, err := ElRelevo(t.Context(), Config{Red: m.red, Cadena: m, Traer: m.traer}, m.lista())
		if err != nil || r == nil || r.Ella.ID() != ella.ID() || r.Nota.Semana != x.semana || r.Nota.Despues != sobre.ID(x.sabe) {
			t.Errorf("%s: %+v, %v", x.que, r, err)
		}
	}
}

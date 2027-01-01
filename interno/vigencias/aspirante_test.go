package vigencias

import (
	"math/big"
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"

	"github.com/ethereum/go-ethereum/common"
)

// conIA es la vigencia n, que pasa a enseñar a esa IA y a contestar con su modelo. Deja sus ficheros en las puertas.
func (m *mundo) conIA(n int, desde uint64, ia aspirantes.Aspirante) Vigencia {
	m.t.Helper()
	man, err := ia.Modelo()
	if err != nil {
		m.t.Fatal(err)
	}
	c, sha := m.campana(man, "campaña de "+ia.Nombre, nil)
	m.poner(ia.Fichero())
	return Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: n, Desde: desde, Trabajos: []Trabajo{{Tipo: Intentos, Campana: c, Manifiesto: sha, FactorMil: 1000, Aspirante: ia.ID()}}}
}

// semana da el primer turno de una.
func (m *mundo) semana(e int64) uint64 {
	return m.cargar().TurnoDesde(m.red.Contratos.Genesis + e*m.red.Perfil.Epoca())
}

// A qué IA se enseña va escrito de una sola forma, en el primer trabajo y en ningún otro.
func TestSoloUnTrabajoDiceAQuienSeEnsena(t *testing.T) {
	m := nuevoMundo(t)
	v := m.conIA(1, 77, falsa.IA("otra"))
	b := string(v.Fichero())
	if x, err := Leer([]byte(b)); err != nil || x.Aspirante() != v.Trabajos[0].Aspirante || !strings.HasSuffix(b, `,"factor_mil":1000,"aspirante":"`+x.Aspirante()+`"}]}`) {
		t.Fatal(err, b)
	}
	con := func(tipo, ia string) Trabajo {
		return Trabajo{tipo, strings.Repeat("c", 64), strings.Repeat("d", 64), 1000, ia}
	}
	uno, dos := v.Trabajos[0], v.Trabajos[0]
	uno.Aspirante, dos.Tipo = "", "aprender"
	for que, x := range map[string]struct {
		l    []Trabajo
		vale bool
	}{
		"en el segundo": {[]Trabajo{uno, con(Intentos, v.Aspirante())}, false},
		"en el primero, aunque no sea de los que conoce este programa": {[]Trabajo{dos}, true},
		"en uno que no es el primero":                                  {[]Trabajo{{"aprender", strings.Repeat("e", 64), strings.Repeat("f", 64), 1000, ""}, con(Intentos, v.Aspirante())}, false},
		"algo que no es un nombre":                                     {[]Trabajo{con(Intentos, "la buena")}, false},
		"un nombre con letras en grande":                               {[]Trabajo{con(Intentos, strings.ToUpper(v.Aspirante()))}, false},
		"los dos primeros, y el que toca":                              {[]Trabajo{v.Trabajos[0], con(Intentos, v.Aspirante())}, false},
	} {
		y := v
		y.Trabajos = x.l
		if _, err := Leer(y.Fichero()); (err == nil) != x.vale {
			t.Errorf("%s: %v", que, err)
		}
	}
	if _, err := Leer([]byte(strings.Replace(b, v.Aspirante(), "", 1))); err == nil {
		t.Error("vacío se escribe sin el campo: si no, habría dos formas")
	}
}

// Cada semana tiene una sola IA: una vigencia que la cambia empieza con ella. Y la que contesta es la misma a la que se enseña.
func TestLaIACambiaConLaSemana(t *testing.T) {
	m := nuevoMundo(t)
	m.red.Perfil.Nombre = "ensayo-cerrado"
	l, caduca := m.cargar(), m.ahora+m.red.Perfil.Dia
	revisa := func(v Vigencia) string {
		if _, err := l.Revisar(t.Context(), v, caduca, m.traer); err != nil {
			return err.Error()
		}
		return ""
	}
	ia, lunes := falsa.IA("otra"), m.semana(2)
	if lunes < l.PrimerTurno(caduca) {
		t.Fatal("la prueba está mal hecha")
	}
	if s := revisa(m.conIA(1, lunes, ia)); s != "" {
		t.Fatal(s)
	}
	for _, turno := range []uint64{lunes - 1, lunes + 1} {
		if s := revisa(m.conIA(1, turno, ia)); !strings.Contains(s, "tiene que empezar en el primer turno de una semana") {
			t.Errorf("en el turno %d deja cambiar de IA: %q", turno-lunes, s)
		}
		if s := revisa(m.vigencia(1, turno)); s != "" { // sin cambiar de IA, cuando sea
			t.Error(s)
		}
	}
	otra := m.conIA(1, lunes, ia)
	otra.Trabajos[0].Campana, otra.Trabajos[0].Manifiesto = m.campana(m.man, "de otro modelo", nil)
	if s := revisa(otra); !strings.Contains(s, "el modelo es otro") {
		t.Errorf("la red contestaría con un modelo y enseñaría a otro: %q", s)
	}
	nadie := m.conIA(1, lunes, ia)
	delete(m.puertas, ia.ID())
	if s := revisa(nadie); !strings.Contains(s, "no consigo el fichero") {
		t.Error("nadie tiene su fichero:", s)
	}
	rota := m.conIA(1, lunes, ia)
	rota.Trabajos[0].Aspirante = m.poner([]byte(`{"v":1}`))
	if s := revisa(rota); !strings.Contains(s, "esa aspirante no vale") {
		t.Error("no se entiende su fichero:", s)
	}
	// Las que trae el programa no hace falta que las tenga nadie.
	dentro := m.conIA(1, lunes, aspirantes.Dentro()[0])
	delete(m.puertas, dentro.Aspirante())
	if s := revisa(dentro); s != "" {
		t.Error(s)
	}
}

// De red.json a otra, y de esa a otra más. Cada semana se enseña con la receta de la que valía en su primer turno, se pregunte cuando se pregunte. Sin su fichero no se sabe nada nuevo: no se da por
// buena la de antes.
func TestCadaSemanaTieneSuReceta(t *testing.T) {
	m := nuevoMundo(t)
	ctx := t.Context()
	de := m.red.Perfil.Ensenar
	s, r := NuevoSeguidor(m.red, m, m.traer, "", nil), m.reglas()
	s.Seguir(r)
	una, dos := falsa.IA("una"), falsa.IA("dos")
	m.aprobar(1, m.conIA(1, m.semana(2), una).Fichero())
	m.aprobar(2, m.conIA(2, m.semana(4)+5, dos).Fichero()) // empieza a media semana, aunque ningún puesto debería haberla firmado: esa semana sigue siendo de la otra
	delete(m.puertas, una.ID())
	if err := s.AlMenos(ctx, m.semana(1)); err == nil || !strings.Contains(err.Error(), "no consigo el fichero") {
		t.Fatal("no dice que le falta el fichero de la IA:", err)
	}
	m.poner(una.Fichero())
	if err := s.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	for e, x := range []aspirantes.Aspirante{{}, {}, una, una, una, dos, dos} {
		quiero, nombre := de, ""
		if x.Receta != "" {
			quiero.Receta, quiero.Vocabulario, nombre = x.Receta, x.Vocabulario, x.ID()
		}
		for que, y := range map[string]interface {
			Ensenar(uint32) (perfil.Ensenar, error)
			Aspirante(uint32) (string, error)
		}{"las reglas": r, "el seguidor": s} {
			sale, err := y.Ensenar(uint32(e))
			ia, err2 := y.Aspirante(uint32(e))
			if err != nil || err2 != nil || sale != quiero || ia != nombre {
				t.Errorf("semana %d, según %s: %+v %q (%v, %v)", e, que, sale, ia, err, err2)
			}
		}
	}
	for _, x := range []struct {
		ia, receta string
		es         bool
	}{{"", de.Receta, true}, {una.ID(), una.Receta, true}, {dos.ID(), dos.Receta, true}, {"", una.Receta, false}, {una.ID(), de.Receta, false}, {una.ID(), dos.Receta, false}, {falsa.IA("tres").ID(), de.Receta, false}} {
		if r.Ensenada(x.ia, x.receta) != x.es {
			t.Errorf("%.8s con la receta %.8s", x.ia, x.receta)
		}
	}
}

// Si este programa no entiende la IA a la que se enseña, no hace las cuentas de esas semanas: pagaría de menos.
func TestUnaIAQueNoSeEntiende(t *testing.T) {
	m := nuevoMundo(t)
	s, r := NuevoSeguidor(m.red, m, m.traer, "", nil), m.reglas()
	s.Seguir(r)
	v := m.conIA(1, m.semana(2), falsa.IA("una"))
	v.Trabajos[0].Aspirante = m.poner([]byte(`{"v":2,"receta":"` + strings.Repeat("a", 64) + `"}`))
	m.aprobar(1, v.Fichero())
	if err := s.Refrescar(t.Context()); err != nil {
		t.Fatal(err)
	}
	for e := range uint32(4) {
		nada := func(common.Address) *big.Int { return nil }
		_, err := r.Cerrar(libro.Entrada{Epoca: e, Azar: func(uint64) ([32]byte, bool) { return [32]byte{}, true }, Cargado: nada, Credito: nada, Presupuesto: big.NewInt(1)})
		_, err2 := r.Ensenar(e)
		if (err != nil) != (e >= 2) || (err2 != nil) != (e >= 2) || r.Ensenada(v.Aspirante(), strings.Repeat("a", 64)) {
			t.Errorf("semana %d: %v, %v", e, err, err2)
		}
	}
}

// Si la IA con la que nace la red no viene en el programa, sus reglas tienen que llevar su fichero: el 31-12-2026, sin él, los puestos no guardaban su carrera y nadie habría cobrado por enseñarle.
func TestSeConoceLaIAConLaQueNaceLaRed(t *testing.T) {
	m := nuevoMundo(t)
	m.red.Perfil.Nombre = "ensayo-cerrado"
	ia := falsa.IA("la primera")
	m.red.Aspirante = ia.ID()
	s, r := NuevoSeguidor(m.red, m, m.traer, "", nil), m.reglas()
	s.Seguir(r)
	if err := s.Refrescar(t.Context()); err != nil || r.Vigencias()[0].Suyo.Receta != "" {
		t.Fatal("las puertas aún no lo dan, y eso no para lo demás:", err)
	}
	m.poner(ia.Fichero())
	m.aprobar(1, m.conIA(1, m.semana(3), falsa.IA("la segunda")).Fichero())
	if err := s.Refrescar(t.Context()); err != nil {
		t.Fatal(err)
	}
	despues := m.reglas()
	s.Seguir(despues)
	for _, x := range []*libro.Reglas{r, despues} {
		if l := x.Vigencias(); len(l) != 2 || l[0].Suyo.ID() != ia.ID() || l[0].Aspirante != ia.ID() || l[1].Suyo.Nombre != "la segunda" {
			t.Errorf("no la conocen: %d vigencias", len(l))
		}
		if a, err := x.Aspirante(0); a != ia.ID() || err != nil {
			t.Error(a, err)
		}
	}
}

// Una red puede nacer con una IA que tiene nombre. Una vigencia que no diga otra sigue con ella.
func TestLaIAConLaQueNaceLaRed(t *testing.T) {
	m := nuevoMundo(t)
	m.red.Perfil.Nombre = "ensayo-cerrado"
	ia := falsa.IA("la primera")
	m.red.Aspirante, m.red.Perfil.Ensenar.Receta, m.red.Perfil.Ensenar.Vocabulario = ia.ID(), ia.Receta, ia.Vocabulario
	s, r := NuevoSeguidor(m.red, m, m.traer, "", nil), m.reglas()
	s.Seguir(r)
	if v := s.DeAhora(); v.Aspirante() != ia.ID() {
		t.Fatal("la vigencia de red.json no dice a cuál se enseña:", v)
	}
	otra, caduca := m.vigencia(1, m.semana(2)+3), m.ahora+m.red.Perfil.Dia
	if _, err := m.cargar().Revisar(t.Context(), otra, caduca, m.traer); err != nil {
		t.Error("no cambia de IA, así que puede empezar a media semana:", err)
	}
	m.aprobar(1, otra.Fichero())
	m.aprobar(2, m.conIA(2, m.semana(3), falsa.IA("la segunda")).Fichero())
	if err := s.Refrescar(t.Context()); err != nil {
		t.Fatal(err)
	}
	for e, nombre := range []string{ia.ID(), ia.ID(), ia.ID(), falsa.IA("la segunda").ID()} {
		if x, err := r.Aspirante(uint32(e)); x != nombre || err != nil {
			t.Errorf("semana %d: %.12s %v", e, x, err)
		}
	}
	if !r.Ensenada(ia.ID(), ia.Receta) || r.Ensenada("", ia.Receta) {
		t.Error("las carreras de esa red llevan el nombre de su IA")
	}
}

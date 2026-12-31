package acciones

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/aprendido/mentira"
	"colmena/interno/aspirantes"
	"colmena/interno/carreras"
	"colmena/interno/descarga"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// conAspirantes es una red que contesta con un modelo y varias aspirantes que se examinan con él.
type conAspirantes struct {
	*mundo
	esta map[string][]byte
	man  tipos.Manifiesto
}

const deFicheros = "https://red.ejemplo.org/v1/ficheros"

func (m *conAspirantes) poner(b []byte) string { m.esta[sobre.ID(b)] = b; return sobre.ID(b) }

func (m *conAspirantes) traer(_ context.Context, sha, u string) ([]byte, error) {
	u, _, _ = strings.Cut(u, "?")
	if b, hay := m.esta[sha]; hay && (u == "" || u == deFicheros+"/"+sha) {
		return b, nil
	}
	return nil, errors.New("no está")
}

func nuevoConAspirantes(t *testing.T) *conAspirantes {
	m := &conAspirantes{mundo: nuevoMundo(t), esta: map[string][]byte{}}
	m.red.Perfil.Nombre, m.red.Perfil.Ensenar = "ensayo-cerrado", perfil.Ensenar{Parte: 700, Meta: 1000}
	m.man = tipos.Manifiesto{V: 1, Fin: []int32{1, 106}, Prohibidas: []int32{0, 2, 105}, Motor: descarga.VersionMotor,
		Plantilla: tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}}
	x := &m.man.Modelo
	x.Archivo, x.Licencia, x.Sha256, x.Fuentes, x.Origen = "m.gguf", "MIT", strings.Repeat("0", 64), []string{"https://ejemplo.invalid/m.gguf"}, mentira.Origen
	b, _ := json.Marshal(m.man)
	m.red.Manifiesto = m.poner(b)
	b, _ = json.Marshal(tipos.Campana{V: 1, Nombre: "la de siempre", Tipo: "intentos", N: 1, Intentos: 4, MaxFichas: 512, Manifiesto: m.red.Manifiesto, Banco: m.poner([]byte(`{"id":"a","enunciado":"1+1"}` + "\n"))})
	m.red.Campana = m.poner(b)
	ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()))
	return m
}

// ella es una aspirante con un modelo que sabe enseñar este programa. pesos: el sha256 de los suyos; vacío, otros.
func (m *conAspirantes) ella(nombre, pesos string, tarjeta int) aspirantes.Aspirante {
	a := falsa.IA(nombre)
	x := map[string]any{}
	ok(m.t, json.Unmarshal([]byte(a.Manifiesto), &x))
	modelo := x["modelo"].(map[string]any)
	if modelo["origen"], modelo["archivo"] = mentira.Origen, nombre+".gguf"; pesos != "" {
		modelo["sha256"] = pesos
	}
	b, _ := json.Marshal(x)
	a.Manifiesto, a.Pide.Tarjeta = string(b), tarjeta
	_, err := aspirantes.Leer(a.Fichero())
	ok(m.t, err)
	m.poner(a.Fichero())
	return a
}

// nota aprobada de una semana. La de la IA de la red, si no se dice de quién.
func (m *conAspirantes) nota(de string, semana uint32, mejora, supera int64, sabe []byte, respaldo ...int64) notas.Nota {
	n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: semana, Carrera: strings.Repeat("1", 64), Apunte: strings.Repeat("2", 64), Despues: m.poner(sabe), Ronda: 9, Examen: strings.Repeat("4", 64),
		Donde: deFicheros + "/examen", Mejora: mejora, Aspirante: de, Supera: supera}
	if len(respaldo) > 0 {
		n.Respaldo = respaldo[0]
	}
	sha := m.poner(n.Fichero())
	a := Accion{V: 1, Red: n.Red, Nota: &Nota{semana, sha, notas.Direccion(deFicheros, sha, de)}, Motivo: "la nota", Caduca: time.Unix(m.ahora()+1000, 0).UTC()}
	m.fin[m.anunciar(a)] = 1 // hecha
	h, _ := hex.DecodeString(sha)
	ok(m.t, m.Aprobar(m.t.Context(), notas.ClaveDe(de, semana), [32]byte(h), a.Nota.Direccion))
	return n
}

func (m *conAspirantes) lista() vigencias.Lista {
	l, err := vigencias.Cargar(m.t.Context(), m.red, m, m.traer)
	ok(m.t, err)
	return l
}

func (m *conAspirantes) gana(paradas ...Vigencia) string {
	m.t.Helper()
	r, err := ElRelevo(m.t.Context(), Config{Red: m.red, Cadena: m, Traer: m.traer, Paradas: paradas}, m.lista())
	ok(m.t, err)
	if r == nil {
		return ""
	}
	return r.Ella.Nombre
}

func TestCuantoTieneQueMejorarLaDeLaRed(t *testing.T) {
	for _, x := range []struct {
		p perfil.Perfil
		n int64
	}{{perfil.Perfiles["definitivo"], 5000}, {perfil.Perfiles["local"], 1}, {perfil.Perfil{Nombre: "local", Ensenar: perfil.Ensenar{Minimo: 800}}, 800}} {
		if n := MinimoMejora(x.p); n != x.n {
			t.Errorf("en «%s» son %d milésimas", x.p.Nombre, n)
		}
	}
}

// Quién tiene que ocupar el sitio de la IA de la red: la que más la supera, con 5 puntos o más, que quepa en una tarjeta de 24 GB y, si es otro modelo, dos semanas seguidas.
func TestQueAspiranteGana(t *testing.T) {
	sabe, _ := mentira.Uno(1)
	pesos := strings.Repeat("0", 64) // los del modelo de la red
	for _, x := range []struct {
		que   string
		notas func(m *conAspirantes)
		gana  string
	}{
		{"no hay ninguna", func(m *conAspirantes) {}, ""},
		{"supera por poco", func(m *conAspirantes) { m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 4999, sabe) }, ""},
		{"supera lo justo", func(m *conAspirantes) { m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 5000, sabe) }, "una"},
		{"otro modelo, una sola semana", func(m *conAspirantes) { m.nota(m.ella("otro", "", 24).ID(), 1, 0, 9000, sabe) }, ""},
		{"otro modelo, y la de antes no llegaba", func(m *conAspirantes) {
			a := m.ella("otro", "", 24)
			m.nota(a.ID(), 0, 0, 4999, sabe)
			m.nota(a.ID(), 1, 0, 9000, sabe)
		}, ""},
		{"otro modelo, dos semanas", func(m *conAspirantes) {
			a := m.ella("otro", "", 24)
			m.nota(a.ID(), 0, 0, 5000, sabe)
			m.nota(a.ID(), 1, 0, 9000, sabe)
		}, "otro"},
		{"gana la que más supera", func(m *conAspirantes) {
			m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 7000, sabe)
			m.nota(m.ella("dos", pesos, 16).ID(), 1, 0, 7001, sabe)
			m.nota(m.ella("tres", pesos, 24).ID(), 1, 0, 6000, sabe)
		}, "dos"},
		{"copiar lo de otra no le quita el sitio", func(m *conAspirantes) { // lo aprendido es público: con enseñarle un poco más ya la supera. A la primera le enseñaron los de siempre
			m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 7000, sabe, 900)
			m.nota(m.ella("copia", pesos, 24).ID(), 1, 0, 9000, sabe, 899)
			m.nota(m.ella("sin nadie", pesos, 24).ID(), 1, 0, 30_000, sabe)
		}, "una"},
		{"el respaldo no basta si no la supera", func(m *conAspirantes) {
			m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 4999, sabe, 1_000_000)
			m.nota(m.ella("dos", pesos, 24).ID(), 1, 0, 5000, sabe, 1)
		}, "dos"},
		{"la que más supera no cabe en una tarjeta de 24", func(m *conAspirantes) {
			m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 7000, sabe)
			m.nota(m.ella("enorme", pesos, 48).ID(), 1, 0, 50_000, sabe)
		}, "una"},
		{"cuenta la última semana", func(m *conAspirantes) {
			m.nota(m.ella("una", pesos, 24).ID(), 1, 0, 20_000, sabe)
			m.nota(m.ella("dos", pesos, 24).ID(), 2, 0, 6000, sabe)
		}, "dos"},
	} {
		m := nuevoConAspirantes(t)
		x.notas(m)
		if g := m.gana(); g != x.gana {
			t.Errorf("%s: gana «%s» y tenía que ganar «%s»", x.que, g, x.gana)
		}
	}
	m := nuevoConAspirantes(t) // si empatan, la de menor nombre, que es su sha256
	a, b := m.ella("una", pesos, 24), m.ella("dos", pesos, 24)
	m.nota(a.ID(), 1, 0, 7000, sabe)
	m.nota(b.ID(), 1, 0, 7000, sabe)
	if g := m.gana(); (g == "una") != (a.ID() < b.ID()) {
		t.Error("empatadas, gana ", g)
	}
}

// Los puestos firman solos el paso a la que ha ganado, escrito como lo escribe el programa, y nada más. Con ella en su sitio, lo que se examinó contra la de antes ya no vale. Y si tres la paran, no vuelve sola.
func TestLosPuestosFirmanSolosElRelevo(t *testing.T) {
	m, ctx := nuevoConAspirantes(t), t.Context()
	sabe, _ := mentira.Uno(1)
	otro, _ := mentira.Uno(2)
	una, dos := m.ella("una", "", 24), m.ella("dos", strings.Repeat("0", 64), 24)
	m.nota(una.ID(), 0, 0, 6000, otro)
	m.nota(una.ID(), 1, 3000, 9000, sabe)
	m.nota(dos.ID(), 1, 7000, 8000, otro)
	tres := m.ella("tres", "", 24)
	m.nota(tres.ID(), 0, 0, 5500, otro)
	m.nota(tres.ID(), 1, 0, 5500, otro)
	m.nota("", 1, 30_000, 0, otro) // la propia red también ha mejorado, y mucho
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	caduca := m.ahora() + 4*m.red.Perfil.Dia
	redacta := func(a aspirantes.Aspirante, sabe []byte, cambia func(l vigencias.Lista, v *vigencias.Vigencia)) Accion {
		l := m.lista()
		x, err := mejoras.DeOtra(ctx, m.traer, l.Ultima(), a, sabe, deFicheros)
		ok(t, err)
		for _, b := range x.Ficheros {
			m.poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: l.Siguiente(), Desde: l.PrimeroDeSemana(l.PrimerTurno(caduca)), Trabajos: x.Trabajos}
		if cambia != nil {
			cambia(l, &v)
		}
		sha := m.poner(v.Fichero())
		return Accion{V: 1, Red: v.Red, Vigencia: &Vigencia{v.N, sha, deFicheros + "/" + sha}, Motivo: "el relevo", Caduca: time.Unix(caduca, 0).UTC()}
	}
	mesa := func(i int) *Mesa {
		p := m.mesa(i, t.TempDir())
		p.c.Red, p.c.Traer = m.red, m.traer
		p.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
			return carreras.Visto{Huella: huella}, nil
		}
		return p
	}
	por := func(p *Mesa, a Accion) string {
		_, err := p.Vuelta(ctx, Decisiones{MejorasSolas: true, Solas: []Accion{a}}, true)
		ok(t, err)
		if x := p.apunte(Texto(m.id(a))); x.Firma == "" {
			return x.PorQue
		}
		return ""
	}
	deLaRed := func() Accion { // lo que ha aprendido la propia red
		l := m.lista()
		x, err := mejoras.De(ctx, m.traer, l.Ultima(), otro, deFicheros)
		ok(t, err)
		for _, b := range x.Ficheros {
			m.poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(caduca), Trabajos: x.Trabajos}
		sha := m.poner(v.Fichero())
		return Accion{V: 1, Red: v.Red, Vigencia: &Vigencia{1, sha, deFicheros + "/" + sha}, Motivo: "la mejora", Caduca: time.Unix(caduca, 0).UTC()}
	}
	p := mesa(0)
	for _, x := range []struct {
		que  string
		a    Accion
		dice string
	}{
		{"la segunda", redacta(dos, otro, nil), "la supera más otra aspirante"},
		{"con otra cosa aprendida", redacta(una, otro, nil), "no lleva lo que había aprendido"},
		{"a media semana", redacta(una, sabe, func(l vigencias.Lista, v *vigencias.Vigencia) { v.Desde++ }), "primer turno de una semana"},
		{"una semana más tarde", redacta(una, sabe, func(l vigencias.Lista, v *vigencias.Vigencia) { v.Desde = l.PrimeroDeSemana(v.Desde + 1) }), "tiene que empezar en cuanto se pueda"},
		{"y que se pague el doble", redacta(una, sabe, func(_ vigencias.Lista, v *vigencias.Vigencia) { v.Trabajos[0].FactorMil = 2000 }), "cambia algo más que la IA"},
		{"sin decir a cuál se enseña desde entonces", redacta(una, sabe, func(_ vigencias.Lista, v *vigencias.Vigencia) { v.Trabajos[0].Aspirante = "" }), "cambia a la vez el modelo y lo aprendido"},
		{"lo que ha aprendido la red", deLaRed(), "la ha superado la aspirante"},
	} {
		if huella, err = aprendido.Huella(sabe); x.que == "lo que ha aprendido la red" { // eso sí era lo que había en su carrera
			huella, err = aprendido.Huella(otro)
		}
		ok(t, err)
		if d := por(p, x.a); !strings.Contains(d, x.dice) || d == "" {
			t.Errorf("%s: dice «%s» y se esperaba «%s»", x.que, d, x.dice)
		}
	}
	huella, err = aprendido.Huella(sabe)
	ok(t, err)
	buena := redacta(una, sabe, nil)
	if d := por(p, buena); d != "" {
		t.Fatal("no firma el relevo que toca: ", d)
	}
	// Sus registros no están, o dicen otra cosa.
	q := mesa(1)
	q.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
		return carreras.Visto{}, errors.New("no los tengo")
	}
	if d := por(q, buena); !strings.Contains(d, ErrSinRegistros.Error()) {
		t.Error("sin los registros de su carrera dice: ", d)
	}
	// Tres la paran: no vuelve sola, y le toca a la siguiente.
	parada := redacta(una, sabe, func(_ vigencias.Lista, v *vigencias.Vigencia) { v.Trabajos[0].FactorMil = 999 }) // otro fichero, con lo mismo aprendido
	m.fin[m.anunciar(parada)] = 0
	if d := por(mesa(2), buena); !strings.Contains(d, "la supera más otra aspirante, la "+dos.ID()[:12]) {
		t.Error("una que pararon tres vuelve sola: ", d)
	}
	if g := m.gana(*parada.Vigencia); g != "dos" {
		t.Error("parada la primera, gana ", g)
	}
	delete(m.fin, m.id(parada))
	ok(t, m.PonerHora(m.ahora()+m.red.Perfil.Dia))

	// Ya es ella: lo examinado contra la de antes no vale para echarla, ni ella compite consigo misma.
	h, _ := hex.DecodeString(buena.Vigencia.Sha256)
	ok(t, m.Aprobar(ctx, vigencias.Clave(1), [32]byte(h), buena.Vigencia.Direccion))
	v, err := vigencias.Leer(m.esta[buena.Vigencia.Sha256])
	ok(t, err)
	ok(t, m.PonerHora(m.lista().Inicio(v.Desde)+m.red.Perfil.Dia))
	l := m.lista()
	if l.Ultima().N != 1 || l.IA(l.Ultima()) != una.ID() {
		t.Fatal("no vale la vigencia del relevo: ", l.Ultima())
	}
	if g := m.gana(); g != "" {
		t.Error("con la nota de antes del cambio gana otra vez ", g)
	}
	e := uint32((m.lista().Inicio(v.Desde)-m.red.Contratos.Genesis)/m.red.Perfil.Epoca() + 1) // la segunda semana de la nueva
	m.nota(una.ID(), e, 0, 9000, otro)
	ok(t, m.PonerHora(m.ahora()+3*m.red.Perfil.Epoca()))
	if g := m.gana(); g != "" {
		t.Error("compite consigo misma: ", g)
	}
	m.nota(dos.ID(), e, 0, 9000, otro) // y otra vez es de otro modelo
	if g := m.gana(); g != "" {
		t.Error("a otro modelo se pasa con una sola semana: ", g)
	}
	m.nota(dos.ID(), e+1, 0, 5500, otro)
	if g := m.gana(); g != "dos" {
		t.Error("con dos semanas buenas contra la nueva gana ", g)
	}
}

// Una red que mejora cada semana no puede tapar a otra IA que es mejor: la supera dos semanas seguidas, y la releva aunque entre un examen y otro la red haya pasado a usar lo que aprendió.
func TestAunqueLaRedMejoreLaRelevaUnaMejor(t *testing.T) {
	uno, _ := mentira.Uno(1)
	dos, _ := mentira.Uno(2)
	suyo, _ := mentira.Uno(3)
	for _, x := range []struct {
		que     string
		notas   func(m *conAspirantes, ella string)
		adopta  []byte // lo que ha pasado a usar la red después de abrirse el segundo examen
		releva  bool
		semanas uint32
	}{
		{"la supera las dos semanas, y la red usa ya lo de la primera", func(m *conAspirantes, ella string) {
			m.nota(ella, 1, 0, 9000, suyo)
			m.nota(ella, 2, 0, 8000, suyo)
		}, uno, true, 2},
		{"y la red usa ya lo de la segunda", func(m *conAspirantes, ella string) {
			m.nota(ella, 1, 0, 9000, suyo)
			m.nota(ella, 2, 0, 8000, suyo)
		}, dos, true, 2},
		{"solo la superó la segunda", func(m *conAspirantes, ella string) {
			m.nota(ella, 1, 0, 4000, suyo)
			m.nota(ella, 2, 0, 8000, suyo)
		}, uno, false, 0},
		{"la superó dos semanas, pero la red ha aprendido y en la última ya no", func(m *conAspirantes, ella string) {
			m.nota(ella, 0, 0, 9000, suyo)
			m.nota(ella, 1, 0, 9000, suyo)
			m.nota(ella, 2, 0, 1000, suyo)
		}, uno, false, 0},
	} {
		m := nuevoConAspirantes(t)
		ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()+2*m.red.Perfil.Dia)) // ya se ha abierto el examen de la semana 2: en él contestó la red de antes
		m.nota("", 1, 6000, 0, uno)
		m.nota("", 2, 12_000, 0, dos) // sigue aprendiendo, y se la compara todavía con la de antes
		ella := m.ella("mejor", "", 24)
		x.notas(m, ella.ID())
		l := m.lista()
		h, err := mejoras.De(t.Context(), m.traer, l.Ultima(), x.adopta, deFicheros)
		ok(t, err)
		for _, b := range h.Ficheros {
			m.poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(m.ahora()), Trabajos: h.Trabajos}
		sha, _ := hex.DecodeString(m.poner(v.Fichero()))
		ok(t, m.Aprobar(t.Context(), vigencias.Clave(1), [32]byte(sha), deFicheros+"/"+hex.EncodeToString(sha)))
		r, err := ElRelevo(t.Context(), Config{Red: m.red, Cadena: m, Traer: m.traer}, m.lista())
		ok(t, err)
		if (r != nil) != x.releva || r != nil && (r.Ella.Nombre != "mejor" || r.Nota.Semana != x.semanas) {
			t.Errorf("%s: la releva: %v", x.que, r != nil)
		}
	}
}

// Lo que cuenta es superar a la IA que usa ahora la red. Si entre medias ha pasado a usar lo que aprendió otra semana, el examen de antes ya no lo dice. Si es lo que aprendió esa misma semana, sí: también se la
// comparó con eso.
func TestLoExaminadoContraOtraNoVale(t *testing.T) {
	uno, _ := mentira.Uno(1)
	dos, _ := mentira.Uno(2)
	suyo, _ := mentira.Uno(3)
	for _, x := range []struct {
		que   string
		usa   []byte
		seman uint32
		gana  string
	}{{"lo de esa semana", uno, 1, "una"}, {"lo de la siguiente", dos, 2, ""}} {
		m := nuevoConAspirantes(t)
		m.nota(m.ella("una", strings.Repeat("0", 64), 24).ID(), 1, 0, 9000, suyo)
		m.nota("", 1, 6000, 0, uno)
		m.nota("", 2, 7000, 0, dos)
		if g := m.gana(); g != "una" {
			t.Fatal("antes de cambiar nada gana ", g)
		}
		l := m.lista()
		h, err := mejoras.De(t.Context(), m.traer, l.Ultima(), x.usa, deFicheros)
		ok(t, err)
		for _, b := range h.Ficheros {
			m.poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(m.ahora()), Trabajos: h.Trabajos}
		sha, _ := hex.DecodeString(m.poner(v.Fichero()))
		ok(t, m.Aprobar(t.Context(), vigencias.Clave(1), [32]byte(sha), deFicheros+"/"+hex.EncodeToString(sha)))
		if g := m.gana(); g != x.gana {
			t.Errorf("si la red ya usa %s, gana «%s» y tenía que ganar «%s»", x.que, g, x.gana)
		}
	}
}

// Ataque: si la gente se va a enseñar a una aspirante, a la IA de la red le enseñan, y la examinan, cuatro cuentas. Con eso cobran lo que digan sus registros, pero no cambian ellas solas lo que usa la red.
func TestConPocaGenteLaRedNoCambiaSola(t *testing.T) {
	m, ctx := nuevoConAspirantes(t), t.Context()
	sabe, _ := mentira.Uno(1)
	m.nota("", 1, 30_000, 0, sabe)
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	l := m.lista()
	x, err := mejoras.De(ctx, m.traer, l.Ultima(), sabe, deFicheros)
	ok(t, err)
	for _, b := range x.Ficheros {
		m.poner(b)
	}
	caduca := m.ahora() + 4*m.red.Perfil.Dia
	v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(caduca), Trabajos: x.Trabajos}
	sha := m.poner(v.Fichero())
	a := Accion{V: 1, Red: v.Red, Vigencia: &Vigencia{1, sha, deFicheros + "/" + sha}, Motivo: "la mejora", Caduca: time.Unix(caduca, 0).UTC()}
	noSe := errors.New("todavía no tengo sus registros")
	for i, y := range []struct {
		basta error
		solo  bool // nadie lo ha permitido
		firma bool
	}{{nil, true, true}, {ErrPocaGente, true, false}, {noSe, true, false}, {ErrPocaGente, false, true}} {
		p := m.mesa(i, t.TempDir())
		p.c.Red, p.c.Traer = m.red, m.traer
		p.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
			return carreras.Visto{Huella: huella}, nil
		}
		p.c.Basta = func(_ context.Context, e uint32) error {
			if e != 1 {
				t.Errorf("pregunta por la semana %d", e)
			}
			return y.basta
		}
		d := Decisiones{MejorasSolas: true, Solas: []Accion{a}}
		if !y.solo {
			d = Decisiones{Permitidas: []json.RawMessage{a.Fichero()}}
		}
		_, err := p.Vuelta(ctx, d, true)
		ok(t, err)
		if z := p.apunte(Texto(m.id(a))); (z.Firma != "") != y.firma || !y.firma && !strings.Contains(z.PorQue, y.basta.Error()) {
			t.Errorf("caso %d: firma %v, y dice «%s»", i, z.Firma != "", z.PorQue)
		}
	}
}

// Los siete días de aviso duran lo que una semana, así que mientras corren siempre se aprueba la nota de la siguiente. Un puesto que no firmó el relevo y lo mira entonces, porque se ha reiniciado o estaba apagado, lo juzga
// con lo que se sabía al anunciarlo. Con lo de ahora vería que ha aprendido algo más, o que gana otra, y lo vetaría: con tres así, esa aspirante ya no volvería nunca sola.
func TestLaNotaSiguienteNoTumbaLoYaAnunciado(t *testing.T) {
	ctx := t.Context()
	sabe, _ := mentira.Uno(1)
	otro, _ := mentira.Uno(2)
	nuevo, _ := mentira.Uno(3)
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	for _, x := range []struct {
		que     string
		deLaRed bool                                    // no es un relevo: la red pasa a usar lo que ha aprendido ella
		antes   func(m *conAspirantes, una, dos string) // lo que ya se sabía al anunciarlo
		despues func(m *conAspirantes, una, dos string) // y lo que se aprueba con el aviso corriendo
		buena   bool
	}{
		{"no se aprueba nada", false, nil, nil, true},
		{"ella ha aprendido más", false, nil, func(m *conAspirantes, una, _ string) { m.nota(una, 2, 0, 9500, nuevo) }, true},
		{"gana otra", false, nil, func(m *conAspirantes, _, dos string) { m.nota(dos, 2, 0, 20_000, nuevo) }, true},
		{"ya ganaba otra", false, func(m *conAspirantes, _, dos string) { m.nota(dos, 1, 0, 20_000, nuevo) }, nil, false},
		{"la red ha mejorado, y la nota de una aspirante de esa semana llega después", true, nil, func(m *conAspirantes, _, dos string) { m.nota(dos, 1, 0, 20_000, nuevo) }, true},
		{"la red ha mejorado, y ya la superaba una aspirante", true, func(m *conAspirantes, _, dos string) { m.nota(dos, 1, 0, 20_000, nuevo) }, nil, false},
	} {
		m := nuevoConAspirantes(t)
		una, dos := m.ella("una", "", 24), m.ella("dos", strings.Repeat("0", 64), 24)
		if x.deLaRed {
			m.nota("", 1, 9000, 0, sabe)
		} else {
			m.nota(una.ID(), 0, 0, 6000, otro)
			m.nota(una.ID(), 1, 0, 9000, sabe)
		}
		if x.antes != nil {
			x.antes(m, una.ID(), dos.ID())
		}
		caduca := m.ahora() + 4*m.red.Perfil.Dia
		l := m.lista()
		h, err := mejoras.DeOtra(ctx, m.traer, l.Ultima(), una, sabe, deFicheros)
		desde := l.PrimeroDeSemana(l.PrimerTurno(caduca))
		if x.deLaRed {
			h, err = mejoras.De(ctx, m.traer, l.Ultima(), sabe, deFicheros)
			desde = l.PrimerTurno(caduca)
		}
		ok(t, err)
		for _, b := range h.Ficheros {
			m.poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: desde, Trabajos: h.Trabajos}
		sha := m.poner(v.Fichero())
		m.anunciar(Accion{V: 1, Red: v.Red, Vigencia: &Vigencia{1, sha, deFicheros + "/" + sha}, Motivo: "el cambio", Caduca: time.Unix(caduca, 0).UTC()})
		ok(t, m.PonerHora(m.ahora()+5*m.red.Perfil.Dia))
		if x.despues != nil {
			x.despues(m, una.ID(), dos.ID())
		}
		p := m.mesa(7, t.TempDir()) // recién encendido: no recuerda nada
		p.c.Red, p.c.Traer = m.red, m.traer
		p.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
			return carreras.Visto{Huella: huella}, nil
		}
		vetadas := 0
		for range 2 {
			r, err := p.Vuelta(ctx, Decisiones{MejorasSolas: true}, true)
			ok(t, err)
			vetadas = len(r.Vetadas)
			ok(t, m.PonerHora(m.ahora()+m.red.Perfil.Dia+1))
		}
		if (vetadas == 0) != x.buena {
			t.Errorf("%s: la veta: %v", x.que, vetadas > 0)
		}
	}
}

// Mientras corre el aviso de una mejora, cada puesto escribe otra vez la misma, con la fecha de la ronda siguiente. Ninguno la puede firmar, y no tiene que salir en la lista de decisiones como si le faltaran firmas.
func TestConUnaAnunciadaNoSaleLaDeLaRondaSiguiente(t *testing.T) {
	m, ctx := nuevoConAspirantes(t), t.Context()
	sabe, _ := mentira.Uno(1)
	m.nota("", 1, 30_000, 0, sabe)
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	l := m.lista()
	x, err := mejoras.De(ctx, m.traer, l.Ultima(), sabe, deFicheros)
	ok(t, err)
	for _, b := range x.Ficheros {
		m.poner(b)
	}
	deLaRonda := func(n int64) Accion {
		caduca := m.ahora() + 4*n*m.red.Perfil.Dia
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(caduca), Trabajos: x.Trabajos}
		sha := m.poner(v.Fichero())
		return Accion{V: 1, Red: v.Red, Vigencia: &Vigencia{1, sha, deFicheros + "/" + sha}, Motivo: "la mejora", Caduca: time.Unix(caduca, 0).UTC()}
	}
	una, siguiente := deLaRonda(1), deLaRonda(2)
	p := m.mesa(0, t.TempDir())
	p.c.Red, p.c.Traer = m.red, m.traer
	p.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
		return carreras.Visto{Huella: huella}, nil
	}
	sale := func() bool {
		_, err := p.Vuelta(ctx, Decisiones{MejorasSolas: true, Solas: []Accion{siguiente}}, true)
		ok(t, err)
		return slices.ContainsFunc(p.Apuntes(), func(y Apunte) bool { return y.ID == Texto(m.id(siguiente)) })
	}
	id := m.anunciar(una)
	if sale() {
		t.Error("con una anunciada enseña también la de la ronda siguiente")
	}
	m.fin[id] = 0 // la paran: ya no se pisan, y se vuelve a mirar
	if !sale() {
		t.Error("sin ninguna anunciada no dice qué pasa con la que toca")
	}
}

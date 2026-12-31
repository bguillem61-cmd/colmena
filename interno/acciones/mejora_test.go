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
	"colmena/interno/carreras"
	"colmena/interno/descarga"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// Al modelo de todos solo se le suma lo que ha enseñado la red: con nota aprobada que diga que mejora lo de ahora, y con el fichero del motor igual, byte a byte, que el que
// sale de lo aprendido.
func TestSoloSeSumaLoQueHaAprendidoLaRed(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	sabe, motor := mentira.Uno(1)
	otro, otroMotor := mentira.Uno(2)
	const carpeta = "https://red.ejemplo.org/vigencias/1/"
	esta := map[string][]byte{}
	poner := func(b []byte) string { esta[sobre.ID(b)] = b; return sobre.ID(b) }
	for _, b := range [][]byte{sabe, motor, otro, otroMotor} {
		poner(b)
	}
	base := tipos.Manifiesto{V: 1}
	base.Modelo.Archivo, base.Modelo.Sha256, base.Modelo.Origen = "modelo.gguf", strings.Repeat("a", 64), mentira.Origen
	con := func(f func(*tipos.Manifiesto)) tipos.Manifiesto {
		x := base
		x.Parche = &tipos.Parche{Tipo: "lora", Archivo: "red-1.gguf", Etiqueta: "experimental", Bytes: int64(len(motor)), Sha256: sobre.ID(motor), Escala: "1.0", Fuentes: []string{"https://caida.ejemplo.org/x", carpeta + sobre.ID(motor)}, Aprendido: sobre.ID(sabe)}
		if f != nil {
			f(&x)
		}
		return x
	}
	traer := func(_ context.Context, sha, donde string) ([]byte, error) {
		if b, hay := esta[sha]; hay && (donde == "" || donde == carpeta+sha || donde == carpeta+"nota.json") {
			return b, nil
		}
		return nil, errors.New("no está")
	}
	campana := func(x tipos.Manifiesto, f func(map[string]any)) string {
		b, _ := json.Marshal(x)
		c := map[string]any{"v": 1, "nombre": "la de siempre", "manifiesto": poner(b), "intentos": 2}
		if f != nil {
			f(c)
		}
		b, _ = json.Marshal(c)
		return poner(b)
	}
	trabajo := func(x tipos.Manifiesto, f func(map[string]any)) vigencias.Trabajo {
		b, _ := json.Marshal(x)
		return vigencias.Trabajo{Tipo: vigencias.Intentos, Campana: campana(x, f), Manifiesto: poner(b), FactorMil: 1000}
	}
	deAhora := func(x tipos.Manifiesto) vigencias.Lista {
		y := trabajo(x, nil)
		m.red.Manifiesto, m.red.Campana = y.Manifiesto, y.Campana
		l, err := vigencias.Cargar(ctx, m.red, m, traer)
		ok(t, err)
		return l
	}
	c := Config{Red: m.red, Cadena: m, Traer: traer}
	c.Red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}
	var cambia func(map[string]any)
	mira := func(que string, l vigencias.Lista, x tipos.Manifiesto, dice string) {
		t.Helper()
		err := RevisarMejora(ctx, c, l, vigencias.Vigencia{Trabajos: []vigencias.Trabajo{trabajo(x, cambia)}}, x)
		if dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Errorf("%s: %v", que, err)
		}
	}
	l := deAhora(base)
	c.Red.Perfil.Ensenar.Parte = 0
	mira("si no se paga por enseñar, no se mira", l, con(func(x *tipos.Manifiesto) { x.Parche.Aprendido = "" }), "")
	c.Red.Perfil.Ensenar.Parte = 700
	mira("sin nada aprendido", l, base, "")
	mira("sin nota", l, con(nil), "eso no lo ha examinado nadie")

	aprobar := func(semana uint32, sha, antes string, mejora int64) {
		n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: semana, Carrera: strings.Repeat("1", 64), Apunte: strings.Repeat("2", 64), Antes: antes, Despues: sha, Ronda: 9, Examen: strings.Repeat("4", 64), Donde: carpeta + "examen.tar.gz", Mejora: mejora}
		h, _ := hex.DecodeString(poner(n.Fichero()))
		ok(t, m.Aprobar(ctx, notas.Clave(semana), [32]byte(h), carpeta+"nota.json"))
	}
	ok(t, m.PonerHora(m.red.Contratos.Genesis+4*m.red.Perfil.Epoca()+m.red.Perfil.Dia))
	aprobar(1, sobre.ID(sabe), "", 4210)
	mira("la buena", l, con(nil), "")
	// Dos números de una misma matriz, cambiados de sitio: están todos, pero no es lo que se aprendió.
	mezclado := slices.Clone(motor)
	i := len(mezclado) - 96
	for mezclado[i] == mezclado[i+2] && mezclado[i+1] == mezclado[i+3] {
		i -= 2
	}
	mezclado[i], mezclado[i+1], mezclado[i+2], mezclado[i+3] = mezclado[i+2], mezclado[i+3], mezclado[i], mezclado[i+1]
	poner(mezclado)
	if err := aprendido.Iguales(sabe, mezclado); err != nil {
		t.Fatal("la trampa de los números cambiados de sitio no prueba nada: ", err)
	}
	cambiado := slices.Clone(motor)
	cambiado[len(cambiado)-96] ^= 1
	poner(cambiado)
	este := func(b []byte) func(*tipos.Manifiesto) {
		return func(x *tipos.Manifiesto) {
			x.Parche.Sha256, x.Parche.Fuentes, x.Parche.Bytes = sobre.ID(b), []string{carpeta + sobre.ID(b)}, int64(len(b))
		}
	}
	for que, x := range map[string]struct {
		f    func(*tipos.Manifiesto)
		dice string
	}{
		"no dice de qué salió":             {func(x *tipos.Manifiesto) { x.Parche.Aprendido = "" }, "no dice de qué fichero salió"},
		"otra cosa que no se examinó":      {func(x *tipos.Manifiesto) { x.Parche.Aprendido = sobre.ID(otro) }, "eso no lo ha examinado nadie"},
		"el motor abriría otros números":   {este(otroMotor), "no lleva justo lo que se aprendió"},
		"un solo bit cambiado":             {este(cambiado), "no lleva justo lo que se aprendió"},
		"dos números cambiados de sitio":   {este(mezclado), "no lleva justo lo que se aprendió"},
		"con el doble de fuerza":           {func(x *tipos.Manifiesto) { x.Parche.Escala = "2.0" }, "se suma tal cual"},
		"de otra clase":                    {func(x *tipos.Manifiesto) { x.Parche.Tipo = "vector" }, "se suma tal cual"},
		"miente en lo que ocupa":           {func(x *tipos.Manifiesto) { x.Parche.Bytes++ }, "no lleva justo lo que se aprendió"},
		"se llama como el modelo":          {func(x *tipos.Manifiesto) { x.Parche.Archivo = "Modelo.gguf" }, "no se puede llamar"},
		"un nombre que no es de fichero":   {func(x *tipos.Manifiesto) { x.Parche.Archivo = "../red.gguf" }, "no se puede llamar"},
		"cambia también el modelo":         {func(x *tipos.Manifiesto) { x.Modelo.Sha256 = strings.Repeat("b", 64) }, "cambia a la vez el modelo y lo aprendido"},
		"un modelo que no se sabe enseñar": {func(x *tipos.Manifiesto) { x.Modelo.Origen = "https://otro.ejemplo/modelo" }, "no sabe pasar al motor"},
	} {
		mira(que, l, con(x.f), x.dice)
	}
	delete(esta, sobre.ID(motor))
	mira("el fichero del motor no se puede bajar", l, con(nil), "no consigo el fichero del motor")
	poner(motor)
	delete(esta, sobre.ID(sabe))
	mira("lo aprendido no se puede bajar", l, con(nil), "no consigo lo aprendido")
	poner(sabe)

	// Lo que dicen los registros de la carrera. A quien lo permite una persona le basta con que no digan otra cosa: se borran un mes después de pagarla.
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	visto, noEsta := carreras.Visto{Huella: huella}, error(nil)
	c.Paso = func(_ context.Context, carrera, apunte string) (carreras.Visto, error) {
		if carrera != strings.Repeat("1", 64) || apunte != strings.Repeat("2", 64) {
			t.Error("pregunta por otro paso", carrera, apunte)
		}
		return visto, noEsta
	}
	mira("y sale en los registros", l, con(nil), "")
	c.Solo = true
	mira("sin que lo permita nadie", l, con(nil), "")
	for que, f := range map[string]func(map[string]any){"los ejercicios": func(c map[string]any) { c["intentos"] = 9 }, "la campaña lleva algo de más": func(c map[string]any) { c["Intentos"] = 2 }} {
		cambia = f
		mira("sin que lo permita nadie, cambian también "+que, l, con(nil), "cambia algo más que lo aprendido")
		c.Solo = false
		mira("si lo permite una persona, puede cambiar "+que, l, con(nil), "")
		c.Solo = true
	}
	cambia = nil
	mira("sin que lo permita nadie, cambia el muestreo", l, con(func(x *tipos.Manifiesto) { x.Muestreo.TMil = 5000 }), "cambia algo más que lo aprendido")
	mira("sin que lo permita nadie, elige cómo se llama el fichero", l, con(func(x *tipos.Manifiesto) { x.Parche.Archivo = "otra-cosa.gguf" }), "se tiene que llamar «red-1.gguf»")
	mira("y con qué etiqueta sale", l, con(func(x *tipos.Manifiesto) { x.Parche.Etiqueta = "L3" }), "se tiene que llamar «red-1.gguf»")
	noEsta = errors.New("los tengo, y aún no los he comprobado")
	mira("sin los registros comprobados, solo no firma", l, con(nil), "todavía no los ha comprobado")
	c.Solo = false
	mira("si lo permite una persona, que falten no es motivo", l, con(nil), "")
	visto.Huella, noEsta = strings.Repeat("9", 64), nil
	mira("los registros dicen otra cosa", l, con(nil), "no es lo que había aprendido esa carrera")
	visto.Huella = huella

	// Lo siguiente que se aprenda va encima de lo de ahora, y con otro nombre. Seguir con lo mismo no hay que examinarlo otra vez.
	deOtro := func(x *tipos.Manifiesto) { este(otroMotor)(x); x.Parche.Aprendido = sobre.ID(otro) }
	l = deAhora(con(deOtro))
	mira("sigue lo mismo", l, con(deOtro), "")
	mira("esa nota se midió contra lo que se usaba antes", l, con(func(x *tipos.Manifiesto) { x.Parche.Archivo = "red-3.gguf" }), "dice que mejora otra cosa")
	aprobar(2, sobre.ID(sabe), sobre.ID(otro), 1500)
	mira("se llama igual que lo de ahora", l, con(nil), "se llama igual que lo de ahora")
	mira("con otro nombre", l, con(func(x *tipos.Manifiesto) { x.Parche.Archivo = "red-3.gguf" }), "")
	// Una nota que dice que no mejora no basta.
	aprobar(3, sobre.ID(otro), "", 0)
	l = deAhora(base)
	mira("no mejora", l, con(deOtro), "el modelo no mejora")
}

// Con ese ajuste, un puesto firma sin que nadie se lo permita una mejora que lo cumple todo, y no para la que hayan anunciado otros. Las demás, como siempre: ni las firma ni
// las deja pasar.
func TestLosPuestosFirmanSolosLaMejoraQueLoCumpleTodo(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	m.red.Perfil.Nombre, m.red.Perfil.Ensenar = "ensayo-cerrado", perfil.Ensenar{Parte: 700, Meta: 1000}
	esta := map[string][]byte{}
	poner := func(v any) string {
		b, es := v.([]byte)
		if !es {
			b, _ = json.Marshal(v)
		}
		esta[sobre.ID(b)] = b
		return sobre.ID(b)
	}
	const donde = "https://red.ejemplo.org/v1/ficheros"
	traer := func(_ context.Context, sha, u string) ([]byte, error) {
		if b, hay := esta[sha]; hay && (u == "" || u == donde+"/"+sha) {
			return b, nil
		}
		return nil, errors.New("no está")
	}
	man := tipos.Manifiesto{V: 1, Fin: []int32{1, 106}, Prohibidas: []int32{0, 2, 105}, Motor: descarga.VersionMotor,
		Plantilla: tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}}
	man.Modelo.Archivo, man.Modelo.Licencia, man.Modelo.Sha256, man.Modelo.Fuentes, man.Modelo.Origen = "m.gguf", "MIT", strings.Repeat("0", 64), []string{"https://ejemplo.invalid/m.gguf"}, mentira.Origen
	m.red.Manifiesto = poner(man)
	m.red.Campana = poner(tipos.Campana{V: 1, Nombre: "la de siempre", Tipo: "intentos", N: 1, Intentos: 4, MaxFichas: 512, Manifiesto: m.red.Manifiesto, Banco: poner([]byte(`{"id":"a","enunciado":"1+1"}` + "\n"))})
	sabe, _ := mentira.Uno(1)
	otro, _ := mentira.Uno(2)
	ok(t, m.PonerHora(m.red.Contratos.Genesis+3*m.red.Perfil.Epoca()))
	n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: 1, Carrera: strings.Repeat("1", 64), Apunte: strings.Repeat("2", 64), Despues: sobre.ID(sabe), Ronda: 9, Examen: strings.Repeat("4", 64), Donde: "https://caida.ejemplo.org/examen", Mejora: 2100}
	h, _ := hex.DecodeString(poner(n.Fichero()))
	ok(t, m.Aprobar(ctx, notas.Clave(1), [32]byte(h), "https://caida.ejemplo.org/nota.json"))
	l, err := vigencias.Cargar(ctx, m.red, m, traer)
	ok(t, err)
	caduca := m.ahora() + 4*m.red.Perfil.Dia
	redactar := func(motivo string, sabe []byte, cambia func(*vigencias.Vigencia)) Accion {
		x, err := mejoras.De(ctx, traer, l.Ultima(), sabe, donde)
		ok(t, err)
		for _, b := range x.Ficheros {
			poner(b)
		}
		v := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(caduca), Trabajos: x.Trabajos}
		if cambia != nil {
			cambia(&v)
		}
		sha := poner(v.Fichero())
		return Accion{V: 1, Red: m.red.Contratos.Liquidador, Vigencia: &Vigencia{1, sha, donde + "/" + sha}, Motivo: motivo, Caduca: time.Unix(caduca, 0).UTC()}
	}
	buena := redactar("lo aprendido", sabe, nil)
	muyTarde := redactar("lo aprendido, dentro de un mes", sabe, func(v *vigencias.Vigencia) { v.Desde = l.TurnoDesde(caduca + 30*m.red.Perfil.Dia) })
	conOtroFactor := redactar("lo aprendido, y que se pague el doble", sabe, func(v *vigencias.Vigencia) { v.Trabajos[0].FactorMil = 2000 })
	sinNota := redactar("lo que no ha examinado nadie", otro, nil)
	huella, err := aprendido.Huella(sabe)
	ok(t, err)
	mesa := func(i int) *Mesa {
		p := m.mesa(i, t.TempDir())
		p.c.Red, p.c.Traer = m.red, traer
		p.c.Paso = func(context.Context, string, string) (carreras.Visto, error) {
			return carreras.Visto{Huella: huella}, nil
		}
		return p
	}
	solas := func(l ...Accion) Decisiones { return Decisiones{MejorasSolas: true, Solas: l} }
	firma := func(p *Mesa, a Accion) bool { return p.apunte(Texto(m.id(a))).Firma != "" }

	p := mesa(0)
	var avisos []string
	p.c.NoFirma = func(id, que string, porque error) { avisos = append(avisos, id+" "+que+": "+porque.Error()) }
	_, err = p.Vuelta(ctx, solas(conOtroFactor, sinNota, muyTarde), true)
	ok(t, err)
	clear(p.reintent) // que lo intente otra vez ya
	_, err = p.Vuelta(ctx, solas(conOtroFactor, sinNota, muyTarde), true)
	ok(t, err)
	if len(avisos) != 3 || !strings.Contains(strings.Join(avisos, "\n"), "eso no lo ha examinado nadie") {
		t.Errorf("de cada una se avisa una vez, con su motivo: %q", avisos)
	}
	if firma(p, conOtroFactor) || firma(p, sinNota) || firma(p, muyTarde) {
		t.Fatal("firma sola algo que no cumple")
	}
	for a, dice := range map[*Accion]string{&conOtroFactor: "cambia también lo que vale cada trabajo", &sinNota: "eso no lo ha examinado nadie", &muyTarde: "tiene que empezar en cuanto se pueda"} {
		if x := p.apunte(Texto(m.id(*a))); !strings.Contains(x.PorQue, dice) {
			t.Errorf("no dice por qué no la firma: %q", x.PorQue)
		}
	}
	_, err = p.Vuelta(ctx, solas(buena), true)
	ok(t, err)
	if !firma(p, buena) {
		t.Fatal("no firma sola la que lo cumple todo: ", p.apunte(Texto(m.id(buena))).PorQue)
	}
	// Lo que ya vetaron tres puestos no vuelve sin que lo permita una persona: ni para confirmarlo con ocho firmas, ni redactado otra vez con otra fecha y otro motivo.
	w := mesa(4)
	trasVeto := buena
	trasVeto.TrasVeto = true
	_, err = w.Vuelta(ctx, solas(trasVeto), true)
	ok(t, err)
	if x := w.apunte(Texto(m.id(trasVeto))); x.Firma != "" || !strings.Contains(x.PorQue, "lo tiene que permitir una persona") {
		t.Errorf("tras un veto: firma %q, y dice %q", x.Firma, x.PorQue)
	}
	parada := redactar("lo aprendido, la primera vez", sabe, func(v *vigencias.Vigencia) { v.Desde++ })
	m.fin[m.anunciar(parada)] = 0
	_, err = w.Vuelta(ctx, solas(buena), true)
	ok(t, err)
	if x := w.apunte(Texto(m.id(buena))); x.Firma != "" || !strings.Contains(x.PorQue, "tres puestos ya pararon esta mejora") {
		t.Errorf("una que ya se vetó: firma %q, y dice %q", x.Firma, x.PorQue)
	}
	// Aunque no sea lo mismo, si por el camino pasó por lo que vetaron. Si no se puede ver por dónde pasó, tampoco: que decida una persona.
	w2 := mesa(5)
	suma := func(huella string) func(context.Context, Vigencia) (string, string, error) {
		return func(context.Context, Vigencia) (string, string, error) { return strings.Repeat("d", 64), huella, nil }
	}
	for _, x := range []struct {
		que, vetada string
		pasa        []string
		err         error
		firma       bool
		dice        string
	}{
		{"partió de lo vetado", "h1", []string{"h3", "h2", "h1", "h0"}, nil, false, "tres puestos ya pararon"},
		{"faltan registros", "h1", []string{"h3"}, errors.New("no los tengo"), false, "no puedo ver si se aprendió partiendo"},
		{"no tiene que ver", "h9", []string{"h3", "h2"}, nil, true, ""},
	} {
		w2.c.Suma = suma(x.vetada)
		w2.c.Atras = func(_ context.Context, _, _ string, f func(string) bool) error {
			for _, h := range x.pasa {
				if !f(h) {
					return nil
				}
			}
			return x.err
		}
		w2.reintent = map[string]intento{}
		_, err = w2.Vuelta(ctx, solas(buena), true)
		ok(t, err)
		if y := w2.apunte(Texto(m.id(buena))); (y.Firma != "") != x.firma || !strings.Contains(y.PorQue, x.dice) {
			t.Errorf("%s: firma %q, y dice %q", x.que, y.Firma, y.PorQue)
		}
	}
	w.reintent = map[string]intento{}
	_, err = w.Vuelta(ctx, Decisiones{MejorasSolas: true, Permitidas: crudas(buena)}, true)
	ok(t, err)
	if !firma(w, buena) {
		t.Error("no la firma aunque la permita su dueño: ", w.apunte(Texto(m.id(buena))).PorQue)
	}
	// Quien lleva el servidor puede permitir a mano una que no cumple, pero lo tiene que decir. Con solo permitirla no basta.
	q := mesa(1)
	_, err = q.Vuelta(ctx, Decisiones{Permitidas: crudas(sinNota)}, true)
	ok(t, err)
	if firma(q, sinNota) {
		t.Fatal("firma una mejora sin nota solo porque se la permiten")
	}
	q.reintent = map[string]intento{}
	_, err = q.Vuelta(ctx, Decisiones{Permitidas: crudas(sinNota), AunqueNoCumpla: []string{Texto(m.id(sinNota))}}, true)
	ok(t, err)
	if !firma(q, sinNota) {
		t.Fatal("no firma la que su dueño quiere aunque no cumpla: ", q.apunte(Texto(m.id(sinNota))).PorQue)
	}
	// Anunciadas por otros puestos: quien tiene el ajuste deja pasar la que cumple, y todos vetan lo demás un DIA después de verlo.
	delete(m.fin, m.id(parada)) // como si no se hubiera vetado: sigue en pie, y también cumple
	m.anunciar(buena)
	m.anunciar(sinNota)
	con, sin := mesa(2), mesa(3)
	for range 2 {
		_, err = con.Vuelta(ctx, solas(), true)
		ok(t, err)
		_, err = sin.Vuelta(ctx, Decisiones{}, true)
		ok(t, err)
		ok(t, m.PonerHora(m.ahora()+m.red.Perfil.Dia+1))
	}
	veta := func(p *Mesa, a Accion) bool { return p.apunte(Texto(m.id(a))).Veto != "" }
	if veta(con, buena) || !veta(con, sinNota) || !veta(sin, buena) || !veta(sin, sinNota) {
		t.Errorf("con el ajuste: %v y %v; sin él: %v y %v", veta(con, buena), veta(con, sinNota), veta(sin, buena), veta(sin, sinNota))
	}
}

// cerrada es una cadena en la que ya se han pagado las semanas de antes de hasta.
type cerrada struct {
	Cadena
	ahora int64
	hasta uint32
}

func (c cerrada) Ahora(context.Context) (int64, error)         { return c.ahora, nil }
func (c cerrada) ProximaEpoca(context.Context) (uint32, error) { return c.hasta, nil }

// Que nadie dé ya la nota de una semana cerrada no impide mirar las demás. La de una sin cerrar sí hace falta: de ella depende lo que se paga.
func TestUnaNotaPerdidaDeUnaSemanaCerradaNoParaNada(t *testing.T) {
	m := nuevoMundo(t)
	red := m.red
	con := Config{Red: red, DeLaSemana: func(_ context.Context, e uint32) (*notas.Aprobada, error) {
		switch e {
		case 3:
			return nil, notas.ErrSinFichero
		case 1:
			return &notas.Aprobada{Nota: notas.Nota{Semana: 1, Despues: "lo que se busca"}}, nil
		}
		return nil, nil
	}}
	busca := func(cerradas uint32, que string) (*notas.Aprobada, error) {
		con.Cadena = cerrada{ahora: red.Contratos.Genesis + 5*red.Perfil.Epoca() + 1, hasta: cerradas}
		return NotaDe(t.Context(), con, func(n notas.Nota) bool { return n.Despues == que })
	}
	if n, err := busca(4, "lo que se busca"); err != nil || n == nil || n.Nota.Semana != 1 {
		t.Error("una nota perdida de una semana cerrada lo para todo:", n, err)
	}
	if _, err := busca(4, "otra cosa"); !errors.Is(err, ErrSinNota) || !errors.Is(err, notas.ErrSinFichero) {
		t.Error("no dice que falta una:", err)
	}
	if _, err := busca(3, "lo que se busca"); errors.Is(err, ErrSinNota) || !errors.Is(err, notas.ErrSinFichero) {
		t.Error("sigue sin la nota de una semana que todavía no se ha cerrado:", err)
	}
}

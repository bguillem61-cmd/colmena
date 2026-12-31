package acciones

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"colmena/interno/aprendido/mentira"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// Al modelo de todos solo se le suma lo que ha enseñado la red: con nota aprobada, que mejore, y que el fichero del motor lleve justo eso.
func TestSoloSeSumaLoQueHaAprendidoLaRed(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	sabe, motor := mentira.Uno(1)
	otro, otroMotor := mentira.Uno(2)
	const carpeta = "https://red.ejemplo.org/vigencias/1/"
	esta := map[string][]byte{}
	poner := func(l ...[]byte) {
		for _, b := range l {
			esta[sobre.ID(b)] = b
		}
	}
	poner(sabe, motor, otro, otroMotor)
	base := tipos.Manifiesto{V: 1}
	base.Modelo.Archivo, base.Modelo.Sha256 = "modelo.gguf", strings.Repeat("a", 64)
	con := func(f func(*tipos.Manifiesto)) tipos.Manifiesto {
		x := base
		x.Parche = &tipos.Parche{Tipo: "lora", Archivo: "red-2.gguf", Bytes: int64(len(motor)), Sha256: sobre.ID(motor), Escala: "1.0", Fuentes: []string{"https://caida.ejemplo.org/x", carpeta + sobre.ID(motor)}, Aprendido: sobre.ID(sabe)}
		if f != nil {
			f(&x)
		}
		return x
	}
	deAhora := func(x tipos.Manifiesto) vigencias.Lista {
		b, _ := json.Marshal(x)
		poner(b)
		m.red.Manifiesto = sobre.ID(b)
		l, err := vigencias.Cargar(ctx, m.red, m, func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no hace falta") })
		ok(t, err)
		return l
	}
	c := Config{Red: m.red, Cadena: m, Traer: func(_ context.Context, sha, donde string) ([]byte, error) {
		if b, hay := esta[sha]; hay && (donde == "" || donde == carpeta+sha || donde == carpeta+"nota.json") {
			return b, nil
		}
		return nil, errors.New("no está")
	}}
	mira := func(que string, l vigencias.Lista, x tipos.Manifiesto, dice string) {
		t.Helper()
		err := RevisarMejora(ctx, c, l, x)
		if dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Errorf("%s: %v", que, err)
		}
	}
	l := deAhora(base)
	mira("si no se paga por enseñar, no se mira", l, con(func(x *tipos.Manifiesto) { x.Parche.Aprendido = "" }), "")
	c.Red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}
	mira("sin nada aprendido", l, base, "")
	mira("sin nota", l, con(nil), "eso no lo ha examinado nadie")

	aprobar := func(semana uint32, sha string, mejora int64) {
		n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: semana, Carrera: strings.Repeat("1", 64), Apunte: strings.Repeat("2", 64), Despues: sha, Ronda: 9, Examen: strings.Repeat("4", 64), Donde: carpeta + "examen.tar.gz", Mejora: mejora}
		b := n.Fichero()
		poner(b)
		h, _ := hex.DecodeString(sobre.ID(b))
		ok(t, m.Aprobar(ctx, notas.Clave(semana), [32]byte(h), carpeta+"nota.json"))
	}
	ok(t, m.PonerHora(m.red.Contratos.Genesis+2*m.red.Perfil.Epoca()+m.red.Perfil.Dia))
	aprobar(1, sobre.ID(sabe), 4210)
	mira("la buena", l, con(nil), "")
	for que, x := range map[string]struct {
		f    func(*tipos.Manifiesto)
		dice string
	}{
		"no dice de qué salió":        {func(x *tipos.Manifiesto) { x.Parche.Aprendido = "" }, "no dice de qué fichero salió"},
		"otra cosa que no se examinó": {func(x *tipos.Manifiesto) { x.Parche.Aprendido = sobre.ID(otro) }, "eso no lo ha examinado nadie"},
		"el motor abriría otros números": {func(x *tipos.Manifiesto) {
			x.Parche.Sha256, x.Parche.Fuentes, x.Parche.Bytes = sobre.ID(otroMotor), []string{carpeta + sobre.ID(otroMotor)}, int64(len(otroMotor))
		}, "no son los que se aprendieron"},
		"con el doble de fuerza":   {func(x *tipos.Manifiesto) { x.Parche.Escala = "2.0" }, "se suma tal cual"},
		"de otra clase":            {func(x *tipos.Manifiesto) { x.Parche.Tipo = "vector" }, "se suma tal cual"},
		"no se puede bajar":        {func(x *tipos.Manifiesto) { x.Parche.Fuentes = x.Parche.Fuentes[:1] }, "no consigo lo aprendido"},
		"no dice de dónde":         {func(x *tipos.Manifiesto) { x.Parche.Fuentes = nil }, "no dice de dónde bajarlo"},
		"miente en lo que ocupa":   {func(x *tipos.Manifiesto) { x.Parche.Bytes++ }, "ocupa"},
		"cambia también el modelo": {func(x *tipos.Manifiesto) { x.Modelo.Sha256 = strings.Repeat("b", 64) }, "cambia a la vez el modelo y lo aprendido"},
	} {
		mira(que, l, con(x.f), x.dice)
	}
	// Lo siguiente que se aprenda va encima de lo de ahora, y con otro nombre. Seguir con lo mismo no hay que examinarlo otra vez.
	l = deAhora(con(func(x *tipos.Manifiesto) { x.Parche.Sha256, x.Parche.Aprendido = sobre.ID(otroMotor), sobre.ID(otro) }))
	mira("se llama igual que lo de ahora", l, con(nil), "se llama igual que lo de ahora")
	mira("con otro nombre", l, con(func(x *tipos.Manifiesto) { x.Parche.Archivo = "red-3.gguf" }), "")
	mira("sigue lo mismo", l, con(func(x *tipos.Manifiesto) { x.Parche.Sha256, x.Parche.Aprendido = sobre.ID(otroMotor), sobre.ID(otro) }), "")
	// Una nota que dice que no mejora no basta.
	aprobar(0, sobre.ID(otro), 0)
	l = deAhora(base)
	mira("no mejora", l, con(func(x *tipos.Manifiesto) { x.Parche.Aprendido = sobre.ID(otro) }), "el modelo no mejora")
}

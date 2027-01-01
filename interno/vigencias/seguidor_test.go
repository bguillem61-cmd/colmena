package vigencias

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// reglas da las de red.json, como las prepara un puesto.
func (m *mundo) reglas() *libro.Reglas {
	m.t.Helper()
	var c tipos.Campana
	if err := json.Unmarshal(m.puertas[m.red.Campana], &c); err != nil {
		m.t.Fatal(err)
	}
	r, _, err := libro.Cargar(m.red, m.puertas[m.red.Campana], m.puertas[m.red.Manifiesto], m.puertas[c.Banco])
	if err != nil {
		m.t.Fatal(err)
	}
	return r
}

// muda es una cadena que no contesta.
type muda struct{}

func (muda) Ahora(context.Context) (int64, error) { return 0, errors.New("sin cadena") }
func (muda) Aprobado(context.Context, [32]byte) (cadena.Aprobacion, error) {
	return cadena.Aprobacion{}, errors.New("sin cadena")
}

func TestSeguidor(t *testing.T) {
	m := nuevoMundo(t)
	ctx, dia, dir := t.Context(), m.red.Perfil.Dia, t.TempDir()
	s := NuevoSeguidor(m.red, m, m.traer, dir, nil)
	r := m.reglas()
	s.Seguir(r)
	avisos := 0
	s.AlCambiar(func() { avisos++ })
	vieja := r.Vigencias()[0].Trabajos[0].SHACampana

	// Hasta leer la cadena no se sabe nada seguro, y con ella, solo de lo que empieza antes de un DIA.
	if s.Segura(m.en(0)) {
		t.Fatal("sin haber leído nada no puede ser seguro")
	}
	if err := s.AlMenos(ctx, m.en(0)); err != nil || !s.Segura(m.en(0)) {
		t.Fatal(err)
	}
	if err := s.AlMenos(ctx, m.en(1)); err == nil || !strings.Contains(err.Error(), "todavía se puede aprobar otro") {
		t.Fatal(err)
	}
	if avisos != 0 {
		t.Fatal("avisa sin que haya cambiado nada")
	}

	// Una aprobada llega a las reglas que ya siguen y a las que empiecen después.
	desde := m.en(3)
	v := m.vigencia(1, desde)
	m.aprobar(1, v.Fichero())
	if err := s.Refrescar(ctx); err != nil || avisos != 1 {
		t.Fatal(err, avisos)
	}
	otras := m.reglas()
	s.Seguir(otras)
	for _, x := range []*libro.Reglas{r, otras} {
		if w := x.Trabajo(desde, v.Trabajos[0].Campana); w == nil || w.Ejercicios()[0].Enunciado != "1+1 campaña de la 1" || x.Trabajo(desde, vieja) != nil {
			t.Fatal("en su primer turno vale la nueva y solo ella")
		}
		if x.Trabajo(desde-1, vieja) == nil || x.Trabajo(desde-1, v.Trabajos[0].Campana) != nil {
			t.Fatal("en el turno anterior vale la de antes y solo ella")
		}
	}

	// Cuál es la de ahora depende de la hora de la red, aunque el reloj de este ordenador vaya mal.
	for _, x := range []struct {
		turno uint64
		n     int
	}{{desde - 1, 0}, {desde, 1}} {
		s.PonerHora(time.Until(time.Unix(s.Lista().Inicio(x.turno)+1, 0)))
		if s.Turno() != x.turno || s.DeAhora().N != x.n {
			t.Fatalf("en el turno %d vale la %d", s.Turno()-desde, s.DeAhora().N)
		}
	}

	// Si falta un fichero no se sabe nada nuevo, pero sigue lo de antes. Cuando aparece, se sabe.
	w := m.vigencia(2, desde+5)
	m.aprobar(2, w.Fichero())
	falta := m.puertas[w.Trabajos[0].Campana]
	delete(m.puertas, w.Trabajos[0].Campana)
	if err := s.Refrescar(ctx); err == nil || len(r.Vigencias()) != 2 || s.Lista().Siguiente() != 2 {
		t.Fatal(err, len(r.Vigencias()))
	}
	m.ahora += dia
	if err := s.AlMenos(ctx, m.en(0)); err == nil {
		t.Fatal("no puede estar seguro sin saber qué dice la aprobada")
	}
	m.poner(falta)
	if err := s.Refrescar(ctx); err != nil || len(r.Vigencias()) != 3 || avisos != 2 {
		t.Fatal(err, len(r.Vigencias()), avisos)
	}

	// Un programa que arranca sin cadena sigue sabiendo lo que ya sabía, sin pedir nada a nadie.
	nadie := func(context.Context, string, string) ([]byte, error) { return nil, errors.New("sin red") }
	otro := NuevoSeguidor(m.red, muda{}, nadie, dir, nil)
	if a, b := otro.Lista(), s.Lista(); a.Ultima().N != 2 || a.leida != b.leida {
		t.Fatalf("%+v\n%+v", a, b)
	}
	if otro.Seguir(otras); otras.Trabajo(desde+5, w.Trabajos[0].Campana) == nil {
		t.Fatal("lo que recuerda llega entero a las reglas")
	}
	if err := otro.Refrescar(ctx); err == nil || otro.Lista().Ultima().N != 2 {
		t.Fatal(err)
	}
	// Con el disco estropeado empieza de cero y no se cree nada.
	l, _ := os.ReadDir(dir)
	for _, x := range l {
		if x.Name() != "aprobadas.json" {
			os.WriteFile(filepath.Join(dir, x.Name()), []byte("{}"), 0o600)
		}
	}
	if x := NuevoSeguidor(m.red, muda{}, nadie, dir, nil).Lista(); x.Ultima().N != 0 {
		t.Fatalf("%+v", x.Ultima())
	}
	// Y con cadena los vuelve a pedir.
	if x := NuevoSeguidor(m.red, m, m.traer, dir, nil); x.Refrescar(ctx) != nil || x.DeAhora().N != 0 || x.Lista().Ultima().N != 2 {
		t.Fatalf("%+v", x.Lista().Ultima())
	}

	// En una red sin Registro no hay nada que mirar.
	sin := m.red
	sin.Contratos.Registro = ""
	if x := NuevoSeguidor(sin, muda{}, nadie, "", nil); !x.Segura(1<<30) || x.AlMenos(ctx, 1<<30) != nil || x.Refrescar(ctx) != nil {
		t.Fatal("sin Registro solo vale red.json, y es seguro")
	}
	if !(*Seguidor)(nil).Segura(1) || (*Seguidor)(nil).AlMenos(ctx, 1) != nil {
		t.Fatal("sin seguidor, lo mismo")
	}
}

// Un trabajo que este programa no conoce no se juzga: ni se paga ni se deja sin pagar.
func TestTrabajoDesconocido(t *testing.T) {
	m := nuevoMundo(t)
	s, r := NuevoSeguidor(m.red, m, m.traer, "", nil), m.reglas()
	s.Seguir(r)
	desde, hasta := r.Turnos(2)
	v := m.vigencia(1, desde+10)
	v.Trabajos = append(v.Trabajos, Trabajo{"cantar", strings.Repeat("5", 64), strings.Repeat("6", 64), 1000, ""}) // y a este programa le da igual qué ficheros lleve
	m.aprobar(1, v.Fichero())
	m.aprobar(2, m.vigencia(2, hasta+10).Fichero())
	if err := s.Refrescar(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.NoSe(desde+9) != "" || !strings.Contains(s.NoSe(desde+10), "cantar") || s.NoSe(hasta+10) != "" {
		t.Fatal(s.NoSe(desde+9), s.NoSe(desde+10), s.NoSe(hasta+10))
	}
	if r.Trabajo(desde+10, v.Trabajos[0].Campana) == nil {
		t.Fatal("el trabajo que sí conoce se puede seguir haciendo")
	}
	for e := range uint32(5) {
		nada := func(common.Address) *big.Int { return nil }
		_, err := r.Cerrar(libro.Entrada{Epoca: e, Azar: func(uint64) ([32]byte, bool) { return [32]byte{}, true }, Cargado: nada, Credito: nada, Presupuesto: big.NewInt(1)})
		if dice := err != nil && strings.Contains(err.Error(), "no sabe juzgar"); dice != (e == 2 || e == 3) {
			t.Errorf("época %d: %v", e, err)
		}
	}
	// Tampoco si la campaña no se puede usar: todos los programas de esta versión hacen lo mismo. Y se sigue con la siguiente.
	for dice, cambia := range map[string]func(*tipos.Campana){"9 ejercicios": func(c *tipos.Campana) { c.N = 9 }, "no se entiende": func(c *tipos.Campana) { c.Banco = "x" }} {
		m := nuevoMundo(t)
		x := m.vigencia(1, m.en(3))
		x.Trabajos[0].Campana, x.Trabajos[0].Manifiesto = m.campana(m.man, "rota", cambia)
		m.aprobar(1, x.Fichero())
		m.aprobar(2, m.vigencia(2, x.Desde+1).Fichero())
		s := NuevoSeguidor(m.red, m, m.traer, "", nil)
		if err := s.Refrescar(t.Context()); err != nil || !strings.Contains(s.NoSe(x.Desde), dice) || s.NoSe(x.Desde+1) != "" {
			t.Fatal(err, s.NoSe(x.Desde))
		}
	}
}

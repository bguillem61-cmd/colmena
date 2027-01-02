package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

// Desde un servidor que no llega a la mesa de la carrera de esta semana se ve que avanza por los registros que enseñan los demás puestos. La que lleva un rato parada, la que ya ha acabado y la que no se pagaría no cuentan. Y hasta que no ha
// preguntado a todos una vez, no lo sabe.
func TestLasQueAvanzanSegunLosRegistros(t *testing.T) {
	x := nuevaRedDePrueba(t, "avanzan", nil, func(p *perfil.Perfil) { p.Dia, p.Ensenar = 86400, perfil.Ensenar{Parte: 700, Meta: 1000} })
	ahora := time.Now().UnixMilli()
	var mesas []string
	abre := func(nombre string, puesto int, fin bool, hace ...time.Duration) string {
		c := falsa.Nueva(t.TempDir(), nombre, x.puestos[puesto], "")
		for i, h := range hace {
			c.Paso(ahora-h.Milliseconds(), fin && i == len(hace)-1, []falsa.Aporte{{Quien: x.puestos[7], Fichas: 100, Por: x.puestos[8]}, {Quien: x.puestos[8], Fichas: 60, Por: x.puestos[7]}})
		}
		s := httptest.NewServer(c)
		t.Cleanup(s.Close)
		mesas = append(mesas, s.URL)
		return c.ID
	}
	avanza := abre("la que avanza", 2, false, 30*time.Hour, 40*time.Minute)
	abre("la parada", 3, false, 30*time.Hour, 2*time.Hour)
	abre("la acabada", 4, true, 30*time.Hour, 10*time.Minute)
	noPaga := abre("la que no se paga", 5, false, 10*time.Minute)
	s, _ := x.servidor(t.TempDir(), nil)
	s.o.mesas = mesas
	ok(t, s.gestor.preparar())
	semana := ensenar.Semana{Genesis: x.red.Contratos.Genesis, Dura: 7 * 86400}
	ven := s.avanzan(semana, func(m ensenar.Mesa) string {
		if m.Carrera == noPaga {
			return "no se paga"
		}
		return ""
	})
	if l, sabe := ven(t.Context()); sabe || len(l) > 0 {
		t.Errorf("antes de preguntar a nadie dice %v %v", l, sabe)
	}
	s.gestor.registros().Paso(t.Context())
	l, sabe := ven(t.Context())
	if !sabe || len(l) != 1 || l[0].Carrera != avanza || l[0].Abre != strings.ToLower(sobre.Dir(crypto.PubkeyToAddress(x.puestos[2].PublicKey))) || l[0].Abrio != ahora-(30*time.Hour).Milliseconds() {
		t.Errorf("avanzan %+v %v", l, sabe)
	}
}

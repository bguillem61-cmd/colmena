package carreras

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"runtime"
)

type azarContado struct {
	mu   sync.Mutex
	van  map[uint64]int
	mala uint64
}

func (a *azarContado) Pedir(_ context.Context, r uint64) (azar.Valor, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.van[r]++
	if r == a.mala {
		return azar.Valor{}, errors.New("sin red")
	}
	return azar.Valor{Ronda: r, Azar: sha256.Sum256([]byte(strconv.FormatUint(r, 10)))}, nil
}

func deRonda(r uint64) string {
	x := sha256.Sum256([]byte(strconv.FormatUint(r, 10)))
	return hex.EncodeToString(x[:])
}

// Cada ronda se pide una vez y se guarda. De las que aún no han salido se da algo que no le cuadrará a nadie, y no se guardan.
func TestAzares(t *testing.T) {
	ctx, f := t.Context(), filepath.Join(t.TempDir(), "azar.json")
	ahora := time.Unix(azar.Instante(1000), 0)
	fuente := &azarContado{van: map[uint64]int{}, mala: 13}
	nuevos := func() *Azares { return &Azares{Fuente: fuente, Fichero: f, Ahora: func() time.Time { return ahora }} }
	a := nuevos()
	x, err := a.Con(ctx, []uint64{5, 7, 5, 1001, 0})
	if err != nil || len(x) != 4 || x["5"] != deRonda(5) || x["7"] != deRonda(7) || x["1001"] != imposible || x["0"] != imposible {
		t.Fatalf("%v %v", x, err)
	}
	if x, err := a.Con(ctx, []uint64{9, 13}); err == nil || x != nil {
		t.Error("si falta una no se da nada por bueno")
	}
	ahora = ahora.Add(time.Minute) // y al volver a arrancar, las que ya se tenían siguen aquí
	fuente.mala = 0
	x, err = nuevos().Con(ctx, []uint64{5, 7, 9, 13, 1001})
	if err != nil || len(x) != 5 || x["9"] != deRonda(9) || x["13"] != deRonda(13) || x["1001"] != deRonda(1001) {
		t.Fatalf("%v %v", x, err)
	}
	if fuente.van[5] != 1 || fuente.van[7] != 1 || fuente.van[9] != 1 || fuente.van[13] != 2 {
		t.Errorf("peticiones: %v", fuente.van)
	}
}

// Quien comprueba dice qué rondas le faltan y se le dan; si no se consiguen, no se da nada por bueno ni por malo.
func TestSeLeDaElAzarQuePide(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hace de Python un guion de sh; y en Windows no se llevan mesas ni se repasan registros")
	}
	d := t.TempDir()
	guion := filepath.Join(d, "programa")
	pon := func(s string) {
		if err := os.WriteFile(guion, []byte("#!/bin/sh\nfor x; do ultimo=$x; done\n"+s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fuente := &azarContado{van: map[uint64]int{}}
	e := Entorno{Python: guion, Codigo: d, Azares: &Azares{Fuente: fuente, Ahora: func() time.Time { return time.Unix(azar.Instante(1000), 0) }}}
	var dice struct{ Bien bool }
	correr := func() error {
		dice.Bien = false
		return e.correrConAzar(t.Context(), cortos, &dice, "NO CUADRA: ", ErrNoCuadra, "comprobar", "algo")
	}
	pon(`[ "$1" = -s ] && [ "$4" = --azar-de ] || exit 9
grep -q '"5":"` + deRonda(5) + `"' "$ultimo" && grep -q '"7"' "$ultimo" && echo '{"bien":true}' && exit 0
echo algo de antes; echo '{"faltan_rondas":[5,7]}'; exit 7`)
	if err := correr(); err != nil || !dice.Bien || fuente.van[5] != 1 {
		t.Fatal(err, dice, fuente.van)
	}
	pon(`echo '{"faltan_rondas":[5,7]}'; exit 7`) // no se queda dando vueltas
	if err := correr(); err == nil || errors.Is(err, ErrNoCuadra) || !strings.Contains(err.Error(), "las mismas") {
		t.Error(err)
	}
	pon(`echo 'cosas'; exit 7`)
	if err := correr(); err == nil || errors.Is(err, ErrNoCuadra) {
		t.Error(err)
	}
	pon(`echo 'NO CUADRA: ese azar no es el de drand' >&2; exit 1`)
	if err := correr(); !errors.Is(err, ErrNoCuadra) {
		t.Error(err)
	}
	fuente.mala = 8
	pon(`echo '{"faltan_rondas":[8]}'; exit 7`)
	if err := correr(); err == nil || errors.Is(err, ErrNoCuadra) || !strings.Contains(err.Error(), "azar público") {
		t.Error(err)
	}
}

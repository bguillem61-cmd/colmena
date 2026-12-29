package azar

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Ronda real 1.000.000 de quicknet, leída el 29-12-2026.
func TestRondaReal(t *testing.T) {
	const azarEsperado = "b22aad4794f7451896f7a371aa46106fd84d919f3f569acd5b2fddf1d1440af3"
	f, _ := hex.DecodeString(firmaMillon)
	a, err := Comprobar(1000000, f)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(a[:]) != azarEsperado {
		t.Fatalf("azar %x", a)
	}
	f[20] ^= 1
	if _, err := Comprobar(1000000, f); err == nil {
		t.Fatal("una firma alterada no debe valer")
	}
	f[20] ^= 1
	if _, err := Comprobar(1000001, f); err == nil {
		t.Fatal("una firma de otra ronda no debe valer")
	}
}

func TestInstantes(t *testing.T) {
	if Ronda(Genesis) != 1 || Ronda(Genesis+2) != 1 || Ronda(Genesis+3) != 2 {
		t.Fatal("rondas mal contadas")
	}
	for _, r := range []uint64{1, 2, 1000000, 35252102} {
		if Ronda(Instante(r)) != r || Ronda(Instante(r)-1) != r-1 {
			t.Fatalf("ronda %d", r)
		}
	}
}

// Con el reloj del ordenador mal puesto, el azar llega igual: se espera con la hora de la red, y si la
// corrigen a mitad de una espera se nota enseguida.
func TestRelojMalPuesto(t *testing.T) {
	var pedidas atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pedidas.Add(1)
		fmt.Fprintf(w, `{"round":1000000,"signature":"%s"}`, firmaMillon)
	}))
	defer s.Close()
	sale := time.Unix(Instante(1000000), 0)
	pedir := func(plazo time.Duration, ahora func() time.Time) error {
		d := Nuevo()
		d.URLs, d.Ahora = []string{s.URL + "/%d"}, ahora
		c, fin := context.WithTimeout(context.Background(), plazo)
		defer fin()
		_, err := d.Pedir(c, 1000000)
		return err
	}
	// Todavía no ha salido: no se pide.
	if err := pedir(200*time.Millisecond, func() time.Time { return sale.Add(-time.Hour) }); err == nil || pedidas.Load() != 0 {
		t.Fatal("pide una ronda que no existe:", err, pedidas.Load())
	}
	// Ya ha salido según la red.
	if err := pedir(5*time.Second, func() time.Time { return sale.Add(time.Second) }); err != nil {
		t.Fatal(err)
	}
	// Diez minutos de retraso que se corrigen medio segundo después.
	ini := time.Now()
	if err := pedir(10*time.Second, func() time.Time {
		if time.Since(ini) < 500*time.Millisecond {
			return sale.Add(-10 * time.Minute)
		}
		return sale.Add(time.Minute)
	}); err != nil {
		t.Fatal("sigue esperando con la hora mala:", err)
	}
}

package main

import (
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
)

// En una prueba el nombre de la moneda no se elige, y la prueba cerrada no lleva el de ensayo.
func TestLaMonedaDeUnaPruebaNoEligeNombre(t *testing.T) {
	for prueba, nombre := range map[string]string{"ensayo-cerrado": "PRUEBA CERRADA SIN VALOR", "ensayo-publico": "ENSAYO SIN VALOR", "local": "ENSAYO SIN VALOR"} {
		if n, _, mal := ordenar(t, "desplegar", "--perfil", prueba, "--nombre", "OTRO"); n != salidaUso || !strings.Contains(mal, "siempre es «"+nombre+"»") {
			t.Errorf("%s: %d %s", prueba, n, mal)
		}
	}
}

// Quien da una orden sabe antes de publicarla si los servidores la aceptarían, hoy y cuando ya no baste una firma.
func TestComprobarUnaOrdenAntesDeDarla(t *testing.T) {
	d := t.TempDir()
	r := func(n string) string { return filepath.Join(d, n) }
	guardar := func(n string, v any) {
		b, err := json.Marshal(v)
		ok(t, err)
		ok(t, os.WriteFile(r(n), b, 0o600))
	}
	publicas := map[string]string{}
	for _, n := range []string{"K1", "K2", "K3"} {
		c, sal, mal := ordenar(t, "firmar-orden", "--crear", r(n))
		if c != 0 {
			t.Fatal(mal)
		}
		publicas[n] = strings.TrimSpace(sal)
	}
	guardar("orden.json", map[string]any{"v": 1, "num": 3, "caduca": time.Now().Unix() + 3600})
	conf := func(soloHasta int64) {
		guardar("conf.json", map[string]any{"llaves": map[string]any{"publicas": publicas, "solo_hasta": soloHasta}})
	}
	firmar := func(quienes ...string) {
		t.Helper()
		entrada := r("orden.json")
		for _, n := range quienes {
			if c, _, mal := ordenar(t, "firmar-orden", "--clave", r(n), "--nombre", n, "--orden", entrada, "--salida", r("firmada.json")); c != 0 {
				t.Fatal(mal)
			}
			entrada = r("firmada.json")
		}
	}
	comprobar := func() (int, string) {
		c, sal, mal := ordenar(t, "firmar-orden", "--comprobar", r("firmada.json"), "--config", r("conf.json"))
		return c, sal + mal
	}
	hoy := time.Now().Unix() + 3600
	conf(hoy)
	firmar("K1")
	if c, s := comprobar(); c != 0 || !strings.Contains(s, "vale hoy, pero no") {
		t.Fatal(c, s)
	}
	conf(0)
	if c, s := comprobar(); c != salidaFallo || !strings.Contains(s, "no la aceptarían") {
		t.Fatal(c, s)
	}
	firmar("K2", "K3")
	if c, s := comprobar(); c != 0 || !strings.Contains(s, "también para cuando hacen falta dos firmas") {
		t.Fatal("K2 y K3 bastan sin K1:", c, s)
	}
}

// El dinero de las comisiones se calcula: ya no hay que saber de memoria cuánto poner.
func TestRepartirComisionPideSaberCuanto(t *testing.T) {
	c := "0x00000000000000000000000000000000000000aa"
	for _, args := range [][]string{{"--mirar", "--a", c}, {"--mirar", "--a", c, "--hasta", "1"}, {"--clave-fichero", "x", "--a", c}} {
		if n, _, mal := ordenar(t, append([]string{"repartir-comision"}, args...)...); n != salidaUso || !strings.Contains(mal, "di cuánto") {
			t.Errorf("%v: %d %s", args, n, mal)
		}
	}
	if n, _, mal := ordenar(t, "repartir-comision", "--mirar", "--a", c, "--perfil", "otro"); n != salidaUso || !strings.Contains(mal, "no conozco el perfil") {
		t.Errorf("%d %s", n, mal)
	}
	p, fin, err := hastaCuando("", "ensayo-publico", 1000)
	if err != nil || p.Nombre != "ensayo-publico" || fin != 1000+180*86400 {
		t.Error(p, fin, err)
	}
	if s := hastaDonde(p, fin, 1235); s != "hasta el final, que son 1235 épocas" {
		t.Error(s)
	}
	if p, fin, err = hastaCuando("", "ensayo-cerrado", 1000); err != nil || fin != 0 {
		t.Error(fin, err)
	}
	// Las entregas a la gente y las recargas se acaban mucho antes que lo reservado para publicar: también eso es un aviso.
	corto := perfil.Perfiles["ensayo-publico"]
	corto.Dia = 1800 // muchas semanas, de tres horas y media, para que lo reservado pese
	prev := cadena.Prever(corto, 1000+180*86400, 1000, 3, nil)
	mas := func(cobros int64) *big.Int {
		return new(big.Int).Add(prev.Reserva, new(big.Int).Mul(prev.Cobro, big.NewInt(cobros)))
	}
	for _, x := range []struct {
		saldo            *big.Int
		publica, entrega bool
		dice             string
	}{
		{mas(-1), false, false, "NO LE LLEGA PARA PUBLICAR"},
		{mas(0), true, false, "a 0 personas"},
		{mas(20 * 9), true, false, "a 9 personas"},
		{mas(20 * 10), true, true, "Para llegar así, le faltan"},
		{prev.Con(10), true, true, "a 206 personas"},
	} {
		if que, publica, entrega := comoVa(prev, x.saldo, 10); publica != x.publica || entrega != x.entrega || !strings.Contains(que, x.dice) {
			t.Errorf("con %s: %v %v %s", cadena.Ether(x.saldo), publica, entrega, que)
		}
	}
	// Quien rellena la prueba cerrada tiene que saber que eso le da para una hora, no «hasta el final».
	if s := hastaDonde(p, fin, 52); s != "solo para 52 épocas más, unos 72 minutos: esta moneda no termina" {
		t.Error(s)
	}
	if s := hastaDonde(perfil.Perfiles["definitivo"], 0, 52); !strings.Contains(s, "unos 364 días") {
		t.Error(s)
	}
}

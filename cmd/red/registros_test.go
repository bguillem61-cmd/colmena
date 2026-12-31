package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

func TestCuantoDiscoSePresta(t *testing.T) {
	for _, x := range []struct {
		o      opcionesServidor
		quiere int64
	}{{opcionesServidor{registros: registrosSolos}, -2}, {opcionesServidor{registros: registrosSolos, contesta: true}, -4}, {opcionesServidor{registros: 5e9, contesta: true}, 5e9}, {opcionesServidor{contesta: true}, 0}} {
		if n := x.o.prestaDisco(); n != x.quiere {
			t.Errorf("%+v: %d", x.quiere, n)
		}
	}
	for t1, quiere := range map[string]int64{"": registrosSolos, "no": 0, "0": 0, "10GB": 10e9, "500 mb": 500e6, " 2gb ": 2e9, "10": -9, "-1GB": -9, "mucho": -9, "1.5GB": -9} {
		n, err := leerRegistros(t1)
		if (err != nil) != (quiere == -9) || err == nil && n != quiere {
			t.Errorf("%q: %d %v", t1, n, err)
		}
	}
}

// Una puerta sin ningún puesto guarda los registros de lo que se enseña y los da a cualquiera. Y a otra que llega cuando de la mesa y de los puestos no queda nada, le basta con ella.
func TestUnaPuertaSinPuestosGuardaRegistros(t *testing.T) {
	x := nuevaRedDePrueba(t, "registros", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	c := falsa.Nueva(t.TempDir(), "una", x.puestos[0], "")
	a, b := x.puestos[7], x.puestos[8] // dos cuentas cualesquiera que enseñan
	ms := time.Now().UnixMilli()
	c.Paso(ms, false, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: b, Fichas: 60, Por: a}})
	c.Paso(ms+1, false, []falsa.Aporte{{Quien: a, Fichas: 40, Por: b}})
	mesa := httptest.NewServer(c)
	ctx, parar := context.WithCancel(t.Context())
	hechos := make(chan struct{}, 3)
	pon := func(registros int64, mesas, otras []string) string {
		s, u := x.servidor(t.TempDir(), otras)
		s.o.registros, s.o.mesas = registros, mesas
		go func() { s.guardarRegistros(ctx); hechos <- struct{}{} }()
		return u
	}
	defer func() { // antes de que se borren sus carpetas
		parar()
		for range 3 {
			<-hechos
		}
	}()
	da := func(u, ruta string) (int, string) {
		r, err := http.Get(u + ruta)
		ok(t, err)
		defer r.Body.Close()
		y, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(y)
	}
	entera := func(u string) bool {
		_, y := da(u, "/v1/carreras")
		var l carreras.Lista
		return json.Unmarshal([]byte(y), &l) == nil && len(l.Carreras) == 1 && l.Carreras[0].ID == c.ID && l.Carreras[0].Apuntes == 2
	}
	hasta := func(que string, f func() bool) {
		t.Helper()
		for fin := time.Now().Add(20 * time.Second); !f(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(fin) {
				t.Fatal("no llega: " + que)
			}
		}
	}
	una := pon(registrosSolos, []string{mesa.URL}, nil)
	hasta("la puerta tiene la carrera", func() bool { return entera(una) })
	apagada := pon(0, []string{mesa.URL}, nil)
	mesa.Close()
	otra := pon(registrosSolos, nil, []string{una})
	hasta("la que llega la saca de la otra", func() bool { return entera(otra) })
	// Con lo que escribió cada equipo, que es lo que hace falta para las cuentas.
	_, l := da(otra, "/v1/carrera/"+c.ID+"/apuntes.jsonl")
	if n := strings.Count(l, "\n"); n != 2 {
		t.Errorf("da %d apuntes", n)
	}
	hasta("y lo que escribieron los equipos", func() bool {
		for _, f := range c.Escritos() {
			if n, y := da(otra, "/v1/carrera/"+c.ID+"/fichero?ruta=respuestas/"+f); n != 200 || y == "" {
				return false
			}
		}
		return true
	})
	if n, _ := da(apagada, "/v1/carreras"); n != http.StatusNotFound {
		t.Errorf("con «--registros no» contesta %d", n)
	}
	if n, _ := da(una, "/v1/carrera/"+strings.Repeat("a", 64)+"/config"); n != http.StatusNotFound {
		t.Errorf("de una que no tiene contesta %d", n)
	}
}

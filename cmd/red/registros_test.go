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

// Un acceso a la cadena puede mentir. Si dice que está pagado lo que todavía no ha podido pagarse, no se borra nada.
func TestNoSeDaPorPagadoLoQueNoHaPodidoPagarse(t *testing.T) {
	x := nuevaRedDePrueba(t, "pagado", nil)
	s, _ := x.servidor(t.TempDir(), nil)
	ok(t, s.gestor.preparar())
	l := s.gestor.libroDeReglas()
	for _, y := range []struct {
		dice   uint32
		ahora  int64
		quiere int64
	}{{0, l.Madura(5), 0}, {3, l.Madura(5), 3}, {6, l.Madura(5), 6}, {7, l.Madura(5), 6}, {1<<32 - 1, l.Madura(5), 6}, {1<<32 - 1, l.Madura(0) - 1, 0}, {9, x.red.Contratos.Genesis - 100, 0}} {
		if n := primeraSinPagar(l, y.dice, y.ahora); n != y.quiere {
			t.Errorf("dice %d: sale %d y es %d", y.dice, n, y.quiere)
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
	hechos, encendidas := make(chan struct{}, 3), 0
	pon := func(registros int64, mesas, otras []string) string {
		s, u := x.servidor(t.TempDir(), otras)
		s.o.registros, s.o.mesas = registros, mesas
		encendidas++
		go func() { s.guardarRegistros(ctx); hechos <- struct{}{} }()
		return u
	}
	defer func() { // antes de que se borren sus carpetas
		parar()
		for range encendidas {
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
	entera := func(u string) bool { // con lo que escribió cada equipo, que es lo que hace falta para las cuentas
		_, y := da(u, "/v1/carreras")
		var l carreras.Lista
		if json.Unmarshal([]byte(y), &l) != nil || len(l.Carreras) != 1 || l.Carreras[0].ID != c.ID || l.Carreras[0].Apuntes != 2 {
			return false
		}
		for _, f := range c.Escritos() {
			if n, y := da(u, "/v1/carrera/"+c.ID+"/fichero?ruta=respuestas/"+f); n != 200 || y == "" {
				return false
			}
		}
		return true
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
	ensenan := func(u string) string {
		var e struct{ Ensenan json.RawMessage }
		_, y := da(u, "/v1/estado")
		ok(t, json.Unmarshal([]byte(y), &e))
		return string(e.Ensenan)
	}
	hasta("la página Estado cuenta a los dos que enseñan", func() bool { return strings.HasPrefix(ensenan(una), `{"nuestros":0,"otros":2,"paso":2,`) })
	apagada := pon(0, []string{mesa.URL}, nil)
	if x := ensenan(apagada); x != "" {
		t.Errorf("una puerta que no guarda registros no sabe cuántos enseñan, y dice %s", x)
	}
	mesa.Close()
	otra := pon(registrosSolos, nil, []string{una})
	hasta("la que llega la saca de la otra", func() bool { return entera(otra) })
	_, l := da(otra, "/v1/carrera/"+c.ID+"/apuntes.jsonl")
	if n := strings.Count(l, "\n"); n != 2 {
		t.Errorf("da %d apuntes", n)
	}
	if n, _ := da(apagada, "/v1/carreras"); n != http.StatusNotFound {
		t.Errorf("con «--registros no» contesta %d", n)
	}
	if n, _ := da(una, "/v1/carrera/"+strings.Repeat("a", 64)+"/config"); n != http.StatusNotFound {
		t.Errorf("de una que no tiene contesta %d", n)
	}
}

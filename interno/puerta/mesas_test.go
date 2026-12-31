//go:build pruebas

package puerta

import (
	"context"
	"strings"
	"testing"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/mesas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
)

// Una mesa se apunta en una puerta con su firma, otra puerta se la copia, y quien quiere enseñar la encuentra por cualquiera de las dos.
func TestMesasQueSeApuntanSolas(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	k := falsos.Clave()
	firma := func(s string) (string, error) { return sobre.FirmarTexto(k, s) }
	carrera := strings.Repeat("c", 64)
	pon := func(dir string, hace time.Duration) error {
		s, err := mesas.Firmar(red.Red, carrera, dir, red.Reloj.Ahora().Add(-hace), firma)
		if err != nil {
			return err
		}
		return x.pedir("POST", "/v1/mesas", enlace.ConSobre{Sobre: s}, nil)
	}
	var r mesas.Respuesta
	if err := x.pedir("GET", "/v1/mesas", nil, &r); err != nil || len(r.Direcciones) != 0 || r.Sobres == nil {
		t.Fatalf("%+v %v", r, err)
	}
	if err := pon("http://127.0.0.1:9", 0); err != nil {
		t.Fatal(err)
	}
	if c := codigo(pon("http://127.0.0.1:8", time.Minute)); c != "viejo" {
		t.Errorf("uno de antes: %s", c)
	}
	s, _ := mesas.Firmar(red.Red, carrera, "http://127.0.0.1:9", red.Reloj.Ahora(), firma)
	s.F = "0x" + strings.Repeat("00", 65)
	if c := codigo(x.pedir("POST", "/v1/mesas", enlace.ConSobre{Sobre: s}, nil)); c != "mensaje" {
		t.Errorf("sin firma: %s", c)
	}
	time.Sleep(1100 * time.Millisecond) // lo contestado se guarda un segundo
	if err := x.pedir("GET", "/v1/mesas", nil, &r); err != nil || len(r.Direcciones) != 1 || r.Direcciones[0] != "http://127.0.0.1:9" {
		t.Fatalf("%+v %v", r, err)
	}
	otra := &mesas.Lista{Red: red.Red, HTTP: enlace.NuevoHTTP(true), Ahora: red.Reloj.Ahora, Puertas: func() []string { return []string{x.s.URL} }}
	otra.Copiar(context.Background())
	if v := otra.Ver(); len(v.Direcciones) != 1 || v.Sobres[0] != r.Sobres[0] {
		t.Errorf("no la copia: %+v", v)
	}
	// En esa dirección no hay ninguna mesa: que una puerta la diga no basta.
	b := &ensenar.Buscador{Local: true, Puertas: func() []string { return []string{x.s.URL} }}
	if l, _, err := b.Buscar(context.Background()); err == nil || len(l) > 0 || !strings.Contains(err.Error(), "no contestan") {
		t.Errorf("%v %v", l, err)
	}
}

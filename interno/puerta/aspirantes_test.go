//go:build pruebas

package puerta

import (
	"context"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
)

// Cualquiera presenta una IA en una puerta, otra puerta se la copia, y su fichero se da por su nombre en las dos.
func TestAspirantesQueSePresentan(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, nil)
	a, k := aspirantes.Dentro()[0], falsos.Clave()
	a.Nombre = "Una de fuera"
	p, err := aspirantes.Presentar(red.Red, a, red.Reloj.Ahora(), func(s string) (string, error) { return sobre.FirmarTexto(k, s) })
	if err != nil {
		t.Fatal(err)
	}
	if n, err := aspirantes.Mandar(context.Background(), enlace.NuevoHTTP(true), []string{x.s.URL}, p); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	mala := p
	mala.Fichero = string(aspirantes.Dentro()[1].Fichero())
	if c := codigo(x.pedir("POST", "/v1/aspirantes", mala, nil)); c != "aspirante" {
		t.Errorf("con otro fichero: %s", c)
	}
	var r aspirantes.Respuesta
	time.Sleep(1100 * time.Millisecond) // lo contestado se guarda un segundo
	if err := x.pedir("GET", "/v1/aspirantes", nil, &r); err != nil || len(r.Aspirantes) != 1 || r.Aspirantes[0].ID != a.ID() || r.Aspirantes[0].Nombre != "Una de fuera" {
		t.Fatalf("%+v %v", r, err)
	}
	otra := &aspirantes.Guarda{Red: red.Red, HTTP: enlace.NuevoHTTP(true), Ahora: red.Reloj.Ahora, Puertas: func() []string { return []string{x.s.URL} }}
	if err := otra.Abrir(); err != nil {
		t.Fatal(err)
	}
	otra.Copiar(context.Background())
	if b, hay := otra.Fichero(a.ID()); !hay || sobre.ID(b) != a.ID() || otra.Todas()[0].Cuenta != falsos.Dir(k) {
		t.Errorf("no la copia: %+v", otra.Todas())
	}
}

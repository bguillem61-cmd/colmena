package sillas

import (
	"context"
	"testing"
	"time"

	"colmena/interno/libro/redfalsa"
)

// Un puesto que ganó su silla trabajando anunció su dirección. Un relevo por mayoría lo renueva: es la misma persona en la misma
// silla, y no ha cambiado de manos. Quien arranque después tiene que poder saber dónde está con el anuncio de siempre.
func TestPuestoRenovadoConservaSuDireccion(t *testing.T) {
	m := nuevoMundo(t, "definitivo")
	ctx := context.Background()
	k := redfalsa.Clave("gano-su-silla")
	const dir = "https://ganada.example.org/a4"
	m.c.sentar(3, k, t0-500)
	suyo, vivo := m.seguidor(nil), m.seguidor(nil)
	for _, s := range []*Seguidor{suyo, vivo} {
		if err := s.Refrescar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a := m.anuncio(k, 3, dir, t0*1000)
	for _, s := range []*Seguidor{suyo, vivo} {
		if _, err := s.Poner(ctx, a); err != nil || s.URL(3) != dir {
			t.Fatal(err, s.URL(3))
		}
	}
	// El relevo la renueva una hora después.
	m.ahora = m.ahora.Add(time.Hour)
	m.c.sentar(3, k, t0+3600)
	for _, s := range []*Seguidor{suyo, vivo} {
		if err := s.Refrescar(ctx); err != nil {
			t.Fatal(err)
		}
		if s.URL(3) != dir {
			t.Fatal("quien ya lo sabía lo ha olvidado")
		}
	}
	// Alguien arranca ahora y copia los anuncios de los demás.
	nuevo := m.seguidor(nil)
	if err := nuevo.Refrescar(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := nuevo.Poner(ctx, *suyo.Lista().Sillas[3].Sobre); err != nil || nuevo.URL(3) != dir {
		t.Fatalf("quien arranca ahora no lo admite: %v %q", err, nuevo.URL(3))
	}
	// Por eso su servidor no tiene que firmarlo de nuevo.
	if ms, _, err := suyo.Anunciar(ctx, k, 3, dir); err != nil || ms != t0*1000 {
		t.Fatalf("lo ha vuelto a firmar con hora %d (%v)", ms, err)
	}
}

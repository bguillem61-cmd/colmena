//go:build !linux

package ensenar

import (
	"errors"
	"testing"
	"time"

	"colmena/interno/tipos"
)

// Fuera de Linux todavía no se puede ni enseñar ni llevar una mesa. Quien lo intente lo sabe enseguida, y no se queda para siempre volviéndolo a intentar.
func TestFueraDeLinuxSeDiceYSeAcaba(t *testing.T) {
	u := mesaDePega{nombre: "a", manifiesto: conocido, formato: "q4", abierta: true}.abrir(t)
	b := &Buscador{Fijas: []string{u}, Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return tipos.Manifiesto{}, true }}
	falso := &Prueba{Python: "/no/hay", Codigo: t.TempDir(), Disco: 1}
	x, err := Nuevo(Config{Datos: t.TempDir(), Firmante: deMentira{}, Prueba: falso, Buscador: b})
	if err != nil {
		t.Fatal(err)
	}
	for que, f := range map[string]func() error{
		"enseñar": func() error { return x.Correr(t.Context()) },
		"poner una mesa": func() error {
			return LlevarMesa(t.Context(), ConfigMesa{Datos: t.TempDir(), Firmante: deMentira{}, Prueba: falso, Buscador: b, URL: "http://127.0.0.1:1"})
		},
	} {
		sale := make(chan error, 1)
		go func() { sale <- f() }()
		select {
		case err := <-sale:
			var a *Averia
			if !errors.As(err, &a) || !a.Fija {
				t.Errorf("%s: %v", que, err)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s: se queda esperando", que)
		}
	}
}

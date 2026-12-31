package cadena

import (
	"context"
	"strings"
	"testing"
)

// Los accesos de red.json son de empresas que un día los cierran, y en los contratos no se pueden cambiar. Cuando pase, quien lleva un puesto o una puerta tiene que poder seguir con otros sin esperar a una versión nueva
// del programa, que también se aprueba por la cadena.
func TestConOtrosAccesosSeSigue(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	m.red.RPC = nil
	for range 3 {
		e := nuevoEspejo(t, m.url, nil)
		e.caido.Store(true)
		m.red.RPC = append(m.red.RPC, e.url())
	}
	_, err := Abrir(context.Background(), m.red, nil)
	esperaError(t, err, ErrNadieResponde)

	mios := []string{nuevoEspejo(t, m.url, nil).url(), nuevoEspejo(t, m.url, mentir).url(), nuevoEspejo(t, m.url, nil).url()}
	t.Setenv(variableAccesos, strings.Join(mios, " , "))
	c, err := abrir(context.Background(), m.red, nil)
	debe(t, err)
	if _, err := c.Presupuesto(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	for i, p := range c.Puntos() {
		if "http://"+p.Nombre != mios[i] {
			t.Fatalf("pregunta a %s", p.Nombre)
		}
	}
	if c.SoloUno() {
		t.Fatal("con tres sigue haciendo falta que digan lo mismo dos")
	}
}

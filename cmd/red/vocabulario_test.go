package main

import (
	"context"
	"errors"
	"os"
	"testing"

	"colmena/interno/perfil"
	"colmena/interno/sobre"
)

// La red definitiva pide un vocabulario para releer lo que escribe quien enseña. Si el programa no lo llevara, en una red recién nacida no lo tendría nadie: no se podría comprobar, ni cobrar.
func TestElProgramaLlevaElVocabularioDeLaRedDefinitiva(t *testing.T) {
	sha := perfil.Perfiles["definitivo"].Ensenar.Vocabulario
	b, err := vocabularioPropio(sha)
	if err != nil || sobre.ID(b) != sha {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	if _, err := vocabularioPropio(sobre.ID([]byte("otro"))); err == nil {
		t.Error("da el suyo por cualquier otro")
	}
	// Y quien comprueba las carreras lo usa sin pedírselo a nadie.
	d := t.TempDir()
	r, err := vocabulario(context.Background(), sha, d, func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no hay ninguna puerta") })
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(r); err != nil || sobre.ID(b) != sha {
		t.Error("no lo deja bien en el disco:", err)
	}
}

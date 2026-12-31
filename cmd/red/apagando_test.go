package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Al apagar un servidor se corta lo que estuviera haciendo. Eso no es un fallo, y quien lo lee al volver a encenderlo no tiene que buscar qué se ha roto. Lo demás se sigue diciendo.
func TestApagarNoEsUnFallo(t *testing.T) {
	ctx, apaga := context.WithCancel(t.Context())
	var b bytes.Buffer
	reg := slog.New(callaAlApagar{slog.NewTextHandler(&b, nil), ctx}).With("puesto", 3)
	cortado := fmt.Errorf("no llego a la cadena: %w", context.Canceled)
	dice := func() string {
		b.Reset()
		reg.Warn("no puedo seguir", "error", cortado)
		reg.Warn("no puedo seguir: " + cortado.Error())
		reg.Error("se ha roto el disco", "error", errors.New("sin sitio"))
		reg.Info("apagando", "por", cortado)
		return b.String()
	}
	if s := dice(); strings.Count(s, "\n") != 4 {
		t.Error("en marcha se dice todo: ", s)
	}
	apaga()
	if s := dice(); strings.Count(s, "\n") != 2 || !strings.Contains(s, "se ha roto el disco") || !strings.Contains(s, "level=INFO") {
		t.Error("al apagar sobra o falta algo: ", s)
	}
}

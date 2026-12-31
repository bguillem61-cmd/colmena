package main

import (
	"strings"
	"testing"

	"colmena/interno/aspirantes"
)

// La nota de una aspirante dice cuánto supera a la que contesta; la de esa, cuánto ha mejorado ella.
func TestLoQueSeDiceDeUnaNota(t *testing.T) {
	for _, c := range []struct {
		x    unaIA
		dice string
	}{
		{unaIA{}, "sin nota"},
		{unaIA{Nota: &notaDeIA{Semana: 3, Mejora: 4000}}, "en la semana 3 no superó a la que contestaba"},
		{unaIA{Nota: &notaDeIA{Semana: 3, Supera: 5250, Mejora: 900}}, "en la semana 3 superó a la que contestaba por 5,2 puntos"},
		{unaIA{Contesta: true, Nota: &notaDeIA{Semana: 0, Mejora: 2400}}, "en la semana 0 mejoró 2,4 puntos"},
	} {
		if s := c.x.frase(); s != c.dice {
			t.Errorf("%q en vez de %q", s, c.dice)
		}
	}
}

// Cuando la red se quedó con la IA de siempre, que no tiene fichero, lo que pide es lo de la aspirante que lleva su mismo modelo, y no lo de otra.
func TestMismoModelo(t *testing.T) {
	l := aspirantes.Dentro()
	if len(l) < 2 || mismoModelo(l[0], l[1]) || !mismoModelo(l[1], l[1]) {
		t.Fatal("no distingue los modelos de las que trae el programa")
	}
	for _, a := range l {
		if m, _ := a.Modelo(); strings.Contains(m.Modelo.Nombre, "35B") && a.Pide.Tarjeta != 24 || strings.Contains(m.Modelo.Nombre, "4B (") && a.Pide.Tarjeta != 16 {
			t.Errorf("%s pide %+v", m.Modelo.Nombre, a.Pide)
		}
	}
}

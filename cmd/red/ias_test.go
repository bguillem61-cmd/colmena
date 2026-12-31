package main

import (
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/perfil"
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

// Mientras una aspira, su carrera la abre cualquiera. En cuanto es la IA de la red, también para quien la eligió antes, solo se cobra en la que abren los puestos.
func TestDondeSeCobra(t *testing.T) {
	a := aspirantes.Dentro()[0]
	puestos := &puestosDeLaRed{m: map[string]bool{"0xpuesto": true}}
	de := func(abre, aspirante, parte string) ensenar.Mesa {
		return ensenar.Mesa{Abre: abre, Aspirante: aspirante, Receta: a.Receta, ParteDe: parte}
	}
	aspira, ya, sinElegir := &iaDe{red: &perfil.Red{}, fija: &a}, &iaDe{red: &perfil.Red{Aspirante: a.ID()}, fija: &a}, &iaDe{red: &perfil.Red{Aspirante: a.ID()}}
	for _, c := range []struct {
		que string
		ia  *iaDe
		m   ensenar.Mesa
		si  bool
	}{
		{"aspira, y la abre cualquiera", aspira, de("0xana", a.ID(), ""), true},
		{"aspira, y parte de otro sitio", aspira, de("0xana", a.ID(), strings.Repeat("9", 64)), false},
		{"es de otra", aspira, de("0xana", "", ""), false},
		{"ya es la de la red, y la abre cualquiera", ya, de("0xana", a.ID(), ""), false},
		{"ya es la de la red, y la abre un puesto", ya, de("0xpuesto", a.ID(), ""), true},
		{"la de la red, abierta por cualquiera", sinElegir, de("0xana", a.ID(), ""), false},
		{"la de la red, de un puesto", sinElegir, de("0xpuesto", a.ID(), ""), true},
	} {
		if por := seCobraria(c.ia, puestos)(c.m); (por == "") != c.si {
			t.Errorf("%s: %q", c.que, por)
		}
	}
}

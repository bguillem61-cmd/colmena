package main

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/guarda"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
)

// conservar guarda aquí las cuentas de todas las semanas pagadas y se las devuelve a los puestos que no las tengan. Lo hacen todas las puertas y quienes
// enseñan, y no solo quienes ayudan con la IA (interno/nodo): si desaparecen los nueve puestos con todo lo suyo, basta con que quede uno cualquiera.
func conservar(ctx context.Context, datos string, red perfil.Red, cadena any, h *http.Client, puertas func() []string, dadas func(int)) {
	k, hay := cadena.(guarda.Cadena)
	if !hay || red.Contratos.Liquidador == "" {
		return
	}
	liquidador, cada := strings.ToLower(red.Contratos.Liquidador), guarda.Cada(red.Perfil.Dia)
	g := &guarda.Guarda{Dir: guarda.Carpeta(datos, liquidador), Red: liquidador, Cadena: k, HTTP: h, Puertas: puertas}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(cada/2 + rand.N(cada)): // cada uno a su hora: miles a la vez tumbarían a las puertas
		}
		if v, _ := g.Dar(ctx); v.Devueltas > 0 { // lo que no se pueda guardar ahora se vuelve a pedir a la siguiente
			dadas(v.Devueltas)
		}
	}
}

// conservarMientras lo hace con lo que hay en esta carpeta de datos, hasta que se llame a lo que devuelve.
func conservarMientras(ctx context.Context, datos string, red *perfil.Red, dadas func(int)) context.CancelFunc {
	ctx, parar := context.WithCancel(ctx)
	if red == nil || red.Contratos.Liquidador == "" {
		return parar
	}
	h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	puertas, err := puertasDe(ctx, *red, datos, nil, h)
	if err != nil {
		return parar // enseñar no depende de esto
	}
	go conservar(ctx, datos, *red, vivas.AbrirPerezosa(*red), h, puertas, dadas)
	return parar
}

// queConserva es quien enseña desde la página: mientras lo hace, guarda además las cuentas de todos.
type queConserva struct {
	*ensenar.Ensenador
	datos string
	red   *perfil.Red
	dadas func(int)
}

func (q queConserva) Correr(ctx context.Context) error {
	defer conservarMientras(ctx, q.datos, q.red, q.dadas)()
	return q.Ensenador.Correr(ctx)
}

package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"colmena/interno/ensenar"
	"colmena/interno/guarda"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
)

// Si a una de las dos cadenas de verdad le falta algo de lo que hay que leer, no se guardaría, y nadie lo diría: que no compile.
var _, _ guarda.ConPendiente = (*vivas.Perezosa)(nil), (*cadenaPerezosa)(nil)

// conservar guarda aquí las cuentas de todas las semanas pagadas y se las devuelve a los puestos que no las tengan. Lo hacen todas las puertas y quienes
// enseñan, y no solo quienes ayudan con la IA (interno/nodo): si desaparecen los nueve puestos con todo lo suyo, basta con que quede uno cualquiera.
func conservar(ctx context.Context, datos string, red perfil.Red, cadena any, h *http.Client, puertas func() []string, dadas func(int)) {
	k, hay := cadena.(guarda.Cadena)
	if !hay || red.Contratos.Liquidador == "" {
		return
	}
	liquidador := strings.ToLower(red.Contratos.Liquidador)
	g := &guarda.Guarda{Dir: guarda.Carpeta(datos, liquidador), Red: liquidador, Cadena: k, HTTP: h, Puertas: puertas}
	for vuelta := 0; ; vuelta++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(guarda.Espera(red.Perfil.Dia, vuelta)):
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

// semanasConHistoria: a quien lleva más sin cobrar por enseñar ya no se le cuenta. Son las que tarda en no quedar nada de lo que enseñó en la media de ocho semanas con la que se paga (interno/libro).
const semanasConHistoria = 15

// conHistoria da las cuentas que han cobrado hace poco por enseñar a la IA de la red, según las que se guardan en este ordenador, que ya están comprobadas con el contrato.
func conHistoria(datos string, red perfil.Red) func() map[string]bool {
	g := guarda.Guarda{Dir: guarda.Carpeta(datos, strings.ToLower(red.Contratos.Liquidador))}
	var mu sync.Mutex
	de := map[uint32][]string{}
	return func() map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		ahora, son := uint32(max(0, (time.Now().Unix()-red.Contratos.Genesis)/max(red.Perfil.Epoca(), 1))), map[string]bool{}
		for e := ahora - min(ahora, semanasConHistoria); e < ahora; e++ {
			l, leida := de[e]
			if !leida {
				b, err := g.Leer(e)
				if err != nil || b == nil {
					continue
				}
				r, err := libro.LeerResumen(libro.Cola(b)) // quién cobró está al final: enteras, las de cien ordenadores son 63 MB
				if err != nil {
					continue
				}
				if x := r.Ensenado; x != nil && x.U != nil && x.U.Sign() > 0 {
					for _, c := range x.Cuentas {
						l = append(l, strings.ToLower(sobre.Dir(c.Cuenta)))
					}
				}
				de[e] = l
			}
			for _, c := range l {
				son[c] = true
			}
		}
		return son
	}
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

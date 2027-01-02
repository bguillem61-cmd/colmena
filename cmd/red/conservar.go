package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"colmena/interno/app"
	"colmena/interno/ensenar"
	"colmena/interno/guarda"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"

	"github.com/ethereum/go-ethereum/common"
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

// conocidosDe da la gente conocida de esta semana (libro.Ensenaban.Conocida) con lo que hay en este ordenador: las cuentas pagadas que guarda, ya comprobadas con el contrato, y la lista con la que nació la red, que se pide a las puertas una
// vez, mientras cuente. Es la misma con la que los puestos deciden cuál se examina. Si aquí falta alguna semana vale lo que haya; si no hay ninguna, no se sabe de nadie.
func conocidosDe(datos string, red perfil.Red, puertas func() []string) func() map[common.Address]int64 {
	g := guarda.Guarda{Dir: guarda.Carpeta(datos, strings.ToLower(red.Contratos.Liquidador))}
	var mu sync.Mutex
	de, lista, pedida := map[uint32]*libro.Resumen{}, map[common.Address]int64(nil), time.Time{}
	return func() map[common.Address]int64 {
		mu.Lock()
		defer mu.Unlock()
		ahora, falta := uint32(max(0, (time.Now().Unix()-red.Contratos.Genesis)/max(red.Perfil.Epoca(), 1))), false
		h, _ := libro.HistoriaDeEnsenar(ahora, func(e uint32) (*libro.Resumen, error) {
			r, leida := de[e]
			if leida {
				return r, nil
			}
			b, err := g.Leer(e)
			if err == nil && b != nil {
				r, err = libro.LeerResumen(libro.Cola(b)) // quién cobró está al final: enteras, las de cien ordenadores son 63 MB
			}
			if err != nil || !g.Sabida(e) {
				falta = true
				return nil, nil
			}
			if r != nil {
				r = &libro.Resumen{Ensenado: r.Ensenado, Aspirante: r.Aspirante}
			}
			de[e] = r
			return r, nil
		})
		if h == nil && falta { // alguien ha podido cobrar ya, y aquí no se sabe
			return nil
		}
		if lista == nil && red.Historia != "" && h.ConLista() && time.Since(pedida) > 15*time.Second {
			pedida = time.Now()
			ctx, fin := context.WithTimeout(context.Background(), 10*time.Second)
			defer fin()
			if b, err := app.FicheroPorResumen(ctx, datos, puertas(), red.Historia); err == nil {
				lista, _ = libro.LeerConocidos(b)
			}
		}
		return h.Conocida(lista)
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

package enlace

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"colmena/interno/azar"
	"colmena/interno/perfil"
)

// AbrirAzar da la fuente de azar público que pide red.json. El azar falso solo existe en los programas
// compilados para pruebas y solo con el perfil «local».
func AbrirAzar(r perfil.Red) (azar.Fuente, error) {
	switch {
	case r.Azar == "", r.Azar == "drand":
		return azar.Nuevo(), nil
	case strings.HasPrefix(r.Azar, "falso:") && r.Perfil.Nombre == "local":
		return azarFalso(strings.TrimPrefix(r.Azar, "falso:"))
	}
	return nil, errors.New("red.json pide un azar público que este programa no conoce")
}

// ConPuertas pide el azar público a la vez a donde siempre y a las puertas de la red, que dan el del orden de los puestos (GET /v1/azar/{ronda}): hay quien enseña en casa y no llega a drand. Vale lo primero que llegue con la firma de esa ronda, así que
// una puerta puede no darlo, pero no dar otro.
type ConPuertas struct {
	Azar    azar.Fuente
	HTTP    *http.Client
	Puertas func() []string
}

func (c ConPuertas) Pedir(ctx context.Context, ronda uint64) (azar.Valor, error) {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	type sale struct {
		v   azar.Valor
		err error
	}
	llega := make(chan sale, 2)
	for _, f := range []func(context.Context, uint64) (azar.Valor, error){c.Azar.Pedir, c.deUnaPuerta} {
		go func() {
			v, err := f(ctx, ronda)
			llega <- sale{v, err}
		}()
	}
	var fallos []error
	for range 2 {
		x := <-llega
		if x.err == nil {
			return x.v, nil
		}
		fallos = append(fallos, x.err)
	}
	return azar.Valor{}, errors.Join(fallos...)
}

func (c ConPuertas) deUnaPuerta(ctx context.Context, ronda uint64) (azar.Valor, error) {
	l, fallo := c.Puertas(), errors.New("no conozco ninguna puerta")
	for _, u := range l[:min(len(l), 6)] {
		v, err := c.deEsta(ctx, strings.TrimRight(u, "/"), ronda)
		if err == nil {
			return v, nil
		}
		fallo = fmt.Errorf("%s: %w", u, err)
	}
	return azar.Valor{}, fallo
}

func (c ConPuertas) deEsta(ctx context.Context, puerta string, ronda uint64) (azar.Valor, error) {
	ctx, fin := context.WithTimeout(ctx, 3*time.Second)
	defer fin()
	var x struct {
		Firma string `json:"signature"`
	}
	if _, err := Pedir(ctx, c.HTTP, http.MethodGet, fmt.Sprintf("%s/v1/azar/%d", puerta, ronda), nil, &x, 4096); err != nil {
		return azar.Valor{}, err
	}
	f, err := hex.DecodeString(x.Firma)
	if err != nil {
		return azar.Valor{}, err
	}
	a, err := azar.Comprobar(ronda, f)
	return azar.Valor{Ronda: ronda, Firma: f, Azar: a}, err
}

package carreras

import (
	"context"
	"errors"
	"testing"
	"time"

	"colmena/interno/premios"
)

// Lo que solo se comprueba para decirlo en la página Estado va detrás de todo, también de las aspirantes: si llega la de una, se corta, y mientras se comprueba la de una, ni empieza. Un puesto abría doce carreras de la IA de la red que no valían para nada, y las aspirantes esperaban a que se
// comprobaran todas.
func TestLoQueSoloSeDiceVaDetrasDeLasAspirantes(t *testing.T) {
	ctx, f := t.Context(), &comprobadorFalso{}
	suya, red := abiertaPor(t, "aspirante 1", quien("uno"), 2), abiertaPor(t, "la de la red", quien("puesto 1"), 2)
	empieza, libre := make(chan string, 9), make(chan struct{})
	g := guarda(t, f, func(x *Config) {
		x.Mesas, x.Reservada, x.Aspirante = mesas(vigilar(t, suya).URL, vigilar(t, red).URL), delPuesto("puesto 1"), deAspirantes
		de := x.Comprobar
		x.Comprobar = func(ctx context.Context, carpeta string, desde, hasta int64) (Comprobada, error) {
			r, err := premios.Abrir(carpeta, "")
			if err != nil {
				return Comprobada{}, err
			}
			empieza <- r.Conf.ID
			select {
			case <-libre:
				return de(ctx, carpeta, desde, hasta)
			case <-ctx.Done():
				return Comprobada{}, ctx.Err()
			}
		}
	})
	g.Paso(ctx)
	pide := func(ctx context.Context, id, ultimo string) chan error {
		sale := make(chan error, 1)
		go func() { _, err := g.Semana(ctx, id, ultimo, 0, 9999); sale <- err }()
		return sale
	}
	espera := func(sale chan error) error {
		t.Helper()
		select {
		case err := <-sale:
			return err
		case <-time.After(20 * time.Second):
			t.Fatal("no acaba")
			return nil
		}
	}
	paraDecirlo := pide(Detras(ctx), red.ID, red.Ultimo())
	if id := <-empieza; id != red.ID {
		t.Fatal("empieza por ", id)
	}
	laDeUna := pide(ctx, suya.ID, suya.Ultimo())
	if err := espera(paraDecirlo); !errors.Is(err, ErrSinComprobar) {
		t.Error("al llegar la de una aspirante no se corta:", err)
	}
	if id := <-empieza; id != suya.ID {
		t.Fatal("y no va la de la aspirante: ", id)
	}
	if err := espera(pide(Detras(ctx), red.ID, red.Ultimo())); !errors.Is(err, ErrSinComprobar) {
		t.Error("se queda esperando a que acabe la de la aspirante:", err)
	}
	close(libre)
	if err := espera(laDeUna); err != nil {
		t.Error("la de la aspirante se ha cortado:", err)
	}
	if err := espera(pide(Detras(ctx), red.ID, red.Ultimo())); err != nil {
		t.Error("después no se comprueba:", err)
	}
}

package cadena

// Historia de las sillas: quién ha ocupado cada una y desde cuándo. Sirve para saber qué firmas valían
// en cada momento sin leer el historial de avisos de la cadena.

import (
	"context"
	"errors"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// CambioSilla dice quién ocupa una silla (0 a 8) desde una fecha. La lista solo crece y va en orden: los
// nueve primeros son los titulares del principio.
type CambioSilla struct {
	Silla int
	Desde int64
	Quien common.Address
}

// cambiosPorPagina es cuántos se piden de una vez. Es variable para que las pruebas usen páginas cortas.
var cambiosPorPagina = 200

// historia guarda lo ya leído: como la lista solo crece, después basta con pedir lo nuevo.
type historia struct {
	mu sync.Mutex
	l  []CambioSilla
}

func (h *historia) leer() []CambioSilla {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]CambioSilla(nil), h.l...)
}

// Cambios devuelve la historia entera de las sillas. La primera vez la pide toda; después, solo lo
// nuevo, comprobando que lo último que ya tenía sigue siendo igual.
func (c *Cliente) Cambios(ctx context.Context) ([]CambioSilla, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	l, total := c.historia.leer(), -1 // -1 = todavía no se sabe cuántos hay
	if len(l) > 0 {
		nuevos, t, err := c.paginaCambios(ctx, b, len(l)-1)
		if err != nil {
			return nil, err
		}
		switch {
		case t < len(l):
			return l, nil // ese bloque es algo anterior al último que miramos: ya sabemos más que él
		case len(nuevos) > 0 && nuevos[0] == l[len(l)-1]:
			l, total = append(l, nuevos[1:]...), t
		default:
			l = nil // la cadena ha vuelto atrás y lo guardado no vale: se pide todo otra vez
		}
	}
	for total < 0 || len(l) < total {
		nuevos, t, err := c.paginaCambios(ctx, b, len(l))
		if err != nil {
			return nil, err
		}
		if len(nuevos) == 0 {
			return nil, errCambios
		}
		l, total = append(l, nuevos...), t
	}
	if len(l) < 9 {
		return nil, errCambios
	}
	c.historia.mu.Lock()
	c.historia.l = append([]CambioSilla(nil), l...)
	c.historia.mu.Unlock()
	return l, nil
}

var errCambios = errors.New("respuesta que no entiendo de Liquidador.cambios")

func (c *Cliente) paginaCambios(ctx context.Context, b bloque, desde int) ([]CambioSilla, int, error) {
	r, err := c.verTodo(ctx, b, cLiquidador, "cambios", big.NewInt(int64(desde)), big.NewInt(int64(cambiosPorPagina)))
	if err != nil {
		return nil, 0, err
	}
	total, ok := r[1].(*big.Int)
	if !ok || !total.IsInt64() || total.Int64() > 1<<31-1 {
		return nil, 0, errCambios
	}
	type cambio struct {
		Silla uint8
		Desde *big.Int
		Quien common.Address
	}
	var l []CambioSilla
	for _, x := range *abi.ConvertType(r[0], new([]cambio)).(*[]cambio) {
		if x.Silla > 8 || !x.Desde.IsInt64() || x.Quien == (common.Address{}) {
			return nil, 0, errCambios
		}
		l = append(l, CambioSilla{int(x.Silla), x.Desde.Int64(), x.Quien})
	}
	return l, int(total.Int64()), nil
}

// Cambios devuelve la historia de las sillas de la cadena de memoria.
func (m *Memoria) Cambios(ctx context.Context) ([]CambioSilla, error) {
	return mirar(ctx, m, func(n *nucleo) []CambioSilla { return append([]CambioSilla(nil), n.cambios...) })
}

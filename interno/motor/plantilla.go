package motor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/tipos"
)

// Entrada construye las fichas exactas de una conversación con la plantilla del manifiesto.
//
// Formato: inicio, y por cada mensaje: abre_turno, rol+texto, cierra_turno, entre. Al final,
// abre_turno y el rol del asistente. El texto de las personas y de los ejercicios se convierte sin
// interpretar fichas especiales, así que nadie puede cerrar su turno ni hacerse pasar por el sistema.
func Entrada(ctx context.Context, m Motor, man tipos.Manifiesto, mensajes []Mensaje) ([]int32, error) {
	if len(mensajes) == 0 {
		return nil, errors.New("la conversación está vacía")
	}
	if len(man.Plantilla.AbreTurno) == 0 || len(man.Plantilla.CierraTurno) == 0 {
		return nil, errors.New("el manifiesto no trae la plantilla del modelo")
	}
	pl := man.Plantilla
	entre, err := m.Fichas(ctx, pl.Entre)
	if err != nil {
		return nil, err
	}
	r := append([]int32{}, pl.Inicio...)
	for i, x := range mensajes {
		var rol string
		switch x.Rol {
		case "sistema":
			if i != 0 {
				return nil, errors.New("las instrucciones del sistema solo pueden ir al principio")
			}
			rol = pl.Sistema
		case "usuario":
			rol = pl.Usuario
		case "asistente":
			rol = pl.Asistente
		default:
			return nil, fmt.Errorf("papel desconocido en la conversación: %q", x.Rol)
		}
		f, err := m.Fichas(ctx, rol+recortar(x.Texto))
		if err != nil {
			return nil, err
		}
		r = append(append(append(append(r, pl.AbreTurno...), f...), pl.CierraTurno...), entre...)
	}
	if mensajes[len(mensajes)-1].Rol != "usuario" {
		return nil, errors.New("el último mensaje tiene que ser de quien pregunta")
	}
	f, err := m.Fichas(ctx, pl.Asistente)
	if err != nil {
		return nil, err
	}
	return append(append(r, pl.AbreTurno...), f...), nil
}

// recortar quita los espacios de los extremos igual que la plantilla oficial del modelo.
func recortar(s string) string {
	return strings.TrimFunc(s, func(c rune) bool {
		return c == ' ' || c >= '\t' && c <= '\r' || c >= 0x1c && c <= 0x1f || c == 0x85 || c == 0xa0
	})
}

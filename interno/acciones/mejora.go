package acciones

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// semanasDeNota son las que se miran hacia atrás para encontrar la nota de lo que se quiere sumar al modelo.
const semanasDeNota = 60

// ErrSinNota: lo que se quiere sumar al modelo no lo ha examinado nadie.
var ErrSinNota = errors.New("eso no lo ha examinado nadie: hace falta que los puestos aprueben antes su nota")

// ErrSinRegistros: quien lo mira no tiene los registros de la carrera, o aún no los ha comprobado.
var ErrSinRegistros = errors.New("este puesto no tiene los registros de esa carrera, o todavía no los ha comprobado")

// RevisarMejora mira lo que un cambio de modelo le suma al de todos. En una red que paga por enseñar solo puede ser algo que haya aprendido ella: con una nota
// aprobada que diga que mejora lo que se usa ahora, que sea lo que había en ese paso de su carrera, y con el fichero que abre el motor igual, byte a byte, que el que
// sale de ahí. v es la vigencia nueva y nuevo, la ficha de su modelo.
func RevisarMejora(ctx context.Context, con Config, l vigencias.Lista, v vigencias.Vigencia, nuevo tipos.Manifiesto) error {
	if con.Red.Perfil.Ensenar.Parte == 0 {
		return nil
	}
	antes, _, err := mejoras.Ficha(ctx, con.Traer, l.Ultima())
	if err != nil {
		return err
	}
	switch p := nuevo.Parche; {
	case !mejoras.Suma(nuevo, antes):
		return nil // suma lo mismo que ahora, o no suma nada
	case !strings.EqualFold(antes.Modelo.Sha256, nuevo.Modelo.Sha256):
		return errors.New("cambia a la vez el modelo y lo aprendido, que era para el de antes: primero uno y después lo otro")
	case p.Aprendido == "":
		return errors.New("la ficha no dice de qué fichero salió lo que se le suma al modelo")
	}
	n, err := NotaDe(ctx, con, func(n notas.Nota) bool { return n.Despues == strings.ToLower(nuevo.Parche.Aprendido) })
	switch {
	case err != nil:
		return err
	case n.Mejora <= 0:
		return fmt.Errorf("según la nota de la semana %d, con eso el modelo no mejora", n.Semana)
	case n.Antes != antes.Parche.Sigue():
		return fmt.Errorf("la nota de la semana %d dice que mejora otra cosa, no lo que usa ahora la red: esa carrera partió de antes", n.Semana)
	}
	comprobar := con.Mejora
	if comprobar == nil {
		comprobar = func(ctx context.Context, nuevo, antes tipos.Manifiesto) (string, error) {
			return mejoras.Comprobar(ctx, con.Traer, nuevo, antes)
		}
	}
	huella, err := comprobar(ctx, nuevo, antes)
	if err != nil {
		return err
	}
	// La nota ya comprobó que salió de esa carrera, y los registros de una carrera pagada se borran al mes: que falten no es motivo para negarse. Que digan otra cosa, sí.
	if con.Paso != nil {
		if p, err := con.Paso(ctx, n.Carrera, n.Apunte); err == nil && p.Huella != huella {
			return errors.New("eso no es lo que había aprendido esa carrera en el paso que dice su nota")
		} else if err != nil && con.Solo {
			return fmt.Errorf("%w (%w)", ErrSinRegistros, err)
		}
	}
	if !con.Solo {
		return nil
	}
	return mejoras.SoloEso(ctx, con.Traer, l.Ultima(), v)
}

// NotaDe busca la última nota aprobada que cumpla algo.
func NotaDe(ctx context.Context, con Config, es func(notas.Nota) bool) (*notas.Aprobada, error) {
	ahora, err := con.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	c, p := con.Red.Contratos, con.Red.Perfil
	hoy := max(ahora-c.Genesis, 0) / p.Epoca()
	for e := hoy; e >= 0 && e > hoy-semanasDeNota; e-- {
		var n *notas.Aprobada
		var err error
		if con.DeLaSemana != nil {
			n, err = con.DeLaSemana(ctx, uint32(e))
		} else {
			n, _, err = notas.DeLaSemana(ctx, con.Red, con.Cadena, con.Traer, uint32(e), c.Genesis+(e+1)*p.Epoca()+diasMadurez*p.Dia)
		}
		if err != nil {
			return nil, err
		}
		if n != nil && es(n.Nota) {
			return n, nil
		}
	}
	return nil, ErrSinNota
}

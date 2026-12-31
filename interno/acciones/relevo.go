package acciones

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/examenes"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// El relevo: que una aspirante (interno/aspirantes) pase a ser la IA de la red porque la ha superado en el examen. No lo decide nadie: sale de las notas aprobadas, y a todos los puestos les sale lo mismo.

// MinimoRelevo es cuánto tiene que superar una aspirante a la IA de la red para ocupar su sitio, en milésimas de punto.
const MinimoRelevo = 5_000

// MinimoMejora es lo que tiene que mejorar la IA de la red para que los puestos propongan ellos solos usar lo que ha aprendido. Cada cambio borra lo que aún no se había pagado, porque el margen del examen se
// vuelve a restar: con muchos cambios pequeños se paga mucho menos. En las redes que son pruebas nuestras basta con cualquier mejora: duran poco.
func MinimoMejora(p perfil.Perfil) int64 {
	switch {
	case p.Ensenar.Minimo > 0:
		return p.Ensenar.Minimo
	case p.Publico():
		return MinimoRelevo
	}
	return 1
}

// semanasDeRelevo son las que se miran hacia atrás. Una nota tarda en aprobarse tres semanas como mucho.
const semanasDeRelevo = 8

// Relevo es la aspirante que tiene que pasar a ser la IA de la red, con la nota con la que ha ganado.
type Relevo struct {
	Ella aspirantes.Aspirante
	Nota notas.Aprobada
}

// ElRelevo dice cuál toca, o nil. Tiene que superar en 5 puntos o más a la IA que usa ahora la red, también en su última nota, y cuenta la semana más nueva (manda). Si es otro modelo, dos semanas seguidas. Si hay varias, la que más
// respaldo tenga: lo que aprende una es público, y si contara antes cuánto supera, bastaría con copiarlo y enseñarle un poco más para quitarle el sitio. Después, la que más la supere, y la de menor nombre. Una que ya
// pararon tres puestos no vuelve sola. El error es que no se puede saber.
func ElRelevo(ctx context.Context, con Config, l vigencias.Lista) (*Relevo, error) {
	ahora, err := con.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	antes, _, err := mejoras.Ficha(ctx, con.Traer, l.Ultima())
	if err != nil {
		return nil, err
	}
	hoy := max(ahora-con.Red.Contratos.Genesis, 0) / con.Red.Perfil.Epoca()
	var ultima *Relevo         // la que gana en las semanas más nuevas que esta
	yaNo := map[string]int64{} // en una semana más nueva ya no la supera: el respaldo que tenía entonces
	for e := hoy; e >= 0 && e > hoy-semanasDeRelevo; e-- {
		notas, err := con.deAspirantes(ctx, uint32(e))
		if err != nil {
			return nil, err
		}
		var gana *Relevo
		var faltan []error
		for _, n := range notas {
			if tarde, err := con.seAproboDespues(ctx, n); err != nil {
				return nil, err
			} else if tarde {
				continue
			}
			if n.Supera < MinimoRelevo {
				yaNo[n.Aspirante] = max(yaNo[n.Aspirante], n.Respaldo)
				continue
			}
			if r, hay := yaNo[n.Aspirante]; hay && manda(r, n.Respaldo) || ultima != nil && manda(ultima.Nota.Respaldo, n.Respaldo) || gana != nil && cmp.Or(cmp.Compare(gana.Nota.Respaldo, n.Respaldo), cmp.Compare(gana.Nota.Supera, n.Supera), cmp.Compare(n.Aspirante, gana.Nota.Aspirante)) > 0 {
				continue
			}
			a, vale, err := con.puedeRelevar(ctx, l, n, antes)
			if err != nil {
				faltan = append(faltan, fmt.Errorf("la aspirante %.12s…: %w", n.Aspirante, err))
			} else if vale {
				gana = &Relevo{a, n}
			}
		}
		if ultima = cmp.Or(gana, ultima); len(faltan) > 0 {
			return ultima, errors.Join(faltan...)
		}
	}
	return ultima, nil
}

// manda dice si una nota más nueva cuenta más que otra de antes: si tiene al menos la mitad de su respaldo. Sin eso, en cuanto una semana no le enseñara nadie de los de siempre a la que ha ganado, cualquiera con
// dos cuentas le quitaría lo ganado con otra carrera suya sin enseñarle nada, u ocuparía el sitio con una copia de lo que aprendió, que es público.
func manda(nueva, vieja int64) bool { return nueva >= vieja-nueva }

// seAproboDespues dice si una nota se aprobó cuando lo que se mira ya estaba anunciado: quien lo firmó no la conocía.
func (con Config) seAproboDespues(ctx context.Context, n notas.Aprobada) (bool, error) {
	if con.Anunciada == 0 {
		return false, nil
	}
	x, err := con.Cadena.Aprobado(ctx, notas.ClaveDe(n.Aspirante, n.Semana))
	return x.Cuando > con.Anunciada, err
}

// puedeRelevar mira lo demás de una que supera a la IA de la red lo suficiente.
func (con Config) puedeRelevar(ctx context.Context, l vigencias.Lista, n notas.Aprobada, antes tipos.Manifiesto) (a aspirantes.Aspirante, vale bool, err error) {
	if n.Aspirante == l.IA(l.Ultima()) {
		return a, false, nil
	}
	if a, err = con.aspirante(ctx, n.Aspirante); err != nil {
		return a, false, err
	}
	m, err := a.Modelo()
	if err != nil || a.Pide.Tarjeta > aspirantes.MaxTarjeta {
		return a, false, nil
	}
	tambienAntes := func() (bool, error) { // si la semana anterior también la superó
		if n.Semana == 0 {
			return false, nil
		}
		p, err := con.notaDeIA(ctx, n.Aspirante, n.Semana-1)
		return p != nil && p.Supera >= MinimoRelevo, err
	}
	if !strings.EqualFold(m.Modelo.Sha256, antes.Modelo.Sha256) {
		if dos, err := tambienAntes(); err != nil || !dos {
			return a, false, err
		}
	}
	if vale, err = con.comparadaConLaDeAhora(ctx, l, n.Semana, antes); err == nil && !vale {
		// Entre un examen y el siguiente, la red puede haber pasado a usar lo que aprendió la semana anterior: a eso ya lo superó en aquel examen. Sin esto, una red que mejorase cada poco tardaría mucho más en
		// dejar su sitio a otra mejor.
		if vale, err = tambienAntes(); err == nil && vale {
			vale, err = con.comparadaConLaDeAhora(ctx, l, n.Semana-1, antes)
		}
	}
	if err != nil || !vale {
		return a, false, err
	}
	if len(con.Paradas) > 0 {
		huella, err := con.huellaDe(ctx, n.Despues)
		if err != nil {
			return a, false, err
		}
		if err := pararon(ctx, con, n, huella, n.Antes, antes); errors.Is(err, ErrParada) {
			return a, false, nil
		} else if err != nil {
			return a, false, err
		}
	}
	return a, true, nil
}

// comparadaConLaDeAhora dice si en el examen de esa semana se comparó con la IA que usa ahora la red: o es la misma, o es lo que aprendió esa semana la propia red, que también hubo que superarlo.
func (con Config) comparadaConLaDeAhora(ctx context.Context, l vigencias.Lista, semana uint32, ahora tipos.Manifiesto) (bool, error) {
	red, ultima := con.Red, l.Ultima()
	deLaSemana, _ := l.LaDe(l.TurnoDesde(red.Contratos.Genesis + int64(semana)*red.Perfil.Epoca()))
	if l.IA(deLaSemana) != l.IA(ultima) {
		return false, nil
	}
	entonces, _, err := mejoras.Ficha(ctx, con.Traer, l.Antes(examenes.PlazosDe(red, semana).Abre))
	if err != nil {
		return false, err
	}
	usa := ahora.Parche.Sigue()
	if entonces.Parche.Sigue() == usa {
		return true, nil
	}
	n, err := con.notaDeIA(ctx, "", semana)
	return n != nil && n.Despues == usa, err
}

func (con Config) aspirante(ctx context.Context, id string) (aspirantes.Aspirante, error) {
	if a, dentro := aspirantes.Dentro().De(id); dentro {
		return a, nil
	}
	b, err := vigencias.Pedir(ctx, con.Traer, id, "")
	if err != nil {
		return aspirantes.Aspirante{}, fmt.Errorf("no consigo su fichero: %w", err)
	}
	return aspirantes.Leer(b)
}

// notaDeIA es la aprobada de una semana de una aspirante, o de la IA de la red si no se dice cuál. nil si no la hay.
func (con Config) notaDeIA(ctx context.Context, aspirante string, semana uint32) (n *notas.Aprobada, err error) {
	if aspirante == "" && con.DeLaSemana != nil {
		return con.DeLaSemana(ctx, semana)
	}
	c, p := con.Red.Contratos, con.Red.Perfil
	n, _, err = notas.DeLaSemana(ctx, con.Red, con.Cadena, con.Traer, semana, c.Genesis+(int64(semana)+1)*p.Epoca()+diasMadurez*p.Dia, aspirante)
	return n, err
}

// deAspirantes son las notas aprobadas de las aspirantes en una semana, por orden de su nombre. Cuáles hay lo dice la cadena: la dirección de cada nota lleva el nombre de la suya.
func (con Config) deAspirantes(ctx context.Context, semana uint32) (l []notas.Aprobada, err error) {
	if con.DeAspirantes != nil {
		return con.DeAspirantes(ctx, semana)
	}
	ahora, err := con.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	todas, err := con.Cadena.Acciones(ctx, 0)
	if err != nil {
		return nil, err
	}
	return NotasDeAspirantes(ctx, con, todas, ahora, semana)
}

// NotasDeAspirantes las busca entre todas las acciones que ha anunciado el Fondo.
func NotasDeAspirantes(ctx context.Context, con Config, todas []cadena.Anuncio, ahora int64, semana uint32) (l []notas.Aprobada, err error) {
	hay := map[string]bool{}
	for _, a := range todas {
		if n, es := NotaDeAccion(con.Red, a.Accion, ahora); es && n.Semana == semana && n.Aspirante() != "" && a.Estado(ahora, con.Red.Perfil.Dia) == cadena.AccionHecha {
			hay[n.Aspirante()] = true
		}
	}
	for a := range hay {
		n, err := con.notaDeIA(ctx, a, semana)
		if errors.Is(err, notas.ErrSinFichero) { // que se pierda la de una no decide por las demás
			continue
		} else if err != nil {
			return nil, err
		}
		if n != nil {
			l = append(l, *n)
		}
	}
	slices.SortFunc(l, func(a, b notas.Aprobada) int { return cmp.Compare(a.Aspirante, b.Aspirante) })
	return l, nil
}

// revisarRelevo mira una vigencia que cambia la IA de la red por otra: tiene que ser la aspirante que ha ganado, con justo lo que se le examinó.
func revisarRelevo(ctx context.Context, con Config, l vigencias.Lista, v vigencias.Vigencia, nuevo, antes tipos.Manifiesto) error {
	if v.Aspirante() == "" {
		return errors.New("quita la IA que usa ahora la red y no dice cuál la sustituye")
	}
	r, err := ElRelevo(ctx, con, l)
	switch {
	case r == nil && err != nil:
		return fmt.Errorf("no consigo saber si alguna aspirante supera a la IA de la red: %w", err)
	case r == nil:
		return errors.New("ninguna aspirante supera a la IA de la red lo suficiente: hacen falta 5 puntos, y si es otro modelo, dos semanas seguidas")
	case r.Ella.ID() != v.Aspirante():
		return fmt.Errorf("a la IA de la red la supera más otra aspirante, la %.12s…, en la semana %d", r.Ella.ID(), r.Nota.Semana)
	case nuevo.Parche == nil || strings.ToLower(nuevo.Parche.Aprendido) != r.Nota.Despues:
		return errors.New("no lleva lo que había aprendido esa aspirante cuando se la examinó")
	}
	huella, parteDe, err := con.esLoQueAprendio(ctx, r.Nota, nuevo, antes)
	if err != nil || !con.Solo {
		return err
	}
	if err := mejoras.SoloElRelevo(ctx, con.Traer, l.Ultima(), v, r.Ella); err != nil {
		return err
	}
	return pararon(ctx, con, r.Nota, huella, parteDe, antes)
}

// esLoQueAprendio mira que lo que se le suma al modelo sea, byte a byte, lo que sale de lo que examinó una nota, y que eso sea lo que había en ese paso de su carrera. Da su huella y de qué partió la carrera.
func (con Config) esLoQueAprendio(ctx context.Context, n notas.Aprobada, nuevo, antes tipos.Manifiesto) (huella, parteDe string, err error) {
	comprobar := con.Mejora
	if comprobar == nil {
		comprobar = func(ctx context.Context, nuevo, antes tipos.Manifiesto) (string, error) {
			return mejoras.Comprobar(ctx, con.Traer, nuevo, antes)
		}
	}
	if huella, err = comprobar(ctx, nuevo, antes); err != nil {
		return "", "", err
	}
	// La nota ya comprobó que salió de esa carrera, y los registros de una carrera pagada se borran al mes: que falten no es motivo para negarse. Que digan otra cosa, sí.
	if con.Paso != nil {
		p, err := con.Paso(ctx, n.Carrera, n.Apunte)
		if parteDe = p.ParteDe; err == nil && p.Huella != huella {
			return "", "", errors.New("eso no es lo que había aprendido esa carrera en el paso que dice su nota")
		} else if err != nil && con.Solo {
			return "", "", fmt.Errorf("%w (%w)", ErrSinRegistros, err)
		}
	}
	return huella, parteDe, nil
}

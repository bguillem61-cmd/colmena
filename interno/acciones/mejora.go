package acciones

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"colmena/interno/aprendido"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// semanasDeNota son las que se miran hacia atrás para encontrar la nota de lo que se quiere sumar al modelo.
const semanasDeNota = mejoras.SemanasDeNota

// ErrSinNota: lo que se quiere sumar al modelo no lo ha examinado nadie.
var ErrSinNota = errors.New("eso no lo ha examinado nadie: hace falta que los puestos aprueben antes su nota")

// ErrSinRegistros: quien lo mira no tiene los registros de la carrera, o aún no los ha comprobado.
var ErrSinRegistros = errors.New("este puesto no tiene los registros de esa carrera, o todavía no los ha comprobado")

// ErrPocaGente: esa semana casi nadie enseñó a la IA de la red, y los que examinaron salieron de esos pocos (examenes.Poca).
var ErrPocaGente = errors.New("esa semana se le enseñó menos de la cuarta parte que antes: su nota paga, pero que la red use lo que aprendió lo tiene que permitir una persona")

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
	if l.IA(v) != l.IA(l.Ultima()) {
		return revisarRelevo(ctx, con, l, v, nuevo, antes)
	}
	switch p := nuevo.Parche; {
	case !mejoras.Suma(nuevo, antes) && con.Solo:
		return errors.New("no le suma nada nuevo al modelo: es otro cambio, y lo tiene que permitir una persona")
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
	huella, parteDe, err := con.esLoQueAprendio(ctx, *n, nuevo, antes)
	if err != nil {
		return err
	}
	if !con.Solo {
		return nil
	}
	if con.Basta != nil {
		if err := con.Basta(ctx, n.Semana); err != nil {
			return err
		}
	}
	if err := mejoras.SoloEso(ctx, con.Traer, l.Ultima(), v); err != nil {
		return err
	}
	if r, err := ElRelevo(ctx, con, l); err == nil && r != nil && r.Nota.Semana >= n.Semana { // si no se puede saber, por una aspirante no se para a la red
		return fmt.Errorf("a la IA de la red la ha superado la aspirante %.12s…: es ella la que tiene que ocupar su sitio", r.Ella.ID())
	}
	return pararon(ctx, con, *n, huella, parteDe, antes)
}

// ErrParada: tres puestos ya vetaron sumar eso mismo al modelo.
var ErrParada = errors.New("tres puestos ya pararon esta mejora, o de lo que se partió para aprenderla: solo vuelve si la permite una persona")

// pararon mira si alguna de las vigencias vetadas sumaba al modelo eso mismo, aunque fuera en otro fichero, con otra fecha o publicada en otro sitio, y si lo que se quiere sumar ahora se aprendió
// partiendo de ello. En la duda, que decida una persona.
func pararon(ctx context.Context, con Config, n notas.Aprobada, huella, parteDe string, antes tipos.Manifiesto) error {
	paradas := map[string]bool{}
	for _, p := range con.Paradas {
		sabe, h, err := con.suma(ctx, p)
		if err != nil {
			return fmt.Errorf("tres puestos vetaron un cambio de modelo y no consigo saber qué le sumaba, así que puede ser esto: %w", err)
		}
		if sabe != "" {
			paradas[sabe], paradas[h] = true, true
		}
	}
	if len(paradas) == 0 {
		return nil
	}
	oficial := "" // lo que usa ahora la red ya lo aprobaron seis, aunque antes se vetara: ni eso ni lo de antes de ahí cuenta
	if sabe := antes.Parche.Sigue(); sabe != "" {
		var err error
		if oficial, err = con.huellaDe(ctx, sabe); err != nil {
			return fmt.Errorf("no consigo lo aprendido que usa ahora la red: %w", err)
		}
		delete(paradas, sabe)
		delete(paradas, oficial)
	}
	if paradas[huella] || paradas[n.Despues] || paradas[parteDe] {
		return ErrParada
	}
	if con.Atras == nil {
		return nil
	}
	malo := false
	if err := con.Atras(ctx, n.Carrera, n.Apunte, func(h string) bool { malo = malo || paradas[h]; return !malo && h != oficial }); err != nil {
		return fmt.Errorf("no puedo ver si se aprendió partiendo de algo que vetaron tres puestos: %w", err)
	}
	if malo {
		return ErrParada
	}
	return nil
}

func (con Config) huellaDe(ctx context.Context, sabe string) (string, error) {
	if con.HuellaDe != nil {
		return con.HuellaDe(ctx, sabe)
	}
	b, err := vigencias.Pedir(ctx, con.Traer, sabe, "")
	if err != nil {
		return "", err
	}
	return aprendido.Huella(b)
}

func (con Config) suma(ctx context.Context, v Vigencia) (sabe, huella string, err error) {
	if con.Suma != nil {
		return con.Suma(ctx, v)
	}
	if sabe, err = QueSuma(ctx, con.Traer, v); err == nil && sabe != "" {
		huella, err = con.huellaDe(ctx, sabe)
	}
	return sabe, huella, err
}

// QueSuma dice qué lleva sumado el modelo de una vigencia: el sha256 del fichero tal como salió de la carrera. Vacío si nada.
func QueSuma(ctx context.Context, traer vigencias.Traer, v Vigencia) (string, error) {
	b, err := vigencias.Pedir(ctx, traer, v.Sha256, "")
	if err != nil {
		b, err = vigencias.Pedir(ctx, traer, v.Sha256, v.Direccion)
	}
	if err != nil {
		return "", err
	}
	x, err := vigencias.Leer(b)
	if err != nil {
		return "", err
	}
	m, _, err := mejoras.Ficha(ctx, traer, x)
	return m.Parche.Sigue(), err
}

// NotaDe busca la última nota aprobada que cumpla algo.
func NotaDe(ctx context.Context, con Config, es func(notas.Nota) bool) (*notas.Aprobada, error) {
	ahora, err := con.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	c, p := con.Red.Contratos, con.Red.Perfil
	hoy := max(ahora-c.Genesis, 0) / p.Epoca()
	// Las cuentas de una semana cerrada ya no dependen de su nota. Si no aparece su fichero, se mira en las demás: que lo perdiera quien lo publicó no puede parar todo lo que viene después.
	cerradas := sync.OnceValue(func() int64 {
		if x, sabe := con.Cadena.(interface {
			ProximaEpoca(context.Context) (uint32, error)
		}); sabe {
			if n, err := x.ProximaEpoca(ctx); err == nil {
				return int64(n)
			}
		}
		return 0
	})
	var faltan []error
	for e := hoy; e >= 0 && e > hoy-semanasDeNota; e-- {
		var n *notas.Aprobada
		var err error
		if con.DeLaSemana != nil {
			n, err = con.DeLaSemana(ctx, uint32(e))
		} else {
			n, _, err = notas.DeLaSemana(ctx, con.Red, con.Cadena, con.Traer, uint32(e), c.Genesis+(e+1)*p.Epoca()+diasMadurez*p.Dia)
		}
		if err != nil && ctx.Err() == nil && e < cerradas() {
			faltan = append(faltan, err)
			continue
		}
		if err != nil {
			return nil, err
		}
		if n != nil && es(n.Nota) {
			return n, nil
		}
	}
	if len(faltan) > 0 {
		return nil, fmt.Errorf("%w (y no consigo todas: %w)", ErrSinNota, errors.Join(faltan...))
	}
	return nil, ErrSinNota
}

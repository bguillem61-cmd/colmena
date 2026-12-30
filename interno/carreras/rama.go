package carreras

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"colmena/interno/premios"
)

// errOtraRama: quien la enseña sigue otra rama de la misma carrera, y la buena es la de aquí.
var errOtraRama = errors.New("esa cadena se separa de la de aquí, que es la buena")

// Mejor dice si de dos ramas de una carrera la buena es la otra. Son tres ficheros: los ajustes y las dos cadenas enteras.
type Mejor func(ctx context.Context, ajustes, una, otra string) (bool, error)

// MejorConPython lo decide con el programa de la carrera (mejora/premios/ramas.py): con las mismas dos ramas sale lo mismo en todos los puestos.
func MejorConPython(preparar func(context.Context) (Entorno, error)) Mejor {
	return func(ctx context.Context, ajustes, una, otra string) (bool, error) {
		e, err := preparar(ctx)
		if err != nil {
			return false, err
		}
		var dice struct {
			Mejor string `json:"mejor"`
		}
		if err := e.correr(ctx, &dice, "NO CUADRA: ", ErrNoCuadra, "-m", "premios.ramas", ajustes, una, otra); err != nil {
			return false, err
		}
		if dice.Mejor != "una" && dice.Mejor != "otra" {
			return false, errors.New("no entiendo cuál de las dos ramas es la buena")
		}
		return dice.Mejor == "otra", nil
	}
}

func (f fuente) ids(ctx context.Context, id string) ([]string, error) {
	b, err := f.pedir(ctx, "/apuntes?desde=0&solo=ids&c="+id, maxRespuesta)
	if err != nil {
		return nil, err
	}
	var x struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return nil, errors.New("la cadena no se entiende")
	}
	return x.IDs, nil
}

// rama: la cadena de otro no sigue a la de aquí. Puede ir por detrás, y no hay nada que hacer, o haberse separado antes: entonces se baja la suya desde ahí
// y se queda la buena. Con k.mu tomado.
func (g *Guarda) rama(ctx context.Context, f fuente, k *carrera) error {
	ids, err := f.ids(ctx, k.conf.ID)
	if err != nil {
		return err
	}
	mia := k.registros()
	n := 0
	for n < min(len(ids), len(mia.Cadena)) && ids[n] == mia.Cadena[n].ID {
		n++
	}
	if n == len(ids) {
		return nil // es la misma, y va por detrás
	}
	cabeza := ids[len(ids)-1] + mia.Ultimo()
	if g.c.Mejor == nil || k.juzgadas[cabeza] {
		return errOtraRama
	}
	otra := &premios.Registros{Conf: mia.Conf, Carpeta: mia.Carpeta, Cadena: slices.Clip(mia.Cadena[:n])}
	var ls [][]byte
	for ocupan := int64(0); len(otra.Cadena) < len(ids); {
		l, err := f.apuntes(ctx, k.conf.ID, len(otra.Cadena))
		if err != nil {
			return err
		}
		if len(l) == 0 {
			break
		}
		for _, e := range l {
			if err := otra.Seguir(e); err != nil {
				return fmt.Errorf("la otra rama no encaja: %w", err)
			}
			ls, ocupan = append(ls, e.Linea), ocupan+int64(len(e.Linea))
			e.Linea = nil
		}
		if err := g.cabe(ocupan, false); err != nil {
			return err
		}
	}
	d, err := os.MkdirTemp(k.dir, "corte-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	una, nueva := filepath.Join(d, "una.jsonl"), filepath.Join(d, "otra.jsonl")
	if err := errors.Join(k.cortar(una, len(mia.Cadena)), k.cortar(nueva, n)); err != nil {
		return err
	}
	if err := anadirEn(nueva, n, ls); err != nil {
		return err
	}
	select {
	case g.python <- struct{}{}:
		defer func() { <-g.python }()
	case <-ctx.Done():
		return ctx.Err()
	}
	mejor, err := g.c.Mejor(ctx, filepath.Join(k.dir, premios.FAjustes), una, nueva)
	if err != nil {
		return err
	}
	if k.juzgadas == nil || len(k.juzgadas) > 200 {
		k.juzgadas = map[string]bool{}
	}
	if !mejor {
		k.juzgadas[cabeza] = true
		return errOtraRama
	}
	g.log.Warn("dejo una rama de una carrera por otra mejor", "carrera", k.conf.ID, "se_separan_en", n, "tenia", len(mia.Cadena), "ahora", len(otra.Cadena), "de", f.base)
	k.ojo.Lock()
	defer k.ojo.Unlock()
	if err := os.Rename(nueva, filepath.Join(k.dir, premios.FApuntes)); err != nil {
		return err
	}
	k.reg = otra
	k.hitos = append(slices.DeleteFunc(k.hitos, func(h hito) bool { return h.n > n }), hito{len(otra.Cadena), g.c.Ahora().UnixMilli()})
	return nil
}

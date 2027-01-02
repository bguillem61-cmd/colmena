package carreras

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
)

// Entera dice si aquí está todo lo que hace falta para comprobar una cadena hasta un apunte, entre dos momentos. Que esté comprobada no basta: con poco disco, lo que escribieron los equipos se borra después.
func (g *Guarda) Entera(id, apunte string, desde, hasta int64) bool {
	if k := g.carrera(id); k != nil {
		if x := k.con(cual{apunte: apunte}); x != nil {
			r, ok := x.registros().Hasta(apunte)
			return ok && x.completa() && len(x.faltan(r.Escritos(desde, hasta))) == 0
		}
	}
	return false
}

// hechasDe es lo que se ha comprobado aquí de una carrera, en la cadena que se sigue o en las de al lado: el último apunte de cada semana.
func (g *Guarda) hechasDe(id string) (l []string) {
	if k := g.carrera(id); k != nil {
		for _, x := range k.cadenas() {
			x.ojo.RLock()
			for _, s := range x.hechas {
				l = append(l, s.Ultimo)
			}
			x.ojo.RUnlock()
		}
	}
	slices.Sort(l)
	return slices.Compact(l)
}

// LaComprobo dice si otro puesto ya ha comprobado una carrera hasta ese apunte, según lo que enseña en su lista. Que la tenga no quiere decir nada: la copia en cuanto se la nombran, aunque nadie le dé lo que falta para comprobarla.
func (g *Guarda) LaComprobo(ctx context.Context, base, id, apunte string) (bool, error) {
	h := g.c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	var l Lista
	if b, err := (fuente{g: g, http: h, base: base}).pedir(ctx, "/v1/carreras", 1<<20); err != nil || json.Unmarshal(b, &l) != nil {
		return false, cmp.Or(err, errNoSeEntiende)
	}
	return slices.ContainsFunc(l.Carreras, func(y EnLista) bool { return y.ID == id && slices.Contains(y.Hechas, apunte) }), nil
}

type detras struct{}

// Detras es para comprobar algo que solo se quiere decir (Semana): va después de lo de la IA de la red y de lo de las aspirantes, y si llega algo de eso, lo suyo se corta.
func Detras(ctx context.Context) context.Context { return context.WithValue(ctx, detras{}, true) }

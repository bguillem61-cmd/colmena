package puerta

import (
	"errors"
	"net/http"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/puerta/enlace"
)

// Una puerta guarda las aspirantes que presenta cualquiera (interno/aspirantes) y se las copia a las demás. Sus ficheros se dan por su nombre, en /v1/ficheros, como los otros.

// Aspirantes son las que se han presentado aquí o en otra puerta.
func (p *Puerta) Aspirantes() *aspirantes.Guarda { return p.aspirantes }

func (p *Puerta) getAspirantes(w http.ResponseWriter, r *http.Request) {
	b := p.verAspirantes.dar(p.ahora(), time.Second, func() any { return p.aspirantes.Ver() })
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", b)
}

// getIas es para la página: de cada IA, lo que una persona querría saber.
func (p *Puerta) getIas(w http.ResponseWriter, r *http.Request) {
	b := p.verIas.dar(p.ahora(), 3*time.Second, func() any {
		var l any
		if p.c.Ias != nil {
			l = p.c.Ias()
		}
		return map[string]any{"v": 1, "ias": l}
	})
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", b)
}

func (p *Puerta) postAspirantes(w http.ResponseWriter, r *http.Request) {
	var c aspirantes.Presentacion
	if !p.leerJSON(w, r, 3*aspirantes.MaxFichero, &c) { // el fichero va como texto dentro de otro JSON: cada comilla ocupa el doble
		return
	}
	nueva, err := p.aspirantes.Poner(c, enlace.Origen(r).String())
	var e *aspirantes.Error
	switch {
	case errors.As(err, &e):
		p.falla(w, r, e.Estado, e.Codigo, e.Texto)
	case err != nil:
		p.reg.Warn("no puedo guardar una aspirante", "error", err)
		p.falla(w, r, http.StatusInternalServerError, "interno", "No se ha podido guardar esa aspirante.")
	default:
		escribirJSON(w, r, http.StatusOK, map[string]bool{"nueva": nueva})
	}
}

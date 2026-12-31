package puerta

import (
	"errors"
	"net/http"
	"time"

	"colmena/interno/mesas"
	"colmena/interno/puerta/enlace"
)

// Una puerta dice dónde hay mesas de carreras abiertas, para quien quiera enseñar (interno/mesas). Las mesas se apuntan solas.

func (p *Puerta) getMesas(w http.ResponseWriter, r *http.Request) {
	b := p.verMesas.dar(p.ahora(), time.Second, func() any { return p.mesas.Ver() })
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", b)
}

// Mesas son las direcciones de las que se han apuntado aquí.
func (p *Puerta) Mesas() []string { return p.mesas.Ver().Direcciones }

// postMesas recibe el anuncio firmado de una mesa. Lo puede traer cualquiera.
func (p *Puerta) postMesas(w http.ResponseWriter, r *http.Request) {
	var c enlace.ConSobre
	if !p.leerJSON(w, r, 4<<10, &c) {
		return
	}
	nuevo, err := p.mesas.Poner(c.Sobre, enlace.Origen(r).String())
	var e *mesas.Error
	switch {
	case errors.As(err, &e):
		p.falla(w, r, e.Estado, e.Codigo, e.Texto)
	case err != nil:
		p.falla(w, r, http.StatusInternalServerError, "interno", "No se ha podido apuntar ese anuncio.")
	default:
		escribirJSON(w, r, http.StatusOK, map[string]bool{"nuevo": nuevo})
	}
}

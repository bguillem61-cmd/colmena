package puerta

import (
	"net/http"

	"colmena/interno/cuadernos"
)

// Una puerta guarda los cuadernos de la red (interno/cuadernos): las soluciones buenas de cada carrera, en texto, para que las estudie cualquier IA.

// Cuadernos son los que tiene esta puerta.
func (p *Puerta) Cuadernos() *cuadernos.Guarda { return p.cuadernos }

func (p *Puerta) getCuadernos(w http.ResponseWriter, r *http.Request) {
	escribirJSON(w, r, http.StatusOK, cuadernos.Respuesta{Cuadernos: p.cuadernos.Todos()})
}

func (p *Puerta) getCuaderno(w http.ResponseWriter, r *http.Request) {
	b, hay := p.cuadernos.Fichero(r.PathValue("sha"))
	if !hay {
		p.falla(w, r, http.StatusNotFound, "no_esta", "Ese cuaderno no lo tengo.")
		return
	}
	escribirBytes(w, r, http.StatusOK, "application/x-ndjson; charset=utf-8", b)
}

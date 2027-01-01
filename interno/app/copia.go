package app

import (
	"net/http"

	"colmena/interno/tipos"
)

// Quien lleva los servidores de una red de prueba guarda una copia cerrada de las llaves de sus puestos, que solo abren sus 12 palabras. Aquí comprueba que es así, sin
// ventana de órdenes. Las palabras pasan a la cartera y no salen de ahí: ni al registro, ni a un aviso, ni a la respuesta.

// CopiaLlaves es lo que se sabe de una copia sin enseñar nada de lo que guarda.
type CopiaLlaves struct {
	Creada, Huella, Codigo string
	Puestos                int   // de cuántos puestos tiene llave
	Malas                  []int // las palabras que no existen, contando desde 1
	Ninguna                bool  // existen, pero juntas no son de ninguna cartera, o falta alguna
	Otra                   bool  // son de una cartera distinta de la que abre esta copia
	Abre                   bool
}

// probarCopia dice qué copia es ese fichero y, con las 12 palabras, si la abren.
func (s *servidor) probarCopia(w http.ResponseWriter, r *http.Request) {
	a := s.a
	if a.cfg.ProbarCopia == nil {
		fallo(w, http.StatusNotImplemented, "no_disponible", "Este programa no puede comprobar copias de llaves.")
		return
	}
	var c struct {
		Fichero  string   `json:"fichero"`
		Palabras []string `json:"palabras"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	v, err := a.cfg.ProbarCopia([]byte(c.Fichero), c.Palabras)
	if err != nil {
		fallo(w, http.StatusBadRequest, "copia", mayuscula(err.Error()))
		return
	}
	responder(w, 200, struct {
		Creada  string `json:"creada"`
		Huella  string `json:"huella"`
		Entera  bool   `json:"entera"` // tiene llave de los nueve puestos
		Mia     bool   `json:"mia"`    // la abre la cartera de este ordenador
		Malas   []int  `json:"malas"`
		Ninguna bool   `json:"ninguna"`
		Otra    bool   `json:"otra"`
		Abre    bool   `json:"abre"`
	}{v.Creada, v.Huella, v.Puestos == tipos.NumPuestos, func() bool { k := a.miCartera(); return k != nil && k.CodigoCopia() == v.Codigo }(),
		append([]int{}, v.Malas...), v.Ninguna, v.Otra, v.Abre && v.Puestos == tipos.NumPuestos})
}

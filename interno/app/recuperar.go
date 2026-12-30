package app

import (
	"errors"
	"net/http"
	"time"
)

// Volver a una cartera con sus 12 palabras, desde la página y sin cerrar el programa. Las palabras llegan en el cuerpo de
// la petición, pasan a la cartera y no salen de ahí: ni al registro, ni a un aviso, ni a la respuesta.

// Recuperacion es lo que sale de unas palabras.
type Recuperacion struct {
	Malas    []int   // las que no existen, contando desde 1
	Cartera  Cartera // nil: falta alguna o, juntas, no son de ninguna cartera
	Anterior *string // dirección de la que hay ahora; vacía si está pero no se puede leer, nil si no hay ninguna
	Apartada string  // con qué nombre se ha guardado la que había; solo al cambiarla
}

// plazoPregunta: pasado este tiempo, una pregunta pagada ya no va a pedir su vale (web/src/red/preguntar.ts, tiempos.total).
const plazoPregunta = 16 * time.Minute

var errAMedias = errors.New("hay un pago o una recarga sin terminar")

// miCartera es la de ahora: puede cambiar con el programa abierto.
func (a *App) miCartera() Cartera {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cartera
}

// recuperar dice qué cartera sale de unas palabras y, solo si la persona lo confirma, la pone en este ordenador.
func (s *servidor) recuperar(w http.ResponseWriter, r *http.Request) {
	a := s.a
	if a.cfg.Recuperar == nil {
		fallo(w, http.StatusNotImplemented, "no_disponible", "Este programa no puede recuperar carteras.")
		return
	}
	var c struct {
		Palabras []string `json:"palabras"`
		Confirmo bool     `json:"confirmo"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	v, err := a.cfg.Recuperar(c.Palabras, false)
	if err == nil && c.Confirmo {
		if v.Cartera == nil {
			fallo(w, http.StatusBadRequest, "palabras", "Esas palabras no son de ninguna cartera. No he cambiado nada.")
			return
		}
		if k := a.miCartera(); k == nil || k.Cuenta() != v.Cartera.Cuenta() { // si ya es la de ahora, no hay nada que hacer
			v, err = a.cambiarCartera(c.Palabras)
		}
	}
	switch {
	case errors.Is(err, errAMedias):
		fallo(w, http.StatusConflict, "a_medias", "Tienes un pago o una recarga sin terminar. Espera unos minutos y vuelve a probar.")
		return
	case err != nil:
		a.cfg.Registro.Printf("no se ha podido recuperar la cartera: %v", err)
		fallo(w, http.StatusInternalServerError, "fallo", mayuscula(err.Error()))
		return
	}
	x := struct {
		Malas    []int   `json:"malas"`
		Cuenta   *string `json:"cuenta"`
		Anterior *string `json:"anterior"`
		Apartada string  `json:"apartada,omitempty"`
	}{append([]int{}, v.Malas...), nil, v.Anterior, v.Apartada}
	if v.Cartera != nil {
		x.Cuenta = punt(v.Cartera.Cuenta())
	}
	responder(w, 200, x)
}

// cambiarCartera pone la de esas palabras en el sitio de la que hay. Si se estaba ayudando, se sigue con la nueva.
func (a *App) cambiarCartera(palabras []string) (Recuperacion, error) {
	// El vale de una pregunta lo firma la cartera que la pagó, y una recarga a medias es de la suya: primero se acaban.
	if !a.gasto.TryLock() {
		return Recuperacion{}, errAMedias
	}
	defer a.gasto.Unlock()
	if a.debeVales() || a.cfg.Pagos != nil && a.cfg.Pagos.AMedias() {
		return Recuperacion{}, errAMedias
	}
	a.apagarEnsenar() // firma con la de antes: entrega lo suyo y, si hay que seguir, empieza otro con la nueva
	defer func() {
		if a.cfg.Ensenar != nil && a.miCartera() != nil && a.ctx != nil && a.ctx.Err() == nil {
			_ = a.encenderEnsenar()
		}
	}()
	v, err := a.cfg.Recuperar(palabras, true)
	if err != nil {
		return v, err
	}
	a.mu.Lock()
	a.cartera, a.errCart, a.dinero, a.firmadas = v.Cartera, nil, nil, nil
	// Acaba de escribir las palabras: las tiene.
	err = a.guardar(func(g *guardado) { g.Cartera, g.PalabrasApuntadas = v.Cartera.Cuenta(), true })
	ayudaba := a.g.Encendido
	a.mu.Unlock()
	donde := "no había otra"
	if v.Apartada != "" {
		donde = "la que había está en «" + v.Apartada + "»"
	}
	a.cfg.Registro.Printf("cartera recuperada: %s; %s", v.Cartera.Cuenta(), donde)
	if err != nil { // la cartera ya está puesta: como mucho, al volver a abrir saldrá el aviso de que es otra
		a.cfg.Registro.Printf("aviso: %v", err)
	}
	if ayudaba && a.puedeTrabajar() {
		a.apagar() // entrega lo ya hecho, que se paga en la cartera de antes
		a.encender()
	}
	a.recontar()
	return v, nil
}

// debeVales dice si alguna pregunta pagada espera todavía su vale.
func (a *App) debeVales() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.firmadas {
		if f.vale == nil && a.cfg.Ahora().Sub(f.cuando) < plazoPregunta {
			return true
		}
	}
	return false
}

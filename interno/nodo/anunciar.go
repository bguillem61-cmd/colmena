package nodo

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/contestadores"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// Responde es quien responde ante las personas de lo que contesta un equipo. Se enseña antes de cada primera pregunta.
type Responde struct{ Responsable, Contacto, Pais string }

// anunciante tiene al día el anuncio firmado de este equipo (interno/contestadores): dice quién responde de él, con qué clave se le cierran
// las preguntas y en qué puertas espera. Con él, cualquier puerta le deja contestar sin que esté en red.json.
type anunciante struct {
	n *Nodo
	c tipos.Contestador

	mu      sync.Mutex
	s       tipos.Sobre
	ms      time.Time
	en      []string        // las puertas que dice
	admiten map[string]bool // las que han aceptado el anuncio: en las demás no serviría de nada buscarlo
}

// Se firma otro cuando cambian las puertas, pero no a cada momento: todas tienen que enterarse.
const entreAnuncios = 5 * time.Second

func nuevoAnunciante(n *Nodo) (*anunciante, error) {
	r, yo := n.c.Responde, n.ClaveX()
	i := slices.IndexFunc(n.c.Red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, n.yo) })
	if i >= 0 {
		c := n.c.Red.Contestadores[i]
		if c.ClaveX != yo {
			return nil, errors.New("la clave de cifrado de este ordenador no es la que dice red.json: nadie podría preguntarle")
		}
		if r == (Responde{}) {
			r = Responde{c.Responsable, c.Contacto, c.Pais}
		}
	}
	a := &anunciante{n: n, admiten: map[string]bool{}, c: tipos.Contestador{ClaveX: yo, Cuenta: n.c.Cuenta, FirmaCuenta: n.c.FirmaCuenta, Responsable: r.Responsable, Contacto: r.Contacto, Pais: r.Pais}}
	for _, u := range n.c.Suyas {
		if u, err := enlace.LimpiarPuerta(u, n.c.Red.Perfil.Nombre == "local"); err == nil && !slices.Contains(a.c.Suyas, u) && len(a.c.Suyas) < contestadores.MaxSuyas {
			a.c.Suyas = append(a.c.Suyas, u)
		}
	}
	if err := contestadores.Datos(r.Responsable, r.Contacto, r.Pais); err != nil {
		if i >= 0 { // red.json ya dice quién es, aunque esté escrito de otra manera
			n.reg.Info("este equipo está en red.json y no se anuncia", "motivo", err)
			return nil, nil
		}
		return nil, fmt.Errorf("para contestar a personas hay que decir quién responde: %w", err)
	}
	return a, nil
}

// admite apunta si una puerta deja contestar a este equipo.
func (a *anunciante) admite(u string, si bool) { a.mu.Lock(); a.admiten[u] = si; a.mu.Unlock() }

// anuncio que vale ahora. Se firma otro cada ocho horas o cuando cambian las puertas en las que espera.
func (a *anunciante) anuncio() (tipos.Sobre, error) {
	en := a.n.puertas.lista()
	local := a.n.c.Red.Perfil.Nombre == "local"
	ahora := a.n.ahora()
	a.mu.Lock()
	defer a.mu.Unlock()
	en = slices.DeleteFunc(en, func(u string) bool {
		l, err := enlace.LimpiarPuerta(u, local)
		return err != nil || l != u || !a.admiten[u]
	})
	en = en[:min(len(en), contestadores.MaxPuertas)]
	slices.Sort(en)
	edad := ahora.Sub(a.ms)
	if a.s != (tipos.Sobre{}) && edad >= 0 && edad < contestadores.Renovar && (slices.Equal(en, a.en) || edad < entreAnuncios) {
		return a.s, nil
	}
	if !ahora.After(a.ms) && edad > -contestadores.Vale { // el reloj ha ido hacia atrás: el nuevo tiene que ser más nuevo
		ahora = a.ms.Add(time.Millisecond)
	}
	c := a.c
	c.Puertas = en
	s, err := contestadores.Firmar(a.n.c.Clave, a.n.c.Red, c, ahora)
	if err != nil {
		return tipos.Sobre{}, err
	}
	a.s, a.ms, a.en = s, ahora, en
	return s, nil
}

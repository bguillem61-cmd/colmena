package puerta

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Puestos son los nueve titulares de red.json, sin mirar la cadena.
func Puestos(r perfil.Red) enlace.Titulares {
	h, err := libro.SillasDeRed(r)
	if err != nil {
		return nil // con nil ningún acuse vale
	}
	return h
}

// ErrSinPuesto lo devuelven Config.Cuentas y Config.Epocas si ahora no hay ningún puesto en este servidor:
// entonces se pregunta a los de fuera.
var ErrSinPuesto = errors.New("este servidor no lleva ningún puesto ahora")

var errSinDireccion = errors.New("ese puesto todavía no ha dicho en qué dirección está")

// donde dice cómo hablar ahora con un puesto. Si ha cambiado de manos, lo que se sabía del anterior ya no
// cuenta.
func (p *Puerta) donde(i int) (propia http.Handler, base string) {
	quien := p.sil.Historia().Titular(i).Quien
	s := &p.sillas[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quien != quien {
		if s.quien != (common.Address{}) {
			s.fallos, s.descansa, s.visto, s.caidaDesde = 0, time.Time{}, time.Time{}, time.Time{}
		}
		s.quien = quien
	}
	return s.propia, p.sil.URL(i)
}

// PonerPuesto conecta (o, con nil, desconecta) un puesto que vive en este mismo proceso.
func (p *Puerta) PonerPuesto(i int, h http.Handler) {
	s := &p.sillas[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	s.propia, s.fallos, s.descansa = h, 0, time.Time{}
}

// getSillas: quién ocupa cada puesto y dónde está, con el anuncio firmado de cada uno.
func (p *Puerta) getSillas(w http.ResponseWriter, r *http.Request) {
	escribirJSON(w, r, http.StatusOK, p.sil.Lista())
}

// postSillas recibe el anuncio firmado de un titular.
func (p *Puerta) postSillas(w http.ResponseWriter, r *http.Request) {
	var c enlace.ConSobre
	if !p.leerJSON(w, r, 8<<10, &c) {
		return
	}
	ctx, fin := context.WithTimeout(r.Context(), 10*time.Second)
	defer fin()
	nuevo, err := p.sil.Poner(ctx, c.Sobre)
	var e *sillas.Error
	switch {
	case errors.As(err, &e):
		p.falla(w, r, e.Estado, e.Codigo, e.Texto)
	case err != nil:
		p.reg.Warn("no puedo guardar el anuncio de un puesto", "error", err)
		p.falla(w, r, http.StatusServiceUnavailable, "sin_cadena", "Ahora no se puede comprobar ese anuncio. Prueba otra vez en un momento.")
	default:
		escribirJSON(w, r, http.StatusOK, map[string]bool{"nuevo": nuevo})
	}
}

// estadoPuestos es la parte de la página Estado que dice quién aprueba los pagos. empresa: lo ocupa una
// cuenta de la empresa o uno de los nueve titulares iniciales, que también son suyos. ajenos es el número
// que decide quién manda: con 4 la empresa no puede pagar sola, con 7 no puede ni frenar.
func (p *Puerta) estadoPuestos() (l []map[string]any, ajenos int) {
	empresa := map[string]bool{}
	for _, x := range p.c.Red.CuentasEmpresa {
		empresa[strings.ToLower(x)] = true
	}
	for _, x := range p.c.Red.Puestos {
		empresa[strings.ToLower(x.Dir)] = true
	}
	plazos, hay := p.sil.Plazos()
	h := p.sil.Historia()
	for i := range p.sillas {
		p.donde(i)
		t := h.Titular(i)
		dir := sobre.Dir(t.Quien)
		s := &p.sillas[i]
		s.mu.Lock()
		x := map[string]any{"silla": i, "dir": dir, "en_linea": s.fallos == 0 && !s.visto.IsZero(), "visto_ms": nil, "empresa": empresa[dir]}
		if !s.visto.IsZero() {
			x["visto_ms"] = s.visto.UnixMilli()
		}
		s.mu.Unlock()
		if !empresa[dir] {
			ajenos++
		}
		if t.Desde > 0 {
			x["desde_ms"] = t.Desde * 1000
		}
		if hay && plazos[i].Quien == t.Quien {
			x["caduca_ms"], x["merito"] = plazos[i].Hasta*1000, plazos[i].Merito
			x["callado_desde_ms"] = plazos[i].Vivo * 1000
		}
		l = append(l, x)
	}
	return l, ajenos
}

func controlDe(ajenos int, aviso string) map[string]any {
	c := map[string]any{"puestos_ajenos": ajenos, "puestos": tipos.NumPuestos, "para_publicar": tipos.Quorum, "para_frenar": tipos.Veto}
	if aviso != "" {
		c["aviso"] = aviso
	}
	return c
}

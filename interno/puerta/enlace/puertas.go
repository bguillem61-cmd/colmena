package enlace

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Puertas apuntadas a mano. Si desaparecen todas las de red.json, basta con que alguien dé la dirección de
// otra: ninguna es de fiar por sí sola, así que da igual quién la diga. Viven en un fichero de la carpeta de
// datos y los programas en marcha lo vuelven a leer solos.

type puertasGuardadas struct {
	V       int      `json:"v"`
	Puertas []string `json:"puertas"`
}

func rutaPuertas(datos string) string { return filepath.Join(datos, "puertas.json") }

// LeerPuertas devuelve las apuntadas a mano. Sin fichero, ninguna.
func LeerPuertas(datos string) ([]string, error) {
	b, err := os.ReadFile(rutaPuertas(datos))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var g puertasGuardadas
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("puertas.json no se entiende: %w", err)
	}
	return g.Puertas, nil
}

// LimpiarPuerta comprueba la dirección de una puerta y le quita lo que sobra. local admite esta misma máquina.
func LimpiarPuerta(s string, local bool) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || len(s) > 200 || u.RawQuery != "" || u.Fragment != "" || u.Host == "" || u.Opaque != "" {
		return "", fmt.Errorf("«%s» no es la dirección de una puerta: debe ser como https://puerta.ejemplo", s)
	}
	if u.Path != "" { // con carpetas, un solo servidor serían todas las puertas que quisiera
		return "", fmt.Errorf("«%s» no puede ser una puerta: la dirección acaba en el nombre del servidor, sin nada detrás", s)
	}
	if local && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
		return u.Scheme + "://" + strings.ToLower(u.Host), nil
	}
	if err := ComprobarURL(u); err != nil {
		return "", fmt.Errorf("«%s» no se puede usar: %w", s, err)
	}
	// Una sola forma de escribir cada una: así dos iguales no parecen distintas.
	h := strings.ToLower(u.Host)
	if u.Port() == "443" || strings.HasSuffix(h, ":") {
		h = h[:strings.LastIndexByte(h, ':')]
	}
	return "https://" + strings.TrimSuffix(h, "."), nil
}

// CambiarPuertas añade o quita una puerta apuntada a mano y devuelve la lista que queda.
func CambiarPuertas(datos, u string, quitar bool) ([]string, error) {
	l, err := LeerPuertas(datos)
	if err != nil {
		return nil, err
	}
	i := slices.Index(l, u)
	switch {
	case quitar && i < 0:
		return l, errors.New("esa puerta no estaba apuntada a mano")
	case quitar:
		l = slices.Delete(l, i, i+1)
	case i < 0:
		l = append(l, u)
	default:
		return l, nil
	}
	if err := guardar(rutaPuertas(datos), puertasGuardadas{V: 1, Puertas: l}); err != nil {
		return nil, err
	}
	return l, nil
}

// guardar deja un fichero entero o el que había.
func guardar(ruta string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(ruta), ".puertas-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(append(b, '\n'))
	if err = errors.Join(err, t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

// --- Las que ya han contestado ---

// Puertas que ya han contestado bien a este ordenador, aunque nadie las haya apuntado a mano. En el contrato Registro se apunta quien quiere:
// recordándolas, llenarlo de puertas malas no esconde las buenas a quien ya conocía alguna.
type vistasGuardadas struct {
	V       int           `json:"v"`
	Puertas []puertaVista `json:"puertas"`
}

type puertaVista struct {
	URL   string `json:"url"`
	Desde int64  `json:"desde"` // segundos unix: la primera vez que contestó
	Vista int64  `json:"vista"` // y la última
}

const (
	maxVistas   = 50
	olvidoVista = 90 * 86400 // lo que dura un anuncio en el Registro
	cadaVista   = 3600       // no hace falta escribir la hora más a menudo
)

func leerVistas(datos string) (l []puertaVista) {
	var g vistasGuardadas
	if b, err := os.ReadFile(filepath.Join(datos, "puertas-vistas.json")); err == nil && json.Unmarshal(b, &g) == nil { // es solo una ayuda: si se estropea, se empieza otra vez
		l = g.Puertas
	}
	return l
}

// PuertasVistas son las que ya han contestado, primero la última que lo hizo. local admite esta misma máquina.
func PuertasVistas(datos string, local bool) (r []string) {
	l := leerVistas(datos)
	slices.SortStableFunc(l, func(a, b puertaVista) int { return int(b.Vista - a.Vista) })
	for _, x := range l {
		if u, err := LimpiarPuerta(x.URL, local); err == nil {
			r = append(r, u)
		}
	}
	return r
}

// ApuntarVistas recuerda que esas puertas acaban de contestar. Si no caben más se queda con las que se conocen desde hace más tiempo: quien
// llegue después con cientos no las echa mientras contesten.
func ApuntarVistas(datos string, ahora int64, us ...string) error {
	if len(us) == 0 {
		return nil
	}
	l, cambia := leerVistas(datos), false
	for _, u := range us {
		if i := slices.IndexFunc(l, func(x puertaVista) bool { return x.URL == u }); i < 0 {
			l, cambia = append(l, puertaVista{u, ahora, ahora}), true
		} else if ahora-l[i].Vista >= cadaVista {
			l[i].Vista, cambia = ahora, true
		}
	}
	if !cambia {
		return nil
	}
	l = slices.DeleteFunc(l, func(x puertaVista) bool { return ahora-x.Vista > olvidoVista })
	slices.SortStableFunc(l, func(a, b puertaVista) int { return int(a.Desde - b.Desde) })
	return guardar(filepath.Join(datos, "puertas-vistas.json"), vistasGuardadas{1, l[:min(len(l), maxVistas)]})
}

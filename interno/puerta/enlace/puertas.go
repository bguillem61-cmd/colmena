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
	if err != nil || len(s) > 200 || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
		return "", fmt.Errorf("«%s» no es la dirección de una puerta: debe ser como https://puerta.ejemplo", s)
	}
	if local && (u.Scheme == "http" || u.Scheme == "https") {
		return s, nil
	}
	if err := ComprobarURL(u); err != nil {
		return "", fmt.Errorf("«%s» no se puede usar: %w", s, err)
	}
	return s, nil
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
	b, err := json.MarshalIndent(puertasGuardadas{V: 1, Puertas: l}, "", " ")
	if err != nil {
		return nil, err
	}
	t, err := os.CreateTemp(datos, ".puertas-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(append(b, '\n'))
	if err = errors.Join(err, t.Close()); err != nil {
		return nil, err
	}
	return l, os.Rename(t.Name(), rutaPuertas(datos))
}

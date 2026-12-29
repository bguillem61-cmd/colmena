package enlace

import (
	"errors"
	"strings"

	"colmena/interno/azar"
	"colmena/interno/perfil"
)

// AbrirAzar da la fuente de azar público que pide red.json. El azar falso solo existe en los programas
// compilados para pruebas y solo con el perfil «local».
func AbrirAzar(r perfil.Red) (azar.Fuente, error) {
	switch {
	case r.Azar == "", r.Azar == "drand":
		return azar.Nuevo(), nil
	case strings.HasPrefix(r.Azar, "falso:") && r.Perfil.Nombre == "local":
		return azarFalso(strings.TrimPrefix(r.Azar, "falso:"))
	}
	return nil, errors.New("red.json pide un azar público que este programa no conoce")
}

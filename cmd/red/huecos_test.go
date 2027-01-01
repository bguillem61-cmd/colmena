package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

// Con los textos legales a medias no se crea la moneda de verdad: la página que enseñan los servidores el primer día es la que lleva dentro este programa.
func TestHuecosLegales(t *testing.T) {
	dist := func(js string) fstest.MapFS {
		return fstest.MapFS{"dist/index.html": {Data: []byte("[EMPRESA] aquí no va")}, "dist/assets/app-1.js": {Data: []byte(js)}}
	}
	if l := huecosLegales(dist(`x=[A,B],y="Responde Gente S. L., NIF B1. [Aviso]",z=[NOMBRE]`)); len(l) != 0 {
		t.Errorf("ve huecos donde no los hay: %q", l)
	}
	l := huecosLegales(dist(`"[EMPRESA], [NIF]","[DIRECCIÓN]","[TELÉFONO, SI LO HAY] [EMPRESA]","[CORREO DE PRIVACIDAD]","[TAX NUMBER]","[PRIVACY E-MAIL]"`))
	if s := strings.Join(l, " "); s != "[CORREO DE PRIVACIDAD] [DIRECCIÓN] [EMPRESA] [NIF] [PRIVACY E-MAIL] [TAX NUMBER] [TELÉFONO, SI LO HAY]" {
		t.Errorf("faltan: %s", s)
	}
}

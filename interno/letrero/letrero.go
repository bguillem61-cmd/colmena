// Paquete letrero: las pocas páginas que una persona ve cuando no se le puede dar la web, como «Abre el programa desde
// su icono» o «Esa página no existe». Tienen su mismo aspecto, en claro y en oscuro, no llevan guiones y solo piden a
// quien las sirve su hoja de estilo, que está aquí, y las letras y el icono de la web. Sin ellos también se leen bien.
package letrero

import (
	_ "embed"
	"fmt"
	"net/http"
	"strings"
)

//go:embed letrero.css
var estilo []byte

type Letrero struct {
	Titulo, Frase string
	Notas         []string // en pequeño, debajo
	Portada       bool     // con un enlace a la portada
}

// ParaPersona dice si quien pregunta es un navegador que va a enseñar lo que reciba, y no un programa.
func ParaPersona(r *http.Request) bool { return strings.Contains(r.Header.Get("Accept"), "text/html") }

// Estilo sirve la hoja de los letreros, si es lo que se pide.
func Estilo(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/letrero.css" {
		return false
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write(estilo)
	return true
}

// DeLaWeb dice si una dirección es de lo que los letreros usan de la web. Es igual para todo el mundo.
func DeLaWeb(ruta string) bool {
	return strings.HasPrefix(ruta, "/letras/") || strings.HasPrefix(ruta, "/icono")
}

// El paquete html de Go haría lo mismo con sesenta mil bytes de tablas que aquí no hacen falta.
var limpiar = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace

// Escribir contesta con el letrero. Las cabeceras de seguridad las pone quien lo llama.
func (l Letrero) Escribir(w http.ResponseWriter, estado int) {
	var s strings.Builder
	titulo := limpiar(l.Titulo)
	fmt.Fprintf(&s, `<!doctype html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>%s</title>
<link rel="icon" href="/icono.svg" type="image/svg+xml">
<link rel="stylesheet" href="/letrero.css">
</head>
<body>
<svg width="0" height="0" viewBox="-400 -400 800 800" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><path d="M0-200L173.2-100V100L0 200-173.2 100V-100zM0-290L251.1-145V145L0 290-251.1 145V-145zM0-380L329.1-190V190L0 380-329.1 190V-190z"/></svg>
<main>
<img src="/icono-192.png" alt="" width="72" height="72">
<h1>%s</h1>
<p>%s</p>
`, titulo, titulo, limpiar(l.Frase))
	if l.Portada {
		s.WriteString("<p><a href=\"/\">Ir a la portada</a></p>\n")
	}
	if len(l.Notas) > 0 {
		s.WriteString("<ul>\n")
		for _, n := range l.Notas {
			fmt.Fprintf(&s, "<li>%s</li>\n", limpiar(n))
		}
		s.WriteString("</ul>\n")
	}
	s.WriteString("</main>\n</body>\n</html>\n")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(estado)
	_, _ = w.Write([]byte(s.String()))
}

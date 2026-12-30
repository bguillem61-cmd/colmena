package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"colmena/interno/ensenar"
)

// Frase es la línea de estado en español, la misma que enseña la página, para el icono y la terminal.
func Frase(e Estado) string {
	if x := e.Ensenar; x != nil && x.Encendido {
		return ensenar.Frase(x.Estado)
	}
	m, d := "", ""
	if e.Motivo != nil {
		m = *e.Motivo
	}
	if e.Detalle != nil {
		d = *e.Detalle
	}
	switch e.Fase + "/" + m {
	case "parado/":
		switch { // solo se habla de un botón si lo hay
		case slices.Contains(e.Funciones, "trabajar"):
			return "Parado. Pulsa «Empezar» cuando quieras."
		case e.Red == nil:
			return "Este programa aún no trae ninguna red. Puedes usar la IA en privado."
		case slices.ContainsFunc(e.Avisos, func(a Aviso) bool { return a.Codigo == "cartera" }):
			return "No puedo abrir tu cartera. Abre la página para recuperarla."
		}
		return "Parado."
	case "preparando/bajando":
		if p := e.Progreso; p != nil {
			return fmt.Sprintf("Bajando la IA: %s de %s.%s", gb(p.Hechos), gb(p.Total), queda(p.QuedanS))
		}
		return "Bajando la IA…"
	case "preparando/comprobando":
		return "Compruebo que el fichero es el correcto."
	case "preparando/arrancando":
		return "Pongo en marcha la IA."
	case "preparando/probando":
		return "Hago una prueba de 2 minutos…"
	case "trabajando/examinando":
		return "Examino a la IA con ejercicios públicos."
	case "trabajando/revisando":
		return "Reviso el trabajo de otro ordenador."
	case "espera/turno":
		return "Espero el próximo turno."
	case "espera/sin_trabajo":
		return "Ahora no hay trabajo."
	case "espera/sin_red":
		return "No llego a la red. Lo vuelvo a intentar solo."
	case "espera/sin_azar":
		return "Falta el sorteo público. Espero a que vuelva."
	case "pausa/en_uso":
		return "En pausa: estás usando el ordenador."
	case "pausa/sin_enchufe":
		return "En pausa: no está enchufado."
	case "pausa/chat":
		return "En pausa: estás usando la IA."
	case "pausa/calor":
		return "En pausa: el ordenador está muy caliente."
	case "error/motor":
		return conDetalle("La IA no arranca en este ordenador.", d)
	case "error/disco":
		return conDetalle("Falta sitio en el disco.", d)
	case "error/memoria":
		return conDetalle("Falta memoria.", d)
	case "error/descarga":
		return conDetalle("No puedo bajar la IA.", d)
	case "error/version":
		return "Esta versión es antigua. Hay que actualizar."
	}
	if d != "" {
		return d
	}
	return e.Fase
}

// conDetalle junta una frase y su detalle. A veces el detalle ya empieza por la misma frase: no se dice dos veces.
func conDetalle(frase, detalle string) string {
	if strings.HasPrefix(detalle, strings.TrimSuffix(frase, ".")) {
		return detalle
	}
	return strings.TrimSpace(frase + " " + detalle)
}

func queda(s *int64) string {
	switch {
	case s == nil:
		return ""
	case *s < 90:
		return " Falta un minuto."
	}
	return fmt.Sprintf(" Faltan unos %d minutos.", (*s+59)/60)
}

func recortarLetras(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

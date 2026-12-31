package ensenar

import (
	"fmt"

	"colmena/interno/descarga"
)

var frases = map[string]string{
	Parado:      "Parado.",
	Mirando:     "Miro si este ordenador puede enseñar.",
	Bajando:     "Bajo lo que hace falta.",
	Comprobando: "Compruebo lo bajado.",
	Preparando:  "Pongo en marcha la IA en tu tarjeta. Tarda unos minutos.",
	AlDia:       "Me pongo al día con lo que han aprendido los demás.",
	Buscando:    "Busco una carrera.",
	Escribiendo: "La IA hace ejercicios.",
	Aprendiendo: "Aprende de lo que le ha salido bien.",
	Repasando:   "Repaso el trabajo de otro ordenador.",
	Entregando:  "Entrego lo aprendido.",
	Esperando:   "Espero.",
	Examinando:  "Esta semana te ha tocado, por sorteo, ayudar a ponerle nota a la IA. Contesto unas preguntas y después sigo enseñando.",
	Parando:     "Paro.",
	Pausado:     "En pausa.",
}

// turno es el detalle con el que el proceso dice que la mesa aún no le da trabajo, por ser nuevo.
const turno = "turno"

// Frase cuenta un estado en una línea, para la terminal y los registros. La página tiene las suyas, en dos idiomas.
func Frase(e Estado) string {
	if e.Fase == ConFallo {
		return e.Error
	}
	t := frases[e.Fase]
	switch {
	case e.Fase == Esperando && e.Detalle == turno:
		t = "Espero mi turno: a los ordenadores nuevos se les da trabajo poco a poco, según se comprueba lo primero que hacen. No tienes que hacer nada."
	case e.Fase == Esperando && e.Carrera != nil:
		t = "Espero a que se cierre el paso."
	case e.Detalle != "" && (e.Fase == Parando || e.Fase == Esperando || e.Fase == Preparando && e.Carrera == nil):
		t = e.Detalle
	case e.Detalle != "" && e.Fase == Examinando:
		t += " Ahora: " + e.Detalle + "."
	case e.Detalle != "" && e.Fase == Preparando:
		t += " Ahora: " + e.Detalle + "."
	}
	if p := e.Progreso; p != nil && p.Total > 0 {
		t += fmt.Sprintf(" %s de %s", descarga.Tamano(p.Hechos), descarga.Tamano(p.Total))
		if p.QuedanS != nil {
			t += ", " + faltan(*p.QuedanS)
		}
		t += "."
	}
	if c := e.Carrera; e.Trabaja() && c.Aportes+c.Repasos > 0 {
		t += fmt.Sprintf(" Paso %d: %s, %d ya dentro, y %s.", c.Paso, cuantos(c.Aportes, "aporte entregado", "aportes entregados"), c.Dentro, cuantos(c.Repasos, "repaso", "repasos"))
	}
	return t
}

func cuantos(n int, uno, varios string) string {
	if n == 1 {
		return "1 " + uno
	}
	return fmt.Sprintf("%d %s", n, varios)
}

func faltan(s int64) string {
	switch {
	case s < 60:
		return "falta menos de un minuto"
	case s < 90*60:
		return fmt.Sprintf("faltan unos %d minutos", (s+30)/60)
	}
	return fmt.Sprintf("faltan unas %d horas", (s+1800)/3600)
}

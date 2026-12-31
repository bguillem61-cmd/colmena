package ensenar

import (
	"fmt"

	"colmena/interno/descarga"
	"colmena/interno/motor"
)

// Lo que gasta una mesa con el modelo grande, medido el 31-12-2026: 870 MB de memoria al empezar y unos 2 GB con muchos equipos; en el disco, 19 MB
// por paso, otros 19 por aporte y 77 cada quince pasos. En un servidor vive al lado de la puerta y de los puestos: antes de dejarlos sin sitio, se va ella.
const (
	memoriaDeMesa    = 3_700_000_000 // un servidor de «4 GB» dice algo menos
	discoParaEmpezar = 20_000_000_000
	discoParaSeguir  = 10_000_000_000
)

// memoria dice por qué este ordenador no puede llevar una mesa, o vacío si puede. En las pruebas, con un modelo minúsculo, siempre puede.
func (c ConfigMesa) memoria() string {
	if c.minuscula() {
		return ""
	}
	return pocaMemoria(motor.EsteEquipo().RAM)
}

func pocaMemoria(hay uint64) string {
	if hay == 0 || hay >= memoriaDeMesa {
		return ""
	}
	return fmt.Sprintf("Este ordenador no puede llevar una carrera: tiene %s de memoria y hacen falta 4 GB", descarga.Tamano(int64(hay)))
}

// disco dice por qué no hay sitio, o vacío si lo hay.
func (c ConfigMesa) disco(hace int64) string {
	if c.minuscula() || c.Prueba != nil && c.Prueba.Disco > 0 {
		hace = c.Prueba.Disco
	}
	return pocoDisco(int64(descarga.EspacioLibre(c.Datos)), hace)
}

func pocoDisco(libre, hace int64) string {
	if libre == 0 || libre >= hace { // 0 = no se sabe
		return ""
	}
	return fmt.Sprintf("en el disco quedan %s libres y para llevar una carrera hacen falta %s", descarga.Tamano(libre), descarga.Tamano(hace))
}

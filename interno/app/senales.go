package app

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Conocimiento dice qué se sabe de la persona que usa el ordenador.
type Conocimiento int

const (
	UsoDesconocido Conocimiento = iota // este sistema no deja saberlo
	UsoConocido                        // Inactivo es de fiar
	SinPersona                         // servidor sin pantalla ni sesión
)

// Energia dice de dónde sale la corriente.
type Energia int

const (
	EnergiaDesconocida Energia = iota
	Enchufado
	ConBateria
)

// Senales es lo que se mira antes de trabajar. Lo llena leerSenales, distinta en cada sistema.
type Senales struct {
	Uso      Conocimiento
	Inactivo time.Duration // desde la última tecla o movimiento del ratón
	Energia  Energia
	MuyCalor bool // solo donde se puede leer sin permisos especiales
}

// Lector de señales. Se cambia en las pruebas.
type Lector func(ctx context.Context) Senales

// LeerSenales mira el ordenador de verdad.
func LeerSenales(ctx context.Context) Senales {
	ctx, fin := context.WithTimeout(ctx, 4*time.Second)
	defer fin()
	return leerSenales(ctx)
}

// --- Lectura de lo que escriben las órdenes de macOS. Aquí para probarla en cualquier sistema. ---

var reHID = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)

// interpretarIoreg saca el tiempo sin tocar nada de la salida de «ioreg -c IOHIDSystem».
func interpretarIoreg(s string) (time.Duration, bool) {
	m := reHID.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	return time.Duration(n), err == nil
}

// interpretarPmset lee «pmset -g batt».
func interpretarPmset(s string) Energia {
	linea, _, _ := strings.Cut(s, "\n")
	switch {
	case strings.Contains(linea, "'AC Power'"):
		return Enchufado
	case strings.Contains(linea, "'Battery Power'"), strings.Contains(linea, "'UPS Power'"):
		return ConBateria
	}
	return EnergiaDesconocida
}

var reLimite = regexp.MustCompile(`CPU_Speed_Limit\s*=\s*(\d+)`)

// interpretarTermico lee «pmset -g therm»: si el Mac baja su velocidad por calor, se para.
func interpretarTermico(s string) bool {
	m := reLimite.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	n, err := strconv.Atoi(m[1])
	return err == nil && n < 70
}

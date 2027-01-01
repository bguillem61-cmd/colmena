package main

import (
	"math/big"
	"strings"
	"time"

	"colmena/interno/perfil"
)

// moneda es cómo está la moneda de mentira.
type moneda struct {
	perfil         perfil.Perfil
	genesis, fin   int64
	tope, apertura int64 // cuándo se abre como muy tarde, y lo que dice hoy el contrato
	pagadas        int64 // semanas
	sinRed, muda   bool
	nacida         bool // como nacerá la de verdad, sin nadie puesto de antemano
}

// poner cambia de caso: una red definitiva en cada estado de su moneda, y las tres clases de red de prueba. Los días son los
// que lleva en marcha y los que faltan para que se abra, en el reloj de cada red.
func (l *laboratorio) poner(nombre string) bool {
	c, ok := map[string]struct {
		perfil              string
		lleva, abre, pagada int64
		sinRed, muda        bool
		nacida              bool
	}{
		"sin_crear":  {perfil: "definitivo", sinRed: true},
		"sin_pagos":  {perfil: "definitivo", lleva: 12, abre: 353},
		"cerrada":    {perfil: "definitivo", lleva: 50, abre: 315, pagada: 2},
		"anunciada":  {perfil: "definitivo", lleva: 200, abre: 5, pagada: 23},
		"abierta":    {perfil: "definitivo", lleva: 300, abre: -20, pagada: 38},
		"sin_leer":   {perfil: "definitivo", lleva: 50, abre: 315, pagada: 2, muda: true},
		"simulacion": {perfil: "local", lleva: 50, abre: -50, pagada: 2},
		"prueba":     {perfil: "ensayo-cerrado", lleva: 50, abre: 315, pagada: 2},
		"caduca":     {perfil: "ensayo-publico", lleva: 50, abre: -50, pagada: 2},
		// Como nacerá de verdad: los nueve puestos, de un sorteo; nadie puesto de antemano para contestar y nada en manos de la empresa.
		"nacida":   {perfil: "ensayo-publico", lleva: 90, abre: -50, pagada: 7, nacida: true},
		"atrasada": {perfil: "ensayo-publico", lleva: 90, abre: -50, pagada: 3, nacida: true},
	}[nombre]
	if !ok {
		return false
	}
	p := perfil.Perfiles[c.perfil]
	ahora := time.Now().Unix()
	m := moneda{perfil: p, genesis: ahora - c.lleva*p.Dia, pagadas: c.pagada, sinRed: c.sinRed, muda: c.muda, nacida: c.nacida}
	if m.tope = p.AperturaMaxima(m.genesis); m.tope > 0 {
		m.apertura = ahora + c.abre*p.Dia
	}
	if p.DuracionDias > 0 {
		m.fin = m.genesis + p.DuracionDias*86400
	}
	l.m.Store(&m)
	return true
}

func (m moneda) semana() int64 { return (time.Now().Unix() - m.genesis) / m.perfil.Epoca() }

// cadena de mentira: lo que contestan los contratos en ese caso, solo para ver la moneda en las pruebas.
func (l *laboratorio) cadena(a, datos string) (string, bool) {
	m := l.m.Load()
	if len(datos) < 10 || m.muda {
		return "", false
	}
	sel, resto := datos[2:10], datos[10:]
	creadas := func(n int64) string { // antes del primer pago no hay ninguna
		if m.pagadas == 0 {
			n = 0
		}
		return palabra(ether(n))
	}
	switch firmaDe[sel] {
	case "CAP()":
		return palabra(ether(1_000_000_000)), true
	case "acunado()":
		return creadas(20_000), true
	case "totalSupply()":
		return creadas(19_990), true
	case "FIN()":
		return palabra(big.NewInt(m.fin)), true
	case "apertura()":
		return palabra(big.NewInt(m.apertura)), true
	case "EMPRESA()":
		return "0x" + strings.Repeat("0", 24) + dir(0xe1)[2:], true
	case "ultimaFinalizada()":
		if m.pagadas == 0 {
			return palabra(new(big.Int)) + palabra(new(big.Int))[2:], true
		}
		return palabra(big.NewInt(1)) + palabra(big.NewInt(m.pagadas - 1))[2:], true
	case "balanceOf(address)":
		if len(resto) != 64 {
			return "", false
		}
		s := map[string]int64{dir(0x13): 11_990, dir(0x14): 2_000, dir(0x15): 1_000, dir(0xb1): 3_000, dir(0xb2): 2_000}
		return creadas(s[strings.ToLower("0x"+resto[24:])]), true
	case "liberable()":
		return palabra(new(big.Int)), true
	}
	return "", false
}

var firmaDe = map[string]string{
	"ec81b483": "CAP()", "8b107ac1": "acunado()", "18160ddd": "totalSupply()", "4eac9d86": "FIN()", "ce184b21": "apertura()",
	"70a08231": "balanceOf(address)", "540376c3": "liberable()", "b8b79ad5": "EMPRESA()", "d8fb9c8c": "ultimaFinalizada()",
}

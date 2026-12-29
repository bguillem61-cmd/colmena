package main

import (
	"math/big"
	"strings"
)

// cadena de mentira: valores fijos por función, solo para ver la página Moneda en las pruebas.
func (l *laboratorio) cadena(a, datos string) (string, bool) {
	if len(datos) < 10 {
		return "", false
	}
	sel, resto := datos[2:10], datos[10:]
	if l.sinCadena {
		return "", false
	}
	switch firmaDe[sel] {
	case "CAP()":
		return palabra(ether(1_000_000_000)), true
	case "acunado()":
		return palabra(ether(20_000)), true
	case "totalSupply()":
		return palabra(ether(19_990)), true
	case "FIN()":
		return palabra(big.NewInt(l.fin)), true
	case "EMPRESA()":
		return "0x" + strings.Repeat("0", 24) + dir(0xe1)[2:], true
	case "ultimaFinalizada()":
		return palabra(big.NewInt(1)) + palabra(big.NewInt(1))[2:], true
	case "balanceOf(address)":
		if len(resto) != 64 {
			return "", false
		}
		s := map[string]int64{dir(0x13): 11_990, dir(0x14): 2_000, dir(0x15): 1_000, dir(0xb1): 3_000, dir(0xb2): 2_000}
		return palabra(ether(s[strings.ToLower("0x"+resto[24:])])), true
	case "liberable()":
		return palabra(new(big.Int)), true
	}
	return "", false
}

var firmaDe = map[string]string{
	"ec81b483": "CAP()", "8b107ac1": "acunado()", "18160ddd": "totalSupply()", "4eac9d86": "FIN()",
	"70a08231": "balanceOf(address)", "540376c3": "liberable()", "b8b79ad5": "EMPRESA()", "d8fb9c8c": "ultimaFinalizada()",
}

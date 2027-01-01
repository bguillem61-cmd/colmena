package main

import (
	"testing"

	"colmena/interno/cadena"

	"github.com/ethereum/go-ethereum/common"
)

// La lista pública de puertas la puede llenar cualquiera de anuncios inventados. Aunque ya no se consiga leer entera, una puerta de verdad se sigue apuntando antes de que caduque su sitio, y sin gastar una comisión
// cada vez que mira.
func TestUnaPuertaSeApuntaAunqueNoSeLeaLaLista(t *testing.T) {
	const dia = 86400
	yo := cadena.AnuncioPuerta{Quien: common.HexToAddress("0x1"), Clave: [32]byte{31: 7}, Dominio: "puerta.ejemplo"}
	con := func(caduca int64, f func(*cadena.AnuncioPuerta)) []cadena.AnuncioPuerta {
		x := yo
		if x.Caduca = caduca; f != nil {
			f(&x)
		}
		return []cadena.AnuncioPuerta{{Quien: common.HexToAddress("0x2"), Dominio: "otra.ejemplo", Caduca: 1e9}, x}
	}
	const ahora = 1000 * dia
	for _, x := range []struct {
		que     string
		l       []cadena.AnuncioPuerta
		aMedias bool
		ultima  int64
		toca    bool
	}{
		{"está y le queda tiempo", con(ahora+31*dia, nil), false, 0, false},
		{"está, aunque no se haya leído entera", con(ahora+31*dia, nil), true, 0, false},
		{"le quedan menos de treinta días", con(ahora+30*dia, nil), false, 0, true},
		{"ha cambiado de nombre", con(ahora+80*dia, func(a *cadena.AnuncioPuerta) { a.Dominio = "antes.ejemplo" }), false, 0, true},
		{"ha cambiado de clave", con(ahora+80*dia, func(a *cadena.AnuncioPuerta) { a.Clave = [32]byte{} }), false, 0, true},
		{"no está", con(0, nil)[:1], false, 0, true},
		{"no se lee entera y no sabe si está", nil, true, 0, true},
		{"no se lee entera y se apuntó hace poco", nil, true, ahora - 40*dia, false},
		{"no se lee entera y se apuntó hace mucho", nil, true, ahora - 46*dia, true},
	} {
		if toca := tocaApuntarse(x.l, x.aMedias, yo, ahora, dia, x.ultima); toca != x.toca {
			t.Errorf("%s: %v", x.que, toca)
		}
	}
}

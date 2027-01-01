package libro

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// La historia con la que nace una red (red.json, «historia»): las cuentas que ya trabajaban antes, con sus puntos. De ahí sale quién repasa a los voluntarios hasta que haya una época pagada de la que sacarlo. Sin ella,
// las primeras siete semanas solo los mira un árbitro puesto a dedo.
type inicial struct {
	V      int              `json:"v"`
	Puntos map[string]int64 `json:"puntos"`
}

const (
	maxInicial       = 10_000
	maxPuntosInicial = 1 << 48 // de una cuenta: así la suma de todas cabe de sobra
)

// EscribirInicial da ese fichero, en la única forma en que vale: por orden de cuenta y sin espacios.
func EscribirInicial(puntos map[string]int64) ([]byte, error) {
	b, err := json.Marshal(inicial{1, puntos})
	if err == nil {
		_, err = leerInicial(b)
	}
	return b, err
}

func leerInicial(b []byte) (*Referencia, error) {
	var x inicial
	if err := json.Unmarshal(b, &x); err != nil || x.V != 1 || len(x.Puntos) == 0 || len(x.Puntos) > maxInicial {
		return nil, errors.New("la historia con la que nace la red no se entiende, o no lleva a nadie")
	}
	if otra, err := json.Marshal(x); err != nil || !bytes.Equal(otra, b) {
		return nil, errors.New("la historia con la que nace la red no está escrita en la forma acordada")
	}
	h := &Referencia{Inicial: true, Puntos: make(map[common.Address]int64, len(x.Puntos))}
	for c, n := range x.Puntos {
		d, err := direccion(c, "la historia con la que nace la red")
		if err != nil || c != sobre.Dir(d) || n < 1 || n > maxPuntosInicial {
			return nil, errors.New("la historia con la que nace la red lleva algo que no es una cuenta con sus puntos: " + c)
		}
		h.Puntos[d] = n
	}
	return h, nil
}

// Empezar pone la historia con la que nace la red, desde su fichero. Tiene que ser el que dice red.json.
func (r *Reglas) Empezar(fichero []byte) error {
	if !strings.EqualFold(sobre.ID(fichero), r.Red.Historia) {
		return errors.New("la historia con la que nace la red no es la de red.json")
	}
	h, err := leerInicial(fichero)
	if err == nil {
		r.inicial = h
	}
	return err
}

// Inicial es esa historia. nil si la red no nace con ninguna.
func (r *Reglas) Inicial() *Referencia { return r.inicial }

// FaltaInicial: red.json dice que hay una y no se ha puesto. Sin ella saldrían otras cuentas que a los demás.
func (r *Reglas) FaltaInicial() error {
	if r.Red.Historia != "" && r.inicial == nil {
		return errors.New("falta la historia con la que nace la red (red.json, «historia»): el fichero " + r.Red.Historia)
	}
	return nil
}

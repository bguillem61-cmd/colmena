package cadena

// Descripción (abi) y código de los contratos, copiados de contratos/abi y metidos en el programa.
//
//go:generate sh copiar_abi.sh

import (
	"bytes"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

//go:embed abi
var ficheros embed.FS

// Nombres de los contratos, iguales que los ficheros de contratos/abi.
const (
	cLiquidador = "Liquidador"
	cMoneda     = "Moneda"
	cCaja       = "Caja"
	cBoveda     = "Boveda"
	cFondo      = "Fondo"
	cRegistro   = "Registro"
)

var todos = []string{cLiquidador, cMoneda, cCaja, cBoveda, cFondo, cRegistro}

// descripciones lee los abi una sola vez. Que estén mal es un fallo de quien ha hecho el programa.
var descripciones = sync.OnceValues(func() (map[string]abi.ABI, error) {
	m := map[string]abi.ABI{}
	for _, n := range todos {
		b, err := ficheros.ReadFile("abi/" + n + ".json")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		a, err := abi.JSON(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("la descripción del contrato %s está mal: %w", n, err)
		}
		m[n] = a
	}
	return m, nil
})

func descripcion(nombre string) (abi.ABI, error) {
	m, err := descripciones()
	if err != nil {
		return abi.ABI{}, err
	}
	a, ok := m[nombre]
	if !ok {
		return abi.ABI{}, fmt.Errorf("este programa no trae la descripción del contrato %s", nombre)
	}
	return a, nil
}

// codigoCreacion devuelve los bytes que crean un contrato.
func codigoCreacion(nombre string) ([]byte, error) {
	b, err := ficheros.ReadFile("abi/" + nombre + ".bin")
	if err != nil {
		return nil, fmt.Errorf("este programa no trae el código del contrato %s", nombre)
	}
	c, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(string(b)), "0x"))
	if err != nil || len(c) == 0 {
		return nil, fmt.Errorf("el código del contrato %s que trae este programa está mal", nombre)
	}
	return c, nil
}

func empaquetar(contrato, metodo string, args ...any) ([]byte, error) {
	a, err := descripcion(contrato)
	if err != nil {
		return nil, err
	}
	b, err := a.Pack(metodo, args...)
	if err != nil {
		return nil, fmt.Errorf("no puedo preparar %s.%s: %w", contrato, metodo, err)
	}
	return b, nil
}

func desempaquetar(contrato, metodo string, b []byte) ([]any, error) {
	a, err := descripcion(contrato)
	if err != nil {
		return nil, err
	}
	r, err := a.Unpack(metodo, b)
	if err != nil {
		return nil, fmt.Errorf("respuesta que no entiendo de %s.%s: %w", contrato, metodo, err)
	}
	return r, nil
}

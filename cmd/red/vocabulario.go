package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"io"
	"strings"
)

// vocabularioDentro es el tokenizer.json de Qwen3.6-35B-A3B (licencia Apache-2.0, de Alibaba Cloud), comprimido. Con él se vuelven a leer las respuestas de quien enseña: sin
// él no se puede comprobar ni pagar nada de eso. Va dentro del programa porque la primera puerta de una red nueva no tiene a quién pedírselo.
//
//go:embed vocabulario.json.gz
var vocabularioDentro []byte

const shaVocabularioDentro = "5f9e4d4901a92b997e463c1f46055088b6cca5ca61a6522d1b9f64c4bb81cb42"

// vocabularioPropio da el vocabulario que lleva el programa, si es el que pide la red.
func vocabularioPropio(sha string) ([]byte, error) {
	if !strings.EqualFold(sha, shaVocabularioDentro) {
		return nil, errors.New("este programa no lleva ese vocabulario")
	}
	r, err := gzip.NewReader(bytes.NewReader(vocabularioDentro))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

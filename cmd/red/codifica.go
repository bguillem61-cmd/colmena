package main

import "encoding/base64"

func decodificar(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

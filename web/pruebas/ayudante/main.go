// Ayudante de las pruebas de la web. NO forma parte de ningún programa publicado.
//
// Sin argumentos: lee de la entrada una orden JSON por línea y contesta otra. Sirve para comprobar
// que la web (JavaScript) y el programa (Go) cifran igual, en los dos sentidos.
//
//	{"o":"clave"}                                  -> {"publica","privada"}
//	{"o":"cerrar","publica","id","texto","sal","trozos":[ct…]} -> cierra; con sal y trozos, abre una respuesta
//	{"o":"abrir","privada","id","enc","ct","respuesta":[…]}    -> abre y cifra los trozos de respuesta
//
// «ayudante puerta D1,D2»: puertas de mentira que hablan el protocolo cifrado de verdad (puerta.go).
package main

import (
	"bufio"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"colmena/interno/cifrado"
	"colmena/interno/puerta/enlace"
)

var b64 = base64.RawURLEncoding.Strict()

type orden struct {
	O         string   `json:"o"`
	Publica   string   `json:"publica"`
	Privada   string   `json:"privada"`
	ID        string   `json:"id"`
	Texto     string   `json:"texto"`
	Enc       string   `json:"enc"`
	Ct        string   `json:"ct"`
	Sal       string   `json:"sal"`
	Trozos    []string `json:"trozos"`
	Respuesta []string `json:"respuesta"`
}

// guardado: lo que hace falta para abrir la respuesta a una pregunta que cerró Go.
var guardado = map[string]func(string) ([]byte, error){}

func hacer(o orden) (map[string]any, error) {
	switch o.O {
	case "clave":
		k, err := cifrado.NuevaClave()
		if err != nil {
			return nil, err
		}
		return map[string]any{"publica": b64.EncodeToString(k.PublicKey().Bytes()), "privada": b64.EncodeToString(k.Bytes())}, nil

	case "cerrar":
		pub, err := b64.DecodeString(o.Publica)
		if err != nil {
			return nil, err
		}
		enc, ct, exp, err := cifrado.Cerrar(pub, o.ID, []byte(o.Texto))
		if err != nil {
			return nil, err
		}
		guardado[o.ID] = exp
		return map[string]any{"enc": b64.EncodeToString(enc), "ct": b64.EncodeToString(ct)}, nil

	case "leer": // abre los trozos que cifró JavaScript para una pregunta que cerró Go
		exp := guardado[o.ID]
		if exp == nil {
			return nil, errors.New("no guardo esa pregunta")
		}
		f, err := cifrado.NuevoFlujo(exp, o.ID, o.Sal)
		if err != nil {
			return nil, err
		}
		var r []string
		for i, t := range o.Trozos {
			c, err := b64.DecodeString(t)
			if err != nil {
				return nil, err
			}
			p, err := f.Abrir(c, i == len(o.Trozos)-1)
			if err != nil {
				return nil, fmt.Errorf("trozo %d: %w", i, err)
			}
			r = append(r, string(p))
		}
		return map[string]any{"respuesta": r}, nil

	case "abrir":
		pb, err := b64.DecodeString(o.Privada)
		if err != nil {
			return nil, err
		}
		k, err := ecdh.X25519().NewPrivateKey(pb)
		if err != nil {
			return nil, err
		}
		enc, err := b64.DecodeString(o.Enc)
		if err != nil {
			return nil, err
		}
		ct, err := b64.DecodeString(o.Ct)
		if err != nil {
			return nil, err
		}
		texto, exp, err := cifrado.Abrir(k, o.ID, enc, ct)
		if err != nil {
			return nil, err
		}
		sal, err := cifrado.NuevaSal()
		if err != nil {
			return nil, err
		}
		f, err := cifrado.NuevoFlujo(exp, o.ID, sal)
		if err != nil {
			return nil, err
		}
		var ts []string
		for i, t := range o.Respuesta {
			c, err := f.Cerrar([]byte(t), i == len(o.Respuesta)-1)
			if err != nil {
				return nil, err
			}
			ts = append(ts, b64.EncodeToString(c))
		}
		return map[string]any{"texto": string(texto), "sal": sal, "trozos": ts}, nil
	}
	return nil, fmt.Errorf("no conozco la orden %q", o.O)
}

func main() {
	if len(os.Args) > 3 && os.Args[1] == "orden" { // orden ID PUERTA…: el mismo orden que usa la red
		var us []string
		for _, u := range os.Args[3:] {
			us = append(us, strings.TrimRight(u, "/"))
		}
		fmt.Println(strings.Join(enlace.Orden(os.Args[2], us), " "))
		return
	}
	if len(os.Args) > 1 {
		if os.Args[1] != "puerta" || len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "uso: ayudante [puerta DIRECCIÓN,DIRECCIÓN | orden ID PUERTA…]")
			os.Exit(2)
		}
		if err := puerta(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "ayudante:", err)
			os.Exit(1)
		}
		return
	}
	e := bufio.NewScanner(os.Stdin)
	e.Buffer(nil, 4<<20)
	s := json.NewEncoder(os.Stdout)
	for e.Scan() {
		var o orden
		err := json.Unmarshal(e.Bytes(), &o)
		var r map[string]any
		if err == nil {
			r, err = hacer(o)
		}
		if err != nil {
			r = map[string]any{"error": err.Error()}
		}
		if err := s.Encode(r); err != nil {
			os.Exit(1)
		}
	}
}

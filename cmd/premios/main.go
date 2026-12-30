// Programa premios: el calculador en Go de mejora/premios y quien paga en la cadena de mentira. Solo para simular: se niega a hablar
// con una cadena que no esté en este ordenador. Lo normal es no usarlo a mano: lo lanza «python3 -m premios» desde mejora/.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"colmena/interno/perfil"
	"colmena/interno/premios"
)

const uso = `Uso:
  premios calcular CARRERA cuentas.json semana.json SALIDA [parecido.json]   hace las cuentas y escribe SALIDA/resumen.txt
  premios desplegar http://127.0.0.1:PUERTO CADENA                           crea los contratos definitivos en una cadena de mentira (anvil)
  premios unirse red.json CADENA CARTERA,CARTERA…                            en vez de crearlos: para pagar en una cadena de mentira que ya está en marcha,
                                                                             firmando con los puestos que ocupan esas carteras
  premios publicar CADENA resumen.txt                                        publica unas cuentas, espera el plazo de veto y crea las monedas
  premios cobrar CADENA resumen.txt                                          paga a cada cuenta lo suyo
  premios cambiar CADENA NOMBRE FICHERO                                      los puestos aprueban otro modelo
CADENA es una carpeta: guarda ahí las direcciones y las llaves, que son de usar y tirar.`

func main() {
	if err := correr(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func correr(ctx context.Context, a []string) error {
	que := func(orden string, menos, mas int) bool { return len(a) > menos && len(a) <= mas+1 && a[0] == orden }
	dice := func(x any, err error) error {
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(x)
	}
	switch {
	case que("calcular", 4, 5):
		return calcular(a[1:])
	case que("desplegar", 2, 2):
		return dice(premios.Desplegar(ctx, a[1], a[2]))
	case que("unirse", 3, 3):
		red, err := perfil.Leer(a[1])
		if err != nil {
			return err
		}
		return dice(premios.Unirse(ctx, red, a[2], strings.Split(a[3], ",")))
	case que("publicar", 2, 2), que("cobrar", 2, 2):
		texto, err := os.ReadFile(a[2])
		if err != nil {
			return err
		}
		if a[0] == "cobrar" {
			return dice(premios.Cobrar(ctx, a[1], texto))
		}
		return dice(premios.Publicar(ctx, a[1], texto))
	case que("cambiar", 3, 3):
		b, err := os.ReadFile(a[3])
		if err != nil {
			return err
		}
		return dice(premios.Cambiar(ctx, a[1], a[2], b))
	}
	return errors.New(uso)
}

func calcular(a []string) error {
	cuentas, err := premios.LeerCuentas(a[1])
	if err != nil {
		return err
	}
	semana, err := premios.LeerSemana(a[2])
	if err != nil {
		return err
	}
	var parecido map[string]*big.Int
	if len(a) > 4 {
		if parecido, err = premios.LeerParecido(a[4]); err != nil {
			return err
		}
	}
	r, err := premios.Calcular(a[0], cuentas, semana, parecido)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a[3], 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(a[3], "resumen.txt"), r.Texto, 0o644); err != nil {
		return err
	}
	if parecido != nil {
		if err := os.WriteFile(filepath.Join(a[3], "segundo.txt"), r.Segundo, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("0x%x\n", r.Raiz)
	return nil
}

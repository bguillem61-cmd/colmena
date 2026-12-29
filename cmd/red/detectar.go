package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"colmena/interno/motor"
	"colmena/interno/perfil"
)

func init() {
	ordenes["detectar"] = orden{"busca en un texto la marca pública de esta IA", correrDetectar}
}

const maxTexto = 2 << 20

func correrDetectar(ctx context.Context, args []string) error {
	op := opciones("detectar")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	man := op.String("manifiesto", "", "otro modelo: fichero de manifiesto")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() != 1 {
		return malUso("escribe el nombre de un fichero de texto (o - para leerlo de la entrada)")
	}
	texto, err := leerTextoDe(op.Arg(0))
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	var red *perfil.Red
	if red, _, err = abrirRedCruda(*rutaRed); err != nil {
		return err
	}
	ia, err := iaLocal(dir, *man, red, func(s string) { fmt.Fprintln(os.Stderr, s) })
	if err != nil {
		return err
	}
	if !ia.Listo() {
		return fmt.Errorf("para buscar la marca hace falta el diccionario del modelo: abre antes el programa y baja la IA («red app»)")
	}
	m, err := ia.Abrir(ctx)
	if err != nil {
		return err
	}
	defer m.Cerrar()
	d, err := motor.Detectar(ctx, m, texto)
	if err != nil {
		return err
	}
	fmt.Println(fraseMarca(d))
	return nil
}

// fraseMarca nunca dice que un texto sea de una persona: quitar la marca es fácil.
func fraseMarca(d motor.Deteccion) string {
	if d.Respuesta == motor.LlevaMarca {
		return fmt.Sprintf("Lleva la marca de esta IA: probablemente lo escribió ella. Fichas miradas: %d. Probabilidad de que sea casualidad: %.2g.", d.Fichas, d.Azar)
	}
	return fmt.Sprintf("No lo sabemos. Un texto corto, traducido o retocado pierde la marca, así que esto no significa que lo escribiera una persona. Fichas miradas: %d.", d.Fichas)
}

func leerTextoDe(ruta string) (string, error) {
	r := io.Reader(os.Stdin)
	if ruta != "-" {
		f, err := os.Open(ruta)
		if err != nil {
			return "", err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, maxTexto+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxTexto {
		return "", fmt.Errorf("el texto ocupa más de 2 MB: prueba con una parte")
	}
	return string(b), nil
}

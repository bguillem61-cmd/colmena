package main

import (
	"context"
	"fmt"
	"time"

	"colmena/interno/app"
)

func init() {
	ordenes["cerrar"] = orden{"cierra el programa si está abierto", correrCerrar}
}

func correrCerrar(ctx context.Context, args []string) error {
	op := opciones("cerrar")
	datos := op.String("datos", "", "carpeta de datos")
	if err := leer(op, args); err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	ctx, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	habia, err := app.CerrarAbierto(ctx, dir)
	if err != nil {
		return err
	}
	if habia {
		fmt.Println("Programa cerrado.")
	} else {
		fmt.Println("No había ningún programa abierto.")
	}
	return nil
}

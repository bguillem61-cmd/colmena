package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["contesta"] = orden{"contesta preguntas de la web en un ordenador sin puestos ni puerta; tiene que estar en la lista de la red", correrContesta}
}

// correrContesta añade manos a la web: otro ordenador identificado, mejor si tiene tarjeta gráfica, que contesta a personas. No hace
// falta abrir puertos ni una dirección fija: es él quien pregunta a las puertas si hay algo para él. Quien lo lleva puede leer las
// preguntas, y por eso solo vale si su clave está en «contestadores» de red.json, con quién responde de él.
func correrContesta(ctx context.Context, args []string) error {
	op := opciones("contesta")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos, con las claves de este ordenador")
	modelo := op.String("manifiesto", "", "fichero con el manifiesto del modelo, si no lo dan las puertas")
	crear := op.Bool("clave", false, "solo crea las claves, si no están, y escribe la parte pública que va en la lista de la red")
	detalle := op.Bool("detalle", false, "escribe también los detalles técnicos")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	k, err := claves.AbrirOCrear(dir, nil)
	if err != nil {
		return err
	}
	yo := perfil.Contestador{Nodo: dirDe(k.Nodo), ClaveX: sobre.B64.EncodeToString(k.X.PublicKey().Bytes())}
	publica, err := json.Marshal(map[string]string{"nodo": yo.Nodo, "clave_x": yo.ClaveX})
	if err != nil {
		return err
	}
	if *crear {
		fmt.Println(string(publica))
		return nil
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, yo.Nodo) && c.ClaveX == yo.ClaveX })
	if i < 0 {
		return fmt.Errorf("este ordenador no está en la lista de los que contestan en esta red. Su parte pública es %s; la privada está en %s y no sale de aquí", publica, dir)
	}
	nivel := slog.LevelInfo
	if *detalle {
		nivel = slog.LevelDebug
	}
	reg := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: nivel}))
	fmt.Printf("Contesta: %s, en nombre de %s\n%s\n", yo.Nodo, red.Contestadores[i].Responsable, red.Perfil.Aviso)
	ia := nuevaIADeTodos(red, dir, *modelo, func(string) [][]byte { return nil }, reg)
	defer ia.Cerrar()
	c := nodo.Config{Red: red, Datos: filepath.Join(dir, "contesta"), Clave: k.Nodo, ClaveX: k.X, SoloContesta: true, Vigencias: seguirModelos(ctx, red, dir, reg), Registro: reg}
	if red.Contratos.Fin == 0 { // con la moneda abierta, el 70 % de lo que se gasta en sus respuestas es de esta cuenta
		if c.FirmaCuenta, err = cartera.FirmarCuenta(k.Nodo, crypto.PubkeyToAddress(k.Nodo.PublicKey)); err != nil {
			return err
		}
		c.Cuenta = yo.Nodo
	}
	go adelantar(ctx, c.Vigencias, red, dir, 0, ia.ensayar, reg)
	contestarSiempre(ctx, c, ia, reg)
	return nil
}

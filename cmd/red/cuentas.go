package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"colmena/interno/guarda"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
)

func init() {
	ordenes["cuentas"] = orden{"guarda aquí las cuentas de todas las épocas pagadas y se las devuelve a los puestos si las pierden", correrCuentas}
}

// correrCuentas lo puede hacer cualquiera, sin ayudar con la IA y sin cartera. Los programas que ayudan ya lo hacen solos.
func correrCuentas(ctx context.Context, args []string) error {
	op := opciones("cuentas")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas), por si ya no contesta ninguna de red.json")
	una := op.Bool("una-vez", false, "guarda y devuelve lo que falte ahora, y termina")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	puertas, err := puertasDe(ctx, red, dir, porComas(*puerta), h)
	if err != nil {
		return err
	}
	k, hay := vivas.AbrirPerezosa(red).(guarda.Cadena)
	if !hay {
		return fmt.Errorf("red.json no trae ningún punto de acceso a la cadena")
	}
	g := &guarda.Guarda{Dir: guarda.Carpeta(dir, red.Contratos.Liquidador), Red: strings.ToLower(red.Contratos.Liquidador), Cadena: k, HTTP: h, Puertas: puertas}
	fmt.Printf("Guardo las cuentas en %s\n", g.Dir)
	for {
		v, err := g.Dar(ctx)
		if ctx.Err() != nil {
			return nil
		}
		fmt.Printf("%s  Épocas pagadas guardadas: %d (%s). Nuevas: %d. Devueltas a los puestos: %d.%s\n", time.Now().Format("2006-01-02 15:04"), v.Guardadas,
			tamano(v.Bytes), v.Nuevas, v.Devueltas, map[bool]string{true: fmt.Sprintf(" No las enseña ninguna puerta: %d.", v.Faltan)}[v.Faltan > 0])
		if *una {
			return err
		}
		if err != nil {
			fmt.Println("  Lo vuelvo a intentar más tarde:", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(guarda.Cada(red.Perfil.Dia)):
		}
	}
}

func tamano(b int64) string {
	if b < 1<<20 {
		return fmt.Sprintf("%d KB", (b+1023)/1024)
	}
	return strings.Replace(fmt.Sprintf("%.1f MB", float64(b)/(1<<20)), ".", ",", 1)
}

// conocidas son las puertas que se saben sin preguntar a nadie: las dichas aquí, las de red.json, las apuntadas a mano y las que ya han contestado otras veces.
func conocidas(red perfil.Red, datos string, otras []string) []string {
	mano, _ := enlace.LeerPuertas(datos)
	return sinRepetir(slices.Concat(otras, red.Puertas, mano, enlace.PuertasVistas(datos, red.Perfil.Nombre == "local")))
}

func sinRepetir(us []string) []string {
	ya := map[string]bool{}
	return slices.DeleteFunc(us, func(u string) bool {
		repetida := ya[u]
		ya[u] = true
		return repetida
	})
}

// puertasDe da las puertas por las que se puede entrar: las conocidas y las que se anuncian en el contrato Registro, que se miran de vez en cuando.
func puertasDe(ctx context.Context, red perfil.Red, datos string, otras []string, h *http.Client) (func() []string, error) {
	local := red.Perfil.Nombre == "local"
	for i, u := range otras {
		var err error
		if otras[i], err = enlace.LimpiarPuerta(u, local); err != nil {
			return nil, malUso("--puerta: %v", err)
		}
	}
	sil, err := vivas.Nuevo(vivas.Config{Red: red, Cadena: vivas.AbrirPerezosa(red), HTTP: h, SoloHistoria: true, Mudas: ficheroMudas(datos)})
	if err != nil {
		return nil, err
	}
	var mas []string
	var mirado time.Time
	return func() []string {
		if time.Since(mirado) > time.Hour {
			mirado = time.Now()
			c, fin := context.WithTimeout(ctx, 15*time.Second)
			if l, err := sil.PuertasAnunciadas(c); err == nil {
				mas = l
			}
			fin()
		}
		return sinRepetir(append(conocidas(red, datos, otras), mas...))
	}, nil
}

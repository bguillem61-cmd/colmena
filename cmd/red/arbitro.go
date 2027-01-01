package main

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"colmena/interno/asiento"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["arbitro"] = orden{"repite trabajos de otros para comprobarlos, en un ordenador que no lleva ningún puesto", correrArbitro}
}

// correrArbitro es para el ordenador de una persona de confianza, mejor si tiene tarjeta gráfica. Solo lee lo que cualquiera
// puede leer (trabajos firmados y ejercicios) y firma lo que le sale. Nunca ve preguntas de personas ni sus direcciones.
func correrArbitro(ctx context.Context, args []string) error {
	op := opciones("arbitro")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos, con la clave de este árbitro")
	cart := op.String("cartera", "", "carpeta de la cartera que ocupa uno de los nueve puestos: arbitra en su nombre cuando callan los árbitros de red.json")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas), por si ya no contesta ninguna de red.json")
	ficheros := op.String("ficheros", "", "carpeta con el manifiesto, la campaña y el banco; vacío = se bajan de una puerta")
	modelo := op.String("manifiesto", "", "fichero con el manifiesto del modelo, si no lo dan las puertas")
	cada := op.Duration("estado", time.Minute, "cada cuánto escribir una línea con el estado; 0 = nunca")
	detalle := op.Bool("detalle", false, "escribe también los detalles técnicos")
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
	c := asiento.Config{SoloArbitro: true}
	if *cart != "" {
		k, err := cartera.Abrir(filepath.Join(*cart, cartera.Fichero), os.Getenv("RED_CONTRASENA"))
		if err != nil {
			return fmt.Errorf("no puedo abrir la cartera de %s: %w", *cart, err)
		}
		c.Clave = k.ClaveCuenta()
	} else {
		k, err := claves.AbrirOCrear(dir, nil)
		if err != nil {
			return err
		}
		c.Clave, c.ClaveArbitro = k.Arbitro, k.Arbitro
		if !contieneDir(red.Arbitros, k.Arbitro) {
			return fmt.Errorf("este ordenador todavía no es árbitro de esta red. Su dirección pública es %s: tiene que estar en «arbitros» de red.json. La clave está en %s y no sale de aquí", dirDe(k.Arbitro), dir)
		}
	}
	nivel := slog.LevelInfo
	if *detalle {
		nivel = slog.LevelDebug
	}
	c.Registro = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: nivel}))
	aviso := func(s string) { c.Registro.Info(s) }
	fmt.Printf("Árbitro: %s\n%s\n", dirDe(c.Clave), red.Perfil.Aviso)
	avisaListo("Empieza.")
	otras := porComas(*puerta)
	if err := prepararArbitro(ctx, &c, red, *ficheros, otras, aviso); err != nil {
		return err
	}
	c.Datos = filepath.Join(dir, "arbitro-"+strings.ToLower(red.Contratos.Liquidador)[2:12])
	mirarModelos(ctx, c.Vigencias, c.Registro)
	ia := nuevaIADeTodos(red, dir, *modelo, func(string) [][]byte { return nil }, c.Registro)
	defer ia.Cerrar()
	c.Motor = func(w *libro.Trabajo) motor.Motor { return ia.tareas(w.SHAManifiesto) }
	if err := ia.abrirYa(ctx, ia.tareas(modeloDeAhora(c.Vigencias))); err != nil {
		return nil // lo han parado antes de empezar
	}
	a, err := asiento.Nuevo(c)
	if err != nil {
		return err
	}
	defer a.Cerrar()
	go c.Sillas.Correr(ctx)
	go c.Vigencias.Correr(ctx)
	go adelantar(ctx, c.Vigencias, red, dir, guardaArbitro(red), ia, c.Registro)
	if *cada > 0 {
		go func() {
			t := time.NewTicker(*cada)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					l := lineaDeArbitro(a.Estado().Arbitro)
					fmt.Println(l)
					avisaListo(l)
				}
			}
		}()
	}
	if err := a.Correr(ctx); ctx.Err() == nil {
		return err
	}
	return nil
}

// prepararArbitro reúne las reglas de la red y quién ocupa cada puesto. Insiste: al encender el ordenador puede no haber red.
func prepararArbitro(ctx context.Context, c *asiento.Config, red perfil.Red, ficheros string, otras []string, aviso func(string)) error {
	for espera := 5 * time.Second; ; espera = min(2*espera, 5*time.Minute) {
		x, k, err := nuevoComprobador(ctx, red, ficheros, otras, nil, aviso)
		if err == nil {
			c.Reglas, c.Vigencias, c.Azar, c.Cadena = x.Reglas, x.Vigencias, x.Azar, k
			if c.Sillas, err = vivas.Nuevo(vivas.Config{Red: red, Cadena: k, Puertas: func() []string { return otras }, Registro: c.Registro}); err == nil {
				err = c.Sillas.Refrescar(ctx)
			}
		}
		var u errorDeUso
		if err == nil || errors.As(err, &u) {
			return err
		}
		aviso("todavía no puedo empezar: " + err.Error() + ". Lo vuelvo a intentar en " + espera.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(espera):
		}
	}
}

func dirDe(k *ecdsa.PrivateKey) string { return sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) }

func lineaDeArbitro(e *asiento.EstadoArbitro) string {
	if e == nil {
		return "Todavía no arbitro."
	}
	if e.Espera {
		return fmt.Sprintf("Espero: ya trabajan los árbitros de red.json. Trabajos que miraría si callaran: %d.", e.Cola)
	}
	s := fmt.Sprintf("Comprobados: %d bien, %d mal, %d en duda, %d que no he podido. En cola: %d (%d puestos en duda por alguien).", e.Bien, e.Mal, e.Duda, e.Imposibles, e.Cola, e.Marcados)
	if e.SegMedio > 0 {
		s += fmt.Sprintf(" Unos %d segundos cada uno.", e.SegMedio)
	}
	return s
}

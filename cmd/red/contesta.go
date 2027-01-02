package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/contestadores"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["contesta"] = orden{"contesta preguntas de personas con la IA de este ordenador, sin puestos ni puerta y sin pedir permiso a nadie", correrContesta}
}

// opcionesResponde dicen quién responde de lo que contesta un ordenador.
type opcionesResponde struct{ responsable, contacto, pais string }

// quien da lo dicho en la línea de órdenes. Si no está en red.json hacen falta las tres cosas: se enseñan antes de la primera pregunta.
func (o opcionesResponde) quien(enRed bool) (r nodo.Responde, err error) {
	r = nodo.Responde{Responsable: strings.TrimSpace(o.responsable), Contacto: strings.TrimSpace(o.contacto), Pais: strings.ToUpper(strings.TrimSpace(o.pais))}
	if enRed && r.Contacto == "" { // en un servidor, --responsable y --pais son también los de su puerta
		return nodo.Responde{}, nil
	}
	if e := contestadores.Datos(r.Responsable, r.Contacto, r.Pais); e != nil {
		return r, malUso("%v. Para contestar a personas di quién responde: --responsable \"Tu nombre o el de tu entidad\" --contacto \"correo o página\" --pais ES. Lo verá todo el mundo", e)
	}
	return r, nil
}

const avisoContesta = `Vas a contestar a personas:
  - Este ordenador puede leer lo que preguntan, y tú con él. No lo guardes ni lo enseñes.
  - Tu nombre, tu contacto y tu país quedan a la vista de cualquiera. Respondes tú de lo que contesta, no el proyecto.
  - Más en docs/contestar.md`

// correrContesta pone otro ordenador a contestar a personas, mejor si tiene tarjeta gráfica. Lo puede hacer cualquiera. No hace falta abrir
// puertos ni una dirección fija: es él quien pregunta a las puertas si hay algo para él. Quien lo lleva puede leer las preguntas, y por eso
// dice con su firma quién responde de él.
func correrContesta(ctx context.Context, args []string) error {
	op := opciones("contesta")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos, con las claves de este ordenador")
	modelo := op.String("manifiesto", "", "fichero con el manifiesto del modelo, si no lo dan las puertas")
	crear := op.Bool("clave", false, "solo crea las claves, si no están, y escribe la parte pública")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas), además de las que encuentre solo")
	cart := op.String("cartera", "", "carpeta de la cartera donde cobrar lo que gasten las personas en tus respuestas; vacío = la de la carpeta de datos, si hay")
	var o opcionesResponde
	op.StringVar(&o.responsable, "responsable", "", "quién responde de lo que contesta este ordenador: tu nombre o el de tu entidad")
	op.StringVar(&o.contacto, "contacto", "", "cómo escribirte: un correo o una página")
	op.StringVar(&o.pais, "pais", "", "país donde está el ordenador, dos letras")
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
	if *crear {
		b, err := json.Marshal(map[string]string{"nodo": yo.Nodo, "clave_x": yo.ClaveX})
		fmt.Println(string(b))
		return err
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(red.Contestadores, func(c perfil.Contestador) bool { return strings.EqualFold(c.Nodo, yo.Nodo) })
	r, err := o.quien(i >= 0)
	if err != nil {
		return err
	}
	otras := porComas(*puerta)
	for i, u := range otras {
		if otras[i], err = enlace.LimpiarPuerta(u, red.Perfil.Nombre == "local"); err != nil {
			return malUso("--puerta: %v", err)
		}
	}
	nivel := slog.LevelInfo
	if *detalle {
		nivel = slog.LevelDebug
	}
	reg := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: nivel}))
	g := guiaDe(red, dir, reg)
	g.Apuntar(otras)
	mano, err := enlace.LeerPuertas(dir)
	if err != nil {
		return err
	}
	c := nodo.Config{Red: red, Datos: filepath.Join(dir, "contesta"), Clave: k.Nodo, ClaveX: k.X, SoloContesta: true, Responde: r, OtrasPuertas: append(otras, mano...), Registro: reg}
	if c.Cuenta, c.FirmaCuenta, err = cobraEn(*cart, dir, k); err != nil {
		return err
	}
	if i >= 0 {
		r.Responsable = red.Contestadores[i].Responsable
	}
	fmt.Printf("%s\n\nContesta: %s, en nombre de %s\nCobra en: %s\n%s\n", avisoContesta, yo.Nodo, r.Responsable, c.Cuenta, red.Perfil.Aviso)
	avisaListo("Contesta en nombre de " + r.Responsable + ".")
	for espera := 5 * time.Second; g.Mirar(ctx) != nil; espera = min(2*espera, 5*time.Minute) { // al encender el ordenador puede no haber red
		reg.Warn("todavía no llego a ninguna puerta de la red; lo vuelvo a intentar", "en", espera.String())
		if !dormir(ctx, espera) {
			return nil
		}
	}
	if strings.EqualFold(c.Cuenta, yo.Nodo) {
		fmt.Println(conMiOrden("Esa cuenta solo está en este ordenador. Para cobrar en una cartera que puedas recuperar con 12 palabras: red cartera crear, y vuelve a empezar."))
	}
	amplia := conMasPuertas(ctx, red, g) // los ficheros de la IA los da cualquier puerta
	ia := nuevaIADeTodos(amplia, dir, *modelo, func(string) [][]byte { return nil }, reg)
	defer ia.Cerrar()
	c.Vigencias = seguirModelos(ctx, amplia, dir, reg)
	go adelantar(ctx, c.Vigencias, amplia, dir, 0, ia, reg)
	contestarSiempre(ctx, c, ia, reg)
	return nil
}

// cobraEn dice en qué cuenta se cobra lo que gastan las personas en las respuestas de este ordenador (con la moneda abierta, el 70 %). Lo
// mejor es una cartera: sus 12 palabras la recuperan si se rompe el disco. Sin ella vale la clave de este ordenador, que está solo aquí. La
// cuenta se dice también en el anuncio: con la misma en varios ordenadores, se ve que son de la misma persona.
func cobraEn(carpeta, datos string, k *claves.Claves) (cuenta, firma string, err error) {
	nodo := crypto.PubkeyToAddress(k.Nodo.PublicKey)
	dir := carpeta
	if dir == "" {
		dir = datos
	}
	w, err := cartera.Abrir(filepath.Join(dir, cartera.Fichero), os.Getenv("RED_CONTRASENA"))
	switch {
	case err == nil:
		firma, err = cartera.FirmarCuenta(w.ClaveCuenta(), nodo)
		return sobre.Dir(w.Cuenta()), firma, err
	case carpeta == "" && errors.Is(err, cartera.ErrNoHay):
		firma, err = cartera.FirmarCuenta(k.Nodo, nodo)
		return sobre.Dir(nodo), firma, err
	}
	return "", "", fmt.Errorf("no puedo abrir la cartera de %s: %w", dir, err)
}

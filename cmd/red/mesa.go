package main

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/claves"
	"colmena/interno/contestadores"
	"colmena/interno/ensenar"
	"colmena/interno/mesas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["mesa"] = orden{"pone una mesa: guarda y comprueba una carrera en la que se enseña a la IA. No hace falta tarjeta", correrMesa}
}

const avisoMesa = `Vas a poner una mesa:
  - Guarda y comprueba todo lo que se hace en una carrera, para que nadie dependa de una sola máquina. No necesita tarjeta gráfica.
  - Tiene que estar siempre encendida y se tiene que poder entrar en ella desde internet, por la dirección que digas.
  - Esa dirección y la de tu cartera quedan a la vista de cualquiera. Mejor la de un servidor que la de tu casa.
  - Gasta disco y red: cada aporte ocupa unos 20 MB. No da monedas por sí sola.`

// firmanteClave firma con una clave suelta: la de un puesto.
type firmanteClave struct{ k *ecdsa.PrivateKey }

func (f firmanteClave) Cuenta() string                       { return sobre.Dir(crypto.PubkeyToAddress(f.k.PublicKey)) }
func (f firmanteClave) FirmarTexto(t string) (string, error) { return sobre.FirmarTexto(f.k, t) }

func correrMesa(ctx context.Context, args []string) error {
	var crear []string
	if i := slices.Index(args, "--"); i >= 0 { // lo de detrás es para «mesa crear»
		args, crear = args[:i], args[i+1:]
	}
	op := opciones("mesa")
	datos := op.String("datos", "", "carpeta de datos; en ella está tu cartera, y ahí se guardan los registros")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	dir := op.String("url", "", "cómo se llega a esta mesa desde internet: http://IP:PUERTO")
	puerto := op.Int("puerto", 0, "en qué puerto escucha aquí; 0 = el de --url")
	de := op.String("de", "", "de qué mesa copiar, o varias separadas por comas. Sin esto, las busca sola")
	puesto := op.Int("puesto", 0, "firma con la llave de este puesto, del 1 al 9, en vez de con tu cartera")
	carpetaClaves := op.String("claves", "", "con --puesto: la carpeta del servidor donde está claves.json")
	abrir := op.Bool("abrir", false, "abre una carrera nueva en vez de seguir otra. Todo lo demás lo pone el programa: el modelo de la red, lo que ya ha aprendido, ejercicios nuevos y los ajustes con los que se paga. Para cambiar algo, escríbelo detrás de «--»: red mesa --abrir --url … -- --minutos 60")
	cual := op.String("aspirante", "", "la mesa es de una aspirante: su nombre, sus ocho primeras letras o su fichero. Con --abrir abre su carrera de cada semana, hasta que la cierres: la puede abrir cualquiera, y empieza con tres equipos. Sin --abrir copia la que haya y, si quien la abría se va, abre ella la siguiente. Sin esto, es de la IA de la red")
	sinPremio := op.Bool("sin-premio", false, "con --abrir: ábrela aunque, con los ajustes que has cambiado, la red no pague por enseñar en ella")
	si := op.Bool("si", false, "acepta el aviso sin preguntar")
	prueba := op.String("prueba", "", "solo para pruebas: fichero JSON con otro Python")
	if err := leer(op, args); err != nil {
		return err
	}
	u, err := url.Parse(strings.TrimRight(*dir, "/"))
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *dir == "":
		return malUso("falta --url: cómo se llega a esta mesa desde internet. Es la dirección pública de este ordenador, con un puerto que tu router y tu cortafuegos dejen pasar. Por ejemplo: red mesa --url http://203.0.113.7:9500")
	case err != nil || !mesas.Direccion(u.String(), true):
		return malUso("esa --url no vale: tiene que ser como http://1.2.3.4:8080")
	case len(crear) > 0 && !*abrir:
		return malUso("lo que va detrás de «--» son opciones para una carrera nueva: hace falta también --abrir")
	case *sinPremio && (!*abrir || *puesto > 0):
		return malUso("--sin-premio va con --abrir, y sin --puesto: un puesto no abre carreras que la red no paga")
	case *puesto < 0 || *puesto > tipos.NumPuestos || (*puesto > 0) != (*carpetaClaves != ""):
		return malUso("«--puesto», del 1 al %d, y «--claves CARPETA» van juntos", tipos.NumPuestos)
	}
	if *puerto == 0 {
		if *puerto, _ = strconv.Atoi(u.Port()); *puerto == 0 {
			return malUso("di en qué puerto escucha con --puerto")
		}
	}
	carpeta, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	red, cruda, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	fijas := separadas(*de)
	if red == nil && len(fijas) == 0 && !*abrir {
		return fmt.Errorf("%w, o di de qué mesa copiar con --de http://IP:PUERTO", errSinRed)
	}
	if !*si {
		fmt.Println(avisoMesa)
		if !preguntaSi("¿La ponemos? Escribe «si» y pulsa Intro: ") {
			return errors.New("no se ha puesto. Para aceptar el aviso sin que pregunte: --si")
		}
	}
	c := ensenar.ConfigMesa{Datos: carpeta, URL: u.String(), Puerto: *puerto, Crear: crear}
	if *prueba != "" {
		if c.Prueba, err = leerPrueba(*prueba, false); err != nil {
			return err
		}
	}
	if *puesto > 0 {
		k, err := claves.Leer(*carpetaClaves)
		if err != nil {
			return err
		}
		llave := k.Puestos[*puesto-1]
		if llave == nil {
			return fmt.Errorf("en %s no está la llave del puesto %d", *carpetaClaves, *puesto)
		}
		c.Firmante = firmanteClave{llave}
	} else {
		k, err := carteraDeTerminal(carpeta)
		if err != nil {
			return err
		}
		c.Firmante = firmanteCartera{k}
	}
	registro, cerrar := abrirSoloRegistro(carpeta)
	defer cerrar()
	c.Registro = registro
	c.Dice = func(s string) {
		if s != "" {
			fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), s)
			avisaListo(s)
		}
	}
	var guia *contestadores.Guia
	ia := &iaDe{red: red}
	if red == nil {
		if *cual != "" {
			if ia.fija, err = laQueDice(ctx, nil, nil, *cual); err != nil {
				return err
			}
		}
		if c.Buscador, _, err = buscadorDe(nil, nil, fijas, nil, ia); err != nil {
			return err
		}
	} else {
		reg := slog.New(slog.NewTextHandler(registro.Writer(), nil))
		guia = guiaDe(*red, carpeta, reg)
		go aprenderPuertas(ctx, guia)
		ia.traer = vigencias.DePuertas(enlace.NuevoHTTP(red.Perfil.Nombre == "local"), func() []string { return algunas(guia) })
		if *cual != "" {
			if ia.fija, err = laQueDice(ctx, red, guia, *cual); err != nil {
				return err
			}
		}
		ia.vig = nuevoSeguidorCon(conMasPuertas(ctx, *red, guia), carpeta, reg, ia.traer)
		if err := saberQueIA(ctx, ia.vig); err != nil && *abrir {
			return err
		}
		go ia.vig.Correr(ctx)
		if ia.fija != nil {
			c.Dice(fmt.Sprintf("Mesa de «%s» (%.12s).", limpio(ia.fija.Nombre), ia.fija.ID()))
		}
		if c.Buscador, _, err = buscadorDe(red, cruda, fijas, guia, ia); err != nil {
			return err
		}
		defer conservarMientras(ctx, carpeta, red, func(int) {})() // de ahí sale quién ha cobrado ya por enseñar
		c.Buscador.Conocidos = conocidosDe(carpeta, *red, func() []string { return algunas(guia) })
		h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
		c.Anunciar = func(ctx context.Context, carrera string) error {
			s, err := mesas.Firmar(*red, carrera, c.URL, time.Now(), c.Firmante.FirmarTexto)
			if err != nil {
				return err
			}
			if _, err = mesas.Anunciar(ctx, h, algunas(guia), s); err == nil || ctx.Err() != nil {
				return err
			}
			// No contesta ninguna de las que conozco: puede que ya no quede ninguna de las primeras. Otras se anuncian en el contrato Registro.
			if guia.Mirar(ctx) == nil {
				_, err = mesas.Anunciar(ctx, h, algunas(guia), s)
			}
			return err
		}
	}
	if c.CadaSemana = red != nil && ia.fija != nil; c.CadaSemana || *abrir {
		sabe := func() []string { return algunas(guia) }
		c.SoloSigue, c.YaEsLaDeLaRed = !*abrir, func() bool { return !ia.aspira() }
		switch {
		case ia.fija != nil:
			c.Serie, err = serieDeAspirante(red, *ia.fija, sabe)
		case red == nil:
			c.Serie, err = serieSinRed()
		default: // con las puertas que están vivas por delante, y no solo las de red.json, que pueden haberse apagado todas
			c.Serie, err = serieDe(ctx, conMasPuertas(ctx, *red, guia), ia.vig, ia.traer, sabe)
		}
		if err != nil {
			return err
		}
		c.Serie.Exige = !*sinPremio
		if c.Buscador.Paga != nil && !c.CadaSemana {
			c.Serie.Sigue = ensenar.UltimaAcabada(carpeta, c.Buscador.Paga)
		}
	}
	c.Buscador.Todas = true
	if c.Prueba != nil {
		c.Buscador.Local = true
	}
	fmt.Printf("La mesa firma con la cuenta %s. Lo que guarda está en %s.\n", c.Firmante.Cuenta(), ensenar.CarpetaMesas(carpeta))
	fmt.Println("Para cerrarla, Ctrl+C.")
	avisaListo("Empieza.")
	err = ensenar.LlevarMesa(ctx, c)
	var a *ensenar.Averia
	if errors.As(err, &a) {
		fmt.Fprintln(os.Stderr, a.Error())
		return errors.New(a.Texto)
	}
	return err
}

// saberQueIA mira qué IA usa ahora la red antes de abrir una carrera. Si no se consigue saber no se abre: una que parte de otra no la paga nadie (visto el 31-12-2026, con tres puertas muertas de
// cinco: en los 30 segundos de antes no daba tiempo a traer los ficheros, y se abría con la de antes).
func saberQueIA(ctx context.Context, vig *vigencias.Seguidor) error {
	c, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	err := vig.Refrescar(c)
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("no abro la carrera: no consigo saber qué IA usa ahora la red, y si partiera de otra nadie cobraría por enseñar en ella. Prueba dentro de un rato. Detalle: %w", err)
}

package main

// La moneda nace cerrada: se gana y se usa en la IA, pero no pasa de una persona a otra. Estas órdenes dicen desde cuándo se
// podrá enviar y dejan a la empresa adelantar esa fecha.

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["moneda"] = orden{"desde cuándo se puede enviar la moneda a otras personas", correrMoneda}
}

const ayudaMoneda = `Uso: red moneda ORDEN [opciones]

  ver     dice si la moneda se puede enviar ya de una persona a otra y, si no, desde cuándo
  abrir   solo para la empresa: adelanta esa fecha a dentro de 7 días. No se puede deshacer

Cada una tiene su ayuda: red moneda abrir --help
`

const fraseAbrir = "abrir la moneda para siempre"

func correrMoneda(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(conMiOrden(ayudaMoneda))
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer")
		}
		return nil
	}
	switch args[0] {
	case "ver":
		return monedaVer(ctx, args[1:])
	case "abrir":
		return monedaAbrir(ctx, args[1:])
	}
	return malUso("no conozco «moneda %s»: puede ser ver o abrir", args[0])
}

// sieteDias dice cuánto dura el aviso en el reloj de esa red.
func sieteDias(p perfil.Perfil) string {
	if p.Dia == 86400 {
		return "7 días"
	}
	return fmt.Sprintf("7 días del contrato (aquí, %s)", time.Duration(7*p.Dia)*time.Second)
}

// cuandoSeEnvia explica si se puede enviar entre personas y, si no, desde cuándo.
func cuandoSeEnvia(red perfil.Red, m cadena.Moneda) string {
	switch {
	case m.Fin != 0:
		return "Es una moneda de ensayo: nunca se podrá enviar a otra persona."
	case m.Abierta && m.Apertura == 0:
		return "Se puede enviar a otras personas desde que nació."
	case m.Abierta:
		return fmt.Sprintf("Se puede enviar a otras personas desde el %s.", fechaCorta(m.Apertura))
	case m.Apertura < red.Contratos.AperturaMaxima:
		return fmt.Sprintf("Se podrá enviar a otras personas desde el %s: la empresa ya lo ha anunciado y nadie puede retrasarlo.", fechaCorta(m.Apertura))
	}
	return fmt.Sprintf("Se podrá enviar a otras personas desde el %s como muy tarde. La empresa puede adelantarlo avisando %s antes; nadie puede retrasarlo.",
		fechaCorta(m.Apertura), sieteDias(red.Perfil))
}

// abrirCadena conecta con la red y su moneda. Con k nil, solo para leer.
func abrirCadena(ctx context.Context, ruta string, k *ecdsa.PrivateKey) (perfil.Red, *cadena.Cliente, cadena.Moneda, error) {
	red, err := abrirRed(ruta)
	if err != nil {
		return red, nil, cadena.Moneda{}, err
	}
	x, err := cadena.Abrir(ctx, red, k)
	if err != nil {
		return red, nil, cadena.Moneda{}, err
	}
	c, ok := x.(*cadena.Cliente)
	if !ok {
		return red, nil, cadena.Moneda{}, errors.New("conexión a la cadena desconocida")
	}
	m, err := c.Moneda(ctx)
	return red, c, m, err
}

func monedaVer(ctx context.Context, args []string) error {
	fs := opciones("moneda ver")
	ruta := fs.String("red", "", "otra red.json")
	if err := leer(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return malUso("sobra «%s»", fs.Arg(0))
	}
	red, _, m, err := abrirCadena(ctx, *ruta, nil)
	if err != nil {
		return err
	}
	estado := "cerrada: se puede ganar, guardar y usar en la IA, pero no enviar a otra persona"
	if m.Abierta {
		estado = "abierta"
	}
	fmt.Printf("%s (%s) está %s.\n%s\n", m.Nombre, m.Simbolo, estado, cuandoSeEnvia(red, m))
	return nil
}

func monedaAbrir(ctx context.Context, args []string) error {
	fs := opciones("moneda abrir")
	ruta := fs.String("red", "", "otra red.json")
	clave := fs.String("clave-fichero", "", "fichero con la clave de la cuenta de la empresa; sin él no se envía nada y se enseña lo que hay que enviar desde otra cartera")
	confirmo := fs.String("confirmo", "", "la frase de confirmación, para no tener que teclearla después")
	if err := leer(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return malUso("sobra «%s»", fs.Arg(0))
	}
	var k *ecdsa.PrivateKey
	if *clave != "" {
		var err error
		if k, err = leerClave(*clave, true); err != nil {
			return err
		}
	}
	red, c, m, err := abrirCadena(ctx, *ruta, k)
	if err != nil {
		return err
	}
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return err
	}
	desde := ahora + 7*red.Perfil.Dia
	switch {
	case m.Fin != 0:
		return errors.New("es una moneda de ensayo: no se abre nunca")
	case m.Abierta:
		fmt.Println("No hay nada que abrir. " + cuandoSeEnvia(red, m))
		return nil
	case desde >= m.Apertura:
		return fmt.Errorf("%w.\n%s", cadena.ErrNoSePuedeAbrir, cuandoSeEnvia(red, m))
	case k != nil && crypto.PubkeyToAddress(k.PublicKey) != c.Empresa():
		return fmt.Errorf("esa clave es de la cuenta %s, y la moneda solo la puede abrir la de la empresa: %s. Si esa es una cartera de varias firmas, repite la orden sin --clave-fichero: te dirá qué hay que enviar desde ella", crypto.PubkeyToAddress(k.PublicKey).Hex(), c.Empresa().Hex())
	}
	fmt.Printf(`Vas a adelantar la apertura de %s (%s).

  Ahora está cerrada: se gana, se guarda y se usa en la IA, pero nadie puede enviarla a otra persona.
  Si no haces nada, se abre sola el %s.
  Si sigues, se abre %s después de enviar la orden: el %s, más o menos.

Desde ese momento, y para siempre:
  - Cualquiera podrá enviarla a quien quiera, sin pedir permiso a nadie.
  - De lo que se gaste en la IA se destruirá el 30 %% y no todo, contando ya la semana que esté en marcha ese día.

No se puede anular, ni retrasar, ni volver a cerrar. La parte de la empresa no se adelanta: cada moneda suya sigue saliendo
365 días del contrato después de crearse. Que la moneda pase de una persona a otra tiene consecuencias legales: consúltalo
antes con un abogado.

`, m.Nombre, m.Simbolo, fechaCorta(m.Apertura), sieteDias(red.Perfil), fechaCorta(desde))
	if k == nil {
		decir(`No se ha enviado nada. Para hacerlo desde una cartera física o de varias firmas, envía desde la cuenta de la empresa,
%s, en la red %d:

  a:      %s
  valor:  0
  datos:  0x%x

Después, «red moneda ver» dirá la fecha exacta.
`, c.Empresa().Hex(), red.CadenaID, c.Direccion("Moneda").Hex(), cadena.DatosDeAbrir())
		return nil
	}
	if err := pedirFrase(fraseAbrir, *confirmo); err != nil {
		return err
	}
	tx, err := c.AdelantarApertura(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Hecho. Transacción: %s\n", tx)
	if m, err = c.Moneda(ctx); err != nil {
		return fmt.Errorf("la orden está enviada, pero no puedo volver a leer la fecha: %w", err)
	}
	fmt.Println(cuandoSeEnvia(red, m))
	return nil
}

// pedirFrase espera que una persona escriba la frase entera. Vale también si ya la ha dado como opción.
func pedirFrase(frase, dada string) error {
	if dada == "" {
		if !cartera.EsPantalla(os.Stdin) {
			return malUso("hace falta que alguien lo confirme: añade --confirmo \"%s\" si estás seguro", frase)
		}
		fmt.Printf("Para seguir, escribe exactamente «%s»: ", frase)
		s, err := cartera.LeerLinea(os.Stdin)
		if err != nil {
			return err
		}
		dada = s
	}
	if strings.TrimSpace(dada) != frase {
		return errors.New("la frase no es esa: no se ha hecho nada")
	}
	return nil
}

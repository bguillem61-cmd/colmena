package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/cliente"
	"colmena/interno/merkle"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

func init() {
	ordenes["cartera"] = orden{"tu cartera: crear, ver, exportar, cobrar, recargar o enviar", correrCartera}
}

const ayudaCartera = `Uso: red cartera ORDEN [opciones]

  crear      hace una cartera nueva (o --recuperar para volver a hacer una con sus 12 palabras)
  ver        enseña tus direcciones públicas y tu saldo
  exportar   enseña tus 12 palabras, para apuntarlas en papel
  cobrar     cobra lo que ya tienes ganado (los servidores de la red también lo hacen solos)
  recargar   CANTIDAD: pasa monedas al uso de la IA
  enviar     DIRECCIÓN CANTIDAD: envía monedas a otra persona, si la moneda ya está abierta (red moneda ver)
  codigo-copia  el código público con el que los servidores del proyecto cierran la copia de sus llaves

Cada una tiene su ayuda: red cartera crear --help
`

// opCartera son las opciones comunes a todas.
type opCartera struct {
	fs            *flag.FlagSet
	datos, red    *string
	paga          *string
	si, soloFirma *bool
}

func correrCartera(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(conMiOrden(ayudaCartera))
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer")
		}
		return nil
	}
	f, ok := map[string]func(context.Context, opCartera, []string) error{
		"crear": carteraCrear, "ver": carteraVer, "exportar": carteraExportar, "cobrar": carteraCobrar, "recargar": carteraRecargar, "enviar": carteraEnviar,
		"codigo-copia": carteraCodigoCopia,
	}[args[0]]
	if !ok {
		return malUso("no conozco «cartera %s»: puede ser crear, ver, exportar, cobrar, recargar, enviar o codigo-copia", args[0])
	}
	fs := opciones("cartera " + args[0])
	o := opCartera{fs: fs, datos: fs.String("datos", "", "carpeta de datos")}
	if args[0] != "crear" && args[0] != "exportar" && args[0] != "codigo-copia" {
		o.red = fs.String("red", "", "otra red.json")
	}
	if args[0] == "cobrar" || args[0] == "recargar" || args[0] == "enviar" {
		o.paga = fs.String("paga", "", "fichero con la clave de otra cartera que paga la comisión (normal: tu propia cuenta)")
	}
	if args[0] == "recargar" || args[0] == "enviar" {
		o.si = fs.Bool("si", false, "no preguntar antes de enviar")
		o.soloFirma = fs.Bool("solo-firmar", false, "no envía nada: escribe la orden firmada para que la entregue otro en menos de 15 minutos")
	}
	return f(ctx, o, args[1:])
}

// leerMezcladas admite las opciones delante o detrás de los demás datos.
func leerMezcladas(fs *flag.FlagSet, args []string) ([]string, error) {
	var sueltas []string
	for {
		if err := leer(fs, args); err != nil {
			return nil, err
		}
		if args = fs.Args(); len(args) == 0 {
			return sueltas, nil
		}
		sueltas = append(sueltas, args[0])
		args = args[1:]
	}
}

func (o opCartera) leer(args []string, n int, que string) ([]string, error) {
	s, err := leerMezcladas(o.fs, args)
	if err != nil {
		return nil, err
	}
	if len(s) != n {
		if n == 0 {
			return nil, malUso("sobra «%s»", s[0])
		}
		return nil, malUso("hace falta %s", que)
	}
	return s, nil
}

func (o opCartera) ruta() (string, error) {
	d, err := carpetaDatos(*o.datos)
	return filepath.Join(d, cartera.Fichero), err
}

// abrir abre la cartera; si tiene contraseña, la pide o la toma de RED_CONTRASENA.
func (o opCartera) abrir() (*cartera.Cartera, error) {
	ruta, err := o.ruta()
	if err != nil {
		return nil, err
	}
	c, err := cartera.Abrir(ruta, os.Getenv("RED_CONTRASENA"))
	if !errors.Is(err, cartera.ErrFaltaContrasena) {
		return c, err
	}
	s, err := cartera.LeerOculto("Contraseña de la cartera: ")
	if errors.Is(err, cartera.ErrSinPantalla) {
		return nil, fmt.Errorf("%w: ponla en la variable RED_CONTRASENA", cartera.ErrFaltaContrasena)
	}
	if err != nil {
		return nil, err
	}
	return cartera.Abrir(ruta, s)
}

func carteraCrear(_ context.Context, o opCartera, args []string) error {
	sin := o.fs.Bool("sin-contrasena", false, "guarda la cartera sin contraseña: la podrá usar quien use tu ordenador")
	rec := o.fs.Bool("recuperar", false, "vuelve a hacer una cartera a partir de sus 12 palabras, que se escriben después")
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	ruta, err := o.ruta()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(ruta); err == nil && !*rec {
		return fmt.Errorf("%w. Para volver a la de tus 12 palabras, añade --recuperar", cartera.ErrYaExiste)
	}
	pw := os.Getenv("RED_CONTRASENA")
	if *sin {
		pw = ""
	} else if pw == "" {
		if pw, err = pedirContrasena(); err != nil {
			return err
		}
	}
	var c *cartera.Cartera
	var apartada string
	if *rec {
		var p string
		if cartera.EsPantalla(os.Stdin) {
			p, err = cartera.LeerOculto("Escribe tus 12 palabras en orden, separadas por espacios (no se verán): ")
		} else {
			p, err = cartera.LeerLinea(os.Stdin)
		}
		if err != nil {
			return fmt.Errorf("no he podido leer las palabras: %w", err)
		}
		c, apartada, err = cartera.Recuperar(ruta, p, pw)
	} else {
		c, err = cartera.Crear(ruta, pw)
	}
	if err != nil {
		return err
	}
	fmt.Printf("Cartera guardada en %s\n", ruta)
	fmt.Printf("  tu cuenta, donde se cobra: %s\n  este ordenador:            %s\n", c.Cuenta().Hex(), c.Nodo().Hex())
	if apartada != "" {
		fmt.Printf("La cartera que había aquí no se ha borrado: está en %s\n", apartada)
	}
	if *rec {
		fmt.Println("Si el programa está abierto, ciérralo del todo y ábrelo otra vez para que use esta cartera.\nTus monedas se ven ahí cuando pulses «Empezar» y aceptes el aviso.")
	} else {
		fmt.Printf("Apunta en papel tus 12 palabras: son la única forma de recuperarla si este ordenador se rompe.\nPara verlas: %s\n", ordenPara(filepath.Dir(ruta), "cartera", "exportar"))
	}
	return nil
}

func pedirContrasena() (string, error) {
	a, err := cartera.LeerOculto("Contraseña nueva, de 8 letras o más (vacía = sin contraseña, que es como la necesita el programa de ventana): ")
	if errors.Is(err, cartera.ErrSinPantalla) {
		return "", malUso("no hay nadie a quien pedir la contraseña: usa --sin-contrasena o la variable RED_CONTRASENA")
	}
	if err != nil || a == "" {
		return "", err
	}
	b, err := cartera.LeerOculto("Escríbela otra vez: ")
	if err != nil {
		return "", err
	}
	if a != b {
		return "", errors.New("las dos contraseñas no son iguales; no se ha creado nada")
	}
	return a, nil
}

type vistaCartera struct {
	Cuenta     string `json:"cuenta"`
	Nodo       string `json:"nodo"`
	Contrasena bool   `json:"con_contrasena"`
	Fichero    string `json:"fichero"`
	Moneda     string `json:"moneda,omitempty"`
	Aviso      string `json:"aviso,omitempty"`
	Saldo      string `json:"saldo,omitempty"`     // unidades mínimas (18 decimales)
	Recargado  string `json:"recargado,omitempty"` // total pasado al uso de la IA
	Credito    string `json:"credito,omitempty"`   // lo que queda por gastar, según los puestos
	Fin        int64  `json:"fin,omitempty"`
	Abierta    *bool  `json:"abierta,omitempty"`  // si ya se puede enviar a otras personas; sin leer la cadena no se dice
	Apertura   int64  `json:"apertura,omitempty"` // desde cuándo, según el contrato
	cuando     string // lo mismo, explicado
}

func carteraVer(ctx context.Context, o opCartera, args []string) error {
	enJSON := o.fs.Bool("json", false, "escribe el resultado para que lo lea otro programa")
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	ruta, err := o.ruta()
	if err != nil {
		return err
	}
	f, err := cartera.Ver(ruta) // no hace falta la contraseña para ver lo público
	if err != nil {
		return err
	}
	v := vistaCartera{Cuenta: sobre.Dir(f.Cuenta), Nodo: sobre.Dir(f.Nodo), Contrasena: f.ConContrasena, Fichero: ruta}
	var fallo error
	red, err := abrirRed(*o.red)
	switch {
	case errors.Is(err, errSinRed): // sin red solo hay direcciones
	case err != nil:
		return err
	default:
		fallo = v.leerCadena(ctx, red, filepath.Dir(ruta), f.Cuenta)
	}
	if *enJSON {
		b, err := json.MarshalIndent(v, "", " ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return fallo
	}
	fmt.Printf("Tu cuenta, donde se cobra: %s\nEste ordenador:            %s\n", f.Cuenta.Hex(), f.Nodo.Hex())
	if v.Contrasena {
		fmt.Println("Tiene contraseña.")
	} else {
		fmt.Println("No tiene contraseña: la puede usar quien use tu ordenador.")
	}
	if v.Saldo != "" {
		s, _ := new(big.Int).SetString(v.Saldo, 10)
		r, _ := new(big.Int).SetString(v.Recargado, 10)
		fmt.Printf("Saldo: %s %s\nPasado al uso de la IA hasta ahora: %s %s\n", cadena.Unidades(s, 4), v.Moneda, cadena.Unidades(r, 4), v.Moneda)
		if n, ok := new(big.Int).SetString(v.Credito, 10); ok {
			fmt.Printf("Crédito que te queda para preguntas: %s %s\n", cadena.Unidades(n, 4), v.Moneda)
		}
		if !*v.Abierta {
			fmt.Println(v.cuando)
		}
		fmt.Println(v.Aviso)
	}
	return fallo
}

func (v *vistaCartera) leerCadena(ctx context.Context, red perfil.Red, datos string, cuenta common.Address) error {
	c, err := cadena.Abrir(ctx, red, nil)
	if err != nil {
		return fmt.Errorf("no puedo leer tu saldo: %w", err)
	}
	m, err1 := c.Moneda(ctx)
	s, err2 := c.Saldo(ctx, cuenta)
	r, err3 := c.Cargado(ctx, cuenta)
	if err := errors.Join(err1, err2, err3); err != nil {
		return fmt.Errorf("no puedo leer tu saldo: %w", err)
	}
	v.Moneda, v.Saldo, v.Recargado, v.Fin, v.Aviso = m.Simbolo, s.String(), r.String(), m.Fin, red.Perfil.Aviso
	v.Abierta, v.Apertura, v.cuando = &m.Abierta, m.Apertura, cuandoSeEnvia(red, m)
	if r.Sign() > 0 { // si las puertas no contestan, simplemente no se dice
		corto, fin := context.WithTimeout(ctx, 15*time.Second)
		defer fin()
		_ = conPuertas(corto, red, datos, func(string) {}, func(us []string, _ bool) error {
			n, err := cliente.CreditoDe(corto, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), us, sobre.Dir(cuenta))
			if err == nil {
				v.Credito = n.String()
			}
			return err
		})
	}
	return nil
}

func carteraExportar(_ context.Context, o opCartera, args []string) error {
	si := o.fs.Bool("si", false, "enseña las palabras sin preguntar")
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	c, err := o.abrir()
	if err != nil {
		return err
	}
	if !*si {
		fmt.Println("Quien vea estas 12 palabras puede llevarse todo lo que haya en tu cartera. Mira que no haya nadie\ndelante ni ninguna cámara, y no las guardes en el ordenador ni en el móvil: apúntalas en papel.")
		if err := preguntarSi("¿Enseñarlas ahora?"); err != nil {
			return err
		}
	}
	p, err := c.Palabras()
	if err != nil {
		return err
	}
	for i, x := range strings.Fields(p) {
		fmt.Printf("%2d. %s\n", i+1, x)
	}
	return nil
}

// --- Órdenes que envían ---

// conectarPara abre la red y la cadena con la cartera que paga la comisión.
func (o opCartera) conectarPara(ctx context.Context, propia *ecdsa.PrivateKey) (perfil.Red, *cadena.Cliente, error) {
	red, err := abrirRed(*o.red)
	if err != nil {
		return red, nil, err
	}
	k := propia
	if *o.paga != "" {
		if k, err = leerClave(*o.paga, false); err != nil {
			return red, nil, err
		}
	}
	c, err := cadena.Abrir(ctx, red, k)
	if err != nil {
		return red, nil, err
	}
	x, ok := c.(*cadena.Cliente)
	if !ok {
		return red, nil, errors.New("conexión a la cadena desconocida")
	}
	return red, x, nil
}

func contarTx(tx, hecho string) {
	if tx == "" {
		fmt.Println("Ya estaba hecho: no ha hecho falta enviar nada.")
		return
	}
	fmt.Printf("%s Transacción: %s\n", hecho, tx)
}

func carteraCobrar(ctx context.Context, o opCartera, args []string) error {
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	w, err := o.abrir()
	if err != nil {
		return err
	}
	red, c, err := o.conectarPara(ctx, w.ClaveCuenta())
	if err != nil {
		return err
	}
	datos, err := carpetaDatos(*o.datos)
	if err != nil {
		return err
	}
	var l []cadena.Cobro
	deCualquiera := false
	if err := conPuertas(ctx, red, datos, avisa, func(us []string, anunciadas bool) (err error) {
		deCualquiera = anunciadas
		l, err = cobrosDe(ctx, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), us, w.Cuenta())
		return err
	}); err != nil {
		return err
	}
	proxima, err := c.ProximaEpoca(ctx)
	if err != nil {
		return err
	}
	// De cada época puede haber varias respuestas: vale la que coincide con lo publicado en la cadena.
	raices := map[uint32][32]byte{}
	buenos := map[uint32]cadena.Cobro{}
	malos := map[uint32]bool{}
	for _, x := range l {
		e := x.Pago.Epoca
		if e >= proxima {
			continue // todavía no se ha pagado. Sin mirarlo, una puerta podría hacer leer de la cadena miles de épocas que no existen
		}
		if _, ya := raices[e]; !ya {
			if raices[e], err = c.Raiz(ctx, e); err != nil {
				return err
			}
		}
		if _, ya := buenos[e]; ya || raices[e] == ([32]byte{}) {
			continue // ya la tenemos, o todavía no se ha finalizado
		}
		if merkle.Comprobar(raices[e], x.Pago, x.Prueba) {
			buenos[e] = x
			delete(malos, e)
		} else {
			malos[e] = true
		}
	}
	var raro error
	if len(malos) > 0 && !(deCualquiera && len(buenos) > 0) { // en el Registro se apunta cualquiera: si otra ha dado las buenas, da igual lo que diga
		raro = fmt.Errorf("los servidores han dado datos de %d épocas que no coinciden con lo publicado en la cadena; esas no se cobran", len(malos))
	}
	var faltan []cadena.Cobro
	total := new(big.Int)
	for e, x := range buenos {
		ya, err := c.Cobrada(ctx, e, x.Pago.Cuenta)
		if err != nil {
			return err
		}
		if !ya {
			faltan = append(faltan, x)
			total.Add(total, x.Pago.Nuevas).Add(total, x.Pago.Uso)
		}
	}
	if len(faltan) == 0 {
		if raro == nil {
			fmt.Println("No tienes nada pendiente de cobrar.")
		}
		return raro
	}
	sort.Slice(faltan, func(i, j int) bool { return faltan[i].Pago.Epoca < faltan[j].Pago.Epoca })
	fmt.Printf("Tienes %s por cobrar de %d épocas.\n", cadena.Unidades(total, 4), len(faltan))
	tx, err := c.Cobrar(ctx, faltan)
	var sin *cadena.ErrSinComision
	if errors.As(err, &sin) {
		return fmt.Errorf("%w\nNo hace falta que hagas nada: los servidores de la red cobran por ti y pagan ellos la comisión. Solo lo ganado con muy poco trabajo se queda apuntado hasta que lo cobres tú", err)
	}
	if err == nil || tx != "" {
		contarTx(tx, "Cobrado.")
	}
	return errors.Join(err, raro)
}

func avisa(s string) { fmt.Fprintln(os.Stderr, s) }

// conPuertas hace algo con las puertas que ya se conocen y, si ninguna sirve, lo repite con las del contrato Registro: puede que ya no quede ninguna de las que trae el programa.
// Con estas, anunciadas es true: las apunta cualquiera. Si lo que se pide no vale, con otra puerta pasaría lo mismo, y no se busca. di cuenta que se están buscando.
func conPuertas(ctx context.Context, red perfil.Red, datos string, di func(string), hacer func(us []string, anunciadas bool) error) error {
	ya, err := conocidas(red, datos, nil), errors.New("no conozco ninguna puerta de la red")
	if len(ya) > 0 {
		err = hacer(ya, false)
	}
	var f *enlace.Fallo
	if err == nil || ctx.Err() != nil || errors.As(err, &f) && f.Estado < 500 && f.Estado != http.StatusTooManyRequests && f.Estado != http.StatusNotFound {
		return err
	}
	di("No me sirve ninguna de las puertas que conozco. Busco otras en el contrato Registro.")
	sil, mal := vivas.Nuevo(vivas.Config{Red: red, Cadena: vivas.AbrirPerezosa(red), HTTP: enlace.NuevoHTTP(red.Perfil.Nombre == "local"), SoloHistoria: true, Mudas: ficheroMudas(datos)})
	if mal != nil {
		return errors.Join(err, mal)
	}
	c, fin := context.WithTimeout(ctx, 30*time.Second)
	defer fin()
	mas, mal := sil.PuertasAnunciadas(c)
	mas = slices.DeleteFunc(mas, func(u string) bool { return slices.Contains(ya, u) })
	if mal != nil || len(mas) == 0 {
		return errors.Join(err, mal, errors.New("en el contrato Registro tampoco hay ahora ninguna que conteste"))
	}
	return hacer(mas, true)
}

// cobrosDe pide a todas las puertas los pagos de una cuenta. Después se comprueban con la cadena.
func cobrosDe(ctx context.Context, h *http.Client, puertas []string, cuenta common.Address) ([]cadena.Cobro, error) {
	var r []cadena.Cobro
	var fallos []error
	for _, p := range puertas {
		l, err := cobrosDeUna(ctx, h, strings.TrimRight(p, "/")+"/v1/cuentas/"+sobre.Dir(cuenta), cuenta)
		if err != nil {
			fallos = append(fallos, err)
			continue
		}
		r = append(r, l...)
	}
	if len(fallos) == len(puertas) {
		return nil, fmt.Errorf("ningún servidor contesta: %w", errors.Join(fallos...))
	}
	return r, nil
}

func cobrosDeUna(ctx context.Context, h *http.Client, u string, cuenta common.Address) ([]cadena.Cobro, error) {
	ctx, fin := context.WithTimeout(ctx, 25*time.Second)
	defer fin()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := h.Do(q)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s contesta %d", q.URL.Host, r.StatusCode)
	}
	var c struct {
		Pagos []struct {
			Epoca  uint32      `json:"epoca"`
			Nuevas json.Number `json:"nuevas"` // se admite con comillas y sin ellas
			Uso    json.Number `json:"uso"`
			Prueba []string    `json:"prueba"`
		} `json:"pagos"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("respuesta que no entiendo de %s: %w", q.URL.Host, err)
	}
	var l []cadena.Cobro
	for _, x := range c.Pagos {
		n, ok1 := new(big.Int).SetString(x.Nuevas.String(), 10)
		s, ok2 := new(big.Int).SetString(x.Uso.String(), 10)
		if !ok1 || !ok2 || n.Sign() < 0 || s.Sign() < 0 || n.BitLen() > 256 || s.BitLen() > 256 {
			return nil, fmt.Errorf("respuesta que no entiendo de %s", q.URL.Host)
		}
		y := cadena.Cobro{Pago: merkle.Pago{Epoca: x.Epoca, Cuenta: cuenta, Nuevas: n, Uso: s}}
		for _, p := range x.Prueba {
			b, err := hex.DecodeString(strings.TrimPrefix(p, "0x"))
			if err != nil || len(b) != 32 {
				return nil, fmt.Errorf("respuesta que no entiendo de %s", q.URL.Host)
			}
			y.Prueba = append(y.Prueba, [32]byte(b))
		}
		l = append(l, y)
	}
	return l, nil
}

func carteraRecargar(ctx context.Context, o opCartera, args []string) error {
	s, err := o.leer(args, 1, "la cantidad: red cartera recargar 10")
	if err != nil {
		return err
	}
	return o.enviar(ctx, "", s[0])
}

func carteraEnviar(ctx context.Context, o opCartera, args []string) error {
	s, err := o.leer(args, 2, "la dirección y la cantidad: red cartera enviar 0x… 10")
	if err != nil {
		return err
	}
	return o.enviar(ctx, s[0], s[1])
}

// enviar firma y entrega. destino vacío = recargar el uso de la IA.
func (o opCartera) enviar(ctx context.Context, destino, cantidad string) error {
	v, err := leerCantidad(cantidad)
	if err != nil {
		return malUso("%v", err)
	}
	var a common.Address
	if destino != "" {
		if a, err = direccionEscrita(destino); err != nil {
			return malUso("%v", err)
		}
	}
	w, err := o.abrir()
	if err != nil {
		return err
	}
	if a == w.Cuenta() {
		return errors.New("esa dirección es la tuya")
	}
	red, c, err := o.conectarPara(ctx, w.ClaveCuenta())
	if err != nil {
		return err
	}
	m, err := c.Moneda(ctx)
	if err != nil {
		return err
	}
	if destino == "" {
		a = c.Direccion("Caja")
	} else {
		switch { // antes de firmar: una firma hecha hoy podría valer cuando se abra
		case m.Fin != 0:
			return cadena.ErrEnsayoSinEnvios
		case !m.Abierta:
			return fmt.Errorf("%w.\n%s\nNo se ha firmado ni enviado nada", cadena.ErrCerrada, cuandoSeEnvia(red, m))
		}
		if a == c.Direccion("Caja") {
			return errors.New("esa dirección es la de la red: para pasar monedas al uso de la IA escribe «red cartera recargar CANTIDAD»")
		}
		for _, n := range []string{"Liquidador", "Moneda", "Boveda", "Fondo", "Registro"} {
			if a == c.Direccion(n) {
				return errors.New("esa dirección es un contrato de la red: lo que envíes ahí no se puede recuperar")
			}
		}
	}
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return err
	}
	if m.Fin != 0 && ahora >= m.Fin {
		return cadena.ErrEnsayoTerminado
	}
	saldo, err := c.Saldo(ctx, w.Cuenta())
	if err != nil {
		return err
	}
	if saldo.Cmp(v) < 0 {
		return fmt.Errorf("solo tienes %s %s", cadena.Unidades(saldo, 4), m.Simbolo)
	}
	que := fmt.Sprintf("Vas a pasar %s %s al uso de la IA. No se pueden recuperar: solo sirven para hacer preguntas.", cadena.Unidades(v, 18), m.Simbolo)
	if destino != "" {
		que = fmt.Sprintf("Vas a enviar %s %s a %s. No se puede deshacer.", cadena.Unidades(v, 18), m.Simbolo, a.Hex())
	}
	fmt.Fprintln(os.Stderr, que)
	if !*o.si {
		if err := preguntarSi("¿Seguir?"); err != nil {
			return err
		}
	}
	e, err := cartera.Autorizar(w.ClaveCuenta(), cartera.Moneda{CadenaID: red.CadenaID, Liquidador: c.Direccion("Liquidador"), Contrato: c.Direccion("Moneda"), Nombre: m.Nombre},
		a, v, ahora, cartera.MaxValidez)
	if err != nil {
		return err
	}
	if *o.soloFirma {
		b, err := json.MarshalIndent(e, "", " ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	tx, err := e.Entregar(ctx, c)
	var sin *cadena.ErrSinComision
	if destino == "" && *o.paga == "" && errors.As(err, &sin) {
		fmt.Fprintln(os.Stderr, "Tu cuenta no tiene con qué pagar la comisión: la entrega una puerta de la red, que la paga por ti.")
		datos, mal := carpetaDatos(*o.datos)
		if mal != nil {
			return mal
		}
		err = conPuertas(ctx, red, datos, avisa, func(us []string, _ bool) (err error) {
			tx, err = cliente.EntregarRecarga(ctx, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), us, e, recargaHecha(c, e))
			return err
		})
	}
	if err != nil {
		return err
	}
	contarTx(tx, "Hecho.")
	return nil
}

// recargaHecha mira en la cadena si una recarga está hecha. Insiste unos segundos: el punto de acceso de aquí puede ir por detrás del que ha usado la puerta.
func recargaHecha(c any, e cartera.Envio) func(context.Context) bool {
	x, sabe := c.(interface {
		Usada(context.Context, common.Address, [32]byte) (bool, error)
	})
	if !sabe {
		return nil
	}
	return func(ctx context.Context) bool {
		for i := 0; ; i++ {
			if si, err := x.Usada(ctx, e.De, e.Numero); err == nil && si {
				return true
			}
			if i == 15 || !dormir(ctx, time.Second) {
				return false
			}
		}
	}
}

var reCantidad = regexp.MustCompile(`^(\d{1,30})(?:([.,])(\d{1,18}))?$`)

// leerCantidad entiende «12», «12,5» o «12.5» y lo pasa a unidades mínimas (18 decimales). «1.000»
// no se admite: unos lo leen como mil y otros como uno.
func leerCantidad(s string) (*big.Int, error) {
	m := reCantidad.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil, fmt.Errorf("«%s» no es una cantidad: escribe por ejemplo 12 o 12,5", s)
	}
	if m[2] == "." && len(m[3]) == 3 && len(m[1]) <= 3 && strings.Trim(m[1], "0") != "" {
		return nil, fmt.Errorf("no sé si «%s» es %s%s o %s,%s: escríbelo de una de esas dos formas", s, m[1], m[3], m[1], m[3])
	}
	n, _ := new(big.Int).SetString(m[1]+m[3]+strings.Repeat("0", 18-len(m[3])), 10)
	if n.Sign() == 0 {
		return nil, errors.New("la cantidad debe ser mayor que cero")
	}
	return n, nil
}

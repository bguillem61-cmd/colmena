package main

// «red silla rescate»: la salida cuando unos pocos puestos bloquean los pagos o se quedan con la red. Si firman cuentas que suman
// más de la mitad de todo lo ganado trabajando, cambian los nueve puestos.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"slices"
	"strconv"
	"strings"

	"colmena/interno/acciones"
	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const ayudaRescate = `Uso: red silla rescate ORDEN [opciones]

Si tres puestos frenan todos los pagos, o siete se quedan con la red, la gente que ha trabajado puede cambiar los nueve. Hace falta
que firmen cuentas que sumen más de la mitad de todo lo ganado trabajando desde el principio. Es inmediato y nadie lo puede
vetar. Sirve desde el día 548 de la red, y solo suma quien ha cobrado bastantes semanas. Firmar no cuesta nada ni envía nada.

  redactar --puesto N=0xCUENTA …   propone quién ocupa cada puesto y escribe un texto corto para repartir
  firmar TEXTO                     cada persona, en su ordenador: explica la propuesta y escribe una línea con su firma
  ver TEXTO [FICHERO]              qué cambia, si todavía vale y cuánto suman las firmas de un fichero
  enviar TEXTO FICHERO             comprueba las firmas, una por línea, y si bastan las entrega. Lo puede hacer cualquiera
  vetar [FICHERO]                  para quien acaba de entrar: frena a mano las cuentas publicadas y todavía sin pagar. Sin fichero
                                   escribe una línea con tu veto; con las de tres puestos en un fichero, lo entrega

Si siete puestos ya firman cuentas falsas hay que darse prisa: quien las firma se paga a sí mismo, y eso también cuenta como
ganado. Hay que entregar las firmas antes de que se pague la primera, 3 días después de publicarse.
Cada una tiene su ayuda: red silla rescate enviar --help
`

func sillaRescate(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(conMiOrden(ayudaRescate))
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer")
		}
		return nil
	}
	f, ok := map[string]func(context.Context, []string) error{"redactar": rescateRedactar, "firmar": rescateFirmar, "ver": rescateVer, "enviar": rescateEnviar, "vetar": rescateVetar}[args[0]]
	if !ok {
		return malUso("no conozco «silla rescate %s»: puede ser redactar, firmar, ver, enviar o vetar", args[0])
	}
	return f(ctx, args[1:])
}

// --- El texto que se reparte ---

const marcaRescate = "rescate1."

// escribirRescate resume una propuesta en un texto que se puede pegar en cualquier sitio. Lleva una suma de comprobación que depende
// de la red: así se nota si está cortado o si es de otra.
func escribirRescate(liquidador common.Address, r cadena.Relevo) string {
	var b []byte
	for _, a := range r.Nuevos {
		b = append(b, a[:]...)
	}
	b = binary.BigEndian.AppendUint64(b, uint64(r.Caduca))
	b = binary.BigEndian.AppendUint32(b, r.Numero)
	return marcaRescate + base64.RawURLEncoding.EncodeToString(append(b, sumaRescate(liquidador, b)...))
}

func sumaRescate(liquidador common.Address, b []byte) []byte {
	h := sha256.Sum256(append(liquidador[:], b...))
	return h[:6]
}

const largoRescate = 9*20 + 8 + 4

func leerRescate(liquidador common.Address, t string) (r cadena.Relevo, err error) {
	t = strings.Join(strings.Fields(t), "") // al pegarlo se puede haber partido en varias líneas
	c, si := strings.CutPrefix(t, marcaRescate)
	b, err := base64.RawURLEncoding.DecodeString(c)
	if !si || err != nil || len(b) != largoRescate+6 {
		return r, malUso("eso no es una propuesta entera: tiene que empezar por «%s» y estar completa", marcaRescate)
	}
	b, suma := b[:largoRescate], b[largoRescate:]
	if !bytes.Equal(suma, sumaRescate(liquidador, b)) {
		return r, malUso("esa propuesta es de otra red, o le falta o le sobra algo")
	}
	for i := range r.Nuevos {
		r.Nuevos[i] = common.Address(b[20*i:])
	}
	r.Caduca, r.Numero = int64(binary.BigEndian.Uint64(b[180:])), binary.BigEndian.Uint32(b[188:])
	return r, nil
}

// --- Lo que se necesita saber de la cadena ---

type rescate struct {
	red    perfil.Red
	c      *cadena.Cliente
	cuenta common.Address // la que paga la comisión, si se va a enviar algo
	ahora  int64
	sillas [9]cadena.Asiento
	mitad  *big.Int // de todo lo ganado: las firmas tienen que sumar más
}

func abrirRescate(ctx context.Context, o opCartera, manda bool) (*rescate, error) {
	d, err := o.decisor(ctx, manda)
	if err != nil {
		return nil, err
	}
	x := &rescate{red: d.red, c: d.c, cuenta: d.cuenta}
	if x.ahora, err = x.c.Ahora(ctx); err != nil {
		return nil, err
	}
	if x.sillas, err = x.c.Asientos(ctx); err != nil {
		return nil, err
	}
	m, err := x.c.Moneda(ctx)
	x.mitad = cadena.MitadGanada(m.Creadas)
	return x, err
}

// primerDia es desde cuándo admite relevos el contrato.
func (x *rescate) primerDia() int64 {
	return x.red.Contratos.Genesis + cadena.DiasSinRelevo*x.red.Perfil.Dia
}

// leer entiende la propuesta y comprueba que todavía vale. Devuelve lo que se firma.
func (x *rescate) leer(ctx context.Context, t string) (r cadena.Relevo, resumen [32]byte, err error) {
	if r, err = leerRescate(x.c.Direccion("Liquidador"), t); err != nil {
		return r, resumen, err
	}
	if x.ahora > r.Caduca {
		return r, resumen, fmt.Errorf("esta propuesta caducó el %s: hay que hacer otra", acciones.Fecha(r.Caduca))
	}
	resumen, err = x.c.ResumenRelevo(ctx, r)
	return r, resumen, err
}

// contar explica la propuesta puesto por puesto.
func (x *rescate) contar(r cadena.Relevo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Propuesta para cambiar los puestos. Vale hasta el %s.\n", acciones.Fecha(r.Caduca))
	if r.Nuevos == ([9]common.Address{}) {
		b.WriteString("OJO: no cambia ningún puesto. Solo sirve para que dejen de valer las firmas de todas las demás propuestas.\n")
	}
	for i, a := range r.Nuevos {
		antes := x.sillas[i].Quien
		switch a {
		case common.Address{}:
			fmt.Fprintf(&b, "  puesto %d: no se toca. Lo tiene %s\n", i+1, sobre.Dir(antes))
		case antes:
			fmt.Fprintf(&b, "  puesto %d: sigue %s, con un año más de plazo\n", i+1, sobre.Dir(a))
		default:
			fmt.Fprintf(&b, "  puesto %d: sale %s y entra %s\n", i+1, sobre.Dir(antes), sobre.Dir(a))
		}
	}
	return b.String()
}

// --- Redactar ---

func rescateRedactar(ctx context.Context, args []string) error {
	o := opcionesDecisor("silla rescate redactar", false)
	var puestos lista
	o.fs.Var(&puestos, "puesto", "quién ocupará un puesto, por ejemplo 3=0xCUENTA. Se repite para cada uno; los que no digas siguen con quien los tiene")
	dias := o.fs.Int64("dias", 14, "días de la red que habrá para reunir y entregar las firmas, 60 como mucho")
	solo := o.fs.Bool("solo-esos", false, "no incluir los demás puestos. No conviene: alguien de los propuestos podría sentarse antes en uno de ellos y hacer que falle todo")
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	if len(puestos) == 0 {
		return malUso("di quién ocupará al menos un puesto: --puesto 3=0xCUENTA")
	}
	if *dias < 1 || *dias > cadena.DiasFirmaRelevo {
		return malUso("--dias va de 1 a %d", cadena.DiasFirmaRelevo)
	}
	x, err := abrirRescate(ctx, o, false)
	if err != nil {
		return err
	}
	var r cadena.Relevo
	for _, p := range puestos {
		n, c, _ := strings.Cut(p, "=")
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > 9 {
			return malUso("--puesto %s: escribe el número del puesto, de 1 a 9, un igual y la cuenta", p)
		}
		a, err := direccionEscrita(c)
		if err != nil {
			return malUso("--puesto %s: %v", p, err)
		}
		if r.Nuevos[i-1] != (common.Address{}) {
			return malUso("has dicho dos veces quién ocupará el puesto %d", i)
		}
		r.Nuevos[i-1] = a
	}
	donde := map[common.Address]int{}
	for i, a := range r.Nuevos {
		if a == (common.Address{}) {
			a = x.sillas[i].Quien
			if !*solo {
				r.Nuevos[i] = a
			}
		}
		if j, ya := donde[a]; ya {
			return malUso("%s quedaría en los puestos %d y %d: nadie puede tener dos", sobre.Dir(a), j+1, i+1)
		}
		donde[a] = i
	}
	if r.Numero, err = x.c.Relevos(ctx); err != nil {
		return err
	}
	r.Caduca = max(x.ahora, x.primerDia()) + *dias*x.red.Perfil.Dia
	if _, err := x.c.ResumenRelevo(ctx, r); err != nil {
		return err
	}
	fmt.Print(x.contar(r))
	if x.ahora < x.primerDia() {
		fmt.Printf("El contrato no admite relevos hasta el %s. Se puede firmar ya, y entregar las firmas desde entonces.\n", acciones.Fecha(x.primerDia()))
	}
	for i, a := range r.Nuevos {
		if a == (common.Address{}) || a == x.sillas[i].Quien {
			continue
		}
		si, sabe, err := x.c.HaAceptado(ctx, a)
		if err != nil {
			return err
		}
		if !sabe {
			fmt.Printf("AVISO: no puedo saber si %s, que entraría en el puesto %d, ha dicho que sí. Pregúntaselo.\n", sobre.Dir(a), i+1)
		} else if !si {
			decir("AVISO: %s, que entraría en el puesto %d, no ha dicho que sí. Lo dice con «red silla aceptar». El contrato no lo comprueba.\n", sobre.Dir(a), i+1)
		}
	}
	_, piden, err := x.c.Pesos(ctx)
	if err != nil {
		return err
	}
	if *solo {
		fmt.Println("AVISO: deja puestos sin tocar. Si alguien de los propuestos ocupa antes uno de ellos, el relevo fallará entero.")
	}
	decir(`Tienen que firmar cuentas que sumen más de %s monedas ganadas trabajando. Solo suma quien ha cobrado %d semanas o más.

Reparte este texto entre la gente, tal cual:

%s

Cada persona hace en su ordenador: red silla rescate firmar TEXTO
Junta las líneas que te manden en un fichero, una debajo de otra, y mira cuánto suman: red silla rescate ver TEXTO firmas.txt
No se ha enviado nada.
`, cadena.Unidades(x.mitad, 2), piden, escribirRescate(x.c.Direccion("Liquidador"), r))
	return nil
}

// --- Firmar ---

func rescateFirmar(ctx context.Context, args []string) error {
	o := opcionesDecisor("silla rescate firmar", false)
	si := o.fs.Bool("si", false, "no preguntar antes de firmar")
	s, err := o.leer(args, 1, "la propuesta: red silla rescate firmar rescate1.…")
	if err != nil {
		return err
	}
	x, err := abrirRescate(ctx, o, false)
	if err != nil {
		return err
	}
	r, resumen, err := x.leer(ctx, s[0])
	if err != nil {
		return err
	}
	if r.Caduca > max(x.ahora, x.primerDia())+cadena.DiasFirmaRelevo*x.red.Perfil.Dia {
		return fmt.Errorf("esta propuesta vale hasta el %s, y no se firma ninguna a más de %d días: quien la tenga podría usar tu firma cuando ya no quieras", acciones.Fecha(r.Caduca), cadena.DiasFirmaRelevo)
	}
	w, err := o.abrir()
	if err != nil {
		return err
	}
	g, piden, err := x.c.Pesos(ctx, w.Cuenta())
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, x.contar(r))
	fmt.Fprintf(os.Stderr, "Tu cuenta %s ha cobrado %s monedas por trabajar, en %d semanas. Hacen falta más de %s entre todas las que firmen.\n"+
		"Lo que tengas pendiente no cuenta hasta que lo cobres: hazlo antes de que se entreguen las firmas, con «red cartera cobrar».\n",
		sobre.Dir(w.Cuenta()), cadena.Unidades(g[0].Ganado, 2), g[0].Semanas, cadena.Unidades(x.mitad, 2))
	if g[0].Ganado.Sign() == 0 {
		return errors.New("tu cuenta todavía no ha cobrado nada por trabajar, así que su firma no cuenta")
	}
	if !g[0].Suma(piden) {
		fmt.Fprintf(os.Stderr, "OJO: solo suma quien ha cobrado %d semanas o más. Puedes firmar, pero tu firma no contará hasta que llegues.\n", piden)
	}
	if !*si {
		if err := preguntarSi("¿Quieres que estas personas aprueben los pagos de la red?"); err != nil {
			return err
		}
	}
	f, err := cadena.FirmarResumen(w.ClaveCuenta(), resumen)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Firmada. No se ha enviado nada. Manda esta línea a quien junta las firmas:")
	fmt.Printf("%s 0x%x\n", sobre.Dir(w.Cuenta()), f)
	return nil
}

// --- Juntar y entregar ---

// leerFirmas entiende un fichero con una firma por línea. Se queda con una por cuenta, por orden de dirección, y dice qué líneas no
// valen y por qué. Una cuenta que es un contrato no se puede comprobar aquí: eso se lo pregunta después al contrato.
func leerFirmas(b []byte, resumen [32]byte) (l []cadena.Apoyo, dudosas []cadena.Apoyo, malas []string) {
	visto := map[common.Address]bool{}
	for i, t := range strings.Split(string(b), "\n") {
		p := strings.Fields(t)
		if len(p) == 0 {
			continue
		}
		mala := func(por string) { malas = append(malas, fmt.Sprintf("línea %d: %s", i+1, por)) }
		if len(p) != 2 {
			mala("no es una cuenta y su firma")
			continue
		}
		a, err := direccionEscrita(p[0])
		if err != nil {
			mala(err.Error())
			continue
		}
		f, err := hex.DecodeString(strings.TrimPrefix(p[1], "0x"))
		if err != nil || len(f) == 0 {
			mala("la firma está cortada o mal copiada")
			continue
		}
		if visto[a] {
			continue // ya hay una buena suya
		}
		if q, err := cadena.QuienFirmo(resumen, f); err == nil && q == a {
			visto[a] = true
			l = append(l, cadena.Apoyo{Cuenta: a, Firma: f})
		} else {
			dudosas = append(dudosas, cadena.Apoyo{Cuenta: a, Firma: f})
		}
	}
	// Una línea falsa a nombre de alguien no tapa la suya buena, vaya delante o detrás.
	dudosas = slices.DeleteFunc(dudosas, func(d cadena.Apoyo) bool { return visto[d.Cuenta] })
	return l, dudosas, malas
}

// leerFichero lee un fichero, o la entrada si es «-».
func leerFichero(f string) ([]byte, error) {
	if f == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(f)
}

// firmas lee un fichero de firmas, dice cuáles no valen y devuelve las buenas, una por cuenta.
func (x *rescate) firmas(ctx context.Context, fichero string, resumen [32]byte) ([]cadena.Apoyo, error) {
	b, err := leerFichero(fichero)
	if err != nil {
		return nil, err
	}
	l, dudosas, malas := leerFirmas(b, resumen)
	for _, a := range dudosas {
		if slices.ContainsFunc(l, func(otra cadena.Apoyo) bool { return otra.Cuenta == a.Cuenta }) {
			continue // de esa cartera ya hay otra línea que vale
		}
		// Puede ser una cartera de contrato: entonces es ella quien dice si la firma vale.
		if vale, err := x.c.FirmaDeContrato(ctx, a.Cuenta, resumen, a.Firma); err != nil {
			return nil, err
		} else if vale {
			l = append(l, a)
			continue
		}
		malas = append(malas, sobre.Dir(a.Cuenta)+": la firma no es suya, o es de otra cosa")
	}
	for _, m := range malas {
		fmt.Println("  no vale, " + m)
	}
	return l, nil
}

// juntar lee las firmas de un relevo y dice cuánto suman las que cuentan, con las mismas reglas que el contrato.
func (x *rescate) juntar(ctx context.Context, fichero string, resumen [32]byte) (l []cadena.Apoyo, suma *big.Int, err error) {
	if l, err = x.firmas(ctx, fichero, resumen); err != nil {
		return nil, nil, err
	}
	cuentas := make([]common.Address, len(l))
	for i, a := range l {
		cuentas[i] = a.Cuenta
	}
	g, piden, err := x.c.Pesos(ctx, cuentas...)
	if err != nil {
		return nil, nil, err
	}
	suma, sin, pocas := new(big.Int), 0, 0
	buenas := l[:0]
	for i, a := range l {
		// Las que no añaden nada se quedan fuera: llevarlas también se paga.
		switch {
		case g[i].Ganado.Sign() == 0:
			sin++
		case !g[i].Suma(piden):
			pocas++
		default:
			suma.Add(suma, g[i].Ganado)
			buenas = append(buenas, a)
		}
	}
	slices.SortFunc(buenas, func(a, b cadena.Apoyo) int { return a.Cuenta.Cmp(b.Cuenta) })
	if sin > 0 {
		fmt.Printf("  %d firmas son de cuentas que no han cobrado nada por trabajar: no cuentan\n", sin)
	}
	if pocas > 0 {
		fmt.Printf("  %d firmas son de cuentas que han cobrado menos de %d semanas: el contrato no las suma\n", pocas, piden)
	}
	fmt.Printf("%d firmas buenas, que suman %s monedas. Hacen falta más de %s.\n", len(buenas), cadena.Unidades(suma, 2), cadena.Unidades(x.mitad, 2))
	return buenas, suma, nil
}

func rescateVer(ctx context.Context, args []string) error {
	o := opcionesDecisor("silla rescate ver", false)
	s, err := leerMezcladas(o.fs, args)
	if err != nil {
		return err
	}
	if len(s) < 1 || len(s) > 2 {
		return malUso("falta la propuesta: red silla rescate ver rescate1.… [firmas.txt]")
	}
	x, err := abrirRescate(ctx, o, false)
	if err != nil {
		return err
	}
	r, resumen, err := x.leer(ctx, s[0])
	if err != nil {
		return err
	}
	fmt.Print(x.contar(r))
	if x.ahora < x.primerDia() {
		fmt.Printf("Las firmas se pueden entregar desde el %s.\n", acciones.Fecha(x.primerDia()))
	}
	if len(s) == 1 {
		fmt.Printf("Hacen falta firmas de cuentas que sumen más de %s monedas ganadas trabajando.\n", cadena.Unidades(x.mitad, 2))
		return nil
	}
	_, suma, err := x.juntar(ctx, s[1], resumen)
	if err != nil {
		return err
	}
	if suma.Cmp(x.mitad) <= 0 {
		decir("Falta algo más de %s. Lo que esas cuentas tengan pendiente suma en cuanto lo cobren, con «red cartera cobrar».\n", cadena.Unidades(new(big.Int).Sub(x.mitad, suma), 2))
		return nil
	}
	fmt.Println(conMiOrden("Bastan. Para entregarlas: red silla rescate enviar TEXTO FICHERO"))
	return nil
}

func rescateEnviar(ctx context.Context, args []string) error {
	o := opcionesDecisor("silla rescate enviar", true)
	s, err := o.leer(args, 2, "la propuesta y el fichero con las firmas: red silla rescate enviar rescate1.… firmas.txt")
	if err != nil {
		return err
	}
	x, err := abrirRescate(ctx, o, true)
	if err != nil {
		return err
	}
	r, resumen, err := x.leer(ctx, s[0])
	if err != nil {
		return err
	}
	if x.ahora < x.primerDia() {
		return fmt.Errorf("el contrato no admite relevos hasta el %s. No se ha enviado nada", acciones.Fecha(x.primerDia()))
	}
	fmt.Print(x.contar(r))
	l, suma, err := x.juntar(ctx, s[1], resumen)
	if err != nil {
		return err
	}
	if suma.Cmp(x.mitad) <= 0 {
		return fmt.Errorf("todavía no bastan: falta algo más de %s monedas. Lo pendiente no suma hasta que se cobra. No se ha enviado nada", cadena.Unidades(new(big.Int).Sub(x.mitad, suma), 2))
	}
	// Si se cortó a medias, sigue donde se quedó: el contrato recuerda hasta qué dirección ha contado a esta cuenta.
	_, ultima, err := x.c.Entregado(ctx, resumen, x.cuenta)
	if err != nil {
		return err
	}
	l = slices.DeleteFunc(l, func(a cadena.Apoyo) bool { return a.Cuenta.Cmp(ultima) <= 0 })
	tandas, si := slices.Collect(slices.Chunk(l, cadena.FirmasPorEntrega)), *o.si
	for i, t := range tandas {
		que := fmt.Sprintf("\nVas a entregar %d firmas.", len(t))
		if len(tandas) > 1 {
			que = fmt.Sprintf("\nVas a entregar %d firmas: entrega %d de %d.", len(t), i+1, len(tandas))
		}
		err := conCoste(ctx, x.c, x.cuenta, que, si, func() (string, error) { return x.c.Relevar(ctx, r, t) })
		if err != nil {
			return fmt.Errorf("%w\nLo ya entregado cuenta: repite la misma orden y seguirá donde se ha quedado", err)
		}
		si = true // se pregunta una sola vez
		if n, err := x.c.Relevos(ctx); err != nil {
			return err
		} else if n != r.Numero {
			if x.sillas, err = x.c.Asientos(ctx); err != nil {
				return err
			}
			fmt.Println(conMiOrden("Hecho: los puestos ya son de quien decía la propuesta. Quien ocupe uno debe llevarlo: red servidor --cartera CARPETA"))
			for i, a := range x.sillas {
				fmt.Printf("  puesto %d: %s\n", i+1, sobre.Dir(a.Quien))
			}
			return nil
		}
	}
	return errors.New("se han entregado todas y todavía no suman la mitad: alguna ya se había contado antes con menos. Repite la orden pagando con otra cuenta (--paga)")
}

// --- Vetar a mano ---

// rescateVetar frena el informe pendiente sin el servidor de ningún puesto. Hace falta tras un rescate: el programa de quien acaba de
// entrar no firma nada hasta haber copiado los datos de los demás, y las cuentas falsas se pagan a los 3 días.
func rescateVetar(ctx context.Context, args []string) error {
	o := opcionesDecisor("silla rescate vetar", true)
	s, err := leerMezcladas(o.fs, args)
	if err != nil {
		return err
	}
	if len(s) > 1 {
		return malUso("sobra «%s»", s[1])
	}
	x, err := abrirRescate(ctx, o, len(s) == 1)
	if err != nil {
		return err
	}
	p, err := x.c.Pendiente(ctx)
	if err != nil {
		return err
	}
	if !p.Hay {
		return errors.New("no hay ningunas cuentas publicadas y sin pagar: no hay nada que vetar")
	}
	if p.Informe.Firme {
		return errors.New("esas cuentas llevan ocho firmas de confirmación: ya no se pueden vetar")
	}
	resumen := cadena.ResumenDeVeto(x.red.CadenaID, x.c.Direccion("Liquidador"), p.ID)
	if suyo, err := x.c.ResumenVeto(ctx); err != nil {
		return err
	} else if suyo != resumen {
		return cadena.ErrResumen
	}
	que := fmt.Sprintf("Cuentas de la semana %d: crean %s monedas para quien trabaja. Si nadie las veta, se pagan desde el %s.\n",
		p.Informe.Epoca, cadena.Unidades(new(big.Int).Mul(p.Informe.U, big.NewInt(17)), 0), acciones.Fecha(p.FinVentana))
	fmt.Fprint(os.Stderr, que)
	if len(s) == 0 {
		w, err := o.abrir()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(x.sillas[:], func(a cadena.Asiento) bool { return a.Quien == w.Cuenta() }) {
			return fmt.Errorf("tu cuenta %s no ocupa ninguno de los nueve puestos", sobre.Dir(w.Cuenta()))
		}
		if !*o.si {
			if err := preguntarSi("¿Las vetas con tu puesto?"); err != nil {
				return err
			}
		}
		f, err := cadena.FirmarResumen(w.ClaveCuenta(), resumen)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Vetadas por tu puesto. No se ha enviado nada: hacen falta las líneas de tres puestos en un fichero.")
		fmt.Printf("%s 0x%x\n", sobre.Dir(w.Cuenta()), f)
		return nil
	}
	l, err := x.firmas(ctx, s[0], resumen)
	if err != nil {
		return err
	}
	var firmas [9][]byte
	n := 0
	for i, a := range x.sillas {
		if j := slices.IndexFunc(l, func(f cadena.Apoyo) bool { return f.Cuenta == a.Quien }); j >= 0 {
			firmas[i] = l[j].Firma
			fmt.Printf("  puesto %d: veta\n", i+1)
			n++
		}
	}
	if n < tipos.Veto {
		return fmt.Errorf("vetan %d puestos y hacen falta %d. No se ha enviado nada", n, tipos.Veto)
	}
	return conCoste(ctx, x.c, x.cuenta, "\nVas a vetar esas cuentas.", *o.si, func() (string, error) { return x.c.Vetar(ctx, firmas) })
}

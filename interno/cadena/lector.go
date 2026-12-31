package cadena

// Lecturas de la cadena de verdad. Solo funciones de consulta: nunca el historial de avisos.

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"sync"
	"time"

	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Cliente es la Cadena de verdad. Se crea con Abrir.
type Cliente struct {
	ordenesComunes
	g    *grupo
	em   *emisor // nil = solo lectura
	id   int64
	dirs map[string]common.Address

	empresa           common.Address
	genesis, dia, fin int64
	aperturaVista     int64 // la que había al conectar. Puede adelantarse: quien la necesite la vuelve a leer
	nombre, simbolo   string
	tope              *big.Int
	historia          historia
}

var _ Cadena = (*Cliente)(nil)

// Abrir conecta con los contratos de red.json y comprueba que son los que dice: misma cadena, con
// código, direcciones enlazadas entre sí e iguales fechas. clave es la cartera de servicio que paga
// las comisiones; con nil solo se puede leer.
func Abrir(ctx context.Context, red perfil.Red, clave *ecdsa.PrivateKey) (Cadena, error) {
	c, err := abrir(ctx, red, clave)
	if err != nil {
		return nil, err // sin esto, un *Cliente nulo parecería una Cadena que funciona
	}
	return c, nil
}

// variableAccesos cambia los puntos de acceso a la cadena de este programa, separados por comas. Los de red.json son de empresas, que un día los cierran o los cobran: cuando fallan más de la mitad, ningún puesto puede
// pagar ni parar nada, y una versión nueva del programa también se aprueba por la cadena. Así cada uno pone otros sin esperar a nadie. No salen de este ordenador, porque pueden llevar una clave.
const variableAccesos = "RED_ACCESOS"

func abrir(ctx context.Context, red perfil.Red, clave *ecdsa.PrivateKey) (*Cliente, error) {
	accesos := red.RPC
	if mios := os.Getenv(variableAccesos); mios != "" {
		accesos = strings.Split(mios, ",")
	}
	g, err := nuevoGrupo(accesos, red.CadenaID)
	if err != nil {
		return nil, err
	}
	if red.Perfil.Dia < 60 {
		g.frescor = 150 * time.Millisecond // relojes de prueba: aquí un segundo es mucho
	}
	liq, err := leerDireccion("liquidador", red.Contratos.Liquidador)
	if err != nil {
		return nil, err
	}
	c := &Cliente{g: g, id: red.CadenaID, dirs: map[string]common.Address{cLiquidador: liq}}
	c.ordenesComunes.b = c
	if clave != nil {
		c.em = nuevoEmisor(g, clave)
	}
	b, err := g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.conCodigo(ctx, b, cLiquidador); err != nil {
		return nil, err
	}
	if err := c.enlazar(ctx, b); err != nil {
		return nil, err
	}
	if err := c.comparar(red); err != nil {
		return nil, err
	}
	return c, nil
}

func leerDireccion(que, s string) (common.Address, error) {
	if !common.IsHexAddress(s) || !strings.HasPrefix(s, "0x") {
		return common.Address{}, fmt.Errorf("red.json: la dirección de «%s» no está bien escrita", que)
	}
	a := common.HexToAddress(s)
	if a == (common.Address{}) {
		return a, fmt.Errorf("red.json: la dirección de «%s» está vacía", que)
	}
	return a, nil
}

func (c *Cliente) conCodigo(ctx context.Context, b bloque, contrato string) error {
	k, err := c.g.codigo(ctx, b.numero, c.dirs[contrato])
	if err != nil {
		return err
	}
	if len(k) == 0 {
		return fmt.Errorf("en la dirección %s no hay ningún contrato (%s): este red.json no es de esta cadena o está mal", c.dirs[contrato].Hex(), contrato)
	}
	return nil
}

// enlazar lee del Liquidador las demás direcciones y de la Moneda lo que nunca cambia.
func (c *Cliente) enlazar(ctx context.Context, b bloque) error {
	var mon, caja, bov, fondo common.Address
	if err := aLaVez(
		func() (err error) { mon, err = leer[common.Address](ctx, c, b, cLiquidador, "MONEDA"); return },
		func() (err error) { caja, err = leer[common.Address](ctx, c, b, cLiquidador, "CAJA"); return },
		func() (err error) { bov, err = leer[common.Address](ctx, c, b, cLiquidador, "BOVEDA"); return },
		func() (err error) { fondo, err = leer[common.Address](ctx, c, b, cLiquidador, "FONDO"); return },
		func() (err error) { c.empresa, err = leer[common.Address](ctx, c, b, cLiquidador, "EMPRESA"); return },
	); err != nil {
		return err
	}
	for n, a := range map[string]common.Address{cMoneda: mon, cCaja: caja, cBoveda: bov, cFondo: fondo} {
		if a == (common.Address{}) {
			return fmt.Errorf("el Liquidador no tiene dirección de %s: no es un contrato de esta red", n)
		}
		c.dirs[n] = a
	}
	var gen, dia, fin, apertura *big.Int
	if err := aLaVez(
		func() (err error) { gen, err = leer[*big.Int](ctx, c, b, cMoneda, "GENESIS"); return },
		func() (err error) { dia, err = leer[*big.Int](ctx, c, b, cMoneda, "DIA"); return },
		func() (err error) { fin, err = leer[*big.Int](ctx, c, b, cMoneda, "FIN"); return },
		func() (err error) { apertura, err = leer[*big.Int](ctx, c, b, cMoneda, "apertura"); return },
		func() (err error) { c.tope, err = leer[*big.Int](ctx, c, b, cMoneda, "CAP"); return },
		func() (err error) { c.nombre, err = leer[string](ctx, c, b, cMoneda, "name"); return },
		func() (err error) { c.simbolo, err = leer[string](ctx, c, b, cMoneda, "symbol"); return },
	); err != nil {
		return err
	}
	for _, x := range []struct {
		n *big.Int
		d *int64
	}{{gen, &c.genesis}, {dia, &c.dia}, {fin, &c.fin}, {apertura, &c.aperturaVista}} {
		if !x.n.IsInt64() {
			return errors.New("el contrato tiene una fecha imposible: no es un contrato de esta red")
		}
		*x.d = x.n.Int64()
	}
	return nil
}

// comparar exige que red.json y los contratos digan lo mismo. Si no, alguien se equivoca o engaña.
func (c *Cliente) comparar(red perfil.Red) error {
	k := red.Contratos
	for _, x := range []struct{ campo, dice, contrato string }{
		{"moneda", k.Moneda, cMoneda}, {"caja", k.Caja, cCaja}, {"boveda", k.Boveda, cBoveda}, {"fondo", k.Fondo, cFondo},
	} {
		if x.dice == "" {
			continue // se usa la del propio Liquidador
		}
		a, err := leerDireccion(x.campo, x.dice)
		if err != nil {
			return err
		}
		if a != c.dirs[x.contrato] {
			return fmt.Errorf("red.json no coincide con los contratos: «%s» debería ser %s", x.campo, c.dirs[x.contrato].Hex())
		}
	}
	if k.Genesis != c.genesis {
		return fmt.Errorf("red.json no coincide con los contratos: «genesis» debería ser %d", c.genesis)
	}
	if k.Fin != c.fin {
		return fmt.Errorf("red.json no coincide con los contratos: «fin» debería ser %d", c.fin)
	}
	if red.Perfil.Dia != c.dia {
		return fmt.Errorf("red.json no coincide con los contratos: «dia» debería ser %d", c.dia)
	}
	// La fecha del contrato puede ser anterior a la de red.json, si la empresa la ha adelantado; posterior, nunca.
	if m := k.AperturaMaxima; m < c.aperturaVista || m > 0 && (c.aperturaVista == 0 || m > c.genesis+365*c.dia) {
		return fmt.Errorf("red.json no coincide con los contratos: «apertura_maxima» no puede ser %d si la moneda se abre en %d", m, c.aperturaVista)
	}
	if k.Registro != "" {
		a, err := leerDireccion("registro", k.Registro)
		if err != nil {
			return err
		}
		c.dirs[cRegistro] = a
	}
	return nil
}

// aLaVez hace varias consultas a la vez y devuelve el primer error por orden de la lista.
func aLaVez(f ...func() error) error {
	errs := make([]error, len(f))
	var wg sync.WaitGroup
	for i, x := range f {
		wg.Go(func() { errs[i] = x() })
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func (c *Cliente) verTodo(ctx context.Context, b bloque, contrato, metodo string, args ...any) ([]any, error) {
	d, err := empaquetar(contrato, metodo, args...)
	if err != nil {
		return nil, err
	}
	r, err := c.g.ver(ctx, b.numero, common.Address{}, c.dirs[contrato], d)
	if err != nil {
		return nil, err
	}
	return desempaquetar(contrato, metodo, r)
}

func leer[T any](ctx context.Context, c *Cliente, b bloque, contrato, metodo string, args ...any) (T, error) {
	var vacio T
	l, err := c.verTodo(ctx, b, contrato, metodo, args...)
	if err != nil {
		return vacio, err
	}
	v, ok := l[0].(T)
	if !ok {
		return vacio, fmt.Errorf("respuesta que no entiendo de %s.%s", contrato, metodo)
	}
	return v, nil
}

// leerYa lee un solo valor en el último bloque.
func leerYa[T any](ctx context.Context, c *Cliente, contrato, metodo string, args ...any) (T, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		var vacio T
		return vacio, err
	}
	return leer[T](ctx, c, b, contrato, metodo, args...)
}

// SoloUno dice si solo hay un punto de acceso: entonces no hay con quién comparar lo que responde.
func (c *Cliente) SoloUno() bool { return len(c.g.puntos) == 1 }

// Puntos cuenta cómo va cada punto de acceso.
func (c *Cliente) Puntos() []EstadoPunto { return c.g.estado() }

// ConPuntos lo cumple la Cadena que devuelve Abrir: sirve para avisar de que solo hay un punto.
type ConPuntos interface {
	SoloUno() bool
	Puntos() []EstadoPunto
}

// Empresa es la cuenta que recibe lo que libera la bóveda.
func (c *Cliente) Empresa() common.Address { return c.empresa }

// Direccion de uno de los contratos, por su nombre: Liquidador, Moneda, Caja, Boveda, Fondo o Registro.
func (c *Cliente) Direccion(contrato string) common.Address { return c.dirs[contrato] }

func (c *Cliente) Ahora(ctx context.Context) (int64, error) {
	b, err := c.g.ultimo(ctx)
	return b.hora, err
}

func (c *Cliente) Genesis(context.Context) (int64, error) { return c.genesis, nil }
func (c *Cliente) Dia(context.Context) (int64, error)     { return c.dia, nil }

func (c *Cliente) Presupuesto(ctx context.Context, e uint32) (*big.Int, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	prox, err := leer[uint32](ctx, c, b, cMoneda, "proximaEpoca")
	if err != nil {
		return nil, err
	}
	if e >= prox {
		return leer[*big.Int](ctx, c, b, cMoneda, "presupuesto", new(big.Int).SetUint64(uint64(e)))
	}
	var antes *big.Int
	var raiz [32]byte
	if err := aLaVez(
		func() (err error) { antes, err = leer[*big.Int](ctx, c, b, cMoneda, "acunadoAntes", e); return },
		func() (err error) { raiz, err = leer[[32]byte](ctx, c, b, cCaja, "epocas", e); return },
	); err != nil {
		return nil, err
	}
	if raiz == ([32]byte{}) {
		return new(big.Int), nil // se saltó: el contrato solo admite épocas posteriores a la última pagada
	}
	return PresupuestoDe(antes, e), nil
}

// Creado sale de restar: lo que había creado antes de pagar la siguiente, menos lo que había antes de pagar esta.
func (c *Cliente) Creado(ctx context.Context, e uint32) (*big.Int, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	prox, err := leer[uint32](ctx, c, b, cMoneda, "proximaEpoca")
	if err != nil {
		return nil, err
	}
	pagada := func(e uint32) (bool, error) {
		raiz, err := leer[[32]byte](ctx, c, b, cCaja, "epocas", e)
		return raiz != [32]byte{}, err
	}
	if si, err := pagada(e); err != nil || !si {
		return new(big.Int), err
	}
	antes, err := leer[*big.Int](ctx, c, b, cMoneda, "acunadoAntes", e)
	if err != nil {
		return nil, err
	}
	for x := e + 1; x < prox; x++ {
		if si, err := pagada(x); err != nil {
			return nil, err
		} else if si {
			luego, err := leer[*big.Int](ctx, c, b, cMoneda, "acunadoAntes", x)
			return unidades(antes, luego), err
		}
	}
	ahora, err := leer[*big.Int](ctx, c, b, cMoneda, "acunado")
	return unidades(antes, ahora), err
}

// unidades de 20 wei creadas entre un momento y otro.
func unidades(antes, luego *big.Int) *big.Int {
	if luego == nil {
		return nil
	}
	r := new(big.Int).Sub(luego, antes)
	return r.Quo(r, big.NewInt(20))
}

func (c *Cliente) ProximaEpoca(ctx context.Context) (uint32, error) {
	return leerYa[uint32](ctx, c, cMoneda, "proximaEpoca")
}

func (c *Cliente) Pendiente(ctx context.Context) (Pendiente, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return Pendiente{}, err
	}
	l, err := c.verTodo(ctx, b, cLiquidador, "pendiente")
	if err != nil {
		return Pendiente{}, err
	}
	id, ok := l[1].([32]byte)
	fv, ok2 := l[2].(*big.Int)
	if !ok || !ok2 || !fv.IsInt64() {
		return Pendiente{}, errors.New("respuesta que no entiendo de Liquidador.pendiente")
	}
	if fv.Sign() == 0 {
		return Pendiente{Informe: Informe{U: new(big.Int), Uso: new(big.Int)}}, nil
	}
	i := *abi.ConvertType(l[0], new(Informe)).(*Informe)
	p := Pendiente{Hay: true, Informe: i, ID: id, FinVentana: fv.Int64()}
	c.anotar(p)
	return p, nil
}

func (c *Cliente) UltimaFinalizada(ctx context.Context) (bool, uint32, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return false, 0, err
	}
	l, err := c.verTodo(ctx, b, cLiquidador, "ultimaFinalizada")
	if err != nil {
		return false, 0, err
	}
	hay, ok := l[0].(bool)
	e, ok2 := l[1].(uint32)
	if !ok || !ok2 {
		return false, 0, errors.New("respuesta que no entiendo de Liquidador.ultimaFinalizada")
	}
	return hay, e, nil
}

func (c *Cliente) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	return leerYa[[32]byte](ctx, c, cCaja, "epocas", e)
}

func (c *Cliente) Vetos(ctx context.Context, e uint32) (uint32, error) {
	return leerYa[uint32](ctx, c, cLiquidador, "vetos", e)
}

func (c *Cliente) Disponible(ctx context.Context) (*big.Int, error) {
	return leerYa[*big.Int](ctx, c, cCaja, "disponible")
}

func (c *Cliente) AbiertaEn(ctx context.Context, t int64) (bool, error) {
	if t < 0 {
		return false, errHora
	}
	return leerYa[bool](ctx, c, cMoneda, "abiertaEn", big.NewInt(t))
}

func (c *Cliente) QuemaDe(ctx context.Context, e uint32, uso *big.Int) (*big.Int, error) {
	if err := valido256(uso); err != nil {
		return nil, err
	}
	return leerYa[*big.Int](ctx, c, cCaja, "quemaDe", e, uso)
}

func (c *Cliente) Cargado(ctx context.Context, cuenta common.Address) (*big.Int, error) {
	return leerYa[*big.Int](ctx, c, cMoneda, "cargado", cuenta)
}

// Usada dice si una orden firmada por el dueño de unas monedas (ERC-3009) ya está hecha: su número solo vale una vez.
func (c *Cliente) Usada(ctx context.Context, de common.Address, numero [32]byte) (bool, error) {
	return leerYa[bool](ctx, c, cMoneda, "authorizationState", de, numero)
}

func (c *Cliente) Cobrada(ctx context.Context, e uint32, cuenta common.Address) (bool, error) {
	return leerYa[bool](ctx, c, cCaja, "cobrada", e, cuenta)
}

func (c *Cliente) Saldo(ctx context.Context, cuenta common.Address) (*big.Int, error) {
	return leerYa[*big.Int](ctx, c, cMoneda, "balanceOf", cuenta)
}

func (c *Cliente) Asientos(ctx context.Context) ([9]Asiento, error) {
	var r [9]Asiento
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return r, err
	}
	f := make([]func() error, len(r))
	for i := range r {
		f[i] = func() error {
			l, err := c.verTodo(ctx, b, cLiquidador, "asiento", big.NewInt(int64(i)))
			if err != nil {
				return err
			}
			q, ok1 := l[0].(common.Address)
			h, ok2 := l[1].(*big.Int)
			v, ok3 := l[2].(*big.Int)
			m, ok4 := l[3].(bool)
			if !ok1 || !ok2 || !ok3 || !ok4 || !h.IsInt64() || !v.IsInt64() {
				return errors.New("respuesta que no entiendo de Liquidador.asiento")
			}
			r[i] = Asiento{Quien: q, Hasta: h.Int64(), Vivo: v.Int64(), Merito: m}
			return nil
		}
	}
	// De tres en tres: los puntos públicos se quejan si reciben muchas preguntas a la vez.
	for i := 0; i < len(f); i += 3 {
		if err := aLaVez(f[i : i+3]...); err != nil {
			return [9]Asiento{}, err
		}
	}
	return r, nil
}

func (c *Cliente) ResumenInforme(ctx context.Context, i Informe) ([32]byte, error) {
	if err := valido256(i.U, i.Uso); err != nil {
		return [32]byte{}, err
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	var suyo [32]byte
	var n uint32
	if err := aLaVez(
		func() (err error) { suyo, err = leer[[32]byte](ctx, c, b, cLiquidador, "resumenInforme", i); return },
		func() (err error) { n, err = leer[uint32](ctx, c, b, cLiquidador, "vetos", i.Epoca); return },
	); err != nil {
		return [32]byte{}, err
	}
	mio, err := ResumenDeInforme(c.id, c.dirs[cLiquidador], i, n)
	if err != nil {
		return [32]byte{}, err
	}
	if mio != suyo {
		return [32]byte{}, ErrResumen
	}
	return mio, nil
}

func (c *Cliente) ResumenVeto(ctx context.Context) ([32]byte, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	var suyo [32]byte
	var l []any
	if err := aLaVez(
		func() (err error) { l, err = c.verTodo(ctx, b, cLiquidador, "pendiente"); return },
		func() (err error) { suyo, err = leer[[32]byte](ctx, c, b, cLiquidador, "resumenVeto"); return },
	); err != nil {
		return [32]byte{}, err
	}
	id, ok := l[1].([32]byte)
	fv, ok2 := l[2].(*big.Int)
	if !ok || !ok2 {
		return [32]byte{}, errors.New("respuesta que no entiendo de Liquidador.pendiente")
	}
	if fv.Sign() == 0 {
		return [32]byte{}, ErrNadaPendiente
	}
	mio := ResumenDeVeto(c.id, c.dirs[cLiquidador], id)
	if mio != suyo {
		return [32]byte{}, ErrResumen
	}
	return mio, nil
}

// Moneda reúne en un mismo bloque lo que cualquiera puede comprobar. Empresa es todo lo que tiene la
// empresa: lo bloqueado en la bóveda más lo que ya está en su cuenta.
func (c *Cliente) Moneda(ctx context.Context) (Moneda, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return Moneda{}, err
	}
	m := Moneda{Nombre: c.nombre, Simbolo: c.simbolo, Tope: new(big.Int).Set(c.tope), Fin: c.fin}
	var bov, emp, apertura *big.Int
	saldo := func(d *(*big.Int), a common.Address) func() error {
		return func() (err error) { *d, err = leer[*big.Int](ctx, c, b, cMoneda, "balanceOf", a); return }
	}
	if err := aLaVez(
		func() (err error) { m.Creadas, err = leer[*big.Int](ctx, c, b, cMoneda, "acunado"); return },
		func() (err error) { m.EnCirculacion, err = leer[*big.Int](ctx, c, b, cMoneda, "totalSupply"); return },
		func() (err error) { m.EmpresaLiberable, err = leer[*big.Int](ctx, c, b, cBoveda, "liberable"); return },
		func() (err error) { apertura, err = leer[*big.Int](ctx, c, b, cMoneda, "apertura"); return },
		saldo(&bov, c.dirs[cBoveda]), saldo(&emp, c.empresa), saldo(&m.Fondo, c.dirs[cFondo]), saldo(&m.Caja, c.dirs[cCaja]),
	); err != nil {
		return Moneda{}, err
	}
	if !apertura.IsInt64() {
		return Moneda{}, errors.New("respuesta que no entiendo de Moneda.apertura")
	}
	m.Apertura = apertura.Int64()
	m.Abierta = c.fin == 0 && b.hora >= m.Apertura // lo mismo que contesta AbiertaEn(b.hora), sin otra pregunta
	m.Empresa = new(big.Int).Add(bov, emp)
	if c.fin != 0 {
		m.EmpresaLiberable = new(big.Int) // en un ensayo la bóveda nunca puede entregar nada
	}
	return m, nil
}

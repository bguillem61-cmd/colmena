package cadena

// Despliegue: crea los contratos, vuelve a leerlo todo de la cadena y comprueba que es lo pedido.
// Quien paga el despliegue no se queda con ningún permiso.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

// CadenaArbitrum es Arbitrum One, la única cadena de los perfiles públicos.
const CadenaArbitrum = 42161

// ConfigDespliegue son los datos con los que nacen los contratos. Después nadie puede cambiarlos.
type ConfigDespliegue struct {
	Perfil   perfil.Perfil
	CadenaID int64 // 0 = Arbitrum One
	RPC      []string
	Clave    *ecdsa.PrivateKey // paga la comisión y nada más
	Nombre   string
	Simbolo  string
	Empresa  common.Address
	Asientos [9]common.Address
	Genesis  int64 // 0 = dentro de unos minutos

	// Liquidador ya creado: si un despliegue se quedó a medias, se sigue desde aquí sin repetir gasto.
	Liquidador common.Address

	// Confirmar recibe lo que va a costar antes de gastar nada. Si devuelve un error, no se despliega.
	Confirmar func(Estimacion) error
	// Avisar cuenta cómo va. Puede ser nil.
	Avisar func(string)
}

// Estimacion es lo que se espera gastar, en wei.
type Estimacion struct {
	Quien    common.Address
	Saldo    *big.Int
	Gas      uint64
	Precio   *big.Int // por unidad de gas, ahora
	Previsto *big.Int
	Maximo   *big.Int // con los márgenes: nunca se gasta más que esto
	Genesis  int64
	Fin      int64
	Apertura int64 // si nace cerrada, cuándo se abre sola; si no, 0
}

// InformeDespliegue cuenta lo que ha pasado de verdad.
type InformeDespliegue struct {
	Quien         common.Address `json:"quien"`
	Estimado      Estimacion     `json:"-"`
	Transacciones []Recibo       `json:"transacciones"`
	Coste         *big.Int       `json:"coste_wei"`
	Comprobado    []string       `json:"comprobado"`
	SoloUno       bool           `json:"solo_un_punto"` // solo había un punto de acceso: nadie más ha confirmado los datos
}

func (c *ConfigDespliegue) avisar(f string, a ...any) {
	if c.Avisar != nil {
		c.Avisar(fmt.Sprintf(f, a...))
	}
}

func (c *ConfigDespliegue) revisar() error {
	if c.Clave == nil {
		return errors.New("falta la clave de la cartera que paga el despliegue")
	}
	if c.CadenaID == 0 {
		c.CadenaID = CadenaArbitrum
	}
	if strings.TrimSpace(c.Nombre) == "" || strings.TrimSpace(c.Simbolo) == "" {
		return errors.New("faltan el nombre y el símbolo de la moneda")
	}
	if c.Perfil.Dia <= 0 || c.Perfil.DuracionDias < 0 {
		return errors.New("perfil incompleto")
	}
	if p := c.Perfil; p.CerradaDia < 0 || p.CerradaDia > 365 || p.CerradaDia > 0 && p.DuracionDias > 0 {
		return errors.New("una moneda puede nacer cerrada como mucho 365 días del contrato, y una de ensayo no se abre nunca")
	}
	if c.Empresa == (common.Address{}) {
		return errors.New("falta la cuenta de la empresa")
	}
	quien := crypto.PubkeyToAddress(c.Clave.PublicKey)
	if quien == c.Empresa {
		return errors.New("la cartera que paga el despliegue no puede ser la cuenta de la empresa: usa una aparte, que se pueda tirar después")
	}
	vistos := map[common.Address]bool{}
	for i, a := range c.Asientos {
		switch {
		case a == common.Address{}:
			return fmt.Errorf("falta la cuenta del puesto %d", i+1)
		case vistos[a]:
			return fmt.Errorf("la cuenta del puesto %d está repetida", i+1)
		case a == quien:
			return fmt.Errorf("la cartera que paga el despliegue no puede ser también el puesto %d", i+1)
		}
		vistos[a] = true
	}
	return nil
}

// margenGenesis es cuánto falta para que empiece la primera época: lo justo para que entre la
// transacción. El contrato no admite más de 60 DIA.
func margenGenesis(dia int64) int64 { return max(20, min(5*dia, 600)) }

func finDe(p perfil.Perfil, genesis int64) int64 {
	if p.DuracionDias == 0 {
		return 0
	}
	return genesis + p.DuracionDias*86400
}

// Desplegar crea los contratos y los comprueba. Aunque falle a medias, devuelve las direcciones que
// ya existen para poder seguir sin repetir gasto.
func Desplegar(ctx context.Context, cfg ConfigDespliegue) (perfil.Contratos, InformeDespliegue, error) {
	inf := InformeDespliegue{Coste: new(big.Int)}
	var k perfil.Contratos
	if err := cfg.revisar(); err != nil {
		return k, inf, err
	}
	g, err := nuevoGrupo(cfg.RPC, cfg.CadenaID)
	if err != nil {
		return k, inf, err
	}
	inf.SoloUno = len(g.puntos) == 1
	if cfg.Perfil.Dia < 60 {
		g.frescor = 0
	}
	em := nuevoEmisor(g, cfg.Clave)
	inf.Quien = em.quien
	b, err := g.ultimo(ctx)
	if err != nil {
		return k, inf, err
	}
	c := &Cliente{g: g, em: em, id: cfg.CadenaID, dirs: map[string]common.Address{}}
	c.ordenesComunes.b = c
	if cfg.Perfil.Nombre == "definitivo" {
		if err := c.empresaEsContrato(ctx, b, cfg.Empresa); err != nil {
			return k, inf, err
		}
	}

	if cfg.Liquidador == (common.Address{}) {
		if cfg.Genesis == 0 {
			cfg.Genesis = b.hora + margenGenesis(cfg.Perfil.Dia)
		}
		if cfg.Genesis < b.hora || cfg.Genesis > b.hora+60*cfg.Perfil.Dia {
			return k, inf, errors.New("la fecha de inicio debe estar entre ahora y 60 días del perfil")
		}
		k.Genesis, k.Fin, k.AperturaMaxima = cfg.Genesis, finDe(cfg.Perfil, cfg.Genesis), cfg.Perfil.AperturaMaxima(cfg.Genesis)
		datos, err := creacion(cLiquidador, cfg.Nombre, cfg.Simbolo, cfg.Empresa, cfg.Asientos,
			big.NewInt(k.Genesis), big.NewInt(cfg.Perfil.Dia), big.NewInt(k.Fin), big.NewInt(k.AperturaMaxima))
		if err != nil {
			return perfil.Contratos{}, inf, err
		}
		if inf.Estimado, err = estimarDespliegue(ctx, em, datos, k); err != nil {
			return perfil.Contratos{}, inf, err
		}
		if cfg.Confirmar != nil {
			if err := cfg.Confirmar(inf.Estimado); err != nil {
				return perfil.Contratos{}, inf, err
			}
		}
		cfg.avisar("Creando los contratos principales…")
		r, err := em.enviar(ctx, mensaje{datos: datos})
		inf.apuntar(r)
		if err != nil {
			return perfil.Contratos{}, inf, fmt.Errorf("no se han podido crear los contratos: %w", err)
		}
		cfg.Liquidador = r.Contrato
		cfg.avisar("Liquidador creado en %s (transacción %s)", r.Contrato.Hex(), r.Tx)
	}
	c.dirs[cLiquidador] = cfg.Liquidador
	k.Liquidador = sobre.Dir(cfg.Liquidador)
	if b, err = g.ultimo(ctx); err != nil {
		return k, inf, err
	}
	if err := c.conCodigo(ctx, b, cLiquidador); err != nil {
		return k, inf, err
	}
	if err := c.enlazar(ctx, b); err != nil {
		return k, inf, fmt.Errorf("los contratos están creados pero no puedo leerlos: %w", err)
	}
	k.Moneda, k.Caja, k.Boveda, k.Fondo = sobre.Dir(c.dirs[cMoneda]), sobre.Dir(c.dirs[cCaja]), sobre.Dir(c.dirs[cBoveda]), sobre.Dir(c.dirs[cFondo])
	if k.Genesis == 0 { // se sigue un despliegue anterior: las fechas son las que ya tiene
		k.Genesis, k.Fin, k.AperturaMaxima = c.genesis, c.fin, c.aperturaVista
		if k.Fin != finDe(cfg.Perfil, k.Genesis) {
			return k, inf, errors.New("ese Liquidador no se creó con este perfil: su fecha final es otra")
		}
		if k.AperturaMaxima != cfg.Perfil.AperturaMaxima(k.Genesis) {
			return k, inf, errors.New("ese Liquidador no se creó con este perfil, o la empresa ya ha adelantado la apertura: su fecha de apertura es otra")
		}
	}

	datos, err := creacion(cRegistro, c.dirs[cFondo])
	if err != nil {
		return k, inf, err
	}
	cfg.avisar("Creando el Registro…")
	r, err := em.enviar(ctx, mensaje{datos: datos})
	inf.apuntar(r)
	if err != nil {
		return k, inf, fmt.Errorf("los contratos principales están creados, pero el Registro no: %w", err)
	}
	c.dirs[cRegistro] = r.Contrato
	k.Registro = sobre.Dir(r.Contrato)
	cfg.avisar("Registro creado en %s (transacción %s)", r.Contrato.Hex(), r.Tx)

	cfg.avisar("Volviendo a leerlo todo de la cadena…")
	inf.Comprobado, err = c.comprobarDespliegue(ctx, cfg, k)
	if err != nil {
		return k, inf, fmt.Errorf("NO USES ESTOS CONTRATOS, algo no es como se pidió: %w", err)
	}
	return k, inf, nil
}

// ErrEmpresaSinContrato: la dirección de la empresa no se puede cambiar nunca. Con una llave normal, quien la robara se llevaría su
// 10 % para siempre, y si se perdiera no saldría nunca. Una cartera de contrato cambia de llaves sin cambiar de dirección.
var ErrEmpresaSinContrato = errors.New("en la moneda definitiva, la dirección de la empresa tiene que ser una cartera de contrato con varias firmas, ya creada en esta cadena: no se podrá cambiar nunca")

func (c *Cliente) empresaEsContrato(ctx context.Context, b bloque, empresa common.Address) error {
	codigo, err := c.g.codigo(ctx, b.numero, empresa)
	if err != nil {
		return err
	}
	if len(codigo) == 0 {
		return fmt.Errorf("%w. En %s no hay ningún contrato", ErrEmpresaSinContrato, empresa.Hex())
	}
	// EIP-7702: tiene código, pero prestado. La sigue mandando una sola llave.
	if bytes.HasPrefix(codigo, []byte{0xef, 0x01, 0x00}) {
		return fmt.Errorf("%w. %s es una cuenta normal con código prestado", ErrEmpresaSinContrato, empresa.Hex())
	}
	return nil
}

func (i *InformeDespliegue) apuntar(r Recibo) {
	if r.Tx == "" {
		return
	}
	i.Transacciones = append(i.Transacciones, r)
	i.Coste = new(big.Int).Add(i.Coste, r.Coste())
}

// creacion junta el código de un contrato con los datos con los que nace.
func creacion(contrato string, args ...any) ([]byte, error) {
	k, err := codigoCreacion(contrato)
	if err != nil {
		return nil, err
	}
	d, err := descripcion(contrato)
	if err != nil {
		return nil, err
	}
	a, err := d.Pack("", args...)
	if err != nil {
		return nil, fmt.Errorf("no puedo preparar el contrato %s: %w", contrato, err)
	}
	return append(append([]byte(nil), k...), a...), nil
}

func estimarDespliegue(ctx context.Context, em *emisor, datos []byte, k perfil.Contratos) (Estimacion, error) {
	e := Estimacion{Quien: em.quien, Genesis: k.Genesis, Fin: k.Fin, Apertura: k.AperturaMaxima}
	gas, err := em.estimar(ctx, mensaje{datos: datos})
	if err != nil {
		return e, fmt.Errorf("los contratos no se pueden crear con esos datos: %w", err)
	}
	// El Registro necesita que el Fondo ya exista, así que su parte se calcula por tamaño, con holgura.
	reg, err := codigoCreacion(cRegistro)
	if err != nil {
		return e, err
	}
	e.Gas = gas + gas*uint64(len(reg))*13/(10*uint64(len(datos))) + 100_000
	t, err := em.tarifas(ctx, nil)
	if err != nil {
		return e, err
	}
	b, err := em.g.ultimo(ctx)
	if err != nil {
		return e, err
	}
	total := new(big.Int).SetUint64(e.Gas)
	e.Precio = new(big.Int).Add(b.base, t.propina)
	e.Previsto = new(big.Int).Mul(total, e.Precio)
	e.Maximo = new(big.Int).Mul(new(big.Int).SetUint64(e.Gas+e.Gas*30/100), t.tope)
	if e.Saldo, err = em.g.saldoComision(ctx, em.quien); err != nil {
		return e, err
	}
	if e.Saldo.Cmp(e.Maximo) < 0 {
		return e, &ErrSinComision{em.quien, e.Saldo, e.Maximo}
	}
	return e, nil
}

// EstimarDespliegue calcula lo que costaría sin enviar nada.
func EstimarDespliegue(ctx context.Context, cfg ConfigDespliegue) (Estimacion, error) {
	parar := errors.New("solo se quería el cálculo")
	cfg.Confirmar = func(Estimacion) error { return parar }
	cfg.Liquidador = common.Address{}
	_, inf, err := Desplegar(ctx, cfg)
	if errors.Is(err, parar) {
		err = nil
	}
	return inf.Estimado, err
}

// comprobarDespliegue lee de la cadena todo lo que se puede leer y lo compara con lo pedido.
func (c *Cliente) comprobarDespliegue(ctx context.Context, cfg ConfigDespliegue, k perfil.Contratos) ([]string, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	var hecho []string
	bien := func(f string, a ...any) { hecho = append(hecho, fmt.Sprintf(f, a...)) }

	for _, n := range todos {
		if err := c.conCodigo(ctx, b, n); err != nil {
			return hecho, err
		}
	}
	bien("los seis contratos existen")

	liq, quien := c.dirs[cLiquidador], c.em.quien
	for _, x := range []struct {
		contrato, campo string
		debe            common.Address
	}{
		{cMoneda, "LIQUIDADOR", liq}, {cMoneda, "CAJA", c.dirs[cCaja]}, {cMoneda, "BOVEDA", c.dirs[cBoveda]}, {cMoneda, "FONDO", c.dirs[cFondo]},
		{cCaja, "LIQUIDADOR", liq}, {cBoveda, "LIQUIDADOR", liq}, {cBoveda, "EMPRESA", cfg.Empresa},
		{cLiquidador, "EMPRESA", cfg.Empresa}, {cRegistro, "FONDO", c.dirs[cFondo]},
	} {
		a, err := leer[common.Address](ctx, c, b, x.contrato, x.campo)
		if err != nil {
			return hecho, err
		}
		if a != x.debe {
			return hecho, fmt.Errorf("%s.%s es %s y debería ser %s", x.contrato, x.campo, a.Hex(), x.debe.Hex())
		}
	}
	bien("los contratos se señalan entre sí y la bóveda solo paga a %s", cfg.Empresa.Hex())

	dia := cfg.Perfil.Dia
	quema := int64(30)
	if k.Fin != 0 || k.AperturaMaxima != 0 { // lo gastado en la primera época se destruye entero
		quema = 100
	}
	numeros := []struct {
		contrato, campo string
		debe            *big.Int
		args            []any
	}{
		{cMoneda, "CAP", tope, nil}, {cMoneda, "GENESIS", big.NewInt(k.Genesis), nil}, {cMoneda, "DIA", big.NewInt(dia), nil},
		{cMoneda, "FIN", big.NewInt(k.Fin), nil}, {cMoneda, "apertura", big.NewInt(k.AperturaMaxima), nil},
		{cMoneda, "totalSupply", cero, nil}, {cMoneda, "acunado", cero, nil},
		{cMoneda, "inicioDeEpoca", big.NewInt(k.Genesis + 7*dia), []any{big.NewInt(1)}},
		{cBoveda, "BLOQUEO", big.NewInt(365 * dia), nil}, {cFondo, "getMinDelay", big.NewInt(7 * dia), nil},
		{cCaja, "comprometido", cero, nil}, {cCaja, "quemaDe", big.NewInt(quema), []any{uint32(0), big.NewInt(100)}},
	}
	for _, e := range []uint32{0, 1, 10, 51, 52, 53, 1000} {
		numeros = append(numeros, struct {
			contrato, campo string
			debe            *big.Int
			args            []any
		}{cMoneda, "presupuesto", PresupuestoDe(cero, e), []any{big.NewInt(int64(e))}})
	}
	for _, x := range numeros {
		n, err := leer[*big.Int](ctx, c, b, x.contrato, x.campo, x.args...)
		if err != nil {
			return hecho, err
		}
		if n.Cmp(x.debe) != 0 {
			return hecho, fmt.Errorf("%s.%s es %s y debería ser %s", x.contrato, x.campo, n, x.debe)
		}
	}
	if c.nombre != cfg.Nombre || c.simbolo != cfg.Simbolo {
		return hecho, fmt.Errorf("la moneda se llama %q (%q) y debería llamarse %q (%q)", c.nombre, c.simbolo, cfg.Nombre, cfg.Simbolo)
	}
	bien("tope de %s monedas, ninguna creada todavía, y la subida de las primeras 52 épocas es la prevista", Unidades(tope, 0))
	bien("un día del contrato dura %d segundos; empieza en %d y su final es %d (0 = sin final)", dia, k.Genesis, k.Fin)
	candado, err := c.comprobarCandado(ctx, b, quien, cfg.Empresa, k)
	if err != nil {
		return hecho, err
	}
	bien("%s", candado)

	l, err := c.Asientos(ctx)
	if err != nil {
		return hecho, err
	}
	for i, a := range l {
		if a.Quien != cfg.Asientos[i] || a.Merito || a.Hasta != k.Genesis+plazoSilla(i)*dia || a.Vivo <= 0 {
			return hecho, fmt.Errorf("el puesto %d no es como se pidió", i+1)
		}
		if a.Quien == quien {
			return hecho, fmt.Errorf("quien ha pagado el despliegue ocupa el puesto %d", i+1)
		}
	}
	bien("los nueve puestos son los pedidos")

	if err := c.comprobarPermisos(ctx, b, quien, cfg.Empresa); err != nil {
		return hecho, err
	}
	bien("nadie es administrador, el plazo del Fondo no se puede cambiar y quien ha pagado el despliegue no tiene ningún permiso")

	prueba := Informe{Epoca: 7, U: big.NewInt(3), Uso: big.NewInt(5), Raiz: [32]byte{1}, Datos: [32]byte{2}, Firme: true}
	if _, err := c.ResumenInforme(ctx, prueba); err != nil {
		return hecho, err
	}
	bien("lo que firman los puestos es lo mismo que comprueba el contrato")
	return hecho, nil
}

// comprobarCandado mira si la moneda nace como se pidió, cerrada o abierta, y que solo la empresa puede adelantar la apertura.
func (c *Cliente) comprobarCandado(ctx context.Context, b bloque, quien, empresa common.Address, k perfil.Contratos) (string, error) {
	debe := func(t int64) bool { return k.Fin == 0 && t >= k.AperturaMaxima }
	for _, t := range []int64{0, b.hora, max(k.AperturaMaxima, 1) - 1, k.AperturaMaxima, k.AperturaMaxima + 1} {
		si, err := leer[bool](ctx, c, b, cMoneda, "abiertaEn", big.NewInt(t))
		if err != nil {
			return "", err
		}
		if si != debe(t) {
			return "", fmt.Errorf("Moneda.abiertaEn(%d) es %t y debería ser %t", t, si, debe(t))
		}
	}
	d, err := empaquetar(cMoneda, "abrir")
	if err != nil {
		return "", err
	}
	ensayar := func(q common.Address, motivo string) error {
		_, err := c.g.ver(ctx, b.numero, q, c.dirs[cMoneda], d)
		if r, si := EsRechazo(err); motivo == "" && err != nil || motivo != "" && (!si || r.Nombre != motivo) {
			return fmt.Errorf("al probar si %s puede adelantar la apertura, la respuesta es «%v» y se esperaba «%s»", q.Hex(), err, motivo)
		}
		return nil
	}
	suya := "NoSePuedeAbrir"
	if k.AperturaMaxima > b.hora+7*c.dia {
		suya = ""
	}
	if err := errors.Join(ensayar(quien, "NoAutorizado"), ensayar(empresa, suya)); err != nil {
		return "", err
	}
	switch {
	case k.Fin != 0:
		return "nunca se podrá enviar de una persona a otra", nil
	case k.AperturaMaxima == 0:
		return "se puede enviar de una persona a otra desde el primer momento", nil
	}
	return fmt.Sprintf("nace cerrada: no se podrá enviar de una persona a otra hasta %d. Solo la empresa puede adelantarlo, con 7 días del contrato de aviso", k.AperturaMaxima), nil
}

func (c *Cliente) comprobarPermisos(ctx context.Context, b bloque, quien, empresa common.Address) error {
	liq, fondo := c.dirs[cLiquidador], c.dirs[cFondo]
	papel := func(n string) [32]byte { return crypto.Keccak256Hash([]byte(n)) }
	admin, propone, cancela, ejecuta := [32]byte{}, papel("PROPOSER_ROLE"), papel("CANCELLER_ROLE"), papel("EXECUTOR_ROLE")
	type x struct {
		papel [32]byte
		quien common.Address
		debe  bool
	}
	l := []x{{propone, liq, true}, {cancela, liq, true}, {ejecuta, common.Address{}, true}, {admin, liq, false}, {admin, fondo, false}, {admin, common.Address{}, false}}
	for _, q := range []common.Address{quien, empresa} {
		l = append(l, x{admin, q, false}, x{propone, q, false}, x{cancela, q, false}, x{ejecuta, q, false})
	}
	for _, y := range l {
		si, err := leer[bool](ctx, c, b, cFondo, "hasRole", y.papel, y.quien)
		if err != nil {
			return err
		}
		if si != y.debe {
			return fmt.Errorf("los permisos del Fondo no son los previstos (papel 0x%x, cuenta %s)", y.papel[:4], y.quien.Hex())
		}
	}
	d, err := empaquetar(cFondo, "updateDelay", big.NewInt(1))
	if err != nil {
		return err
	}
	_, err = c.g.ver(ctx, b.numero, fondo, fondo, d)
	if r, si := EsRechazo(err); !si || r.Nombre != "PlazoFijo" {
		return fmt.Errorf("el plazo del Fondo se podría cambiar (respuesta: %v)", err)
	}
	return nil
}

// CodigoDe devuelve lo que hay en una dirección, por si alguien quiere compararlo por su cuenta.
func (c *Cliente) CodigoDe(ctx context.Context, a common.Address) (hexutil.Bytes, error) {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	return c.g.codigo(ctx, b.numero, a)
}

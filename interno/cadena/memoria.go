package cadena

// Memoria es una cadena de mentira que cabe en la memoria de una prueba. Copia las reglas de los
// contratos en el mismo orden, para dar los mismos resultados y los mismos errores que ellos. No
// guarda nada en disco y sus transacciones se llaman «memoria-N» para que nadie las confunda.
//
// Diferencias con los contratos: no hay comisiones, los puestos deben ser cuentas normales (no
// contratos), no están las acciones del Fondo (programar, vetarAccion, nombrar), aunque se pueden apuntar con Anunciar para
// que alguien las lea, y del Registro solo está lo aprobado, que se apunta con Aprobar.

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"colmena/interno/merkle"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// ConfigMemoria son los mismos datos que recibe el contrato Liquidador al nacer.
type ConfigMemoria struct {
	CadenaID          int64 // 42161 si es 0
	Nombre, Simbolo   string
	Empresa           common.Address
	Asientos          [9]common.Address
	Genesis, Dia, Fin int64
	AperturaMaxima    int64            // cuándo se abre sola; 0 = nace abierta, o es un ensayo
	Ahora             int64            // hora inicial; genesis si es 0
	Reloj             func() int64     // si no es nil, la hora sale de aquí y no se puede poner a mano
	Contratos         perfil.Contratos // direcciones; las que falten se inventan a partir de los demás datos
	Quien             common.Address   // cuenta que envía las órdenes
}

// Memoria cumple Cadena. Es segura para usarla desde varios hilos.
type Memoria struct {
	ordenesComunes
	n     *nucleo
	quien common.Address
}

var _ Cadena = (*Memoria)(nil)

type apunte struct {
	hora  int64
	total *big.Int
}

type aspirante struct {
	quien    common.Address
	desde    int64
	porPlazo bool
}

type apunteEpoca struct {
	raiz  [32]byte
	resto *big.Int
}

type cuentaEpoca struct {
	e uint32
	c common.Address
}

type autorizacionUsada struct {
	c common.Address
	n [32]byte
}

// nucleo es el estado de todos los contratos juntos. Los *big.Int guardados nunca se modifican: se
// cambian por otros nuevos. Así deshacer una orden que falla a medias es volver a poner los viejos.
type nucleo struct {
	mu       sync.Mutex
	cadenaID int64
	dir      map[string]common.Address
	empresa  common.Address
	nombre   string
	simbolo  string
	genesis  int64
	dia      int64
	fin      int64
	apertura int64
	ahora    int64
	reloj    func() int64
	fallo    error
	numTx    int
	deshacer []func()

	saldos       map[common.Address]*big.Int
	suministro   *big.Int
	acunado      *big.Int
	acunadoAntes map[uint32]*big.Int
	proxima      uint32
	cargado      map[common.Address]*big.Int
	usadas       map[autorizacionUsada]bool
	epocas       map[uint32]apunteEpoca
	cobradas     map[cuentaEpoca]bool
	ganado       map[common.Address]*big.Int
	semanas      map[common.Address]uint32
	comprometido *big.Int
	recibido     []apunte
	liberado     *big.Int
	vetos        map[uint32]uint32
	pendiente    Pendiente
	asientos     [9]Asiento
	aspirantes   [9]aspirante
	cambios      []CambioSilla
	aprobado     map[[32]byte]Aprobacion
	acciones     []Anuncio
}

var (
	cero    = new(big.Int)
	tope    = new(big.Int).Mul(big.NewInt(1_000_000_000), big.NewInt(1_000_000_000_000_000_000))
	max256  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	dosA128 = new(big.Int).Lsh(big.NewInt(1), 128)
)

// PresupuestoDe es la fórmula del contrato: cuánto se puede crear en la época e, en unidades de 20 wei.
func PresupuestoDe(acunado *big.Int, e uint32) *big.Int {
	r := new(big.Int).Sub(tope, acunado)
	r.Mul(r, big.NewInt(52+9*int64(min(e, 52))))
	return r.Quo(r, big.NewInt(3_120_000))
}

// NuevaMemoria crea la cadena de mentira con las mismas exigencias que el contrato al nacer.
func NuevaMemoria(c ConfigMemoria) (*Memoria, error) {
	if c.CadenaID == 0 {
		c.CadenaID = 42161
	}
	if c.Ahora == 0 {
		c.Ahora = c.Genesis
	}
	if c.Reloj != nil {
		c.Ahora = c.Reloj()
	}
	n := &nucleo{
		cadenaID: c.CadenaID, empresa: c.Empresa, nombre: c.Nombre, simbolo: c.Simbolo, genesis: c.Genesis, dia: c.Dia, fin: c.Fin, apertura: c.AperturaMaxima,
		ahora: c.Ahora, reloj: c.Reloj, dir: map[string]common.Address{}, saldos: map[common.Address]*big.Int{}, suministro: cero, acunado: cero,
		acunadoAntes: map[uint32]*big.Int{}, cargado: map[common.Address]*big.Int{}, usadas: map[autorizacionUsada]bool{}, epocas: map[uint32]apunteEpoca{},
		cobradas: map[cuentaEpoca]bool{}, ganado: map[common.Address]*big.Int{}, semanas: map[common.Address]uint32{},
		comprometido: cero, liberado: cero, vetos: map[uint32]uint32{}, aprobado: map[[32]byte]Aprobacion{},
	}
	if c.Empresa == (common.Address{}) {
		return nil, rechazar(cLiquidador, "EmpresaInvalida")
	}
	if c.Dia <= 0 {
		return nil, rechazar(cLiquidador, "DiaInvalido")
	}
	if c.Genesis < c.Ahora && c.Reloj == nil || c.Genesis > c.Ahora+60*c.Dia {
		return nil, rechazar(cLiquidador, "GenesisInvalido")
	}
	if c.Fin != 0 && c.Fin <= c.Genesis {
		return nil, rechazar(cLiquidador, "FinInvalido")
	}
	if a := c.AperturaMaxima; a != 0 && (c.Fin != 0 || a <= c.Genesis || a > c.Genesis+365*c.Dia) {
		return nil, rechazar(cLiquidador, "AperturaInvalida")
	}
	for i, a := range c.Asientos {
		if a == (common.Address{}) || n.sentado(a) {
			return nil, rechazar(cLiquidador, "AsientoInvalido")
		}
		n.asientos[i] = Asiento{Quien: a, Hasta: c.Genesis + plazoSilla(i)*c.Dia, Vivo: c.Ahora}
		n.cambios = append(n.cambios, CambioSilla{i, c.Ahora, a})
	}
	for i, x := range []struct{ nombre, dir string }{
		{cLiquidador, c.Contratos.Liquidador}, {cMoneda, c.Contratos.Moneda}, {cCaja, c.Contratos.Caja},
		{cBoveda, c.Contratos.Boveda}, {cFondo, c.Contratos.Fondo},
	} {
		a := crypto.CreateAddress(c.Empresa, uint64(c.Genesis)*10+uint64(i))
		if x.dir != "" {
			var err error
			if a, err = leerDireccion(x.nombre, x.dir); err != nil {
				return nil, err
			}
		}
		n.dir[x.nombre] = a
	}
	m := &Memoria{n: n, quien: c.Quien}
	m.b = m
	return m, nil
}

// MemoriaDe crea la cadena de mentira a partir de un red.json: mismas direcciones, puestos y fechas.
// Si genesis ya ha pasado, la hora empieza en genesis.
func MemoriaDe(red perfil.Red, empresa common.Address) (*Memoria, error) {
	c := ConfigMemoria{
		CadenaID: red.CadenaID, Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: empresa,
		Genesis: red.Contratos.Genesis, Dia: red.Perfil.Dia, Fin: red.Contratos.Fin, AperturaMaxima: red.Contratos.AperturaMaxima, Contratos: red.Contratos,
	}
	if len(red.Puestos) != len(c.Asientos) {
		return nil, errors.New("deben ser 9 puestos")
	}
	for i, p := range red.Puestos {
		c.Asientos[i] = common.HexToAddress(p.Dir)
	}
	return NuevaMemoria(c)
}

func plazoSilla(i int) int64 {
	switch {
	case i < 4:
		return 365
	case i < 7:
		return 548
	}
	return 731
}

// Como devuelve la misma cadena vista por otra cuenta: sus órdenes salen a su nombre.
func (m *Memoria) Como(quien common.Address) *Memoria {
	r := &Memoria{n: m.n, quien: quien}
	r.b = r
	return r
}

// PonerHora mueve el reloj. En una cadena la hora nunca va hacia atrás.
func (m *Memoria) PonerHora(t int64) error {
	m.n.mu.Lock()
	defer m.n.mu.Unlock()
	if m.n.reloj != nil {
		return errors.New("esta memoria sigue un reloj propio y no se puede poner en hora")
	}
	if t < m.n.ahora {
		return errors.New("la hora de una cadena no puede ir hacia atrás")
	}
	m.n.ahora = t
	return nil
}

// Avanzar adelanta el reloj unos segundos.
func (m *Memoria) Avanzar(segundos int64) error {
	m.n.mu.Lock()
	t := m.n.ahora + segundos
	m.n.mu.Unlock()
	return m.PonerHora(t)
}

// PonerFallo hace que todas las llamadas fallen con ese error, como si no hubiera internet. nil lo quita.
func (m *Memoria) PonerFallo(err error) {
	m.n.mu.Lock()
	m.n.fallo = err
	m.n.mu.Unlock()
}

// Direccion de uno de los contratos: Liquidador, Moneda, Caja, Boveda o Fondo.
func (m *Memoria) Direccion(contrato string) common.Address { return m.n.dir[contrato] }

// abrir bloquea el estado y pone la hora. Hay que llamar siempre a n.mu.Unlock después si no hay error.
func (m *Memoria) abrir(ctx context.Context) (*nucleo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.n.mu.Lock()
	if m.n.fallo != nil {
		err := m.n.fallo
		m.n.mu.Unlock()
		return nil, err
	}
	if m.n.reloj != nil {
		m.n.ahora = max(m.n.ahora, m.n.reloj())
	}
	return m.n, nil
}

func mirar[T any](ctx context.Context, m *Memoria, f func(n *nucleo) T) (T, error) {
	n, err := m.abrir(ctx)
	if err != nil {
		var vacio T
		return vacio, err
	}
	defer n.mu.Unlock()
	return f(n), nil
}

func copia(n *big.Int) *big.Int {
	if n == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(n)
}

func mas(a, b *big.Int) *big.Int   { return new(big.Int).Add(copia(a), b) }
func menos(a, b *big.Int) *big.Int { return new(big.Int).Sub(copia(a), b) }

// --- Lecturas ---

func (m *Memoria) Ahora(ctx context.Context) (int64, error) {
	return mirar(ctx, m, func(n *nucleo) int64 { return n.ahora })
}
func (m *Memoria) Genesis(ctx context.Context) (int64, error) {
	return mirar(ctx, m, func(n *nucleo) int64 { return n.genesis })
}
func (m *Memoria) Dia(ctx context.Context) (int64, error) {
	return mirar(ctx, m, func(n *nucleo) int64 { return n.dia })
}
func (m *Memoria) Presupuesto(ctx context.Context, e uint32) (*big.Int, error) {
	return mirar(ctx, m, func(n *nucleo) *big.Int {
		switch {
		case e >= n.proxima:
			return PresupuestoDe(n.acunado, e)
		case n.epocas[e].raiz == [32]byte{}:
			return new(big.Int)
		}
		return PresupuestoDe(copia(n.acunadoAntes[e]), e)
	})
}
func (m *Memoria) Creado(ctx context.Context, e uint32) (*big.Int, error) {
	return mirar(ctx, m, func(n *nucleo) *big.Int {
		if n.epocas[e].raiz == [32]byte{} {
			return new(big.Int)
		}
		for x := e + 1; x < n.proxima; x++ {
			if n.epocas[x].raiz != [32]byte{} {
				return unidades(copia(n.acunadoAntes[e]), copia(n.acunadoAntes[x]))
			}
		}
		return unidades(copia(n.acunadoAntes[e]), n.acunado)
	})
}
func (m *Memoria) ProximaEpoca(ctx context.Context) (uint32, error) {
	return mirar(ctx, m, func(n *nucleo) uint32 { return n.proxima })
}
func (m *Memoria) UltimaFinalizada(ctx context.Context) (bool, uint32, error) {
	p, err := m.ProximaEpoca(ctx)
	if err != nil || p == 0 {
		return false, 0, err
	}
	return true, p - 1, nil
}
func (m *Memoria) Raiz(ctx context.Context, e uint32) ([32]byte, error) {
	return mirar(ctx, m, func(n *nucleo) [32]byte { return n.epocas[e].raiz })
}
func (m *Memoria) Vetos(ctx context.Context, e uint32) (uint32, error) {
	return mirar(ctx, m, func(n *nucleo) uint32 { return n.vetos[e] })
}
func (m *Memoria) Disponible(ctx context.Context) (*big.Int, error) {
	return mirar(ctx, m, (*nucleo).disponible)
}
func (m *Memoria) AbiertaEn(ctx context.Context, t int64) (bool, error) {
	if t < 0 {
		return false, errHora
	}
	return mirar(ctx, m, func(n *nucleo) bool { return n.abiertaEn(t) })
}
func (m *Memoria) QuemaDe(ctx context.Context, e uint32, uso *big.Int) (*big.Int, error) {
	if err := valido256(uso); err != nil {
		return nil, err
	}
	n, err := m.abrir(ctx)
	if err != nil {
		return nil, err
	}
	defer n.mu.Unlock()
	return n.quemaDe(e, uso)
}
func (m *Memoria) Cargado(ctx context.Context, c common.Address) (*big.Int, error) {
	return mirar(ctx, m, func(n *nucleo) *big.Int { return copia(n.cargado[c]) })
}
func (m *Memoria) Cobrada(ctx context.Context, e uint32, c common.Address) (bool, error) {
	return mirar(ctx, m, func(n *nucleo) bool { return n.cobradas[cuentaEpoca{e, c}] })
}
func (m *Memoria) Saldo(ctx context.Context, c common.Address) (*big.Int, error) {
	return mirar(ctx, m, func(n *nucleo) *big.Int { return copia(n.saldos[c]) })
}
func (m *Memoria) Asientos(ctx context.Context) ([9]Asiento, error) {
	return mirar(ctx, m, func(n *nucleo) [9]Asiento { return n.asientos })
}

func (m *Memoria) Pendiente(ctx context.Context) (Pendiente, error) {
	p, err := mirar(ctx, m, func(n *nucleo) Pendiente {
		p := n.pendiente
		p.Informe.U, p.Informe.Uso = copia(p.Informe.U), copia(p.Informe.Uso)
		return p
	})
	if err == nil && p.Hay {
		m.anotar(p)
	}
	return p, err
}

func (m *Memoria) ResumenInforme(ctx context.Context, i Informe) ([32]byte, error) {
	n, err := m.abrir(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	defer n.mu.Unlock()
	return n.resumenInforme(i)
}

func (m *Memoria) ResumenVeto(ctx context.Context) ([32]byte, error) {
	n, err := m.abrir(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	defer n.mu.Unlock()
	if !n.pendiente.Hay {
		return [32]byte{}, ErrNadaPendiente
	}
	return ResumenDeVeto(n.cadenaID, n.dir[cLiquidador], n.pendiente.ID), nil
}

func (m *Memoria) Moneda(ctx context.Context) (Moneda, error) {
	return mirar(ctx, m, func(n *nucleo) Moneda {
		libre := n.liberable()
		if n.fin != 0 {
			libre = new(big.Int) // en un ensayo la bóveda nunca puede entregar nada
		}
		return Moneda{
			Nombre: n.nombre, Simbolo: n.simbolo, Tope: copia(tope), Creadas: copia(n.acunado), EnCirculacion: copia(n.suministro),
			Empresa: mas(n.saldos[n.dir[cBoveda]], copia(n.saldos[n.empresa])), Fondo: copia(n.saldos[n.dir[cFondo]]),
			Caja: copia(n.saldos[n.dir[cCaja]]), EmpresaLiberable: libre, Fin: n.fin, Apertura: n.apertura, Abierta: n.abiertaEn(n.ahora),
		}
	})
}

// --- Órdenes ---

func (m *Memoria) insistir() int { return 1 }

func (m *Memoria) mandar(ctx context.Context, contrato, metodo string, args ...any) (string, error) {
	n, err := m.abrir(ctx)
	if err != nil {
		return "", err
	}
	defer n.mu.Unlock()
	n.deshacer = n.deshacer[:0]
	if err := n.ejecutar(m.quien, contrato, metodo, args); err != nil {
		for i := len(n.deshacer) - 1; i >= 0; i-- {
			n.deshacer[i]()
		}
		return "", err
	}
	n.numTx++
	return fmt.Sprintf("memoria-%d", n.numTx), nil
}

func (n *nucleo) ejecutar(quien common.Address, contrato, metodo string, a []any) error {
	switch contrato + "." + metodo {
	case "Liquidador.publicar":
		return n.publicar(a[0].(Informe), a[1].([][]byte))
	case "Liquidador.vetar":
		return n.vetar(a[0].([][]byte))
	case "Liquidador.finalizar":
		return n.finalizar()
	case "Liquidador.presente":
		return n.presente(quien)
	case "Liquidador.aspirar":
		return n.aspirar(quien, a[0].(*big.Int))
	case "Liquidador.ocupar":
		return n.ocupar(a[0].(*big.Int))
	case "Caja.cobrar":
		return n.cobrar(a[0].([]cobroABI))
	case "Moneda.transfer":
		return n.transferir(quien, a[0].(common.Address), a[1].(*big.Int))
	case "Moneda.burn":
		return n.actualizar(quien, common.Address{}, a[0].(*big.Int))
	case "Moneda.abrir":
		return n.abrirMoneda(quien)
	case "Moneda.transferWithAuthorization":
		return n.conFirma(a[0].(common.Address), a[1].(common.Address), a[2].(*big.Int), a[3].(*big.Int), a[4].(*big.Int), a[5].([32]byte), a[6].([]byte))
	case "Boveda.anotar":
		n.anotarBoveda()
		return nil
	case "Boveda.liberar":
		return n.liberar()
	}
	return fmt.Errorf("la cadena de memoria no sabe hacer %s.%s", contrato, metodo)
}

func poner[K comparable, V any](n *nucleo, m map[K]V, k K, v V) {
	antes, habia := m[k]
	n.deshacer = append(n.deshacer, func() {
		if habia {
			m[k] = antes
		} else {
			delete(m, k)
		}
	})
	m[k] = v
}

func cambiar[T any](n *nucleo, p *T, v T) {
	antes := *p
	n.deshacer = append(n.deshacer, func() { *p = antes })
	*p = v
}

// desborde es el fallo de Solidity cuando una cuenta se sale de sus límites.
func desborde() error {
	return nuevoRechazo(append(append([]byte(nil), panico[:]...), entero(0x11)...))
}

func (n *nucleo) inicioDeEpoca(e uint64) int64 { return n.genesis + int64(e)*7*n.dia }

func (n *nucleo) disponible() *big.Int { return menos(n.saldos[n.dir[cCaja]], n.comprometido) }

// abiertaEn dice si en el momento t se puede enviar entre personas.
func (n *nucleo) abiertaEn(t int64) bool { return n.fin == 0 && t >= n.apertura }

func (n *nucleo) abrirMoneda(quien common.Address) error {
	if quien != n.empresa {
		return rechazar(cMoneda, "NoAutorizado")
	}
	desde := n.ahora + 7*n.dia
	if desde >= n.apertura {
		return rechazar(cMoneda, "NoSePuedeAbrir")
	}
	cambiar(n, &n.apertura, desde)
	return nil
}

func (n *nucleo) quemaDe(e uint32, uso *big.Int) (*big.Int, error) {
	if !n.abiertaEn(n.inicioDeEpoca(uint64(e) + 1)) {
		return copia(uso), nil
	}
	r := new(big.Int).Mul(uso, big.NewInt(30))
	if r.Cmp(max256) > 0 {
		return nil, desborde()
	}
	return r.Quo(r, big.NewInt(100)), nil
}

func (n *nucleo) resumenInforme(i Informe) ([32]byte, error) {
	return ResumenDeInforme(n.cadenaID, n.dir[cLiquidador], i, n.vetos[i.Epoca])
}

func (n *nucleo) contar(resumen [32]byte, f [][]byte, minimo int) error {
	if len(f) != len(n.asientos) {
		return rechazar(cLiquidador, "SonNueveFirmas")
	}
	hay := 0
	for i, x := range f {
		if len(x) == 0 {
			continue
		}
		q, err := QuienFirmo(resumen, x)
		if err != nil || q != n.asientos[i].Quien {
			return rechazar(cLiquidador, "FirmaInvalida", big.NewInt(int64(i)))
		}
		n.senal(i)
		hay++
	}
	if hay < minimo {
		return rechazar(cLiquidador, "FaltanFirmas", big.NewInt(int64(hay)), big.NewInt(int64(minimo)))
	}
	return nil
}

func (n *nucleo) publicar(r Informe, f [][]byte) error {
	p := n.pendiente
	if p.Hay && n.ahora <= p.FinVentana+30*n.dia {
		return rechazar(cLiquidador, "HayPendiente")
	}
	if r.Epoca < n.proxima {
		return rechazar(cLiquidador, "EpocaInvalida")
	}
	if n.ahora < n.inicioDeEpoca(uint64(r.Epoca)+1)+30*n.dia {
		return rechazar(cLiquidador, "EpocaSinMadurar")
	}
	if r.Raiz == ([32]byte{}) {
		return rechazar(cLiquidador, "RaizVacia")
	}
	if r.U.Sign() == 0 || r.U.Cmp(PresupuestoDe(n.acunado, r.Epoca)) > 0 {
		return rechazar(cLiquidador, "CantidadInvalida")
	}
	if r.Uso.Cmp(n.disponible()) > 0 {
		return rechazar(cLiquidador, "UsoExcesivo")
	}
	if r.Firme && n.vetos[r.Epoca] == 0 {
		return rechazar(cLiquidador, "SinVetoPrevio")
	}
	id, err := n.resumenInforme(r)
	if err != nil {
		return err
	}
	minimo := 6
	if r.Firme {
		minimo = 8
	}
	if err := n.contar(id, f, minimo); err != nil {
		return err
	}
	r.U, r.Uso = copia(r.U), copia(r.Uso)
	cambiar(n, &n.pendiente, Pendiente{Hay: true, Informe: r, ID: id, FinVentana: n.ahora + 3*n.dia})
	return nil
}

func (n *nucleo) vetar(f [][]byte) error {
	p := n.pendiente
	if !p.Hay {
		return rechazar(cLiquidador, "NadaPendiente")
	}
	if p.Informe.Firme {
		return rechazar(cLiquidador, "NoSePuedeVetar")
	}
	if err := n.contar(ResumenDeVeto(n.cadenaID, n.dir[cLiquidador], p.ID), f, 3); err != nil {
		return err
	}
	poner(n, n.vetos, p.Informe.Epoca, n.vetos[p.Informe.Epoca]+1)
	cambiar(n, &n.pendiente, Pendiente{})
	return nil
}

func (n *nucleo) finalizar() error {
	p := n.pendiente
	if !p.Hay {
		return rechazar(cLiquidador, "NadaPendiente")
	}
	if n.ahora < p.FinVentana {
		return rechazar(cLiquidador, "VentanaAbierta")
	}
	r := p.Informe
	cambiar(n, &n.pendiente, Pendiente{})
	if err := n.acunar(r.Epoca, r.U); err != nil {
		return err
	}
	n.anotarBoveda()
	return n.abrirEpoca(r.Epoca, r.Raiz, new(big.Int).Mul(r.U, big.NewInt(17)), r.Uso)
}

func (n *nucleo) acunar(e uint32, u *big.Int) error {
	if n.fin != 0 && n.ahora >= n.fin {
		return rechazar(cMoneda, "EnsayoTerminado")
	}
	if e < n.proxima || n.ahora < n.inicioDeEpoca(uint64(e)+1) {
		return rechazar(cMoneda, "EpocaInvalida")
	}
	if u.Sign() == 0 || u.Cmp(PresupuestoDe(n.acunado, e)) > 0 {
		return rechazar(cMoneda, "CantidadInvalida")
	}
	cambiar(n, &n.proxima, e+1)
	poner(n, n.acunadoAntes, e, n.acunado)
	cambiar(n, &n.acunado, mas(n.acunado, new(big.Int).Mul(u, big.NewInt(20))))
	for _, x := range []struct {
		a string
		v int64
	}{{cCaja, 17}, {cBoveda, 2}, {cFondo, 1}} {
		if err := n.actualizar(common.Address{}, n.dir[x.a], new(big.Int).Mul(u, big.NewInt(x.v))); err != nil {
			return err
		}
	}
	return nil
}

func (n *nucleo) abrirEpoca(e uint32, raiz [32]byte, nuevas, uso *big.Int) error {
	if n.epocas[e].raiz != ([32]byte{}) {
		return rechazar(cCaja, "EpocaRepetida")
	}
	quemado, err := n.quemaDe(e, uso)
	if err != nil {
		return err
	}
	bote := menos(mas(nuevas, uso), quemado)
	poner(n, n.epocas, e, apunteEpoca{raiz, bote})
	cambiar(n, &n.comprometido, mas(n.comprometido, bote))
	if err := n.actualizar(n.dir[cCaja], common.Address{}, quemado); err != nil {
		return err
	}
	if copia(n.saldos[n.dir[cCaja]]).Cmp(n.comprometido) < 0 {
		return rechazar(cCaja, "FondosInsuficientes")
	}
	return nil
}

func (n *nucleo) cobrar(l []cobroABI) error {
	for i, x := range l {
		k := cuentaEpoca{x.Epoca, x.Cuenta}
		if n.cobradas[k] {
			continue
		}
		ep := n.epocas[x.Epoca]
		if ep.raiz == ([32]byte{}) || !merkle.Comprobar(ep.raiz, merkle.Pago{Epoca: x.Epoca, Cuenta: x.Cuenta, Nuevas: x.Nuevas, Uso: x.Uso}, x.Prueba) {
			return rechazar(cCaja, "PruebaInvalida", big.NewInt(int64(i)))
		}
		total := mas(x.Nuevas, x.Uso)
		if total.Cmp(max256) > 0 {
			return desborde()
		}
		poner(n, n.cobradas, k, true)
		if ep.resto.Cmp(total) < 0 || n.comprometido.Cmp(total) < 0 {
			return desborde()
		}
		poner(n, n.epocas, x.Epoca, apunteEpoca{ep.raiz, menos(ep.resto, total)})
		cambiar(n, &n.comprometido, menos(n.comprometido, total))
		if x.Nuevas.Sign() != 0 {
			poner(n, n.ganado, x.Cuenta, mas(n.ganado[x.Cuenta], x.Nuevas))
			poner(n, n.semanas, x.Cuenta, n.semanas[x.Cuenta]+1)
		}
		if err := n.transferir(n.dir[cCaja], x.Cuenta, total); err != nil {
			return err
		}
	}
	return nil
}

func (n *nucleo) transferir(de, a common.Address, v *big.Int) error {
	if de == (common.Address{}) {
		return rechazar(cMoneda, "ERC20InvalidSender", common.Address{})
	}
	if a == (common.Address{}) {
		return rechazar(cMoneda, "ERC20InvalidReceiver", common.Address{})
	}
	return n.actualizar(de, a, v)
}

// actualizar es el _update de la Moneda: por aquí pasa todo movimiento, creación y destrucción.
func (n *nucleo) actualizar(de, a common.Address, v *big.Int) error {
	nadie, caja := common.Address{}, n.dir[cCaja]
	if de != nadie && a != nadie {
		if n.fin != 0 && n.ahora >= n.fin {
			return rechazar(cMoneda, "EnsayoTerminado")
		}
		if de != caja && a != caja && !n.abiertaEn(n.ahora) {
			return rechazar(cMoneda, "TodaviaCerrada")
		}
		if a == caja {
			t := mas(n.cargado[de], v)
			if t.Cmp(max256) > 0 {
				return desborde()
			}
			poner(n, n.cargado, de, t)
		}
	}
	if de == nadie {
		cambiar(n, &n.suministro, mas(n.suministro, v))
	} else {
		s := copia(n.saldos[de])
		if s.Cmp(v) < 0 {
			return rechazar(cMoneda, "ERC20InsufficientBalance", de, s, v)
		}
		poner(n, n.saldos, de, menos(s, v))
	}
	if a == nadie {
		cambiar(n, &n.suministro, menos(n.suministro, v))
	} else {
		poner(n, n.saldos, a, mas(n.saldos[a], v))
	}
	return nil
}

func (n *nucleo) conFirma(de, a common.Address, v, desde, hasta *big.Int, num [32]byte, firma []byte) error {
	t := big.NewInt(n.ahora)
	if t.Cmp(desde) <= 0 || t.Cmp(hasta) >= 0 {
		return rechazar(cMoneda, "AutorizacionFueraDeHora")
	}
	if n.usadas[autorizacionUsada{de, num}] {
		return rechazar(cMoneda, "AutorizacionUsada")
	}
	if !desde.IsInt64() || !hasta.IsInt64() {
		return errors.New("la cadena de memoria no admite plazos tan largos")
	}
	r, err := ResumenDeAutorizacion(n.cadenaID, n.dir[cMoneda], n.nombre, Autorizacion{de, a, v, desde.Int64(), hasta.Int64(), num})
	if err != nil {
		return err
	}
	if q, err := QuienFirmo(r, firma); err != nil || q != de {
		return rechazar(cMoneda, "FirmaInvalida")
	}
	poner(n, n.usadas, autorizacionUsada{de, num}, true)
	return n.transferir(de, a, v)
}

func (n *nucleo) anotarBoveda() {
	total := mas(n.saldos[n.dir[cBoveda]], n.liberado)
	k := len(n.recibido)
	if k > 0 && total.Cmp(n.recibido[k-1].total) <= 0 || k == 0 && total.Sign() == 0 {
		return
	}
	nuevo := append([]apunte(nil), n.recibido...)
	if k > 0 && nuevo[k-1].hora == n.ahora {
		nuevo[k-1].total = total
	} else {
		nuevo = append(nuevo, apunte{n.ahora, total})
	}
	cambiar(n, &n.recibido, nuevo)
}

func (n *nucleo) liberable() *big.Int {
	r := cero
	for _, x := range n.recibido {
		if x.hora <= n.ahora-365*n.dia {
			r = x.total
		}
	}
	if r == cero {
		return new(big.Int)
	}
	return menos(r, n.liberado)
}

func (n *nucleo) liberar() error {
	v := n.liberable()
	if v.Sign() == 0 {
		return rechazar(cBoveda, "NadaQueLiberar")
	}
	cambiar(n, &n.liberado, mas(n.liberado, v))
	return n.transferir(n.dir[cBoveda], n.empresa, v)
}

// --- Sillas ---

func (n *nucleo) sentado(q common.Address) bool {
	for _, a := range n.asientos {
		if a.Quien == q {
			return true
		}
	}
	return false
}

func (n *nucleo) viva(i int) bool {
	c, s := n.aspirantes[i], n.asientos[i]
	if c.quien == (common.Address{}) || n.ahora > c.desde+14*n.dia || n.sentado(c.quien) {
		return false
	}
	if c.desde > s.Vivo+60*n.dia {
		return true
	}
	return c.porPlazo && c.desde > s.Hasta && n.merito(c.quien).Cmp(n.merito(s.Quien)) > 0
}

// senal: el dueño de una silla da señales. Si con eso la candidatura a ella ya no vale, se borra.
func (n *nucleo) senal(i int) {
	cambiar(n, &n.asientos[i].Vivo, n.ahora)
	if !n.viva(i) {
		cambiar(n, &n.aspirantes[i], aspirante{})
	}
}

// sinCandidatura: cada cuenta figura como mucho en una. Si la que tiene ya no vale, se borra.
func (n *nucleo) sinCandidatura(quien common.Address) error {
	for i := range n.aspirantes {
		if n.aspirantes[i].quien != quien {
			continue
		}
		if n.viva(i) {
			return rechazar(cLiquidador, "YaAspira")
		}
		cambiar(n, &n.aspirantes[i], aspirante{})
	}
	return nil
}

// tresDeCinco: 3 de cada 5 épocas pagadas hasta ahora y nunca más de 26.
func (n *nucleo) tresDeCinco() uint32 { return uint32(min(26, len(n.epocas)*3/5)) }

// merito ordena a quien quiere una silla: primero las semanas cobradas, sin contar más de esas, y después lo ganado.
func (n *nucleo) merito(c common.Address) *big.Int {
	r := new(big.Int).Mul(big.NewInt(int64(min(n.semanas[c], n.tresDeCinco()))), dosA128)
	return r.Add(r, copia(n.ganado[c]))
}

// presente da señales de vida de una silla. De quien no tiene ninguna, el contrato solo apunta que
// acepta que lo nombren; aquí no cambia nada porque Memoria no tiene nombramientos.
func (n *nucleo) presente(quien common.Address) error {
	for i := range n.asientos {
		if n.asientos[i].Quien == quien {
			n.senal(i)
		}
	}
	return nil
}

func (n *nucleo) silla(i *big.Int) (int, error) {
	if !i.IsInt64() || i.Int64() >= int64(len(n.asientos)) {
		return 0, rechazar(cLiquidador, "SillaInexistente")
	}
	return int(i.Int64()), nil
}

func (n *nucleo) aspirar(quien common.Address, num *big.Int) error {
	i, err := n.silla(num)
	if err != nil {
		return err
	}
	s := n.asientos[i]
	callada, caducada := n.ahora > s.Vivo+60*n.dia, n.ahora > s.Hasta
	if !callada && !caducada {
		return rechazar(cLiquidador, "SillaOcupada")
	}
	if n.sentado(quien) {
		return rechazar(cLiquidador, "YaSentado")
	}
	if err := n.sinCandidatura(quien); err != nil {
		return err
	}
	semanas, merito := n.semanas[quien], n.merito(quien)
	hacenFalta := n.tresDeCinco()                               // para una silla caducada
	if n.ahora > n.inicioDeEpoca(uint64(n.proxima))+240*n.dia { // la red lleva mucho tiempo parada
		hacenFalta = 1
	}
	porPlazo := caducada && semanas >= hacenFalta && merito.Cmp(n.merito(s.Quien)) > 0
	if !porPlazo && !(callada && semanas != 0) {
		return rechazar(cLiquidador, "MeritoInsuficiente")
	}
	if n.viva(i) && merito.Cmp(n.merito(n.aspirantes[i].quien)) <= 0 {
		return rechazar(cLiquidador, "MeritoInsuficiente")
	}
	cambiar(n, &n.aspirantes[i], aspirante{quien, n.ahora, porPlazo})
	return nil
}

func (n *nucleo) ocupar(num *big.Int) error {
	i, err := n.silla(num)
	if err != nil {
		return err
	}
	c := n.aspirantes[i]
	if !n.viva(i) {
		return rechazar(cLiquidador, "SinAspirante")
	}
	if n.ahora < c.desde+7*n.dia {
		return rechazar(cLiquidador, "DemasiadoPronto")
	}
	cambiar(n, &n.cambios, append(n.cambios[:len(n.cambios):len(n.cambios)], CambioSilla{i, n.ahora, c.quien}))
	cambiar(n, &n.asientos[i], Asiento{Quien: c.quien, Hasta: n.ahora + 365*n.dia, Vivo: n.ahora, Merito: true})
	cambiar(n, &n.aspirantes[i], aspirante{})
	return nil
}

// Paquete cadena: único sitio que habla con los contratos.
package cadena

import (
	"context"
	"errors"
	"math/big"
	"math/rand/v2"
	"strconv"
	"sync"

	"colmena/interno/merkle"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Informe es lo que firman los puestos y publica cualquiera.
type Informe struct {
	Epoca uint32
	U     *big.Int
	Uso   *big.Int
	Raiz  [32]byte
	Datos [32]byte
	Firme bool
}

type Pendiente struct {
	Hay        bool
	Informe    Informe
	ID         [32]byte
	FinVentana int64
}

type Asiento struct {
	Quien  common.Address
	Hasta  int64
	Vivo   int64
	Merito bool
}

// Moneda resume lo que cualquiera puede ver: cuántas hay, cuántas habrá y quién las tiene.
type Moneda struct {
	Nombre, Simbolo      string
	Tope, Creadas        *big.Int
	EnCirculacion        *big.Int // creadas menos destruidas
	Empresa, Fondo, Caja *big.Int
	EmpresaLiberable     *big.Int
	Fin                  int64 // 0 = moneda normal; si no, fecha en que el ensayo deja de funcionar
	// Apertura es desde cuándo se puede enviar entre personas, según el contrato y contando lo que haya anunciado la empresa.
	// Solo puede adelantarse. 0 = desde que nació. En un ensayo no cuenta: no se abre nunca.
	Apertura int64
	Abierta  bool // si ya se puede, a la hora del último bloque
}

// Aprobacion es un fichero aprobado en el contrato Registro: su huella, cuándo se aprobó y dónde está. Cuando = 0: nunca.
type Aprobacion struct {
	SHA256 [32]byte
	Cuando int64
	URI    string
}

// Anuncio es algo que los puestos han anunciado que hará el Fondo, y cómo está.
type Anuncio struct {
	Accion
	ID [32]byte
	// Cuando es desde qué hora se puede ejecutar. Si nadie lo ejecuta, caduca 28 DIA después. 0 = lo vetaron; 1 = ya está hecho.
	Cuando int64
}

type Cobro struct {
	Pago   merkle.Pago
	Prueba [][32]byte
}

// Lector lee de varios puntos de acceso y solo acepta lo que coincide en la mayoría.
type Lector interface {
	Ahora(ctx context.Context) (int64, error) // hora del último bloque
	Genesis(ctx context.Context) (int64, error)
	Dia(ctx context.Context) (int64, error)
	// Presupuesto es cuánto se puede crear por la época e, en unidades de 20 wei. Si la época ya se pagó
	// devuelve el que valía justo antes de pagarla, para poder rehacer sus cuentas; el del contrato cambia
	// con cada pago. Es cero si la época se saltó, porque ya no se puede pagar.
	Presupuesto(ctx context.Context, e uint32) (*big.Int, error)
	// Creado es cuánto se creó al pagar la época e, en unidades de 20 wei. Cero si no se ha pagado.
	Creado(ctx context.Context, e uint32) (*big.Int, error)
	ProximaEpoca(ctx context.Context) (uint32, error)
	Pendiente(ctx context.Context) (Pendiente, error)
	UltimaFinalizada(ctx context.Context) (hay bool, e uint32, err error)
	Raiz(ctx context.Context, e uint32) ([32]byte, error)
	Vetos(ctx context.Context, e uint32) (uint32, error)
	Disponible(ctx context.Context) (*big.Int, error)
	// AbiertaEn dice si en el momento t se podía enviar entre personas. Lo que diga de cualquier momento anterior a dentro
	// de 7 DIA ya no cambia nunca; de más adelante puede cambiar, porque la empresa puede adelantar la apertura.
	AbiertaEn(ctx context.Context, t int64) (bool, error)
	// QuemaDe es lo que destruye la Caja de lo gastado en la época e: todo si al terminar estaba cerrada; si no, el 30 %.
	QuemaDe(ctx context.Context, e uint32, uso *big.Int) (*big.Int, error)
	// Aprobado lee del Registro lo aprobado con ese nombre. Cada nombre se aprueba una sola vez y no cambia nunca.
	Aprobado(ctx context.Context, que [32]byte) (Aprobacion, error)
	// Acciones devuelve todo lo anunciado para el Fondo desde esa posición (0 = desde el principio), en orden. La lista solo
	// crece, así que después basta con pedir desde donde se quedó. Se lee del contrato y no de los avisos, que muchos puntos de
	// acceso no dan si son de hace un rato.
	Acciones(ctx context.Context, desde int) ([]Anuncio, error)
	Cargado(ctx context.Context, cuenta common.Address) (*big.Int, error) // total recargado por una cuenta
	Asientos(ctx context.Context) ([9]Asiento, error)
	Cambios(ctx context.Context) ([]CambioSilla, error) // historia de los puestos: quién y desde cuándo
	Candidatos(ctx context.Context) ([9]Candidato, error)
	Semanas(ctx context.Context, cuenta common.Address) (uint32, error) // épocas cobradas: el mérito para pedir un puesto
	// PuedeAspirar pregunta al contrato si aceptaría ahora que esa cuenta pida una silla (0 a 8). nil = sí.
	PuedeAspirar(ctx context.Context, cuenta common.Address, silla int) error
	ResumenInforme(ctx context.Context, i Informe) ([32]byte, error)
	ResumenVeto(ctx context.Context) ([32]byte, error)
	Cobrada(ctx context.Context, e uint32, cuenta common.Address) (bool, error)
	Saldo(ctx context.Context, cuenta common.Address) (*big.Int, error)
	Moneda(ctx context.Context) (Moneda, error)
}

// Escritor envía transacciones pagando la comisión con una cartera de servicio sin permisos.
type Escritor interface {
	Publicar(ctx context.Context, i Informe, firmas [9][]byte) (tx string, err error)
	Vetar(ctx context.Context, firmas [9][]byte) (string, error)
	Finalizar(ctx context.Context) (string, error)
	Cobrar(ctx context.Context, c []Cobro) (string, error)
	// TransferirConFirma envía monedas con la firma de su dueño (tipo ERC-3009) y paga otro la comisión.
	// Recargar el uso de la IA es transferir a la Caja.
	TransferirConFirma(ctx context.Context, de, a common.Address, v *big.Int, desde, hasta int64, numero [32]byte, firma []byte) (string, error)
	Presente(ctx context.Context) (string, error)
	Aspirar(ctx context.Context, silla int) (string, error)
	Ocupar(ctx context.Context, silla int) (string, error)
}

type Cadena interface {
	Lector
	Escritor
}

// --- Pedir una silla y encontrar puertas ---

// Candidato es quien ha pedido una silla y cuándo. Sin Quien, nadie la ha pedido o su petición ya no vale.
type Candidato struct {
	Quien common.Address
	Desde int64
}

func (c *Cliente) Candidatos(ctx context.Context) ([9]Candidato, error) {
	var r [9]Candidato
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return r, err
	}
	for i := range r {
		l, err := c.verTodo(ctx, b, cLiquidador, "aspirante", big.NewInt(int64(i)))
		if err != nil {
			return [9]Candidato{}, err
		}
		q, ok1 := l[0].(common.Address)
		d, ok2 := l[1].(*big.Int)
		if !ok1 || !ok2 || !d.IsInt64() {
			return [9]Candidato{}, errors.New("respuesta que no entiendo de Liquidador.aspirante")
		}
		r[i] = Candidato{q, d.Int64()}
	}
	return r, nil
}

func (c *Cliente) Semanas(ctx context.Context, cuenta common.Address) (uint32, error) {
	return leerYa[uint32](ctx, c, cCaja, "semanas", cuenta)
}

func (c *Cliente) PuedeAspirar(ctx context.Context, cuenta common.Address, silla int) error {
	if silla < 0 || silla > 8 {
		return errSilla
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return err
	}
	d, err := empaquetar(cLiquidador, "aspirar", big.NewInt(int64(silla)))
	if err != nil {
		return err
	}
	_, err = c.g.ver(ctx, b.numero, cuenta, c.dirs[cLiquidador], d)
	return err
}

func (m *Memoria) Candidatos(ctx context.Context) ([9]Candidato, error) {
	return mirar(ctx, m, func(n *nucleo) (r [9]Candidato) {
		for i, a := range n.aspirantes {
			if n.viva(i) {
				r[i] = Candidato{a.quien, a.desde}
			}
		}
		return r
	})
}

func (m *Memoria) Semanas(ctx context.Context, cuenta common.Address) (uint32, error) {
	return mirar(ctx, m, func(n *nucleo) uint32 { return n.semanas[cuenta] })
}

func (m *Memoria) PuedeAspirar(ctx context.Context, cuenta common.Address, silla int) error {
	n, err := m.abrir(ctx)
	if err != nil {
		return err
	}
	defer n.mu.Unlock()
	n.deshacer = n.deshacer[:0]
	err = n.aspirar(cuenta, big.NewInt(int64(silla)))
	for i := len(n.deshacer) - 1; i >= 0; i-- {
		n.deshacer[i]()
	}
	return err
}

// Sentar pone ya a una cuenta en una silla, sin méritos ni esperas. Solo existe en esta cadena de mentira,
// para probar un cambio en el momento exacto que haga falta: en la de verdad se pide y se espera.
func (m *Memoria) Sentar(ctx context.Context, silla int, quien common.Address) error {
	n, err := m.abrir(ctx)
	if err != nil {
		return err
	}
	defer n.mu.Unlock()
	if silla < 0 || silla >= len(n.asientos) {
		return errSilla
	}
	if n.sentado(quien) {
		return rechazar(cLiquidador, "YaSentado")
	}
	n.deshacer = n.deshacer[:0]
	cambiar(n, &n.cambios, append(n.cambios[:len(n.cambios):len(n.cambios)], CambioSilla{silla, n.ahora, quien}))
	cambiar(n, &n.asientos[silla], Asiento{Quien: quien, Hasta: n.ahora + 365*n.dia, Vivo: n.ahora, Merito: true})
	return nil
}

// AnuncioPuerta es una puerta apuntada en el contrato Registro. Que esté ahí no la hace de fiar: solo dice
// que alguien pagó por anunciarla.
type AnuncioPuerta struct {
	Quien   common.Address
	Caduca  int64
	Clave   [32]byte // la dirección con la que firma esa puerta
	Dominio string   // nombre de internet, sin https://
}

const (
	puertasPorPagina = 200
	paginasALaVez    = 4
)

// Puertas devuelve los anuncios vigentes del Registro. Si hay apuntadas más de max, una muestra: las últimas y páginas enteras al azar, cada vez
// otras. Apuntarse cuesta céntimos, y si se leyeran siempre las primeras bastaría con llenarlas para tapar a todas las demás. Si falla alguna
// página da el error y lo que haya podido leer.
func (c *Cliente) Puertas(ctx context.Context, max int) ([]AnuncioPuerta, error) {
	if c.dirs[cRegistro] == (common.Address{}) {
		return nil, nil // esta red no tiene Registro
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	l, total, err := c.paginaPuertas(ctx, b, 0)
	if err != nil {
		return nil, err
	}
	var g sync.WaitGroup
	var mu sync.Mutex
	turno := make(chan struct{}, paginasALaVez)
	for _, i := range paginasQueLeer(total, max) {
		g.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			x, _, e := c.paginaPuertas(ctx, b, i)
			mu.Lock()
			defer mu.Unlock()
			l, err = append(l, x...), errors.Join(err, e)
		})
	}
	g.Wait()
	return l, err
}

// paginasQueLeer dice cuáles, además de la primera.
func paginasQueLeer(total, max int) (r []int) {
	hay := (total + puertasPorPagina - 1) / puertasPorPagina
	if hay < 2 {
		return nil
	}
	r = append(r, hay-1)
	for _, i := range rand.Perm(hay - 2) {
		r = append(r, i+1)
	}
	return r[:min(len(r), (max+puertasPorPagina-1)/puertasPorPagina)]
}

func (c *Cliente) paginaPuertas(ctx context.Context, b bloque, i int) (l []AnuncioPuerta, total int, err error) {
	r, err := c.verTodo(ctx, b, cRegistro, "pagina", big.NewInt(int64(i)*puertasPorPagina), big.NewInt(puertasPorPagina))
	if err != nil {
		return nil, 0, err
	}
	t, ok := r[1].(*big.Int)
	if !ok || !t.IsInt64() || t.Int64() > 1<<31-1 {
		return nil, 0, errors.New("respuesta que no entiendo de Registro.pagina")
	}
	type anuncio struct {
		Quien   common.Address
		Caduca  *big.Int
		Clave   [32]byte
		Dominio string
	}
	for _, x := range *abi.ConvertType(r[0], new([]anuncio)).(*[]anuncio) {
		l = append(l, AnuncioPuerta{x.Quien, x.Caduca.Int64(), x.Clave, x.Dominio})
	}
	return l, int(t.Int64()), nil
}

// errSinRegistro: sin Registro no se puede saber si algo está aprobado, y eso no es lo mismo que no estarlo.
var errSinRegistro = errors.New("esta red no tiene un contrato Registro donde mirar lo aprobado")

func (c *Cliente) Aprobado(ctx context.Context, que [32]byte) (Aprobacion, error) {
	if c.dirs[cRegistro] == (common.Address{}) {
		return Aprobacion{}, errSinRegistro
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return Aprobacion{}, err
	}
	l, err := c.verTodo(ctx, b, cRegistro, "aprobado", que)
	if err != nil {
		return Aprobacion{}, err
	}
	h, ok1 := l[0].([32]byte)
	t, ok2 := l[1].(*big.Int)
	u, ok3 := l[2].(string)
	if !ok1 || !ok2 || !ok3 || !t.IsInt64() {
		return Aprobacion{}, errors.New("respuesta que no entiendo de Registro.aprobado")
	}
	return Aprobacion{h, t.Int64(), u}, nil
}

func (m *Memoria) Aprobado(ctx context.Context, que [32]byte) (Aprobacion, error) {
	return mirar(ctx, m, func(n *nucleo) Aprobacion { return n.aprobado[que] })
}

// Aprobar apunta algo en el Registro a la hora de ahora, una sola vez para cada nombre. Solo existe en esta cadena de mentira:
// en la de verdad lo hace el Fondo, después de anunciarlo 7 DIA.
func (m *Memoria) Aprobar(ctx context.Context, que, sha256 [32]byte, uri string) error {
	n, err := m.abrir(ctx)
	if err != nil {
		return err
	}
	defer n.mu.Unlock()
	if n.aprobado[que].Cuando != 0 {
		return rechazar(cRegistro, "YaAprobado")
	}
	n.aprobado[que] = Aprobacion{sha256, n.ahora, uri}
	return nil
}

// Version es el nombre en el Registro de la versión n (1, 2, 3...) de una cosa: la huella de «nombre/n».
func Version(nombre string, n int) [32]byte {
	return crypto.Keccak256Hash([]byte(nombre + "/" + strconv.Itoa(n)))
}

// Vigente devuelve la última versión aprobada de una cosa y su número; 0 si no hay ninguna. Es la última a la que se llega
// contando desde la 1 sin saltos, y no la de hora más reciente: una aprobación vieja se puede ejecutar después que otra nueva.
func Vigente(ctx context.Context, c Lector, nombre string) (n int, a Aprobacion, err error) {
	for {
		x, err := c.Aprobado(ctx, Version(nombre, n+1))
		if err != nil {
			return 0, Aprobacion{}, err
		}
		if x.Cuando == 0 {
			return n, a, nil
		}
		n, a = n+1, x
	}
}

var errAcciones = errors.New("respuesta que no entiendo de Liquidador.acciones")

func (c *Cliente) Acciones(ctx context.Context, desde int) ([]Anuncio, error) {
	if desde < 0 {
		return nil, errors.New("posición no válida")
	}
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return nil, err
	}
	type accion struct {
		Destino common.Address
		Valor   *big.Int
		Datos   []byte
		Sal     [32]byte
		Firme   bool
		Caduca  *big.Int
	}
	var l []Anuncio
	for total := desde + 1; desde+len(l) < total; {
		r, err := c.verTodo(ctx, b, cLiquidador, "acciones", big.NewInt(int64(desde+len(l))), big.NewInt(int64(accionesPorPagina)))
		if err != nil {
			return nil, err
		}
		t, ok := r[1].(*big.Int)
		if !ok || !t.IsInt64() || t.Int64() > 1<<31-1 {
			return nil, errAcciones
		}
		total = int(t.Int64())
		pagina := *abi.ConvertType(r[0], new([]accion)).(*[]accion)
		if len(pagina) == 0 && desde+len(l) < total {
			return nil, errAcciones
		}
		for _, x := range pagina {
			if !x.Caduca.IsInt64() {
				return nil, errAcciones
			}
			a := Anuncio{Accion: Accion{x.Destino, x.Valor, x.Datos, x.Sal, x.Firme, x.Caduca.Int64()}}
			if a.ID, err = IDDeAccion(a.Accion); err != nil {
				return nil, err
			}
			cuando, err := leer[*big.Int](ctx, c, b, cFondo, "getTimestamp", a.ID)
			if err != nil {
				return nil, err
			}
			if !cuando.IsInt64() {
				return nil, errAcciones
			}
			a.Cuando = cuando.Int64()
			l = append(l, a)
		}
	}
	return l, nil
}

// accionesPorPagina es cuántas se piden de una vez: pocas, porque cada una puede traer muchos datos. Es variable para que las
// pruebas usen páginas cortas.
var accionesPorPagina = 20

func (m *Memoria) Acciones(ctx context.Context, desde int) ([]Anuncio, error) {
	if desde < 0 {
		return nil, errors.New("posición no válida")
	}
	return mirar(ctx, m, func(n *nucleo) []Anuncio {
		return append([]Anuncio(nil), n.acciones[min(desde, len(n.acciones)):]...)
	})
}

// Anunciar apunta una acción del Fondo como si los puestos la hubieran firmado y anunciado ahora. Solo existe en esta cadena de
// mentira, para probar a quien las vigila: aquí el Fondo no hace nada con ellas.
func (m *Memoria) Anunciar(ctx context.Context, a Accion) error {
	id, err := IDDeAccion(a)
	if err != nil {
		return err
	}
	n, err := m.abrir(ctx)
	if err != nil {
		return err
	}
	defer n.mu.Unlock()
	if n.ahora > a.Caduca {
		return rechazar(cLiquidador, "FirmasCaducadas")
	}
	n.acciones = append(n.acciones, Anuncio{a, id, n.ahora + 7*n.dia})
	return nil
}

// AnunciarPuerta apunta en el Registro (o renueva) el nombre de internet de la puerta de quien paga la comisión.
func (c *Cliente) AnunciarPuerta(ctx context.Context, clave [32]byte, dominio string) (string, error) {
	if c.dirs[cRegistro] == (common.Address{}) {
		return "", errors.New("esta red no tiene un contrato Registro donde anunciarse")
	}
	return c.mandar(ctx, cRegistro, "anunciar", clave, dominio)
}

package cadena

// Órdenes que cambian algo en la cadena, con las mismas comprobaciones previas para la cadena de
// verdad y para la de memoria. Si otra persona ya ha hecho lo mismo, no es un fallo: se devuelve la
// transacción vacía ("") y ningún error.

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"colmena/interno/merkle"

	"github.com/ethereum/go-ethereum/common"
)

// MaxCobros es cuántas cuentas caben en una transacción de cobro. Cobrar parte las listas más largas.
const MaxCobros = 60

const lecturasALaVez = 6

// base es lo que cambia entre la cadena de verdad y la de memoria.
type base interface {
	Lector
	mandar(ctx context.Context, contrato, metodo string, args ...any) (string, error)
	insistir() int
}

type ordenesComunes struct {
	b  base
	mu sync.Mutex
	// último informe pendiente que hemos visto: sirve para saber si otro lo ha finalizado ya
	visto Pendiente
}

func (o *ordenesComunes) anotar(p Pendiente) {
	o.mu.Lock()
	o.visto = p
	o.mu.Unlock()
}

func (o *ordenesComunes) loVisto() Pendiente {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.visto
}

func mismoInforme(a, b Informe) bool {
	return a.Epoca == b.Epoca && a.Raiz == b.Raiz && a.Datos == b.Datos && a.Firme == b.Firme &&
		a.U != nil && b.U != nil && a.U.Cmp(b.U) == 0 && a.Uso != nil && b.Uso != nil && a.Uso.Cmp(b.Uso) == 0
}

func nueve(f [9][]byte) [][]byte {
	l := make([][]byte, len(f))
	for i, x := range f {
		l[i] = append([]byte{}, x...)
	}
	return l
}

func (o *ordenesComunes) yaPublicado(ctx context.Context, i Informe) (bool, error) {
	p, err := o.b.Pendiente(ctx)
	if err != nil {
		return false, err
	}
	if p.Hay && mismoInforme(p.Informe, i) {
		return true, nil
	}
	r, err := o.b.Raiz(ctx, i.Epoca)
	if err != nil {
		return false, err
	}
	return r != [32]byte{} && r == i.Raiz, nil
}

// Publicar envía el informe con las firmas de los puestos (hueco vacío si falta alguna).
func (o *ordenesComunes) Publicar(ctx context.Context, i Informe, firmas [9][]byte) (string, error) {
	if err := valido256(i.U, i.Uso); err != nil {
		return "", err
	}
	ya, err := o.yaPublicado(ctx, i)
	if err != nil {
		return "", err
	}
	if ya {
		return "", nil
	}
	tx, err := o.b.mandar(ctx, cLiquidador, "publicar", i, nueve(firmas))
	return o.oYaEstaba(ctx, tx, err, func() (bool, error) { return o.yaPublicado(ctx, i) })
}

// Rechazos que pueden querer decir «otro lo ha hecho un momento antes».
var quizaYaEstaba = map[string]bool{"NadaPendiente": true, "HayPendiente": true, "EpocaInvalida": true}

// oYaEstaba mira, cuando el contrato rechaza una orden, si es porque otro la hizo un momento antes.
func (o *ordenesComunes) oYaEstaba(ctx context.Context, tx string, err error, ya func() (bool, error)) (string, error) {
	if err == nil {
		return tx, nil
	}
	r, si := EsRechazo(err)
	if !si || !quizaYaEstaba[r.Nombre] {
		return tx, err
	}
	for i := range o.b.insistir() {
		if i > 0 && dormir(ctx, 400*time.Millisecond) != nil {
			break
		}
		if ok, e := ya(); e != nil {
			return tx, fmt.Errorf("%w; además no puedo comprobar si ya lo había hecho otro: %w", err, e)
		} else if ok {
			return "", nil
		}
	}
	return tx, err
}

// Vetar anula el informe pendiente con las firmas de tres puestos.
func (o *ordenesComunes) Vetar(ctx context.Context, firmas [9][]byte) (string, error) {
	return o.b.mandar(ctx, cLiquidador, "vetar", nueve(firmas))
}

// Finalizar crea y reparte las monedas del informe pendiente cuando pasa el plazo de veto.
func (o *ordenesComunes) Finalizar(ctx context.Context) (string, error) {
	antes := o.loVisto()
	p, err := o.b.Pendiente(ctx)
	if err != nil {
		return "", err
	}
	finalizado := func(e uint32) (bool, error) {
		hay, u, err := o.b.UltimaFinalizada(ctx)
		return hay && u >= e, err
	}
	if !p.Hay {
		if antes.Hay {
			ok, err := finalizado(antes.Informe.Epoca)
			if err != nil || ok {
				return "", err
			}
		}
		return "", ErrNadaPendiente
	}
	tx, err := o.b.mandar(ctx, cLiquidador, "finalizar")
	return o.oYaEstaba(ctx, tx, err, func() (bool, error) { return finalizado(p.Informe.Epoca) })
}

// CobroMalo es una cuenta a la que no se ha podido pagar, y por qué.
type CobroMalo struct {
	Cobro Cobro
	Causa error
}

// ErrCobros: algunas cuentas de la lista no se pueden pagar. A todas las demás sí se les ha pagado.
type ErrCobros struct{ Malos []CobroMalo }

func (e *ErrCobros) Error() string {
	var l []string
	for i, x := range e.Malos {
		if i == 5 {
			l = append(l, fmt.Sprintf("y %d más", len(e.Malos)-i))
			break
		}
		l = append(l, fmt.Sprintf("%s en la época %d: %v", x.Cobro.Pago.Cuenta.Hex(), x.Cobro.Pago.Epoca, x.Causa))
	}
	return fmt.Sprintf("no se ha podido pagar a %d de las cuentas (a las demás sí): %s", len(e.Malos), strings.Join(l, "; "))
}

func (e *ErrCobros) Unwrap() []error {
	l := make([]error, len(e.Malos))
	for i, x := range e.Malos {
		l[i] = x.Causa
	}
	return l
}

// Motivos por los que se aparta un cobro sin preguntar al contrato.
var (
	ErrEpocaSinPagar = errors.New("esa época todavía no está pagada")
	ErrPruebaMala    = errors.New("no coincide con las cuentas publicadas")
)

// Cobrar paga a cada cuenta lo que le toca según las cuentas publicadas. Quita las ya pagadas y
// comprueba cada prueba antes de gastar nada. Una cuenta que no se puede pagar no estropea a las demás:
// se paga al resto y se devuelve *ErrCobros con las apartadas. Si hacen falta varias transacciones
// devuelve la última; "" si no ha hecho falta ninguna.
func (o *ordenesComunes) Cobrar(ctx context.Context, c []Cobro) (string, error) {
	type clave struct {
		e uint32
		c common.Address
	}
	raices := map[uint32][32]byte{}
	vistas := map[clave]bool{}
	var distintos []Cobro
	for _, x := range c {
		if err := valido256(x.Pago.Nuevas, x.Pago.Uso); err != nil {
			return "", err
		}
		if k := (clave{x.Pago.Epoca, x.Pago.Cuenta}); !vistas[k] {
			vistas[k] = true
			distintos = append(distintos, x)
		}
		if _, ok := raices[x.Pago.Epoca]; !ok {
			r, err := o.b.Raiz(ctx, x.Pago.Epoca)
			if err != nil {
				return "", err
			}
			raices[x.Pago.Epoca] = r
		}
	}
	// Unas pocas consultas a la vez: de una en una, una lista larga tardaría minutos.
	ya := make([]bool, len(distintos))
	for i := 0; i < len(distintos); i += lecturasALaVez {
		var f []func() error
		for j := i; j < min(i+lecturasALaVez, len(distintos)); j++ {
			f = append(f, func() (err error) {
				ya[j], err = o.b.Cobrada(ctx, distintos[j].Pago.Epoca, distintos[j].Pago.Cuenta)
				return err
			})
		}
		if err := aLaVez(f...); err != nil {
			return "", err
		}
	}
	var faltan []Cobro
	var malos []CobroMalo
	for i, x := range distintos {
		switch r := raices[x.Pago.Epoca]; {
		case ya[i]:
		case r == [32]byte{}:
			malos = append(malos, CobroMalo{x, ErrEpocaSinPagar})
		case !merkle.Comprobar(r, x.Pago, x.Prueba):
			malos = append(malos, CobroMalo{x, ErrPruebaMala})
		default:
			faltan = append(faltan, x)
		}
	}
	tx := ""
	for i := 0; i < len(faltan); i += MaxCobros {
		t, m, err := o.tanda(ctx, faltan[i:min(i+MaxCobros, len(faltan))])
		malos = append(malos, m...)
		if t != "" {
			tx = t
		}
		if err != nil {
			return tx, fmt.Errorf("el cobro se ha quedado a medias (%d cuentas miradas de %d); se puede repetir sin miedo: %w", i, len(faltan), err)
		}
	}
	if len(malos) > 0 {
		return tx, &ErrCobros{malos}
	}
	return tx, nil
}

// tanda paga unas cuantas cuentas juntas. Si el contrato rechaza el conjunto, lo parte por la mitad
// hasta dar con la culpable. Los rechazos se descubren en el ensayo previo, sin gastar comisión.
func (o *ordenesComunes) tanda(ctx context.Context, l []Cobro) (tx string, malos []CobroMalo, err error) {
	x := make([]cobroABI, len(l))
	for j, c := range l {
		x[j] = cobroABI{c.Pago.Epoca, c.Pago.Cuenta, c.Pago.Nuevas, c.Pago.Uso, c.Prueba}
		if x[j].Prueba == nil {
			x[j].Prueba = [][32]byte{}
		}
	}
	tx, err = o.b.mandar(ctx, cCaja, "cobrar", x)
	if err == nil {
		return tx, nil, nil
	}
	if _, si := EsRechazo(err); !si || errors.Is(err, ErrEnsayoTerminado) { // sin red o sin moneda, partirla no arregla nada
		return tx, nil, err
	}
	if len(l) == 1 {
		return "", []CobroMalo{{l[0], err}}, nil
	}
	tx = ""
	for _, mitad := range [][]Cobro{l[:len(l)/2], l[len(l)/2:]} {
		t, m, err := o.tanda(ctx, mitad)
		malos = append(malos, m...)
		if t != "" {
			tx = t
		}
		if err != nil {
			return tx, malos, err
		}
	}
	return tx, malos, nil
}

// cobroABI es la forma exacta que espera el contrato Caja.
type cobroABI struct {
	Epoca  uint32
	Cuenta common.Address
	Nuevas *big.Int
	Uso    *big.Int
	Prueba [][32]byte
}

// TransferirConFirma entrega un envío firmado por su dueño. Paga la comisión la cartera de servicio.
func (o *ordenesComunes) TransferirConFirma(ctx context.Context, de, a common.Address, v *big.Int, desde, hasta int64, numero [32]byte, firma []byte) (string, error) {
	if err := valido256(v); err != nil {
		return "", err
	}
	if desde < 0 || hasta < 0 {
		return "", errors.New("plazo no válido")
	}
	return o.b.mandar(ctx, cMoneda, "transferWithAuthorization", de, a, v, big.NewInt(desde), big.NewInt(hasta), numero, append([]byte{}, firma...))
}

var errHora = errors.New("esa fecha no es válida")

// AdelantarApertura hace que dentro de 7 DIA la moneda se pueda enviar entre personas, para siempre. Solo puede la cuenta de la
// empresa, una vez, y no se puede deshacer.
func (o *ordenesComunes) AdelantarApertura(ctx context.Context) (string, error) {
	return o.b.mandar(ctx, cMoneda, "abrir")
}

// DatosDeAbrir son los datos de la transacción que adelanta la apertura, para enviarla a la Moneda desde otra cartera.
func DatosDeAbrir() []byte {
	b, err := empaquetar(cMoneda, "abrir")
	if err != nil {
		panic(err) // el programa se ha hecho sin la descripción de su propio contrato
	}
	return b
}

// Presente renueva la silla de la cuenta que firma la transacción: aquí la clave debe ser la del puesto,
// que necesita un poco de ETH (Cliente.RellenarComision). Sin silla, solo apunta que acepta que la nombren.
func (o *ordenesComunes) Presente(ctx context.Context) (string, error) {
	return o.b.mandar(ctx, cLiquidador, "presente")
}

var errSilla = errors.New("ese puesto no existe: van del 0 al 8")

// Aspirar pide una silla (0 a 8) callada o caducada para la cuenta que firma la transacción.
func (o *ordenesComunes) Aspirar(ctx context.Context, silla int) (string, error) {
	if silla < 0 || silla > 8 {
		return "", errSilla
	}
	return o.b.mandar(ctx, cLiquidador, "aspirar", big.NewInt(int64(silla)))
}

// Ocupar sienta a quien pidió la silla hace 7 DIA o más. Lo puede enviar cualquiera.
func (o *ordenesComunes) Ocupar(ctx context.Context, silla int) (string, error) {
	if silla < 0 || silla > 8 {
		return "", errSilla
	}
	return o.b.mandar(ctx, cLiquidador, "ocupar", big.NewInt(int64(silla)))
}

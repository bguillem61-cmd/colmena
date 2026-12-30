package cadena

// Los contratos rechazan con nombres cortos. Aquí se convierten en frases que cualquiera entiende.

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/crypto"
)

// Errores de los contratos que otras piezas pueden necesitar distinguir con errors.Is.
var (
	ErrSoloLectura       = errors.New("esta conexión es solo de lectura: falta una cartera de servicio con la que pagar la comisión")
	ErrNadaPendiente     = errors.New("no hay ningún informe pendiente")
	ErrVentanaAbierta    = errors.New("todavía no ha terminado el plazo para vetar el informe")
	ErrAutorizacionUsada = errors.New("esa autorización ya se ha usado: el envío ya está hecho")
	ErrEnsayoTerminado   = errors.New("el ensayo ha terminado: esta moneda de prueba ya no se mueve ni se crea")
	ErrEnsayoSinEnvios   = errors.New("es una moneda de ensayo sin valor: no se puede enviar a otras personas, solo usarla en la IA")
	ErrCerrada           = errors.New("la moneda está cerrada: se puede ganar, guardar y usar en la IA, pero no enviar a otra persona")
	ErrNoSePuedeAbrir    = errors.New("la apertura de la moneda ya no se puede adelantar: está anunciada, ha llegado o llega sola en menos de 7 días del contrato")
	ErrSinSaldo          = errors.New("no hay monedas suficientes en esa cuenta")
)

// Rechazo: el contrato no acepta la operación. Nombre es el del error dentro del contrato.
type Rechazo struct {
	Nombre string
	Args   []any
	Datos  []byte
	Tx     string // si la transacción llegó a entrar en la cadena y falló allí
	texto  string
	causa  error
}

func (r *Rechazo) Error() string {
	if r.Tx != "" {
		return r.texto + " (transacción " + r.Tx + ")"
	}
	return r.texto
}

func (r *Rechazo) Unwrap() error { return r.causa }

// frases explica cada error de los contratos. causa es el error que otras piezas pueden distinguir.
type frase struct {
	texto string
	causa error
}

var frases = map[string]frase{
	// Liquidador
	"NadaPendiente":       {causa: ErrNadaPendiente},
	"VentanaAbierta":      {causa: ErrVentanaAbierta},
	"HayPendiente":        {texto: "ya hay otro informe pendiente: hay que esperar a que se finalice o se vete"},
	"EpocaSinMadurar":     {texto: "todavía es pronto para cerrar las cuentas de esa época"},
	"EpocaInvalida":       {texto: "esa época ya se pagó o todavía no ha terminado"},
	"RaizVacia":           {texto: "el informe no trae la lista de pagos"},
	"CantidadInvalida":    {texto: "la cantidad de monedas nuevas no está dentro de lo permitido para esa época"},
	"UsoExcesivo":         {texto: "el informe reparte más monedas de uso de las que hay recargadas"},
	"SinVetoPrevio":       {texto: "la confirmación con ocho firmas solo se admite después de un veto"},
	"NoSePuedeVetar":      {texto: "lleva ocho firmas después de un veto y ya no se puede vetar"},
	"SonNueveFirmas":      {texto: "deben ir nueve huecos de firma, uno por puesto"},
	"FirmaInvalida":       {texto: "una de las firmas no es válida"},
	"FaltanFirmas":        {texto: "faltan firmas de los puestos"},
	"FirmasCaducadas":     {texto: "las firmas de esa propuesta ya han caducado: hay que volver a firmarla con otra fecha"},
	"PlazoExcesivo":       {texto: "esa propuesta caduca demasiado tarde: sus firmas solo se pueden entregar en sus últimos 60 días del contrato"},
	"CuentasDesordenadas": {texto: "las firmas deben ir por orden de dirección, sin repetir, y después de las que ya entregó esa cuenta"},
	"SalUsada":            {texto: "esa propuesta ya se usó antes"},
	"AccionDesconocida":   {texto: "no existe esa propuesta del Fondo"},
	"SillaInexistente":    {texto: "ese puesto no existe: van del 0 al 8"},
	"SillaOcupada":        {texto: "ese puesto no está libre: su dueño sigue activo y en plazo"},
	"SillaPorMerito":      {texto: "ese puesto se ganó con trabajo y no se puede cambiar a mano"},
	"OtroTitular":         {texto: "ese puesto ya tiene otro titular"},
	"DemasiadoPronto":     {texto: "todavía no ha pasado el plazo necesario"},
	"YaSentado":           {texto: "esa cuenta ya ocupa un puesto"},
	"YaAspira":            {texto: "esa cuenta ya ha pedido otro puesto"},
	"MeritoInsuficiente":  {texto: "esa cuenta todavía no ha trabajado bastante para ese puesto"},
	"SinConsentimiento":   {texto: "esa cuenta no ha aceptado que la nombren: antes debe enviar «presente», como mucho 60 días del contrato antes"},
	"SinAspirante":        {texto: "nadie ha pedido ese puesto en los últimos 14 días del contrato, o su dueño ha vuelto"},
	"EmpresaInvalida":     {texto: "falta la cuenta de la empresa"},
	"DiaInvalido":         {texto: "la duración del día no puede ser cero"},
	"GenesisInvalido":     {texto: "la fecha de inicio debe estar entre ahora y 60 días del contrato"},
	"FinInvalido":         {texto: "la fecha final debe ser posterior a la de inicio"},
	"AperturaInvalida":    {texto: "la fecha en que se abre la moneda debe estar entre la de inicio y 365 días del contrato después; un ensayo no tiene ninguna"},
	"AsientoInvalido":     {texto: "los nueve puestos deben tener cuentas distintas y no vacías"},
	// Moneda
	"NoAutorizado":            {texto: "esa cuenta no puede hacer esa operación"},
	"EnsayoTerminado":         {causa: ErrEnsayoTerminado},
	"TodaviaCerrada":          {causa: ErrCerrada},
	"NoSePuedeAbrir":          {causa: ErrNoSePuedeAbrir},
	"PermisoProhibido":        {texto: "no se puede dar permiso a otros sobre esas monedas"},
	"AutorizacionFueraDeHora": {texto: "la autorización ha caducado o todavía no vale; haz otra nueva"},
	"AutorizacionUsada":       {causa: ErrAutorizacionUsada},
	// Caja, Boveda, Fondo y Registro
	"EpocaRepetida":       {texto: "esa época ya está pagada"},
	"FondosInsuficientes": {texto: "la Caja no tiene monedas para pagar ese informe"},
	"PruebaInvalida":      {texto: "uno de los cobros no coincide con las cuentas publicadas"},
	"NadaQueLiberar":      {texto: "todavía no hay monedas que hayan cumplido su plazo"},
	"PlazoFijo":           {texto: "el plazo del Fondo no se puede cambiar"},
	"AccionCaducada":      {texto: "esa propuesta del Fondo ha caducado: hay que volver a anunciarla"},
	"SinLotes":            {texto: "las propuestas del Fondo se ejecutan de una en una"},
	"ClaveVacia":          {texto: "falta la clave del anuncio"},
	"DominioInvalido":     {texto: "el nombre del servidor no es válido: usa un nombre como red.ejemplo, sin números de internet"},
	"SinAnuncio":          {texto: "esa cuenta no tiene ningún anuncio"},
	"YaAprobado":          {texto: "eso ya está aprobado y no cambia nunca: una versión nueva necesita otro número"},
	// Biblioteca de los contratos
	"ERC20InsufficientBalance":   {causa: ErrSinSaldo},
	"ERC20InsufficientAllowance": {texto: "no hay permiso para mover tantas monedas"},
	"ERC20InvalidReceiver":       {texto: "no se puede enviar a la dirección vacía"},
	"ERC20InvalidSender":         {texto: "la cuenta de origen no es válida"},
}

var erroresPorSelector = sync.OnceValue(func() map[[4]byte]abi.Error {
	m := map[[4]byte]abi.Error{}
	d, err := descripciones()
	if err != nil {
		return m
	}
	for _, n := range todos {
		for _, e := range d[n].Errors {
			m[[4]byte(e.ID[:4])] = e
		}
	}
	return m
})

var panico = [4]byte(crypto.Keccak256([]byte("Panic(uint256)"))[:4])

// nuevoRechazo entiende los datos con los que falla un contrato.
func nuevoRechazo(datos []byte) *Rechazo {
	r := &Rechazo{Datos: datos}
	if len(datos) < 4 {
		r.texto = "el contrato no acepta la operación y no dice por qué"
		return r
	}
	if s, err := abi.UnpackRevert(datos); err == nil {
		if [4]byte(datos[:4]) == panico {
			r.Nombre, r.texto = "Panic", "las cuentas no cuadran dentro del contrato: "+corto(s)
			if len(datos) == 36 && datos[35] == 0x11 {
				r.texto = "las cantidades no cuadran: se intenta sacar más de lo que hay"
			}
			return r
		}
		r.Nombre, r.texto = "Error", "el contrato no acepta la operación: "+corto(s)
		return r
	}
	e, ok := erroresPorSelector()[[4]byte(datos[:4])]
	if !ok {
		r.Nombre = fmt.Sprintf("0x%x", datos[:4])
		r.texto = "el contrato no acepta la operación (código " + r.Nombre + ")"
		return r
	}
	r.Nombre = e.Name
	if v, err := e.Inputs.Unpack(datos[4:]); err == nil {
		r.Args = v
	}
	f, ok := frases[e.Name]
	switch {
	case !ok:
		r.texto = "el contrato no acepta la operación: " + e.Name
		if len(r.Args) > 0 {
			r.texto += fmt.Sprint(" ", r.Args)
		}
	case f.texto == "":
		r.texto, r.causa = f.causa.Error(), f.causa
	default:
		r.texto, r.causa = f.texto, f.causa
	}
	if d := detalle(r.Nombre, r.Args); d != "" {
		r.texto += " (" + d + ")"
	}
	return r
}

// detalle añade los datos del error solo cuando ayudan a entenderlo.
func detalle(nombre string, a []any) string {
	n := func(i int) string { return fmt.Sprint(a[i]) }
	puesto := func(i int) string {
		if v, ok := a[i].(*big.Int); ok {
			return new(big.Int).Add(v, big.NewInt(1)).String()
		}
		return n(i)
	}
	monedas := func(i int) string {
		v, _ := a[i].(*big.Int)
		return Unidades(v, 4)
	}
	switch {
	case nombre == "FaltanFirmas" && len(a) == 2:
		return "hay " + n(0) + " y hacen falta " + n(1)
	case nombre == "FirmaInvalida" && len(a) == 1:
		return "la del puesto " + puesto(0)
	case nombre == "PruebaInvalida" && len(a) == 1:
		return "el número " + puesto(0) + " de la lista"
	case nombre == "ERC20InsufficientBalance" && len(a) == 3:
		return "tiene " + monedas(1) + " y hacen falta " + monedas(2)
	}
	return ""
}

// rechazar crea el mismo error que daría el contrato, con sus mismos bytes. Lo usa Memoria.
func rechazar(contrato, nombre string, args ...any) error {
	d, err := descripcion(contrato)
	if err != nil {
		return err
	}
	e, ok := d.Errors[nombre]
	if !ok {
		return fmt.Errorf("el contrato %s no tiene el error %s", contrato, nombre)
	}
	b, err := e.Inputs.Pack(args...)
	if err != nil {
		return fmt.Errorf("error %s mal construido: %w", nombre, err)
	}
	return nuevoRechazo(append(append([]byte(nil), e.ID[:4]...), b...))
}

// EsRechazo dice si el error viene del contrato y con qué nombre.
func EsRechazo(err error) (*Rechazo, bool) {
	var r *Rechazo
	return r, errors.As(err, &r)
}

// ErrSinConfirmar: la transacción salió pero no sabemos si ha entrado. Puede entrar más tarde.
type ErrSinConfirmar struct {
	Tx     []string
	Espera time.Duration
	Causa  error
}

func (e *ErrSinConfirmar) Error() string {
	s := fmt.Sprintf("la transacción %s se ha enviado pero no se ha confirmado en %s: puede entrar todavía, compruébalo antes de repetir la orden",
		strings.Join(e.Tx, " o "), e.Espera.Round(time.Second))
	if e.Causa != nil {
		s += " (" + corto(e.Causa.Error()) + ")"
	}
	return s
}

func (e *ErrSinConfirmar) Unwrap() error { return e.Causa }

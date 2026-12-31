package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// foto es lo que dice la cadena en un momento.
type foto struct {
	ahora   int64
	proxima uint32
	pend    cadena.Pendiente
}

func (a *Asiento) mirarCadena(ctx context.Context) (f foto, err error) {
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	if f.ahora, err = a.c.Cadena.Ahora(c); err != nil {
		return f, err
	}
	if f.proxima, err = a.c.Cadena.ProximaEpoca(c); err != nil {
		return f, err
	}
	f.pend, err = a.c.Cadena.Pendiente(c)
	return f, err
}

// cerrados lee los objetos con esos ids. faltan son los que aquí no están o no son finales.
func (a *Asiento) cerrados(ids []string) (l []libro.Cerrado, faltan []string, err error) {
	regs, err := a.alm.registros(ids)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range ids {
		if g := regs[id]; g != nil && g.Final {
			// Se vuelve a mirar: puede que después de guardarlo se supiera que un puesto había cambiado de manos.
			if ms, ok := a.r.MsFinal(g.O, a.alm.acuses(g)); ok {
				l = append(l, libro.Cerrado{O: g.O, Ms: ms})
				continue
			}
		}
		faltan = append(faltan, id)
	}
	return l, faltan, nil
}

// misFinales de una época: los de sus turnos más las altas que valen en ella.
func (a *Asiento) misFinales(e uint32) ([]string, error) {
	ids, _ := a.alm.lista(bFinales, e, 0, 1<<31-1)
	a.altasMu.RLock()
	for _, o := range a.r.DeEpoca(a.altas, e) {
		ids = append(ids, o.ID)
	}
	a.altasMu.RUnlock()
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// misCerrados lee los finales de una época y devuelve también la lista que iría en una propuesta.
func (a *Asiento) misCerrados(e uint32) ([]libro.Cerrado, []string, error) {
	ids, err := a.misFinales(e)
	if err != nil {
		return nil, nil, err
	}
	l, _, err := a.cerrados(ids)
	if err != nil {
		return nil, nil, err
	}
	return l, a.r.Lista(e, l), nil
}

// calcular rehace las cuentas de una época con unos finales concretos, con lo que cada cuenta había recargado según cargados y con lo
// que se enseñó, ya comprobado. El presupuesto se lee en la cadena; todo lo demás sale de mensajes firmados.
func (a *Asiento) calcular(ctx context.Context, e uint32, l []libro.Cerrado, cargados []tipos.Cargado, ensenado *libro.Ensenanza) (*libro.Cuentas, error) {
	if a.c.Cadena == nil {
		return nil, errors.New("este puesto no tiene conexión con la cadena")
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	// Qué acuses valen depende de quién ocupaba cada puesto: todos usan una historia que llega al menos al
	// final de la espera de esta época. Antes de esa hora las cuentas son solo una estimación.
	ahora, err := a.c.Cadena.Ahora(c)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la hora de la cadena: %w", err)
	}
	if err := a.sil.AlMenos(c, min(ahora, a.r.Madura(e))); err != nil {
		return nil, err
	}
	// Lo mismo con qué modelo tocaba en cada turno: con uno sin saber, las cuentas saldrían mal y parecerían buenas.
	if err := a.c.Vigencias.AlMenos(ctx, a.r.UltimoTurno(e, ahora)); err != nil {
		return nil, err
	}
	pres, err := a.c.Cadena.Presupuesto(c, e)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer el presupuesto de la época: %w", err)
	}
	abierta, err := a.c.Cadena.AbiertaEn(c, a.r.FinEpoca(e))
	if err != nil {
		return nil, fmt.Errorf("no puedo leer si la moneda estaba abierta al terminar la época: %w", err)
	}
	antes, err := a.puntosDe(ctx, int64(e)-1)
	if err != nil {
		return nil, err
	}
	cargado, credito, err := a.creditos(e, cargados)
	if err != nil {
		return nil, err
	}
	h, err := a.historia(ctx, e)
	if err != nil {
		return nil, err
	}
	en := libro.Entrada{Epoca: e, Finales: l, Referencia: h, UAnterior: antes, Presupuesto: pres, Abierta: abierta, Credito: credito, Cargado: cargado, Ensenanza: ensenado}
	k, err := a.cuentas(ctx, en)
	if err != nil {
		return nil, err
	}
	if e > 0 && antes == 0 { // si nadie tiene las cuentas de la anterior y esta ya está pagada, sus puntos salen de lo que se creó
		if s, _, err := a.alm.epoca(e - 1); err != nil {
			return nil, err
		} else if s.Estado == ePagada && s.Datos == "" {
			c, fin := context.WithTimeout(ctx, a.t.Peticion)
			defer fin()
			creado, err := a.c.Cadena.Creado(c, e)
			if err != nil {
				return nil, fmt.Errorf("no puedo leer lo que se creó en la época: %w", err)
			}
			if en.UAnterior = a.r.PuntosAntes(k, creado); en.UAnterior > 0 {
				if k, err = a.cuentas(ctx, en); err != nil {
					return nil, err
				}
			}
		}
	}
	return k, a.cuadra(ctx, k)
}

// cuadra comprueba que los pagos suman justo lo que va a apartar la Caja, que no puede saberlo: si sumaran más, los
// últimos no cobrarían nunca.
func (a *Asiento) cuadra(ctx context.Context, k *libro.Cuentas) error {
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	quema, err := a.c.Cadena.QuemaDe(c, k.Epoca, k.Uso)
	if err != nil {
		return fmt.Errorf("no puedo leer cuánto se destruye de lo gastado: %w", err)
	}
	bote := new(big.Int).Mul(k.Unidades, big.NewInt(17))
	bote.Add(bote, k.Uso).Sub(bote, quema)
	for _, p := range k.Pagos {
		bote.Sub(bote, p.Nuevas).Sub(bote, p.Uso)
	}
	if bote.Sign() != 0 {
		return fmt.Errorf("los pagos de la época %d no suman lo que apartaría la Caja: sobran %s", k.Epoca, bote)
	}
	return nil
}

// mias son las cuentas tal como saldrían ahora mismo en este puesto, y de qué salen: lo que iría en una propuesta.
type mias struct {
	*libro.Cuentas
	ids      []string
	cargados []tipos.Cargado
	ensenado *tipos.Ensenado
	sinElla  error // por qué no se sabe qué aspirante cobraría; nil si se sabe
}

// calcularMias las hace sin mirar qué aspirante cobra si se dice sinElla.
func (a *Asiento) calcularMias(ctx context.Context, e uint32, sinElla ...bool) (m mias, err error) {
	l, ids, err := a.misCerrados(e)
	if err != nil {
		return m, err
	}
	m.ids = ids
	if m.cargados, err = a.leerCargados(ctx, e, l); err != nil {
		return m, err
	}
	x, err := a.miEnsenado(ctx, e, sinElla...)
	if err != nil {
		return m, err
	}
	m.ensenado, m.sinElla = x.propone(), x.ella.falta
	m.Cuentas, err = a.calcular(ctx, e, l, m.cargados, x.ensenanza())
	return m, err
}

// leerCargados lee en la cadena lo recargado por cada cuenta con vales finales en la época. Quien propone
// lo escribe en la propuesta: puede cambiar en cualquier momento y todos deben usar el mismo número.
func (a *Asiento) leerCargados(ctx context.Context, e uint32, l []libro.Cerrado) ([]tipos.Cargado, error) {
	var r []tipos.Cargado
	for _, d := range a.r.Pagadores(e, l) {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		v, err := a.c.Cadena.Cargado(c, d)
		fin()
		if err != nil {
			return nil, fmt.Errorf("no puedo leer lo recargado por una cuenta: %w", err)
		}
		r = append(r, tipos.Cargado{Cuenta: texto(d), Cargado: v.String()})
	}
	return r, nil
}

// revisarCargados exige una línea por cada cuenta con vales, en orden, y un número posible: no más de lo
// que dice ahora la cadena ni menos de lo que este puesto ya sabía antes de que la época madurara. Quien
// propone lee la cadena después: una recarga posterior no hace falsas sus cuentas.
func (a *Asiento) revisarCargados(ctx context.Context, e uint32, l []libro.Cerrado, g []tipos.Cargado) error {
	quien := a.r.Pagadores(e, l)
	if len(quien) != len(g) {
		return no(http.StatusConflict, "cargados", "La propuesta debe decir lo recargado por %d cuentas y trae %d.", len(quien), len(g))
	}
	for i, d := range quien {
		n, ok := new(big.Int).SetString(g[i].Cargado, 10)
		if g[i].Cuenta != texto(d) || !ok || n.Sign() < 0 || n.String() != g[i].Cargado {
			return no(http.StatusConflict, "cargados", "La lista de lo recargado no está bien escrita.")
		}
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		hoy, err := a.c.Cadena.Cargado(c, d)
		fin()
		if err != nil {
			return no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no consigue leer la cadena.")
		}
		if n.Cmp(hoy) > 0 || n.Cmp(a.sabido(d, e)) < 0 {
			return no(http.StatusConflict, "cargados", "La propuesta dice que %s había recargado %s, y no cuadra con la cadena.", g[i].Cuenta, n)
		}
	}
	return nil
}

// creditos da lo recargado por cada cuenta y lo que le queda tras restar lo gastado en épocas ya pagadas.
func (a *Asiento) creditos(e uint32, g []tipos.Cargado) (cargado, credito func(common.Address) *big.Int, err error) {
	m, q := map[common.Address]*big.Int{}, map[common.Address]*big.Int{}
	for _, x := range g {
		n, ok := new(big.Int).SetString(x.Cargado, 10)
		if !ok {
			return nil, nil, errors.New("cantidad recargada ilegible")
		}
		d := common.HexToAddress(x.Cuenta)
		m[d], q[d] = n, new(big.Int).Sub(n, a.alm.usadoAntes(d, e))
	}
	return func(d common.Address) *big.Int { return m[d] }, func(d common.Address) *big.Int { return q[d] }, nil
}

// pesado: en todo el programa se hacen unas solas cuentas a la vez. Con cien mil recibos es lo que más
// memoria pide, y un servidor lleva varios puestos.
var pesado sync.Mutex

func (a *Asiento) cuentas(ctx context.Context, en libro.Entrada) (k *libro.Cuentas, err error) {
	if len(en.Finales) > 0 {
		if err := a.azarDeEpoca(ctx, en.Epoca); err != nil {
			return nil, fmt.Errorf("sin azar público no se pueden hacer las cuentas: %w", err)
		}
	}
	pesado.Lock()
	defer pesado.Unlock()
	err = a.reunirAzar(ctx, func(azar func(uint64) ([32]byte, bool)) error {
		en.Azar = azar
		k, err = a.r.Cerrar(en)
		return err
	})
	return k, err
}

// puntosDe da los puntos con los que se pagó una época, que deciden el divisor de la siguiente. 0 si no se pagó.
func (a *Asiento) puntosDe(ctx context.Context, e int64) (int64, error) {
	if e < 0 {
		return 0, nil
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	raiz, err := a.c.Cadena.Raiz(c, uint32(e))
	fin()
	if err != nil || raiz == ([32]byte{}) {
		return 0, err
	}
	s, _, err := a.alm.epoca(uint32(e))
	if err != nil {
		return 0, err
	}
	if s.Estado != ePagada { // también lo que se gastó en ella cuenta para la siguiente
		if err := a.apuntarPagada(ctx, uint32(e)); err != nil {
			return 0, err
		}
	}
	r, err := a.cuentasPagadas(ctx, uint32(e))
	if errors.Is(err, errPerdidas) {
		return 0, nil
	} else if err != nil {
		return 0, fmt.Errorf("no consigo las cuentas de la época %d: %w", e, err)
	}
	return r.Puntos, nil
}

func informeDe(k *libro.Cuentas, firme bool) cadena.Informe {
	return cadena.Informe{Epoca: k.Epoca, U: k.Unidades, Uso: k.Uso, Raiz: k.Raiz, Datos: k.Datos, Firme: firme}
}

func mismo(i cadena.Informe, k *libro.Cuentas) bool {
	return k.HayInforme() && i.Epoca == k.Epoca && i.U.Cmp(k.Unidades) == 0 && i.Uso.Cmp(k.Uso) == 0 && i.Raiz == k.Raiz && i.Datos == k.Datos
}

// resumenInforme es lo que se firma. Se calcula aquí y se compara con lo que dice la cadena: un punto
// de acceso que mienta no puede hacer que este puesto firme otra cosa.
func (a *Asiento) resumenInforme(ctx context.Context, i cadena.Informe) ([32]byte, error) {
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	v, err := a.c.Cadena.Vetos(c, i.Epoca)
	if err != nil {
		return [32]byte{}, err
	}
	r, err := cadena.ResumenDeInforme(a.c.Red.CadenaID, a.r.Liquidador, i, v)
	if err != nil {
		return r, err
	}
	s, err := a.c.Cadena.ResumenInforme(c, i)
	if err != nil {
		return r, err
	}
	if r != s {
		return [32]byte{}, cadena.ErrResumen
	}
	return r, nil
}

// intento que corre ahora para cerrar una época: cada cierto tiempo le toca a otro puesto.
func (a *Asiento) intento(e uint32, ahora int64) uint32 {
	d := time.Duration(ahora-a.r.CuentasDesde(e)) * time.Second
	return uint32(max(d, 0) / a.t.Intento)
}

func proponente(e, intento uint32) int { return int((uint64(e) + uint64(intento)) % tipos.NumPuestos) }

// cola es lo que a este puesto le queda por cerrar.
type cola struct {
	e        uint32 // la época que toca
	hay      bool
	atascada int64  // la más antigua con trabajo que otros no dejan pagar, tras insistir 60 DIA; -1 = ninguna
	duda     uint32 // solo con un error: la época de la que no se sabe si toca. De las anteriores, sí
}

// antes dice si hay otra que cerrar primero. La atascada no cuenta: ya se ha insistido en ella.
func (q cola) antes(e uint32) bool { return q.hay && q.e < e && int64(q.e) != q.atascada }

// tapa dice si cerrar esa época sin pagar a nadie taparía un bloqueo. Tres puestos podrían vetar todas las que tienen trabajo y
// dejar pasar las vacías. Cada una cuenta como pagada: retrasa los 240 DIA y sube las semanas que hay que haber cobrado para
// pedir un puesto caducado, así que solo podría echarlos la mayoría del trabajo, desde el DIA 548 y si lleva ya
// esas semanas.
func (q cola) tapa(e uint32) bool { return q.atascada >= 0 && q.atascada < int64(e) }

// siguiente busca la primera época que toca cerrar. Tras insistir 60 DIA en una, pasa a la siguiente. Si no salen sus cuentas, o no
// cobra nadie, la da por perdida. Si hay a quien pagar y son otros los que no dejan, no: vuelve a ella cuando no queda otra cosa.
func (a *Asiento) siguiente(ctx context.Context, f foto) (cola, error) {
	q := cola{atascada: -1}
	for q.e = f.proxima; f.ahora >= a.r.CuentasDesde(q.e); q.e++ {
		q.duda = q.e
		s, _, err := a.alm.epoca(q.e)
		if err != nil {
			return q, err
		}
		if s.Estado == eSinInforme || s.Estado == eSaltada {
			continue
		}
		hay, paga := true, !s.Minimo
		if s.Estado == "" {
			hay, paga, err = a.evaluar(ctx, q.e)
		}
		if err != nil && q.atascada >= 0 { // se insiste en la atascada; de esta no se cuentan intentos, así que manda el calendario
			if f.ahora <= a.r.CuentasDesde(q.e)+a.t.Saltar*a.c.Red.Perfil.Dia {
				q.e, q.hay = uint32(q.atascada), true
				return q, err
			}
			if err := a.sinEsperar(q.e, s); err != nil {
				return q, err
			}
			continue
		}
		// Cuentan los intentos de este puesto y no el calendario: tras un apagón largo, o con muchas en cola, no se
		// salta ninguna sin haber insistido.
		insistido := s.Manos == a.r.Sillas().Numero() && time.Duration(s.Intentos)*a.t.Intento > a.dias(a.t.Saltar) && f.ahora >= a.r.CuentasDesde(q.e+1)
		switch {
		case err != nil && !insistido:
			return q, err
		case err == nil && !hay:
			continue
		case err == nil && paga && insistido:
			if q.atascada < 0 {
				q.atascada = int64(q.e)
			}
			if err := a.sinEsperar(q.e, s); err != nil {
				return q, err
			}
			continue
		case insistido:
			a.reg.Error("una época se da por perdida", "epoca", q.e, "motivo", err)
			if err := a.alm.cambiarEpoca(q.e, func(s *estadoEpoca) {
				s.Estado, s.Ms, s.Motivo = eSaltada, a.ahora().UnixMilli(), "no se pudo cerrar a tiempo"
			}); err != nil {
				return q, err
			}
			continue
		case !paga && q.tapa(q.e) && !a.c.CerrarVacias:
			continue
		}
		q.hay = true
		return q, nil
	}
	if q.atascada >= 0 {
		q.e, q.hay = uint32(q.atascada), true
	}
	return q, nil
}

// sinEsperar apunta que ya no se espera a una época para saber quién repasa.
func (a *Asiento) sinEsperar(e uint32, s estadoEpoca) error {
	if s.SinEsperar {
		return nil
	}
	a.reg.Error("no consigo cerrar una época: paso a la siguiente y volveré a ella", "epoca", e, "vetos", s.Vetos)
	return a.alm.cambiarEpoca(e, func(s *estadoEpoca) { s.SinEsperar = true })
}

// avisarAtasco dice lo que hace falta que sepa una persona. Sale en el registro, en el estado del puesto y en «ensayo.py mirar».
func (a *Asiento) avisarAtasco(q cola) error {
	if q.atascada < 0 {
		a.resuelto("atasco")
		return nil
	}
	s, _, err := a.alm.epoca(uint32(q.atascada))
	if err != nil {
		return err
	}
	por, sigue := "no se juntan seis firmas", "No cierro ninguna semana posterior sin trabajo: contaría como pagada, y así no se podría ocupar el puesto de quien lo impide cuando caduque. "+
		"Desde el DIA 548 también puede cambiarlo la mayoría del trabajo: red silla rescate. Si no es a propósito y hay que seguir, lo decide una persona con --cerrar-vacias"
	if s.Vetos > 0 {
		por = fmt.Sprintf("la han vetado %d veces", s.Vetos)
	}
	if a.c.CerrarVacias {
		sigue = "Aun así cierro las semanas sin trabajo, porque se ha arrancado con --cerrar-vacias: mientras se haga, solo la mayoría del trabajo podrá cambiar a quien lo impide (red silla rescate), y solo si lleva cobradas las semanas que se piden"
	}
	a.problema("atasco", fmt.Sprintf("la época %d tiene trabajo y no se consigue pagar: %s. %s", q.atascada, por, sigue), nil)
	return nil
}

func (a *Asiento) dias(n int64) time.Duration {
	return time.Duration(n*a.c.Red.Perfil.Dia) * time.Second
}

// diasDatos: DIA que se espera a que contesten los nueve puestos antes de cerrar una época sin pagar a nadie. Después
// bastan seis.
const diasDatos = 7

// nadieCobra dice si ya se puede asegurar que en una época no cobra nadie. Cerrarla así es para siempre: hace falta haber
// comparado lo de aquí con lo que guardan los demás, y que no se acabe de saber que la red ha cambiado de manos, porque
// entonces sus trabajos se están volviendo a entregar. contestan son los otros puestos con los que se ha comparado.
func (a *Asiento) nadieCobra(e uint32, contestan int) error {
	pasados, hacenFalta := time.Duration(a.ahora().Unix()-a.r.CuentasDesde(e))*time.Second, tipos.NumPuestos
	if pasados >= a.dias(diasDatos) {
		hacenFalta = tipos.Quorum
	}
	switch {
	case pasados < 0:
		return fmt.Errorf("la red acaba de cambiar de manos: la época %d espera a que se vuelvan a entregar sus trabajos", e)
	case contestan+1 < hacenFalta:
		return fmt.Errorf("en la época %d parece que no cobra nadie, pero solo contestan %d puestos y puede que falten datos", e, contestan+1)
	}
	return nil
}

// evaluar hace por primera vez las cuentas de una época madura, tras copiar lo que tengan los demás. Dice si tiene informe y si en
// ella cobra alguien. Lo que no tiene informe queda apuntado.
func (a *Asiento) evaluar(ctx context.Context, e uint32) (hay, paga bool, err error) {
	a.evalMu.Lock()
	defer a.evalMu.Unlock()
	if paga, hay = a.evaluada[e]; hay {
		return hay, paga, nil
	}
	if a.sinDatos.err != nil && a.sinDatos.epoca == e && a.ahora().Before(a.sinDatos.hasta) {
		return false, false, a.sinDatos.err
	}
	contestan := a.copiarEpoca(ctx, e)
	k, err := a.calcularMias(ctx, e)
	if err != nil {
		return false, false, err
	}
	if k.Motivo != "" {
		if err := a.nadieCobra(e, contestan); err != nil { // puede durar días: no se repite en cada vuelta
			a.sinDatos.epoca, a.sinDatos.err, a.sinDatos.hasta = e, err, a.ahora().Add(a.t.Intento)
			return false, false, err
		}
		a.reg.Info("época en la que no cobra nadie", "epoca", e, "motivo", k.Motivo, "puntos", k.Puntos)
		if err := a.alm.cambiarEpoca(e, func(s *estadoEpoca) { s.SinEsperar = true }); err != nil {
			return false, false, err
		}
	}
	if !k.HayInforme() {
		return false, false, a.apuntar(k.Cuentas, eSinInforme)
	}
	if a.evaluada == nil {
		a.evaluada = map[uint32]bool{}
	}
	a.evaluada[e] = k.Motivo == ""
	return true, a.evaluada[e], nil
}

// apuntar guarda el resultado de una época y el texto de sus cuentas.
func (a *Asiento) apuntar(k *libro.Cuentas, estado string) error {
	if err := a.alm.ponerTexto(k.Epoca, k.Datos, k.Resumen); err != nil {
		return err
	}
	tareas := 0
	for _, f := range k.Filas {
		if f.Tipo == tipos.TRecibo && f.PorQueCero == "" {
			tareas += f.Tareas
		}
	}
	return a.alm.cambiarEpoca(k.Epoca, func(s *estadoEpoca) {
		if s.Estado != estado {
			s.Ms = a.ahora().UnixMilli()
		}
		s.Estado, s.Puntos, s.Motivo, s.Tareas, s.Comprobado = estado, k.Puntos, k.Motivo, tareas, k.Comprobado
		s.Datos, s.U, s.Cuentas = hex.EncodeToString(k.Datos[:]), k.Unidades.String(), len(k.Pagos)
		s.Ensenar = deEnsenar(k.Ensenado, k.Aspirante)
	})
}

// cerrar propone las cuentas de la siguiente época si es mi turno.
func (a *Asiento) cerrar(ctx context.Context, f foto) error {
	if f.pend.Hay && f.ahora <= f.pend.FinVentana+30*a.c.Red.Perfil.Dia {
		return nil // un informe a la vez
	}
	if a.acabado(f.ahora) {
		return nil
	}
	q, err := a.siguiente(ctx, f)
	if e := a.avisarAtasco(q); e != nil {
		return e
	}
	if err == nil && !q.hay {
		return nil
	}
	e := q.e
	k := a.intento(e, f.ahora)
	if a.propuse[0] != e+1 || a.propuse[1] != k { // uno más, aunque ni siquiera se puedan hacer sus cuentas
		a.propuse = [3]uint32{e + 1, k, 0}
		// Si un puesto ha cambiado de manos se cuenta otra vez desde cero: puede que ya no esté quien no dejaba pagar, y así se
		// vuelve a empezar por la más antigua. Si se pagara antes una posterior, esa ya no se podría pagar.
		if err := a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
			if n := a.r.Sillas().Numero(); s.Manos != n {
				s.Manos, s.Intentos = n, 0
			}
			s.Intentos++
		}); err != nil {
			return err
		}
	}
	if !q.hay || proponente(e, k) != a.yo || a.propuse[2] >= 3 {
		return err // no me toca, o en este intento ya he hecho lo que podía
	}
	a.propuse[2]++
	return errors.Join(err, a.proponer(ctx, e, k))
}

// acabado dice si un ensayo termina antes de que dé tiempo a pagar otra época.
func (a *Asiento) acabado(ahora int64) bool {
	fin := a.c.Red.Contratos.Fin
	return fin != 0 && ahora+libro.DiasVentana*a.c.Red.Perfil.Dia >= fin
}

func (a *Asiento) proponer(ctx context.Context, e, k uint32) error {
	a.reg.Info("me toca proponer las cuentas", "epoca", e, "intento", k)
	contestan := a.copiarEpoca(ctx, e)
	vetos, err := a.c.Cadena.Vetos(ctx, e)
	if err != nil {
		return err
	}
	var esperar time.Time // vetada y sin las ocho firmas que lo impiden, publicarla solo gasta comisión: un DIA más tras cada veto, hasta siete
	if err := a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
		if s.Vetos != vetos {
			s.Vetos, s.VetoMs = vetos, a.ahora().UnixMilli()
		}
		esperar = time.UnixMilli(s.VetoMs).Add(a.dias(int64(min(vetos, 7))))
	}); err != nil {
		return err
	}
	var motivos []string
	sinElla := false
	for vuelta := range 3 {
		c, err := a.calcularMias(ctx, e, sinElla)
		if err != nil {
			return err
		}
		if c.Motivo != "" {
			if err := a.nadieCobra(e, contestan); err != nil {
				return err
			}
		}
		if !c.HayInforme() {
			return a.apuntar(c.Cuentas, eSinInforme)
		}
		s, err := sobre.Cerrar(a.c.Clave, tipos.TPropuesta, tipos.Propuesta{V: 1, Red: a.r.TextoRed(), Epoca: e, Intento: k, Finales: c.ids, Cargados: c.cargados, Ensenado: c.ensenado,
			U: c.Unidades.String(), Uso: c.Uso.String(), Raiz: hex.EncodeToString(c.Raiz[:]), Datos: hex.EncodeToString(c.Datos[:])})
		if err != nil {
			return err
		}
		if err := a.recordarPropuesta(c.Cuentas, s); err != nil {
			return err
		}
		inf := informeDe(c.Cuentas, false)
		firmas, faltan, porque, err := a.reunirFirmas(ctx, s, inf)
		if err != nil {
			return err
		}
		// Tras un veto, con ocho firmas de confirmación el informe ya no se puede volver a frenar.
		if vetos > 0 && cuantas(firmas) >= tipos.SuperQuorum {
			firme := informeDe(c.Cuentas, true)
			if f2, _, _, err := a.reunirFirmas(ctx, s, firme); err == nil && cuantas(f2) >= tipos.SuperQuorum {
				inf, firmas = firme, f2
			}
		}
		if n := cuantas(firmas); n >= tipos.Quorum {
			if vetos > 0 && !inf.Firme && a.ahora().Before(esperar) {
				a.problema("cierre", fmt.Sprintf("la época %d está vetada %d veces y solo hay %d firmas: con ocho no se podría vetar más", e, vetos, n), nil)
				return nil
			}
			return a.publicar(ctx, inf, firmas)
		} else {
			motivos = append(porque, fmt.Sprintf("hay %d firmas y hacen falta %d", n, tipos.Quorum))
		}
		// Si a alguno le constan finales que yo no tenía, o registros de una carrera, se los pido y vuelvo a empezar.
		nuevos := 0
		if plazo := a.ahora().Unix() >= a.esperoHasta(e); plazo && c.ensenado != nil && c.ensenado.Aspirante != nil {
			// No se juntan seis firmas con lo de esa aspirante. Ya se ha esperado bastante: sin ella, que lo demás se cobre.
			if sinElla = slices.ContainsFunc(slices.Collect(maps.Values(faltan)), func(z *Rechazo) bool { return z.Codigo == codAspirante }); sinElla {
				continue
			}
		}
		for i, z := range faltan {
			if len(z.IDs) == 0 {
				continue
			}
			if z.Codigo == codRegistros || z.Codigo == codAspirante {
				if err := a.pedirCarrera(ctx, i, z.IDs[0]); err != nil {
					motivos = append(motivos, fmt.Sprintf("puesto %d: no me da los registros que dice tener: %v", i+1, err))
				} else {
					nuevos++
				}
				continue
			}
			f, err := a.faltan(z.IDs)
			if err != nil {
				return err
			}
			n, _ := a.copiarIDs(ctx, i, f, false)
			nuevos += n
		}
		// Si no, puede que alguno leyera la cadena un bloque antes o aún no tuviera el azar.
		if nuevos == 0 && vuelta < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(entre(a.t.Paso, 200*time.Millisecond, 3*time.Second)):
			}
		}
	}
	a.problema("cierre", fmt.Sprintf("la época %d no se ha podido cerrar en el intento %d", e, k), errors.New(unir(motivos)))
	return nil
}

func unir(l []string) string {
	s := ""
	for i, x := range l {
		if i > 0 {
			s += "; "
		}
		s += x
	}
	return s
}

func cuantas(f [9][]byte) (n int) {
	for _, x := range f {
		if len(x) > 0 {
			n++
		}
	}
	return n
}

func (a *Asiento) recordarPropuesta(k *libro.Cuentas, s tipos.Sobre) error {
	if err := a.alm.ponerTexto(k.Epoca, k.Datos, k.Resumen); err != nil {
		return err
	}
	return a.alm.ponerPropuesta(k.Epoca, k.Datos, s)
}

const maxPropuestas = 24 // por puesto e intento: contando reintentos y confirmaciones

type cuerpoSobre struct {
	Sobre tipos.Sobre `json:"sobre"`
}

type cuerpoFirma struct {
	Firma string `json:"firma"`
}

// titulares dice quién ocupa ahora mismo cada silla del contrato: solo sus firmas valen.
func (a *Asiento) titulares(ctx context.Context) (t [tipos.NumPuestos]common.Address, err error) {
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	l, err := a.c.Cadena.Asientos(c)
	if err != nil {
		return t, err
	}
	for i, x := range l {
		t[i] = x.Quien
	}
	if t[a.yo] != a.dir {
		return t, ErrSillaPerdida
	}
	return t, nil
}

// reunirFirmas pide a los demás que rehagan las cuentas y firmen. Cada firma se comprueba aquí: una sola
// mala haría fallar la publicación entera.
func (a *Asiento) reunirFirmas(ctx context.Context, s tipos.Sobre, inf cadena.Informe) (firmas [9][]byte, faltan map[int]*Rechazo, porque []string, err error) {
	r, err := a.resumenInforme(ctx, inf)
	if err != nil {
		return firmas, nil, nil, err
	}
	titulares, err := a.titulares(ctx)
	if err != nil {
		return firmas, nil, nil, err
	}
	if err := a.puedeFirmar(0); err != nil {
		return firmas, nil, nil, err
	}
	if firmas[a.yo], err = cadena.FirmarResumen(a.c.Clave, r); err != nil {
		return firmas, nil, nil, err
	}
	ruta := "/v1/propuestas"
	if inf.Firme {
		ruta += "?firme=1"
	}
	var otras [tipos.NumPuestos][]byte
	errs := a.aTodos(ctx, a.t.Firmar, func(ctx context.Context, i int) error {
		var x cuerpoFirma
		if err := a.pedir(ctx, i, http.MethodPost, ruta, cuerpoSobre{s}, &x, 64<<10); err != nil {
			return err
		}
		f, err := deHex(x.Firma)
		if err != nil {
			return errors.New("firma ilegible")
		}
		if q, err := cadena.QuienFirmo(r, f); err != nil || q != titulares[i] {
			return errors.New("la firma no es de quien ocupa ese puesto o es de otras cuentas")
		}
		otras[i] = f
		return nil
	})
	faltan = map[int]*Rechazo{}
	for i, e := range errs {
		if i == a.yo {
			continue
		}
		if e != nil {
			var z *Rechazo
			if errors.As(e, &z) && (len(z.IDs) > 0 || z.Codigo == codAspirante) {
				faltan[i] = z
			}
			porque = append(porque, fmt.Sprintf("puesto %d: %v", i+1, e))
			continue
		}
		firmas[i] = otras[i]
	}
	return firmas, faltan, porque, nil
}

func (a *Asiento) publicar(ctx context.Context, inf cadena.Informe, firmas [9][]byte) error {
	c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 90*time.Second))
	defer fin()
	tx, err := a.c.Cadena.Publicar(c, inf, firmas)
	if err != nil {
		return fmt.Errorf("no se ha podido publicar la época %d: %w", inf.Epoca, err)
	}
	a.resuelto("cierre")
	a.reg.Info("cuentas publicadas", "epoca", inf.Epoca, "firmas", cuantas(firmas), "firme", inf.Firme, "tx", tx)
	return nil
}

// FirmarPropuesta rehace las cuentas con los finales de la propuesta y firma solo si salen idénticas y si
// no falta nada de lo que este puesto conoce.
func (a *Asiento) FirmarPropuesta(ctx context.Context, s tipos.Sobre, firme bool) ([]byte, error) {
	if a.c.Cadena == nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no tiene conexión con la cadena.")
	}
	var p tipos.Propuesta
	x, err := sobre.AbrirEn(s, tipos.TPropuesta, &p)
	if err != nil {
		return nil, no(http.StatusBadRequest, "mensaje", "La propuesta no se entiende o no está bien firmada.")
	}
	quien, ok := a.r.Puesto(x.Quien)
	if !ok {
		return nil, no(http.StatusForbidden, "puesto", "Solo los puestos proponen cuentas.")
	}
	if p.V != 1 || p.Red != a.r.TextoRed() {
		return nil, no(http.StatusConflict, "otra_red", "La propuesta es de otra red.")
	}
	a.firmaMu.Lock()
	defer a.firmaMu.Unlock()
	f, err := a.mirarCadena(ctx)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no consigue leer la cadena.")
	}
	if err := a.puedeFirmar(0); err != nil {
		return nil, err
	}
	if f.ahora < a.r.CuentasDesde(p.Epoca) {
		return nil, no(http.StatusConflict, "pronto", "Todavía es pronto para cerrar esa época.")
	}
	if k := a.intento(p.Epoca, f.ahora); proponente(p.Epoca, p.Intento) != quien || p.Intento > k+1 || p.Intento+1 < k {
		return nil, no(http.StatusConflict, "turno", "No le toca proponer a ese puesto.")
	}
	if p.Epoca < f.proxima {
		return nil, no(http.StatusConflict, "cerrada", "Esa época ya está cerrada en la cadena.")
	}
	if a.veces == nil || len(a.veces) > 1000 {
		a.veces = map[[3]uint32]int{}
	}
	if a.veces[[3]uint32{p.Epoca, p.Intento, uint32(quien)}]++; a.veces[[3]uint32{p.Epoca, p.Intento, uint32(quien)}] > maxPropuestas {
		return nil, no(http.StatusTooManyRequests, "muchas", "Ese puesto ya ha propuesto demasiadas veces en este intento.")
	}
	// Nadie puede saltarse una época anterior que todavía tiene algo que pagar.
	q := cola{atascada: -1}
	if p.Epoca > f.proxima {
		if q, err = a.siguiente(ctx, f); err != nil && q.duda < p.Epoca {
			return nil, no(http.StatusServiceUnavailable, "cuentas", "Este puesto no consigue revisar las épocas anteriores: %v.", err)
		}
		if q.antes(p.Epoca) {
			return nil, no(http.StatusConflict, "orden", "Antes hay que pagar la época %d.", q.e)
		}
	}
	k, err := a.revisar(ctx, p, quien, a.ahora())
	if err != nil {
		return nil, err
	}
	if k.Motivo != "" {
		if q.tapa(p.Epoca) && !a.c.CerrarVacias {
			return nil, no(http.StatusConflict, "atasco", "La época %d tiene trabajo sin pagar: este puesto no cierra ninguna posterior que no pague a nadie.", q.atascada)
		}
		if err := a.seguroQueNadie(ctx, p); err != nil {
			return nil, err
		}
	}
	if err := a.recordarPropuesta(k, s); err != nil {
		return nil, a.averiado(err)
	}
	inf := informeDe(k, firme)
	if firme {
		if v, err := a.c.Cadena.Vetos(ctx, p.Epoca); err != nil || v == 0 {
			return nil, no(http.StatusConflict, "sin_veto", "La confirmación con ocho firmas solo sirve después de un veto.")
		}
	}
	r, err := a.resumenInforme(ctx, inf)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no puede comprobar qué va a firmar: %v.", err)
	}
	fi, err := cadena.FirmarResumen(a.c.Clave, r)
	if err != nil {
		return nil, a.averiado(err)
	}
	a.reg.Info("firmo unas cuentas que coinciden con las mías", "epoca", p.Epoca, "propone", quien+1, "intento", p.Intento)
	return fi, nil
}

// seguroQueNadie se mira antes de firmar que en una época no cobra nadie: este puesto compara otra vez lo suyo con lo de los
// demás y, si con eso sí hay a quien pagar, se niega y dice qué falta en la propuesta.
func (a *Asiento) seguroQueNadie(ctx context.Context, p tipos.Propuesta) error {
	contestan := a.copiarEpoca(ctx, p.Epoca)
	k, err := a.calcularMias(ctx, p.Epoca, a.ahora().Unix() >= a.esperoHasta(p.Epoca))
	if err == nil && k.Motivo != "" {
		err = a.nadieCobra(p.Epoca, contestan)
	}
	if err != nil {
		return no(http.StatusServiceUnavailable, "cuentas", "Este puesto no puede asegurar que en esa época no cobre nadie: %v.", err)
	}
	if k.Motivo == "" {
		z := no(http.StatusConflict, "faltan_finales", "La propuesta no paga a nadie, y con lo que hay aquí cobran %d cuentas.", k.Nodos)
		for _, id := range k.ids {
			if _, esta := slices.BinarySearch(p.Finales, id); !esta && len(z.IDs) < 2000 {
				z.IDs = append(z.IDs, id)
			}
		}
		return z
	}
	return nil
}

// revisar comprueba el contenido de una propuesta, la firme quien la firme. cuando es el momento en que se
// hizo: los finales que este puesto supo después, o justo antes, no se le pueden exigir.
func (a *Asiento) revisar(ctx context.Context, p tipos.Propuesta, quien int, cuando time.Time) (*libro.Cuentas, error) {
	for i, id := range p.Finales {
		if !libro.EsID(id) || i > 0 && p.Finales[i-1] >= id {
			return nil, no(http.StatusBadRequest, "lista", "La lista de finales no está en orden.")
		}
	}
	l, faltan, err := a.cerrados(p.Finales)
	if err != nil {
		return nil, a.averiado(err)
	}
	if len(faltan) > 0 { // pedirlos por id: primero a quien propone, luego a los demás
		for _, i := range ordenDesde(quien) {
			if i == a.yo || len(faltan) == 0 {
				continue
			}
			a.copiarIDs(ctx, i, faltan, false)
			if l, faltan, err = a.cerrados(p.Finales); err != nil {
				return nil, a.averiado(err)
			}
		}
		if len(faltan) > 0 {
			return nil, no(http.StatusConflict, "sin_objeto", "La propuesta nombra %d finales que nadie enseña, por ejemplo %s.", len(faltan), faltan[0])
		}
	}
	// Mi lista debe estar dentro. Lo que he sabido hace un momento no es motivo para negarse: si no,
	// bastaría con ir soltando finales escondidos de uno en uno para que nunca se cerrara nada.
	_, mia, err := a.misCerrados(p.Epoca)
	if err != nil {
		return nil, a.averiado(err)
	}
	var olvidados []string
	for _, id := range mia {
		if _, esta := slices.BinarySearch(p.Finales, id); !esta {
			olvidados = append(olvidados, id)
		}
	}
	if len(olvidados) > 0 {
		regs, err := a.alm.registros(olvidados)
		if err != nil {
			return nil, a.averiado(err)
		}
		hasta := cuando.Add(-a.t.Gracia).UnixMilli()
		olvidados = slices.DeleteFunc(olvidados, func(id string) bool { return regs[id] != nil && regs[id].Visto > hasta })
	}
	if n := len(olvidados); n > 0 {
		z := no(http.StatusConflict, "faltan_finales", "A la propuesta le faltan %d finales que yo tengo, por ejemplo %s.", n, olvidados[0])
		z.IDs = olvidados[:min(n, 2000)]
		return nil, z
	}
	if err := a.revisarCargados(ctx, p.Epoca, l, p.Cargados); err != nil {
		return nil, err
	}
	ensenado, err := a.revisarEnsenado(ctx, p.Epoca, p.Ensenado, quien, cuando)
	if err != nil {
		return nil, err
	}
	k, err := a.calcular(ctx, p.Epoca, l, p.Cargados, ensenado)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "cuentas", "Este puesto no consigue hacer las cuentas: %v.", err)
	}
	if !k.HayInforme() {
		return nil, no(http.StatusConflict, "sin_informe", "Para mí esa época no tiene informe: %s.", k.Motivo)
	}
	if p.U != k.Unidades.String() || p.Uso != k.Uso.String() || p.Raiz != hex.EncodeToString(k.Raiz[:]) || p.Datos != hex.EncodeToString(k.Datos[:]) {
		return nil, no(http.StatusConflict, "no_coincide", "Mis cuentas no coinciden: u %s y uso %s; la propuesta dice u %s y uso %s.", k.Unidades, k.Uso, p.U, p.Uso)
	}
	return k, nil
}

func ordenDesde(i int) []int {
	r := make([]int, tipos.NumPuestos)
	for k := range r {
		r[k] = (i + k) % tipos.NumPuestos
	}
	return r
}

func deHex(s string) ([]byte, error) {
	if len(s) < 2 || s[:2] != "0x" {
		return nil, errors.New("falta 0x")
	}
	return hex.DecodeString(s[2:])
}

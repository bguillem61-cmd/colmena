package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"slices"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// veredicto es lo que este puesto piensa de un informe publicado.
type veredicto struct {
	id      [32]byte
	juzga   bool
	bien    bool
	motivo  string
	desde   time.Time // cuándo lo vio por primera vez
	vetado  time.Time // último intento de reunir vetos
	juzgado time.Time
}

// juzgar rehace las cuentas del informe pendiente, lo haya publicado quien lo haya publicado. err significa
// que ahora no se puede saber: nadie veta por no poder leer algo.
func (a *Asiento) juzgar(ctx context.Context, p cadena.Pendiente) (bien bool, motivo string, err error) {
	inf := p.Informe
	// 0. Nadie puede saltarse una época anterior sin pagar, salvo que lleve más de 60 DIA pudiéndose cerrar: a eso se llega
	// si los demás han insistido en ella y la dan por perdida.
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	f := foto{pend: p}
	f.proxima, err = a.c.Cadena.ProximaEpoca(c)
	if err == nil {
		f.ahora, err = a.c.Cadena.Ahora(c)
	}
	fin()
	if err != nil {
		return false, "", err
	}
	if inf.Epoca > f.proxima && f.ahora <= a.r.CuentasDesde(inf.Epoca-1)+a.t.Saltar*a.c.Red.Perfil.Dia {
		if q, err := a.siguiente(ctx, f); err != nil && q.duda < inf.Epoca {
			return false, "", err
		} else if q.antes(inf.Epoca) {
			return false, fmt.Sprintf("se salta la época %d, que todavía no está cerrada", q.e), nil
		}
	}
	// 1. Son las cuentas que ya rehíce para firmar o proponer.
	if t, hay := a.alm.texto(inf.Epoca, inf.Datos[:]); hay {
		if r, err := libro.LeerResumen(t); err == nil && r.Epoca == inf.Epoca && r.Raiz() == inf.Raiz && r.Unidades.Cmp(inf.U) == 0 && r.Uso.Cmp(inf.Uso) == 0 {
			return true, "", nil
		}
		return false, "el informe usa mis cuentas pero cambia las cantidades", nil
	}
	// 2. Alguien enseña la propuesta de la que salió: se revisa como si hubiera que firmarla.
	ruta := fmt.Sprintf("/v1/epocas/%d/propuesta?datos=%s", inf.Epoca, hex.EncodeToString(inf.Datos[:]))
	for _, i := range ordenDesde((a.yo + 1) % tipos.NumPuestos) {
		if i == a.yo {
			continue
		}
		var x cuerpoSobre
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		e := a.pedir(c, i, http.MethodGet, ruta, nil, &x, maxLista)
		fin()
		if e != nil {
			continue
		}
		var q tipos.Propuesta
		s, e := sobre.AbrirEn(x.Sobre, tipos.TPropuesta, &q)
		quien, ok := a.r.Sillas().Alguna(s.Quien) // quien la hizo puede haber dejado ya su puesto
		if e != nil || !ok || q.Red != a.r.TextoRed() || q.Epoca != inf.Epoca || q.Datos != hex.EncodeToString(inf.Datos[:]) {
			continue
		}
		// Lo que haya aparecido después de publicarse no es motivo para vetar.
		k, e := a.revisar(ctx, q, quien, time.Unix(p.FinVentana-libro.DiasVentana*a.c.Red.Perfil.Dia, 0))
		if e == nil && mismo(inf, k) {
			return true, "", a.recordarPropuesta(k, x.Sobre)
		}
		var z *Rechazo
		if errors.As(e, &z) && z.Estado == http.StatusServiceUnavailable {
			return false, "", e
		}
		break // la propuesta existe pero no convence: se decide con las cuentas propias
	}
	// 3. Mis propias cuentas, tras copiar todo lo que tengan los demás.
	contestan := a.copiarEpoca(ctx, inf.Epoca)
	k, err := a.calcularMias(ctx, inf.Epoca)
	if err != nil {
		return false, "", err
	}
	if mismo(inf, k.Cuentas) {
		return true, "", a.alm.ponerTexto(k.Epoca, k.Datos, k.Resumen)
	}
	if k.sinElla != nil {
		return false, "", fmt.Errorf("el informe no coincide con mis cuentas, y puede que sea por la aspirante que cobra, que no puedo comprobar: %w", k.sinElla)
	}
	if k.Aspirante != nil { // que falte una aspirante no es motivo para dejar a todos los demás sin cobrar
		x, err := a.calcularMias(ctx, inf.Epoca, true)
		if err != nil {
			return false, "", err
		}
		if mismo(inf, x.Cuentas) {
			return true, "", a.alm.ponerTexto(x.Epoca, x.Datos, x.Resumen)
		}
	}
	// Una recarga posterior no hace falso un informe: con lo que ya sabía entonces, ¿sale justo lo publicado?
	if len(k.Usados) > 0 {
		x, err := a.conLoSabido(ctx, inf.Epoca)
		if err != nil {
			return false, "", err
		}
		if mismo(inf, x) {
			return true, "", a.alm.ponerTexto(x.Epoca, x.Datos, x.Resumen)
		}
	}
	if contestan+1 < tipos.Veto {
		return false, "", fmt.Errorf("el informe no coincide con mis cuentas, pero solo contestan %d puestos y puede que me falten datos", contestan+1)
	}
	return false, fmt.Sprintf("el informe dice u=%s y raíz %x; rehaciendo las cuentas sale u=%s y raíz %x", inf.U, inf.Raiz[:6], k.Unidades, k.Raiz[:6]), nil
}

// opinar juzga el informe pendiente una sola vez por cada informe.
func (a *Asiento) opinar(ctx context.Context, p cadena.Pendiente) (veredicto, error) {
	a.vistoMu.Lock()
	v := a.visto
	a.vistoMu.Unlock()
	// Si no coincide se vuelve a mirar cada cierto tiempo: puede que faltaran datos.
	if v.juzga && v.id == p.ID && (v.bien || a.ahora().Sub(v.juzgado) < a.t.Copiar) {
		return v, nil
	}
	if v.id != p.ID {
		v = veredicto{id: p.ID, desde: a.ahora()}
		a.vistoMu.Lock()
		a.visto = v
		a.vistoMu.Unlock()
	}
	bien, motivo, err := a.juzgar(ctx, p)
	if err != nil {
		return v, err
	}
	repetido := v.juzga && v.bien == bien
	v.juzga, v.bien, v.motivo, v.juzgado = true, bien, motivo, a.ahora()
	a.vistoMu.Lock()
	v.vetado = a.visto.vetado
	a.visto = v
	a.vistoMu.Unlock()
	if repetido {
		return v, nil
	}
	if bien {
		a.reg.Info("el informe publicado coincide con mis cuentas", "epoca", p.Informe.Epoca)
	} else {
		a.reg.Error("el informe publicado NO coincide con mis cuentas", "epoca", p.Informe.Epoca, "motivo", motivo)
	}
	return v, nil
}

// relevo es el lugar de este puesto para hacer algo que basta con que haga uno: el primero lo hace
// enseguida y los demás solo si pasado un rato sigue sin hacer.
func (a *Asiento) relevo(e uint32, cada time.Duration) time.Duration {
	return time.Duration((a.yo+tipos.NumPuestos-int(e%tipos.NumPuestos))%tipos.NumPuestos) * cada
}

// vigilar comprueba el informe pendiente y, si es falso, reúne tres vetos.
func (a *Asiento) vigilar(ctx context.Context, f foto) error {
	if !f.pend.Hay {
		return nil
	}
	v, err := a.opinar(ctx, f.pend)
	if err != nil {
		return fmt.Errorf("no puedo comprobar el informe publicado: %w", err)
	}
	e := f.pend.Informe.Epoca
	if v.bien {
		s, _, err := a.alm.epoca(e)
		if err != nil || s.Estado == ePublicada && s.Datos == hex.EncodeToString(f.pend.Informe.Datos[:]) {
			return err
		}
		return a.apuntarTexto(e, f.pend.Informe.Datos[:], ePublicada)
	}
	a.problema("informe_falso", fmt.Sprintf("hay un informe publicado que no coincide con mis cuentas (época %d): %s", e, v.motivo), nil)
	if f.pend.Informe.Firme {
		return errors.New("el informe falso lleva ocho firmas de confirmación: ya no se puede vetar")
	}
	ventana := time.Duration(libro.DiasVentana*a.c.Red.Perfil.Dia) * time.Second
	if a.ahora().Sub(v.desde) < a.relevo(e, entre(ventana/40, 200*time.Millisecond, 30*time.Second)) || a.ahora().Sub(v.vetado) < entre(ventana/20, 500*time.Millisecond, time.Minute) {
		return nil
	}
	a.vistoMu.Lock()
	a.visto.vetado = a.ahora()
	a.vistoMu.Unlock()
	return a.vetar(ctx, f.pend)
}

type cuerpoVeto struct {
	ID string `json:"id"`
}

func (a *Asiento) resumenVeto(ctx context.Context, id [32]byte) ([32]byte, error) {
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	r := cadena.ResumenDeVeto(a.c.Red.CadenaID, a.r.Liquidador, id)
	s, err := a.c.Cadena.ResumenVeto(c)
	if err != nil {
		return r, err
	}
	if r != s {
		return [32]byte{}, cadena.ErrResumen
	}
	return r, nil
}

// vetar reúne tres vetos y los manda. Si el contrato no los quiere porque un puesto acaba de cambiar de manos, los reúne otra
// vez enseguida, con los titulares de ese momento.
func (a *Asiento) vetar(ctx context.Context, p cadena.Pendiente) error {
	r, err := a.resumenVeto(ctx, p.ID)
	if err != nil {
		return err
	}
	for quedan := 4; ; quedan-- {
		firmas, err := a.reunirVetos(ctx, p.ID, r)
		if err != nil {
			return err
		}
		c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 90*time.Second))
		tx, err := a.c.Cadena.Vetar(c, firmas)
		fin()
		if z, si := cadena.EsRechazo(err); si && z.Nombre == "FirmaInvalida" && quedan > 0 {
			a.reg.Warn("un puesto ha cambiado de manos mientras se vetaba: reúno las firmas otra vez", "epoca", p.Informe.Epoca)
			continue
		}
		if err != nil && !errors.Is(err, cadena.ErrNadaPendiente) { // si no hay nada pendiente, otro lo ha vetado antes
			return fmt.Errorf("no se ha podido enviar el veto: %w", err)
		}
		a.reg.Warn("informe falso frenado", "epoca", p.Informe.Epoca, "tx", tx)
		a.resuelto("informe_falso")
		return nil
	}
}

// reunirVetos vuelve en cuanto hay tres: no espera a quien tarde en contestar.
func (a *Asiento) reunirVetos(ctx context.Context, id, resumen [32]byte) (firmas [9][]byte, err error) {
	titulares, err := a.titulares(ctx)
	if err != nil {
		return firmas, err
	}
	if err := a.puedeFirmar(0); err != nil {
		return firmas, err
	}
	if firmas[a.yo], err = cadena.FirmarResumen(a.c.Clave, resumen); err != nil {
		return firmas, err
	}
	var mu sync.Mutex
	c, basta := context.WithCancel(ctx)
	defer basta()
	errs := a.aTodos(c, a.t.Firmar, func(ctx context.Context, i int) error {
		var x cuerpoFirma
		if err := a.pedir(ctx, i, http.MethodPost, "/v1/vetos", cuerpoVeto{hex.EncodeToString(id[:])}, &x, 64<<10); err != nil {
			if c.Err() != nil {
				return nil // ya había bastantes
			}
			return err
		}
		f, err := deHex(x.Firma)
		if err != nil {
			return err
		}
		if q, err := cadena.QuienFirmo(resumen, f); err != nil || q != titulares[i] {
			return errors.New("el veto no lo firma quien ocupa ese puesto")
		}
		mu.Lock()
		defer mu.Unlock()
		if cuantas(firmas) < tipos.Veto {
			firmas[i] = f
		}
		if cuantas(firmas) == tipos.Veto {
			basta()
		}
		return nil
	})
	if n := cuantas(firmas); n < tipos.Veto {
		var porque []string
		for i, e := range errs {
			if e != nil {
				porque = append(porque, fmt.Sprintf("puesto %d: %v", i+1, e))
			}
		}
		return firmas, fmt.Errorf("solo hay %d vetos y hacen falta %d: %s", n, tipos.Veto, unir(porque))
	}
	return firmas, nil
}

// FirmarVeto firma un veto solo si este puesto ha rehecho las cuentas y no coinciden.
func (a *Asiento) FirmarVeto(ctx context.Context, id string) ([]byte, error) {
	if a.c.Cadena == nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no tiene conexión con la cadena.")
	}
	f, err := a.mirarCadena(ctx)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no consigue leer la cadena.")
	}
	if !f.pend.Hay || hex.EncodeToString(f.pend.ID[:]) != id {
		return nil, no(http.StatusConflict, "otro", "Ese no es el informe que está pendiente ahora.")
	}
	if err := a.puedeFirmar(0); err != nil {
		return nil, err
	}
	a.firmaMu.Lock()
	defer a.firmaMu.Unlock()
	v, err := a.opinar(ctx, f.pend)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "cuentas", "Este puesto no consigue hacer las cuentas: %v.", err)
	}
	if v.bien {
		return nil, no(http.StatusConflict, "coincide", "Las cuentas publicadas coinciden con las mías: no hay nada que vetar.")
	}
	r, err := a.resumenVeto(ctx, f.pend.ID)
	if err != nil {
		return nil, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no puede comprobar qué va a firmar: %v.", err)
	}
	fi, err := cadena.FirmarResumen(a.c.Clave, r)
	if err != nil {
		return nil, a.averiado(err)
	}
	return fi, nil
}

// apuntarTexto deja una época en un estado a partir de un resumen guardado. Los detalles (tareas) salen
// del propio texto.
func (a *Asiento) apuntarTexto(e uint32, datos []byte, estado string) error {
	t, hay := a.alm.texto(e, datos)
	if !hay {
		return fmt.Errorf("falta el resumen de la época %d", e)
	}
	r, err := libro.LeerResumen(t)
	if err != nil {
		return err
	}
	return a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
		if s.Estado != estado {
			s.Ms = a.ahora().UnixMilli()
		}
		s.Estado, s.Puntos, s.Datos, s.U, s.Cuentas, s.Motivo = estado, r.Puntos, hex.EncodeToString(datos), r.Unidades.String(), len(r.Pagos), ""
		s.SinPuntos, s.Ensenar = r.SinPuntos(), deEnsenar(r.Ensenado, r.Aspirante)
		if s.Minimo = r.Minimo(); s.Minimo {
			s.Cuentas, s.Motivo = 0, "no llegó a haber bastantes cuentas con trabajo comprobado"
		}
		if s.Tareas == 0 {
			s.Tareas = r.Recibos
		}
	})
}

// --- Finalizar, cobrar y dar señales de vida ---

// finalizar crea las monedas de un informe cuya ventana de veto ha terminado.
func (a *Asiento) finalizar(ctx context.Context, f foto) error {
	if !f.pend.Hay || f.ahora < f.pend.FinVentana || a.c.Red.Contratos.Fin != 0 && f.ahora >= a.c.Red.Contratos.Fin {
		return nil
	}
	a.vistoMu.Lock()
	v := a.visto
	a.vistoMu.Unlock()
	if v.id == f.pend.ID && v.juzga && !v.bien && !f.pend.Informe.Firme {
		return nil // no ayudo a pagar unas cuentas falsas
	}
	if time.Duration(f.ahora-f.pend.FinVentana)*time.Second < a.relevo(f.pend.Informe.Epoca, max(a.t.Paso*2, time.Second)) {
		return nil
	}
	c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 90*time.Second))
	defer fin()
	tx, err := a.c.Cadena.Finalizar(c)
	if errors.Is(err, cadena.ErrVentanaAbierta) || errors.Is(err, cadena.ErrNadaPendiente) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se ha podido finalizar la época %d: %w", f.pend.Informe.Epoca, err)
	}
	a.reg.Info("época pagada", "epoca", f.pend.Informe.Epoca, "tx", tx)
	return nil
}

// pagadas apunta, de la más vieja a la más nueva, las épocas que la cadena ya da por cerradas y lo que
// cada cuenta gastó en ellas. El lugar por el que va está en el disco: si se corta a medias, sigue.
func (a *Asiento) pagadas(ctx context.Context, f foto) error {
	desde, err := a.alm.contador("pagadas")
	if err != nil {
		return err
	}
	for e := uint32(desde); e < f.proxima; e++ {
		if err := a.apuntarPagada(ctx, e); err != nil {
			if errors.Is(err, errNoAparecen) { // quien las guarde las devuelve todas a la vez: el plazo corre ya para todas, y no el de cada una detrás del de la anterior
				for otra := e + 1; otra < f.proxima; otra++ {
					if s, _, err := a.alm.epoca(otra); err == nil && (s.Estado != ePagada || s.Datos == "") {
						a.yaNoAparecen(otra)
					}
				}
			}
			return err
		}
		if err := a.alm.ponerContador("pagadas", uint64(e)+1); err != nil {
			return err
		}
	}
	if f.proxima > 0 {
		return a.buscarPerdida(ctx, f.proxima-1)
	}
	return nil
}

func (a *Asiento) apuntarPagada(ctx context.Context, e uint32) error {
	s, _, err := a.alm.epoca(e)
	if err != nil {
		return err
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	raiz, err := a.c.Cadena.Raiz(c, e)
	fin()
	if err != nil {
		return err
	}
	if raiz == ([32]byte{}) { // pasó sin informe: ya nunca lo tendrá
		if s.Estado == eSinInforme || s.Estado == eSaltada {
			return nil
		}
		return a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
			s.Estado, s.Ms, s.Motivo = eSaltada, a.ahora().UnixMilli(), "la cadena siguió sin informe de esta época"
		})
	}
	datos, contestan, err := a.textoConRaiz(ctx, e, raiz)
	if err != nil { // nadie las enseña: quizá se puedan rehacer con los trabajos, que también tienen sus autores
		var e2 error
		ultima := errors.Is(err, errNoAparecen) && a.yaNoAparecen(e)
		if ultima { // antes de darlas por perdidas se compara todo con los demás: con lo mismo sale lo mismo
			contestan = a.copiarEpoca(ctx, e)
		}
		if datos, e2 = a.rehacerPagada(ctx, e, raiz); e2 != nil {
			if !ultima || contestan+1 < tipos.Quorum {
				return fmt.Errorf("no encuentro las cuentas de la época %d, que está pagada: %w; tampoco salen de los trabajos que tengo: %w", e, err, e2)
			}
			a.reg.Warn("las cuentas de una época pagada no las conserva nadie; sigo sin ellas", "epoca", e, "motivo", e2)
			return a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
				s.Estado, s.Puntos, s.Cobrada, s.Ms, s.Motivo = ePagada, 0, true, a.ahora().UnixMilli(), "sus cuentas no las conserva nadie"
			})
		}
	}
	return a.guardarPagada(ctx, e, datos)
}

// buscarPerdida vuelve a preguntar por unas cuentas que se dieron por perdidas. Solo por las de la última época
// pagada: de sus puntos depende el divisor de la siguiente, y todos los puestos tienen que usar el mismo.
func (a *Asiento) buscarPerdida(ctx context.Context, e uint32) error {
	s, _, err := a.alm.epoca(e)
	if err != nil || s.Estado != ePagada || s.Datos != "" || a.ahora().Sub(a.buscado) < a.t.Copiar {
		return err
	}
	a.buscado = a.ahora()
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	raiz, err := a.c.Cadena.Raiz(c, e)
	fin()
	if err != nil {
		return err
	}
	datos, _, err := a.textoConRaiz(ctx, e, raiz)
	if err != nil {
		return nil // siguen sin aparecer
	}
	a.reg.Info("han aparecido en otro puesto las cuentas que faltaban de una época pagada", "epoca", e)
	return a.guardarPagada(ctx, e, datos)
}

// guardarPagada apunta todo lo que dicen las cuentas con las que se pagó una época.
func (a *Asiento) guardarPagada(_ context.Context, e uint32, datos []byte) error {
	r, err := a.resumenPagado(e, hex.EncodeToString(datos))
	if err != nil {
		return err
	}
	if err := errors.Join(a.alm.ponerUsos(e, r.Usados), a.alm.ponerPagos(e, r.Pagos)); err != nil {
		return err
	}
	return a.apuntarTexto(e, datos, ePagada)
}

// textoConRaiz busca las cuentas cuya raíz es la que está en la cadena: primero aquí y luego en los demás. Pueden venir
// enteras o solo su cola. Dice también cuántos puestos han contestado.
func (a *Asiento) textoConRaiz(ctx context.Context, e uint32, raiz [32]byte) (datos []byte, contestan int, err error) {
	for _, d := range a.alm.datosDe(e) {
		if t, hay := a.alm.texto(e, d); hay {
			if r, err := libro.LeerResumen(t); err == nil && r.Raiz() == raiz {
				return d, 0, nil
			}
		}
	}
	err = errNoAparecen
	for _, i := range ordenDesde((a.yo + 1) % tipos.NumPuestos) {
		if i == a.yo {
			continue
		}
		var t []byte
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		e2 := a.pedir(c, i, http.MethodGet, fmt.Sprintf("/v1/epocas/%d/resumen", e), nil, &t, maxLista)
		fin()
		var z *Rechazo
		if e2 == nil || errors.As(e2, &z) && z.Estado == http.StatusNotFound {
			contestan++
		}
		if e2 != nil {
			continue
		}
		r, e2 := libro.LeerResumen(t)
		if e2 != nil || r.Epoca != e || r.Red != a.r.TextoRed() || r.Raiz() != raiz {
			a.reg.Warn("un puesto enseña unas cuentas que no son las de la cadena", "de", i+1, "epoca", e)
			continue
		}
		return r.Datos[:], contestan, a.alm.ponerTexto(e, r.Datos, t)
	}
	return nil, contestan, err
}

// cobrar entrega lo suyo a las cuentas de las épocas pagadas. Basta con que lo haga un puesto. La comisión la paga
// la cartera de servicio, así que tiene límites: ver elegirCobros y topeCobros. Cualquiera puede cobrar siempre lo
// suyo por su cuenta, con «red cartera cobrar».
func (a *Asiento) cobrar(ctx context.Context, f foto) error {
	if a.c.Red.Contratos.Fin != 0 && f.ahora >= a.c.Red.Contratos.Fin {
		return nil
	}
	if err := a.mirarDinero(ctx, f); err != nil {
		return err
	}
	for e := int64(f.proxima) - 1; e >= max(0, int64(f.proxima)-40); e-- {
		s, _, err := a.alm.epoca(uint32(e))
		if err != nil {
			return err
		}
		if s.Estado != ePagada || s.entregada() {
			continue
		}
		if a.ahora().Sub(time.UnixMilli(s.Ms)) < a.relevo(uint32(e), entre(a.t.Paso*4, 2*time.Second, 2*time.Minute)) {
			continue
		}
		// Tras cada entrega se vuelve a mirar cuánto queda: con muchas épocas atrasadas se podría pasar de la raya.
		if err := a.mirarDinero(ctx, f); err != nil {
			return err
		}
		if a.topeCobros() == 0 {
			return nil // no se toca lo reservado: las entregas esperan a que haya dinero, aquí o en otro puesto
		}
		if err := a.cobrarEpoca(ctx, uint32(e), s); err != nil {
			return err
		}
	}
	return nil
}

const porCobro = cadena.MaxCobros

// minPuntosCobro son las fichas a partir de las que se entrega solo lo ganado en una época: más o menos una
// respuesta. Sin un mínimo, quien creara cientos de cuentas con una ficha cada una vaciaría la cartera que paga por todos.
// En las pruebas nuestras, con metas muy pequeñas, no hay mínimo.
func minPuntosCobro(p perfil.Perfil) int64 { return min(200, p.MetaFichas/10_000) }

// elegirCobros da las cuentas a las que se entrega solas lo suyo: las que llegan al mínimo, de más a menos trabajo.
// Lo cobrado por contestar preguntas cuenta como las fichas que se pagaron.
func elegirCobros(l []libro.Pago, minimo int64) []libro.Pago {
	valor := func(p libro.Pago) *big.Int {
		v := new(big.Int).Div(p.Uso, libro.WeiPorFicha)
		return v.Add(v, big.NewInt(p.Puntos))
	}
	var r []libro.Pago
	for _, p := range l {
		if valor(p).Cmp(big.NewInt(minimo)) >= 0 {
			r = append(r, p)
		}
	}
	slices.SortFunc(r, func(x, y libro.Pago) int {
		if c := valor(y).Cmp(valor(x)); c != 0 {
			return c
		}
		return x.Cuenta.Cmp(y.Cuenta)
	})
	return r
}

func (a *Asiento) cobrarEpoca(ctx context.Context, e uint32, s estadoEpoca) error {
	datos, err := hex.DecodeString(s.Datos)
	if err != nil {
		return err
	}
	t, hay := a.alm.texto(e, datos)
	if !hay {
		return fmt.Errorf("falta el resumen de la época %d", e)
	}
	r, err := libro.LeerResumen(t)
	if err != nil {
		return err
	}
	l := elegirCobros(r.Pagos, minPuntosCobro(a.c.Red.Perfil))
	// Todos los puestos miran la misma lista en el mismo orden: el tope vale para la suma de lo que hagan entre todos.
	l = l[:min(len(l), a.topeCobros())]
	for i := s.Pagos; i < len(l); i += porCobro {
		tanda := l[i:min(i+porCobro, len(l))]
		cobradas := make([]bool, len(tanda))
		c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 60*time.Second))
		err := enParalelo(c, 8, len(tanda), func(k int) (err error) {
			cobradas[k], err = a.c.Cadena.Cobrada(c, e, tanda[k].Cuenta)
			return err
		})
		fin()
		if err != nil {
			return fmt.Errorf("no puedo saber quién ha cobrado ya: %w", err)
		}
		var faltan []cadena.Cobro
		for k, p := range tanda {
			if cobradas[k] {
				continue
			}
			pago, prueba, ok := r.Prueba(p.Cuenta)
			if !ok {
				return fmt.Errorf("no sale la prueba de cobro de %s", texto(p.Cuenta))
			}
			faltan = append(faltan, cadena.Cobro{Pago: pago, Prueba: prueba})
		}
		if len(faltan) > 0 {
			c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 120*time.Second))
			tx, err := a.c.Cadena.Cobrar(c, faltan)
			fin()
			a.dinero.gastado()
			if err != nil {
				return fmt.Errorf("no se han podido entregar los pagos de la época %d: %w", e, err)
			}
			a.reg.Info("pagos entregados", "epoca", e, "cuentas", len(faltan), "tx", tx)
		}
		if err := a.alm.marcarCobradas(e, tanda); err != nil {
			return err
		}
		hechos := i + len(tanda)
		if err := a.alm.cambiarEpoca(e, func(s *estadoEpoca) { s.Pagos = hechos }); err != nil {
			return err
		}
	}
	if n := len(r.Pagos) - len(l); n > 0 {
		a.reg.Info("cuentas que tienen que cobrar por su cuenta: ganaron muy poco o no llega la comisión", "epoca", e, "cuantas", n)
	}
	return a.alm.cambiarEpoca(e, func(s *estadoEpoca) {
		s.Pagos, s.Entregada, s.Cobrada = len(l), true, len(l) == len(r.Pagos)
	})
}

// --- El dinero de las comisiones ---

// conFondos lo cumple la cadena de verdad. En la de mentira no se paga comisión y no hay nada que guardar.
type conFondos interface {
	Fondos(ctx context.Context) (cadena.Fondos, error)
}

// dinero es lo último que se sabe de la cartera que paga las comisiones de este servidor.
type dinero struct {
	mu    sync.Mutex
	leido time.Time // cero = no se sabe
	viejo bool      // se ha gastado desde entonces
	f     cadena.Fondos
	prev  cadena.Prevision
}

func (d *dinero) gastado() { d.mu.Lock(); d.viejo = true; d.mu.Unlock() }

func (d *dinero) leer() (cadena.Fondos, cadena.Prevision, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.f, d.prev, d.leido
}

// mirarDinero lee de vez en cuando esa cartera y avisa si no llega para publicar y pagar hasta el final.
func (a *Asiento) mirarDinero(ctx context.Context, f foto) error {
	x, ok := a.c.Cadena.(conFondos)
	if !ok {
		return nil
	}
	a.dinero.mu.Lock()
	reciente := !a.dinero.viejo && !a.dinero.leido.IsZero() && a.ahora().Sub(a.dinero.leido) < entre(a.t.Paso*6, time.Second, time.Minute)
	a.dinero.mu.Unlock()
	if reciente {
		return nil
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	q, err := x.Fondos(c)
	if err != nil {
		return fmt.Errorf("no puedo leer la cartera que paga las comisiones: %w", err)
	}
	a.vecMu.Lock()
	n := 1 + len(a.vecinos) // los puestos de este mismo servidor comparten la cartera
	a.vecMu.Unlock()
	p := cadena.Prever(a.c.Red.Perfil, a.c.Red.Contratos.Fin, f.ahora, n, q.Precio)
	a.dinero.mu.Lock()
	a.dinero.f, a.dinero.prev, a.dinero.leido, a.dinero.viejo = q, p, a.ahora(), false
	a.dinero.mu.Unlock()
	if q.Saldo.Cmp(p.Reserva) < 0 {
		a.problema("dinero", fmt.Sprintf("a la cartera que paga las comisiones (%s) no le llega para publicar las próximas %d épocas: tiene %s y hacen falta unos %s. Mientras tanto no entrega pagos a nadie: cada uno puede cobrar lo suyo",
			texto(q.Cuenta), p.Epocas, cadena.Ether(q.Saldo), cadena.Ether(p.Reserva)), nil)
	} else {
		a.resuelto("dinero")
	}
	return nil
}

// topeCobros dice a cuántas cuentas se puede entregar lo suyo en una época sin tocar lo reservado para publicar.
func (a *Asiento) topeCobros() int {
	f, p, t := a.dinero.leer()
	if t.IsZero() {
		return math.MaxInt // sin comisiones que pagar
	}
	return p.Cobros(f.Saldo)
}

// silencioMax: con las cuentas al día una silla firma cada 7 DIA. Pasado este silencio da señal de vida
// aparte, porque a los 60 DIA otro podría ocuparla.
const silencioMax = 45

func (a *Asiento) presente(ctx context.Context, f foto) error {
	dia := a.c.Red.Perfil.Dia
	if a.c.Red.Contratos.Fin != 0 && f.ahora >= a.c.Red.Contratos.Fin {
		return nil
	}
	if f.ahora-a.miradaSilla < max(dia, 5) {
		return a.falloSilla // el de la última vez: no se da por resuelto sin haberlo mirado
	}
	a.miradaSilla = f.ahora
	a.falloSilla = a.darSenal(ctx, f, dia)
	return a.falloSilla
}

func (a *Asiento) darSenal(ctx context.Context, f foto, dia int64) error {
	c, fin := context.WithTimeout(ctx, max(a.t.Peticion, 90*time.Second))
	defer fin()
	l, err := a.c.Cadena.Asientos(c)
	if err != nil {
		return err
	}
	i := a.yo
	if l[i].Quien != a.dir {
		a.problema("silla", "este puesto lo ocupa ahora otra cuenta: lo que firme esta clave ya no vale", nil)
		return nil
	}
	a.resuelto("silla")
	if f.ahora-l[i].Vivo < silencioMax*dia {
		return nil
	}
	enviar := a.c.Presente
	if enviar == nil {
		enviar = a.c.Cadena.Presente
	}
	tx, err := enviar(c)
	if err != nil {
		return fmt.Errorf("no puedo dar señal de vida de la silla %d (la tiene que enviar su propia clave y hace falta algo para la comisión): %w", i+1, err)
	}
	a.reg.Info("señal de vida enviada", "silla", i+1, "tx", tx)
	return nil
}

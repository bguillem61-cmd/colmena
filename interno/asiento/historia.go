package asiento

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
)

// Quién repasa sale de los puntos con los que se pagó una época anterior (sección 4 del protocolo). Los nueve puestos
// tienen que usar los mismos. La cadena guarda para siempre la raíz de los pagos, y esa raíz ata el texto entero de las
// cuentas: quien llega después, o ha perdido su disco, las acepta de cualquiera y las comprueba contra ella.

// errSinHistoria: una época de la que depende quién repasa todavía se puede pagar.
var errSinHistoria = errors.New("está sin cerrar una época de la que depende quién repasa")

type historias struct {
	mu sync.Mutex
	m  map[uint32]*historiaDe

	pagada uint32    // última época pagada cuyas cuentas se han comprobado, más uno
	mirada time.Time // último intento
}

// historiaDe es lo que se sabe de quién repasa en una época.
type historiaDe struct {
	h       *libro.Referencia // nil = no hay ninguna época pagada a la que mirar, y la red no nació con ninguna historia
	todos   int64             // la suma de sus puntos
	firme   bool              // ya no puede cambiar
	perdida time.Time         // nadie conserva esas cuentas: cuándo se preguntó por última vez
}

// historiaSabida da la historia de una época sin salir de este ordenador. false = todavía no se sabe.
func (a *Asiento) historiaSabida(e uint32) (*libro.Referencia, bool) {
	if e < libro.EpocasHistoria {
		return a.r.Inicial(), true
	}
	a.historias.mu.Lock()
	defer a.historias.mu.Unlock()
	if x := a.historias.m[e]; x != nil {
		return x.h, true
	}
	return nil, false
}

// historia da la historia de una época: de la memoria, de su disco o de los demás puestos.
func (a *Asiento) historia(ctx context.Context, e uint32) (*libro.Referencia, error) {
	if e < libro.EpocasHistoria {
		return a.r.Inicial(), nil
	}
	a.historias.mu.Lock()
	antes := a.historias.m[e]
	a.historias.mu.Unlock()
	if antes != nil && antes.firme && (antes.perdida.IsZero() || a.ahora().Sub(antes.perdida) < a.t.Copiar) {
		return antes.h, nil
	}
	k, hay, firme, err := a.referencia(ctx, e)
	if err != nil {
		return nil, err
	}
	x := &historiaDe{firme: firme}
	switch {
	case !hay:
		x.h = a.r.Inicial()
	case antes != nil && antes.h != nil && !antes.h.Inicial && antes.h.Epoca == k && antes.perdida.IsZero():
		x.h = antes.h
	default:
		r, err := a.cuentasPagadas(ctx, k)
		if errors.Is(err, errPerdidas) { // como si aún no hubiera trabajado nadie: solo cuenta lo que digan los árbitros
			x.h, x.perdida = &libro.Referencia{Epoca: k, Perdida: true}, a.ahora()
		} else if err != nil {
			return nil, fmt.Errorf("no consigo las cuentas de la época %d, de las que sale quién repasa en la %d: %w", k, e, err)
		} else {
			x.h = r.Referencia()
		}
	}
	a.historias.mu.Lock()
	defer a.historias.mu.Unlock()
	if a.historias.m == nil || len(a.historias.m) > 64 {
		a.historias.m = map[uint32]*historiaDe{}
	}
	if x.h != nil {
		for _, n := range x.h.Puntos {
			x.todos += n
		}
	}
	a.historias.m[e] = x
	return x.h, nil
}

// historiaEstimada sirve para enseñar cuentas provisionales: si aún no se sabe cuál será, usa la anterior.
func (a *Asiento) historiaEstimada(ctx context.Context, e uint32) (h *libro.Referencia, err error) {
	for h, err = a.historia(ctx, e); errors.Is(err, errSinHistoria) && e > 0; h, err = a.historia(ctx, e) {
		e--
	}
	return h, err
}

// adelantarHistoria la deja lista antes de que haga falta: quien pregunta qué le toca repasar no espera. También
// comprueba las cuentas de la última época pagada: sus puntos deciden el divisor de la siguiente. Solo desde pasoCadena.
func (a *Asiento) adelantarHistoria(ctx context.Context, f foto) error {
	if h := &a.historias; f.proxima > h.pagada && a.ahora().Sub(h.mirada) >= a.t.Copiar {
		h.mirada = a.ahora()
		switch _, err := a.cuentasPagadas(ctx, f.proxima-1); {
		case err == nil || errors.Is(err, errPerdidas):
			h.pagada = f.proxima
		case !errors.Is(err, errSinPagar): // mientras dura su aviso, se vuelve a mirar más tarde
			return fmt.Errorf("no consigo comprobar las cuentas de la época %d: %w", f.proxima-1, err)
		}
	}
	actual, ok := a.r.EpocaEn(a.ahora().Unix())
	if !ok {
		return nil
	}
	for e := max(int64(actual)-1, 0); e <= int64(actual)+1; e++ {
		if _, err := a.historia(ctx, uint32(e)); err != nil && !(e > int64(actual) && errors.Is(err, errSinHistoria)) {
			return err
		}
	}
	return nil
}

// referencia busca la última época que pagó a alguien de las que ya estaban pagadas, por fecha, antes de empezar esta. firme
// es false si alguna de las que se saltan aún se podría pagar aunque este puesto no vea en ella nada que pagar.
func (a *Asiento) referencia(ctx context.Context, e uint32) (k uint32, hay, firme bool, err error) {
	mirado, err := a.alm.contador("pagadas")
	if err != nil {
		return 0, false, false, err
	}
	proxima, leida := uint32(0), false
	firme = true
	for n := int64(e) - libro.EpocasHistoria; n >= 0; n-- {
		k := uint32(n)
		s, _, err := a.alm.epoca(k)
		if err != nil {
			return 0, false, false, err
		}
		if s.daHistoria() {
			return k, true, firme, nil
		}
		if uint64(k) < mirado || s.Estado == ePagada {
			continue // la cadena ya pasó de largo por ella, o se cerró sin pagar a nadie
		}
		if a.c.Cadena == nil {
			return 0, false, false, errSinHistoria
		}
		if !leida {
			c, fin := context.WithTimeout(ctx, a.t.Peticion)
			proxima, err = a.c.Cadena.ProximaEpoca(c)
			fin()
			if err != nil {
				return 0, false, false, err
			}
			leida = true
		}
		if k >= proxima {
			if s.Estado != eSinInforme && s.Estado != eSaltada && !s.SinEsperar {
				return 0, false, false, errSinHistoria
			}
			firme = false // aún se podría pagar
			continue
		}
		if err := a.apuntarPagada(ctx, k); err != nil {
			return 0, false, false, err
		}
		if s, _, err = a.alm.epoca(k); err != nil {
			return 0, false, false, err
		} else if s.daHistoria() {
			return k, true, firme, nil
		}
	}
	return 0, false, firme, nil
}

// daHistoria dice si de una época sale quién repasa después: si en ella cobró alguien por algo que no fuera enseñar.
func (s estadoEpoca) daHistoria() bool { return s.Estado == ePagada && !s.Minimo && !s.SinPuntos }

var (
	// errNoAparecen: ningún puesto enseña unas cuentas ya pagadas. Mientras se buscan no se sabe quién repasa.
	errNoAparecen = fmt.Errorf("ningún puesto enseña esas cuentas: %w", errSinHistoria)
	// errSinPagar: la cadena no da la raíz de unas cuentas hasta que pasa su aviso y se pagan. No hay nada que buscar.
	errSinPagar = fmt.Errorf("esas cuentas aún no están pagadas: %w", errSinHistoria)
	// errPerdidas: hace 12 DIA que se buscan y siguen sin aparecer.
	errPerdidas = errors.New("esas cuentas no las conserva nadie")
)

// cuentasPagadas da las cuentas con las que se pagó una época, o al menos su cola: las que están aquí o las que enseñe
// quien sea. La raíz de la cadena ata el texto entero: o la da, o no son esas.
func (a *Asiento) cuentasPagadas(ctx context.Context, e uint32) (*libro.Resumen, error) {
	if a.c.Cadena == nil {
		return nil, errSinHistoria
	}
	s, _, err := a.alm.epoca(e)
	if err != nil {
		return nil, err
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	raiz, err := a.c.Cadena.Raiz(c, e)
	fin()
	if err != nil {
		return nil, err
	}
	if raiz == ([32]byte{}) {
		return nil, errSinPagar
	}
	if s.Estado == ePagada && s.Datos != "" {
		if r, err := a.resumenPagado(e, s.Datos); err == nil && r.Raiz() == raiz {
			return r, nil
		}
	}
	datos, contestan, err := a.textoConRaiz(ctx, e, raiz)
	switch {
	case errors.Is(err, errNoAparecen) && a.yaNoAparecen(e) && contestan+1 >= tipos.Quorum:
		return nil, errPerdidas
	case err != nil:
		return nil, err
	}
	if err := a.guardarPagada(ctx, e, datos); err != nil {
		return nil, err
	}
	return a.resumenPagado(e, hex.EncodeToString(datos))
}

// yaNoAparecen dice si unas cuentas pagadas se pueden dar por perdidas: hace 12 DIA que este puesto las busca. Es lo que se
// deja a quien las guarda para que las vuelva a entregar. La primera vez apunta cuándo empezó.
func (a *Asiento) yaNoAparecen(e uint32) bool {
	clave, ahora := fmt.Sprintf("busca|%d", e), a.ahora().Unix()
	desde, err := a.alm.contador(clave)
	if err == nil && desde == 0 {
		desde = uint64(ahora)
		err = a.alm.ponerContador(clave, desde)
	}
	return err == nil && ahora >= int64(desde)+(libro.DiasEntrega+libro.DiasReunir)*a.c.Red.Perfil.Dia
}

// GuardarCola acepta de cualquiera las cuentas de una época pagada que aquí faltan. Dice si hacían falta.
func (a *Asiento) GuardarCola(ctx context.Context, e uint32, t []byte) (bool, error) {
	s, _, err := a.alm.epoca(e)
	if err != nil {
		return false, a.averiado(err)
	}
	if s.Estado == ePagada && s.Datos != "" {
		return false, nil
	}
	r, err := libro.LeerResumen(t)
	if actual, ok := a.r.EpocaEn(a.ahora().Unix()); err != nil || r.Epoca != e || r.Red != a.r.TextoRed() || !ok || e >= actual {
		return false, no(http.StatusUnprocessableEntity, "cuentas", "Eso no son las cuentas de esa época.")
	}
	if a.c.Cadena == nil {
		return false, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no tiene conexión con la cadena.")
	}
	a.devueltas.mu.Lock() // de una en una: si no, dos iguales a la vez harían el trabajo dos veces
	defer a.devueltas.mu.Unlock()
	if _, hay := a.alm.texto(e, r.Datos[:]); hay {
		return false, nil
	}
	raiz, err := a.devueltas.raiz(ctx, a, e)
	switch {
	case err != nil:
		return false, no(http.StatusServiceUnavailable, "sin_cadena", "Este puesto no consigue leer la cadena.")
	case raiz == ([32]byte{}) || r.Raiz() != raiz:
		return false, no(http.StatusUnprocessableEntity, "raiz", "Esas no son las cuentas con las que se pagó esa época: no dan la raíz que está en la cadena.")
	}
	if err := a.alm.ponerTexto(e, r.Datos, t); err != nil {
		return false, a.averiado(err)
	}
	if s.Estado == ePagada { // ya se habían dado por perdidas; si no, la siguiente vuelta las encuentra y las apunta
		if err := a.guardarPagada(ctx, e, r.Datos[:]); err != nil {
			return false, a.averiado(err)
		}
	}
	a.reg.Info("alguien guardaba las cuentas de una época pagada que aquí faltaban", "epoca", e)
	return true, nil
}

// devueltas recuerda un rato la raíz de cada época: si no, cualquiera que mande cuentas falsas gastaría las lecturas de la cadena.
type devueltas struct {
	mu sync.Mutex
	m  map[uint32]raizVista
}

type raizVista struct {
	raiz  [32]byte
	hasta time.Time
}

func (d *devueltas) raiz(ctx context.Context, a *Asiento, e uint32) ([32]byte, error) {
	if x, hay := d.m[e]; hay && a.ahora().Before(x.hasta) {
		return x.raiz, nil
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	defer fin()
	r, err := a.c.Cadena.Raiz(c, e)
	if err == nil {
		if d.m == nil {
			d.m = map[uint32]raizVista{}
		}
		d.m[e] = raizVista{r, a.ahora().Add(a.t.Copiar)}
	}
	return r, err
}

// ConCuentas da las épocas pagadas cuyas cuentas enseña este puesto.
func (a *Asiento) ConCuentas() ([]uint32, error) {
	l := []uint32{}
	err := a.alm.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bEpocas).ForEach(func(k, v []byte) error {
			var s estadoEpoca
			if err := json.Unmarshal(v, &s); err != nil {
				return err
			}
			if s.Estado == ePagada && s.Datos != "" {
				l = append(l, binary.BigEndian.Uint32(k))
			}
			return nil
		})
	})
	return l, err
}

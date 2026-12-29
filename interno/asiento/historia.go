package asiento

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
)

// Quién repasa sale de los puntos con los que se pagó una época anterior (sección 4 del protocolo). Los nueve
// puestos tienen que usar los mismos. La cadena guarda para siempre la raíz de los pagos, que no dice los puntos;
// el sha256 de las cuentas solo lo enseña mientras se pueden vetar. Quien lo vio entonces lo recuerda; quien llega
// después, o ha perdido su disco, se fía de lo que enseñen más puestos.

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
	h       *libro.Referencia // nil = no hay ninguna época pagada a la que mirar
	firme   bool              // ya no puede cambiar
	perdida time.Time         // nadie conserva esas cuentas: cuándo se preguntó por última vez
}

// historiaSabida da la historia de una época sin salir de este ordenador. false = todavía no se sabe.
func (a *Asiento) historiaSabida(e uint32) (*libro.Referencia, bool) {
	if e < libro.EpocasHistoria {
		return nil, true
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
		return nil, nil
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
	case antes != nil && antes.h != nil && antes.h.Epoca == k && antes.perdida.IsZero():
		x.h = antes.h
	default:
		r, err := a.cuentasPagadas(ctx, k)
		if errors.Is(err, errPerdidas) { // vale lo mismo para todos: como si aún no hubiera trabajado nadie
			x.h, x.perdida = &libro.Referencia{Epoca: k}, a.ahora()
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
		if _, err := a.cuentasPagadas(ctx, f.proxima-1); err != nil && !errors.Is(err, errPerdidas) {
			return fmt.Errorf("no consigo comprobar las cuentas de la época %d: %w", f.proxima-1, err)
		}
		h.pagada = f.proxima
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

// referencia busca la última época pagada de las que ya lo estaban, por fecha, antes de empezar esta. firme es false
// si alguna de las que se saltan aún se podría pagar aunque este puesto no vea en ella nada que pagar.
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
		if s.Estado == ePagada {
			return k, true, firme, nil
		}
		if uint64(k) < mirado {
			continue // la cadena ya pasó de largo por ella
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
			if s.Estado != eSinInforme && s.Estado != eSaltada {
				return 0, false, false, errSinHistoria
			}
			firme = false // si se paga esta época, aquella ya no se podrá pagar
			continue
		}
		if err := a.apuntarPagada(ctx, k); err != nil {
			return 0, false, false, err
		}
		if s, _, err = a.alm.epoca(k); err != nil {
			return 0, false, false, err
		} else if s.Estado == ePagada {
			return k, true, firme, nil
		}
	}
	return 0, false, firme, nil
}

// errPerdidas: la red cambió de manos y ya nadie conserva las cuentas de una época pagada.
var errPerdidas = errors.New("esas cuentas se perdieron cuando la red cambió de manos")

// cuentasPagadas da el texto con el que se pagó una época, comprobado: las cuentas que este puesto rehízo, las que
// vio publicadas en la cadena o, si no, las que enseñan más puestos.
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
	dicho, hay := a.alm.dicho(e, raiz)
	if hay {
		s.Datos = fmt.Sprintf("%x", dicho)
	}
	if _, mias := a.alm.propuesta(e, idBytes(s.Datos)); hay || mias {
		if r, err := a.resumenPagado(e, s.Datos); !errors.Is(err, errNoEsta) {
			return r, err
		}
	}
	return a.preguntarCuentas(ctx, e, raiz, dicho, hay)
}

// preguntarCuentas pide a los demás el texto de unas cuentas pagadas. Si se sabe su sha256 vale solo ese; si no, gana
// el que enseñen más puestos. Un empate no decide nada: se volverá a preguntar.
func (a *Asiento) preguntarCuentas(ctx context.Context, e uint32, raiz, dicho [32]byte, sabido bool) (*libro.Resumen, error) {
	var mu sync.Mutex
	contestan, votos := 0, map[[32]byte]int{}
	leidas, textos := map[[32]byte]*libro.Resumen{}, map[[32]byte][]byte{}
	ruta := fmt.Sprintf("/v1/epocas/%d/resumen", e)
	if sabido {
		ruta += fmt.Sprintf("?datos=%x", dicho)
	}
	// De tres en tres: cada texto puede ocupar muchos megas.
	if err := enParalelo(ctx, 3, tipos.NumPuestos, func(i int) error {
		if i == a.yo {
			return nil
		}
		var t []byte
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		err := a.pedir(c, i, http.MethodGet, ruta, nil, &t, maxLista)
		fin()
		var z *Rechazo
		if err != nil && !(errors.As(err, &z) && z.Estado == http.StatusNotFound) {
			return nil
		}
		r, malo := libro.LeerResumen(t)
		mu.Lock()
		defer mu.Unlock()
		contestan++
		if err != nil || malo != nil || r.Epoca != e || r.Red != a.r.TextoRed() || r.Raiz() != raiz || sabido && r.Datos != dicho {
			return nil
		}
		if votos[r.Datos]++; votos[r.Datos] == 1 {
			leidas[r.Datos], textos[r.Datos] = r, t
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if contestan+1 < tipos.Quorum && !(sabido && len(votos) > 0) {
		return nil, fmt.Errorf("solo contestan %d de los otros puestos", contestan)
	}
	var mejor [32]byte
	empate := false
	for d, n := range votos {
		if m := votos[mejor]; n > m {
			mejor, empate = d, false
		} else if n == m {
			empate = true
		}
	}
	switch {
	case len(votos) == 0 && a.perdidasPara(e, a.ahora().Unix()):
		return nil, errPerdidas
	case len(votos) == 0:
		return nil, errors.New("ningún puesto las enseña")
	case empate:
		return nil, errors.New("los demás puestos enseñan cuentas distintas y ninguna gana")
	}
	if err := errors.Join(a.alm.ponerTexto(e, mejor, textos[mejor]), a.alm.ponerDicho(e, raiz, mejor)); err != nil {
		return nil, err
	}
	return leidas[mejor], a.guardarPagada(ctx, e, mejor[:])
}

// --- Lo que dijo la cadena de cada época: raíz de los pagos y sha256 de sus cuentas ---

func claveDicho(e uint32) []byte { return junta([]byte("dicho|"), n32(e)) }

func (m *almacen) ponerDicho(e uint32, raiz, datos [32]byte) error {
	v := junta(raiz[:], datos[:])
	igual := false
	m.db.View(func(tx *bolt.Tx) error { igual = bytes.Equal(tx.Bucket(bMeta).Get(claveDicho(e)), v); return nil })
	if igual {
		return nil
	}
	return m.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bMeta).Put(claveDicho(e), v) })
}

// dicho da el sha256 de las cuentas que tienen esa raíz. false si no se sabe, o si lo que se vio fue otro informe.
func (m *almacen) dicho(e uint32, raiz [32]byte) (datos [32]byte, hay bool) {
	m.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bMeta).Get(claveDicho(e)); len(v) == 64 && bytes.Equal(v[:32], raiz[:]) {
			copy(datos[:], v[32:])
			hay = true
		}
		return nil
	})
	return datos, hay
}

package asiento

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// El árbitro repite con su propio motor el intento sorteado de los trabajos. Alterna dos listas: los que algún
// voluntario puso en duda y todos los demás. Las dos van por un orden que sale del azar público y pesa según lo que
// el trabajo puede cobrar: cualquiera puede ver si evita alguno. A propósito, no adelanta a quien aún no tiene nada
// comprobado: bastaría con trabajar bien una vez. Para el final quedan los trabajos de quien ya está pillado en la
// misma época: no cobra lo que no le avalen, y el tiempo hace falta para los demás.
type arbitro struct {
	a   *Asiento
	k   *ecdsa.PrivateKey
	dir common.Address
	m   motor.Motor
	ej  []tipos.Ejercicio

	mu     sync.Mutex
	colas  [3][]*trabajoArbitro // 0: en duda; 1: los demás; 2: para el final
	sigue  int                  // de cuál de las dos primeras se saca el siguiente
	en     map[string]bool      // en alguna cola
	hasta  uint64               // primer turno todavía sin mirar
	otra   map[uint64]bool      // turnos con arbitrajes nuevos, de este árbitro o de otro
	epocas map[uint32]*pillados
	contar EstadoArbitro
}

// pillados en una época: quien tiene algún trabajo anulado y a quien se ha desmentido algún repaso.
type pillados struct{ anulados, senalados map[common.Address]bool }

type trabajoArbitro struct {
	id     string
	nodo   common.Address
	turno  uint64
	epoca  uint32
	orden  float64
	juicio libro.Juicio
}

// tareaArbitro es lo que queda en el disco de cada recibo mirado.
type tareaArbitro struct {
	Estado string       `json:"estado"` // firmado, entregado, imposible
	Fallos int          `json:"fallos,omitempty"`
	Sobre  *tipos.Sobre `json:"sobre,omitempty"`
	Turno  uint64       `json:"turno"`
}

const (
	arFirmado   = "firmado"
	arEntregado = "entregado"
	arImposible = "imposible"
	maxFallosAr = 3
	plazoAr     = 20 * time.Minute
)

// EstadoArbitro son cuentas desde que arrancó.
type EstadoArbitro struct {
	Cola       int    `json:"cola"`
	Marcados   int    `json:"marcados"` // en la cola porque alguien los puso en duda
	Bien       int    `json:"bien"`
	Duda       int    `json:"duda"`
	Mal        int    `json:"mal"`
	Imposibles int    `json:"imposibles"`
	SegMedio   int    `json:"segundos_por_trabajo"`
	Ultimo     string `json:"ultimo,omitempty"`
}

func nuevoArbitro(a *Asiento) (*arbitro, error) {
	k := a.c.ClaveArbitro
	if k == nil {
		k = a.c.Clave
	}
	x := &arbitro{a: a, k: k, dir: direccion(k), m: a.c.Motor, ej: a.c.Ejercicios, en: map[string]bool{}, otra: map[uint64]bool{}, epocas: map[uint32]*pillados{}}
	if !a.r.EsArbitro(x.dir) {
		return nil, fmt.Errorf("la clave del árbitro (%s) no está en la lista de árbitros de red.json", x.dir.Hex())
	}
	if len(x.ej) != a.r.Campana.N {
		return nil, errors.New("el árbitro necesita el banco de ejercicios completo")
	}
	return x, nil
}

func (x *arbitro) estado() EstadoArbitro {
	x.mu.Lock()
	defer x.mu.Unlock()
	e := x.contar
	e.Marcados = len(x.colas[0])
	e.Cola = e.Marcados + len(x.colas[1]) + len(x.colas[2])
	return e
}

// oir avisa de un arbitraje final nuevo: puede cambiar a quién se mira antes.
func (x *arbitro) oir(o *libro.Objeto) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.otra[o.Turno] = true
}

// colaDe dice en qué lista va un trabajo con lo que se sabe hasta ahora.
func (x *arbitro) colaDe(t *trabajoArbitro) int {
	if p := x.epocas[t.epoca]; p != nil {
		if p.anulados[t.nodo] || p.senalados[t.nodo] {
			return 2
		}
		t.juicio.Contar(p.senalados)
	}
	if t.juicio.EnDuda {
		return 0
	}
	return 1
}

func (m *almacen) tareaArbitro(id string) (t tareaArbitro, hay bool, err error) {
	err = m.db.View(func(tx *bolt.Tx) (err error) {
		hay, err = leerJSON(tx, bArbitro, idBytes(id), &t)
		return err
	})
	return t, hay, err
}

func (m *almacen) ponerTareaArbitro(id string, t tareaArbitro) error {
	return m.db.Update(func(tx *bolt.Tx) error { return ponerJSON(tx, bArbitro, idBytes(id), t) })
}

// firmados son los arbitrajes que aún no tienen seis acuses.
func (m *almacen) firmados(max int) (ids []string, l []tareaArbitro) {
	m.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bArbitro).ForEach(func(k, v []byte) error {
			var t tareaArbitro
			if len(l) < max && json.Unmarshal(v, &t) == nil && t.Estado == arFirmado && t.Sobre != nil {
				ids, l = append(ids, fmt.Sprintf("%x", k)), append(l, t)
			}
			return nil
		})
	})
	return ids, l
}

// uno hace como mucho un trabajo. Devuelve false si no hay nada que hacer.
func (x *arbitro) uno(ctx context.Context) (bool, error) {
	if err := x.entregarPendientes(ctx); err != nil {
		return false, err
	}
	if err := x.mirar(ctx); err != nil {
		return false, err
	}
	t := x.sacar()
	if t == nil {
		return false, nil
	}
	ini := time.Now()
	v, err := x.repetir(ctx, t)
	if ctx.Err() != nil {
		x.devolver(t)
		return false, ctx.Err()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if err != nil {
		x.contar.Ultimo = err.Error()
		return true, err
	}
	seg := int(time.Since(ini).Seconds() + 0.5)
	if x.contar.SegMedio == 0 {
		x.contar.SegMedio = seg
	}
	x.contar.SegMedio = (4*x.contar.SegMedio + seg) / 5
	switch v {
	case libro.Bien:
		x.contar.Bien++
	case libro.Duda:
		x.contar.Duda++
	case libro.Mal:
		x.contar.Mal++
	default:
		x.contar.Imposibles++
	}
	return true, nil
}

func (x *arbitro) sacar() *trabajoArbitro {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, i := range []int{x.sigue, 1 - x.sigue, 2} {
		if c := &x.colas[i]; len(*c) > 0 {
			if i < 2 {
				x.sigue = 1 - i
			}
			t := (*c)[0]
			*c = (*c)[1:]
			delete(x.en, t.id)
			return t
		}
	}
	return nil
}

func (x *arbitro) devolver(t *trabajoArbitro) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.en[t.id] {
		x.en[t.id] = true
		c := &x.colas[x.colaDe(t)]
		*c = append([]*trabajoArbitro{t}, *c...)
	}
}

// mirar añade a las colas los recibos de los turnos cuyo plazo de repaso ya ha terminado, y quita los que
// ya no llegarían a tiempo. Los turnos con arbitrajes nuevos se vuelven a mirar por si hay alguien más pillado.
func (x *arbitro) mirar(ctx context.Context) error {
	a := x.a
	ahora := a.ahora().Unix()
	actual, ok := a.r.EpocaEn(ahora)
	if !ok {
		return nil
	}
	margen := int64((2 * a.t.Copiar).Seconds()) + 1 // da tiempo a que los finales se repartan
	x.mu.Lock()
	t := x.hasta
	var turnos []uint64
	for y := range x.otra {
		if y < t { // los demás aún están por mirar
			turnos = append(turnos, y)
		}
	}
	clear(x.otra)
	x.mu.Unlock()
	if t == 0 {
		e := actual
		for e > 0 && a.r.CierreEntrega(e-1) > ahora {
			e--
		}
		t, _ = a.r.Turnos(e)
	}
	for ; a.r.LimiteDictamen(t)+margen < ahora; t++ {
		turnos = append(turnos, t)
	}
	var nuevos []*trabajoArbitro
	for i, t := range turnos {
		l, err := x.delTurno(ctx, t)
		if err = errors.Join(err, ctx.Err()); err != nil {
			x.mu.Lock()
			for _, y := range turnos[i:] { // se quedan para la próxima vez
				if y < x.hasta {
					x.otra[y] = true
				}
			}
			x.mu.Unlock()
			x.encolar(nuevos, ahora)
			return err
		}
		nuevos = append(nuevos, l...)
		x.mu.Lock()
		x.hasta = max(x.hasta, t+1)
		x.mu.Unlock()
	}
	x.encolar(nuevos, ahora)
	return nil
}

// encolar añade trabajos y pone cada uno en la lista que le toca con lo que se sabe ahora.
func (x *arbitro) encolar(nuevos []*trabajoArbitro, ahora int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, t := range nuevos {
		if !x.en[t.id] {
			x.en[t.id] = true
			x.colas[1] = append(x.colas[1], t)
		}
	}
	todos := slices.Concat(x.colas[:]...)
	slices.SortFunc(todos, func(p, q *trabajoArbitro) int {
		return cmp.Or(cmp.Compare(p.orden, q.orden), cmp.Compare(p.id, q.id))
	})
	clear(x.colas[:])
	for _, t := range todos {
		// Fuera de plazo ya no cuenta. Y la memoria tiene un tope: lo del final se deja.
		if c := &x.colas[x.colaDe(t)]; x.a.r.CierreEntrega(t.epoca) > ahora && len(*c) < 100000 {
			*c = append(*c, t)
		} else {
			delete(x.en, t.id)
		}
	}
	for e := range x.epocas {
		if x.a.r.CierreEntrega(e) <= ahora {
			delete(x.epocas, e)
		}
	}
}

// delTurno da los recibos finales de un turno que pueden cobrar algo y ningún árbitro ha mirado, y apunta a quién
// han pillado los árbitros en los demás.
func (x *arbitro) delTurno(ctx context.Context, t uint64) ([]*trabajoArbitro, error) {
	a := x.a
	e, ok := a.r.EpocaDeTurno(t)
	if !ok {
		return nil, nil
	}
	recibos, err := a.finalesDelTurno(t, tipos.TRecibo)
	if err != nil || len(recibos) == 0 {
		return nil, err
	}
	hablan := func(tipo string) (map[string][]*libro.Objeto, error) {
		l, err := a.finalesDelTurno(t, tipo)
		m := map[string][]*libro.Objeto{}
		for _, g := range l {
			m[g.O.Dictamen.Recibo] = append(m[g.O.Dictamen.Recibo], g.O)
		}
		return m, err
	}
	dict, err := hablan(tipos.TDictamen)
	if err != nil {
		return nil, err
	}
	arb, err := hablan(tipos.TArbitraje)
	if err != nil {
		return nil, err
	}
	azT, err := a.azarDe(ctx, a.r.RondaTareas(t))
	if err != nil {
		return nil, err
	}
	azR, err := a.azarDe(ctx, a.r.RondaRepaso(t))
	if err != nil {
		return nil, err
	}
	ref, err := a.historia(ctx, e)
	if err != nil && !errors.Is(err, errSinHistoria) { // si aún no se sabe quién repasa, nadie ha puesto nada en duda
		return nil, err
	}
	h := ref.Historia()
	a.altasMu.RLock()
	defer a.altasMu.RUnlock()
	activos := a.altas.PorCuenta(t + 1)
	var l []*trabajoArbitro
	contados := map[common.Address]bool{}
	for _, g := range recibos { // en orden de id: de cada ordenador cuenta el primero que vale
		o := g.O
		alta := a.altas.En(o.Quien, t)
		if contados[o.Quien] || a.r.Valido(o, alta, azT) != "" {
			continue
		}
		contados[o.Quien] = true
		j := a.r.Juzgar(o, alta.Alta.Cuenta, azR, h, activos, dict[o.ID], arb[o.ID])
		if len(arb[o.ID]) > 0 {
			x.apuntar(e, o.Quien, &j)
			continue
		}
		if h, hay, err := a.alm.tareaArbitro(o.ID); err != nil {
			return nil, err
		} else if hay && (h.Estado != "" || h.Fallos >= maxFallosAr) {
			continue
		}
		if j.Puntos == 0 {
			continue // ni la empresa ni lo que cualquiera adivina cobran: no hay nada que comprobar
		}
		j.Contar(nil)
		l = append(l, &trabajoArbitro{id: o.ID, nodo: o.Quien, turno: t, epoca: e, juicio: j, orden: sorteo.OrdenArbitro(azR, o.ID, j.Puntos)})
	}
	return l, nil
}

// apuntar guarda a quién deja pillado un recibo que ya ha mirado algún árbitro.
func (x *arbitro) apuntar(e uint32, autor common.Address, j *libro.Juicio) {
	x.mu.Lock()
	defer x.mu.Unlock()
	p := x.epocas[e]
	if p == nil {
		p = &pillados{map[common.Address]bool{}, map[common.Address]bool{}}
		x.epocas[e] = p
	}
	if j.Anulado {
		p.anulados[autor] = true
	}
	for _, n := range j.Desmentidos() {
		p.senalados[n] = true
	}
}

// finalesDelTurno da los objetos finales de un tipo, también los copiados de otros puestos.
func (a *Asiento) finalesDelTurno(t uint64, tipo string) ([]*registro, error) {
	regs, err := a.alm.registros(a.alm.delTurno(t, tipo, true))
	if err != nil {
		return nil, err
	}
	var l []*registro
	for _, g := range regs {
		if g.Final {
			l = append(l, g)
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].O.ID < l[j].O.ID })
	return l, nil
}

// repetir vuelve a calcular el intento sorteado de un recibo y firma lo que sale.
func (x *arbitro) repetir(ctx context.Context, t *trabajoArbitro) (string, error) {
	a := x.a
	c, fin := context.WithTimeout(ctx, plazoAr)
	defer fin()
	s, err := a.alm.sobre(t.id)
	if err != nil {
		return "", err
	}
	var rec tipos.Recibo
	ab, err := sobre.AbrirEn(s, tipos.TRecibo, &rec)
	if err != nil {
		return "", err
	}
	azT, err := a.azarDe(c, a.r.RondaTareas(t.turno))
	if err != nil {
		return "", err
	}
	q := t.juicio.Toca
	ta := rec.Tareas[q.J]
	n, id := a.r.Ejercicio(t.turno, azT, ab.Quien, q.J)
	if id != ta.E || x.ej[n].ID != id {
		return "", errors.New("el banco de ejercicios no coincide con el recibo")
	}
	rev, veredicto, err := x.medir(c, x.ej[n], ta.R[q.A], t.turno, azT, ab.Quien, q.J, q.A)
	if err == nil && veredicto == libro.Mal {
		// Antes de quitarle nada a nadie se repite entero, y vale lo que salga la segunda vez: un cálculo averiado
		// puede dar «mal» a un trabajo bueno, pero no «bien» a uno inventado.
		rev, veredicto, err = x.medir(c, x.ej[n], ta.R[q.A], t.turno, azT, ab.Quien, q.J, q.A)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		h, _, e := a.alm.tareaArbitro(t.id)
		if e != nil {
			return "", e
		}
		h.Turno, h.Fallos = t.turno, h.Fallos+1
		if h.Fallos >= maxFallosAr {
			h.Estado = arImposible // sin poder repetirlo no se acusa a nadie
			a.reg.Warn("no consigo repetir un trabajo; lo dejo sin comprobar", "recibo", t.id, "error", err)
			return "", a.alm.ponerTareaArbitro(t.id, h)
		}
		if e := a.alm.ponerTareaArbitro(t.id, h); e != nil {
			return "", e
		}
		x.devolver(t)
		return "", fmt.Errorf("no he podido repetir un trabajo: %w", err)
	}
	f, err := sobre.Cerrar(x.k, tipos.TArbitraje, tipos.Dictamen{V: 1, Red: a.r.TextoRed(), Nodo: texto(x.dir), Turno: t.turno, Recibo: t.id, J: q.J, A: q.A, Revision: rev, Veredicto: veredicto})
	if err != nil {
		return "", err
	}
	if veredicto != libro.Bien {
		a.reg.Info("un trabajo repetido no sale igual", "recibo", t.id, "veredicto", veredicto, "suma_m", rev.SumaM, "suma_w", rev.SumaW, "max_d", rev.MaxD)
	}
	h := tareaArbitro{Estado: arFirmado, Sobre: &f, Turno: t.turno}
	if err := a.alm.ponerTareaArbitro(t.id, h); err != nil {
		return "", err
	}
	return veredicto, x.entregar(ctx, t.id, h)
}

func (x *arbitro) medir(ctx context.Context, ej tipos.Ejercicio, r tipos.Intento, turno uint64, azT [32]byte, autor common.Address, j, intento int) (tipos.Revision, string, error) {
	a := x.a
	entrada, err := motor.Entrada(ctx, x.m, a.r.Manifiesto, nodo.MensajesDe(ej))
	if err != nil {
		return tipos.Revision{}, "", err
	}
	p, err := nodo.PeticionDe(entrada, a.r.Manifiesto, a.r.Campana, ej.ID, a.c.Red.Manifiesto, turno, azT, autor, j, intento)
	if err != nil {
		return tipos.Revision{}, "", err
	}
	v, err := x.m.Revisar(ctx, p, motor.Respuesta{Fichas: r.F, Fin: r.X})
	if err != nil {
		return v, "", err
	}
	v.Dicha = r.W
	return v, motor.Veredicto(v, a.r.TMil(), a.r.Manifiesto.Umbrales), nil
}

func (x *arbitro) entregarPendientes(ctx context.Context) error {
	ids, l := x.a.alm.firmados(50)
	for i := range l {
		if err := x.entregar(ctx, ids[i], l[i]); err != nil {
			return err
		}
	}
	return nil
}

type cuerpoAcuse struct {
	Acuse tipos.Sobre `json:"acuse"`
}

// entregar reparte un arbitraje a los nueve puestos y, con seis acuses, su prueba de final.
func (x *arbitro) entregar(ctx context.Context, id string, t tareaArbitro) error {
	a := x.a
	b, err := sobre.B64.DecodeString(t.Sobre.C)
	if err != nil {
		return err
	}
	if e, ok := a.r.EpocaDeTurno(t.Turno); !ok || a.ahora().Unix() > a.r.CierreEntrega(e) {
		t.Estado = arEntregado // fuera de plazo: ya no cuenta para nadie
		return a.alm.ponerTareaArbitro(id, t)
	}
	f := tipos.Final{ID: sobre.ID(b), T: tipos.TArbitraje}
	mio, err := a.Recibir(ctx, *t.Sobre, a.ahora())
	if err != nil {
		return fmt.Errorf("no he podido guardar un arbitraje propio: %w", err)
	}
	var acuses [tipos.NumPuestos]*tipos.Sobre
	acuses[a.yo] = &mio
	a.aTodos(ctx, 3*a.t.Peticion, func(ctx context.Context, i int) error {
		var r cuerpoAcuse
		if err := a.pedir(ctx, i, http.MethodPost, "/v1/objetos", cuerpoSobre{*t.Sobre}, &r, 64<<10); err != nil {
			return err
		}
		y, err := a.r.LeerAcuse(r.Acuse)
		if err != nil || y.Puesto != i || y.ID != f.ID {
			return errors.New("acuse que no es de ese puesto")
		}
		acuses[i] = &r.Acuse
		return nil
	})
	for _, s := range acuses {
		if s != nil {
			f.Acuses = append(f.Acuses, *s)
		}
	}
	if len(f.Acuses) < tipos.Quorum {
		return fmt.Errorf("un arbitraje solo tiene %d acuses; se volverá a intentar", len(f.Acuses))
	}
	if _, err := a.GuardarFinal(ctx, f, false); err != nil {
		return err
	}
	a.aTodos(ctx, 3*a.t.Peticion, func(ctx context.Context, i int) error {
		return a.pedir(ctx, i, http.MethodPost, "/v1/finales", f, nil, 64<<10)
	})
	t.Estado, t.Sobre = arEntregado, nil // los puestos ya lo tienen
	return a.alm.ponerTareaArbitro(id, t)
}

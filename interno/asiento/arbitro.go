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
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// Arbitrar es repetir con motor propio el intento sorteado de los trabajos. Lo hace un árbitro de red.json. Si callan todos,
// lo hacen quienes ocupan los puestos, y entonces solo cuenta lo que digan seis. Se alternan dos listas: los trabajos que
// algún voluntario puso en duda y todos los demás. Las dos van por un orden que sale del azar público y pesa según lo que
// el trabajo puede cobrar: cualquiera puede ver si se evita alguno. A propósito, no adelanta a quien aún no tiene nada
// comprobado: bastaría con trabajar bien una vez. Para el final quedan los trabajos de quien ya está pillado en la
// misma época: no cobra lo que no le avalen, y el tiempo hace falta para los demás.
type arbitro struct {
	a *Asiento

	mu      sync.Mutex
	colas   [3][]*trabajoArbitro // 0: en duda; 1: los demás; 2: para el final
	sigue   int                  // de cuál de las dos primeras se saca el siguiente
	en      map[string]bool      // en alguna cola
	hasta   uint64               // primer turno todavía sin mirar
	otra    map[uint64]bool      // turnos ya mirados en los que hay algo nuevo
	epocas  map[uint32]*pillados
	oidoRed int64     // ms del último arbitraje de un árbitro de red.json
	modelo  string    // con cuál se está arbitrando
	cambia  int64     // hasta cuándo se sigue con él, si queda algo suyo
	reparto time.Time // no volver antes a intentar lo que no se dejó entregar
	contar  EstadoArbitro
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
	Estado string          `json:"estado"` // vacío = a medias; firmado, entregado, imposible
	Fallos int             `json:"fallos,omitempty"`
	Avance *motor.Avance   `json:"avance,omitempty"` // por dónde va la cuenta
	Otra   bool            `json:"otra,omitempty"`   // salió «mal» y se está repitiendo entera
	Dice   *tipos.Dictamen `json:"dice,omitempty"`   // lo que ha salido, sin decir quién lo firma
	Firman []int           `json:"firman,omitempty"` // puestos que ya lo han firmado; 0 = el árbitro de red.json
	Sobres []tipos.Sobre   `json:"sobres,omitempty"` // firmados que aún no tienen seis acuses
	Turno  uint64          `json:"turno"`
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
	Puestos    int    `json:"puestos,omitempty"` // por cuántos puestos habla; 0 = es un árbitro de red.json
	Espera     bool   `json:"espera,omitempty"`  // no hace nada: trabajan los de red.json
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
	if k := a.c.ClaveArbitro; k != nil && !a.r.EsArbitro(direccion(k)) {
		return nil, fmt.Errorf("la clave del árbitro (%s) no está en la lista de árbitros de red.json", direccion(k).Hex())
	}
	if a.r.Vigencias()[0].Trabajos[0].Ejercicios() == nil {
		return nil, errors.New("el árbitro necesita el banco de ejercicios completo")
	}
	return &arbitro{a: a, en: map[string]bool{}, otra: map[uint64]bool{}, epocas: map[uint32]*pillados{}}, nil
}

// firmante es alguien con cuya clave arbitra este programa: un árbitro de red.json (puesto 0) o quien ocupa un puesto, de 1 a 9.
type firmante struct {
	k      *ecdsa.PrivateKey
	quien  common.Address
	puesto int
}

// firmantes con los que se puede arbitrar ahora. Un árbitro de red.json se basta solo.
func (x *arbitro) firmantes() (l []firmante) {
	a := x.a
	if k := a.c.ClaveArbitro; k != nil {
		return []firmante{{k, direccion(k), 0}}
	}
	claves := []*ecdsa.PrivateKey{a.c.Clave}
	if a.c.Puestos != nil {
		claves = a.c.Puestos()
	}
	for _, k := range claves {
		if i, ok := a.r.Sillas().Silla(direccion(k)); ok {
			l = append(l, firmante{k, direccion(k), i + 1})
		}
	}
	return l
}

// callan dice si hace 1 DIA que no se sabe nada de ningún árbitro de red.json. Hasta entonces los puestos no gastan cálculo.
func (x *arbitro) callan(ahora int64) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return ahora-max(x.oidoRed/1000, x.a.r.InicioEpoca(0)) > x.a.c.Red.Perfil.Dia
}

func (x *arbitro) estado() EstadoArbitro {
	f, calla := x.firmantes(), x.callan(x.a.ahora().Unix())
	x.mu.Lock()
	defer x.mu.Unlock()
	e := x.contar
	e.Marcados = len(x.colas[0])
	e.Cola = e.Marcados + len(x.colas[1]) + len(x.colas[2])
	if len(f) == 0 || f[0].puesto > 0 {
		e.Puestos, e.Espera = len(f), !calla
	}
	return e
}

// oir avisa de un objeto final nuevo que puede cambiar a quién se mira: un arbitraje, o un trabajo que llega tarde.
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
			if len(l) < max && json.Unmarshal(v, &t) == nil && t.Estado == arFirmado {
				ids, l = append(ids, fmt.Sprintf("%x", k)), append(l, t)
			}
			return nil
		})
	})
	return ids, l
}

// uno hace como mucho un trabajo. Devuelve false si no hay nada que hacer.
func (x *arbitro) uno(ctx context.Context) (bool, error) {
	noEntra := x.entregarPendientes(ctx) // si no se dejan entregar se guardan, y mientras tanto se sigue
	if err := errors.Join(x.mirar(ctx), ctx.Err()); err != nil {
		return false, err
	}
	t := x.sacar()
	if t == nil {
		return false, noEntra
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
	return true, noEntra
}

// sacar da el siguiente trabajo que le toca a este árbitro, o nil.
func (x *arbitro) sacar() *trabajoArbitro {
	firman, ahora := x.firmantes(), x.a.ahora().Unix()
	if len(firman) == 0 || firman[0].puesto > 0 && !x.callan(ahora) {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	modelo := func(t *trabajoArbitro) string {
		if l := x.a.r.Vigencia(t.turno).Trabajos; len(l) > 0 {
			return l[0].SHAManifiesto
		}
		return ""
	}
	toca := func(t *trabajoArbitro) bool { return x.leToca(t, firman[0], ahora) }
	vale := toca
	// Cambiar de IA tarda: mientras quede algo del mismo modelo se sigue con él una hora, y entonces se vuelve a mirar qué va antes.
	mismo := func(t *trabajoArbitro) bool { return modelo(t) == x.modelo && toca(t) }
	if ahora < x.cambia && slices.ContainsFunc(x.colas[:], func(c []*trabajoArbitro) bool { return slices.ContainsFunc(c, mismo) }) {
		vale = mismo
	}
	for _, i := range []int{x.sigue, 1 - x.sigue, 2} {
		c := &x.colas[i]
		n := slices.IndexFunc(*c, vale)
		if n < 0 {
			continue
		}
		if i < 2 {
			x.sigue = 1 - i
		}
		t := (*c)[n]
		if m := modelo(t); m != x.modelo || ahora >= x.cambia {
			x.modelo, x.cambia = m, ahora+max(x.a.c.Red.Perfil.Dia/24, 1)
		}
		*c = slices.Delete(*c, n, n+1)
		delete(x.en, t.id)
		return t
	}
	return nil
}

// leToca dice si ese trabajo es ya de este árbitro. Los de red.json se los reparten por el resumen del recibo, para no hacer
// dos veces lo mismo. Si a su árbitro no le ha dado tiempo en 1 DIA lo puede coger el siguiente de la lista, y así hasta
// dar la vuelta: si uno se cae, los demás hacen lo suyo. Los puestos miran todos lo mismo: hacen falta seis.
func (x *arbitro) leToca(t *trabajoArbitro, f firmante, ahora int64) bool {
	red := x.a.c.Red
	yo := slices.IndexFunc(red.Arbitros, func(d string) bool { return common.HexToAddress(d) == f.quien })
	if f.puesto > 0 || yo < 0 {
		return true
	}
	n := len(red.Arbitros)
	detras := (yo - sorteo.Reparto(t.id, n) + n) % n
	return ahora >= x.a.r.LimiteDictamen(t.turno)+int64(detras)*red.Perfil.Dia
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
// ya no llegarían a tiempo. Los turnos en los que hay algo nuevo se vuelven a mirar.
func (x *arbitro) mirar(ctx context.Context) error {
	a := x.a
	ahora := a.ahora().Unix()
	if _, ok := a.r.EpocaEn(ahora); !ok {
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
	if t == 0 { // desde la época más antigua sin cerrar en la que se puede arbitrar
		for _, e := range a.abiertas() {
			if a.r.EntregaHasta(e) > ahora {
				t, _ = a.r.Turnos(e)
			}
		}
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
		for i := range x.colas { // la lista nueva es la buena: quizá otro ya ha hablado de alguno
			x.colas[i] = slices.DeleteFunc(x.colas[i], func(y *trabajoArbitro) bool {
				if y.turno == t {
					delete(x.en, y.id)
				}
				return y.turno == t
			})
		}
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
		if c := &x.colas[x.colaDe(t)]; x.a.r.EntregaHasta(t.epoca) > ahora && len(*c) < 100000 {
			*c = append(*c, t)
		} else {
			delete(x.en, t.id)
		}
	}
	for e := range x.epocas {
		if x.a.r.EntregaHasta(e) <= ahora {
			delete(x.epocas, e)
		}
	}
}

// delTurno da los recibos finales de un turno que pueden cobrar algo y sobre los que falta que hable este árbitro, y apunta
// a quién han pillado los árbitros en los demás.
func (x *arbitro) delTurno(ctx context.Context, t uint64) ([]*trabajoArbitro, error) {
	a := x.a
	e, ok := a.r.EpocaDeTurno(t)
	if !ok {
		return nil, nil
	}
	if s, _, err := a.alm.epoca(e); err != nil || s.Estado != "" && s.Estado != ePublicada {
		return nil, err // ya cerrada
	}
	recibos, err := a.finalesDelTurno(t, tipos.TRecibo)
	if err != nil || len(recibos) == 0 {
		return nil, err
	}
	hablan := func(tipo string) (map[string][]*libro.Objeto, error) {
		l, err := a.finalesDelTurno(t, tipo)
		m := map[string][]*libro.Objeto{}
		for _, g := range l {
			if m[g.O.Dictamen.Recibo] = append(m[g.O.Dictamen.Recibo], g.O); tipo == tipos.TArbitraje && g.O.Dictamen.Puesto == 0 {
				x.mu.Lock()
				x.oidoRed = max(x.oidoRed, g.Ms)
				x.mu.Unlock()
			}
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
	h, firman := ref.Historia(), x.firmantes()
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
		}
		if j.Puntos == 0 || dicho(arb[o.ID], firman) {
			continue // ni la empresa ni lo que cualquiera adivina cobran: no hay nada que comprobar
		}
		if h, hay, err := a.alm.tareaArbitro(o.ID); err != nil {
			return nil, err
		} else if hay && (h.Estado == arImposible || h.Dice != nil && !slices.ContainsFunc(firman, func(f firmante) bool { return !slices.Contains(h.Firman, f.puesto) })) {
			continue
		}
		j.Contar(nil)
		l = append(l, &trabajoArbitro{id: o.ID, nodo: o.Quien, turno: t, epoca: e, juicio: j, orden: sorteo.OrdenArbitro(azR, o.ID, j.Puntos)})
	}
	return l, nil
}

// dicho dice si sobre un recibo ya no hace falta que hablen estos: lo ha hecho un árbitro de red.json, ellos mismos o seis puestos.
func dicho(arb []*libro.Objeto, firman []firmante) bool {
	hablan, iguales := map[int]bool{}, map[string]int{}
	for _, o := range arb {
		d := o.Dictamen
		if d.Puesto == 0 {
			return true
		}
		if !hablan[d.Puesto] {
			iguales[d.Veredicto]++
		}
		if hablan[d.Puesto] = true; iguales[d.Veredicto] >= tipos.Quorum {
			return len(firman) == 0 || firman[0].puesto > 0
		}
	}
	return !slices.ContainsFunc(firman, func(f firmante) bool { return !hablan[f.puesto] })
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

// repetir vuelve a calcular el intento sorteado de un recibo, si hace falta, y firma lo que sale.
func (x *arbitro) repetir(ctx context.Context, t *trabajoArbitro) (string, error) {
	a := x.a
	h, _, err := a.alm.tareaArbitro(t.id)
	if err != nil {
		return "", err
	}
	if h.Turno = t.turno; h.Dice == nil {
		if err := x.calcular(ctx, t, &h); err != nil || h.Dice == nil {
			return "", err
		}
	}
	for _, f := range x.firmantes() {
		if slices.Contains(h.Firman, f.puesto) {
			continue
		}
		d := *h.Dice
		d.Nodo, d.Puesto = texto(f.quien), f.puesto
		s, err := sobre.Cerrar(f.k, tipos.TArbitraje, d)
		if err != nil {
			return "", err
		}
		h.Firman, h.Sobres = append(h.Firman, f.puesto), append(h.Sobres, s)
	}
	h.Estado = arFirmado
	if err := a.alm.ponerTareaArbitro(t.id, h); err != nil {
		return "", err
	}
	return h.Dice.Veredicto, x.entregar(ctx, t.id, h)
}

// calcular repite el intento sorteado y deja en h lo que sale. Si se corta, lo hecho queda en el disco y otro rato, u otro
// día, sigue por donde iba. Lo que no se termina no dice nada de nadie: ni bien ni mal.
func (x *arbitro) calcular(ctx context.Context, t *trabajoArbitro, h *tareaArbitro) error {
	a := x.a
	c, fin := context.WithTimeout(ctx, plazoAr)
	defer fin()
	s, err := a.alm.sobre(t.id)
	if err != nil {
		return err
	}
	var rec tipos.Recibo
	ab, err := sobre.AbrirEn(s, tipos.TRecibo, &rec)
	if err != nil {
		return err
	}
	azT, err := a.azarDe(c, a.r.RondaTareas(t.turno))
	if err != nil {
		return err
	}
	q := t.juicio.Toca
	ta := rec.Tareas[q.J]
	w := a.r.Trabajo(t.turno, rec.Campana)
	if w == nil || w.Ejercicios() == nil {
		return errors.New("no tengo los ejercicios con los que se hizo ese recibo")
	}
	n, id := w.Ejercicio(a.r.Liquidador, t.turno, azT, ab.Quien, q.J)
	if id != ta.E {
		return errors.New("el banco de ejercicios no coincide con el recibo")
	}
	guardar := func() {
		if err := a.alm.ponerTareaArbitro(t.id, *h); err != nil {
			a.problema("disco", "no puedo guardar por dónde va un repaso", err)
		}
	}
	for {
		if h.Avance == nil {
			h.Avance = &motor.Avance{}
		}
		h.Avance.Guardar = guardar
		antes := h.Avance.Hechas
		rev, veredicto, err := x.medir(c, w, w.Ejercicios()[n], ta.R[q.A], h.Avance, t.turno, azT, ab.Quien, q.J, q.A)
		if err == nil && veredicto == libro.Mal && !h.Otra {
			// Antes de quitarle nada a nadie se repite entero, y vale lo que salga la segunda vez: un cálculo averiado
			// puede dar «mal» a un trabajo bueno, pero no «bien» a uno inventado.
			h.Otra, h.Avance = true, nil
			continue
		}
		if err == nil {
			if veredicto != libro.Bien {
				a.reg.Info("un trabajo repetido no sale igual", "recibo", t.id, "veredicto", veredicto, "suma_m", rev.SumaM, "suma_w", rev.SumaW, "max_d", rev.MaxD)
			}
			h.Avance = nil
			h.Dice = &tipos.Dictamen{V: 1, Red: a.r.TextoRed(), Turno: t.turno, Recibo: t.id, J: q.J, A: q.A, Revision: rev, Veredicto: veredicto}
			return nil
		}
		if ctx.Err() == nil && h.Avance.Hechas == antes { // ni ha avanzado
			h.Fallos++
		}
		if h.Fallos >= maxFallosAr {
			h.Estado, h.Avance = arImposible, nil // sin poder repetirlo no se acusa a nadie, ni se avala
			a.reg.Warn("no consigo repetir un trabajo; lo dejo sin comprobar", "recibo", t.id, "error", err)
			return a.alm.ponerTareaArbitro(t.id, *h)
		}
		guardar()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		x.devolver(t)
		return fmt.Errorf("no he podido terminar de repetir un trabajo: %w", err)
	}
}

func (x *arbitro) medir(ctx context.Context, w *libro.Trabajo, ej tipos.Ejercicio, r tipos.Intento, v *motor.Avance, turno uint64, azT [32]byte, autor common.Address, j, intento int) (tipos.Revision, string, error) {
	m := x.a.c.Motor(w)
	entrada, err := motor.Entrada(ctx, m, w.Manifiesto, nodo.MensajesDe(ej))
	if err != nil {
		return tipos.Revision{}, "", err
	}
	p, err := nodo.PeticionDe(entrada, w.Manifiesto, w.Campana, ej.ID, w.SHAManifiesto, turno, azT, autor, j, intento)
	if err != nil {
		return tipos.Revision{}, "", err
	}
	rev, err := m.Revisar(ctx, p, motor.Respuesta{Fichas: r.F, Fin: r.X, Avance: v})
	if err != nil {
		return rev, "", err
	}
	rev.Dicha = r.W
	return rev, motor.Veredicto(rev, w.TMil(), w.Manifiesto.Umbrales), nil
}

// entregarPendientes vuelve a intentar lo que no llegó a seis acuses. Si sigue sin poder, lo deja para dentro de un rato.
func (x *arbitro) entregarPendientes(ctx context.Context) error {
	if x.a.ahora().Before(x.reparto) {
		return nil
	}
	ids, l := x.a.alm.firmados(50)
	var fallos error
	for i := range l {
		if err := x.entregar(ctx, ids[i], l[i]); err != nil {
			fallos = err
		}
	}
	if fallos != nil {
		x.reparto = x.a.ahora().Add(x.a.t.Copiar)
	}
	return fallos
}

type cuerpoAcuse struct {
	Acuse tipos.Sobre `json:"acuse"`
}

// entregar reparte lo que se ha firmado sobre un recibo. Lo que no llega a seis acuses se queda para otra vez.
func (x *arbitro) entregar(ctx context.Context, id string, t tareaArbitro) error {
	a := x.a
	e, ok := a.r.EpocaDeTurno(t.Turno)
	s, _, err := a.alm.epoca(e)
	if err != nil {
		return err
	}
	if !ok || a.ahora().Unix() > a.r.EntregaHasta(e) || s.Estado != "" && s.Estado != ePublicada {
		t.Estado, t.Sobres = arEntregado, nil // fuera de plazo: ya no cuenta para nadie
		return a.alm.ponerTareaArbitro(id, t)
	}
	fallos := make([]error, len(t.Sobres))
	for i := range fallos {
		fallos[i] = errors.New("sin entregar")
	}
	enParalelo(ctx, len(fallos), len(fallos), func(i int) error { fallos[i] = x.repartir(ctx, t.Sobres[i]); return nil })
	var quedan []tipos.Sobre
	var fallo error
	for i, err := range fallos {
		if err != nil {
			quedan, fallo = append(quedan, t.Sobres[i]), err
		}
	}
	if t.Sobres = quedan; len(quedan) == 0 {
		t.Estado = arEntregado // los puestos ya lo tienen
	}
	return errors.Join(fallo, a.alm.ponerTareaArbitro(id, t))
}

// repartir lleva un arbitraje a los nueve puestos y, con seis acuses, su prueba de final.
func (x *arbitro) repartir(ctx context.Context, s tipos.Sobre) error {
	a := x.a
	b, err := sobre.B64.DecodeString(s.C)
	if err != nil {
		return err
	}
	f := enlace.FinalCompleto{Final: tipos.Final{ID: sobre.ID(b), T: tipos.TArbitraje}, Sobre: &s}
	var acuses [tipos.NumPuestos]*tipos.Sobre
	if a.yo != SinPuesto {
		mio, err := a.Recibir(ctx, s, a.ahora())
		if err != nil {
			return fmt.Errorf("no he podido guardar un arbitraje propio: %w", err)
		}
		acuses[a.yo] = &mio
	}
	a.aTodos(ctx, 3*a.t.Peticion, func(ctx context.Context, i int) error {
		var r cuerpoAcuse
		if err := a.pedir(ctx, i, http.MethodPost, "/v1/objetos", cuerpoSobre{s}, &r, 64<<10); err != nil {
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
	if _, err := a.guardarCompleto(ctx, f, false); err != nil {
		return err
	}
	a.aTodos(ctx, 3*a.t.Peticion, func(ctx context.Context, i int) error {
		return a.pedir(ctx, i, http.MethodPost, "/v1/finales", f.Final, nil, 64<<10)
	})
	return nil
}

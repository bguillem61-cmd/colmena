package asiento

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const (
	maxSobre      = 3 << 20   // un recibo de 2 MB en base64 y su envoltorio, ya descomprimido
	maxLista      = 128 << 20 // listas de identificadores y resúmenes: el de 100.000 recibos con sus repasos ocupa 63 MB
	porLista      = 20000     // identificadores por respuesta cuando se pide solo lo nuevo
	maxReintentos = 12
	codPronto     = "pronto" // nadie enseña un trabajo hasta que acaba su plazo de entrega
)

// errPronto: lo que sigue en la lista de ese puesto es demasiado reciente. Se vuelve a pedir en otra vuelta.
var errPronto = errors.New("todavía no enseñan los trabajos más recientes")

// acusePublico es el acuse que un puesto dio a un objeto, sin repetir lo que ya se sabe.
type acusePublico struct {
	ID string `json:"id"`
	T  string `json:"t"`
	Ms int64  `json:"ms"`
	F  []byte `json:"f"`
}

type listaIDs struct {
	IDs   []string `json:"ids"`
	Sigue uint64   `json:"sigue"`
}

type listaAcuses struct {
	Acuses []acusePublico `json:"acuses"`
	Sigue  uint64         `json:"sigue"`
}

type lugarCopia struct {
	puesto int
	quien  common.Address // si cambia de manos, su lista es otra y empieza de cero
	epoca  uint32
	acuses bool
}

func (a *Asiento) lugar(i int, e uint32, acuses bool) lugarCopia {
	return lugarCopia{i, a.r.Sillas().Titular(i).Quien, e, acuses}
}

// copias recuerda por dónde iba con cada puesto. Solo vive en memoria: al arrancar se empieza de cero.
type copias struct {
	mu     sync.Mutex
	sigue  map[lugarCopia]uint64
	peor   map[string]int // ids que no se dejan copiar: veces que ha fallado
	vuelta int
	mudos  int // vueltas seguidas en las que no contestan bastantes puestos
	ult    time.Time
}

func (c *copias) desde(l lugarCopia) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sigue[l]
}

func (c *copias) avanzar(l lugarCopia, n uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sigue == nil {
		c.sigue = map[lugarCopia]uint64{}
	}
	if len(c.sigue) > 20000 {
		clear(c.sigue) // solo cuesta volver a comparar listas
	}
	c.sigue[l] = n
}

// fallado apunta un id que no se deja copiar y dice si merece la pena insistir.
func (c *copias) fallado(id string, sumar bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peor == nil || len(c.peor) > 50000 {
		c.peor = map[string]int{}
	}
	if sumar {
		c.peor[id]++
	}
	return c.peor[id] < maxReintentos
}

// abiertas son las épocas cuyos mensajes todavía pueden cambiar unas cuentas, de la más nueva a la más
// vieja, incluida la siguiente: hay altas que se firman antes de que empiece.
func (a *Asiento) abiertas() []uint32 {
	actual, ok := a.r.EpocaEn(a.ahora().Unix())
	if !ok {
		return []uint32{0}
	}
	l := []uint32{actual + 1, actual}
	for e := int64(actual) - 1; e >= 0; e-- {
		s, _, err := a.alm.epoca(uint32(e))
		if err != nil || s.Estado != "" && s.Estado != ePublicada || a.yo == SinPuesto && a.r.EntregaHasta(uint32(e)) < a.ahora().Unix() {
			break
		}
		l = append(l, uint32(e))
	}
	return l
}

// copiar pregunta a los demás qué finales y acuses nuevos tienen. Lo reciente, siempre; lo viejo, de vez
// en cuando.
func (a *Asiento) copiar(ctx context.Context) {
	a.copias.mu.Lock()
	if a.ahora().Sub(a.copias.ult) < a.t.Copiar {
		a.copias.mu.Unlock()
		return
	}
	a.copias.ult = a.ahora()
	a.copias.vuelta++
	n := a.copias.vuelta
	a.copias.mu.Unlock()
	l := a.abiertas()
	if len(l) > 3 && n%6 != 1 {
		l = l[:3]
	}
	de := func(ctx context.Context, i int) error {
		for _, e := range l {
			if _, err := a.copiarFinales(ctx, i, e, false); err != nil {
				return err
			}
			if a.yo == SinPuesto {
				continue
			}
			if err := a.copiarAcuses(ctx, i, e); err != nil {
				return err
			}
		}
		return nil
	}
	var errs [tipos.NumPuestos]error
	if a.yo != SinPuesto {
		errs = a.aTodos(ctx, 4*a.t.Peticion, de)
	} else { // a quien solo arbitra le falta todo: de uno en uno, para no bajar nueve veces lo mismo
		for _, i := range rand.Perm(tipos.NumPuestos) {
			errs[i] = de(ctx, i)
			a.marcha.visto(i, errs[i], a.ahora())
		}
	}
	caidos := 0
	for i, err := range errs {
		if i != a.yo && err != nil {
			caidos++
		}
	}
	if ctx.Err() != nil {
		return
	}
	a.copias.mu.Lock()
	if a.copias.mudos++; caidos <= tipos.NumPuestos-tipos.Quorum {
		a.copias.mudos = 0
	}
	seguidas := a.copias.mudos
	a.copias.mu.Unlock()
	if seguidas == 0 {
		a.resuelto("puestos")
	} else if seguidas > 1 { // a la primera puede ser que ellos acaben de encenderse, o yo
		a.problema("puestos", fmt.Sprintf("%d de los otros puestos no contestan: mientras tanto no se puede aprobar ningún pago nuevo. Lo vuelvo a intentar solo", caidos), nil)
	}
}

// faltan filtra los ids que aquí todavía no son finales.
func (a *Asiento) faltan(ids []string) ([]string, error) {
	var r []string
	regs, err := a.alm.registros(ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if g := regs[id]; (g == nil || !g.Final) && libro.EsID(id) {
			r = append(r, id)
		}
	}
	return r, nil
}

// copiarFinales trae de un puesto los finales de una época que aquí faltan. Con todos = true no se fía de
// lo ya mirado y compara la lista entera.
func (a *Asiento) copiarFinales(ctx context.Context, i int, e uint32, todos bool) (int, error) {
	lugar := a.lugar(i, e, false)
	desde := a.copias.desde(lugar)
	if todos {
		desde = 0
	}
	var l listaIDs
	ruta := fmt.Sprintf("/v1/finales?epoca=%d", e)
	if desde > 0 {
		ruta += fmt.Sprintf("&desde=%d", desde)
	}
	c, fin := context.WithTimeout(ctx, a.t.Peticion)
	err := a.pedir(c, i, http.MethodGet, ruta, nil, &l, maxLista)
	fin()
	if err != nil {
		return 0, err
	}
	faltan, err := a.faltan(l.IDs)
	if err != nil {
		return 0, err
	}
	n := 0
	if len(faltan) > porPaquete && (desde == 0 || a.yo != SinPuesto) { // ha estado apagado mucho rato: se baja todo de una vez
		if n, err = a.copiarPaquete(ctx, i, e, faltan); err == nil {
			faltan, err = a.faltan(faltan)
		}
		if err != nil {
			return n, err
		}
	}
	m, err := a.copiarIDs(ctx, i, faltan, !todos)
	n += m
	if errors.Is(err, errPronto) {
		return n, nil
	}
	if err == nil && l.Sigue > 0 {
		a.copias.avanzar(lugar, l.Sigue)
	}
	if err == nil && todos { // con quien anuncia algo que no se ha podido copiar no está comparado todo
		if faltan, err = a.faltan(faltan); err == nil && len(faltan) > 0 {
			err = fmt.Errorf("el puesto %d anuncia %d finales que no se han podido copiar", i+1, len(faltan))
		}
	}
	return n, err
}

var porPaquete = 300 // solo lo cambian las pruebas

// copiarPaquete baja el paquete entero de una época y guarda lo que falta. Cada pieza se comprueba igual
// que si llegara suelta.
func (a *Asiento) copiarPaquete(ctx context.Context, i int, e uint32, faltan []string) (int, error) {
	quiero := make(map[string]bool, len(faltan))
	for _, id := range faltan {
		quiero[id] = true
	}
	n, malas := 0, 0
	err := a.lineas(ctx, i, fmt.Sprintf("/v1/epocas/%d/paquete", e), func(b []byte) error {
		var p libro.Pieza
		if json.Unmarshal(b, &p) != nil || !quiero[p.Final.ID] {
			return nil
		}
		if _, err := a.guardarPieza(ctx, p); err != nil {
			if malas++; malas > 40 {
				return fmt.Errorf("el puesto %d enseña mensajes que no valen: %w", i+1, err)
			}
			return nil
		}
		n++
		return nil
	})
	return n, err
}

// copiarIDs trae finales concretos de un puesto. Un final falso no se guarda: se comprueba entero. Si
// ese puesto da muchos fallos seguidos, se deja para otra vuelta.
func (a *Asiento) copiarIDs(ctx context.Context, i int, ids []string, saltar bool) (int, error) {
	var mu sync.Mutex
	n, fallos := 0, 0
	err := enParalelo(ctx, 6, len(ids), func(k int) error {
		if saltar && !a.copias.fallado(ids[k], false) {
			return nil
		}
		var f tipos.Final
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		err := a.pedir(c, i, http.MethodGet, "/v1/finales/"+ids[k], nil, &f, 64<<10)
		fin()
		if err == nil && f.ID != ids[k] {
			err = errors.New("contestó con otro final")
		}
		if err == nil {
			_, err = a.GuardarFinal(ctx, f, false)
		}
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			n++
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if z := new(Rechazo); errors.As(err, &z) && z.Codigo == codPronto {
			return errPronto // van por orden de llegada: los que siguen también son recientes
		}
		a.reg.Debug("no consigo copiar algo de otro puesto", "id", ids[k], "de", i+1, "motivo", err)
		a.copias.fallado(ids[k], true)
		if fallos++; fallos > 40 {
			return fmt.Errorf("el puesto %d anuncia finales que no se pueden copiar: %w", i+1, err)
		}
		return nil
	})
	return n, err
}

// copiarAcuses junta los acuses que otro puesto dio a objetos que aquí aún no son finales. Así un
// ordenador que se apagó antes de entregar sus pruebas no pierde su trabajo.
func (a *Asiento) copiarAcuses(ctx context.Context, i int, e uint32) error {
	lugar := a.lugar(i, e, true)
	for {
		var l listaAcuses
		desde := a.copias.desde(lugar)
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		err := a.pedir(c, i, http.MethodGet, fmt.Sprintf("/v1/acuses?epoca=%d&desde=%d", e, desde), nil, &l, maxLista)
		fin()
		if err != nil {
			var r *Rechazo
			if errors.As(err, &r) && r.Estado == http.StatusNotFound {
				return nil // ese programa no los ofrece: basta con los finales
			}
			return err
		}
		ids := make([]string, len(l.Acuses))
		for k, x := range l.Acuses {
			ids[k] = x.ID
		}
		regs, err := a.alm.registros(ids)
		if err != nil {
			return err
		}
		var utiles []acusePublico
		sin := false
		for _, x := range l.Acuses {
			switch g := regs[x.ID]; {
			case g == nil:
				sin = true // aún no lo tengo: puede estar llegando ahora mismo
			case !g.Final && g.O.Tipo == x.T && g.de(i) == nil:
				utiles = append(utiles, x)
			}
		}
		var malos atomic.Int64
		err = enParalelo(ctx, 0, len(utiles), func(k int) error {
			x := utiles[k]
			la, err := a.r.LeerAcuse(a.alm.acuse(regs[x.ID].O, acuseG{Ms: x.Ms, F: x.F}))
			if err != nil { // alguno pudo firmarlo sin saber que ya no ocupaba su puesto; muchos, no
				if malos.Add(1) > 40 {
					return fmt.Errorf("el puesto %d da acuses que no valen: %w", i+1, err)
				}
				return nil
			}
			g, err := a.alm.guardable(la)
			if err != nil {
				return err
			}
			r, primera, err := a.alm.juntar(x.ID, nil, tipos.Sobre{}, []acuseG{g}, a.ahora().UnixMilli())
			if err != nil {
				return err
			}
			if primera {
				a.nuevoFinal(r.O)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if l.Sigue <= desde || len(l.Acuses) == 0 {
			return nil
		}
		if sin && a.r.FinEpoca(e)+60 > a.ahora().Unix() {
			return nil // se vuelve a mirar en la siguiente vuelta
		}
		a.copias.avanzar(lugar, l.Sigue)
	}
}

// copiarEpoca compara la lista entera de una época con todos los demás. Devuelve cuántos contestaron.
func (a *Asiento) copiarEpoca(ctx context.Context, e uint32) int {
	errs := a.aTodos(ctx, a.t.Firmar, func(ctx context.Context, i int) error {
		if a.marcha.callado(i, a.ahora(), entre(a.dias(1)/2, 0, 30*time.Second)) { // un puesto recién ocupado compara todas las semanas sin pagar, una detrás de otra
			return errCallado
		}
		if err := a.copiarAcuses(ctx, i, e); err != nil {
			return err
		}
		_, err := a.copiarFinales(ctx, i, e, true)
		return err
	})
	n := 0
	for i, err := range errs {
		if i != a.yo && err == nil {
			n++
		}
	}
	return n
}

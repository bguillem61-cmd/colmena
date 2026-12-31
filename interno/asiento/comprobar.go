package asiento

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// Comprobador rehace desde fuera las cuentas de una época. No tiene claves ni permisos: baja lo que
// enseñan los puestos, no se fía de nada y lo compara con lo que hay en la cadena.
type Comprobador struct {
	Reglas    *libro.Reglas
	Vigencias *vigencias.Seguidor
	Cadena    cadena.Lector
	Azar      azar.Fuente
	Puestos   []string // direcciones base; se baja todo del primero que conteste y se completa con los demás
	HTTP      *http.Client
	Aviso     func(string) // cómo va; puede ser nil
	// Para la parte de enseñar: con qué se guardan, en esa carpeta, y se comprueban los registros de una carrera, y de dónde sale la nota de una semana.
	Carreras   func(carpeta string) (*carreras.Guarda, error)
	Traer      vigencias.Traer
	Aspirantes aspirantes.Fuente // las que se conocen; nil = las que trae el programa y las que ha nombrado una vigencia

	leidas map[uint32]*libro.Resumen // lo que se pagó por enseñar en cada época ya cerrada (pagadas): para una aspirante hacen falta hasta cuarenta, y son las mismas de una época a la siguiente
}

// Estados de lo comprobado en la cadena.
const (
	CompPagada     = "pagada"
	CompPendiente  = "pendiente"   // publicada, todavía se puede frenar
	CompSinInforme = "sin_informe" // la cadena pasó de largo
	CompAbierta    = "abierta"     // todavía no está cerrada
)

// Comprobacion es el resultado. Coincide solo es true si se ha comparado con la cadena y es igual.
type Comprobacion struct {
	Epoca     uint32
	Estado    string
	Coincide  bool
	Detalle   string
	Avisos    []string
	Cuentas   *libro.Cuentas
	EnCadena  [32]byte
	Mensajes  int
	Firmas    int
	Puesto    string
	Recibos   int
	Repasos   int
	Olvidados []string // finales válidos que no entraron en las cuentas publicadas
	Perdidas  []uint32 // épocas anteriores de las que hace falta algo y cuyas cuentas no enseña nadie: si no coincide, puede ser por eso
	SinMirar  string   // por qué no se ha podido comprobar aquí lo que se pagó por enseñar; vacío si se ha comprobado o no lo hubo
	// OtraLista: sale lo mismo que en la cadena, pero solo con otra lista de árbitros que la de este programa. Son las cuentas en las que no coinciden las dos listas. No se da por bueno.
	OtraLista []string
}

func (c *Comprobador) di(f string, a ...any) {
	if c.Aviso != nil {
		c.Aviso(fmt.Sprintf(f, a...))
	}
}

func (c *Comprobador) traer(ctx context.Context, base, ruta string, max int64) ([]byte, error) {
	ctx, fin := context.WithTimeout(ctx, 60*time.Second)
	defer fin()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+ruta, nil)
	if err != nil {
		return nil, err
	}
	x, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	b, err := io.ReadAll(io.LimitReader(x.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("respuesta demasiado grande")
	}
	if x.StatusCode != http.StatusOK {
		var e cuerpoError
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return nil, &Rechazo{Estado: x.StatusCode, Codigo: e.Error, Detalle: e.Detalle}
		}
		return nil, &Rechazo{Estado: x.StatusCode, Codigo: "http", Detalle: fmt.Sprintf("contestó con el código %d", x.StatusCode)}
	}
	return b, nil
}

func (c *Comprobador) json(ctx context.Context, base, ruta string, v any) error {
	b, err := c.traer(ctx, base, ruta, maxLista)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.New("respuesta ilegible")
	}
	return nil
}

// paquete baja de una vez todos los mensajes de una época.
func (c *Comprobador) paquete(ctx context.Context, base string, e uint32) ([]libro.Pieza, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/v1/epocas/%d/paquete", strings.TrimRight(base, "/"), e), nil)
	if err != nil {
		return nil, err
	}
	x, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	if x.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(x.Body, 4096))
		var m cuerpoError
		json.Unmarshal(b, &m)
		return nil, &Rechazo{Estado: x.StatusCode, Codigo: m.Error, Detalle: m.Detalle}
	}
	s := bufio.NewScanner(x.Body)
	s.Buffer(make([]byte, 0, 1<<20), 2*maxSobre)
	var l []libro.Pieza
	for s.Scan() {
		var p libro.Pieza
		if err := json.Unmarshal(s.Bytes(), &p); err != nil {
			return nil, errors.New("el paquete de la época llega roto")
		}
		l = append(l, p)
	}
	return l, s.Err()
}

func (c *Comprobador) pieza(ctx context.Context, base, id string) (p libro.Pieza, err error) {
	if err = c.json(ctx, base, "/v1/finales/"+id, &p.Final); err == nil {
		err = c.json(ctx, base, "/v1/objetos/"+id, &p.Sobre)
	}
	return p, err
}

type bajado struct {
	por     map[string]libro.Cerrado
	otros   map[string]libro.Cerrado // los que solo valen con otra lista de árbitros: la que tenían los puestos que los acusaron
	firmas  int
	malas   int
	puesto  string
	avisos  []string
	borrada bool // ningún puesto conserva ya los mensajes
}

func (b *bajado) lista() []libro.Cerrado { return slices.Collect(maps.Values(b.por)) }

// bajar reúne los finales de una época de todos los puestos que contesten y comprueba cada firma.
func (c *Comprobador) bajar(ctx context.Context, e uint32) (*bajado, error) {
	r := &bajado{por: map[string]libro.Cerrado{}, otros: map[string]libro.Cerrado{}}
	meter := func(l []libro.Pieza, de string) {
		for _, p := range l {
			r.firmas += 1 + len(p.Final.Acuses)
		}
		buenas, malas := c.Reglas.ComprobarTodas(l)
		for _, x := range buenas {
			r.por[x.O.ID] = x
		}
		for _, p := range l {
			if x, vale := c.Reglas.ComprobarConOtraLista(p, malas[p.Final.ID]); vale {
				r.otros[x.O.ID] = x
				delete(malas, x.O.ID)
			}
		}
		r.malas += len(malas)
		ids := make([]string, 0, len(malas))
		for id := range malas {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for i, id := range ids {
			if i == 3 {
				r.avisos = append(r.avisos, fmt.Sprintf("%s enseña otros %d mensajes que no valen", de, len(ids)-3))
				break
			}
			r.avisos = append(r.avisos, fmt.Sprintf("%s enseña un mensaje que no vale (%.12s…): %v", de, id, malas[id]))
		}
	}
	borradas, contestan := 0, 0
	var ultimo error
	for _, u := range c.Puestos {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.puesto == "" {
			l, err := c.paquete(ctx, u, e)
			if err == nil {
				meter(l, u)
				r.puesto = u
				contestan++
				continue
			}
			var z *Rechazo
			switch {
			case errors.As(err, &z) && z.Estado == http.StatusGone:
				borradas++
				continue
			case errors.As(err, &z) && (z.Estado == http.StatusNotFound || z.Estado == http.StatusMethodNotAllowed):
				// Un programa que no ofrece el paquete: se baja mensaje a mensaje, más abajo.
			default:
				ultimo = fmt.Errorf("%s: %w", u, err)
				continue
			}
		}
		var ids listaIDs
		if err := c.json(ctx, u, fmt.Sprintf("/v1/finales?epoca=%d", e), &ids); err != nil {
			ultimo = fmt.Errorf("%s: %w", u, err)
			continue
		}
		contestan++
		var faltan []string
		for _, id := range ids.IDs {
			_, ya := r.por[id]
			if _, otro := r.otros[id]; !ya && !otro && libro.EsID(id) {
				faltan = append(faltan, id)
			}
		}
		l := make([]libro.Pieza, len(faltan))
		malos := make([]error, len(faltan))
		if err := enParalelo(ctx, 12, len(faltan), func(i int) error {
			l[i], malos[i] = c.pieza(ctx, u, faltan[i])
			return ctx.Err()
		}); err != nil {
			return nil, err
		}
		var hay []libro.Pieza
		for i := range l {
			if malos[i] == nil {
				hay = append(hay, l[i])
			}
		}
		if r.puesto == "" {
			r.puesto = u
		} else if len(hay) > 0 {
			r.avisos = append(r.avisos, fmt.Sprintf("%s tenía %d mensajes que faltaban en los anteriores", u, len(hay)))
		}
		if n := len(faltan) - len(hay); n > 0 {
			r.avisos = append(r.avisos, fmt.Sprintf("%s anuncia %d mensajes que no enseña", u, n))
		}
		meter(hay, u)
	}
	if contestan == 0 {
		if borradas > 0 {
			r.borrada = true
			return r, nil
		}
		if ultimo == nil {
			ultimo = errors.New("no hay ningún puesto al que preguntar")
		}
		return nil, fmt.Errorf("ningún puesto contesta: %w", ultimo)
	}
	if ultimo != nil {
		r.avisos = append(r.avisos, "algún puesto no contesta: "+ultimo.Error())
	}
	return r, nil
}

type rondas struct {
	mu sync.Mutex
	m  map[uint64][32]byte
}

// cerrar hace las cuentas pidiendo a la fuente pública las rondas de azar que hagan falta.
func (c *Comprobador) cerrar(ctx context.Context, en libro.Entrada, az *rondas) (*libro.Cuentas, error) {
	pedir := func(n uint64) error {
		az.mu.Lock()
		_, ya := az.m[n]
		az.mu.Unlock()
		if ya {
			return nil
		}
		v, err := c.Azar.Pedir(ctx, n)
		if err != nil {
			return fmt.Errorf("no consigo el azar público de la ronda %d: %w", n, err)
		}
		az.mu.Lock()
		az.m[n] = v.Azar
		az.mu.Unlock()
		return nil
	}
	// Las que se necesitan seguro, a la vez.
	faltan := map[uint64]bool{}
	for _, x := range en.Finales {
		if e, ok := c.Reglas.EpocaDe(x.O); ok && e == en.Epoca {
			switch x.O.Tipo {
			case tipos.TRecibo:
				faltan[c.Reglas.RondaTareas(x.O.Turno)] = true
			case tipos.TDictamen:
				faltan[c.Reglas.RondaRepaso(x.O.Turno)] = true
			}
		}
	}
	l := make([]uint64, 0, len(faltan))
	for n := range faltan {
		l = append(l, n)
	}
	slices.Sort(l)
	if err := enParalelo(ctx, 6, len(l), func(i int) error { return pedir(l[i]) }); err != nil {
		return nil, err
	}
	en.Azar = func(n uint64) ([32]byte, bool) {
		az.mu.Lock()
		defer az.mu.Unlock()
		v, ok := az.m[n]
		return v, ok
	}
	for {
		k, err := c.Reglas.Cerrar(en)
		var falta libro.ErrSinAzar
		if !errors.As(err, &falta) {
			return k, err
		}
		if err := pedir(falta.Ronda); err != nil {
			return nil, err
		}
	}
}

// publicado busca en los puestos el texto de unas cuentas y lo acepta solo si su lista de pagos es la que
// está en la cadena.
func (c *Comprobador) publicado(ctx context.Context, e uint32, raiz [32]byte) *libro.Resumen {
	if raiz == ([32]byte{}) {
		return nil
	}
	for _, u := range c.Puestos {
		if r := c.publicadoEn(ctx, u, e, raiz); r != nil {
			return r
		}
	}
	return nil
}

func (c *Comprobador) publicadoEn(ctx context.Context, puesto string, e uint32, raiz [32]byte) *libro.Resumen {
	t, err := c.traer(ctx, puesto, fmt.Sprintf("/v1/epocas/%d/resumen", e), maxLista)
	if err != nil {
		return nil
	}
	if r, err := libro.LeerResumen(t); err == nil && r.Epoca == e && r.Red == c.Reglas.TextoRed() && r.Raiz() == raiz {
		return r
	}
	return nil
}

// historia busca de dónde sale quién repasa en una época: las cuentas de la última que pagó a alguien, siete o más antes. La
// cadena fija la raíz de sus pagos, pero no los puntos. Si los puestos enseñan versiones distintas con esa misma raíz
// salen todas, primero la que enseñan más.
func (c *Comprobador) historia(ctx context.Context, e uint32, res *Comprobacion) ([]*libro.Referencia, error) {
	for n := int64(e) - libro.EpocasHistoria; n >= 0; n-- {
		k := uint32(n)
		raiz, err := c.Cadena.Raiz(ctx, k)
		if err != nil {
			return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if raiz == ([32]byte{}) {
			continue // pasó sin informe
		}
		votos := map[*libro.Referencia]int{}
		var l []*libro.Referencia
		minimo := false
		for _, u := range c.Puestos {
			r := c.publicadoEn(ctx, u, k, raiz)
			if r == nil {
				continue
			}
			if minimo = r.SinPuntos(); minimo { // no cobró nadie, o solo quien enseña: de ahí no sale quién repasa
				break
			}
			h := r.Referencia()
			i := slices.IndexFunc(l, func(x *libro.Referencia) bool { return maps.Equal(x.Puntos, h.Puntos) })
			if i < 0 {
				i, l = len(l), append(l, h)
			}
			votos[l[i]]++
		}
		if minimo {
			continue // se cerró sin pagar a nadie
		}
		if len(l) == 0 {
			res.perdida(k, fmt.Sprintf("de ellas sale quién repasa en la %d, y sin ellas solo cuenta lo que dijeran los árbitros", e))
		}
		// Puede que aparecieran después de cerrar esta época: entonces se pagó sin ellas, y sus cuentas lo dicen.
		return append(l, &libro.Referencia{Epoca: k, Perdida: true}), nil
	}
	return []*libro.Referencia{c.Reglas.Inicial()}, nil // la historia con la que nació la red; si no tiene, todavía no repasa ningún voluntario
}

// recargas da lo que cada cuenta que firmó vales tenía recargado y lo que ya había gastado al empezar la época.
// Lo recargado cambia: vale el número escrito en las cuentas publicadas, siempre que la cadena no diga que es
// imposible. Lo gastado es lo que dicen las cuentas de cada época pagada: la raíz de la cadena las ata enteras.
func (c *Comprobador) recargas(ctx context.Context, e uint32, raiz [32]byte, l []libro.Cerrado, res *Comprobacion) (cargado, credito func(common.Address) *big.Int, err error) {
	nadie := func(common.Address) *big.Int { return nil }
	quien := c.Reglas.Pagadores(e, l)
	if len(quien) == 0 {
		return nadie, nadie, nil
	}
	c.di("Hay preguntas pagadas: sumo lo gastado en épocas anteriores")
	dice := map[common.Address]*big.Int{}
	if r := c.publicado(ctx, e, raiz); r != nil {
		for _, u := range r.Usados {
			dice[u.Cuenta] = u.Cargado
		}
	}
	m := map[common.Address]*big.Int{}
	for _, d := range quien {
		hoy, err := c.Cadena.Cargado(ctx, d)
		if err != nil {
			return nil, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		m[d] = new(big.Int).Set(hoy)
		if n := dice[d]; n != nil {
			if n.Cmp(hoy) > 0 {
				res.Avisos = append(res.Avisos, fmt.Sprintf("las cuentas publicadas dicen que %s había recargado %s, más de lo que dice la cadena", texto(d), n))
			} else {
				m[d] = n
			}
		}
	}
	gastado := map[common.Address]*big.Int{}
	for k := range e {
		x, err := c.Cadena.Raiz(ctx, k)
		if err != nil {
			return nil, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if x == ([32]byte{}) {
			continue // pasó sin informe: no se cobró nada
		}
		r := c.publicado(ctx, k, x)
		if r == nil {
			res.perdida(k, "lo que se gastara en ella no se puede restar")
			continue
		}
		for _, u := range r.Usados {
			if gastado[u.Cuenta] == nil {
				gastado[u.Cuenta] = new(big.Int)
			}
			gastado[u.Cuenta].Add(gastado[u.Cuenta], u.Uso)
		}
	}
	return func(d common.Address) *big.Int { return m[d] }, func(d common.Address) *big.Int {
		if m[d] == nil || gastado[d] == nil {
			return m[d]
		}
		return new(big.Int).Sub(m[d], gastado[d])
	}, nil
}

// puntosAntes da los puntos con los que se pagó la época anterior: deciden el divisor de esta. 0 si no se pagó. Si nadie enseña sus cuentas, da además lo que se creó en esta, de donde se pueden sacar.
func (c *Comprobador) puntosAntes(ctx context.Context, e uint32, res *Comprobacion, pend cadena.Informe) (puntos int64, creado *big.Int, err error) {
	if e == 0 {
		return 0, nil, nil
	}
	raiz, err := c.Cadena.Raiz(ctx, e-1)
	if err != nil {
		return 0, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	if raiz == ([32]byte{}) {
		return 0, nil, nil
	}
	if r := c.publicado(ctx, e-1, raiz); r != nil {
		return r.Puntos, nil, nil
	}
	res.perdida(e-1, fmt.Sprintf("de sus puntos depende el reparto de la %d", e))
	if res.Estado == CompPendiente {
		return 0, pend.U, nil
	}
	if creado, err = c.Cadena.Creado(ctx, e); err != nil {
		return 0, nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	return 0, creado, nil
}

// perdida apunta que nadie enseña las cuentas de una época anterior, y para qué harían falta.
func (r *Comprobacion) perdida(e uint32, para string) {
	r.Avisos = append(r.Avisos, fmt.Sprintf("nadie enseña las cuentas de la época %d: %s", e, para))
	if !slices.Contains(r.Perdidas, e) {
		r.Perdidas = append(r.Perdidas, e)
	}
}

// sillas lee en la cadena quién ha ocupado cada puesto: de eso depende qué acuses valen. Hace falta una
// historia que llegue al menos al final de la espera de la época.
func (c *Comprobador) sillas(ctx context.Context) error {
	ahora, err := c.Cadena.Ahora(ctx)
	if err != nil {
		return fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	l, err := c.Cadena.Cambios(ctx)
	if err != nil {
		return fmt.Errorf("no puedo leer en la cadena quién ha ocupado cada puesto: %w", err)
	}
	h := make([]libro.CambioSilla, len(l))
	for i, x := range l {
		h[i] = libro.CambioSilla(x)
	}
	s, err := libro.NuevasSillas(h, ahora)
	if err != nil {
		return err
	}
	c.Reglas.PonerSillas(s)
	if n := s.Numero() - tipos.NumPuestos; n > 0 {
		c.di("Puestos que han cambiado de manos hasta ahora: %d. Cada acuse cuenta solo si quien lo firmó ocupaba el puesto a esa hora", n)
	}
	return nil
}

// Epoca baja, comprueba y rehace una época entera, y la compara con la cadena.
func (c *Comprobador) Epoca(ctx context.Context, e uint32) (*Comprobacion, error) {
	r := &Comprobacion{Epoca: e}
	if err := c.sillas(ctx); err != nil {
		return nil, err
	}
	proxima, err := c.Cadena.ProximaEpoca(ctx)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	pend, err := c.Cadena.Pendiente(ctx)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	if r.EnCadena, err = c.Cadena.Raiz(ctx, e); err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	switch {
	case r.EnCadena != [32]byte{}:
		r.Estado = CompPagada
	case pend.Hay && pend.Informe.Epoca == e:
		r.Estado, r.EnCadena = CompPendiente, pend.Informe.Raiz
	case e < proxima:
		r.Estado = CompSinInforme
	default:
		r.Estado = CompAbierta
	}
	b, err := c.bajar(ctx, e)
	if err != nil {
		return nil, err
	}
	if b.borrada {
		return nil, fmt.Errorf("los puestos ya han borrado los mensajes firmados de la época %d; solo conservan el resumen de sus cuentas", e)
	}
	ahora, err := c.Cadena.Ahora(ctx)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	if err := c.Vigencias.AlMenos(ctx, c.Reglas.UltimoTurno(e, ahora)); err != nil {
		return nil, err
	}
	r.Puesto, r.Mensajes, r.Firmas = b.puesto, len(b.por), b.firmas
	r.Avisos = append(r.Avisos, b.avisos...)
	c.di("Mensajes firmados: %d. Firmas comprobadas una a una: %d", len(b.por), b.firmas)
	az := &rondas{m: map[uint64][32]byte{}}
	antes, creado, err := c.puntosAntes(ctx, e, r, pend.Informe)
	if err != nil {
		return nil, err
	}
	pres, err := c.Cadena.Presupuesto(ctx, e)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	abierta, err := c.Cadena.AbiertaEn(ctx, c.Reglas.FinEpoca(e))
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	cargado, credito, err := c.recargas(ctx, e, r.EnCadena, b.lista(), r)
	if err != nil {
		return nil, err
	}
	igual := func(k *libro.Cuentas) bool {
		if r.Estado == CompPendiente {
			return mismo(pend.Informe, k)
		}
		return k.HayInforme() && k.Raiz == r.EnCadena
	}
	hs, err := c.historia(ctx, e, r)
	if err != nil {
		return nil, err
	}
	var ensenanza *libro.Ensenanza
	if ensenanza, r.SinMirar, err = c.ensenado(ctx, e, c.publicado(ctx, e, r.EnCadena), r); err != nil {
		return nil, err
	}
	en := libro.Entrada{Epoca: e, Presupuesto: pres, Abierta: abierta, Credito: credito, Cargado: cargado, Ensenanza: ensenanza}
	// rehacer hace las cuentas con esos mensajes. Si no salen las de la cadena, da las primeras: con todo lo que se sabe hoy.
	rehacer := func(l []libro.Cerrado) (k *libro.Cuentas, ref *libro.Referencia, err error) {
		en.Finales = l
		for _, h := range hs {
			// Unas cuentas que no enseñaba nadie pueden haber aparecido después de cerrar esta época. Se cerró sin ellas.
			for _, u := range slices.Compact([]int64{antes, 0}) {
				en.Referencia, en.UAnterior = h, u
				x, err := c.cerrar(ctx, en, az)
				if err != nil {
					return nil, nil, err
				}
				if u := c.Reglas.PuntosAntes(x, creado); u > 0 {
					en.UAnterior = u
					y, err := c.cerrar(ctx, en, az)
					if err != nil {
						return nil, nil, err
					}
					if igual(y) {
						x = y
						r.Avisos = append(r.Avisos, fmt.Sprintf("por lo que se creó en la época %d, se contó con que en la %d hubo %d puntos. Con ese número sale todo, pero si era el que tocaba ya no lo puede comprobar nadie", e, e-1, u))
					}
				}
				if igual(x) {
					if h != nil && h.Perdida && len(hs) > 1 || u != antes {
						r.Avisos = append(r.Avisos, "esta época se cerró cuando nadie enseñaba las cuentas de otra anterior; han aparecido después")
					}
					return x, h, nil
				}
				if k == nil {
					k, ref = x, h
				}
			}
		}
		return k, ref, nil
	}
	k, ref, err := rehacer(b.lista())
	if err != nil {
		return nil, err
	}
	r.poner(k)
	if ref != nil && ref.Inicial {
		c.di("Quién repasaba sale de la historia con la que nació la red: aún no había una época pagada siete antes")
	} else if ref != nil && !ref.Perdida {
		c.di("Quién repasaba sale de lo que cobró cada cuenta en la época %d", ref.Epoca)
	}
	c.di("Sorteos repetidos con el azar público y cuentas rehechas: %d recibos, %d repasos pagados, %d cuentas, %d puntos", r.Recibos, r.Repasos, k.Nodos, k.Puntos)

	switch r.Estado {
	case CompAbierta:
		cuando := time.Unix(c.Reglas.CuentasDesde(e), 0).UTC().Format("02-01-2006 15:04")
		r.Detalle = fmt.Sprintf("La época %d todavía no está publicada en la cadena: no hay con qué comparar. Se cierra a partir del %s (hora UTC).", e, cuando)
		return r, nil
	case CompSinInforme:
		ensenan := 0
		if k.Ensenado != nil {
			ensenan = len(k.Ensenado.Cuentas)
		}
		if r.Coincide = max(k.Nodos, ensenan) < c.Reglas.MinCuentas(); r.Coincide {
			r.Detalle = fmt.Sprintf("La época %d pasó sin cerrarse y no se perdió ningún pago: %s.", e, k.Motivo)
		} else {
			r.Detalle = fmt.Sprintf("La época %d pasó sin cerrarse y ya no se puede pagar, pero %d cuentas tenían trabajo comprobado.", e, max(k.Nodos, ensenan))
		}
		return r, nil
	}
	var firmadas [][]string // las listas que firmaron quienes publicaron esas cuentas
	if r.Coincide = igual(k); !r.Coincide {
		firmadas = c.firmadas(ctx, e, r.EnCadena)
		if r.Coincide, err = r.conLaFirmada(c.Reglas, firmadas, b.por, rehacer, igual); err != nil {
			return nil, err
		}
	}
	if n := len(b.otros); n > 0 && r.Coincide {
		r.Avisos = append(r.Avisos, fmt.Sprintf("hay %d mensajes que solo valdrían con otra lista de árbitros que la de este programa; sin contarlos sale lo mismo", n))
	} else if n > 0 { // ¿y con la lista que tenían los puestos?
		todos := maps.Clone(b.por)
		maps.Copy(todos, b.otros)
		k, _, err := rehacer(slices.Collect(maps.Values(todos)))
		if err != nil {
			return nil, err
		}
		sale := igual(k)
		if sale {
			r.poner(k)
		} else if sale, err = r.conLaFirmada(c.Reglas, firmadas, todos, rehacer, igual); err != nil {
			return nil, err
		}
		if sale {
			for _, x := range b.otros {
				r.OtraLista = append(r.OtraLista, texto(x.O.Quien))
			}
			slices.Sort(r.OtraLista)
			r.OtraLista = slices.Compact(r.OtraLista)
		}
	}
	switch {
	case len(r.OtraLista) > 0:
		r.Detalle = fmt.Sprintf("Lo que hay en la cadena para la época %d sale de los trabajos firmados, pero solo con otra lista de árbitros: la de los puestos y la de este programa no dicen lo mismo de %s. "+
			"La lista va en cada versión del programa. Si la tuya no es la última, actualízala y repite. Si lo es, comprueba que esa lista cambió de verdad antes de darlo por bueno.", e, strings.Join(r.OtraLista, ", "))
		if r.SinMirar != "" {
			r.Detalle += " Además, lo que se pagó por enseñar no se ha podido comprobar aquí: " + r.SinMirar + "."
		}
	case r.Coincide && r.SinMirar != "": // las líneas de enseñar son las que dicen sus cuentas: que lo demás encaje no las hace buenas
		r.Coincide = false
		r.Detalle = fmt.Sprintf("Lo que se pagó por contestar, resolver y repasar en la época %d es exactamente lo que sale de los trabajos firmados. Lo que se pagó por enseñar no se ha podido comprobar aquí: %s.", e, r.SinMirar)
	case r.Coincide && r.Estado == CompPagada && r.Cuentas.Motivo != "":
		r.Detalle = fmt.Sprintf("En la época %d no cobró nadie y así debía ser: %s.", e, r.Cuentas.Motivo)
	case r.Coincide && r.Estado == CompPagada:
		r.Detalle = fmt.Sprintf("Las cuentas pagadas en la época %d son exactamente las que salen de los trabajos firmados.", e)
	case r.Coincide:
		r.Detalle = fmt.Sprintf("Las cuentas publicadas de la época %d son exactamente las que salen de los trabajos firmados. Todavía se pueden frenar hasta el %s (hora UTC).", e, time.Unix(pend.FinVentana, 0).UTC().Format("02-01-2006 15:04"))
	case len(r.Perdidas) > 0:
		r.Detalle = fmt.Sprintf("Lo que hay en la cadena para la época %d no sale de los trabajos firmados que hay, pero no se puede decir que esté mal: nadie enseña las cuentas de %s, y hacen falta. Prueba con más puertas (--puerta).", e, lasEpocas(r.Perdidas))
	default:
		r.Detalle = fmt.Sprintf("Lo que hay en la cadena para la época %d NO sale de los trabajos firmados. En la cadena: raíz %s. Rehecho aquí: raíz %s.", e, corta(r.EnCadena), corta(k.Raiz))
	}
	return r, nil
}

// firmadas da las listas de mensajes que firmó quien propuso las cuentas que están en la cadena, según lo que enseñan los puestos.
func (c *Comprobador) firmadas(ctx context.Context, e uint32, raiz [32]byte) (l [][]string) {
	vistas := map[string]bool{}
	for _, u := range c.Puestos {
		var x cuerpoSobre
		var p tipos.Propuesta
		if c.json(ctx, u, fmt.Sprintf("/v1/epocas/%d/propuesta", e), &x) != nil {
			continue
		}
		s, err := sobre.AbrirEn(x.Sobre, tipos.TPropuesta, &p)
		if err != nil || p.Epoca != e || p.Raiz != hex.EncodeToString(raiz[:]) || vistas[s.ID] {
			continue
		}
		if _, ok := c.Reglas.Sillas().Alguna(s.Quien); ok {
			vistas[s.ID] = true
			l = append(l, p.Finales)
		}
	}
	return l
}

// conLaFirmada prueba con las listas que firmaron: puede que después de cerrar apareciera algún trabajo más. Si con una sale lo de la cadena, se queda con esas cuentas y dice qué se quedó fuera.
func (r *Comprobacion) conLaFirmada(g *libro.Reglas, listas [][]string, por map[string]libro.Cerrado, rehacer func([]libro.Cerrado) (*libro.Cuentas, *libro.Referencia, error), igual func(*libro.Cuentas) bool) (bool, error) {
	for _, ids := range listas {
		var l []libro.Cerrado
		dentro := map[string]bool{}
		for _, id := range ids {
			dentro[id] = true
			if x, hay := por[id]; hay {
				l = append(l, x)
			}
		}
		k, _, err := rehacer(l)
		if err != nil {
			return false, err
		}
		if !igual(k) {
			continue
		}
		for _, id := range g.Lista(r.Epoca, slices.Collect(maps.Values(por))) {
			if !dentro[id] {
				r.Olvidados = append(r.Olvidados, id)
			}
		}
		r.poner(k)
		r.Avisos = append(r.Avisos, fmt.Sprintf("hay %d mensajes con seis acuses que no entraron en las cuentas publicadas: o llegaron cuando ya estaban cerradas o los dejaron fuera", len(r.Olvidados)))
		return true, nil
	}
	return false, nil
}

// lasEpocas: «la época 3» o «las épocas 1, 2 y 3».
func lasEpocas(l []uint32) string {
	slices.Sort(l)
	t := make([]string, len(l))
	for i, e := range l {
		t[i] = strconv.Itoa(int(e))
	}
	if len(t) == 1 {
		return "la época " + t[0]
	}
	return "las épocas " + strings.Join(t[:len(t)-1], ", ") + " y " + t[len(t)-1]
}

func corta(b [32]byte) string { return "0x" + hex.EncodeToString(b[:8]) + "…" }

func (r *Comprobacion) poner(k *libro.Cuentas) {
	r.Cuentas, r.Recibos, r.Repasos = k, 0, 0
	for _, f := range k.Filas {
		if f.Tipo == tipos.TRecibo {
			r.Recibos++
		} else {
			r.Repasos++
		}
	}
}

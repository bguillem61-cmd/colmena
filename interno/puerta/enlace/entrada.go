package enlace

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/sobre"

	"golang.org/x/time/rate"
)

// Cuerpos de las peticiones. Cualquiera puede enviarlos, así que un servidor no se fía de lo que anuncian:
//
//   - mientras llegan ocupan lo que ya ha llegado, no lo que dicen que van a ocupar;
//   - tienen un plazo corto, que solo crece con lo que va llegando, y nadie se queda con su sitio callado;
//   - se abren cuando han llegado enteros y si hay sitio en una memoria común con tope;
//   - una sola red de origen no puede llenarla ni dar trabajo sin fin: 3 KB comprimidos pueden abrirse a 3 MB;
//   - los servidores de la propia red tienen su sitio aparte.

var (
	ErrOcupado    = errors.New("no hay sitio para más envíos a la vez")
	ErrDespacio   = errors.New("demasiados datos seguidos")
	ErrCortado    = errors.New("el cuerpo no ha llegado entero")
	ErrComprimido = errors.New("cuerpo mal comprimido")
	ErrCompresion = errors.New("solo se admite gzip")
)

const (
	primerBloque = 4 << 10
	bloque       = 64 << 10
	ritmoMinimo  = 16 << 10 // bytes por segundo: con menos, quien envía pierde el sitio
	copias       = 3        // un cuerpo abierto, lo que se saca de él y lo que se vuelve a escribir

	esperan       = 2000 // envíos de desconocidos que esperan sitio, entre todos
	esperanPorRed = 64
	maxRedes      = 100000
)

// Sitio son los bytes que pueden ocupar a la vez los cuerpos. 0 = sin tope.
type Sitio struct{ Llegando, Abriendo int64 }

type ConfigEntrada struct {
	Otros   Sitio         // para cualquiera
	Origen  Sitio         // de Otros, lo que puede ocupar una misma red de origen
	Envios  int           // de una misma red de origen, a la vez; 0 = los que quepan
	Ritmo   int           // bytes ya abiertos por segundo de una misma red de origen; 0 = sin límite
	Seguido int           // los que puede mandar de golpe
	Propios Sitio         // aparte, para los servidores de la red
	Plazo   time.Duration // para que empiece a llegar, y lo más que puede estar parado; en total, un segundo más por cada 16 KB
	Espera  time.Duration // lo que se espera a que haya sitio
	Ahora   func() time.Time
}

// Entrada es la memoria de un servidor para los cuerpos que le envían.
type Entrada struct {
	c    ConfigEntrada
	mu   sync.Mutex
	uso  [2][2]int64 // de otros y de propios: llegando y abriendo
	de   map[netip.Prefix]*deOrigen
	cola []*turno // por orden de llegada

	ritmos   map[netip.Prefix]*rate.Limiter
	limpiado time.Time
}

type deOrigen struct {
	envios int
	uso    [2]int64
}

const (
	llegando = iota
	abriendo
)

type turno struct {
	c      *Cuerpo
	n      int64
	etapa  int
	grande bool
	da     chan struct{}
}

func NuevaEntrada(c ConfigEntrada) *Entrada {
	if c.Ahora == nil {
		c.Ahora = time.Now
	}
	return &Entrada{c: c, de: map[netip.Prefix]*deOrigen{}, ritmos: map[netip.Prefix]*rate.Limiter{}}
}

// Grandes son las respuestas de varios megas que se preparan a la vez para cualquiera que las pida: en un servidor de 1 GB no
// caben muchas. Quien no lea la suya en plazoGrande la pierde: si no, con unas pocas conexiones paradas no la vería nadie más.
type Grandes chan struct{}

const plazoGrande = 30 * time.Second

func NuevasGrandes() Grandes { return make(Grandes, 2) }

// Pasa atiende la petición si hay sitio; si no, llena dice que se vuelva en un momento.
func (g Grandes) Pasa(h, llena http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case g <- struct{}{}:
			defer func() { <-g }()
			http.NewResponseController(w).SetWriteDeadline(time.Now().Add(plazoGrande))
			h(w, r)
		default:
			llena(w, r)
		}
	}
}

// Envio dice quién manda un cuerpo y qué se le admite.
type Envio struct {
	Max    int64 // bytes, ya abierto
	Origen netip.Prefix
	Propio bool // es un servidor de la red: tiene su sitio aparte
	Libre  bool // es de los que lleva el proyecto: tampoco se mide su ritmo
}

// Cuerpo recibido entero y abierto. Hay que soltarlo cuando sus datos dejan de hacer falta.
type Cuerpo struct {
	B       []byte
	Llegada time.Time // cuándo llegó el último byte

	e      *Entrada
	v      Envio
	o      *deOrigen // su red de origen; nil si es de la propia red o si aún no ha entrado
	grande bool
	uso    [2]int64
}

// Leer recibe el cuerpo de una petición y lo abre. Los errores son los de arriba, ErrGrande o el del contexto.
func (e *Entrada) Leer(w http.ResponseWriter, r *http.Request, v Envio) (*Cuerpo, error) {
	gz := false
	switch strings.ToLower(r.Header.Get("Content-Encoding")) {
	case "", "identity":
	case "gzip":
		gz = true
	default:
		return nil, ErrCompresion
	}
	if r.ContentLength > v.Max {
		return nil, ErrGrande
	}
	c := &Cuerpo{e: e, v: v}
	b, err := c.recibir(w, r)
	if err == nil {
		err = c.abrir(r.Context(), b, gz)
	}
	if err != nil {
		c.Soltar()
		return nil, err
	}
	return c, nil
}

// recibir junta los bytes tal como viajan. Pide sitio según llegan.
func (c *Cuerpo) recibir(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Body == nil {
		c.Llegada = c.e.c.Ahora()
		return nil, nil
	}
	rc := http.NewResponseController(w)
	c.grande = r.ContentLength > MaxCuerpo
	var ini time.Time
	var l [][]byte
	var n int64
	for sig := int64(primerBloque); ; sig = bloque {
		if r.ContentLength >= 0 {
			sig = min(sig, r.ContentLength-n+1) // uno más: así se ve el final
		}
		if err := c.coger(r.Context(), llegando, sig); err != nil {
			return nil, err
		}
		if n == 0 { // haber esperado sitio no es culpa de quien envía
			ini = time.Now()
		}
		b, fin, err := llenar(r.Body, make([]byte, sig), func(k int) {
			// Lo ganado por ir deprisa no se guarda: quien manda 3 MB y se calla ocuparía su sitio tres minutos.
			total := ini.Add(c.e.c.Plazo + time.Duration(n+int64(k))*time.Second/ritmoMinimo)
			if parado := time.Now().Add(c.e.c.Plazo); parado.Before(total) {
				total = parado
			}
			rc.SetReadDeadline(total)
		})
		l, n = append(l, b), n+int64(len(b))
		var grande *http.MaxBytesError
		switch {
		case n > c.v.Max, errors.As(err, &grande):
			return nil, ErrGrande
		case err != nil:
			return nil, ErrCortado
		}
		c.grande = c.grande || n > MaxCuerpo
		if fin {
			c.Llegada = c.e.c.Ahora()
			rc.SetReadDeadline(time.Time{}) // si no, una espera larga posterior parecería una conexión cortada
			if len(l) == 1 {
				return b, nil
			}
			return bytes.Join(l, nil), nil
		}
	}
}

// llenar lee hasta llenar b o hasta el final. plazo se llama al empezar y cada 4 KB, con lo leído.
func llenar(r io.Reader, b []byte, plazo func(int)) (leido []byte, fin bool, err error) {
	n, puesto := 0, -primerBloque
	for n < len(b) {
		if n-puesto >= primerBloque {
			puesto = n
			plazo(n)
		}
		k, err := r.Read(b[n:])
		n += k
		if err == io.EOF {
			return b[:n], true, nil
		}
		if err != nil {
			return b[:n], false, err
		}
	}
	return b, false, nil
}

// abrir descomprime lo que ya ha llegado entero, en el sitio justo: el tamaño lo dice el propio gzip en sus
// cuatro últimos bytes. Si miente, no vale.
func (c *Cuerpo) abrir(ctx context.Context, b []byte, gz bool) error {
	n := int64(len(b))
	var z *gzip.Reader
	if gz {
		var err error
		if z, err = gzip.NewReader(bytes.NewReader(b)); err != nil {
			return ErrComprimido
		}
		if n = int64(binary.LittleEndian.Uint32(b[len(b)-4:])); n > c.v.Max {
			return ErrGrande
		}
	}
	c.grande = c.grande || n > MaxCuerpo // 3 KB pueden abrirse a 3 MB
	if !c.v.Libre && !c.e.aRitmo(c.v.Origen, n) {
		return ErrDespacio
	}
	if err := c.coger(ctx, abriendo, copias*n+4096); err != nil {
		return err
	}
	if gz {
		o := make([]byte, n)
		if _, err := io.ReadFull(z, o); err != nil {
			return ErrComprimido
		}
		if mas, err := io.ReadAll(io.LimitReader(z, 1)); err != nil || len(mas) > 0 {
			return ErrComprimido
		}
		b = o
	}
	if sobre.DeMas(b) {
		return ErrGrande
	}
	c.B = b
	e := c.e
	e.mu.Lock()
	defer e.mu.Unlock()
	e.devolver(c, llegando)
	e.repartir()
	return nil
}

// aRitmo dice si una red de origen puede mandar ahora n bytes más. Lo que cuesta atender un cuerpo depende de lo
// que ocupa abierto.
func (e *Entrada) aRitmo(o netip.Prefix, n int64) bool {
	if e.c.Ritmo == 0 {
		return true
	}
	ahora := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if ahora.Sub(e.limpiado) > time.Minute {
		e.limpiado = ahora
		for k, l := range e.ritmos {
			if l.TokensAt(ahora) >= float64(e.c.Seguido) {
				delete(e.ritmos, k)
			}
		}
	}
	l := e.ritmos[o]
	if l == nil {
		if len(e.ritmos) >= maxRedes { // inundación desde muchas redes: comparten una sola cuenta
			o = netip.Prefix{}
		}
		if l = e.ritmos[o]; l == nil {
			l = rate.NewLimiter(rate.Limit(e.c.Ritmo), e.c.Seguido)
			e.ritmos[o] = l
		}
	}
	return l.AllowN(ahora, int(min(n, int64(e.c.Seguido)))) // una propuesta enorme de otro puesto gasta todo, pero entra
}

// Soltar devuelve la memoria. Se puede llamar varias veces.
func (c *Cuerpo) Soltar() {
	e := c.e
	e.mu.Lock()
	defer e.mu.Unlock()
	c.B = nil
	e.devolver(c, llegando)
	e.devolver(c, abriendo)
	if c.o != nil {
		if c.o.envios--; c.o.envios == 0 {
			delete(e.de, c.v.Origen)
		}
		c.o = nil
	}
	e.repartir()
}

// --- Reparto del sitio ---

// coger pide sitio para n bytes más de este cuerpo. Se espera antes de empezar a recibirlo y antes de abrirlo,
// nunca a mitad: si todos esperaran con parte del sitio cogido, no terminaría ninguno.
func (c *Cuerpo) coger(ctx context.Context, etapa int, n int64) error {
	e := c.e
	if tope := e.c.Propios.de(etapa); c.v.Propio && tope > 0 {
		n = max(0, min(n, tope/2-c.uso[etapa])) // unas cuentas enormes no dejan fuera los trabajos de todos
	} else if tope := e.c.Origen.de(etapa); !c.v.Propio && tope > 0 && c.uso[etapa]+n > tope {
		return ErrGrande
	}
	espera := e.c.Espera
	if etapa == llegando && c.uso[llegando] > 0 {
		espera = 0
	}
	t := &turno{c: c, n: n, etapa: etapa, grande: c.grande, da: make(chan struct{})}
	e.mu.Lock()
	if !c.v.Propio && e.colaLlena(c.v.Origen) {
		e.mu.Unlock()
		return ErrOcupado
	}
	e.cola = append(e.cola, t)
	e.repartir()
	e.mu.Unlock()
	select {
	case <-t.da:
		return nil
	default:
	}
	reloj := time.NewTimer(espera)
	defer reloj.Stop()
	err := ErrOcupado
	select {
	case <-t.da:
		return nil
	case <-reloj.C:
	case <-ctx.Done():
		err = ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if i := slices.Index(e.cola, t); i >= 0 {
		e.cola = slices.Delete(e.cola, i, i+1)
		return err
	}
	return nil // le ha llegado el turno en el último momento
}

func (e *Entrada) colaLlena(o netip.Prefix) bool {
	suyos := 0
	for _, t := range e.cola {
		if t.c.v.Origen == o {
			suyos++
		}
	}
	return len(e.cola) >= esperan || suyos >= esperanPorRed
}

func (s Sitio) de(etapa int) int64 {
	if etapa == abriendo {
		return s.Abriendo
	}
	return s.Llegando
}

// repartir da sitio por orden de llegada. Quien no cabe por lo que ya ocupa su propia red de origen no hace
// esperar a los demás; quien no cabe porque está todo lleno, sí: si no, uno grande no entraría nunca. Solo hace
// esperar a otros grandes: de los desconocidos, los cuerpos normales, como las preguntas, tienen siempre una
// cuarta parte del sitio, al llegar y al abrirse.
func (e *Entrada) repartir() {
	var lleno [2][4]bool
	quedan := e.cola[:0]
	for _, t := range e.cola {
		z, clase := 0, t.etapa
		s := e.c.Otros
		if t.c.v.Propio {
			z, s = 1, e.c.Propios
		}
		tope := s.de(t.etapa)
		if z == 0 && t.grande {
			clase, tope = 2+t.etapa, tope-tope/4
		}
		switch {
		case lleno[z][clase], z == 0 && !e.cabeEnSuRed(t):
			quedan = append(quedan, t)
			continue
		case s.de(t.etapa) > 0 && e.uso[z][t.etapa]+t.n > tope:
			lleno[z][clase] = true
			quedan = append(quedan, t)
			continue
		}
		if z == 0 {
			if t.c.o == nil {
				if t.c.o = e.de[t.c.v.Origen]; t.c.o == nil {
					t.c.o = &deOrigen{}
					e.de[t.c.v.Origen] = t.c.o
				}
				t.c.o.envios++
			}
			t.c.o.uso[t.etapa] += t.n
		}
		e.uso[z][t.etapa] += t.n
		t.c.uso[t.etapa] += t.n
		close(t.da)
	}
	clear(e.cola[len(quedan):])
	e.cola = quedan
}

func (e *Entrada) cabeEnSuRed(t *turno) bool {
	o := e.de[t.c.v.Origen]
	if o == nil {
		return true
	}
	tope := e.c.Origen.de(t.etapa)
	return (t.c.o != nil || e.c.Envios == 0 || o.envios < e.c.Envios) && (tope == 0 || o.uso[t.etapa]+t.n <= tope)
}

// devolver suelta lo que ocupa un cuerpo en una etapa.
func (e *Entrada) devolver(c *Cuerpo, etapa int) {
	z := 0
	if c.v.Propio {
		z = 1
	}
	e.uso[z][etapa] -= c.uso[etapa]
	if c.o != nil {
		c.o.uso[etapa] -= c.uso[etapa]
	}
	c.uso[etapa] = 0
}

// Ocupado son los bytes en uso ahora mismo.
func (e *Entrada) Ocupado() (n int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, z := range e.uso {
		n += z[llegando] + z[abriendo]
	}
	return n
}

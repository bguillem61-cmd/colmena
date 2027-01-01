package puerta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// silla es lo que la puerta sabe de un puesto.
type silla struct {
	mu         sync.Mutex
	propia     http.Handler   // si vive en este mismo proceso
	quien      common.Address // de quién es lo que sigue: si cambia de manos, empieza de cero
	fallos     int
	descansa   time.Time // tras varios fallos seguidos se deja de insistir un momento
	visto      time.Time
	caidaDesde time.Time
}

func (s *silla) disponible(ahora time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fallos < 3 || ahora.After(s.descansa)
}

func (s *silla) anotar(bien bool, ahora time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bien {
		s.fallos, s.visto, s.caidaDesde = 0, ahora, time.Time{}
		return
	}
	s.fallos++
	if s.caidaDesde.IsZero() {
		s.caidaDesde = ahora
	}
	if s.fallos >= 3 {
		s.descansa = ahora.Add(5 * time.Second)
	}
}

// respuestaInterna recoge lo que contesta un puesto que vive en este mismo proceso.
type respuestaInterna struct {
	cab    http.Header
	estado int
	b      bytes.Buffer
}

func (r *respuestaInterna) Header() http.Header { return r.cab }
func (r *respuestaInterna) WriteHeader(n int) {
	if r.estado == 0 {
		r.estado = n
	}
}
func (r *respuestaInterna) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.b.Write(b)
}

var errDescansa = errors.New("ese puesto no contesta")

// soloEsa son los fallos de un puesto con una petición, que no le impiden atender las demás. Esas peticiones las hace cualquiera: si contaran como caída, tres de uno dejarían sin puestos a todos los que entran por esta puerta.
var soloEsa = map[string]bool{"ocupado": true, "sin_azar": true, "sin_cadena": true, "fallo": true}

// pedir hace una petición a un puesto, por la red o dentro del proceso.
func (p *Puerta) pedir(ctx context.Context, i int, metodo, ruta string, cuerpo []byte, destino any, max int64) error {
	propia, base := p.donde(i)
	s := &p.sillas[i]
	if !s.disponible(p.ahora()) {
		return errDescansa
	}
	var err error
	if propia != nil {
		var lector io.Reader = http.NoBody
		if cuerpo != nil {
			lector = bytes.NewReader(cuerpo)
		}
		var r *http.Request
		if r, err = http.NewRequestWithContext(ctx, metodo, "http://puesto.interno"+ruta, lector); err != nil {
			return err
		}
		r.RemoteAddr = "127.0.0.1:1"
		if cuerpo != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		x := &respuestaInterna{cab: http.Header{}}
		hecho := make(chan any, 1)
		go func() {
			defer func() { hecho <- recover() }()
			propia.ServeHTTP(x, r)
		}()
		select {
		case e := <-hecho:
			if e != nil {
				p.reg.Error("un puesto propio ha fallado", "puesto", i)
				err = errors.New("fallo del puesto")
				break
			}
			if x.estado == 0 {
				x.estado = http.StatusOK
			}
			b := x.b.Bytes()
			if x.cab.Get("Content-Encoding") == "gzip" {
				if b, err = enlace.Descomprimir(bytes.NewReader(b), max); err != nil {
					break
				}
			}
			err = enlace.Interpretar(x.estado, x.cab, b, destino)
		case <-ctx.Done():
			err = ctx.Err()
		}
	} else if base == "" {
		err = errSinDireccion
	} else {
		_, err = enlace.PedirBytes(ctx, p.http, metodo, base+ruta, cuerpo, destino, max)
	}
	// Un error solo cuenta como «está en línea» si tiene la forma de los errores de la red: un servidor
	// cualquiera que conteste 404 en esa dirección no es un puesto.
	var f *enlace.Fallo
	contesta := err == nil || errors.As(err, &f) && (f.Estado < 500 || soloEsa[f.Codigo]) && !strings.HasPrefix(f.Codigo, "http_")
	if f != nil && f.Codigo == "http_404" && deGuarda(ruta) {
		return err // un puesto con un programa anterior no la tiene: no está caído
	}
	if contesta || !errors.Is(err, context.Canceled) { // que se vaya quien preguntó no es culpa del puesto
		s.anotar(contesta, p.ahora())
	}
	return err
}

// repartir pregunta a los nueve a la vez. cada recibe las respuestas de una en una y dice si ya basta;
// entonces se espera solo un poco más. Los envíos pendientes siguen por detrás hasta su plazo.
func (p *Puerta) repartir(ctx context.Context, plazo time.Duration, uno func(ctx context.Context, i int) (any, error), cada func(i int, v any, err error) bool) {
	type res struct {
		i   int
		v   any
		err error
	}
	c := make(chan res, tipos.NumPuestos)
	// Aunque quien preguntó se vaya, el objeto debe llegar a todos los puestos.
	fuera, soltar := context.WithTimeout(context.WithoutCancel(ctx), plazo+3*time.Second)
	var g sync.WaitGroup
	for i := range tipos.NumPuestos {
		g.Add(1)
		go func() {
			defer g.Done()
			v, err := uno(fuera, i)
			c <- res{i, v, err}
		}()
	}
	go func() { g.Wait(); soltar() }()
	fin := time.NewTimer(plazo)
	defer fin.Stop()
	for n := 0; n < tipos.NumPuestos; n++ {
		select {
		case r := <-c:
			if cada(r.i, r.v, r.err) {
				fin.Reset(min(p.l.Gracia, plazo))
			}
		case <-fin.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

// postObjetos reparte un objeto firmado a los puestos y junta sus acuses.
func (p *Puerta) postObjetos(w http.ResponseWriter, r *http.Request) {
	c, ok := p.leer(w, r, enlace.MaxSobre)
	if !ok {
		return
	}
	defer c.Soltar() // cuando ya está repartido: hasta entonces ocupa memoria
	largo := len(c.B)
	var s enlace.ConSobre
	if !p.interpretar(w, r, c, &s) {
		return
	}
	t := s.Sobre.T
	switch t {
	case tipos.TRecibo:
	case tipos.TNodo, tipos.TDictamen, tipos.TVale:
		if largo > enlace.MaxCuerpo {
			p.falla(w, r, http.StatusRequestEntityTooLarge, "tamano", "Lo que has enviado es demasiado grande.")
			return
		}
	default:
		p.falla(w, r, http.StatusBadRequest, "tipo", "Ese tipo de mensaje no se entrega aquí.")
		return
	}
	a, err := sobre.Abrir(s.Sobre, t)
	if err != nil {
		p.falla(w, r, http.StatusUnauthorized, "firma", "La firma no es buena.")
		return
	}
	if len(a.Cuerpo) > tipos.MaxRecibo {
		p.falla(w, r, http.StatusRequestEntityTooLarge, "tamano", "El recibo es demasiado grande.")
		return
	}
	var cab struct {
		Red string `json:"red"`
	}
	if json.Unmarshal(a.Cuerpo, &cab) != nil {
		p.falla(w, r, http.StatusBadRequest, "cuerpo", "El contenido firmado no es JSON correcto.")
		return
	}
	if !strings.EqualFold(cab.Red, p.red) {
		p.falla(w, r, http.StatusConflict, "otra_red", "Ese mensaje es de otra red.")
		return
	}

	// Lo que ya se sabe de un envío anterior del mismo objeto se aprovecha.
	ac := &enlace.Acuses{Red: p.red, T: t, ID: a.ID, Puestos: p.puestos}
	if x, ya := p.objetos.leer(a.ID, p.ahora()); ya {
		ac.Suma(x.Final().Acuses)
	}
	faltaban := ac.Numero() < tipos.Quorum
	var rechazos []enlace.Rechazo
	if ac.Numero() < tipos.NumPuestos {
		cuerpo, _ := json.Marshal(s) // solo el sobre: lo que venga de más no sigue adelante
		ruta := "/v1/objetos"
		if m := enlace.Marca(p.sal[:], enlace.Origen(r)); m != "" { // para que el puesto reparta el sitio de los nuevos entre las redes, sin saber cuáles son
			ruta += "?de=" + m
		}
		p.repartir(r.Context(), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
			var x struct {
				Acuse tipos.Sobre `json:"acuse"`
			}
			err := p.pedir(ctx, i, http.MethodPost, ruta, cuerpo, &x, enlace.MaxCuerpo)
			return x.Acuse, err
		}, func(i int, v any, err error) bool {
			var f *enlace.Fallo
			switch {
			case err == nil:
				ac.Suma([]tipos.Sobre{v.(tipos.Sobre)})
			case errors.As(err, &f):
				rechazos = append(rechazos, enlace.Rechazo{Puesto: i, Codigo: f.Codigo, Detalle: f.Detalle})
			default:
				rechazos = append(rechazos, enlace.Rechazo{Puesto: i, Codigo: "no_contesta", Detalle: "Ese puesto no contesta."})
			}
			return ac.Numero() >= tipos.Quorum
		})
	}
	p.objetos.poner(a.ID, ac, p.ahora())
	if faltaban && ac.Numero() >= tipos.Quorum {
		p.anotarObjeto(t, sobre.Dir(a.Quien), a.Cuerpo)
	}
	sort.Slice(rechazos, func(i, j int) bool { return rechazos[i].Puesto < rechazos[j].Puesto })
	escribirJSON(w, r, http.StatusOK, enlace.RespuestaObjeto{ID: a.ID, Acuses: noNula(ac.Final().Acuses), Rechazos: rechazos})
}

func noNula[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// anotarObjeto actualiza las cuentas del día y recuerda a quién ha demostrado que trabaja.
func (p *Puerta) anotarObjeto(t, quien string, cuerpo []byte) {
	ahora := p.ahora()
	switch t {
	case tipos.TRecibo:
		var r tipos.Recibo
		if json.Unmarshal(cuerpo, &r) != nil {
			return
		}
		p.probados.poner(quien, ahora, ahora)
		p.hoy.sumar(ahora, func(h *cuentaHoy) {
			h.Tareas += int64(len(r.Tareas))
			for _, x := range r.Tareas {
				for _, y := range x.R {
					h.Fichas += int64(len(y.F))
				}
			}
		})
	case tipos.TDictamen:
		p.probados.poner(quien, ahora, ahora)
		p.hoy.sumar(ahora, func(h *cuentaHoy) { h.Repasos++ })
	case tipos.TVale:
		var v tipos.Vale
		if json.Unmarshal(cuerpo, &v) == nil {
			p.pagos.llegoVale(quien, v.Pregunta)
		}
	}
}

// postFinales entrega a los puestos un objeto que ya tiene seis acuses.
func (p *Puerta) postFinales(w http.ResponseWriter, r *http.Request) {
	var f enlace.FinalCompleto
	max := int64(enlace.MaxCuerpo)
	if enlace.TraeObjeto(r.URL) {
		max = enlace.MaxSobre
	}
	c, ok := p.leer(w, r, max)
	if !ok {
		return
	}
	defer c.Soltar()
	if !p.interpretar(w, r, c, &f) {
		return
	}
	switch f.T {
	case tipos.TNodo, tipos.TRecibo, tipos.TDictamen, tipos.TVale:
	case tipos.TArbitraje: // lo entrega otra vez quien hizo el trabajo, si los puestos han cambiado de manos
	default:
		p.falla(w, r, http.StatusBadRequest, "tipo", "Ese tipo de objeto no se entrega aquí.")
		return
	}
	if !enlace.EsID(f.ID) {
		p.falla(w, r, http.StatusBadRequest, "id", "Ese identificador no es válido.")
		return
	}
	ac := &enlace.Acuses{Red: p.red, T: f.T, ID: f.ID, Puestos: p.puestos}
	if ac.Suma(f.Acuses) < tipos.Quorum {
		p.falla(w, r, http.StatusUnprocessableEntity, "acuses", "Faltan acuses: hacen falta los de 6 puestos distintos.")
		return
	}
	if f.Sobre != nil { // también trae el objeto: para puestos que no lo vieron nacer
		if a, err := sobre.Abrir(*f.Sobre, f.T); err != nil || a.ID != f.ID {
			p.falla(w, r, http.StatusUnprocessableEntity, "sobre", "El objeto no es el de los acuses.")
			return
		}
	}
	f.Final = ac.Final()
	cuerpo, _ := json.Marshal(f)
	n := 0
	var ultimo *enlace.Fallo
	p.repartir(r.Context(), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		return nil, p.pedir(ctx, i, http.MethodPost, f.Ruta(), cuerpo, nil, enlace.MaxCuerpo)
	}, func(_ int, _ any, err error) bool {
		if err == nil {
			n++
		} else {
			errors.As(err, &ultimo)
		}
		return n >= tipos.Quorum
	})
	if n == 0 && ultimo != nil {
		p.falla(w, r, http.StatusBadGateway, ultimo.Codigo, "Ningún puesto lo ha guardado: "+ultimo.Error())
		return
	}
	escribirJSON(w, r, http.StatusOK, map[string]int{"guardado_en": n})
}

type repasosVistos struct {
	una sync.Once
	r   enlace.RespuestaRepasos
	ok  bool
}

// getRepasos une lo que dicen los nueve puestos. Cada recibo se comprueba antes de pasarlo.
func (p *Puerta) getRepasos(w http.ResponseWriter, r *http.Request) {
	turno, err := strconv.ParseUint(r.PathValue("turno"), 10, 64)
	nodo := strings.ToLower(r.PathValue("nodo"))
	if err != nil || !enlace.EsDir(nodo) {
		p.falla(w, r, http.StatusBadRequest, "ruta", "Turno o dirección no válidos.")
		return
	}
	if t := p.turno(); turno > t || turno+1000 < t {
		p.falla(w, r, http.StatusNotFound, "turno", "De ese turno no hay repasos.")
		return
	}
	clave := strconv.FormatUint(turno, 10) + nodo
	v, ya := p.repasos.leer(clave, p.ahora())
	if !ya {
		v = &repasosVistos{}
		p.repasos.poner(clave, v, p.ahora())
	}
	v.una.Do(func() { v.r, v.ok = p.unirRepasos(r.Context(), turno, nodo) })
	if !v.ok {
		p.falla(w, r, http.StatusBadGateway, "puestos", "Ningún puesto contesta ahora.")
		return
	}
	escribirJSON(w, r, http.StatusOK, v.r)
}

func (p *Puerta) unirRepasos(ctx context.Context, turno uint64, nodo string) (enlace.RespuestaRepasos, bool) {
	ruta := "/v1/repasos/" + strconv.FormatUint(turno, 10) + "/" + nodo
	type clave struct {
		id   string
		j, a int
	}
	juntos := map[clave]*enlace.Repaso{}
	contestan, sinAlta := 0, 0
	p.repartir(context.WithoutCancel(ctx), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x enlace.RespuestaRepasos
		err := p.pedir(ctx, i, http.MethodGet, ruta, nil, &x, 32<<20)
		return x, err
	}, func(i int, v any, err error) bool {
		if err != nil {
			return false
		}
		if contestan++; v.(enlace.RespuestaRepasos).SinAlta {
			sinAlta++
		}
		suyos := map[clave]bool{}
		for k, x := range v.(enlace.RespuestaRepasos).Repasos {
			if k >= 256 {
				break
			}
			b, err := sobre.B64.DecodeString(x.Recibo.C)
			if err != nil {
				continue
			}
			c := clave{sobre.ID(b), x.J, x.A}
			if suyos[c] {
				continue
			}
			suyos[c] = true
			if len(x.Acuses) == 0 || len(b) > tipos.MaxRecibo {
				continue
			}
			// Cada puesto demuestra con su firma que lo tiene. Lo que ofrece sin ella no cuenta.
			if n, _, err := enlace.RevisarAcuse(x.Acuses[0], p.red, tipos.TRecibo, c.id, p.puestos); err != nil || n != i {
				continue
			}
			if y, ya := juntos[c]; ya {
				y.Puestos++
				y.Acuses = append(y.Acuses, x.Acuses[0])
				continue
			}
			a, err := sobre.Abrir(x.Recibo, tipos.TRecibo)
			var rec struct {
				Red   string `json:"red"`
				Turno uint64 `json:"turno"`
			}
			if err != nil || json.Unmarshal(a.Cuerpo, &rec) != nil || rec.Turno != turno || !strings.EqualFold(rec.Red, p.red) || sobre.Dir(a.Quien) == nodo {
				continue
			}
			juntos[c] = &enlace.Repaso{Recibo: x.Recibo, J: x.J, A: x.A, Acuses: x.Acuses[:1:1], Puestos: 1}
		}
		return false
	})
	r := enlace.RespuestaRepasos{Repasos: []enlace.Repaso{}, SinAlta: sinAlta >= tipos.Quorum}
	ks := make([]clave, 0, len(juntos))
	for k, x := range juntos {
		if x.Puestos >= tipos.Veto { // uno o dos puestos que mientan no mandan trabajo a nadie
			ks = append(ks, k)
		}
	}
	// Primero lo que tienen más puestos.
	sort.Slice(ks, func(i, j int) bool {
		a, b := juntos[ks[i]], juntos[ks[j]]
		if a.Puestos != b.Puestos {
			return a.Puestos > b.Puestos
		}
		return ks[i].id < ks[j].id
	})
	total := 0
	for _, k := range ks[:min(len(ks), 512)] {
		if total += len(juntos[k].Recibo.C); total > 40<<20 {
			break
		}
		r.Repasos = append(r.Repasos, *juntos[k])
	}
	return r, contestan > 0
}

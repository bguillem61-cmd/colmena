package asiento

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// cuerpoError es la respuesta de error de cualquier servidor de la red.
type cuerpoError struct {
	Error   string   `json:"error"`
	Detalle string   `json:"detalle"`
	IDs     []string `json:"ids,omitempty"`
}

// recogida guarda lo que contesta un puesto que vive en este mismo proceso.
type recogida struct {
	cab    http.Header
	estado int
	b      bytes.Buffer
}

func (r *recogida) Header() http.Header { return r.cab }
func (r *recogida) WriteHeader(n int) {
	if r.estado == 0 {
		r.estado = n
	}
}
func (r *recogida) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.b.Write(b)
}

func comprimirGzip(b []byte) []byte {
	var o bytes.Buffer
	w, _ := gzip.NewWriterLevel(&o, gzip.BestSpeed)
	w.Write(b)
	w.Close()
	return o.Bytes()
}

// pedir hace una petición a otro puesto. Un «no» razonado llega como *Rechazo.
func (a *Asiento) pedir(ctx context.Context, i int, metodo, ruta string, cuerpo, destino any, max int64) error {
	var datos []byte
	if cuerpo != nil {
		var err error
		if datos, err = json.Marshal(cuerpo); err != nil {
			return err
		}
	}
	a.vecMu.Lock()
	h := a.vecinos[i]
	a.vecMu.Unlock()
	base := a.base(i)
	if h != nil {
		base = "http://puesto.interno"
	} else if base == "" {
		return errSinDireccion
	}
	var lector io.Reader = http.NoBody
	gz := h == nil && len(datos) > 1024
	if datos != nil {
		if gz {
			datos = comprimirGzip(datos)
		}
		lector = bytes.NewReader(datos)
	}
	r, err := http.NewRequestWithContext(ctx, metodo, base+ruta, lector)
	if err != nil {
		return err
	}
	if datos != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if gz {
		r.Header.Set("Content-Encoding", "gzip")
	}
	var estado int
	var b []byte
	if h != nil {
		r.RemoteAddr = "127.0.0.1:1"
		x := &recogida{cab: http.Header{}}
		h.ServeHTTP(x, r)
		if estado, b = x.estado, x.b.Bytes(); estado == 0 {
			estado = http.StatusOK
		}
	} else {
		resp, err := a.http.Do(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if b, err = io.ReadAll(io.LimitReader(resp.Body, max+1)); err != nil {
			return err
		}
		estado = resp.StatusCode
	}
	if int64(len(b)) > max {
		return errors.New("respuesta demasiado grande")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if estado < 200 || estado > 299 {
		var e cuerpoError
		if json.Unmarshal(b, &e) != nil || e.Error == "" {
			return &Rechazo{Estado: estado, Codigo: fmt.Sprintf("http_%d", estado), Detalle: fmt.Sprintf("ese puesto contestó con el código %d", estado)}
		}
		return &Rechazo{Estado: estado, Codigo: e.Error, Detalle: e.Detalle, IDs: e.IDs}
	}
	switch d := destino.(type) {
	case nil:
		return nil
	case *[]byte:
		*d = b
		return nil
	}
	if sobre.DeMas(b) || json.Unmarshal(b, destino) != nil {
		return errors.New("respuesta ilegible de otro puesto")
	}
	return nil
}

// aTodos hace lo mismo con los demás puestos a la vez y espera a todos.
func (a *Asiento) aTodos(ctx context.Context, plazo time.Duration, f func(ctx context.Context, i int) error) [tipos.NumPuestos]error {
	var errs [tipos.NumPuestos]error
	var g sync.WaitGroup
	for i := range tipos.NumPuestos {
		if i == a.yo {
			continue
		}
		g.Add(1)
		go func() {
			defer g.Done()
			defer func() {
				if x := recover(); x != nil {
					a.reg.Error("fallo al hablar con otro puesto", "con", i+1, "fallo", fmt.Sprint(x))
					errs[i] = errors.New("fallo interno")
				}
			}()
			c, fin := context.WithTimeout(ctx, plazo)
			defer fin()
			errs[i] = f(c, i)
			a.marcha.visto(i, errs[i], a.ahora())
			// Quien dice que no, o que ahora no puede, sí contesta. Y si lo que se ha acabado es el tiempo de quien preguntaba, no es culpa suya.
			if n := net.Error(nil); ctx.Err() == nil && errors.As(errs[i], &n) && n.Timeout() {
				a.marcha.noContesta(i, a.ahora())
			}
		}()
	}
	g.Wait()
	return errs
}

// marcha recuerda qué puestos contestan.
type marcha struct {
	mu    sync.Mutex
	bien  [tipos.NumPuestos]time.Time
	fallo [tipos.NumPuestos]string
	mudo  [tipos.NumPuestos]time.Time // cuándo se le acabó el plazo sin contestar; cero si después ha dicho algo, aunque sea que no
}

// errCallado: no se le ha llegado a preguntar, porque acaba de no contestar.
var errCallado = errors.New("ese puesto acaba de no contestar")

// callado dice si un puesto no ha contestado hace menos de d. Una máquina que ya no existe no rechaza a nadie: no contesta, y cada cosa que se le pida espera el plazo entero. Cuando se le van a pedir muchas
// seguidas, con una basta.
func (m *marcha) callado(i int, ahora time.Time, d time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.mudo[i].IsZero() && ahora.Sub(m.mudo[i]) < d
}

func (m *marcha) noContesta(i int, ahora time.Time) { m.mu.Lock(); m.mudo[i] = ahora; m.mu.Unlock() }

func (m *marcha) visto(i int, err error, ahora time.Time) {
	if errors.Is(err, errCallado) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var r *Rechazo
	if err == nil || errors.As(err, &r) && r.Estado < 500 {
		m.bien[i], m.fallo[i], m.mudo[i] = ahora, "", time.Time{}
	} else {
		m.fallo[i], m.mudo[i] = err.Error(), time.Time{}
	}
}

// lineas lee una respuesta larga línea a línea, sin tenerla nunca entera en memoria.
func (a *Asiento) lineas(ctx context.Context, i int, ruta string, f func([]byte) error) error {
	a.vecMu.Lock()
	h := a.vecinos[i]
	a.vecMu.Unlock()
	base := a.base(i)
	if h != nil {
		base = "http://puesto.interno"
	} else if base == "" {
		return errSinDireccion
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, base+ruta, nil)
	if err != nil {
		return err
	}
	var lector io.Reader
	if h != nil {
		r.RemoteAddr = "127.0.0.1:1"
		lee, escribe := io.Pipe()
		defer lee.Close() // si se deja de leer, quien escribe también para
		go func() {
			x := &corriente{w: escribe, cab: http.Header{}}
			defer func() {
				if y := recover(); y != nil {
					escribe.CloseWithError(errors.New("fallo del otro puesto"))
				}
			}()
			h.ServeHTTP(x, r)
			if x.estado >= 300 {
				escribe.CloseWithError(fmt.Errorf("ese puesto contestó con el código %d", x.estado))
				return
			}
			escribe.Close()
		}()
		lector = lee
	} else {
		resp, err := a.http.Do(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("ese puesto contestó con el código %d", resp.StatusCode)
		}
		lector = resp.Body
	}
	s := bufio.NewScanner(lector)
	s.Buffer(make([]byte, 0, 256<<10), 2*maxSobre)
	for s.Scan() {
		if err := f(s.Bytes()); err != nil {
			return err
		}
	}
	return s.Err()
}

// corriente pasa lo que escribe un puesto del mismo proceso a quien lo está leyendo.
type corriente struct {
	w      *io.PipeWriter
	cab    http.Header
	estado int
}

func (c *corriente) Header() http.Header { return c.cab }
func (c *corriente) WriteHeader(n int) {
	if c.estado == 0 {
		c.estado = n
	}
}
func (c *corriente) Write(b []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	if c.estado >= 300 {
		return len(b), nil
	}
	return c.w.Write(b)
}
